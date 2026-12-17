package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"sync"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/store"
)

// What the user says to a conversation in the middle of a turn waits in its queue, in the store, and goes one message
// a turn, in order, as each turn ends. Whoever starts a turn, or looks at whether there is one to decide it, holds the
// conversation's lock: the message sent, the turn that ends and the message sent now never cross.

// lockChat keeps the turns of the conversation id to its caller until the function it returns is called.
func (s *Server) lockChat(id string) func() {
	m := s.chatTurn(id)
	m.Lock()
	return m.Unlock
}

func (s *Server) chatTurn(id string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chatTurns == nil {
		s.chatTurns = map[string]*sync.Mutex{}
	}
	m, ok := s.chatTurns[id]
	if !ok {
		m = &sync.Mutex{}
		s.chatTurns[id] = m
	}
	return m
}

// chatView is a conversation as the API gives it: with the messages in its queue, in the order they go, and the branch
// of its worktree when it has one of its own.
type chatView struct {
	store.ClaudeChat
	Branch string             `json:"branch,omitempty"`
	Queue  []store.QueuedChat `json:"queue,omitempty"`
}

func (s *Server) viewChat(c store.ClaudeChat) chatView {
	q, err := s.Store.ChatQueue(c.ID)
	if err != nil {
		log.Printf("conversation %s: reading its queue: %v", c.ID, err)
	}
	return viewWith(c, q)
}

func viewWith(c store.ClaudeChat, q []store.QueuedChat) chatView {
	v := chatView{ClaudeChat: c, Queue: q}
	if c.Worktree {
		v.Branch = chat.Branch(c.ID)
	}
	return v
}

