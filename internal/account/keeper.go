package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
)

// ReadEvery is how often a computer reads whose each of its accounts is and the plan's usage of each.
const ReadEvery = 15 * time.Minute

// Keeper keeps the conversations and Remote Control of this computer to the account its settings give them, and its
// tasks to the one kamar's Settings give them, tells kamar's server of every account it knows, whose it is and how
// much of its plan is used, and signs in to one when the user asks.
type Keeper struct {
	// Bin is Claude Code's command, and Data kamar's data folder here.
	Bin, Data string
	// Own is the folder this computer's own settings name, empty for the account of its tasks.
	Own func() string
	// Kept, when set, is the file that keeps what kamar's Settings said last, to go by it from the start the next time.
	Kept string
	// Extra, when set, are more folders of accounts to know of, such as those the settings here name.
	Extra func() []string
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
	// tasks is the folder kamar's Settings name for the tasks here, nil for none; own the one they ran with before any,
	// once owned read it; and problem why they do not run with tasks.
	tasks        *string
	own, problem string
	owned        bool
	// tasksPaid says the account in tasks is paid by use.
	tasksPaid bool
	// added are the folders of the accounts signed in to from kamar's Settings, which Claude Code may leave without a
	// file of its own on a computer that keeps the login elsewhere, as macOS does in its keychain.
	added []string
	// recalled says set was read from Kept, or tried to; stored, that Kept says what set does.
	recalled, stored bool
	signing          *signIn
	// turn is which signing in is the last one: what an earlier one still says no longer counts.
	turn  int
	wake  chan struct{}
	heard chan struct{}
	// silent are the folders whose plan Claude Code said nothing kamar can read of, the last time, with the version of
	// Claude Code that said it; only Run uses it.
	silent map[string]string
	// stopped are the folders, as the user writes them, whose plan is not asked for: kamar's server has an alert up of it.
	stopped []string
	// readings are the plan's usage last read of each account, by its folder and whose it is; only Run uses them.
	readings map[string]reading
	// doubts counts what put a reading in doubt, the first one being that there was none yet; settled, how many of them
	// what kamar's server was last told answers; and doubted has the folders whose reading no longer counts.
	doubts, settled int
	doubted         map[string]bool
}

// Doubt has the accounts be read again now, and the plan of the one in folder whatever its last reading said, as when
// Claude Code just ended a run there saying that nobody is signed in.
func (k *Keeper) Doubt(folder string) {
	dir, err := Dir(folder)
	if err != nil {
		return
	}
	k.mu.Lock()
	if k.doubted == nil {
		k.doubted = map[string]bool{}
	}
	k.doubted[dir] = true
	k.doubts++
	k.mu.Unlock()
	k.Wake()
}

// Unsure says whether no task should start here for now, as kamar's server was not told of the accounts yet since kamar
// started here or since the last Doubt.
func (k *Keeper) Unsure() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.settled <= k.doubts
}

// doubting forgets the readings in doubt, and is what to give settle once kamar's server is told of the next ones.
func (k *Keeper) doubting() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	for dir := range k.doubted {
		delete(k.silent, dir)
		maps.DeleteFunc(k.readings, func(key string, _ reading) bool { return strings.HasPrefix(key, dir+"\n") })
	}
	k.doubted = nil
	return k.doubts + 1
}

