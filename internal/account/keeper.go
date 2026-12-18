package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
)

// ReadEvery is how often a computer whose conversations have an account of their own reads the plan's usage of both.
const ReadEvery = 15 * time.Minute

// Keeper keeps the conversations and Remote Control of this computer to the account its settings give them, tells
// kamar's server whose it is and how much of its plan is used, and signs in to it when the user asks.
type Keeper struct {
	// Bin is Claude Code's command, and Data kamar's data folder here.
	Bin, Data string
	// Own is the folder this computer's own settings name, empty for the account of its tasks.
	Own func() string
	// Kept, when set, is the file that keeps what kamar's Settings said last, to go by it from the start the next time.
	Kept string
	// Tell takes each report to kamar's server.
	Tell func(ctx context.Context, r Report) error
	// SignedIn, when set, readies the folder of an account the user just signed in to.
	SignedIn func(ctx context.Context, dir string)
	// Moved, when set, hears that the account of the conversations may be another now, for what runs with the one before
	// to leave it; dir, when not empty, is a folder the user just signed in to, perhaps with another account than it had.
	Moved func(dir string)
	Say   func(string)
	// Every is how often the plan's usage is read; ReadEvery when zero. Look is how often it looks for a change of the
	// folder nobody told it of; 5 seconds when zero.
	Every, Look time.Duration

	mu  sync.Mutex
	set *string
	// recalled says set was read from Kept, or tried to; stored, that Kept says what set does.
	recalled, stored bool
	signing          *signIn
	// turn is which signing in is the last one: what an earlier one still says no longer counts.
	turn  int
	wake  chan struct{}
	heard chan struct{}
	// silent are the folders whose plan Claude Code said nothing kamar can read of, the last time; only Run uses it.
	silent map[string]bool
}

// Heard closes once kamar's Settings said which account the conversations here use, or that they name none.
func (k *Keeper) Heard() <-chan struct{} {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.hearing()
}

func (k *Keeper) hearing() chan struct{} {
	if k.heard == nil {
		k.heard = make(chan struct{})
	}
	return k.heard
}

// Settle has the conversations use the folder kamar's Settings name for this computer, over its own when set is not nil.
func (k *Keeper) Settle(set *string) {
	k.mu.Lock()
	k.recall()
	same := (set == nil) == (k.set == nil) && (set == nil || *set == *k.set)
	k.set = set
	var err error
	if k.Kept != "" && (!same || !k.stored) {
		err = k.keep()
		k.stored = true
	}
	select {
	case <-k.hearing():
	default:
		close(k.heard)
	}
	k.mu.Unlock()
	if err != nil {
		k.say("keeping which Claude account the conversations use here: " + err.Error())
	}
	if !same {
		k.Wake()
	}
}

// settled is what Kept has: the folder kamar's Settings name for this computer, null when they leave it to its own.
type settled struct {
	Folder *string `json:"folder"`
}

// recall has set be what kamar's Settings said the last time kamar ran here, until they say it again.
func (k *Keeper) recall() {
	if k.recalled || k.Kept == "" {
		return
	}
	k.recalled = true
	var was settled
	if raw, err := os.ReadFile(k.Kept); err == nil && json.Unmarshal(raw, &was) == nil {
		k.set, k.stored = was.Folder, true
	}
}

