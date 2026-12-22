package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// The user's conversations with Claude Code run on one of the user's computers when one has a free slot, where each
// takes one of its slots, or else on kamar's server, in slots of their own. What their Claude Code says goes to each
// conversation's own stream, never to /api/events: only a conversation's change of state is told there, as changed.

// chatPollBytes is about the most a computer is handed at once of what to do with its conversations: the files of a
// message take up to chat.attach_mb, so those of several go one poll each, within what kamar worker reads of an answer.
const chatPollBytes = 8 << 20

// chatStartPatience is how long a computer may take to start a conversation's Claude Code before kamar gives up.
const chatStartPatience = 45 * time.Second

// errNoRoom is why a conversation could not start anywhere it may run, which the apps say as no room.
type errNoRoom struct{ why string }

func (e errNoRoom) Error() string { return e.why }

// RunChats has kamar's server run conversations with host, whose lines and ends it takes.
func (s *Server) RunChats(h *chat.Host) {
	h.OnLine = s.chatLine
	h.OnEnd = func(id, why string, err error) {
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		s.chatEnded(id, why, msg)
	}
	s.mu.Lock()
	s.chats = h
	s.mu.Unlock()
}

func (s *Server) chatHost() *chat.Host {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chats
}

func (s *Server) chatConfig() config.Chat {
	if s.Config == nil {
		return config.Chat{}
	}
	return s.Config.Get().Chat
}

// feed is the stream of a conversation's events, shown live.
func (s *Server) feed(id string) *Hub {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.feeds == nil {
		s.feeds = map[string]*Hub{}
	}
	h, ok := s.feeds[id]
	if !ok {
		h = &Hub{}
		s.feeds[id] = h
	}
	return h
}

// wakeWorker has the computer of the paired device take at once what it is to do with its conversations.
func (s *Server) wakeWorker(device string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.chatWake[device]; ok {
		close(c)
		delete(s.chatWake, device)
	}
}

func (s *Server) workerWoken(device string) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chatWake == nil {
		s.chatWake = map[string]chan struct{}{}
	}
	c, ok := s.chatWake[device]
	if !ok {
		c = make(chan struct{})
		s.chatWake[device] = c
	}
	return c
}

// drafts are what each conversation's Claude Code has written since its latest kept event, from the fragments it
// streams, for a stream that starts in the middle of an answer to show at once.
type drafts struct {
	mu sync.Mutex
	of map[string]*draft
	// tools are the calls to tools each conversation's Claude Code has open, in the order it made them, which the list of
	// conversations shows by the latest.
	tools map[string][]openTool
	// readers read each running conversation's lines, which need some of those before them.
	readers map[string]*chat.Reader
	// picked is the model and the effort the user picked for a running conversation, until its Claude Code answers.
	picked map[string]*picked
}

// readChatLine reads a line of a conversation's Claude Code with the reader of that conversation.
func (s *Server) readChatLine(id string, line []byte) chat.Read {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	rd := s.drafts.readers[id]
	if rd == nil {
		if s.drafts.readers == nil {
			s.drafts.readers = map[string]*chat.Reader{}
		}
		// A server that starts again finds the conversations on the user's computers in the middle of their lines.
		left, err := s.Store.LeftSubagents(id)
		if err != nil {
			log.Printf("conversation %s: reading its subagents: %v", id, err)
		}
		rd = chat.NewReader(left)
		s.drafts.readers[id] = rd
	}
	return rd.Line(line)
}

// subagentsCut takes that a conversation's Claude Code is gone, and with it what it had not answered of the changes of model
// and the subagents it had in the background, which its thread then says ended with an error.
func (s *Server) subagentsCut(id string) {
	s.drafts.mu.Lock()
	delete(s.drafts.readers, id)
	delete(s.drafts.picked, id)
	s.drafts.mu.Unlock()
	left, err := s.Store.LeftSubagents(id)
	if err != nil {
		log.Printf("conversation %s: reading its subagents: %v", id, err)
	}
	for _, call := range slices.Sorted(maps.Keys(left)) {
		s.addChatEvent(id, chat.Event{Kind: chat.SubagentEnd, ToolID: call, Parent: left[call], IsError: true})
	}
}

// openTool is a call to a tool whose result has not come yet.
type openTool struct{ id, name string }

// toolNow is the tool a conversation's Claude Code uses now, the latest it called of those still open; the caller
// holds s.drafts.mu.
func (s *Server) toolNow(id string) string {
	if open := s.drafts.tools[id]; len(open) > 0 {
		return open[len(open)-1].name
	}
	return ""
}

// draft is the fragments written after the kept event after, joined by block.
type draft struct {
	After int64        `json:"after"`
	Parts []chat.Event `json:"parts"`
}

// movedTo is a copy of the draft that goes after the event seq.
func (d draft) movedTo(seq int64) draft {
	parts := slices.Clone(d.Parts)
	for i := range parts {
		parts[i].After = seq
	}
	return draft{After: seq, Parts: parts}
}

// aside says an event says nothing of the turn it comes in the middle of, which goes on as it was: Claude Code answers a
// change of model while it writes, and kamar pushes or merges what the user asked.
func aside(e chat.Event) bool {
	return (e.Kind == chat.Notice && e.Code == chat.NoticeModelKept) || e.Kind == chat.Git
}

// addChatEvent keeps an event of a conversation and shows it. A turn that ends or is cut with a draft keeps the draft
// first, as Claude Code sends no whole block of what it was writing when it stops: what it changed and its cost come before
// its end.
func (s *Server) addChatEvent(id string, e chat.Event) {
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	if d := s.drafts.of[id]; d != nil && !aside(e) && slices.Contains([]string{chat.Notice, chat.FilesChanged, chat.Cost, chat.TurnEnd}, e.Kind) {
		for _, p := range d.Parts {
			if strings.TrimSpace(p.Text) != "" {
				s.keepChatEvent(id, chat.Event{Kind: p.Block, Text: p.Text, At: e.At})
			}
		}
	}
	s.keepChatEvent(id, e)
}

// keepChatEvent keeps an event, shows it and starts the draft after it; the caller holds s.drafts.mu. A subagent's, or one
// aside, does not end what Claude was writing: the draft goes on after it, and is shown again.
func (s *Server) keepChatEvent(id string, e chat.Event) {
	changes := e.Changes
	if changes != nil {
		files := changes.WithoutDiffs()
		e.Changes = &files
	}
	data, err := json.Marshal(e)
	if err != nil {
		return
	}
	seq, err := s.Store.AddChatEvent(id, e.Kind, data, e.At)
	if err != nil {
		log.Printf("conversation %s: keeping its event: %v", id, err)
		return
	}
	e.Seq = seq
	if changes != nil {
		s.keepChanges(id, seq, *changes, e.At)
	}
	s.usingTool(id, e)
	next := draft{After: seq}
	if d := s.drafts.of[id]; d != nil && (e.Parent != "" || e.Kind == chat.SubagentEnd || aside(e)) {
		next = d.movedTo(seq)
	}
	if e.Kind == chat.TurnEnd {
		delete(s.drafts.of, id)
	} else {
		if s.drafts.of == nil {
			s.drafts.of = map[string]*draft{}
		}
		s.drafts.of[id] = &next
	}
	s.feed(id).Publish(Event{Type: "event", Data: e})
	if len(next.Parts) > 0 {
		s.feed(id).Publish(Event{Type: "draft", Data: next.movedTo(seq)})
	}
}

// usingTool follows the tool a conversation's Claude Code uses now, and tells the apps when it changes, as chat: not as
// changed, which would have every app load its lists again on each call; the caller holds s.drafts.mu.
func (s *Server) usingTool(id string, e chat.Event) {
	if aside(e) {
		return
	}
	was := s.toolNow(id)
	open := s.drafts.tools[id]
	switch e.Kind {
	case chat.ToolUse:
		open = append(open, openTool{e.ToolID, e.Tool})
	case chat.ToolResult:
		open = slices.DeleteFunc(open, func(t openTool) bool { return t.id == e.ToolID })
	case chat.Notice, chat.TurnEnd:
		open = nil
	default:
		return
	}
	if len(open) == 0 {
		delete(s.drafts.tools, id)
	} else {
		if s.drafts.tools == nil {
			s.drafts.tools = map[string][]openTool{}
		}
		s.drafts.tools[id] = open
	}
	if now := s.toolNow(id); now != was {
		s.Hub.Publish(Event{Type: "chat", Data: map[string]string{"id": id, "tool": now}})
	}
}

// chatItem is a conversation as the list shows it: with the tool it uses now, whether its last turn failed, and,
// while it waits for the user, the first permission or question it waits on.
type chatItem struct {
	chatView
	Tool   string      `json:"tool,omitempty"`
	Failed bool        `json:"failed,omitempty"`
	Asks   *chat.Event `json:"asks,omitempty"`
	// Settled is when its latest turn ended, also when kamar cut it, or it last asked the user, for the apps to tell what
	// they have not seen.
	Settled time.Time `json:"settled,omitzero"`
}

// failed says whether the latest end of a conversation's turn, its turn_end or a notice, says it went wrong: an error
// of Claude Code's, or kamar cutting it; one the user stopped did not, nor does a notice of something else.
func failed(k store.ChatEvent) bool {
	var e chat.Event
	if json.Unmarshal(k.Data, &e) != nil {
		return false
	}
	if e.Kind == chat.TurnEnd {
		return e.IsError && e.Stop != chat.StopCancelled
	}
	return e.Code != "" && e.Code != chat.NoticeInterrupted && e.Code != chat.NoticeWorktreeKept
}

