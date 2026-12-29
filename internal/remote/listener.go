package remote

import (
	"context"
	"net/http"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

// Orders are what kamar's server says this computer is to do besides its tasks. Folder and Tasks are the folders kamar's
// Settings name for the Claude accounts of its Remote Control and of its tasks, nil when they name none, as from a server
// from before them, and Account what to do about signing in to them.
type Orders struct {
	Folder  *string         `json:"account_folder"`
	Tasks   *string         `json:"tasks_folder"`
	Account []account.Order `json:"account_orders"`
	// GitHubAt is where the GitHub the server works with is, as in Claimed.
	GitHubAt *config.GitHub `json:"github_at,omitempty"`
}

// Orders asks the server what this computer is to do, saying the folders it last heard Settings name, and waits up to wait for something new.
func (c Client) Orders(ctx context.Context, folder, tasks *string, wait time.Duration) (Orders, error) {
	var out Orders
	// The address is from when kamar's app had conversations, which went through it.
	err := c.post(ctx, "/api/worker/chats/poll", map[string]any{"wait": int(wait.Seconds()),
		"takes": []string{"account", "tasks"}, "account_folder": folder, "tasks_folder": tasks}, &out)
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

// Listener keeps this computer to what kamar's Settings say of it besides its tasks, as they change: the Claude accounts
// its Remote Control and its tasks run with, what to do about signing in to one, and where GitHub is.
type Listener struct {
	Client Client
	Say    func(string)
	// Account, when set, keeps this computer to the accounts.
	Account *account.Keeper
	// Wait is how long each request waits for something new; 25 seconds when zero.
	Wait time.Duration
}

// Run works until ctx ends.
func (l *Listener) Run(ctx context.Context) {
	wait := l.Wait
	if wait <= 0 {
		wait = 25 * time.Second
	}
	backoff, failing := time.Second, false
	var folder, tasks *string
	// The first answer comes at once, for what waits to know the account of Remote Control.
	next := time.Duration(0)
	for ctx.Err() == nil {
		got, err := l.Client.Orders(ctx, folder, tasks, next)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if !failing && l.Say != nil {
				l.Say("asking kamar's server for the accounts of this computer: " + err.Error())
			}
			failing = true
			select {
			case <-ctx.Done():
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, time.Minute)
			continue
		}
		failing, backoff, next = false, time.Second, wait
		if got.GitHubAt != nil {
			github.Use(*got.GitHubAt)
		}
		if folder, tasks = got.Folder, got.Tasks; l.Account != nil {
			l.Account.Settle(got.Folder)
			l.Account.SettleTasks(got.Tasks)
			for _, o := range got.Account {
				l.Account.Do(ctx, o)
			}
		}
	}
}