func (k *Keeper) settle(doubts int) {
	k.mu.Lock()
	k.settled = max(k.settled, doubts)
	k.mu.Unlock()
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

// settled is what Kept has: the folders kamar's Settings name for the conversations and the tasks of this computer,
// null when they leave them to its own. TasksPaid says that the one of the tasks is an account paid by use, for a kamar
// that was not given it, as kamar doctor; its key is never here.
type settled struct {
	Folder    *string  `json:"folder"`
	Tasks     *string  `json:"tasks,omitempty"`
	TasksPaid bool     `json:"tasks_paid,omitempty"`
	Added     []string `json:"added,omitempty"`
}

// KeptTasks is the folder kamar's Settings named last for the tasks of this computer, as a Keeper has it in kept, when it
// is one here, and whether that account is paid by use; empty when they leave them to the computer.
func KeptTasks(kept string) (folder string, byUse bool) {
	var was settled
	if raw, err := os.ReadFile(kept); err != nil || json.Unmarshal(raw, &was) != nil || was.Tasks == nil {
		return "", false
	}
	dir, err := Dir(*was.Tasks)
	if err != nil {
		return "", false
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", false
	}
	return *was.Tasks, was.TasksPaid
}

// recall has set be what kamar's Settings said the last time kamar ran here, until they say it again.
func (k *Keeper) recall() {
	if k.recalled || k.Kept == "" {
		return
	}
	k.recalled = true
	var was settled
	if raw, err := os.ReadFile(k.Kept); err == nil && json.Unmarshal(raw, &was) == nil {
		k.set, k.tasks, k.tasksPaid, k.added, k.stored = was.Folder, was.Tasks, was.TasksPaid, was.Added, true
	}
}

// ownTasks is the folder the tasks here ran with before kamar's Settings named any.
func (k *Keeper) ownTasks() string {
	if !k.owned {
		k.own, k.owned = tasksDir(), true
	}
	return k.own
}

// SettleTasks has the tasks here run with the folder kamar's Settings name for them, from their next step, or with the
// one they started with when folder is nil.
func (k *Keeper) SettleTasks(folder *string) {
	k.mu.Lock()
	k.recall()
	k.ownTasks()
	byUse := false
	if folder != nil {
		if dir, err := Dir(*folder); err == nil {
			_, byUse = paidIn(dir)
		}
	}
	same := sameFolder(folder, k.tasks) && byUse == k.tasksPaid
	k.tasks, k.tasksPaid = folder, byUse
	var err error
	if k.Kept != "" && !same {
		err = k.keep()
		k.stored = true
	}
	k.mu.Unlock()
	if err != nil {
		k.say("keeping which Claude account the tasks use here: " + err.Error())
	}
	k.UseTasks()
}

// UseTasks has the tasks here run with the account kamar's Settings name for them, as they said last, even the last
// time kamar ran here; a folder that is not here leaves them to the one they run with.
func (k *Keeper) UseTasks() {
	k.mu.Lock()
	k.recall()
	want, folder := k.ownTasks(), k.tasks
	k.mu.Unlock()
	problem := ""
	if folder != nil {
		dir, err := Dir(*folder)
		if err == nil {
			if st, serr := os.Stat(dir); serr != nil || !st.IsDir() {
				err = fmt.Errorf("%s is not a folder here", *folder)
			}
		}
		if err != nil {
			problem = "the tasks cannot run with the Claude account kamar's Settings name: " + err.Error()
		} else {
			want = dir
		}
	}
	changed, err := UseForTasks(want)
	if err != nil {
		problem = "the tasks cannot run with the Claude account in " + Fold(want) + ": " + err.Error()
	}
	k.mu.Lock()
	was := k.problem
	k.problem = problem
	k.mu.Unlock()
	if problem != "" && problem != was {
		k.say(problem)
	}
	if changed {
		k.say("the tasks here run with the Claude account in " + Fold(want) + " from their next step")
	}
	if changed || problem != was {
		k.Wake()
	}
}

func sameFolder(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

// keep writes Kept whole or not at all, so that one cut short never leaves the conversations to the other account.
func (k *Keeper) keep() error {
	raw, err := json.Marshal(settled{Folder: k.set, Tasks: k.tasks, TasksPaid: k.tasksPaid, Added: k.added})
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

// Run reads the accounts and tells kamar's server of them, as they change and every so often, until ctx ends.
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
		folder, tasks := k.Folder(), tasksDir()
		k.moved("")
		doubts := k.doubting()
		r := k.read(ctx, folder, every)
		read, retry, told := time.Now(), look, false
		var next time.Time
		for again := false; !again && ctx.Err() == nil && k.Folder() == folder && tasksDir() == tasks && time.Since(read) < every; {
			if !told && !time.Now().Before(next) {
				err := k.Tell(ctx, r)
				if told = err == nil; told {
					failed = 0
					k.settle(doubts)
				} else {
					if failed++; failed == 2 && ctx.Err() == nil {
						k.say("telling kamar's server of the account of the conversations: " + err.Error())
					}
					// A server that takes no word of the accounts does not keep the tasks from it for ever.
					if failed >= 2 {
						k.settle(doubts)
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
				dropKeys()
				if spent := spentHere(k.Data, time.Now()); spent != nil && !maps.Equal(spent, r.Accounts.Spent) {
					if told {
						r = r.withoutUsage()
					}
					as := *r.Accounts
					as.Spent = spent
					r.Accounts, told = &as, false
				}
			}
		}
	}
}

// withoutUsage is r to tell again later, when the plan's usage it had may be older than what kamar's server knows by then.
func (r Report) withoutUsage() Report {
	as := *r.Accounts
	as.Known = slices.Clone(as.Known)
	for i := range as.Known {
		as.Known[i].Usage = nil
	}
	return Report{Accounts: &as}
}

// reading is the plan's usage of an account, read at at.
type reading struct {
	usage *agent.Usage
	at    time.Time
}

// read is what this computer tells of its accounts, with the conversations' in folder. The plan's usage of an account
// read less than every ago is not read again, as when only which account runs what changed.
func (k *Keeper) read(ctx context.Context, folder string, every time.Duration) Report {
	st := &State{Folder: folder}
	tasks := tasksDir()
	r := Report{State: st, Accounts: &Accounts{Tasks: Fold(tasks), Spent: spentHere(k.Data, time.Now()), TakesPaid: true}}
	k.mu.Lock()
	r.Accounts.Problem = k.problem
	k.mu.Unlock()
	dir, err := k.Dir()
	if err != nil {
		st.Problem = err.Error()
	}
	extra := []string{tasks}
	if dir != "" {
		extra = append(extra, dir)
	}
	if k.Extra != nil {
		extra = append(extra, k.Extra()...)
	}
	extra = append(extra, paidDirs()...)
	k.mu.Lock()
	k.recall()
	extra = append(extra, k.added...)
	k.mu.Unlock()
	named := map[string]bool{}
	for _, f := range extra {
		if d, err := Dir(f); err == nil && f != "" {
			named[d] = true
		}
	}
	for _, d := range Discover(extra...) {
		a := Known{Folder: Fold(d)}
		p, byUse := paidIn(d)
		var id Identity
		var err error
		if byUse {
			id = Identity{SignedIn: true}
			a.Kind = p.Kind
			// Its folder is new, with no sign-in that readied it for the conversations.
			if _, serr := os.Stat(filepath.Join(d, "plugins")); d == dir && k.SignedIn != nil && errors.Is(serr, os.ErrNotExist) {
				k.SignedIn(ctx, d)
			}
		} else {
			id, err = Identify(ctx, k.bin(), d)
		}
		a.Identity = id
		if err != nil {
			a.Problem = err.Error()
		}
		if id.SignedIn && !byUse {
			// One that signed in again to an account with no plan has no usage of the plan it had.
			key := d + "\n" + id.Email + "\n" + id.Plan
			if was, ok := k.readings[key]; ok && was.usage != nil && time.Since(was.at) < every {
				a.Usage = was.usage
			} else if !k.rests(ctx, d) {
				var said *string
				if a.Usage, said, a.Unread = k.usage(ctx, d, id); a.Usage != nil {
					if k.readings == nil {
						k.readings = map[string]reading{}
					}
					k.readings[key] = reading{a.Usage, time.Now()}
				} else if said != nil && id.Plan != "" {
					r.Unread = append(r.Unread, Unread{Folder: a.Folder, Said: *said})
				}
			}
			a.Planned = a.Usage != nil
		}
		if d == tasks {
			st.Tasks, r.TasksUsage = id, a.Usage
		}
		if d == dir && folder != "" {
			st.Chats, r.ChatsUsage = id, a.Usage
			if err != nil {
				st.Problem = err.Error()
			}
		}
		// One Claude Code did not say whose it is may have an account all the same, and goes with its Problem.
		if id.SignedIn || named[d] || err != nil {
			r.Accounts.Known = append(r.Accounts.Known, a)
		}
		if ctx.Err() != nil {
			break
		}
	}
	return r
}

// PlanUnread is what to do once claude -p no longer reads the subscription.
const PlanUnread = "claude -p no longer reads the Claude subscription here, as in its bare mode, which takes only an API key: " +
	"run claude and sign in again with /login in case the session is over, go back to a Claude Code that reads it with claude install <version>, update kamar, or choose an account with an API key, Bedrock or Vertex in Settings › Computers"

// StopReading has the plan's usage of the accounts in folders, those kamar's server has an alert up of, not be asked for
// any more: until the server names one no longer, as once the user tries it again, Claude Code here is another version
// or kamar starts again.
func (k *Keeper) StopReading(folders []string) {
	k.mu.Lock()
	again := slices.ContainsFunc(k.stopped, func(f string) bool { return !slices.Contains(folders, f) })
	k.stopped = slices.Clone(folders)
	k.mu.Unlock()
	if again {
		k.Wake()
	}
}

// rests says whether the plan's usage of the account in dir is not to be asked for now.
func (k *Keeper) rests(ctx context.Context, dir string) bool {
	k.mu.Lock()
	stopped := slices.Contains(k.stopped, Fold(dir))
	k.mu.Unlock()
	said, asked := k.silent[dir]
	return stopped && asked && k.version(ctx) == said
}

// version is the version of Claude Code here, empty when it does not say.
func (k *Keeper) version(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, k.bin(), "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// usage is the plan's usage of the subscription in dir, whose it is being id, or what Claude Code said of it when kamar
// cannot read it; and whether claude -p no longer reads a subscription that is signed in.
func (k *Keeper) usage(ctx context.Context, dir string, id Identity) (*agent.Usage, *string, bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	u, res, err := agent.Runner{Binary: k.bin(), ConfigDir: dir}.AskUsage(ctx, filepath.Join(k.Data, "usage"))
	switch {
	case err == nil:
		delete(k.silent, dir)
		return &u, nil, false
	case ctx.Err() != nil:
	case id.Plan != "" && agent.Unread(err):
		if _, said := k.silent[dir]; !said {
			k.say("the account in " + Fold(dir) + ": " + PlanUnread)
		}
		k.hush(ctx, dir)
		return nil, nil, true
	case !errors.Is(err, agent.ErrNoUsage):
		k.say("reading the plan's usage: " + err.Error())
	default:
		// It is said once, not at every reading, until one goes well again.
		if _, said := k.silent[dir]; !said {
			whose := "the tasks"
			if dir != "" {
				whose = "the conversations, in " + dir
			}
			k.say("Claude Code's /usage says nothing kamar can read of the plan of " + whose + ": kamar shows no new data of it")
		}
		k.hush(ctx, dir)
		return nil, &res.Text, false
	}
	return nil, nil, false
}

// hush notes that the plan in dir was not read, with the version of Claude Code that did not give it.
func (k *Keeper) hush(ctx context.Context, dir string) {
	if k.silent == nil {
		k.silent = map[string]string{}
	}
	k.silent[dir] = k.version(ctx)
}

// Do does what the user asks about signing in, telling kamar's server how it goes.
func (k *Keeper) Do(ctx context.Context, o Order) {
	k.mu.Lock()
	signing := k.signing
	k.mu.Unlock()
	switch o.Do {
	case "start":
		k.start(ctx, o, signing)
	case "code":
		folder := o.Folder
		if o.For != AddAccount {
			folder = orDefault(folder)
		}
		if signing == nil {
			k.tell(ctx, Login{Stage: Failed, For: o.For, Folder: folder, Error: "signing in is no longer under way here: start again"})
			return
		}
		k.tell(ctx, Login{Stage: Checking, For: o.For, Folder: folder})
		if err := signing.give(o.Code); err != nil {
			k.tell(ctx, Login{Stage: Failed, For: o.For, Folder: folder, Error: err.Error()})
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

func (k *Keeper) start(ctx context.Context, o Order, before *signIn) {
	folder := o.Folder
	switch {
	case o.For != AddAccount:
		folder = orDefault(folder)
	case folder == "":
		folder = FreeFolder()
	}
	if before != nil {
		before.cancel()
	}
	k.mu.Lock()
	k.turn++
	turn, ended := k.turn, false
	k.signing = nil
	k.mu.Unlock()
	fail := func(err error) { k.tell(ctx, Login{Stage: Failed, For: o.For, Folder: folder, Error: err.Error()}) }
	dir, err := Dir(folder)
	if err != nil {
		fail(err)
		return
	}
	if dir == tasksDir() && o.For == AddAccount {
		fail(errors.New(folder + " holds the account the tasks use here: sign in to another folder"))
		return
	}
	if dir == tasksDir() {
		fail(errors.New(folder + " holds the account of the tasks here: name another folder for the conversations"))
		return
	}
	s, err := startSignIn(ctx, k.bin(), dir, folder, func(l Login) {
		l.For = o.For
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
		if l.Stage == Done && o.For == AddAccount {
			k.add(folder)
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

// add has the account just signed in to in folder be one of those this computer knows, from now on.
func (k *Keeper) add(folder string) {
	k.mu.Lock()
	k.recall()
	var err error
	if !slices.Contains(k.added, folder) {
		k.added = append(k.added, folder)
		if k.Kept != "" {
			err = k.keep()
			k.stored = true
		}
	}
	k.mu.Unlock()
	if err != nil {
		k.say("keeping the Claude account just signed in to: " + err.Error())
	}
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