// addDelta shows a fragment of what a conversation's Claude Code writes, and keeps it in its draft.
func (s *Server) addDelta(id string, e chat.Event) {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	d := s.drafts.of[id]
	if d == nil {
		last, err := s.Store.LastChatEvent(id)
		if err != nil {
			return
		}
		if s.drafts.of == nil {
			s.drafts.of = map[string]*draft{}
		}
		d = &draft{After: last}
		s.drafts.of[id] = d
	}
	e.After = d.After
	if n := len(d.Parts); n > 0 && d.Parts[n-1].Block == e.Block {
		d.Parts[n-1].Text += e.Text
	} else {
		d.Parts = append(d.Parts, chat.Event{Kind: chat.Delta, Block: e.Block, Text: e.Text, After: d.After})
	}
	s.feed(id).Publish(Event{Type: "event", Data: e})
}

// setChatState moves a conversation to state, and tells the apps when it was in another, which it says.
func (s *Server) setChatState(id string, state store.ChatState) bool {
	changed, err := s.Store.SetChatState(id, state)
	if err != nil || !changed {
		return false
	}
	s.chatChanged(id)
	return true
}

// chatChanged tells the apps a conversation changed how it stands: its own stream, whole, and /api/events as changed,
// with which it is and its state, for an app that shows every conversation to move that one alone.
func (s *Server) chatChanged(id string) {
	changed := Event{Type: "changed"}
	if c, err := s.Store.GetChat(id); err == nil {
		s.feed(id).Publish(Event{Type: "chat", Data: s.viewChat(c)})
		changed.Data = map[string]any{"chat": id, "state": c.State}
	}
	s.Hub.Publish(changed)
}

// chatLine takes a line of a conversation's Claude Code.
func (s *Server) chatLine(id string, line []byte) {
	r := s.readChatLine(id, line)
	if r.Git != nil {
		s.gitAnswered(id, *r.Git)
	}
	if r.Worktree != nil {
		s.tidied(id, *r.Worktree)
	}
	if r.Tidied {
		s.tidyEnded(id)
	}
	if r.Config != nil {
		// A Claude Code starts: the one before is gone, though nobody heard it end when the Host started it again itself.
		s.subagentsCut(id)
		if c, err := s.Store.GetChat(id); err == nil && c.ClaudeConfig != *r.Config {
			_ = s.Store.SetChatConfig(id, *r.Config)
			s.chatChanged(id)
		}
	}
	if r.Changes != nil {
		s.chatChanges(id, *r.Changes)
	}
	if r.Starts {
		// One the user's message starts is answering already: this one Claude Code started by itself.
		if by, err := s.Store.StartChatTurn(id); err == nil && by {
			s.chatChanged(id)
		}
	}
	if r.Fast != "" {
		// The apps hear of it with the turn's start or end, which come in the same lines.
		s.fast.Store(id, r.Fast)
	}
	if r.SessionID != "" {
		if c, err := s.Store.GetChat(id); err == nil && (c.Session != r.SessionID || (r.Model != "" && c.Model != r.Model)) {
			_ = s.Store.SetChatSession(id, r.SessionID, r.Model)
		}
	}
	if len(r.Commands) > 0 {
		s.keepCommands(id, r.Commands)
	}
	if len(r.Models) > 0 {
		s.keepModels(id, r.Models)
	}
	if r.Answer != nil {
		s.tookModel(id, *r.Answer)
		s.tookMode(id, *r.Answer)
	}
	if r.Title != "" {
		_ = s.Store.SetChatTitle(id, clip(r.Title, 120), true)
	}
	for _, e := range r.Events {
		if e.Kind == chat.Delta {
			s.addDelta(id, e)
			continue
		}
		if !e.Kept() {
			s.feed(id).Publish(Event{Type: "event", Data: e})
			continue
		}
		s.addChatEvent(id, e)
		switch e.Kind {
		case chat.Permission:
			s.setChatState(id, store.ChatWaiting)
			s.tellAsked(id, e)
		case chat.Cost:
			_ = s.Store.SetChatCost(id, e.CostUSD)
		case chat.TurnEnd:
			s.turnEnded(id, e.Stop == chat.StopEndTurn)
		}
	}
}

// tellAsked lets the user know a conversation waits for them: with its question and the option Claude recommends, or
// with the permission it asks for.
func (s *Server) tellAsked(id string, e chat.Event) {
	c, err := s.Store.GetChat(id)
	if err != nil || e.Permission == nil {
		return
	}
	go s.tell(context.Background(), askedNews(c, *e.Permission))
}

func askedNews(c store.ClaudeChat, p agent.PermissionAsked) happening {
	h := happening{Kind: hChatPermission, Key: "chat:" + c.ID + ":" + p.ID, URL: "/chat/" + c.ID, Repo: firstLine(c.Title, 80),
		Subject: clip(p.Tool+": "+permissionSubject(p), 160)}
	if p.Tool == chat.AskTool {
		if qs := chat.Questions(p.Input); len(qs) > 0 {
			h.Kind, h.Subject = hChatAsk, firstLine(qs[0].Question, 160)
			if o, ok := qs[0].Recommended(); ok {
				h.Recommended = o.Name
			}
		}
	}
	return h
}

// permissionSubject is what a permission is about, in a line: the command, the file, the address or the search.
func permissionSubject(p agent.PermissionAsked) string {
	var in map[string]any
	_ = json.Unmarshal(p.Input, &in)
	for _, k := range []string{"command", "file_path", "notebook_path", "url", "query", "pattern", "path", "description"} {
		if v, ok := in[k].(string); ok && strings.TrimSpace(v) != "" {
			return firstLine(v, 160)
		}
	}
	if p.BlockedPath != "" {
		return p.BlockedPath
	}
	return firstLine(p.Description, 160)
}

// chatEnded takes that a conversation's Claude Code ended, why, and the error it failed with: in the middle of a turn,
// the conversation waits for the user again, and says so.
func (s *Server) chatEnded(id, why, failure string) {
	s.subagentsCut(id)
	if err := s.Store.SetChatRunning(id, false); err != nil {
		return
	}
	c, err := s.Store.GetChat(id)
	if err != nil || c.State == store.ChatClosed {
		return
	}
	if c.State.InTurn() || (why == chat.EndFailed && failure != "") {
		s.addChatEvent(id, chat.Event{Kind: chat.Notice, Code: chat.NoticeEnded, Text: clip(failure, 4000)})
	}
	if c.State.InTurn() {
		s.turnEnded(id, false)
	}
	s.feed(id).Publish(Event{Type: "chat", Data: s.chatOrZero(id)})
}

func (s *Server) chatOrZero(id string) chatView {
	c, _ := s.Store.GetChat(id)
	return s.viewChat(c)
}

// serverRoom says why kamar's server cannot start one more conversation, if it cannot.
func (s *Server) serverRoom() error {
	slots := s.chatConfig().Slots()
	h := s.chatHost()
	switch {
	case h == nil || slots == 0:
		return errNoRoom{"kamar's server runs no conversations (chat.server_slots in kamar.yaml)"}
	case h.Len() >= slots:
		return errNoRoom{fmt.Sprintf("kamar's server runs %d conversations already, as many as chat.server_slots lets it", h.Len())}
	}
	if held, _, why, err := s.Store.ServerHeld(); err == nil && held {
		return errNoRoom{"kamar's server starts no conversation now: " + why}
	}
	return nil
}

// machineRoom says why the user's computer m cannot start one more conversation, if it cannot: it is off, or its
// tasks and conversations take all its slots, it updates kamar, or it runs no kamar worker.
func (s *Server) machineRoom(m store.Machine) error {
	if !m.Worker() {
		return errNoRoom{fmt.Sprintf("%s runs no conversations: it is connected for Claude Code's sessions, and runs no kamar worker", m.Name)}
	}
	if !m.Online(time.Now()) {
		return errNoRoom{fmt.Sprintf("%s is not connected", m.Name)}
	}
	if m.Updating {
		return errNoRoom{fmt.Sprintf("%s is updating kamar, and starts no conversation until it has", m.Name)}
	}
	tasks, err := s.Store.RunningOn(m.Name)
	if err != nil {
		return err
	}
	chats, err := s.Store.RunningChats(m.Device)
	if err != nil {
		return err
	}
	if tasks+len(chats) >= m.Slots {
		return errNoRoom{fmt.Sprintf("%s has no free slot: %d tasks and %d conversations take its %d", m.Name, tasks, len(chats), m.Slots)}
	}
	return nil
}

func (s *Server) machineNamed(name string) (store.Machine, bool) {
	ms, err := s.Store.Machines()
	if err != nil {
		return store.Machine{}, false
	}
	for _, m := range ms {
		if strings.EqualFold(m.Name, name) {
			return m, true
		}
	}
	return store.Machine{}, false
}

