package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// Sessions: conversations with a Claude Code of the user's in a worktree of its own, on kamar's server or on one of
// the user's computers, outside Strange and the queue.

// SessionRunner runs sessions where kamar's server keeps them: the factory.
type SessionRunner interface {
	Session(ctx context.Context, t factory.SessionTurn) (factory.SessionResult, error)
	PublishSession(ctx context.Context, t factory.SessionTurn, title, body string, p factory.Publisher) (github.Opened, error)
	DiscardSession(ctx context.Context, t factory.SessionTurn) error
	// Cleanup removes a task's worktree and branch on kamar's server.
	Cleanup(ctx context.Context, source, id string) error
}

// sessionState is how a session's branch stands after its last turn.
type sessionState struct {
	Files    []repo.Change `json:"files"`
	Commits  []repo.Made   `json:"commits"`
	DiffStat string        `json:"diffstat,omitempty"`
}

// ClaimedTurn is a turn of a session a computer is to run: talk to its agent, or, as Action says, publish its branch
// or discard it.
type ClaimedTurn struct {
	Seq       int64             `json:"seq"`
	Action    string            `json:"action,omitempty"`
	Session   string            `json:"session"`
	Message   int               `json:"message"`
	Source    string            `json:"source"`
	Base      string            `json:"base,omitempty"`
	Text      string            `json:"text,omitempty"`
	Resume    string            `json:"resume,omitempty"`
	Model     string            `json:"model,omitempty"`
	Effort    string            `json:"effort,omitempty"`
	Untrusted bool              `json:"untrusted,omitempty"`
	Setup     string            `json:"setup,omitempty"`
	Secrets   map[string]string `json:"secrets,omitempty"`
	GitHub    string            `json:"github,omitempty"`
	Author    string            `json:"author,omitempty"`
	Title     string            `json:"title,omitempty"`
	Body      string            `json:"body,omitempty"`
}

// TurnDone is how a computer says a session's turn ended.
type TurnDone struct {
	Error    string          `json:"error,omitempty"`
	Session  string          `json:"session_id,omitempty"`
	Model    string          `json:"model,omitempty"`
	Texts    []string        `json:"texts,omitempty"`
	Tools    []strange.Used  `json:"tools,omitempty"`
	Base     string          `json:"base,omitempty"`
	Branch   string          `json:"branch,omitempty"`
	State    json.RawMessage `json:"state,omitempty"`
	PR       string          `json:"pr,omitempty"`
	Stopped  bool            `json:"stopped,omitempty"`
	Discards bool            `json:"discarded,omitempty"`
}

