package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/store"
)

// ChatLines sends the server what a conversation's Claude Code wrote here, in order.
func (c Client) ChatLines(ctx context.Context, id string, lines []json.RawMessage) (int, error) {
	return c.postStatus(ctx, "/api/worker/chats/"+url.PathEscape(id)+"/lines", map[string]any{"lines": lines}, nil)
}

// ChatEnded tells the server a conversation's Claude Code ended here, why, and how it failed.
func (c Client) ChatEnded(ctx context.Context, id, why, failure string) (int, error) {
	return c.postStatus(ctx, "/api/worker/chats/"+url.PathEscape(id)+"/ended", map[string]any{"why": why, "error": failure}, nil)
}

// Chats runs on this computer the conversations with Claude Code kamar's server has for it, which a Listener hands it,
// with Host, and sends the server what they say as they say it.
type Chats struct {
	Client Client
	Host   *chat.Host
	Say    func(string)
	// Every is how often what the conversations say is sent; 100 milliseconds when zero.
	Every time.Duration

	out outbox
	// sent closes once everything is sent after Stop, or cut has sending given up.
	sent chan struct{}
	cut  context.CancelFunc
}

// Takes says what this computer takes of its conversations besides what every kamar worker does.
func (c *Chats) Takes() []string { return []string{"say", "worktree", "acp", "git"} }

// Start readies this computer to run conversations.
func (c *Chats) Start(ctx context.Context) {
	c.out.wake = make(chan struct{}, 1)
	c.Host.OnLine = func(id string, line []byte) { c.out.add(sent{id: id, line: append(json.RawMessage(nil), line...)}) }
	c.Host.OnEnd = func(id, why string, err error) {
		e := &ended{why: why}
		if err != nil {
			e.failure = err.Error()
		}
		c.out.add(sent{id: id, end: e})
	}
	c.sent = make(chan struct{})
	// What is said as ctx ends is still sent.
	var sctx context.Context
	sctx, c.cut = context.WithCancel(context.WithoutCancel(ctx))
	go func() {
		defer close(c.sent)
		c.send(sctx)
	}()
}

// Running are the conversations that run here.
func (c *Chats) Running() []string { return c.Host.Running() }

// Stop ends the conversations that run here, and tells the server.
func (c *Chats) Stop() {
	c.Host.CloseAll()
	// What is left goes to the server for a little longer, so it hears the conversations ended.
	time.AfterFunc(10*time.Second, c.cut)
	c.out.close()
	<-c.sent
	c.cut()
}

// Do does what the server says of a conversation.
func (c *Chats) Do(cmd store.ChatCommand) {
	switch cmd.Kind {
	case "start":
		var spec chat.Spec
		if err := json.Unmarshal(cmd.Data, &spec); err != nil {
			c.out.add(sent{id: cmd.Chat, end: &ended{why: chat.EndFailed, failure: "the server's start: " + err.Error()}})
			return
		}
		if err := c.Host.Start(cmd.Chat, spec); err != nil && !errors.Is(err, chat.ErrRunning) {
			c.say("starting conversation " + cmd.Chat + ": " + err.Error())
			c.out.add(sent{id: cmd.Chat, end: &ended{why: chat.EndFailed, failure: err.Error()}})
			return
		}
		c.say("conversation " + cmd.Chat + " runs here")
	case "write":
		if err := c.Host.Write(cmd.Chat, cmd.Data); err != nil {
			c.say("conversation " + cmd.Chat + ": giving Claude Code what the server wrote: " + err.Error())
			c.notHere(cmd.Chat, err)
		}
	case "say":
		var m chat.Message
		if err := json.Unmarshal(cmd.Data, &m); err != nil {
			c.say("conversation " + cmd.Chat + ": the server's message: " + err.Error())
			return
		}
		if err := c.Host.Say(cmd.Chat, m); err != nil {
			c.say("conversation " + cmd.Chat + ": giving Claude Code the files attached: " + err.Error())
			c.notHere(cmd.Chat, err)
		}
	case "git":
		var o chat.GitOrder
		if err := json.Unmarshal(cmd.Data, &o); err != nil {
			c.say("conversation " + cmd.Chat + ": the server's git command: " + err.Error())
			return
		}
		answer := func() { c.out.add(sent{id: cmd.Chat, line: chat.GitLine(c.Host.Git(cmd.Chat, o))}) }
		if o.Op == chat.GitCommit {
			// What the server hands over after it, such as a message that starts a turn, waits for the commit.
			answer()
			return
		}
		go answer()
	case "close", "tidy":
		var in struct {
			Repo string `json:"repo"`
		}
		_ = json.Unmarshal(cmd.Data, &in)
		if cmd.Kind == "tidy" {
			go c.Host.Tidy(cmd.Chat, in.Repo)
			return
		}
		go func() {
			if err := c.Host.End(cmd.Chat, in.Repo); err != nil {
				c.say("removing the worktree of conversation " + cmd.Chat + ": " + err.Error())
			}
		}()
	}
}