// placeChat is where a new conversation runs: where the user asked, "server" or one of the user's computers by name,
// or, when they did not say, the first of the user's computers with a free slot, the one tasks run on first, and else
// kamar's server. It says why when there is no room where it may run.
func (s *Server) placeChat(where string) (store.Machine, error) {
	where = strings.TrimSpace(where)
	if strings.EqualFold(where, "server") {
		return store.Machine{}, s.serverRoom()
	}
	if where != "" {
		m, ok := s.machineNamed(where)
		if !ok {
			return m, fmt.Errorf("kamar knows no computer called %s", where)
		}
		return m, s.machineRoom(m)
	}
	ms, err := s.Store.Machines()
	if err != nil {
		return store.Machine{}, err
	}
	if s.Config != nil {
		first := s.Config.Get().Machine
		slices.SortStableFunc(ms, func(a, b store.Machine) int {
			switch {
			case strings.EqualFold(a.Name, first) == strings.EqualFold(b.Name, first):
				return 0
			case strings.EqualFold(a.Name, first):
				return -1
			}
			return 1
		})
	}
	var why []string
	for _, m := range ms {
		err := s.machineRoom(m)
		if err == nil {
			return m, nil
		}
		why = append(why, err.Error())
	}
	err = s.serverRoom()
	if err == nil {
		return store.Machine{}, nil
	}
	why = append(why, err.Error())
	return store.Machine{}, errNoRoom{"no room for a conversation: " + strings.Join(why, "; ")}
}

// startChat starts a conversation's Claude Code where it runs, going on in its session, unless it runs already.
func (s *Server) startChat(ctx context.Context, c store.ClaudeChat) error {
	if c.Running {
		return nil
	}
	spec := chat.Spec{Repo: c.Repo, Model: c.Model, Effort: c.Effort, Permission: c.Permission, Resume: c.Session, Idle: s.chatConfig().Quiet(),
		Worktree: c.Worktree, Base: c.Base, Provider: c.Provider}
	if c.Machine == "" {
		if err := s.serverRoom(); err != nil {
			return err
		}
		if err := s.Store.SetChatRunning(c.ID, true); err != nil {
			return err
		}
		if err := s.chatHost().Start(c.ID, spec); err != nil {
			_ = s.Store.SetChatRunning(c.ID, false)
			return err
		}
		return nil
	}
	m, ok := s.machineNamed(c.Machine)
	if !ok {
		return fmt.Errorf("kamar no longer knows the computer %s", c.Machine)
	}
	if err := s.machineRoom(m); err != nil {
		return err
	}
	if m.Device != c.Device {
		if err := s.Store.SetChatDevice(c.ID, m.Device); err != nil {
			return err
		}
	}
	// The start goes first: a poll in between that saw it running, with no start waiting, would end it.
	data, _ := json.Marshal(spec)
	if err := s.Store.QueueChatCommand(c.ID, m.Device, "start", data); err != nil {
		return err
	}
	if err := s.Store.SetChatRunning(c.ID, true); err != nil {
		_ = s.Store.DropChatCommands(c.ID)
		return err
	}
	s.wakeWorker(m.Device)
	return nil
}

// writeChat sends a line to a conversation's Claude Code, where it runs.
func (s *Server) writeChat(c store.ClaudeChat, line []byte) error {
	if c.Machine == "" {
		h := s.chatHost()
		if h == nil {
			return chat.ErrNotRunning
		}
		return h.Write(c.ID, line)
	}
	if err := s.Store.QueueChatCommand(c.ID, c.Device, "write", line); err != nil {
		return err
	}
	s.wakeWorker(c.Device)
	return nil
}

var errChatClosed = errors.New("this conversation is closed")

// sayToChat has a conversation's Claude Code read what the user says, with the files attached to it, starting it
// again when it stopped; in the middle of a turn, once the turn ends, and while its worktree is tidied, which may end
// its Claude Code, once that is over.
func (s *Server) sayToChat(ctx context.Context, id, text string, files []chat.Attachment) error {
	defer s.lockChat(id)()
	c, err := s.Store.GetChat(id)
	if err != nil {
		return err
	}
	m := chat.Message{Text: text, Files: files}
	switch {
	case c.State == store.ChatClosed:
		return errChatClosed
	case c.State.InTurn():
		return s.queueChat(c, m)
	case s.tidying(c):
		if err := s.chatRoom(c); err != nil {
			return err
		}
		return s.queueChat(c, m)
	}
	if c, err = s.readyChat(ctx, c); err != nil {
		return err
	}
	err = s.tellChat(c, m)
	if err != nil {
		// Its Claude Code may end just before the message reaches it: the turn never started.
		if is, gerr := s.Store.GetChat(id); gerr == nil && is.State.InTurn() {
			s.turnNotStarted(id, chat.NoticeEnded, err)
		}
	}
	return err
}

// readyChat has a conversation's Claude Code run, for a new turn, and returns the conversation as it is then.
func (s *Server) readyChat(ctx context.Context, c store.ClaudeChat) (store.ClaudeChat, error) {
	if err := s.startChat(ctx, c); err != nil {
		return c, err
	}
	c, err := s.Store.GetChat(c.ID)
	if err != nil {
		return c, err
	}
	// A new turn on the held server would grow what an update of kamar waits for; one in a turn already goes on.
	if h := s.chatHost(); c.Machine == "" && h != nil && !h.InTurn(c.ID) {
		if held, _, why, err := s.Store.ServerHeld(); err == nil && held {
			return c, errNoRoom{"kamar's server takes no new message in its conversations now: " + why}
		}
	}
	return c, nil
}

// tellChat starts a turn of a conversation whose Claude Code runs with what the user says, after which the messages in
// its queue go on. The caller holds the conversation's lock.
func (s *Server) tellChat(c store.ClaudeChat, m chat.Message) error {
	id, text, files := c.ID, m.Text, m.Files
	kept, err := s.keepFiles(id, files)
	if err != nil {
		return err
	}
	if line, _, _ := strings.Cut(strings.TrimSpace(text), "\n"); line != "" {
		_ = s.Store.SetChatTitle(id, clip(line, 80), false)
	} else if len(files) > 0 {
		_ = s.Store.SetChatTitle(id, clip(files[0].Name, 80), false)
	}
	if c.QueueHeld {
		_ = s.Store.HoldChatQueue(id, false)
	}
	s.addChatEvent(id, chat.Event{Kind: chat.User, Text: text, Files: kept})
	if !s.setChatState(id, store.ChatAnswering) {
		s.chatChanged(id)
	}
	if len(files) == 0 {
		return s.writeChat(c, agent.UserLine(text))
	}
	if c.Machine == "" {
		h := s.chatHost()
		if h == nil {
			return chat.ErrNotRunning
		}
		return h.Say(c.ID, m)
	}
	if !s.deviceTakes(c.Device, "say") {
		// A kamar worker from before files were attached would drop the message: Claude gets its text, and is told
		// what did not come.
		var names []string
		for _, f := range files {
			names = append(names, f.Name)
		}
		s.addChatEvent(id, chat.Event{Kind: chat.Notice, Code: chat.NoticeNoFiles, Text: strings.Join(names, ", ")})
		note := fmt.Sprintf("(The user attached %s, which did not reach this computer: its kamar worker takes no files yet. "+
			"Say so if you need them; updating kamar there fixes it.)", strings.Join(names, ", "))
		return s.writeChat(c, agent.UserLine(strings.TrimSpace(text+"\n\n"+note)))
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := s.Store.QueueChatCommand(c.ID, c.Device, "say", data); err != nil {
		return err
	}
	s.wakeWorker(c.Device)
	return nil
}

// deviceTakes says whether the kamar worker of the paired device said it takes what, such as say.
func (s *Server) deviceTakes(device, what string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.chatTakes[device], what)
}

// chatFail answers a request about conversations with what went wrong.
func chatFail(w http.ResponseWriter, err error) {
	var room errNoRoom
	switch {
	case errors.As(err, &room):
		reply(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "no_room"})
	case errors.Is(err, store.ErrNoChat), errors.Is(err, store.ErrNoChanges):
		fail(w, http.StatusNotFound, err)
	case errors.Is(err, chat.ErrNoBranch):
		reply(w, http.StatusBadRequest, map[string]string{"error": err.Error(), "code": "no_branch"})
	case errors.Is(err, store.ErrNotQueued):
		reply(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "not_queued"})
	case errors.Is(err, errChatClosed):
		reply(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "closed"})
	case errors.Is(err, chat.ErrNotRunning), errors.Is(err, agent.ErrChatEnded):
		reply(w, http.StatusConflict, map[string]string{"error": "the conversation's Claude Code no longer runs", "code": "not_running"})
	default:
		fail(w, http.StatusInternalServerError, err)
	}
}