// queueChat keeps what the user says in the middle of a turn until it ends.
func (s *Server) queueChat(c store.ClaudeChat, m chat.Message) error {
	var files json.RawMessage
	if len(m.Files) > 0 {
		shown := make([]chat.File, len(m.Files))
		for i, f := range m.Files {
			shown[i] = chat.File{Name: f.Name, Type: f.Type, Size: len(f.Data)}
		}
		files, _ = json.Marshal(shown)
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if _, err := s.Store.QueueChat(c.ID, m.Text, files, data); err != nil {
		return err
	}
	s.chatChanged(c.ID)
	return nil
}

// turnEnded has the conversation id go on with the next message in its queue, or else wait for the user. After a turn
// that did not end well the queue waits too, until the user says something more, but for a message they asked to send
// now, which is what cut the turn.
func (s *Server) turnEnded(id string, well bool) {
	unlock := s.lockChat(id)
	c, err := s.Store.GetChat(id)
	if err != nil || c.State == store.ChatClosed {
		unlock()
		return
	}
	q, err := s.Store.ChatQueue(id)
	if err != nil {
		log.Printf("conversation %s: reading its queue: %v", id, err)
	}
	stopping := s.ctx != nil && s.ctx.Err() != nil
	if len(q) > 0 && (stopping || (!q[0].Now && (!well || c.QueueHeld))) {
		if !well {
			_ = s.Store.HoldChatQueue(id, true)
		}
		q = nil
	}
	if len(q) == 0 {
		s.setChatState(id, store.ChatIdle)
		unlock()
		if c.State = store.ChatIdle; c.Archived {
			s.tidyChat(c)
		}
		return
	}
	// The line that ended the turn is still being read: what it starts does not hold the next lines.
	go func() {
		defer unlock()
		if err := s.sendQueued(context.Background(), id, q[0]); err != nil {
			log.Printf("conversation %s: sending the next message in its queue: %v", id, err)
		}
	}()
}

// sendQueued takes the message q out of the queue of the conversation id, which is in no turn, and has its Claude Code
// read it. With no room for it to run now, the message stays in the queue for goOnWithQueues to send later; anything
// else that keeps it from starting holds the queue for the user, and says so. The caller holds the conversation's lock.
func (s *Server) sendQueued(ctx context.Context, id string, q store.QueuedChat) error {
	c, err := s.Store.GetChat(id)
	if err != nil {
		return err
	}
	var m chat.Message
	data, err := s.Store.QueuedChatData(id, q.ID)
	if err == nil {
		err = json.Unmarshal(data, &m)
	}
	if err == nil {
		c, err = s.readyChat(ctx, c)
	}
	if err == nil {
		err = s.Store.Unqueue(id, q.ID)
	}
	code := chat.NoticeNotStarted
	if err == nil {
		if err = s.tellChat(c, m); err == nil {
			return nil
		}
		code = chat.NoticeEnded
	}
	if room := (errNoRoom{}); !errors.As(err, &room) {
		_ = s.Store.HoldChatQueue(id, true)
		s.addChatEvent(id, chat.Event{Kind: chat.Notice, Code: code, Text: clip(err.Error(), 4000)})
	}
	if !s.setChatState(id, store.ChatIdle) {
		s.chatChanged(id)
	}
	return err
}

// goOnWithQueues sends the next message of each conversation whose queue waits only for a place to run: there was no
// room when its turn came, or kamar stopped between turns. One somebody else is at now it leaves for the next time.
func (s *Server) goOnWithQueues() {
	cs, err := s.Store.ChatsToGoOn()
	if err != nil {
		return
	}
	for _, c := range cs {
		func() {
			turn := s.chatTurn(c.ID)
			if !turn.TryLock() {
				return
			}
			defer turn.Unlock()
			c, err := s.Store.GetChat(c.ID)
			if err != nil || c.State != store.ChatIdle || c.QueueHeld || s.chatRoom(c) != nil {
				return
			}
			if q, err := s.Store.ChatQueue(c.ID); err == nil && len(q) > 0 {
				_ = s.sendQueued(context.Background(), c.ID, q[0])
			}
		}()
	}
}

// chatRoom says why the conversation cannot take a turn now where it runs, if it cannot.
func (s *Server) chatRoom(c store.ClaudeChat) error {
	if c.Machine == "" {
		if c.Running {
			if held, _, why, err := s.Store.ServerHeld(); err == nil && held {
				return errNoRoom{why}
			}
			return nil
		}
		return s.serverRoom()
	}
	if c.Running {
		return nil
	}
	m, ok := s.machineNamed(c.Machine)
	if !ok {
		return errNoRoom{"kamar no longer knows the computer " + c.Machine}
	}
	return s.machineRoom(m)
}

// queuedOf reads the message of the queue the request names.
func queuedOf(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	if err != nil {
		return 0, store.ErrNotQueued
	}
	return id, nil
}

// unqueueChat takes a message out of a conversation's queue, so that Claude Code never reads it.
func (s *Server) unqueueChat(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	defer s.lockChat(id)()
	if _, err := s.Store.GetChat(id); err != nil {
		chatFail(w, err)
		return
	}
	item, err := queuedOf(r)
	if err == nil {
		err = s.Store.Unqueue(id, item)
	}
	if err != nil {
		chatFail(w, err)
		return
	}
	s.chatChanged(id)
	reply(w, http.StatusOK, s.chatOrZero(id))
}

// sendQueuedNow sends a message in a conversation's queue before the others: at once when it is in no turn, or else
// stopping the turn, whose end sends it.
func (s *Server) sendQueuedNow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	defer s.lockChat(id)()
	c, err := s.Store.GetChat(id)
	if err == nil && c.State == store.ChatClosed {
		err = errChatClosed
	}
	var item int64
	if err == nil {
		item, err = queuedOf(r)
	}
	if err == nil {
		err = s.Store.SetQueuedNow(id, item)
	}
	if err != nil {
		chatFail(w, err)
		return
	}
	if c.State.InTurn() {
		if err := s.writeChat(c, agent.InterruptLine("kamar-"+randomID())); err != nil {
			chatFail(w, err)
			return
		}
		s.chatChanged(id)
	} else if err := s.sendQueued(r.Context(), id, store.QueuedChat{ID: item}); err != nil {
		chatFail(w, err)
		return
	}
	reply(w, http.StatusAccepted, s.chatOrZero(id))
}

// tidyChat has the worktree of an archived conversation go from where it runs when it holds nothing of the user's, and
// otherwise say what it holds. One in a turn waits for it to end, and one on a computer, for the computer to take it.
func (s *Server) tidyChat(c store.ClaudeChat) {
	if !c.Worktree || !c.Archived || c.State.InTurn() {
		return
	}
	if c.Machine == "" {
		if h := s.chatHost(); h != nil {
			go h.Tidy(c.ID, c.Repo)
		}
		return
	}
	_ = s.Store.DropChatCommandsOf(c.ID, "tidy")
	data, _ := json.Marshal(map[string]string{"repo": c.Repo})
	if err := s.Store.QueueChatCommand(c.ID, c.Device, "tidy", data); err == nil {
		s.wakeWorker(c.Device)
	}
}

// tidied takes what the worktree of a conversation held when it was archived: nothing, and it went, or what the user
// would have lost, which the conversation says.
func (s *Server) tidied(id string, left chat.Left) {
	c, err := s.Store.GetChat(id)
	if err != nil || !c.Archived {
		return
	}
	var kept json.RawMessage
	if left.Any() {
		kept, _ = json.Marshal(left)
		s.addChatEvent(id, chat.Event{Kind: chat.Notice, Code: chat.NoticeWorktreeKept, Text: left.String(), Worktree: &left})
	}
	if err := s.Store.SetChatWorktreeLeft(id, kept); err == nil {
		s.chatChanged(id)
	}
}
