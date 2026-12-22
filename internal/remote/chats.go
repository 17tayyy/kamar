package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

// ChatOrders are what this computer is to do with its conversations, the folder kamar's Settings name for the Claude
// account they run with, nil when they name none, and what to do about signing in to it; and the folder they name for
// the account of its tasks, nil for none, as from a server of before.
type ChatOrders struct {
	Commands []store.ChatCommand `json:"commands"`
	Folder   *string             `json:"account_folder"`
	Account  []account.Order     `json:"account_orders"`
	Tasks    *string             `json:"tasks_folder"`
	// Paid are the accounts paid by use this computer runs with, their secrets included, and PaidSum what it says it has
	// of them the next time.
	Paid    []account.Paid `json:"paid_accounts"`
	PaidSum string         `json:"paid_sum"`
	// GitHubAt is where the GitHub the server works with is, as in Claimed.
	GitHubAt *config.GitHub `json:"github_at,omitempty"`
}

// ChatPoll asks the server what this computer is to do with its conversations, saying which run here and the folders it
// last heard Settings name for their account and that of its tasks, and waits up to wait for something.
func (c Client) ChatPoll(ctx context.Context, running []string, folder, tasks *string, paid string, wait time.Duration) (ChatOrders, error) {
	if running == nil {
		running = []string{}
	}
	var out ChatOrders
	err := c.post(ctx, "/api/worker/chats/poll", map[string]any{"running": running, "wait": int(wait.Seconds()),
		"takes": []string{"say", "worktree", "account", "acp", "tasks", "git", "paid"}, "account_folder": folder, "tasks_folder": tasks,
		"paid_sum": paid}, &out)
	return out, err
}

// TellAccount tells the server of the accounts of this computer, and gives the folders of those whose plan's usage is not
// to be read any more; a server from before them takes nothing.
func (c Client) TellAccount(ctx context.Context, r account.Report) ([]string, error) {
	var out struct {
		Stopped []string `json:"usage_stopped"`
	}
	status, err := c.postStatus(ctx, "/api/worker/account", r, &out)
	if status == http.StatusNotFound {
		return nil, nil
	}
	return out.Stopped, err
}

// TellSetup tells the server how the setup of a worktree this computer keeps ready goes.
func (c Client) TellSetup(ctx context.Context, r factory.SetupReport) error {
	return c.post(ctx, "/api/worker/setup", r, nil)
}

// ChatLines sends the server what a conversation's Claude Code wrote here, in order.
func (c Client) ChatLines(ctx context.Context, id string, lines []json.RawMessage) (int, error) {
	return c.postStatus(ctx, "/api/worker/chats/"+url.PathEscape(id)+"/lines", map[string]any{"lines": lines}, nil)
}

// ChatEnded tells the server a conversation's Claude Code ended here, why, and how it failed.
func (c Client) ChatEnded(ctx context.Context, id, why, failure string) (int, error) {
	return c.postStatus(ctx, "/api/worker/chats/"+url.PathEscape(id)+"/ended", map[string]any{"why": why, "error": failure}, nil)
}

// Chats runs on this computer the conversations with Claude Code kamar's server has for it, with Host, and sends the
// server what they say as they say it.
type Chats struct {
	Client Client
	Host   *chat.Host
	Say    func(string)
	// Account, when set, keeps the conversations here to the Claude account kamar's Settings give them.
	Account *account.Keeper
	// Wait is how long each request for what to do waits for something; 25 seconds when zero.
	Wait time.Duration
	// Every is how often what the conversations say is sent; 100 milliseconds when zero.
	Every time.Duration

	out outbox
}

// Run works until ctx ends, then ends the conversations that run here, and tells the server.
func (c *Chats) Run(ctx context.Context) error {
	c.out.wake = make(chan struct{}, 1)
	c.Host.OnLine = func(id string, line []byte) { c.out.add(sent{id: id, line: append(json.RawMessage(nil), line...)}) }
	c.Host.OnEnd = func(id, why string, err error) {
		e := &ended{why: why}
		if err != nil {
			e.failure = err.Error()
		}
		c.out.add(sent{id: id, end: e})
	}
	sending := make(chan struct{})
	sctx, stopSending := context.WithCancel(context.WithoutCancel(ctx))
	go func() {
		defer close(sending)
		c.send(sctx)
	}()
	wait := c.Wait
	if wait <= 0 {
		wait = 25 * time.Second
	}
	backoff, failing := time.Second, false
	var folder, tasks *string
	// No sum is this one: the first answer always settles the accounts, even with none.
	paid := "none yet"
	// The first answer comes at once, for what waits to know the account of the conversations.
	next := time.Duration(0)
	for ctx.Err() == nil {
		got, err := c.Client.ChatPoll(ctx, c.Host.Running(), folder, tasks, paid, next)
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			if !failing {
				c.say("asking kamar's server for the conversations: " + err.Error())
				failing = true
			}
			select {
			case <-ctx.Done():
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, time.Minute)
			continue
		}
		failing, backoff, next = false, time.Second, wait
		if got.PaidSum != paid {
			// The accounts go before the folders that name them.
			paid = got.PaidSum
			if err := account.UsePaid(got.Paid); err != nil {
				c.say(err.Error())
			}
			if c.Account != nil {
				c.Account.UseTasks()
				c.Account.Wake()
			}
		}
		// A conversation may come before any task: its repository is cloned from that GitHub, with the token lent for it.
		if got.GitHubAt != nil {
			github.Use(*got.GitHubAt)
		}
		if folder, tasks = got.Folder, got.Tasks; c.Account != nil {
			c.Account.Settle(got.Folder)
			c.Account.SettleTasks(got.Tasks)
			for _, o := range got.Account {
				c.Account.Do(ctx, o)
			}
		}
		for _, cmd := range got.Commands {
			c.do(cmd)
		}
	}
	c.Host.CloseAll()
	// What is left goes to the server for a little longer, so it hears the conversations ended.
	time.AfterFunc(10*time.Second, stopSending)
	c.out.close()
	<-sending
	stopSending()
	return nil
}

func (c *Chats) do(cmd store.ChatCommand) {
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