// listChats lists the conversations, the pinned first and then the latest changed, leaving out the archived ones, or
// only those with archived=1; with state, every one in it, archived or not, as the inbox asks for the ones that wait.
func (s *Server) listChats(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	state := store.ChatState(r.URL.Query().Get("state"))
	var cs []store.ClaudeChat
	var err error
	if state != "" {
		cs, err = s.Store.Chats(500)
	} else {
		cs, err = s.Store.ListChats(limit, r.URL.Query().Get("archived") == "1")
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if state != "" {
		cs = slices.DeleteFunc(cs, func(c store.ClaudeChat) bool { return c.State != state })
	}
	ids := make([]string, len(cs))
	for i, c := range cs {
		ids[i] = c.ID
	}
	ends, err := s.Store.LastChatEnds(ids, chat.NoticeModelKept, chat.TurnEnd, chat.Notice)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	settled, err := s.Store.LastChatSettles(ids, chat.NoticeEnded, chat.NoticeRestarted, chat.NoticeNotStarted, chat.NoticeLost)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	queues, err := s.Store.ChatQueues()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.drafts.mu.Lock()
	out := make([]chatItem, len(cs))
	for i, c := range cs {
		out[i] = chatItem{chatView: viewWith(c, queues[c.ID]), Tool: s.toolNow(c.ID), Settled: settled[c.ID].At}
		if end, ok := ends[c.ID]; ok && c.State != store.ChatAnswering && c.State != store.ChatWaiting {
			out[i].Failed = failed(end)
		}
	}
	s.drafts.mu.Unlock()
	for i, c := range out {
		if c.State != store.ChatWaiting {
			continue
		}
		if pending, err := s.pendingAsks(c.ID); err == nil && len(pending) > 0 {
			out[i].Asks = &pending[0]
		}
	}
	reply(w, http.StatusOK, out)
}

// searchChats is the messages of every conversation that have the words of q in them, for the app to take the user to
// them.
func (s *Server) searchChats(w http.ResponseWriter, r *http.Request) {
	hits, err := s.Store.SearchChats(clip(r.URL.Query().Get("q"), 200), 30)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, hits)
}

// chatRepo is the source of the repository a conversation is to run in, by its source or its name, or empty for the
// home folder.
func (s *Server) chatRepo(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "home" || name == "~" {
		return "", nil
	}
	if s.Config != nil {
		for _, rp := range s.Config.Get().Repos {
			if rp.Source == name || strings.EqualFold(repo.Name(rp.Source), name) {
				return rp.Source, nil
			}
		}
	}
	return "", fmt.Errorf("kamar has no repository %s", name)
}

// createChat starts a conversation with Claude Code: where the user says or wherever there is room, in one of
// kamar's repositories or the home folder, with the model and permission mode chosen, and with the first message
// when it comes with one. On a repository it works in a worktree of its own when the user asks for it, from the base
// they say, and always when the repository is no folder of theirs but kamar's clone, which the tasks share.
func (s *Server) createChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Where      string            `json:"where"`
		Repo       string            `json:"repo"`
		Model      string            `json:"model"`
		Effort     string            `json:"effort"`
		Permission string            `json:"permission"`
		Text       string            `json:"text"`
		Files      []chat.Attachment `json:"files"`
		Provider   string            `json:"provider"`
		Worktree   bool              `json:"worktree"`
		Base       string            `json:"base"`
	}
	if err := s.readSaid(w, r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if _, acp := chat.ACPAgents[in.Provider]; in.Provider != "" && in.Provider != store.DefaultProvider && !acp {
		fail(w, http.StatusBadRequest, fmt.Errorf("kamar talks with no %q: the provider of a conversation is %s, or one of %s", in.Provider,
			store.DefaultProvider, strings.Join(slices.Sorted(maps.Keys(chat.ACPAgents)), ", ")))
		return
	}
	if err := s.checkFiles(in.Files); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	source, err := s.chatRepo(in.Repo)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	folder, base := filepath.IsAbs(source), strings.TrimSpace(in.Base)
	switch {
	case in.Worktree && source == "":
		err = errors.New("a worktree is of a repository: say which in repo")
	case base != "" && (source == "" || (folder && !in.Worktree)):
		err = errors.New("base is the branch a worktree starts from: ask for one with worktree")
	case strings.HasPrefix(base, "-") || strings.ContainsAny(base, " ~^:?*[\\\t\n") || strings.Contains(base, ".."):
		err = fmt.Errorf("%q is no name of a branch", base)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	mode := strings.TrimSpace(in.Permission)
	if mode == "" {
		mode = s.chatConfig().Mode()
	}
	if !slices.Contains(config.PermissionModes, mode) {
		fail(w, http.StatusBadRequest, fmt.Errorf("%q is no permission mode: say one of %s", mode, strings.Join(config.PermissionModes, ", ")))
		return
	}
	effort, err := chatEffort(in.Effort)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	m, err := s.placeChat(in.Where)
	if err != nil {
		var room errNoRoom
		if errors.As(err, &room) {
			chatFail(w, err)
		} else {
			fail(w, http.StatusBadRequest, err)
		}
		return
	}
	if m.Device != "" && ((folder && in.Worktree) || base != "") && !s.deviceTakes(m.Device, "worktree") {
		// A kamar worker from before would start it in the repository's own folder, or from another branch.
		reply(w, http.StatusConflict, map[string]string{"code": "old_worker",
			"error": fmt.Sprintf("%s cannot give a conversation a worktree like that: update kamar there", m.Name)})
		return
	}
	if m.Device != "" && in.Provider != "" && in.Provider != store.DefaultProvider && !s.deviceTakes(m.Device, "acp") {
		// A kamar worker from before would start Claude Code in its place.
		reply(w, http.StatusConflict, map[string]string{"code": "old_worker",
			"error": fmt.Sprintf("%s cannot talk with %s: update kamar there", m.Name, in.Provider)})
		return
	}
	c, err := s.Store.AddChat(store.ClaudeChat{Machine: m.Name, Device: m.Device, Repo: source, Model: clip(strings.TrimSpace(in.Model), 80), Effort: effort,
		Permission: mode, Worktree: source != "" && (in.Worktree || !folder), Base: base, Provider: in.Provider})
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.startChat(r.Context(), c); err != nil {
		s.forgetChat(c)
		chatFail(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	if text := strings.TrimSpace(in.Text); text != "" || len(in.Files) > 0 {
		if err := s.sayToChat(r.Context(), c.ID, in.Text, in.Files); err != nil {
			chatFail(w, err)
			return
		}
	}
	reply(w, http.StatusCreated, s.chatOrZero(c.ID))
}

// forgetChat forgets a new conversation that could not start, with the worktree made for it on kamar's server.
func (s *Server) forgetChat(c store.ClaudeChat) {
	if h := s.chatHost(); c.Machine == "" && h != nil {
		if err := h.End(c.ID, c.Repo); err != nil {
			log.Printf("conversation %s: removing its worktree: %v", c.ID, err)
		}
	}
	_ = s.Store.RemoveChat(c.ID)
}

// chatEvents are a conversation's events after seq, as the apps show them.
func (s *Server) chatEvents(id string, after int64, limit int) ([]chat.Event, error) {
	kept, err := s.Store.ChatEvents(id, after, limit)
	if err != nil {
		return nil, err
	}
	out := make([]chat.Event, 0, len(kept))
	for _, k := range kept {
		var e chat.Event
		if json.Unmarshal(k.Data, &e) != nil {
			continue
		}
		e.Seq = k.Seq
		out = append(out, e)
	}
	return out, nil
}

// asksSubagents says whether the app shows what subagents write as theirs. One that does not know of them would show it as
// said by the agent the user talks with, so it gets none of it unless it asks.
func asksSubagents(r *http.Request) bool {
	ok, _ := strconv.ParseBool(r.URL.Query().Get("subagents"))
	return ok
}

// ofSubagent says the event is only for the apps that ask for what subagents write.
func ofSubagent(e chat.Event) bool {
	return e.Kind == chat.SubagentEnd || (e.Parent != "" && (e.Kind == chat.Text || e.Kind == chat.Thinking))
}

func (s *Server) getChat(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	events, err := s.chatEvents(c.ID, after, 5000)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if !asksSubagents(r) {
		events = slices.DeleteFunc(events, ofSubagent)
	}
	reply(w, http.StatusOK, map[string]any{"chat": s.viewChat(c), "events": events})
}

func (s *Server) sayChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text  string            `json:"text"`
		Files []chat.Attachment `json:"files"`
	}
	if err := s.readSaid(w, r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.Text) == "" && len(in.Files) == 0 {
		fail(w, http.StatusBadRequest, errors.New("say something in text, or attach files"))
		return
	}
	if err := s.checkFiles(in.Files); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.sayToChat(r.Context(), r.PathValue("id"), in.Text, in.Files); err != nil {
		chatFail(w, err)
		return
	}
	reply(w, http.StatusAccepted, s.chatOrZero(r.PathValue("id")))
}

// interruptChat has a conversation's Claude Code stop the turn it is in, and its queue wait, also the messages the user
// had asked to send now.
func (s *Server) interruptChat(w http.ResponseWriter, r *http.Request) {
	// The turn is in the conversation before its message is written: the interruption goes after it.
	defer s.lockChat(r.PathValue("id"))()
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	if !c.Running || !c.State.InTurn() {
		reply(w, http.StatusOK, map[string]any{"interrupted": false})
		return
	}
	if err := s.Store.UnsetQueuedNow(c.ID); err != nil {
		chatFail(w, err)
		return
	}
	if err := s.writeChat(c, agent.InterruptLine("kamar-"+randomID())); err != nil {
		chatFail(w, err)
		return
	}
	reply(w, http.StatusAccepted, map[string]any{"interrupted": true})
}

func randomID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// pendingAsks are the permissions and questions a conversation's Claude Code asked for in the turn it is in, which the
// user has yet to answer, in the order it asked.
func (s *Server) pendingAsks(id string) ([]chat.Event, error) {
	evs, err := s.Store.ChatEventsOf(id, chat.Permission, chat.PermissionAnswer, chat.TurnEnd)
	if err != nil {
		return nil, err
	}
	var pending []chat.Event
	for _, k := range evs {
		var e chat.Event
		if json.Unmarshal(k.Data, &e) != nil {
			continue
		}
		e.Seq = k.Seq
		switch e.Kind {
		case chat.Permission:
			if e.Permission != nil {
				pending = append(pending, e)
			}
		case chat.PermissionAnswer:
			pending = slices.DeleteFunc(pending, func(p chat.Event) bool { return p.Request == e.Request })
		case chat.TurnEnd:
			pending = nil
		}
	}
	return pending, nil
}

// answerChat answers a permission a conversation's Claude Code asks for: allow, allow for the rest of the
// conversation, or deny, with what to tell Claude when the user says something; or the questions it asks with
// AskUserQuestion, with the answer to each.
func (s *Server) answerChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Decision string            `json:"decision"`
		Message  string            `json:"message"`
		Answers  map[string]string `json:"answers"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Decision != agent.Allow && in.Decision != agent.AllowAlways && in.Decision != agent.Deny && in.Decision != agent.Answer {
		fail(w, http.StatusBadRequest, fmt.Errorf("decide %s, %s, %s or %s", agent.Allow, agent.AllowAlways, agent.Deny, agent.Answer))
		return
	}
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	pending, err := s.pendingAsks(c.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	i := slices.IndexFunc(pending, func(e chat.Event) bool { return e.Request == r.PathValue("request") })
	if i < 0 {
		reply(w, http.StatusConflict, map[string]string{"error": "that permission is answered already, or no longer asked", "code": "answered"})
		return
	}
	p := *pending[i].Permission
	var line []byte
	var answers map[string]string
	message := clip(strings.TrimSpace(in.Message), 2000)
	switch {
	case in.Decision == agent.Answer:
		if answers, err = answersTo(p, in.Answers); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		line = agent.AnswerLine(p, answers)
	case p.Tool == chat.AskTool && in.Decision != agent.Deny:
		fail(w, http.StatusBadRequest, fmt.Errorf("these are questions: answer them with %s, or %s", agent.Answer, agent.Deny))
		return
	default:
		line = agent.PermissionLine(p, in.Decision, message)
	}
	if !c.Running {
		chatFail(w, chat.ErrNotRunning)
		return
	}
	// The answer is kept, and the conversation answering, before Claude Code reads it, as sayToChat does with a message:
	// a Claude Code that ends its turn at once would have its turn's end come first, and the conversation would stay
	// answering after it, with nothing more to come.
	s.addChatEvent(c.ID, chat.Event{Kind: chat.PermissionAnswer, Request: p.ID, Tool: p.Tool, Decision: in.Decision, Text: message, Answers: answers})
	if len(pending) == 1 {
		s.setChatState(c.ID, store.ChatAnswering)
	} else {
		s.chatChanged(c.ID)
	}
	if err := s.writeChat(c, line); err != nil {
		// Claude Code never read the answer: the request is asked again, with an event of its own, since events are only
		// ever added, and the conversation waits for it as before, for the user to answer once more.
		again := pending[i]
		again.Seq, again.At = 0, time.Time{}
		s.addChatEvent(c.ID, again)
		s.setChatState(c.ID, store.ChatWaiting)
		s.chatChanged(c.ID)
		chatFail(w, err)
		return
	}
	// The approved plan is carried out out of plan mode, also when Claude Code starts again.
	if p.Tool == chat.PlanTool && in.Decision != agent.Deny && c.Permission == "plan" {
		if err := s.changeMode(c, s.afterPlan()); err != nil {
			log.Printf("conversation %s: leaving plan mode: %v", c.ID, err)
		}
		s.chatChanged(c.ID)
	}
	reply(w, http.StatusOK, s.chatOrZero(c.ID))
}

// answersTo are the user's answers to each question p asks, as Claude Code takes them: the label of the option picked,
// the labels of those picked joined by commas, or the user's own words.
func answersTo(p agent.PermissionAsked, given map[string]string) (map[string]string, error) {
	if p.Tool != chat.AskTool {
		return nil, fmt.Errorf("this asks to use %s, not questions: decide %s, %s or %s", p.Tool, agent.Allow, agent.AllowAlways, agent.Deny)
	}
	qs := chat.Questions(p.Input)
	out := make(map[string]string, len(qs))
	for _, q := range qs {
		a := clip(strings.TrimSpace(given[q.Question]), 2000)
		if a == "" {
			return nil, fmt.Errorf("say an answer to %q in answers", q.Question)
		}
		out[q.Question] = a
	}
	if len(out) == 0 {
		return nil, errors.New("kamar reads no question in what Claude asks")
	}
	return out, nil
}

// closeChat ends a conversation: its Claude Code stops, and it takes no more messages.
func (s *Server) closeChat(w http.ResponseWriter, r *http.Request) {
	defer s.lockChat(r.PathValue("id"))()
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	_ = s.Store.DropChatQueue(c.ID)
	if c.State != store.ChatClosed {
		s.setChatState(c.ID, store.ChatClosed)
	}
	// The copies of the files the user attached, kept to show them in the thread, go with it.
	s.dropFiles(c.ID)
	// Its Claude Code stops, and its worktree goes, where it runs, even when it no longer runs: on the computer once
	// it next asks.
	if c.Machine == "" {
		if h := s.chatHost(); h != nil {
			end := func() {
				if err := h.End(c.ID, c.Repo); err != nil {
					log.Printf("conversation %s: removing its worktree: %v", c.ID, err)
				}
			}
			// While kamar's server stops, the answer waits for it.
			if !s.chore(end) {
				end()
			}
		}
	} else {
		_ = s.Store.DropChatCommands(c.ID)
		data, _ := json.Marshal(map[string]string{"repo": c.Repo})
		if err := s.Store.QueueChatCommand(c.ID, c.Device, "close", data); err == nil {
			s.wakeWorker(c.Device)
		}
	}
	reply(w, http.StatusOK, s.chatOrZero(c.ID))
}

// renameChat gives a conversation the user's title, which Claude Code's no longer replaces.
func (s *Server) renameChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title string `json:"title"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	title := clip(strings.Join(strings.Fields(in.Title), " "), 120)
	if title == "" {
		fail(w, http.StatusBadRequest, errors.New("say the conversation's new title in title"))
		return
	}
	s.changeChat(w, r.PathValue("id"), func(id string) error { return s.Store.RenameChat(id, title) })
}