// startSession opens a session on a repository, from its base branch, a branch or a pull request, on kamar's server or
// one of the user's computers, with what the user says first.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Repo    string `json:"repo"`
		Base    string `json:"base"`
		Pull    string `json:"pull"`
		Machine string `json:"machine"`
		Model   string `json:"model"`
		Effort  string `json:"effort"`
		Text    string `json:"text"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		fail(w, http.StatusBadRequest, errors.New("say what the session is for"))
		return
	}
	if s.Config == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("kamar has no repositories"))
		return
	}
	cfg := s.Config.Get()
	var source string
	if s.Tools != nil {
		rp, err := s.Tools.Configured(r.Context(), in.Repo)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		source = rp.Source
		if in.Base == "" {
			in.Base = rp.Base
		}
	} else {
		for _, rp := range cfg.Repos {
			if strings.EqualFold(rp.Source, in.Repo) || strings.EqualFold(repo.Name(rp.Source), in.Repo) {
				source = rp.Source
				if in.Base == "" {
					in.Base = rp.Base
				}
			}
		}
	}
	if source == "" {
		fail(w, http.StatusBadRequest, fmt.Errorf("kamar does not follow a repository %q", in.Repo))
		return
	}
	untrusted := false
	if in.Pull != "" {
		p, err := s.pullOf(in.Pull)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		in.Base, untrusted = p.Pull.Head, p.TaskID == ""
	}
	if err := checkModel(in.Model, in.Effort); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	machine := strings.TrimSpace(in.Machine)
	if strings.EqualFold(machine, "server") {
		machine = ""
	}
	c, err := s.Store.AddConversation(store.Conversation{Kind: store.Session, Title: clip(firstLineOf(text), 60), Model: in.Model, Effort: in.Effort,
		Project: cfg.ProjectOf(source), Source: source, Base: in.Base, Machine: machine, Untrusted: untrusted})
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if _, err := s.sayToSession(c, text); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusCreated, s.line(c, nil))
}

func firstLineOf(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

// pullOf finds a pull request kamar follows by owner/name#number.
func (s *Server) pullOf(ref string) (store.Pull, error) {
	name, n, ok := strings.Cut(ref, "#")
	number, err := strconv.Atoi(n)
	if !ok || err != nil {
		return store.Pull{}, fmt.Errorf("say the pull request as owner/name#number, not %q", ref)
	}
	pulls, err := s.Store.Pulls(name, false, 5000)
	if err != nil {
		return store.Pull{}, err
	}
	for _, p := range pulls {
		if p.Pull.Number == number {
			return p, nil
		}
	}
	return store.Pull{}, fmt.Errorf("kamar does not follow %s", ref)
}

// sayToSession keeps what the user says and has the session's agent answer: on kamar's server, in a turn of its
// own, or on the computer it runs on, which takes the turn when it next asks for work. While the agent works, it
// reads what the user says in the same turn, or in the next one if that turn ends first; steered says so.
func (s *Server) sayToSession(c store.Conversation, text string) (steered bool, err error) {
	msg, err := s.Store.AddMessage(c.ID, store.Message{Role: store.User, Text: text})
	if err != nil {
		return false, err
	}
	if s.isBusy(c.ID) {
		return true, s.Store.SteerSession(c.ID, msg.Seq, text)
	}
	if err := s.runSessionTurn(c, msg.Seq, text); errors.Is(err, strange.ErrBusy) {
		return true, s.Store.SteerSession(c.ID, msg.Seq, text)
	} else if err != nil {
		return false, err
	}
	return false, nil
}

// runSessionTurn starts a turn of a session's agent with text, where the session runs.
func (s *Server) runSessionTurn(c store.Conversation, seq int, text string) error {
	if c.Machine != "" {
		if s.isBusy(c.ID) {
			return strange.ErrBusy
		}
		if _, err := s.Store.QueueSessionTurn(c.ID, seq, text, c.Machine, ""); err != nil {
			return err
		}
		s.beginRemoteTurn(c.ID)
		return nil
	}
	if s.Sessions == nil {
		return errors.New("this kamar runs no sessions")
	}
	inbox := func() []string {
		said, _ := s.Store.TakeSessionMessages(c.ID)
		texts := make([]string, len(said))
		for k, m := range said {
			texts[k] = m.Text
		}
		return texts
	}
	if !s.turnThen(c.ID, func(ctx context.Context, on func(agent.Event)) error {
		var texts []string
		var used []strange.Used
		model := ""
		res, err := s.Sessions.Session(ctx, factory.SessionTurn{ID: c.ID, Source: c.Source, Base: c.Base, Text: text, Resume: c.Session,
			Model: c.Model, Effort: c.Effort, Seq: seq, Untrusted: c.Untrusted, Setup: s.setupFor(c.Source), Secrets: s.secretsFor(c.Source),
			Inbox: inbox, OnEvent: func(e agent.Event) {
				collect(e, &texts, &used, &model)
				on(e)
			}})
		done := TurnDone{Session: res.Agent.SessionID, Model: model, Texts: texts, Tools: used, Base: res.Base, Branch: res.Branch}
		if err != nil {
			done.Error = err.Error()
			if errors.Is(ctx.Err(), context.Canceled) {
				done.Stopped, done.Error = true, ""
			}
		}
		state, _ := json.Marshal(sessionState{Files: res.Changes, Commits: res.Log, DiffStat: res.DiffStat})
		done.State = state
		s.endTurnOfSession(c.ID, done)
		return err
	}, func() { s.goOnSession(c.ID) }) {
		return strange.ErrBusy
	}
	return nil
}

// goOnSession starts a session's next turn with what the user said that its agent did not get to read in the last.
func (s *Server) goOnSession(id string) {
	said, err := s.Store.TakeSessionMessages(id)
	if err != nil || len(said) == 0 {
		return
	}
	texts := make([]string, len(said))
	for k, m := range said {
		texts[k] = m.Text
	}
	c, err := s.Store.GetConversation(id)
	if err == nil {
		err = s.runSessionTurn(c, said[0].Message, strings.Join(texts, "\n\n"))
	}
	if errors.Is(err, strange.ErrBusy) {
		for _, m := range said {
			_ = s.Store.SteerSession(id, m.Message, m.Text)
		}
	} else if err != nil {
		log.Printf("session %s: going on with what the user said: %v", id, err)
	}
}

// collect keeps what a session's agent says and the tools it uses, as Strange's turns do.
func collect(e agent.Event, texts *[]string, used *[]strange.Used, model *string) {
	if e.Type == "system" && e.Subtype == "init" {
		var init struct{ Model string }
		if json.Unmarshal(e.Raw, &init) == nil {
			*model = init.Model
		}
	}
	for _, p := range strange.Parts(e) {
		if p.Text != "" {
			*texts = append(*texts, p.Text)
		}
		if p.Tool != "" {
			*used = append(*used, strange.Used{Tool: p.Tool, Input: p.Input})
		}
	}
}

// endTurnOfSession keeps how a session's turn ended: what the agent said, its session, and how its branch stands.
func (s *Server) endTurnOfSession(id string, d TurnDone) {
	if reply := strings.TrimSpace(strings.Join(d.Texts, "\n\n")); reply != "" {
		m := store.Message{Role: store.Agent, Text: reply, Model: d.Model}
		if len(d.Tools) > 0 {
			m.Tools, _ = json.Marshal(d.Tools)
		}
		_, _ = s.Store.AddMessage(id, m)
	}
	if d.Session != "" {
		_ = s.Store.SetSession(id, d.Session)
	}
	if d.Branch != "" {
		_ = s.Store.SetSessionState(id, d.Base, d.Branch, d.State)
	}
	if d.PR != "" {
		_ = s.Store.SetSessionPR(id, d.PR)
	}
	switch {
	case d.Stopped:
		_, _ = s.Store.AddMessage(id, store.Message{Role: store.Kamar, Text: "The user stopped this answer."})
	case d.Error != "":
		_, _ = s.Store.AddMessage(id, store.Message{Role: store.Kamar, Text: "The agent did not answer: " + d.Error})
	}
	s.Hub.Publish(Event{Type: "changed"})
}

// beginRemoteTurn marks a session's conversation busy while a computer runs its turn; stopping it asks the computer.
func (s *Server) beginRemoteTurn(id string) {
	s.mu.Lock()
	if s.busy == nil {
		s.busy = map[string]context.CancelFunc{}
	}
	s.busy[id] = func() { _, _ = s.Store.StopSessionTurn(id) }
	if s.strangeLive == nil {
		s.strangeLive = map[string]*liveTurn{}
	}
	s.strangeLive[id] = &liveTurn{Since: time.Now().UTC(), Parts: []part{}}
	s.mu.Unlock()
	s.Hub.Publish(Event{Type: "turn", Data: map[string]any{"conversation": id, "state": "started"}})
}

func (s *Server) endRemoteTurn(id string, d TurnDone) {
	s.endTurnOfSession(id, d)
	s.mu.Lock()
	delete(s.busy, id)
	delete(s.strangeLive, id)
	s.mu.Unlock()
	done := map[string]any{"conversation": id, "state": "done"}
	if d.Stopped {
		done["stopped"] = true
	} else if d.Error != "" {
		done["error"] = d.Error
	}
	s.Hub.Publish(Event{Type: "turn", Data: done})
	s.goOnSession(id)
}

// setupFor is the setup command of a repository kamar follows, which readies a new worktree of it.
func (s *Server) setupFor(source string) string {
	if s.Config == nil {
		return ""
	}
	for _, rp := range s.Config.Get().Repos {
		if rp.Source == source {
			return rp.Setup
		}
	}
	return ""
}

// sessionOf is the session a request names.
func (s *Server) sessionOf(w http.ResponseWriter, r *http.Request) (store.Conversation, bool) {
	c, err := s.Store.GetConversation(r.PathValue("id"))
	if err != nil || c.Kind != store.Session {
		fail(w, http.StatusNotFound, errors.New("no such session"))
		return c, false
	}
	return c, true
}

// sessionChanges is how a session's branch stands after its last turn.
func (s *Server) sessionChanges(w http.ResponseWriter, r *http.Request) {
	c, ok := s.sessionOf(w, r)
	if !ok {
		return
	}
	st := sessionState{}
	if len(c.Changes) > 0 {
		_ = json.Unmarshal(c.Changes, &st)
	}
	if st.Files == nil {
		st.Files = []repo.Change{}
	}
	if st.Commits == nil {
		st.Commits = []repo.Made{}
	}
	reply(w, http.StatusOK, map[string]any{"files": st.Files, "commits": st.Commits, "pr": c.PR, "branch": c.Branch})
}

// publishSession commits what a session left, pushes its branch and opens a draft pull request, where it runs.
func (s *Server) publishSession(w http.ResponseWriter, r *http.Request) {
	c, ok := s.sessionOf(w, r)
	if !ok {
		return
	}
	var in struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := read(r, &in); err != nil || strings.TrimSpace(in.Title) == "" {
		fail(w, http.StatusBadRequest, errors.New("give the pull request a title"))
		return
	}
	if s.isBusy(c.ID) {
		fail(w, http.StatusConflict, errors.New("the session is working: wait for it, or stop it"))
		return
	}
	if c.Machine != "" {
		text, _ := json.Marshal(in)
		if _, err := s.Store.QueueSessionTurn(c.ID, 0, string(text), c.Machine, "publish"); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		s.beginRemoteTurn(c.ID)
		reply(w, http.StatusAccepted, map[string]any{"state": "publishing"})
		return
	}
	if s.Sessions == nil || s.Publisher == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("this kamar cannot publish"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	p, err := s.Publisher(ctx, c.Source)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	opened, err := s.Sessions.PublishSession(ctx, factory.SessionTurn{ID: c.ID, Source: c.Source, Base: c.Base}, in.Title, in.Body, p)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	_ = s.Store.SetSessionPR(c.ID, opened.URL)
	_, _ = s.Store.AddMessage(c.ID, store.Message{Role: store.Kamar, Text: "Published as a draft pull request: " + opened.URL})
	if s.WakeWatcher != nil {
		s.WakeWatcher()
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"pr": opened.URL})
}

// discardSession removes a session's worktree and branch, where it runs, and archives it.
func (s *Server) discardSession(w http.ResponseWriter, r *http.Request) {
	c, ok := s.sessionOf(w, r)
	if !ok {
		return
	}
	if s.isBusy(c.ID) {
		fail(w, http.StatusConflict, errors.New("the session is working: stop it first"))
		return
	}
	if c.Machine != "" {
		if _, err := s.Store.QueueSessionTurn(c.ID, 0, c.Source, c.Machine, "discard"); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	} else if s.Sessions != nil {
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		if err := s.Sessions.DiscardSession(ctx, factory.SessionTurn{ID: c.ID, Source: c.Source}); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	_ = s.Store.SetArchived(c.ID, true)
	_, _ = s.Store.AddMessage(c.ID, store.Message{Role: store.Kamar, Text: "The session's changes were discarded."})
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"discarded": c.ID})
}

// PullClosed cleans up after a pull request of kamar's that got merged or closed: a task's worktree and branch go, on
// the server or, when it next asks for work, on the computer that ran it; a session is archived and its worktree goes.
func (s *Server) PullClosed(ctx context.Context, task, session string) {
	if t, err := s.Store.Get(task); task != "" && err == nil {
		if t.Machine != "" {
			_ = s.Store.WantCleanup(t.ID)
		} else if s.Sessions != nil {
			if err := s.Sessions.Cleanup(ctx, t.Source, t.ID); err != nil {
				log.Printf("task %s: removing its worktree: %v", t.ID, err)
			} else {
				_ = s.Store.CleanedUp(t.ID)
			}
		}
	}
	if c, err := s.Store.GetConversation(session); session != "" && err == nil && c.Kind == store.Session && !c.Hidden {
		s.dropSession(ctx, c)
		_ = s.Store.SetArchived(c.ID, true)
		s.Hub.Publish(Event{Type: "changed"})
	}
}

// dropSession removes a deleted session's worktree and branch, where it runs: a computer does it when it next asks
// for work.
func (s *Server) dropSession(ctx context.Context, c store.Conversation) {
	if c.Machine != "" {
		_, _ = s.Store.QueueSessionTurn(c.ID, 0, c.Source, c.Machine, "discard")
		return
	}
	if s.Sessions == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := s.Sessions.DiscardSession(ctx, factory.SessionTurn{ID: c.ID, Source: c.Source}); err != nil {
		log.Printf("session %s: removing its worktree: %v", c.ID, err)
	}
}

// sessionToTask makes a task in the backlog from what the user asked in a session, on its repository.
func (s *Server) sessionToTask(w http.ResponseWriter, r *http.Request) {
	c, ok := s.sessionOf(w, r)
	if !ok {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	_ = read(r, &in)
	text := strings.TrimSpace(in.Text)
	if text == "" {
		msgs, err := s.Store.Messages(c.ID, 200)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		var asked []string
		for _, m := range msgs {
			if m.Role == store.User {
				asked = append(asked, m.Text)
			}
		}
		text = strings.Join(asked, "\n\n")
	}
	t := store.Task{Source: c.Source, Base: strings.TrimPrefix(c.Base, "origin/"), Text: text, WantsPR: true, State: store.Backlog}
	if s.Config != nil {
		for _, rp := range s.Config.Get().Repos {
			if rp.Source == c.Source {
				t.Gates = gates.Parse(rp.Gates)
			}
		}
	}
	added, err := s.Store.Add(t)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusCreated, map[string]any{"id": added.ID})
}

// claimTurns hands a computer the sessions' turns waiting for it.
func (s *Server) claimTurns(ctx context.Context, machine, device string) []ClaimedTurn {
	out := []ClaimedTurn{}
	for {
		t, ok, err := s.Store.ClaimSessionTurn(machine, device)
		if err != nil || !ok {
			return out
		}
		c, err := s.Store.GetConversation(t.Session)
		if err != nil && t.Action == "discard" && t.Text != "" {
			// The session was deleted: its computer still removes its worktree.
			out = append(out, ClaimedTurn{Seq: t.Seq, Action: t.Action, Session: t.Session, Source: t.Text})
			continue
		}
		if err != nil {
			_ = s.Store.EndSessionTurn(t.Seq)
			continue
		}
		ct := ClaimedTurn{Seq: t.Seq, Action: t.Action, Session: c.ID, Message: t.Message, Source: c.Source, Base: c.Base, Text: t.Text,
			Resume: c.Session, Model: c.Model, Effort: c.Effort, Untrusted: c.Untrusted, Setup: s.setupFor(c.Source), Secrets: s.secretsFor(c.Source), GitHub: s.tokenFor(ctx, c.Source)}
		if t.Action == "discard" {
			ct.Text = ""
		}
		if t.Action == "publish" {
			var in struct{ Title, Body string }
			_ = json.Unmarshal([]byte(t.Text), &in)
			ct.Title, ct.Body, ct.Text = in.Title, in.Body, ""
		}
		if s.Config != nil {
			cfg := s.Config.Get()
			ct.Author = cfg.ProjectNamed(cfg.ProjectOf(c.Source)).Author
		}
		out = append(out, ct)
	}
}

func (s *Server) turnOf(w http.ResponseWriter, r *http.Request) (store.SessionTurn, bool) {
	seq, _ := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	t, err := s.Store.SessionTurnByID(seq)
	d, _ := r.Context().Value(deviceKey{}).(store.Device)
	if err != nil || t.Device != d.ID {
		fail(w, http.StatusNotFound, errors.New("no such turn for this computer"))
		return t, false
	}
	return t, true
}

// turnEvents takes the events of a session's turn running on a computer, as lines of JSON, for the apps to follow.
func (s *Server) turnEvents(w http.ResponseWriter, r *http.Request) {
	t, ok := s.turnOf(w, r)
	if !ok {
		return
	}
	sc := bufio.NewScanner(http.MaxBytesReader(w, r.Body, 8<<20))
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		var head struct {
			Type    string `json:"type"`
			Subtype string `json:"subtype"`
		}
		if len(line) == 0 || json.Unmarshal(line, &head) != nil {
			continue
		}
		for _, p := range parts(agent.Event{Type: head.Type, Subtype: head.Subtype, Raw: append(json.RawMessage(nil), line...)}) {
			p.Conversation = t.Session
			s.mu.Lock()
			if l := s.strangeLive[t.Session]; l != nil {
				l.add(p)
			}
			s.mu.Unlock()
			s.Hub.Publish(Event{Type: "strange", Data: p})
		}
	}
	reply(w, http.StatusOK, map[string]any{"ok": true})
}

// turnDone takes how a session's turn on a computer ended.
func (s *Server) turnDone(w http.ResponseWriter, r *http.Request) {
	t, ok := s.turnOf(w, r)
	if !ok {
		return
	}
	var d TurnDone
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&d); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	_ = s.Store.EndSessionTurn(t.Seq)
	if _, err := s.Store.GetConversation(t.Session); err != nil {
		reply(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	switch t.Action {
	case "publish":
		if d.PR != "" {
			_, _ = s.Store.AddMessage(t.Session, store.Message{Role: store.Kamar, Text: "Published as a draft pull request: " + d.PR})
			if s.WakeWatcher != nil {
				s.WakeWatcher()
			}
		}
	case "discard":
		d.Texts = nil
	}
	s.endRemoteTurn(t.Session, d)
	reply(w, http.StatusOK, map[string]any{"ok": true})
}

// turnInbox hands a computer what the user said to a session's agent while it works.
func (s *Server) turnInbox(w http.ResponseWriter, r *http.Request) {
	t, ok := s.turnOf(w, r)
	if !ok {
		return
	}
	texts := []string{}
	if t.Action == "" && t.State == "running" {
		said, err := s.Store.TakeSessionMessages(t.Session)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		for _, m := range said {
			texts = append(texts, m.Text)
		}
	}
	reply(w, http.StatusOK, map[string]any{"texts": texts})
}

// turnStop says whether someone asked a session's turn on a computer to stop.
func (s *Server) turnStop(w http.ResponseWriter, r *http.Request) {
	t, ok := s.turnOf(w, r)
	if !ok {
		return
	}
	reply(w, http.StatusOK, map[string]any{"stop": t.StopAsked})
}