// notHere has the server hear again that a conversation it wrote to does not run here, so that what the user said to it
// does not wait for an answer for ever.
func (c *Chats) notHere(id string, err error) {
	if errors.Is(err, chat.ErrNotRunning) {
		c.out.add(sent{id: id, end: &ended{why: chat.EndIdle}})
	}
}

func (c *Chats) say(line string) {
	if c.Say != nil {
		c.Say(line)
	}
}

// send sends the server what the conversations say, a batch at a time, in order, until ctx ends or, once the outbox
// is closed, nothing is left.
func (c *Chats) send(ctx context.Context) {
	every := c.Every
	if every <= 0 {
		every = 100 * time.Millisecond
	}
	backoff := every
	for {
		batch, closed := c.out.take()
		if len(batch) == 0 {
			if closed {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-c.out.wake:
			}
			continue
		}
		done := c.deliver(ctx, batch)
		c.out.putBack(batch[done:])
		if done < len(batch) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 30*time.Second)
			continue
		}
		backoff = every
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
}

// deliver sends the batch in order, the lines of each conversation together, and returns how much of it went. What
// the server refuses for good, such as a conversation it no longer has, counts as gone.
func (c *Chats) deliver(ctx context.Context, batch []sent) int {
	for i := 0; i < len(batch); {
		id := batch[i].id
		if e := batch[i].end; e != nil {
			rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			status, err := c.Client.ChatEnded(rctx, id, e.why, e.failure)
			cancel()
			if err != nil && (status == 0 || status >= 500) {
				return i
			}
			i++
			continue
		}
		j := i
		var lines []json.RawMessage
		for j < len(batch) && batch[j].id == id && batch[j].end == nil && len(lines) < 500 {
			lines = append(lines, batch[j].line)
			j++
		}
		rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		status, err := c.Client.ChatLines(rctx, id, lines)
		cancel()
		if err != nil && (status == 0 || status >= 500) {
			return i
		}
		i = j
	}
	return len(batch)
}

// outbox holds what the conversations said that the server has yet to get.
type outbox struct {
	mu     sync.Mutex
	items  []sent
	closed bool
	wake   chan struct{}
}

type sent struct {
	id   string
	line json.RawMessage
	end  *ended
}

type ended struct{ why, failure string }

func (o *outbox) add(s sent) {
	o.mu.Lock()
	o.items = append(o.items, s)
	o.mu.Unlock()
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *outbox) take() ([]sent, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	items := o.items
	o.items = nil
	return items, o.closed
}

func (o *outbox) putBack(items []sent) {
	if len(items) == 0 {
		return
	}
	o.mu.Lock()
	o.items = slices.Concat(items, o.items)
	o.mu.Unlock()
}

func (o *outbox) close() {
	o.mu.Lock()
	o.closed = true
	o.mu.Unlock()
	select {
	case o.wake <- struct{}{}:
	default:
	}
}