// chatEffort is an effort the user picked, one Claude Code takes, or none for its own.
func chatEffort(effort string) (string, error) {
	effort = strings.TrimSpace(effort)
	if effort != "" && !slices.Contains(config.Efforts, effort) {
		return "", fmt.Errorf("%q is no effort: say one of %s", effort, strings.Join(config.Efforts, ", "))
	}
	return effort, nil
}

// picked is the model and the effort the user had a running conversation go on with, in one change or several, until its
// Claude Code says which ones it goes on with.
type picked struct {
	model, effort string
	// modelKept and effortKept are the last ones Claude Code is known to have, which stay when it refuses others.
	modelKept, effortKept string
	// asked is what each request Claude Code has not answered yet asks for, by its id, and settings the id of the one
	// that asks which model and effort it goes on with, once it answered them all.
	asked    map[string]string
	settings string
}

// modelChat has a conversation go on with another model or effort: one that is not given stays, and an empty one is
// Claude Code's own. Its Claude Code takes them from its next answer on when it runs, and else as it starts for the next
// message.
func (s *Server) modelChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Model  *string `json:"model"`
		Effort *string `json:"effort"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	defer s.lockChat(id)()
	c, err := s.Store.GetChat(id)
	if err != nil {
		chatFail(w, err)
		return
	}
	model, effort := c.Model, c.Effort
	// Claude Code hears only of what changes.
	var newModel, newEffort *string
	if in.Model != nil {
		if model = clip(strings.TrimSpace(*in.Model), 80); model != c.Model {
			newModel = &model
		}
	}
	if in.Effort != nil {
		if effort, err = chatEffort(*in.Effort); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		if effort != c.Effort {
			newEffort = &effort
		}
	}
	if newModel == nil && newEffort == nil {
		reply(w, http.StatusOK, s.chatOrZero(id))
		return
	}
	// It is kept before Claude Code is asked, whose answer corrects it.
	if err := s.Store.SetChatModel(id, model, effort); err != nil {
		chatFail(w, err)
		return
	}
	if c.Running {
		request := "kamar-" + randomID()
		s.pick(id, c, request, newModel, newEffort)
		for _, line := range agent.ModelLines(request, newModel, newEffort) {
			if err := s.writeChat(c, line); err != nil {
				s.unpick(id)
				_ = s.Store.SetChatModel(id, c.Model, c.Effort)
				chatFail(w, err)
				return
			}
		}
	}
	s.chatChanged(id)
	reply(w, http.StatusOK, s.chatOrZero(id))
}

// modeChat changes the permission mode the conversation goes on in: Claude Code hears of it at once when it runs, and
// starts in it when it starts again.
func (s *Server) modeChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Mode string `json:"mode"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !slices.Contains(config.PermissionModes, in.Mode) {
		fail(w, http.StatusBadRequest, fmt.Errorf("%q is no permission mode: say one of %s", in.Mode, strings.Join(config.PermissionModes, ", ")))
		return
	}
	id := r.PathValue("id")
	defer s.lockChat(id)()
	c, err := s.Store.GetChat(id)
	if err != nil {
		chatFail(w, err)
		return
	}
	if in.Mode == c.Permission {
		reply(w, http.StatusOK, s.chatOrZero(id))
		return
	}
	if err := s.changeMode(c, in.Mode); err != nil {
		chatFail(w, err)
		return
	}
	s.chatChanged(id)
	reply(w, http.StatusOK, s.chatOrZero(id))
}