// keep writes Kept whole or not at all, so that one cut short never leaves the conversations to the other account.
func (k *Keeper) keep() error {
	raw, err := json.Marshal(settled{Folder: k.set})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(k.Kept), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(k.Kept+".new", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(k.Kept+".new", k.Kept)
}

// Wake has Run read the accounts again now, and what runs leave an account that is no longer its own.
func (k *Keeper) Wake() {
	k.moved("")
	select {
	case k.waker() <- struct{}{}:
	default:
	}
}

func (k *Keeper) waker() chan struct{} {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.wake == nil {
		k.wake = make(chan struct{}, 1)
	}
	return k.wake
}

// Folder is the folder the conversations use as the settings write it, empty for the account of the tasks.
func (k *Keeper) Folder() string {
	k.mu.Lock()
	k.recall()
	set := k.set
	k.mu.Unlock()
	if set != nil {
		return *set
	}
	if k.Own == nil {
		return ""
	}
	return k.Own()
}

// Dir is the folder the conversations use, empty for the account of the tasks. A folder that is not there is an error:
// the conversations never go to the other account for it.
func (k *Keeper) Dir() (string, error) {
	folder := k.Folder()
	if folder == "" {
		return "", nil
	}
	dir, err := Dir(folder)
	if err != nil {
		return "", fmt.Errorf("the Claude configuration of the conversations: %w", err)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("the Claude configuration of the conversations: %s is not a folder", dir)
	}
	return dir, nil
}

// Run reads the accounts and tells kamar's server of them, as they change and every so often, until ctx ends. With no
// account of their own for the conversations it asks Claude Code nothing, and says only that.
func (k *Keeper) Run(ctx context.Context) {
	every, look := k.Every, k.Look
	if every <= 0 {
		every = ReadEvery
	}
	if look <= 0 {
		look = 5 * time.Second
	}
	wake := k.waker()
	// One failure alone is not worth a word: a computer may tell before its first claim for work.
	for failed := 0; ctx.Err() == nil; {
		folder := k.Folder()
		k.moved("")
		r := k.read(ctx, folder)
		read, retry, told := time.Now(), look, false
		var next time.Time
		for again := false; !again && ctx.Err() == nil && k.Folder() == folder && (folder == "" || time.Since(read) < every); {
			if !told && !time.Now().Before(next) {
				err := k.Tell(ctx, r)
				if told = err == nil; told {
					failed = 0
				} else {
					if failed++; failed == 2 && ctx.Err() == nil {
						k.say("telling kamar's server of the account of the conversations: " + err.Error())
					}
					retry = min(2*retry, time.Minute)
					next = time.Now().Add(retry)
				}
			}
			select {
			case <-ctx.Done():
			case <-wake:
				again = true
			case <-time.After(look):
			}
		}
	}
}

func (k *Keeper) read(ctx context.Context, folder string) Report {
	st := &State{Folder: folder}
	r := Report{State: st}
	if folder == "" {
		return r
	}
	dir, err := k.Dir()
	if err == nil {
		st.Chats, err = Identify(ctx, k.bin(), dir)
	}
	if err != nil {
		st.Problem = err.Error()
		return r
	}
	st.Tasks, _ = Identify(ctx, k.bin(), "")
	if st.Chats.SignedIn {
		r.ChatsUsage = k.usage(ctx, dir)
	}
	if st.Tasks.SignedIn {
		r.TasksUsage = k.usage(ctx, "")
	}
	return r
}

func (k *Keeper) usage(ctx context.Context, dir string) *agent.Usage {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	u, _, err := agent.Runner{Binary: k.bin(), ConfigDir: dir}.AskUsage(ctx, filepath.Join(k.Data, "usage"))
	switch {
	case err == nil:
		delete(k.silent, dir)
		return &u
	case ctx.Err() != nil:
	case !errors.Is(err, agent.ErrNoUsage):
		k.say("reading the plan's usage: " + err.Error())
	case !k.silent[dir]:
		// It is said once, not at every reading, until one goes well again.
		if k.silent == nil {
			k.silent = map[string]bool{}
		}
		k.silent[dir] = true
		whose := "the tasks"
		if dir != "" {
			whose = "the conversations, in " + dir
		}
		k.say("Claude Code's /usage says nothing kamar can read of the plan of " + whose + ": kamar shows no new data of it")
	}
	return nil
}

// Do does what the user asks about signing in, telling kamar's server how it goes.
func (k *Keeper) Do(ctx context.Context, o Order) {
	k.mu.Lock()
	signing := k.signing
	k.mu.Unlock()
	switch o.Do {
	case "start":
		k.start(ctx, o.Folder, signing)
	case "code":
		folder := orDefault(o.Folder)
		if signing == nil {
			k.tell(ctx, Login{Stage: Failed, Folder: folder, Error: "signing in is no longer under way here: start again"})
			return
		}
		k.tell(ctx, Login{Stage: Checking, Folder: folder})
		if err := signing.give(o.Code); err != nil {
			k.tell(ctx, Login{Stage: Failed, Folder: folder, Error: err.Error()})
		}
	case "cancel":
		k.mu.Lock()
		k.signing, k.turn = nil, k.turn+1
		k.mu.Unlock()
		if signing != nil {
			signing.cancel()
		}
	}
}

func orDefault(folder string) string {
	if folder == "" {
		return DefaultFolder
	}
	return folder
}

func (k *Keeper) start(ctx context.Context, folder string, before *signIn) {
	folder = orDefault(folder)
	if before != nil {
		before.cancel()
	}
	k.mu.Lock()
	k.turn++
	turn, ended := k.turn, false
	k.signing = nil
	k.mu.Unlock()
	fail := func(err error) { k.tell(ctx, Login{Stage: Failed, Folder: folder, Error: err.Error()}) }
	dir, err := Dir(folder)
	if err != nil {
		fail(err)
		return
	}
	if dir == tasksDir() {
		fail(errors.New(folder + " holds the account of the tasks here: name another folder for the conversations"))
		return
	}
	s, err := startSignIn(ctx, k.bin(), dir, folder, func(l Login) {
		k.mu.Lock()
		old := k.turn != turn
		if !old && (l.Stage == Done || l.Stage == Failed) {
			k.signing, ended = nil, true
		}
		k.mu.Unlock()
		if old {
			return
		}
		if l.Stage == Done && k.SignedIn != nil {
			k.SignedIn(ctx, dir)
		}
		k.tell(ctx, l)
		if l.Stage == Done {
			k.moved(dir)
			k.Wake()
		}
	})
	if err != nil {
		fail(err)
		return
	}
	k.mu.Lock()
	if k.turn == turn && !ended {
		k.signing = s
	}
	k.mu.Unlock()
}

func (k *Keeper) tell(ctx context.Context, l Login) {
	l.At = time.Now().UTC()
	tctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := k.Tell(tctx, Report{Login: &l}); err != nil {
		k.say("telling kamar's server how signing in to Claude goes: " + err.Error())
	}
}

func (k *Keeper) moved(dir string) {
	if k.Moved != nil {
		k.Moved(dir)
	}
}

func (k *Keeper) bin() string {
	if k.Bin == "" {
		return "claude"
	}
	return k.Bin
}

func (k *Keeper) say(line string) {
	if k.Say != nil {
		k.Say(line)
	}
}
