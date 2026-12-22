package api

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// unreadKit runs the tasks of kamar's server with a claude that asks A or B first, as the task's agent and as its
// planner, and that says nobody is signed in while the file broken is there.
type unreadKit struct {
	*kit
	exec  queue.Exec
	state string
}

func setupUnread(t *testing.T) unreadKit {
	t.Helper()
	k, state := setup(t), t.TempDir()
	bin := filepath.Join(state, "claude")
	script := `#!/bin/sh
S="` + state + `"
n=$(( $(cat "$S/count" 2>/dev/null || echo 0) + 1 )); echo $n > "$S/count"
printf '%s\n' "$*" > "$S/args-$n"
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > "$S/prompt-$n" ;; *) cat > "$S/prompt-$n" ;; esac
if [ -f "$S/broken" ]; then
	echo '{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login","session_id":"gone","num_turns":1}'; exit 0
fi
says() { printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"'"$1"'","session_id":"'"$2"'","num_turns":1'"$3"'}'; exit 0; }
case " $* " in *" --json-schema "*)
	if [ -f "$S/asked" ]; then says planned plan ',"structured_output":{"verdict":"ready","why":"It is short.","what":["Add a line."],"done_when":[{"point":"It has the line","proof":"git show"}],"out":[],"decided":[],"questions":[],"done_in":""}'; fi
	touch "$S/asked"
	says planned plan ',"structured_output":{"verdict":"decision","why":"","what":[],"done_when":[],"out":[],"decided":[],"questions":["A or B?"],"done_in":""}' ;;
esac
grep -q "write the pull request" "$S/prompt-$n" && says "Did it." first
if [ ! -f "$S/asked" ]; then touch "$S/asked"; says 'Looked.\nQUESTION FOR THE USER\nA or B?' first; fi
echo "$n" >> work.txt
says "Did it." first
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return unreadKit{kit: k, state: state, exec: queue.Exec{Store: k.s.Store, Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin},
		Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"}}}}
}

func (k unreadKit) source() string {
	k.t.Helper()
	dir := k.t.TempDir()
	for _, args := range [][]string{{"init", "--quiet", "--initial-branch=main"}, {"commit", "--quiet", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			k.t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// run runs the next task of the queue, and gives it with its report and what claude was asked in that run.
func (k unreadKit) run() (store.Task, factory.Report, string) {
	k.t.Helper()
	t, ok, err := k.s.Store.Claim()
	if err != nil || !ok {
		k.t.Fatalf("no task to run: %v", err)
	}
	os.Remove(filepath.Join(k.state, "count"))
	for _, was := range k.files("prompt-*") {
		os.Remove(was)
	}
	if _, err := k.exec.Run(context.Background(), t, nil); err != nil {
		k.t.Fatal(err)
	}
	var r factory.Report
	t, _ = k.s.Store.Get(t.ID)
	if err := json.Unmarshal(t.Report, &r); err != nil {
		k.t.Fatal(err)
	}
	asked, _ := os.ReadFile(filepath.Join(k.state, "prompt-1"))
	args, _ := os.ReadFile(filepath.Join(k.state, "args-1"))
	return t, r, string(args) + string(asked)
}

func (k unreadKit) files(glob string) []string {
	fs, _ := filepath.Glob(filepath.Join(k.state, glob))
	return fs
}

// signOut has the next run end as Claude Code says that nobody is signed in.
func (k unreadKit) signOut() {
	k.t.Helper()
	broken := filepath.Join(k.state, "broken")
	if err := os.WriteFile(broken, nil, 0o644); err != nil {
		k.t.Fatal(err)
	}
	defer os.Remove(broken)
	if t, _, _ := k.run(); !signedOut(t) {
		k.t.Fatalf("the task is %s, %q", t.State, t.Error)
	}
}

// unread has the next run find out that claude -p does not read the subscription, and the server read its account so.
func (k unreadKit) unread() {
	k.t.Helper()
	k.signOut()
	known := subscribed("~/.claude", "me@example.com", nil)
	known.Unread = true
	if err := k.s.KeepAccount("", account.Report{Accounts: &account.Accounts{Tasks: "~/.claude", Known: []account.Known{known}}}); err != nil {
		k.t.Fatal(err)
	}
}

// TestATaskToldSomethingNoAgentHeardIsToldItAgain has a task find the subscription unread, twice in a row, in the round
// that was to hear the user's answer, or what kamar had it fix in its pull request.
func TestATaskToldSomethingNoAgentHeardIsToldItAgain(t *testing.T) {
	for name, errand := range map[string]string{"the user's answer": "", "what kamar had it fix": "The CI of your pull request failed: lint."} {
		t.Run(name, func(t *testing.T) {
			k := setupUnread(t)
			a, _ := k.s.Store.Add(store.Task{Source: k.source(), Text: "Add work.txt"})
			if got, _, _ := k.run(); got.State != store.Waiting {
				t.Fatalf("the task is %s, %q", got.State, got.Error)
			}
			said, rounds := "B, in one line.", 1
			if err := k.s.Store.Answer(a.ID, said); err != nil {
				t.Fatal(err)
			}
			if errand != "" {
				if got, _, _ := k.run(); got.State != store.Done {
					t.Fatalf("the task is %s, %q", got.State, got.Error)
				}
				said, rounds = errand, 2
				if err := k.s.Store.GoOnForKamar(a.ID, said); err != nil {
					t.Fatal(err)
				}
			}
			k.unread()
			k.unread()
			// It waits as it was before, with nothing of the runs Claude Code did not do.
			var waits factory.Report
			queued, _ := k.s.Store.Get(a.ID)
			if json.Unmarshal(queued.Report, &waits); queued.Reply != said || waits.NeedsHuman || waits.Why != "" || len(waits.Rounds) != rounds {
				t.Errorf("it waits with %q and %s", queued.Reply, queued.Report)
			}
			got, r, asked := k.run()
			if got.State != store.Done || !strings.Contains(asked, "--resume first") {
				t.Errorf("the task is %s, %q, and ran with %s", got.State, got.Error, asked)
			}
			if strings.Count(asked, said) != 1 || strings.Contains(asked, store.SubscriptionBack) || r.Last().Told != said {
				t.Errorf("its agent was not told %q, once:\n%s", said, asked)
			}
			if answers := strings.Contains(asked, "The user answered your question"); answers != (errand == "") {
				t.Errorf("told as an answer: %v\n%s", answers, asked)
			}
			if n := len(r.Rounds); n != rounds+1 || r.Last().Number != n {
				t.Errorf("the task has %d rounds, the last one number %d", n, r.Last().Number)
			}
		})
	}
	if !strings.HasPrefix(store.SubscriptionBack, factory.SubscriptionBack) {
		t.Error("the store and the factory do not say the same")
	}
}

// TestATaskWhoseAgentHeardGoesOnWithNothingElse has Claude Code stop before the task's agent did anything, with nothing
// said and with what the user said, and at the review, once its agent heard the answer.
func TestATaskWhoseAgentHeardGoesOnWithNothingElse(t *testing.T) {
	k := setupUnread(t)
	k.s.Store.Add(store.Task{Source: k.source(), Text: "Add work.txt"})
	k.unread()
	_, r, asked := k.run()
	if r.Last().Told != store.SubscriptionBack || strings.Contains(asked, "What the user said") || !strings.Contains(asked, "Add work.txt") {
		t.Errorf("one that starts again was told %q:\n%s", r.Last().Told, asked)
	}
	// What the user said as it was to start again is said to the agent that does.
	again, _ := k.s.Store.Add(store.Task{Source: k.source(), Text: "Add another.txt"})
	k.signOut()
	if err := k.s.Store.Answer(again.ID, "Name it b.txt."); err != nil {
		t.Fatal(err)
	}
	k.unread()
	if _, r, asked = k.run(); r.Last().Told != "Name it b.txt." || strings.Count(asked, "Name it b.txt.") != 1 || !strings.Contains(asked, "Add another.txt") {
		t.Errorf("one that starts again was told %q:\n%s", r.Last().Told, asked)
	}
	heard := factory.Report{NeedsHuman: true, Why: agent.ErrSignedOut.Error(), Rounds: []factory.Round{
		{Number: 1, Agent: agent.Result{SessionID: "first"}}, {Number: 2, Agent: agent.Result{SessionID: "first"}, Told: "B", CommittedBy: true}}}
	if _, said := heard.BeforeUnheard(); said != "" {
		t.Errorf("told again what its agent heard: %q", said)
	}
}

// TestThePlannerIsNotAnsweredByKamar has the planner of an issue find the subscription unread, before it asked anything
// and with the user's answer: what kamar says as it goes on is not the user's.
func TestThePlannerIsNotAnsweredByKamar(t *testing.T) {
	k := setupUnread(t)
	a, _ := k.s.Store.Add(store.Task{Source: k.source(), Text: "Greet better", Plan: true})
	k.unread()
	got, r, asked := k.run()
	if got.State != store.Waiting || r.Plan == nil || len(r.Plan.Answers) != 0 {
		t.Fatalf("the task is %s, %q, with the plan %+v", got.State, got.Error, r.Plan)
	}
	if strings.Contains(asked, "claude -p did not read") || !strings.Contains(asked, "you turn the issue into its task") {
		t.Errorf("the planner that asked nothing yet was asked:\n%s", asked)
	}
	if err := k.s.Store.Answer(a.ID, "B, in one line."); err != nil {
		t.Fatal(err)
	}
	k.unread()
	k.unread()
	got, r, asked = k.run()
	if got.State != store.Done || len(r.Plan.Answers) != 1 || r.Plan.Answers[0] != "B, in one line." {
		t.Fatalf("the task is %s, %q, with the answers %q", got.State, got.Error, r.Plan.Answers)
	}
	if strings.Contains(asked, "claude -p did not read") || !strings.Contains(asked, "The user answered your questions:") ||
		!strings.Contains(asked, "B, in one line.") || !strings.Contains(asked, "--resume plan") {
		t.Errorf("the planner was asked:\n%s", asked)
	}
}

// TestNobodyHearsOfATaskThatGoesOnByItself has a task of a computer, and one of kamar's server, end as Claude Code said
// that nobody is signed in, before their accounts are read again: its issue and the user hear of it only once kamar
// knows that the user has to sign in.
func TestNobodyHearsOfATaskThatGoesOnByItself(t *testing.T) {
	unread := subscribed("~/.claude", "me@example.com", nil)
	unread.Unread = true
	for name, c := range map[string]struct {
		server bool
		read   account.Known
		heard  int
	}{
		"a computer whose subscription is not read":  {false, unread, 0},
		"a computer with nobody signed in":           {false, account.Known{Folder: "~/.claude"}, 1},
		"the server, whose subscription is not read": {true, unread, 0},
		"the server, with nobody signed in":          {true, account.Known{Folder: "~/.claude"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			k := setup(t)
			k.pair()
			heard, ended := make(chan string, 4), make(chan struct{})
			k.s.OnFinish = func(ctx context.Context, id string) {
				k.s.OnceEnded(func() bool { return false }, func(_ context.Context, id string) { heard <- id })(ctx, id)
				close(ended)
			}
			told := func() int {
				k.s.lookForNews(t.Context())
				k.s.news.mu.Lock()
				defer k.s.news.mu.Unlock()
				return len(k.s.news.told)
			}
			var id string
			var read func()
			if c.server {
				keeper := &account.Keeper{Data: t.TempDir(), Bin: "/nonexistent/claude", Own: func() string { return "" }, Say: func(string) {},
					Tell: func(context.Context, account.Report) error {
						return k.s.KeepAccount("", account.Report{Accounts: &account.Accounts{Tasks: "~/.claude", Known: []account.Known{c.read}}})
					}}
				k.s.Accounts = keeper
				a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a"})
				k.s.Store.Start(a.ID)
				k.s.Store.Finish(a.ID, store.NeedsHuman, json.RawMessage(`{"NeedsHuman":true}`), agent.ErrSignedOut.Error())
				id, read = a.ID, func() { go keeper.Run(t.Context()) }
				go k.s.OnFinish(t.Context(), id)
			} else {
				desk := k.worker("workstation", 1)
				a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
				desk.claim("workstation", 1, nil)
				end, _ := json.Marshal(map[string]any{"state": store.NeedsHuman, "report": map[string]any{"NeedsHuman": true}, "failure": agent.ErrSignedOut.Error()})
				if code, body := desk.do("POST", "/api/worker/tasks/"+a.ID+"/finish", string(end)); code != 200 {
					t.Fatalf("finishing: %d %s", code, body)
				}
				id, read = a.ID, func() { desk.tell("~/.claude", c.read) }
			}
			select {
			case <-ended:
				t.Fatal("it did not wait for the account to be read")
			case <-time.After(300 * time.Millisecond):
			}
			if n := told(); len(heard) != 0 || n != 0 {
				t.Errorf("before the account is read, %d heard and the user got %d notices", len(heard), n)
			}
			read()
			select {
			case <-ended:
			case <-time.After(10 * time.Second):
				t.Fatal("it still waits, once the account is read")
			}
			if n := told(); len(heard) != c.heard || n != c.heard {
				t.Errorf("once it is read, %d heard and the user got %d notices, not %d", len(heard), n, c.heard)
			}
			if got, _ := k.s.Store.Get(id); (got.State == store.Queued) != (c.heard == 0) {
				t.Errorf("the task is %s", got.State)
			}
			// Another process, as kamar watch, knows it too, though all of it went in the same second.
			if (&Server{Store: k.s.Store, Config: k.s.Config}).Unsettled(mustTask(t, k, id)) {
				t.Error("for another process the task may still go on by itself")
			}
		})
	}
}

// TestTheUserHearsOfATaskThatStaysWithNothingElseMoving has a task of a computer end as Claude Code said that nobody is
// signed in, with kamar serve watching the store: the user hears of it as soon as kamar knows it stays, whether the
// computer says so or never answers, though nothing else in the store changes. Meanwhile, the tools say it is unsettled.
func TestTheUserHearsOfATaskThatStaysWithNothingElseMoving(t *testing.T) {
	for name, settle := range map[string]func(desk *worker, clock *testClock){
		"the computer says nobody is signed in": func(desk *worker, _ *testClock) { desk.tell("~/.claude", account.Known{Folder: "~/.claude"}) },
		"the computer never answers":            func(_ *worker, clock *testClock) { clock.add(doubtFor) },
	} {
		t.Run(name, func(t *testing.T) {
			k := setup(t)
			k.pair()
			clock := &testClock{at: time.Now()}
			k.s.Now, k.s.Tools.Unsettled = clock.now, k.s.Unsettled
			desk := k.worker("workstation", 1)
			a, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "a", Machine: "workstation"})
			desk.claim("workstation", 1, nil)
			unsettled := func() bool {
				_, list := k.do("GET", "/api/tasks", "")
				_, one := k.do("GET", "/api/tasks/"+a.ID, "")
				inList, inOne := strings.Contains(list, `"unsettled":true`), strings.Contains(one, `"unsettled":true`)
				if inList != inOne {
					t.Errorf("list_tasks says unsettled = %v, and get_task %v", inList, inOne)
				}
				return inOne
			}
			if unsettled() {
				t.Error("a running task is unsettled")
			}
			go k.s.watch(k.s.ctx, 10*time.Millisecond)
			end, _ := json.Marshal(map[string]any{"state": store.NeedsHuman, "report": map[string]any{"NeedsHuman": true}, "failure": agent.ErrSignedOut.Error()})
			if code, body := desk.do("POST", "/api/worker/tasks/"+a.ID+"/finish", string(end)); code != 200 {
				t.Fatalf("finishing: %d %s", code, body)
			}
			// The watch saw the task end, and the store as it stays.
			time.Sleep(200 * time.Millisecond)
			if !unsettled() {
				t.Error("the task that may go on by itself is not unsettled")
			}
			events, stop := k.s.Hub.Subscribe()
			defer stop()
			before, _ := k.s.Store.Version()
			settle(desk, clock)
			var notified, changed bool
			for timeout := time.After(10 * time.Second); !notified || !changed; {
				select {
				case e := <-events:
					if n, ok := e.Data.(told); ok && e.Type == "notify" && n.h.Kind == hNeedsHuman && n.h.Task == a.ID {
						notified = true
					}
					// What the apps and kamar watch look at again, once the task is settled.
					changed = changed || e.Type == "changed" && !k.s.Unsettled(mustTask(t, k, a.ID))
				case <-timeout:
					t.Fatalf("the user was notified = %v, and whoever watches was told to look again = %v", notified, changed)
				}
			}
			if after, _ := k.s.Store.Version(); after != before {
				t.Error("something else in the store changed, which this test is not to need")
			}
			if unsettled() {
				t.Error("the task that waits for the user is still unsettled")
			}
		})
	}
}

func mustTask(t *testing.T, k *kit, id string) store.Task {
	t.Helper()
	got, err := k.s.Store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}