// fastChat turns the fast mode of the conversation's Claude Code on or off, when it has one.
func (s *Server) fastChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On bool `json:"on"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	defer s.lockChat(id)()
	c, err := s.Store.GetChat(id)
	if err != nil {
		chatFail(w, err)
		return
	}
	if !c.Running {
		chatFail(w, chat.ErrNotRunning)
		return
	}
	if _, ok := s.fast.Load(id); !ok {
		reply(w, http.StatusConflict, map[string]string{"code": "no_fast_mode", "error": "this conversation's Claude Code has no fast mode"})
		return
	}
	if err := s.writeChat(c, agent.FastLine("kamar-"+randomID()+"-fast", in.On)); err != nil {
		chatFail(w, err)
		return
	}
	// Claude Code says how it stands at the end of each turn, which corrects this.
	state := "off"
	if in.On {
		state = "on"
	}
	s.fast.Store(id, state)
	s.chatChanged(id)
	reply(w, http.StatusOK, s.chatOrZero(id))
}

// modeAsked is a change of permission mode Claude Code has not answered yet: the conversation, and the mode it was in.
type modeAsked struct{ chat, was string }

// changeMode keeps the permission mode the conversation goes on in, and asks a running Claude Code for it: tookMode puts
// back the one it was in if Claude Code does not take it.
func (s *Server) changeMode(c store.ClaudeChat, mode string) error {
	if err := s.Store.SetChatPermission(c.ID, mode); err != nil {
		return err
	}
	if !c.Running {
		return nil
	}
	request := "kamar-" + randomID()
	s.modes.Store(request+agent.ModeRequest, modeAsked{chat: c.ID, was: c.Permission})
	if err := s.writeChat(c, agent.ModeLine(request, mode)); err != nil {
		s.modes.Delete(request + agent.ModeRequest)
		_ = s.Store.SetChatPermission(c.ID, c.Permission)
		return err
	}
	return nil
}

// tookMode has the conversation go back to the mode it was in, and say why, when Claude Code did not take the one asked.
func (s *Server) tookMode(id string, a chat.Answer) {
	v, ok := s.modes.LoadAndDelete(a.Request)
	if !ok || a.Refused == "" {
		return
	}
	asked := v.(modeAsked)
	if asked.chat != id {
		return
	}
	if err := s.Store.SetChatPermission(id, asked.was); err != nil {
		log.Printf("conversation %s: putting back its permission mode: %v", id, err)
		return
	}
	s.addChatEvent(id, chat.Event{Kind: chat.Notice, Code: chat.NoticeModeKept, Text: a.Refused})
	s.chatChanged(id)
}

// afterPlan is the permission mode a conversation goes on in once the user approves the plan it made in plan mode: the
// one conversations start in, or asking before acting when that is plan mode too.
func (s *Server) afterPlan() string {
	if mode := s.chatConfig().Mode(); mode != "plan" {
		return mode
	}
	return "manual"
}

// pick keeps that Claude Code is asked, as request, for what the user picked for the running conversation c: nil for
// what stays. What it has not answered of earlier changes is still to come.
func (s *Server) pick(id string, c store.ClaudeChat, request string, model, effort *string) {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	p := s.drafts.picked[id]
	if p == nil {
		p = &picked{model: c.Model, effort: c.Effort, modelKept: c.Model, effortKept: c.Effort, asked: map[string]string{}}
		if s.drafts.picked == nil {
			s.drafts.picked = map[string]*picked{}
		}
		s.drafts.picked[id] = p
	}
	// What it was asked to say before this change no longer holds.
	p.settings = ""
	if model != nil {
		p.model, p.asked[request+agent.ModelRequest] = *model, *model
	}
	if effort != nil {
		p.effort, p.asked[request+agent.EffortRequest] = *effort, *effort
	}
}

// unpick forgets what the user picked for a conversation.
func (s *Server) unpick(id string) {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	delete(s.drafts.picked, id)
}

// tookModel keeps the model and the effort a conversation's Claude Code says it goes on with after the user picked
// others, and has the conversation say which of them it did not take.
func (s *Server) tookModel(id string, a chat.Answer) {
	s.drafts.mu.Lock()
	p := s.drafts.picked[id]
	if p == nil {
		s.drafts.mu.Unlock()
		return
	}
	why, next := a.Refused, ""
	if value, ok := p.asked[a.Request]; ok {
		delete(p.asked, a.Request)
		// One refused after the user picked another leaves that one.
		now, kept := &p.model, &p.modelKept
		if strings.HasSuffix(a.Request, agent.EffortRequest) {
			now, kept = &p.effort, &p.effortKept
		}
		if a.Refused == "" {
			*kept = value
		} else if *now == value {
			*now = *kept
		}
		if len(p.asked) == 0 {
			next = "kamar-" + randomID()
			p.settings = next + agent.SettingsRequest
		}
	} else if a.Request != "" && a.Request == p.settings {
		delete(s.drafts.picked, id)
		if a.Refused != "" {
			// One that cannot say it goes on with what it was asked for.
			s.drafts.mu.Unlock()
			return
		}
		if a.Model != "" {
			p.model = a.Model
		}
		if p.effort != "" && a.Effort != p.effort {
			goesOn := a.Effort
			if goesOn == "" {
				goesOn = "its own"
			}
			why = fmt.Sprintf("Claude Code goes on with the effort %s, not %s", goesOn, p.effort)
			p.effort = a.Effort
		}
	} else {
		s.drafts.mu.Unlock()
		return
	}
	err := s.Store.SetChatModel(id, p.model, p.effort)
	s.drafts.mu.Unlock()
	if err != nil {
		log.Printf("conversation %s: keeping its model: %v", id, err)
		return
	}
	if why != "" {
		s.addChatEvent(id, chat.Event{Kind: chat.Notice, Code: chat.NoticeModelKept, Text: why})
	}
	s.chatChanged(id)
	if next != "" {
		if c, err := s.Store.GetChat(id); err == nil {
			_ = s.writeChat(c, agent.SettingsLine(next))
		}
	}
}

// commandsFlag names the flag with the commands Claude Code last said it takes on a computer, none for kamar's server, in
// a repository: each computer has skills of its own.
func commandsFlag(machine, repo string) string { return "chat-commands:" + machine + ":" + repo }

// keepCommands keeps what the user can call with a slash where the conversation id runs, for the apps to offer it also
// before a conversation starts there.
func (s *Server) keepCommands(id string, commands []chat.Command) {
	c, err := s.Store.GetChat(id)
	if err != nil {
		return
	}
	data, err := json.Marshal(commands)
	if err != nil {
		return
	}
	name := commandsFlag(c.Machine, c.Repo)
	if was, _, err := s.Store.Flag(name); err == nil && was == string(data) {
		return
	}
	if err := s.Store.SetFlag(name, string(data)); err != nil {
		log.Printf("conversation %s: keeping its commands: %v", id, err)
	}
}

// modelsFlag names the flag with the models an agent of the Agent Client Protocol last said it offers on a computer,
// none for kamar's server: each has the agent's own version and account.
func modelsFlag(machine, provider string) string { return "chat-models:" + machine + ":" + provider }

// keepModels keeps the models the agent of the conversation id offers, for the apps to offer them before a conversation
// with that agent starts.
func (s *Server) keepModels(id string, models []chat.AgentModel) {
	c, err := s.Store.GetChat(id)
	if err != nil {
		return
	}
	data, err := json.Marshal(models)
	if err != nil {
		return
	}
	name := modelsFlag(c.Machine, c.Provider)
	if was, _, err := s.Store.Flag(name); err == nil && was == string(data) {
		return
	}
	if err := s.Store.SetFlag(name, string(data)); err != nil {
		log.Printf("conversation %s: keeping its agent's models: %v", id, err)
	}
}

// chatModels are the models the agent of provider last said it offers where a new conversation would start, or none
// while it has said none there.
func (s *Server) chatModels(w http.ResponseWriter, r *http.Request) {
	provider := r.URL.Query().Get("provider")
	if _, ok := chat.ACPAgents[provider]; !ok {
		fail(w, http.StatusBadRequest, fmt.Errorf("kamar knows the models of no provider %q", provider))
		return
	}
	for _, machine := range s.chatPlaces() {
		if said, _, err := s.Store.Flag(modelsFlag(machine, provider)); err == nil && said != "" {
			reply(w, http.StatusOK, json.RawMessage(said))
			return
		}
	}
	reply(w, http.StatusOK, []chat.AgentModel{})
}

// chatCommands are the commands and skills Claude Code takes, as it last said, where the conversation chat names runs, or
// else where a new one on the repository repo names would: those of no repository while it has said none in that one, and
// none rather than another computer's, whose skills it may not have. A conversation with another agent, or a new one
// with the provider named, has none of them.
func (s *Server) chatCommands(w http.ResponseWriter, r *http.Request) {
	var source string
	var machines []string
	if id := r.URL.Query().Get("chat"); id != "" {
		c, err := s.Store.GetChat(id)
		if err != nil {
			chatFail(w, err)
			return
		}
		if c.Provider != "" && c.Provider != store.DefaultProvider {
			reply(w, http.StatusOK, []chat.Command{})
			return
		}
		source, machines = c.Repo, []string{c.Machine}
	} else if p := r.URL.Query().Get("provider"); p != "" && p != store.DefaultProvider {
		reply(w, http.StatusOK, []chat.Command{})
		return
	} else {
		var err error
		if source, err = s.chatRepo(r.URL.Query().Get("repo")); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		machines = s.chatPlaces()
	}
	for _, repo := range []string{source, ""} {
		for _, machine := range machines {
			if said, _, err := s.Store.Flag(commandsFlag(machine, repo)); err == nil && said != "" {
				reply(w, http.StatusOK, json.RawMessage(said))
				return
			}
		}
	}
	reply(w, http.StatusOK, []chat.Command{})
}

// chatPlaces are the names of the computers a new conversation may start on, none for kamar's server: the one it would
// go to now, or any of them while none has room for it.
func (s *Server) chatPlaces() []string {
	if m, err := s.placeChat(""); err == nil {
		return []string{m.Name}
	}
	ms, err := s.Store.Machines()
	if err != nil {
		log.Printf("reading the computers: %v", err)
	}
	var names []string
	for _, m := range ms {
		names = append(names, m.Name)
	}
	return append(names, "")
}

// pinChat keeps a conversation above the others in the list, or lets it go back among them.
func (s *Server) pinChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Pinned bool `json:"pinned"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.changeChat(w, r.PathValue("id"), func(id string) error { return s.Store.SetChatPinned(id, in.Pinned) })
}

// archiveChat takes a conversation out of the list, kept whole for the list of archived ones, or puts it back. It does
// not stop its Claude Code, as closing does, unless its worktree goes: one that holds nothing of the user's goes, and
// comes back with the next message, and one that does stays, and the conversation says what it holds.
func (s *Server) archiveChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Archived bool `json:"archived"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.changeChat(w, r.PathValue("id"), func(id string) error {
		if err := s.Store.SetChatArchived(id, in.Archived); err != nil || in.Archived {
			return err
		}
		if err := s.dropTidy(id); err != nil {
			return err
		}
		return s.Store.SetChatWorktreeLeft(id, nil)
	})
	id := r.PathValue("id")
	turn := s.chatTurn(id)
	if turn.TryLock() {
		defer turn.Unlock()
		s.tidyChat(id)
		return
	}
	// Somebody starts or ends a turn there, which may take long: the answer does not wait for it.
	s.chore(func() {
		defer s.lockChat(id)()
		s.tidyChat(id)
	})
}

// changeChat makes a change to how the list shows a conversation and tells the apps.
func (s *Server) changeChat(w http.ResponseWriter, id string, change func(id string) error) {
	if err := change(id); err != nil {
		chatFail(w, err)
		return
	}
	s.chatChanged(id)
	reply(w, http.StatusOK, s.chatOrZero(id))
}

// continueChat goes on, on kamar's server, with a conversation that ran on one of the user's computers: a new one
// starts there with what was said in it.
func (s *Server) continueChat(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	if c.Machine == "" {
		fail(w, http.StatusBadRequest, errors.New("this conversation runs on kamar's server already"))
		return
	}
	if err := s.serverRoom(); err != nil {
		chatFail(w, err)
		return
	}
	events, err := s.chatEvents(c.ID, 0, 100000)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	n, err := s.Store.AddChat(store.ClaudeChat{Title: c.Title, Repo: c.Repo, Model: c.Model, Effort: c.Effort, Permission: c.Permission, Follows: c.ID,
		Provider: c.Provider, Worktree: c.Worktree, Base: c.Base})
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.startChat(r.Context(), n); err != nil {
		s.forgetChat(n)
		chatFail(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	// What waited in its queue goes on in the new one, held until Claude reads where it stands.
	_ = s.Store.HoldChatQueue(n.ID, true)
	if err := s.Store.MoveChatQueue(c.ID, n.ID); err == nil {
		s.chatChanged(c.ID)
	}
	if err := s.sayToChat(r.Context(), n.ID, summarize(c, events), nil); err != nil {
		chatFail(w, err)
		return
	}
	reply(w, http.StatusCreated, s.chatOrZero(n.ID))
}

// forkChat starts a conversation that goes on from another one as it stood after the event seq, or as it stands when
// seq is 0: on the same computer, with the same repository and model, and told what was said until then.
func (s *Server) forkChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Seq int64 `json:"seq"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	events, err := s.chatEvents(c.ID, 0, 100000)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	events = upTo(events, in.Seq)
	if len(events) == 0 {
		fail(w, http.StatusBadRequest, errors.New("the conversation has nothing to go on from up to there"))
		return
	}
	where := c.Machine
	if where == "" {
		where = "server"
	}
	m, err := s.placeChat(where)
	if err != nil {
		chatFail(w, err)
		return
	}
	n, err := s.Store.AddChat(store.ClaudeChat{Title: clip("Fork: "+c.Title, 200), Machine: m.Name, Device: m.Device, Repo: c.Repo, Model: c.Model,
		Effort: c.Effort, Permission: c.Permission, Provider: c.Provider, Worktree: c.Worktree, Base: c.Base})
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.startChat(r.Context(), n); err != nil {
		s.forgetChat(n)
		chatFail(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	said := "This conversation is a fork of another one, from a point the user chose: what came after it is not here, " +
		"and the files are as the repository has them now. Below is what was said and done until then, the oldest first. " +
		"Read it, say in a line where it stands, and wait for the user.\n" + transcript(events)
	if err := s.sayToChat(r.Context(), n.ID, said, nil); err != nil {
		chatFail(w, err)
		return
	}
	reply(w, http.StatusCreated, s.chatOrZero(n.ID))
}

// upTo is the events of a conversation until seq, all of them when seq is 0.
func upTo(events []chat.Event, seq int64) []chat.Event {
	if seq <= 0 {
		return events
	}
	for i, e := range events {
		if e.Seq > seq {
			return events[:i]
		}
	}
	return events
}

// summarize is what the conversation that goes on from c is told of it: what was said and done in it, the latest
// part when it is long.
func summarize(c store.ClaudeChat, events []chat.Event) string {
	return fmt.Sprintf("This conversation goes on from another one, which ran on the computer %s and cannot go on there: "+
		"that computer went off or is out of reach, and what it changed on its disk is not here. Below is what was said "+
		"and done in it, the oldest first. Read it, say in a few lines where it stands, and wait for the user.\n%s", c.Machine, transcript(events))
}

// transcript is what was said and done in a conversation, in plain text, the latest part when it is long.
func transcript(events []chat.Event) string {
	var b strings.Builder
	for _, e := range events {
		if e.Parent != "" {
			continue
		}
		switch e.Kind {
		case chat.User:
			fmt.Fprintf(&b, "\nUser: %s\n", e.Text)
			for _, f := range e.Files {
				fmt.Fprintf(&b, "(the user attached %s, which is not here)\n", f.Name)
			}
		case chat.Text:
			fmt.Fprintf(&b, "\nClaude: %s\n", e.Text)
		case chat.ToolUse:
			fmt.Fprintf(&b, "(Claude used %s: %s)\n", e.Tool, clip(string(e.Input), 300))
		case chat.ToolResult:
			if e.IsError {
				fmt.Fprintf(&b, "(it failed: %s)\n", clip(e.Text, 300))
			}
		}
	}
	said := b.String()
	if r := []rune(said); len(r) > 20000 {
		said = "…" + string(r[len(r)-20000:])
	}
	return said
}

// chatStream streams a conversation's events after the seq asked for, as they happen: each event as event, the
// fragments of what Claude writes among them, and the conversation as chat whenever it changes how it stands. In the
// middle of an answer, what Claude wrote so far comes as draft after the kept events, and then only the fragments that
// follow the latest event sent: the earlier ones are in it already. It comes again when a subagent does something
// meanwhile. An app that does not ask for what subagents write has after count from the latest event it got.
func (s *Server) chatStream(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, errors.New("this connection cannot stream"))
		return
	}
	s.drafts.mu.Lock()
	events, stop := s.feed(c.ID).Subscribe()
	var now draft
	if d := s.drafts.of[c.ID]; d != nil {
		now = d.movedTo(d.After)
	}
	s.drafts.mu.Unlock()
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	// A proxy in between, such as Cloudflare's, must neither compress nor hold the stream: either would show it in bursts.
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	fmt.Fprint(w, "retry: 3000\n\n")
	send := func(e Event) bool {
		data, err := json.Marshal(e)
		if err != nil {
			return true
		}
		_, err = fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
		return err == nil
	}
	if !send(Event{Type: "chat", Data: s.viewChat(c)}) {
		return
	}
	last, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	whole := asksSubagents(r)
	// shown is the latest event the app got, and last the latest there was for it, shown or not.
	shown := last
	for {
		page, err := s.chatEvents(c.ID, last, 500)
		if err != nil {
			return
		}
		for _, e := range page {
			last = e.Seq
			if !whole && ofSubagent(e) {
				continue
			}
			if !send(Event{Type: "event", Data: e}) {
				return
			}
			shown = e.Seq
		}
		if len(page) < 500 {
			break
		}
	}
	if len(now.Parts) > 0 && now.After == last && !send(Event{Type: "draft", Data: now.movedTo(shown)}) {
		return
	}
	beat := time.NewTicker(20 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-events:
			switch d := e.Data.(type) {
			case chat.Event:
				switch {
				case d.Seq > 0 && d.Seq <= last:
					continue
				case d.Seq > 0:
					last = d.Seq
					if !whole && ofSubagent(d) {
						continue
					}
					shown = d.Seq
				case d.Kind == chat.Delta:
					if d.After != last {
						continue
					}
					d.After = shown
					e.Data = d
				}
			case draft:
				if d.After != last {
					continue
				}
				e.Data = d.movedTo(shown)
			}
			if !send(e) {
				return
			}
		case <-beat.C:
			if _, err := fmt.Fprint(w, ": beat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// workChat is the conversation of the request's path, when the device that asks runs it.
func (s *Server) workChat(w http.ResponseWriter, r *http.Request) (store.ClaudeChat, bool) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return c, false
	}
	if c.Device != d.ID {
		fail(w, http.StatusForbidden, fmt.Errorf("conversation %s runs elsewhere", c.ID))
		return c, false
	}
	return c, true
}

// pollChats hands a computer what it is to do with its conversations, waiting up to the seconds it asks for some.
// What it says runs there settles what kamar thought did: a conversation it no longer runs, as when kamar worker
// restarted, ended.
func (s *Server) pollChats(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	var in struct {
		Running []string `json:"running"`
		Wait    int      `json:"wait"`
		// Takes says what the computer's kamar worker takes besides what every one does, such as say.
		Takes []string `json:"takes"`
		// AccountFolder is the folder of the Claude account of its conversations it last heard Settings name, and
		// TasksFolder that of its tasks.
		AccountFolder *string `json:"account_folder"`
		TasksFolder   *string `json:"tasks_folder"`
		// PaidSum is what it last got of the accounts paid by use it runs with.
		PaidSum string `json:"paid_sum"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	if s.chatTakes == nil {
		s.chatTakes = map[string][]string{}
	}
	s.chatTakes[d.ID] = in.Takes
	s.mu.Unlock()
	thought, err := s.Store.RunningChats(d.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	for _, c := range thought {
		if slices.Contains(in.Running, c.ID) {
			continue
		}
		if _, waiting, err := s.Store.UntakenChatStart(c.ID); err != nil || waiting {
			continue
		}
		s.chatEnded(c.ID, chat.EndFailed, d.Name+" no longer runs it")
	}
	// What the computer runs that kamar no longer has it run, as a conversation left to read only while the computer
	// was out of reach, it closes; one still open that kamar took for ended, as when the computer took its start
	// before kamar marked it running, it runs there again.
	var strays []store.ChatCommand
	for _, id := range in.Running {
		if slices.ContainsFunc(thought, func(c store.ClaudeChat) bool { return c.ID == id }) {
			continue
		}
		c, err := s.Store.GetChat(id)
		if err == nil && c.State != store.ChatClosed && !c.Lost && c.Device == d.ID {
			if s.Store.SetChatRunning(id, true) == nil {
				continue
			}
		}
		var data json.RawMessage
		if err == nil {
			data, _ = json.Marshal(map[string]string{"repo": c.Repo})
		}
		strays = append(strays, store.ChatCommand{Chat: id, Kind: "close", Data: data})
	}
	// A kamar worker from before worktrees would drop the order to tidy one: it waits for the computer to update kamar.
	var later []string
	if !slices.Contains(in.Takes, "worktree") {
		later = append(later, "tidy")
	}
	deadline := time.Now().Add(time.Duration(min(max(in.Wait, 0), 25)) * time.Second)
	for {
		woken := s.workerWoken(d.ID)
		cmds, err := s.Store.TakeChatCommands(d.ID, chatPollBytes, later...)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		cmds = append(strays, cmds...)
		s.lendGitHub(r.Context(), cmds)
		folder, err := s.chatFolderFor(d.ID)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		var orders []account.Order
		moved := false
		if slices.Contains(in.Takes, "account") {
			orders, moved = s.takeOrders(d.ID), !sameFolder(folder, in.AccountFolder)
		}
		var tasks *string
		if slices.Contains(in.Takes, takesTasks) {
			if machine, err := s.machineOf(d.ID); err == nil && machine != "" {
				tasks = s.tasksFolderFor(machine)
			}
			moved = moved || !sameFolder(tasks, in.TasksFolder)
		}
		paid, sum := []account.Paid{}, ""
		if slices.Contains(in.Takes, takesPaid) {
			if machine, err := s.machineOf(d.ID); err == nil && machine != "" {
				paid = s.paidFor(machine)
				sum = paidSum(paid)
			}
			moved = moved || sum != in.PaidSum
		}
		if len(cmds) > 0 || len(orders) > 0 || moved || !time.Now().Before(deadline) {
			reply(w, http.StatusOK, map[string]any{"commands": cmds, "account_folder": folder, "account_orders": orders, "tasks_folder": tasks,
				"paid_accounts": paid, "paid_sum": sum, "github_at": config.GitHubNow()})
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-woken:
		case <-time.After(time.Until(deadline)):
		}
	}
}

// lendGitHub gives each command that starts a conversation in a repository the GitHub token to clone it with, and each
// that pushes a conversation's branch the one to push it with, as it is handed, so that the token is never kept in the
// store.
func (s *Server) lendGitHub(ctx context.Context, cmds []store.ChatCommand) {
	for i, cmd := range cmds {
		var lent any
		switch cmd.Kind {
		case "start":
			var spec chat.Spec
			if json.Unmarshal(cmd.Data, &spec) != nil || spec.Repo == "" {
				continue
			}
			spec.GitHub = s.tokenFor(ctx, spec.Repo)
			lent = spec
		case "git":
			var o chat.GitOrder
			if json.Unmarshal(cmd.Data, &o) != nil || o.Op != chat.GitPush {
				continue
			}
			o.Token = s.tokenFor(ctx, o.URL)
			lent = o
		default:
			continue
		}
		if data, err := json.Marshal(lent); err == nil {
			cmds[i].Data = data
		}
	}
}

// workChatLines takes the lines a conversation's Claude Code wrote on the computer that runs it.
func (s *Server) workChatLines(w http.ResponseWriter, r *http.Request) {
	c, ok := s.workChat(w, r)
	if !ok {
		return
	}
	var in struct {
		Lines []json.RawMessage `json:"lines"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("the request's JSON: %v", err))
		return
	}
	for _, line := range in.Lines {
		s.chatLine(c.ID, line)
	}
	reply(w, http.StatusOK, map[string]any{})
}

// workChatEnded takes that a conversation's Claude Code ended on the computer that ran it, why, and how it failed.
func (s *Server) workChatEnded(w http.ResponseWriter, r *http.Request) {
	c, ok := s.workChat(w, r)
	if !ok {
		return
	}
	var in struct {
		Why   string `json:"why"`
		Error string `json:"error"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if _, waiting, err := s.Store.UntakenChatStart(c.ID); err == nil && waiting {
		s.subagentsCut(c.ID)
		reply(w, http.StatusOK, map[string]any{})
		return
	}
	if in.Why == "" {
		in.Why = chat.EndFailed
	}
	s.chatEnded(c.ID, in.Why, clip(in.Error, 4000))
	reply(w, http.StatusOK, map[string]any{})
}

// settleChats readies the conversations of kamar's server as it starts: none runs, since their Claude Code ended
// with the kamar serve before, and one cut in the middle of a turn says so. The worktrees of those archived that it had
// yet to tidy it tidies now.
func (s *Server) settleChats() {
	cs, err := s.Store.RunningChats("")
	if err != nil {
		return
	}
	for _, c := range cs {
		_ = s.Store.SetChatRunning(c.ID, false)
		s.subagentsCut(c.ID)
		if c.State.InTurn() {
			_ = s.Store.HoldChatQueue(c.ID, true)
			s.addChatEvent(c.ID, chat.Event{Kind: chat.Notice, Code: chat.NoticeRestarted})
			s.setChatState(c.ID, store.ChatIdle)
		}
	}
	s.chore(s.tidyLeft)
}

// watchChats looks every so often at the conversations that run on the user's computers: one whose computer went
// off is left to read only, to go on on kamar's server, and one its computer did not start in time waits for the
// user again. It also sends what waits in the queues for a place to run.
func (s *Server) watchChats(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		s.checkChats(time.Now())
		go s.goOnWithQueues()
	}
}

func (s *Server) checkChats(now time.Time) {
	cs, err := s.Store.RunningRemoteChats()
	if err != nil {
		return
	}
	for _, c := range cs {
		m, ok := s.machineNamed(c.Machine)
		if !ok || !m.Online(now) {
			if s.Store.SetChatLost(c.ID) == nil {
				s.dropFiles(c.ID)
				_ = s.Store.DropChatCommands(c.ID)
				s.subagentsCut(c.ID)
				s.addChatEvent(c.ID, chat.Event{Kind: chat.Notice, Code: chat.NoticeLost, Text: c.Machine})
				s.chatChanged(c.ID)
			}
			continue
		}
		if since, waiting, err := s.Store.UntakenChatStart(c.ID); err == nil && waiting && now.Sub(since) > chatStartPatience {
			_ = s.Store.DropChatCommands(c.ID)
			_ = s.Store.SetChatRunning(c.ID, false)
			s.addChatEvent(c.ID, chat.Event{Kind: chat.Notice, Code: chat.NoticeNotStarted, Text: c.Machine + " did not start it"})
			s.turnEnded(c.ID, false)
		}
	}
}
