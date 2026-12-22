package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

const usage = `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.2,"resetsAt":4102444800,"status":"allowed"},"seven_day":{"utilization":0.6,"resetsAt":4102444800,"status":"allowed"}}}}`
const result = `{"type":"result","subtype":"success","is_error":false,"result":"Did it.","session_id":"s","num_turns":3}`

func source(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet", "--initial-branch=main"}, {"commit", "--quiet", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// setup makes a store and a factory whose agent runs body and then reports a result and the plan's usage.
func setup(t *testing.T, body string) (*store.Store, factory.Factory) {
	t.Helper()
	return reporting(t, body, usage)
}

// reporting is setup with the plan's usage that every run of claude reports, the task's agent and the run that writes
// the pull request's title and description alike, as both run on the same plan.
func reporting(t *testing.T, body, usage string) (*store.Store, factory.Factory) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	bin := filepath.Join(t.TempDir(), "claude")
	// Asked for the pull request's title and description, as at the end of every task, it answers at once and changes
	// nothing, as the agent is told to: body is what it does as the task's agent.
	script := "#!/bin/sh\ncase \" $* \" in *\" --input-format stream-json \"*) read -r prompt ;; *) prompt=$(cat) ;; esac\n" +
		"case $prompt in *\"write the pull request's description\"*) echo '" + usage + "'; echo '" + result + "'; exit 0 ;; esac\n" +
		body + "\necho '" + usage + "'\necho '" + result + "'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return s, factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin},
		Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"}}
}

type fakePublisher struct {
	fail   bool
	opened int
	pushed int
	edited []github.PR
	// head is the commit the branch points to on GitHub, and live makes pushing and opening fail once their context
	// ends.
	head string
	live bool
	// branch is the branch it pushed last, and prHead the head of the pull request it opened last.
	branch, prHead string
	public         bool
	// body is the text of the pull request on GitHub: the one it opened or edited last, or, once its agent edits it
	// by GitHub's API, what agentBody holds.
	body, agentBody string
	// editing, when set, runs while the pull request is opened or edited, as a user who has the task go on meanwhile.
	editing func()
}

func (p *fakePublisher) PRBody(context.Context, int) (string, error) {
	if p.agentBody != "" {
		if data, err := os.ReadFile(p.agentBody); err == nil {
			p.body = string(data)
			p.agentBody = ""
		}
	}
	return p.body, nil
}

func (p *fakePublisher) Push(ctx context.Context, w repo.Worktree) error {
	if p.live && ctx.Err() != nil {
		return ctx.Err()
	}
	p.pushed++
	p.branch = w.Branch
	return nil
}

// Public says the repository is private, as GitHub would, unless public says it became public.
func (p *fakePublisher) Public(context.Context) (bool, error) { return p.public, nil }

func (p *fakePublisher) Pushed(_ context.Context, _, sha string) (bool, error) {
	return p.head != "" && p.head == sha, nil
}

func (p *fakePublisher) EditPR(_ context.Context, number int, pr github.PR) error {
	if number != 9 {
		return errors.New("no such pull request")
	}
	p.edited = append(p.edited, pr)
	p.body = pr.Body
	if p.editing != nil {
		p.editing()
	}
	return nil
}

func (p *fakePublisher) OpenPR(ctx context.Context, pr github.PR) (github.Opened, error) {
	if p.live && ctx.Err() != nil {
		return github.Opened{}, ctx.Err()
	}
	if p.fail {
		return github.Opened{}, errors.New("github is down")
	}
	p.opened++
	p.prHead = pr.Head
	p.body = pr.Body
	if p.editing != nil {
		p.editing()
	}
	return github.Opened{Number: 9, URL: "https://github.com/acme/api/pull/9"}, nil
}

func TestADoneTaskGetsItsPullRequest(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	p := &fakePublisher{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt", WantsPR: true})
	if err := s.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.State != store.Done || got.PRNumber != 9 || got.Error != "" || !strings.Contains(string(got.Report), `"Commits":[`) {
		t.Errorf("task = %+v", got)
	}
	if u, _, _ := s.Usage(); u.SevenDay.Utilization != 0.6 {
		t.Errorf("the plan's usage was not kept: %+v", u)
	}
}

func TestThePullRequestOfALinearIssuesTaskComesFromABranchWithTheIssue(t *testing.T) {
	for issue, suffix := range map[string]string{"ENG-245": "-eng-245", "": "", "acme/api#3": ""} {
		s, f := setup(t, "echo hi > done.txt")
		p := &fakePublisher{}
		e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
		task, _ := s.Add(store.Task{Source: source(t), Issue: issue, Text: "Add done.txt", WantsPR: true})
		if err := s.Start(task.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Run(context.Background(), task, nil); err != nil {
			t.Fatal(err)
		}
		want := "kamar/" + task.ID + suffix
		if got, _ := s.Get(task.ID); got.State != store.Done || got.PRNumber != 9 || p.branch != want || p.prHead != want {
			t.Errorf("issue %q: pushed %q and opened from %q, want %q; task = %+v", issue, p.branch, p.prHead, want, got)
		}
	}
}

func TestPublishingAgainNeedsNoAgent(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	p := &fakePublisher{fail: true}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt", WantsPR: true})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err == nil || !strings.Contains(err.Error(), "github is down") {
		t.Fatalf("Run = %v", err)
	}
	got, _ := s.Get(task.ID)
	if got.State != store.Done || got.PRURL != "" || !strings.Contains(got.Error, "publishing: github is down") {
		t.Fatalf("after a failed publish: %+v", got)
	}
	p.fail = false
	f.Runner.Binary = "/nonexistent"
	e.Factory = f
	pr, err := e.Publish(context.Background(), got)
	if err != nil || pr.Number != 9 {
		t.Fatalf("Publish = %+v, %v", pr, err)
	}
	if got, _ := s.Get(task.ID); got.PRNumber != 9 || got.Error != "" {
		t.Errorf("after publishing again: %+v", got)
	}
	notDone, _ := s.Add(store.Task{Source: "x", Text: "y"})
	if _, err := e.Publish(context.Background(), notDone); err == nil {
		t.Error("a queued task was published")
	}
}

// cancelOnFinish records in the store and cancels the run once it is finished, as a computer that runs it for kamar's
// server does when the server no longer has it running.
type cancelOnFinish struct {
	*store.Store
	cancel context.CancelCauseFunc
}

func (c cancelOnFinish) Finish(id string, state store.State, report json.RawMessage, failure string) error {
	err := c.Store.Finish(id, state, report, failure)
	c.cancel(ErrStopped)
	return err
}

func TestATaskCancelledOnceFinishedStillGetsItsPullRequest(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	p := &fakePublisher{live: true}
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	e := Exec{Store: s, Record: cancelOnFinish{s, cancel}, Factory: f,
		Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt", WantsPR: true})
	if err := s.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Run(ctx, task, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.State != store.Done || got.PRNumber != 9 || got.Error != "" || p.pushed != 1 {
		t.Errorf("task = %s, PR %d, %q; pushed %d", got.State, got.PRNumber, got.Error, p.pushed)
	}
}

func TestPublishingABranchAlreadyPushedDoesNotPushIt(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	p := &fakePublisher{fail: true}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt", WantsPR: true})
	s.Start(task.ID)
	r, err := e.Run(context.Background(), task, nil)
	if err == nil || len(r.Log) == 0 {
		t.Fatalf("Run = %v, log %+v", err, r.Log)
	}
	if err := os.RemoveAll(r.Worktree.Dir); err != nil {
		t.Fatal(err)
	}
	p.fail, p.pushed, p.head = false, 0, r.Log[len(r.Log)-1].SHA
	got, _ := s.Get(task.ID)
	pr, err := e.Publish(context.Background(), got)
	if err != nil || pr.Number != 9 || p.pushed != 0 {
		t.Fatalf("Publish = %+v, %v; pushed %d", pr, err, p.pushed)
	}
	if got, _ := s.Get(task.ID); got.PRNumber != 9 || got.Error != "" {
		t.Errorf("after publishing: %+v", got)
	}
}

func TestARunningTaskStopsWhenAsked(t *testing.T) {
	s, f := setup(t, "sleep 30")
	e := Exec{Store: s, Factory: f, stopEvery: 20 * time.Millisecond}
	e.Factory.Runner.Grace = 100 * time.Millisecond
	task, _ := s.Add(store.Task{Source: source(t), Text: "Take long"})
	if err := s.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error)
	go func() {
		_, err := e.Run(context.Background(), task, nil)
		ended <- err
	}()
	time.Sleep(300 * time.Millisecond)
	if stopping, err := s.Cancel(task.ID, store.Stop{By: store.StopByUser}); !stopping || err != nil {
		t.Fatalf("Cancel = %v, %v", stopping, err)
	}
	select {
	case err := <-ended:
		if !errors.Is(err, ErrStopped) {
			t.Errorf("Run = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the task did not stop")
	}
	if got, _ := s.Get(task.ID); got.State != store.Cancelled || got.Error != "stopped on request" {
		t.Errorf("a stopped task = %s, %q", got.State, got.Error)
	}
}

func TestATaskWhoseComputerWentOffBeforeItsFirstReportGoesOnOnTheServer(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	d, _, err := s.AddDevice("attic")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetMachine(d.ID, "attic", 1); err != nil {
		t.Fatal(err)
	}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt", Machine: "attic"})
	// Its computer goes off twice before its agent starts: kamar has it start anew there only once.
	for range 2 {
		if _, ok, err := s.ClaimFor("attic", d.ID); !ok || err != nil {
			t.Fatalf("the attic took nothing: %v", err)
		}
		if n, err := s.Lapse(-time.Minute); n != 1 || err != nil {
			t.Fatalf("Lapse = %d, %v", n, err)
		}
	}
	if _, err := s.ChangeMachine(task.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(task.ID, "Go on there."); err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := s.Claim()
	if !ok || err != nil {
		t.Fatalf("the server took nothing: %v", err)
	}
	r, err := Exec{Store: s, Factory: f}.Run(context.Background(), claimed, nil)
	if err != nil || len(r.Rounds) != 1 || r.Rounds[0].Told != "Go on there." {
		t.Fatalf("on the server: %+v, %v", r, err)
	}
	if got, _ := s.Get(task.ID); got.State != store.Done || got.Machine != "" || got.RanOn != store.ServerMachine {
		t.Errorf("it is %s on %q, with its worktree on %q: %s", got.State, got.Machine, got.RanOn, got.Error)
	}
}

func TestTheWorkerKeepsToItsAgents(t *testing.T) {
	marks := t.TempDir()
	// Each agent marks its start, waits until another runs with it or every task started, waits a little more for any
	// that would run beyond the limit, notes how many are running, and marks its end.
	s, f := setup(t, `id=$(basename "$PWD"); touch "`+marks+`/$id.start"
running() { echo $(( $(ls "`+marks+`"/*.start | wc -l) - $(ls "`+marks+`"/*.end 2>/dev/null | wc -l) )); }
i=0; while [ $(running) -lt 2 ] && [ $(ls "`+marks+`"/*.start | wc -l) -lt 3 ] && [ $i -lt 400 ]; do i=$((i+1)); sleep 0.05; done
sleep 0.4
echo "$(running)" >> "`+marks+`/peaks"; touch "`+marks+`/$id.end"; echo hi > done.txt`)
	src := source(t)
	for i := range 3 {
		s.Add(store.Task{Source: src, Text: "task " + strconv.Itoa(i)})
	}
	var mu sync.Mutex
	var said []string
	w := &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 2, Every: 50 * time.Millisecond,
		Say: func(line string) { mu.Lock(); said = append(said, line); mu.Unlock() }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- w.Run(ctx) }()
	deadline := time.Now().Add(20 * time.Second)
	for {
		tasks, _ := s.List(10)
		finished := 0
		for _, task := range tasks {
			if task.State == store.Done {
				finished++
			}
		}
		if finished == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the tasks did not finish: %+v", tasks)
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(marks, "peaks"))
	peak := 0
	for _, line := range strings.Fields(string(data)) {
		n, _ := strconv.Atoi(line)
		peak = max(peak, n)
	}
	if peak != 2 {
		t.Errorf("at most %d agents ran at once, not 2: %q", peak, data)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(said) != 6 {
		t.Errorf("the worker said: %q", said)
	}
}

func TestTheWorkerWaitsForThePlan(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	reset := time.Now().Add(time.Hour)
	if err := s.SetUsage(agent.Usage{FiveHour: agent.Window{Utilization: 0.95, ResetsAt: reset}}); err != nil {
		t.Fatal(err)
	}
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	var said []string
	w := &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 1, Every: 20 * time.Millisecond, Pause: plan.Limits{FiveHour: 0.9},
		Say: func(line string) { said = append(said, line) }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	now := time.Now()
	(&fakeClock{at: now, end: now.Add(300 * time.Millisecond), stop: cancel}).drive(w)
	if err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.State != store.Queued {
		t.Errorf("a task was taken while the plan was at its limit: %s", got.State)
	}
	if len(said) != 1 || !strings.Contains(said[0], "paused until") || !strings.Contains(said[0], "95% of the five-hour window") {
		t.Errorf("the worker said: %q", said)
	}
	w.now = func() time.Time { return reset.Add(time.Second) }
	if until, _ := w.paused(); !until.IsZero() {
		t.Error("the worker still waits after the window started over")
	}
}

func TestNoTaskStartsOnTheServerWhileItIsHeld(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	if err := s.HoldServer("kamar waits for 1 task to end to update itself to bbbbbbb"); err != nil {
		t.Fatal(err)
	}
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	var mu sync.Mutex
	var said []string
	w := &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 1, Every: 20 * time.Millisecond,
		Say: func(line string) { mu.Lock(); said = append(said, line); mu.Unlock() }}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	for ctx.Err() == nil {
		mu.Lock()
		n := len(said)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if got, _ := s.Get(task.ID); got.State != store.Queued {
		t.Fatalf("a task was taken while the server was held: %s", got.State)
	}
	s.HoldServer("")
	for ctx.Err() == nil {
		if got, _ := s.Get(task.ID); got.State == store.Done {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
	if got, _ := s.Get(task.ID); got.State != store.Done {
		t.Errorf("once the server goes on, the task is %s", got.State)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(said) < 2 || !strings.Contains(said[0], "update itself") || said[1] != "kamar's server starts its tasks again" {
		t.Errorf("the worker said: %q", said)
	}
}

func TestAHoldThatBeganWhileAllAgentsWorkedKeepsTheNextTask(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "go")
	s, f := setup(t, "while [ ! -e '"+gate+"' ]; do sleep 0.05; done\necho hi > done.txt")
	first, _ := s.Add(store.Task{Source: source(t), Text: "first"})
	w := &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 1, Every: 20 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	for ctx.Err() == nil {
		if got, _ := s.Get(first.ID); got.State == store.Running {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := s.HoldServer("kamar waits for 1 task to end to update itself to bbbbbbb"); err != nil {
		t.Fatal(err)
	}
	next, _ := s.Add(store.Task{Source: source(t), Text: "next"})
	os.WriteFile(gate, nil, 0o644)
	for ctx.Err() == nil {
		if got, _ := s.Get(first.ID); got.State != store.Running {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	if got, _ := s.Get(next.ID); got.State != store.Queued {
		t.Errorf("the next task, once the slot freed while the server is held, is %s", got.State)
	}
	cancel()
	<-done
}

// whileAllAgentsWork runs a worker of two agents on two tasks whose agents wait for a gate and report the plan's usage
// as reports says, and has hold begin once both run and the worker waits for a slot. It opens the gate and checks that
// the next task, queued meanwhile, does not start once both ended; then it has free end the hold, and checks the next
// task runs.
func whileAllAgentsWork(t *testing.T, w func(s *store.Store, f factory.Factory) *Worker, reports string, hold, free func(s *store.Store)) {
	t.Helper()
	gate := filepath.Join(t.TempDir(), "go")
	s, f := reporting(t, "while [ ! -e '"+gate+"' ]; do sleep 0.05; done\necho hi > done.txt", reports)
	first, _ := s.Add(store.Task{Source: source(t), Text: "first"})
	second, _ := s.Add(store.Task{Source: source(t), Text: "second"})
	worker := w(s, f)
	var mu sync.Mutex
	var said []string
	worker.Say = func(line string) { mu.Lock(); said = append(said, line); mu.Unlock() }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	for ctx.Err() == nil {
		a, _ := s.Get(first.ID)
		b, _ := s.Get(second.ID)
		if a.State == store.Running && b.State == store.Running {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	next, _ := s.Add(store.Task{Source: source(t), Text: "next"})
	// The worker waits for a slot now, past where each turn looks at what holds the queue.
	time.Sleep(200 * time.Millisecond)
	hold(s)
	os.WriteFile(gate, nil, 0o644)
	for ctx.Err() == nil {
		a, _ := s.Get(first.ID)
		b, _ := s.Get(second.ID)
		if a.State != store.Running && b.State != store.Running {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(400 * time.Millisecond)
	if got, _ := s.Get(next.ID); got.State != store.Queued {
		t.Errorf("the next task, once a slot freed while the queue was held, is %s", got.State)
	}
	free(s)
	for ctx.Err() == nil {
		if got, _ := s.Get(next.ID); got.State == store.Done {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
	if got, _ := s.Get(next.ID); got.State != store.Done {
		t.Errorf("once the queue goes on, the next task is %s", got.State)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Logf("the worker said: %q", said)
}

func TestAPauseThatBeganWhileAllAgentsWorkedKeepsTheNextTask(t *testing.T) {
	whileAllAgentsWork(t, func(s *store.Store, f factory.Factory) *Worker {
		return &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 2, Every: 20 * time.Millisecond}
	}, usage, func(s *store.Store) {
		if err := s.SetPaused(true); err != nil {
			t.Fatal(err)
		}
	}, func(s *store.Store) { s.SetPaused(false) })
}

func TestThePlansLimitReachedWhileAllAgentsWorkedKeepsTheNextTask(t *testing.T) {
	// The agents, and the runs that write their pull requests' text after them, report the plan at 95% of its five-hour
	// window as they end.
	full := strings.Replace(usage, `"five_hour":{"utilization":0.2`, `"five_hour":{"utilization":0.95`, 1)
	whileAllAgentsWork(t, func(s *store.Store, f factory.Factory) *Worker {
		return &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 2, Every: 20 * time.Millisecond, Pause: plan.Limits{FiveHour: 0.9}}
	}, full, func(*store.Store) {}, func(s *store.Store) {
		if err := s.SetUsage(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.2, ResetsAt: time.Now().Add(time.Hour)}}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestNoTaskStartsWhileTheQueueIsPaused(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	if err := s.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	if p, since, _ := s.Paused(); !p || since.IsZero() {
		t.Fatalf("Paused = %v, %v", p, since)
	}
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	var mu sync.Mutex
	var said []string
	w := &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 1, Every: 20 * time.Millisecond,
		Say: func(line string) { mu.Lock(); said = append(said, line); mu.Unlock() }}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	for ctx.Err() == nil {
		mu.Lock()
		held := len(said) > 0
		mu.Unlock()
		if held {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if got, _ := s.Get(task.ID); got.State != store.Queued {
		t.Fatalf("a task was taken while the queue was paused: %s", got.State)
	}
	s.SetPaused(false)
	for ctx.Err() == nil {
		if got, _ := s.Get(task.ID); got.State == store.Done {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
	if got, _ := s.Get(task.ID); got.State != store.Done {
		t.Errorf("after resuming, the task is %s", got.State)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(said) < 2 || !strings.Contains(said[0], "paused") || said[1] != "the queue goes on" {
		t.Errorf("the worker said: %q", said)
	}
}

// countingIntake queues a task through add on its first poll, keeps when each poll came by clock, and calls polled
// after each with how many there were.
type countingIntake struct {
	mu     sync.Mutex
	polls  int
	at     []time.Time
	add    func()
	clock  func() time.Time
	polled func(n int)
}

func (c *countingIntake) Poll(context.Context) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.polls++
	if c.clock != nil {
		c.at = append(c.at, c.clock())
	}
	if c.polled != nil {
		c.polled(c.polls)
	}
	if c.polls == 1 && c.add != nil {
		c.add()
		return 1, nil
	}
	return 0, nil
}

func TestTheWorkerTakesWhatTheIntakeQueuesAndTellsWhenItEnds(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	src := source(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start := time.Date(2030, 1, 7, 9, 0, 0, 0, time.UTC)
	clock := &fakeClock{at: start, end: start.Add(time.Hour), stop: cancel, pace: time.Millisecond}
	var mu sync.Mutex
	var finished []string
	in := &countingIntake{add: func() { s.Add(store.Task{Source: src, Text: "from the intake"}) }, clock: clock.now,
		polled: func(n int) {
			mu.Lock()
			defer mu.Unlock()
			if n >= 5 && len(finished) > 0 {
				cancel()
			}
		}}
	w := &Worker{Exec: Exec{Store: s, Factory: f, OnFinish: func(_ context.Context, id string) { mu.Lock(); finished = append(finished, id); mu.Unlock() }},
		Agents: 1, Every: 20 * time.Millisecond, Intake: in, PollEvery: 100 * time.Millisecond}
	clock.drive(w)
	if err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	tasks, _ := s.List(5)
	if len(tasks) != 1 || tasks[0].State != store.Done {
		t.Fatalf("tasks = %+v", tasks)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(finished) != 1 || finished[0] != tasks[0].ID {
		t.Errorf("finished = %v", finished)
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if len(in.at) < 5 {
		t.Fatalf("the intake was polled %d times, in %s", len(in.at), clock.now().Sub(start))
	}
	for i, at := range in.at {
		if want := start.Add(time.Duration(i) * 100 * time.Millisecond); !at.Equal(want) {
			t.Errorf("poll %d came %s after the start, not every 100 ms", i+1, at.Sub(start))
		}
	}
}

func TestATaskThatAsksWaitsAndGoesOnOnceAnswered(t *testing.T) {
	st := t.TempDir()
	s, f := setup(t, `if [ ! -f "`+st+`/asked" ]; then touch "`+st+`/asked"
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"Looked.\nQUESTION FOR THE USER\nA or B?","session_id":"s"}'; exit 0; fi
echo hi > done.txt`)
	p := &fakePublisher{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt", WantsPR: true})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.State != store.Waiting || got.Error != "" || p.opened != 0 || !strings.Contains(string(got.Report), `"Question":"A or B?"`) {
		t.Fatalf("a task whose agent asks = %+v", got)
	}
	if err := s.Answer(task.ID, "B"); err != nil {
		t.Fatal(err)
	}
	again, ok, err := s.Claim()
	if err != nil || !ok {
		t.Fatalf("Claim = %v, %v", ok, err)
	}
	if _, err := e.Run(context.Background(), again, nil); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(task.ID)
	var r factory.Report
	if err := json.Unmarshal(got.Report, &r); err != nil {
		t.Fatal(err)
	}
	if got.State != store.Done || p.opened != 1 || len(r.Rounds) != 2 || r.Rounds[1].Told != "B" || r.Rounds[0].Asked != "A or B?" {
		t.Errorf("after the answer: %+v, rounds %+v", got, r.Rounds)
	}
}

func TestATaskThatGoesOnUpdatesItsPullRequest(t *testing.T) {
	st := t.TempDir()
	s, f := setup(t, `n=$(( $(cat "`+st+`/n" 2>/dev/null || echo 0) + 1 )); echo $n > "`+st+`/n"
echo $n > "w$n.txt"; if [ $n -ge 3 ]; then touch fixed.txt; fi`)
	p := &fakePublisher{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Fix it", WantsPR: true, Gates: []gates.Gate{{Name: "fixed", Command: "test -f fixed.txt"}}})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.State != store.NeedsHuman || got.PRNumber != 9 || p.opened != 1 {
		t.Fatalf("a task that needs a person = %+v", got)
	}
	if text := prText(t, got); text != "Fix it" {
		t.Errorf("once published, the report keeps as kamar's text %q", text)
	}
	if err := s.Answer(task.ID, "Make fixed.txt."); err != nil {
		t.Fatal(err)
	}
	again, _, _ := s.Claim()
	if _, err := e.Run(context.Background(), again, nil); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(task.ID)
	if got.State != store.Done || p.opened != 1 || p.pushed != 2 || len(p.edited) != 1 || strings.Contains(p.edited[0].Title, "needs human") {
		t.Errorf("after going on: %+v, pushed %d, edited %+v", got, p.pushed, p.edited)
	}
	// Nobody edited its text: what kamar wrote of a task that needed a person goes once it is done.
	if body := p.edited[0].Body; strings.Contains(body, "Needs a human") || strings.Contains(body, "failed") || !strings.Contains(body, "Fix it") {
		t.Errorf("the text of the pull request once done:\n%s", body)
	}
	if text := prText(t, got); text != "Fix it" {
		t.Errorf("once updated, the report keeps as kamar's text %q", text)
	}
}

// prText is what the report of task t keeps as kamar's text of its pull request.
func prText(t *testing.T, task store.Task) string {
	t.Helper()
	var r factory.Report
	if err := json.Unmarshal(task.Report, &r); err != nil {
		t.Fatal(err)
	}
	return r.PRText
}

func TestATaskThatGoesOnWhileItsPullRequestIsPublishedKeepsGoingOn(t *testing.T) {
	s, f := setup(t, `echo x > x.txt`)
	p := &fakePublisher{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Fix it", WantsPR: true, Gates: []gates.Gate{{Name: "fixed", Command: "test -f fixed.txt"}}})
	s.Start(task.ID)
	// While kamar opens its pull request, the task needing a person, the user answers.
	p.editing = func() {
		if err := s.Answer(task.ID, "Make fixed.txt."); err != nil {
			t.Errorf("answering: %v", err)
		}
	}
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.State != store.Queued || got.Reply != "Make fixed.txt." || p.opened != 1 || prText(t, got) != "Fix it" {
		t.Errorf("a task the user had go on while its pull request was opened: %s, reply %q, opened %d, text %q", got.State, got.Reply, p.opened, prText(t, got))
	}
	// Its next run starts from the text kamar kept, so the pull request nobody edited is written anew.
	p.editing = nil
	again, _, _ := s.Claim()
	if _, err := e.Run(context.Background(), again, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.State != store.NeedsHuman || prText(t, got) != "Fix it" || len(p.edited) != 1 || !strings.HasPrefix(p.edited[0].Body, "Fix it\n") {
		t.Errorf("once it ended again: %s, text %q, edited %+v", got.State, prText(t, got), p.edited)
	}
}

func TestATaskWhoseAgentEditsItsPullRequestKeepsTheEdit(t *testing.T) {
	st := t.TempDir()
	// In its second run, the agent rewrites the pull request's text by GitHub's API, with its own sections, and leaves
	// kamar's as they were.
	s, f := setup(t, `n=$(( $(cat "`+st+`/n" 2>/dev/null || echo 0) + 1 )); echo $n > "`+st+`/n"
echo $n > "w$n.txt"; if [ $n -ge 3 ]; then touch fixed.txt
printf '## Qué cambia\n\nCrea fixed.txt.\n\n## Cómo se probó\n\nLo abrí y sale bien.\n\n## Needs a human\n\nThe gates still fail.\n\n## Checks\n\n- fixed: failed\n\nkamar task x, branch y from main, in 2 rounds.\n' > "`+st+`/body"; fi`)
	p := &fakePublisher{agentBody: filepath.Join(st, "body")}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Issue: "ENG-5", Text: "Fix it", WantsPR: true, Gates: []gates.Gate{{Name: "fixed", Command: "test -f fixed.txt"}}})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	opened := p.body
	if got, _ := s.Get(task.ID); got.State != store.NeedsHuman || got.PRNumber != 9 || !strings.Contains(opened, "- fixed: `test -f fixed.txt` failed") {
		t.Fatalf("a task that needs a person = %+v, opened with:\n%s", got, opened)
	}
	if err := s.Answer(task.ID, "Make fixed.txt."); err != nil {
		t.Fatal(err)
	}
	again, _, _ := s.Claim()
	if _, err := e.Run(context.Background(), again, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.State != store.Done || len(p.edited) != 1 {
		t.Fatalf("after going on: %+v, edited %+v", got, p.edited)
	}
	body := p.edited[0].Body
	t.Logf("opened with:\n%s\nthe agent wrote:\n%s\nonce the task ended:\n%s", opened, mustRead(t, filepath.Join(st, "body")), body)
	for _, want := range []string{"## Qué cambia\n\nCrea fixed.txt.", "## Cómo se probó\n\nLo abrí y sale bien.",
		"## Checks\n\n- fixed: `test -f fixed.txt` passed", "kamar task " + task.ID} {
		if !strings.Contains(body, want) {
			t.Errorf("the pull request lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Fix it") || strings.Contains(body, "failed") || strings.Contains(body, "Needs a human") || strings.Contains(body, "kamar task x") || strings.Count(body, "## Checks") != 1 {
		t.Errorf("the pull request lost the agent's text or kept kamar's old sections:\n%s", body)
	}
	// What the agent wrote is not kamar's: a later round keeps it too.
	if text := prText(t, got); text != "Fix it\n\nFixes ENG-5" {
		t.Errorf("after the agent's edit, the report keeps as kamar's text %q", text)
	}
}

func TestARepositoryWithoutFixesOpensItsPullRequestWithoutIt(t *testing.T) {
	for _, links := range []bool{true, false} {
		s, f := setup(t, `echo done > done.txt`)
		p := &fakePublisher{}
		e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil },
			Settings: func(string) config.TaskSettings { return config.TaskSettings{NoFixes: !links} }}
		task, _ := s.Add(store.Task{Source: source(t), Issue: "ENG-5", Text: "Add done.txt", WantsPR: true})
		s.Start(task.ID)
		if _, err := e.Run(context.Background(), task, nil); err != nil {
			t.Fatal(err)
		}
		t.Logf("fixes %v, the pull request:\n%s", links, p.body)
		if p.opened != 1 || strings.Contains(p.body, "Fixes ENG-5") != links || !strings.Contains(p.body, "Add done.txt") {
			t.Errorf("fixes %v: opened %d with\n%s", links, p.opened, p.body)
		}
	}
}

func TestATaskOfAPrivateRepositoryMarkedPublicIsPublishedForAnyoneToRead(t *testing.T) {
	for _, marked := range []bool{true, false} {
		s, f := setup(t, `echo done > done.txt`)
		f.Address = func() string { return "https://kamar.example.com" }
		f.Visibility = func(context.Context, string) (bool, error) { return false, nil }
		p := &fakePublisher{}
		e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil },
			Settings: func(string) config.TaskSettings { return config.TaskSettings{Public: marked} }}
		task, _ := s.Add(store.Task{Source: source(t), Issue: "ENG-5", Text: "Add done.txt for Acme", WantsPR: true})
		s.Start(task.ID)
		if _, err := e.Run(context.Background(), task, nil); err != nil {
			t.Fatal(err)
		}
		got, _ := s.Get(task.ID)
		var r factory.Report
		json.Unmarshal(got.Report, &r)
		commits := git(t, r.Worktree.Dir, "log", "--format=%B", "origin/main..HEAD")
		t.Logf("marked %v: pushed %s, opened on %s with\n%s\ncommits:\n%s", marked, p.branch, p.prHead, p.body, commits)
		if p.opened != 1 || r.Public != marked {
			t.Fatalf("marked %v: opened %d, report public %v", marked, p.opened, r.Public)
		}
		if !marked {
			if !strings.HasPrefix(p.branch, "kamar/") || !strings.Contains(p.body, "Add done.txt for Acme") || !strings.Contains(commits, "Task:") {
				t.Errorf("not marked, the task is not published as before")
			}
			continue
		}
		if !strings.HasPrefix(p.branch, "change/") || p.prHead != p.branch {
			t.Errorf("pushed %q, opened on %q", p.branch, p.prHead)
		}
		for _, leak := range []string{"Acme", "Add done.txt", task.ID, "kamar", "example.com", "Fixes", "Task:"} {
			if strings.Contains(p.body, leak) || strings.Contains(p.branch, leak) || strings.Contains(commits, leak) {
				t.Errorf("the pull request, its branch or its commits say %q", leak)
			}
		}
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestATaskOfARepositoryThatBecamePublicDoesNotPushItsBranch(t *testing.T) {
	st := t.TempDir()
	s, f := setup(t, `n=$(( $(cat "`+st+`/n" 2>/dev/null || echo 0) + 1 )); echo $n > "`+st+`/n"
echo $n > "w$n.txt"; if [ $n -ge 3 ]; then touch fixed.txt; fi`)
	p := &fakePublisher{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Fix it", WantsPR: true, Gates: []gates.Gate{{Name: "fixed", Command: "test -f fixed.txt"}}})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.PRNumber != 9 || p.pushed != 1 {
		t.Fatalf("a task that needs a person = %+v, pushed %d", got, p.pushed)
	}
	p.public = true
	if err := s.Answer(task.ID, "Make fixed.txt."); err != nil {
		t.Fatal(err)
	}
	again, _, _ := s.Claim()
	if _, err := e.Run(context.Background(), again, nil); !errors.Is(err, factory.ErrMadePrivate) {
		t.Errorf("going on: %v", err)
	}
	if got, _ := s.Get(task.ID); p.pushed != 1 || !strings.Contains(got.Error, "a person has to take it") {
		t.Errorf("after going on: %+v, pushed %d", got, p.pushed)
	}
	if len(p.edited) != 1 || strings.Contains(p.edited[0].Title, "needs human") || strings.Contains(p.edited[0].Body, "Fix it") ||
		strings.Contains(p.edited[0].Body, "kamar") || !strings.Contains(p.edited[0].Body, "- fixed: passed") {
		t.Errorf("the pull request was edited as %+v", p.edited)
	}
}

// usageAnswer is what the claude of setupReading says to /usage: the session at a share, the week at 10%.
func usageAnswer(session int) string {
	text := fmt.Sprintf(`Current session: %d%% used · resets 11:59pm (UTC)\nCurrent week (all models): 10%% used · resets Dec 31, 9am (UTC)`, session)
	return `{"type":"result","subtype":"success","is_error":false,"result":"` + text + `","num_turns":0,"total_cost_usd":0}`
}

// setupReading is setup with a claude that also answers /usage, with what usage.json beside it holds, counting each
// time it is asked in reads beside it; the worker it makes reads the plan's usage with it every 150ms while the plan
// holds the queue.
func setupReading(t *testing.T, answer string) (*store.Store, *Worker, string) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	script := `#!/bin/sh
here=$(dirname "$0")
case " $* " in *" --input-format stream-json "*) read -r _ ;; *) in=$(cat) ;; esac
if [ "$in" = "/usage" ]; then echo read >> "$here/reads"; cat "$here/usage.json"; exit 0; fi
echo hi > done.txt
echo '` + usage + `'
echo '` + result + `'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "usage.json"), []byte(answer+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}, Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"}}
	read := filepath.Join(t.TempDir(), "usage")
	w := &Worker{Exec: Exec{Store: s, Factory: f}, Agents: 1, Every: 20 * time.Millisecond, Pause: plan.Limits{FiveHour: 0.9, SevenDay: 0.9},
		ReadEvery: 150 * time.Millisecond,
		ReadUsage: func(ctx context.Context) (agent.Usage, agent.Result, error) { return f.Runner.ReadUsage(ctx, read) }}
	return s, w, filepath.Join(dir, "reads")
}

func readsIn(path string) int {
	data, _ := os.ReadFile(path)
	return strings.Count(string(data), "read")
}

func TestAPlanThatStartsOverSoonerLetsTheQueueGoOnByItself(t *testing.T) {
	s, w, reads := setupReading(t, usageAnswer(12))
	if err := s.SetUsage(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.95, ResetsAt: time.Now().Add(4 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	var mu sync.Mutex
	var said []string
	w.Say = func(line string) { mu.Lock(); said = append(said, line); mu.Unlock() }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	for ctx.Err() == nil {
		if got, _ := s.Get(task.ID); got.State == store.Done {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.State != store.Done {
		t.Fatalf("the task is %s once the plan's usage read below the limit", got.State)
	}
	if n := readsIn(reads); n != 1 {
		t.Errorf("the plan's usage was read %d times, not once", n)
	}
	if rs, _ := s.UsageReads(time.Time{}); len(rs) != 1 || rs[0].USD != 0 {
		t.Errorf("the readings kept: %+v", rs)
	}
	if next, _, _ := s.Flag(plan.NextRead); next != "" {
		t.Errorf("the next reading is still at %s once the queue goes on", next)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Logf("the worker said: %q", said)
	joined := strings.Join(said, "\n")
	for _, want := range []string{"paused until", "the plan's usage, read again: 12% of the five-hour window, 10% of the week",
		"the plan no longer holds the queue: it goes on", task.ID + " started", task.ID + " done"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the worker did not say %q", want)
		}
	}
}

// fakeClock is a worker's clock that only moves when the worker waits, by as long as it waits; once it passes end it
// ends the worker's run with stop.
type fakeClock struct {
	mu   sync.Mutex
	at   time.Time
	end  time.Time
	stop context.CancelFunc
	// pace, when set, is how long each wait takes for real, for what runs meanwhile, such as a task, to get on.
	pace time.Duration
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *fakeClock) wait(ctx context.Context, d time.Duration) {
	if c.pace > 0 {
		time.Sleep(c.pace)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	c.at = c.at.Add(d)
	if c.at.After(c.end) {
		c.stop()
	}
}

func (c *fakeClock) drive(w *Worker) {
	w.now, w.wait = c.now, c.wait
}

func TestAPlanStillAtItsLimitStartsNothingAndIsReadAgainLater(t *testing.T) {
	s, w, reads := setupReading(t, usageAnswer(96))
	had := time.Date(2030, 1, 7, 9, 0, 0, 0, time.UTC)
	if err := s.SetUsageAt(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.95, ResetsAt: had.Add(4 * time.Hour)}}, had); err != nil {
		t.Fatal(err)
	}
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clock := &fakeClock{at: had, end: had.Add(10 * time.Minute), stop: cancel}
	clock.drive(w)
	// In steps of the worker's own default, as the clock moves only when it waits.
	w.Every, w.ReadEvery = 2*time.Second, time.Minute
	type reading struct {
		at   time.Time
		next string
	}
	var readings []reading
	read := w.ReadUsage
	w.ReadUsage = func(ctx context.Context) (agent.Usage, agent.Result, error) {
		next, _, _ := s.Flag(plan.NextRead)
		readings = append(readings, reading{w.now(), next})
		if len(readings) == 2 {
			cancel()
		}
		u, res, err := read(context.WithoutCancel(ctx))
		// /usage says when the window starts over by the real clock, not by the worker's.
		u.FiveHour.ResetsAt = had.Add(4 * time.Hour)
		return u, res, err
	}
	var said []string
	w.Say = func(line string) { said = append(said, line) }
	if err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	for _, r := range readings {
		t.Logf("read at %s, said to be at %s", r.at.Format(time.RFC3339), r.next)
	}
	t.Logf("the worker said: %q", said)
	if n := readsIn(reads); n != 2 || len(readings) != 2 {
		t.Fatalf("the plan's usage was read %d times, %d by the worker, in %s", n, len(readings), clock.now().Sub(had))
	}
	for i, want := range []time.Time{had.Add(time.Minute), had.Add(2 * time.Minute)} {
		if got := readings[i]; !got.at.Equal(want) || got.next != want.Format(time.RFC3339) {
			t.Errorf("reading %d was at %s, said to be at %q, not at %s", i+1, got.at.Format(time.RFC3339), got.next, want.Format(time.RFC3339))
		}
	}
	if got, _ := s.Get(task.ID); got.State != store.Queued {
		t.Errorf("a task started while the plan read above its limit: %s", got.State)
	}
	if u, at, _ := s.Usage(); u.FiveHour.Utilization != 0.96 || !at.Equal(had.Add(2*time.Minute)) {
		t.Errorf("the usage kept is %+v, read at %s, not the one read last", u, at)
	}
	if next, _, _ := s.Flag(plan.NextRead); next != "" {
		t.Errorf("once the worker stopped, the next reading is %q", next)
	}
	if !strings.Contains(strings.Join(said, "\n"), "the plan's usage, read again: 96% of the five-hour window") {
		t.Errorf("the worker did not say what it read")
	}
}

func TestWithoutAPauseForThePlanNothingIsRead(t *testing.T) {
	s, w, reads := setupReading(t, usageAnswer(12))
	if err := s.SetUsage(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.5, ResetsAt: time.Now().Add(4 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	task, _ := s.Add(store.Task{Source: source(t), Text: "x"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if got, _ := s.Get(task.ID); got.State == store.Done {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	// An idle queue, several intervals long.
	time.Sleep(600 * time.Millisecond)
	// The manual pause holds the queue too, but is not the plan's.
	s.SetPaused(true)
	time.Sleep(400 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(task.ID); got.State != store.Done {
		t.Errorf("the task is %s", got.State)
	}
	if n := readsIn(reads); n != 0 {
		t.Errorf("the plan's usage was read %d times without a pause for the plan", n)
	}
	if rs, _ := s.UsageReads(time.Time{}); len(rs) != 0 {
		t.Errorf("readings were kept: %+v", rs)
	}
}

func TestThePlanIsReadAgainAQuarterOfAnHourAfterTheUsageKamarHas(t *testing.T) {
	s, w, reads := setupReading(t, usageAnswer(12))
	w.Every, w.ReadEvery = 2*time.Second, 0
	had := time.Date(2030, 1, 7, 9, 0, 0, 0, time.UTC)
	if err := s.SetUsageAt(agent.Usage{Status: "allowed", SevenDay: agent.Window{Utilization: 0.92, ResetsAt: had.Add(72 * time.Hour)}}, had); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clock := &fakeClock{at: had, end: had.Add(16 * time.Minute), stop: cancel}
	clock.drive(w)
	var said []string
	wait := w.wait
	w.wait = func(ctx context.Context, d time.Duration) {
		if len(said) == 0 {
			next, _, _ := s.Flag(plan.NextRead)
			said = append(said, next)
		}
		wait(ctx, d)
	}
	var readAt []time.Time
	read := w.ReadUsage
	w.ReadUsage = func(ctx context.Context) (agent.Usage, agent.Result, error) {
		readAt = append(readAt, w.now())
		return read(ctx)
	}
	if err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	want := had.Add(15 * time.Minute)
	if len(said) != 1 || said[0] != want.Format(time.RFC3339) {
		t.Errorf("the next reading was said to be at %q, not %q", said, want.Format(time.RFC3339))
	}
	if len(readAt) != 1 || !readAt[0].Equal(want) {
		t.Errorf("the plan's usage was read at %v, not once a quarter of an hour after the usage kamar had", readAt)
	}
	if n := readsIn(reads); n != 1 {
		t.Errorf("claude was asked for the plan's usage %d times, not once", n)
	}
}

func TestThePlanIsNotReadWhileKamarCannotReadIt(t *testing.T) {
	s, w, reads := setupReading(t, usageAnswer(12))
	w.Every, w.ReadEvery, w.Blind = 2*time.Second, 0, func() bool { return true }
	had := time.Date(2030, 1, 7, 9, 0, 0, 0, time.UTC)
	if err := s.SetUsageAt(agent.Usage{Status: "allowed", SevenDay: agent.Window{Utilization: 0.92, ResetsAt: had.Add(72 * time.Hour)}}, had); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clock := &fakeClock{at: had, end: had.Add(time.Hour), stop: cancel}
	clock.drive(w)
	if err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if next, _, _ := s.Flag(plan.NextRead); readsIn(reads) != 0 || next != "" {
		t.Errorf("it was read %d times, and the next reading said to be at %q", readsIn(reads), next)
	}
}

func TestTheNextReadingIsNotSaidOnceNoWorkerWillMakeIt(t *testing.T) {
	s, w, reads := setupReading(t, usageAnswer(12))
	w.ReadEvery = 0
	if err := s.SetUsage(agent.Usage{Status: "allowed", SevenDay: agent.Window{Utilization: 0.92, ResetsAt: time.Now().Add(72 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	s.SetFlag(plan.NextRead, "2026-01-01T00:00:00Z")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	waitFor := func(what string, ok func(string) bool) {
		t.Helper()
		for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(10 * time.Millisecond) {
			if next, _, _ := s.Flag(plan.NextRead); ok(next) {
				return
			}
		}
		next, _, _ := s.Flag(plan.NextRead)
		t.Fatalf("%s: the next reading is %q", what, next)
	}
	waitFor("held by the plan", func(n string) bool { return n != "" && n != "2026-01-01T00:00:00Z" })
	s.SetPaused(true)
	waitFor("paused by hand", func(n string) bool { return n == "" })
	s.SetPaused(false)
	waitFor("resumed", func(n string) bool { return n != "" })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if next, _, _ := s.Flag(plan.NextRead); next != "" {
		t.Errorf("once the worker stopped, the next reading is %q", next)
	}
	if n := readsIn(reads); n != 0 {
		t.Errorf("the plan's usage was read %d times", n)
	}
}

func TestATaskWhoseMCPServerLacksItsSecretWaitsForIt(t *testing.T) {
	st := t.TempDir()
	s, f := setup(t, `prev=""; for a in "$@"; do if [ "$prev" = "--mcp-config" ]; then cp "$a" "`+st+`/mcp.json"; fi; prev=$a; done
echo hi > done.txt`)
	p := &fakePublisher{}
	secrets := map[string]string{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil },
		SecretsFor: func(string) map[string]string { return secrets },
		Settings: func(string) config.TaskSettings {
			return config.TaskSettings{MCP: []config.MCPServer{{Name: "errors", Type: config.MCPHTTP, URL: "http://127.0.0.1:1/mcp", Headers: map[string]string{"Authorization": "Bearer ${ERRORS_TOKEN}"}}}}
		}}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Fix the error", WantsPR: true})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.State != store.Waiting || !strings.Contains(string(got.Report), `"Secret":"ERRORS_TOKEN"`) {
		t.Fatalf("a task whose MCP server lacks its secret = %+v", got)
	}
	secrets["ERRORS_TOKEN"] = "tok_s3cret"
	if err := s.Answer(task.ID, "Kamar: the user stored the secret ERRORS_TOKEN."); err != nil {
		t.Fatal(err)
	}
	again, ok, err := s.Claim()
	if err != nil || !ok {
		t.Fatalf("Claim = %v, %v", ok, err)
	}
	if _, err := e.Run(context.Background(), again, nil); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(task.ID)
	if got.State != store.Done || p.opened != 1 || strings.Contains(string(got.Report), "s3cret") {
		t.Errorf("once given its secret: %+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(st, "mcp.json")); !strings.Contains(string(b), "Bearer tok_s3cret") {
		t.Errorf("the agent's MCP config = %s", b)
	}
}

func TestATaskOfReportEndsDoneWithItsReportAndPublishesNothing(t *testing.T) {
	s, f := setup(t, "echo hi > done.txt")
	p := &fakePublisher{}
	e := Exec{Store: s, Factory: f, Publisher: func(context.Context, string) (factory.Publisher, error) { return p, nil }}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Review what reached production", ReportOnly: true,
		Gates: []gates.Gate{{Name: "never", Command: "false"}}})
	if err := s.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	if got.State != store.Done || got.PRNumber != 0 || got.Error != "" || p.pushed != 0 || p.opened != 0 {
		t.Fatalf("task = %+v, pushed %d, opened %d", got, p.pushed, p.opened)
	}
	var r factory.Report
	if err := json.Unmarshal(got.Report, &r); err != nil {
		t.Fatal(err)
	}
	if !r.ReportOnly || r.Written == "" || !slices.Equal(r.Unpublished, []string{"done.txt"}) || len(r.Commits) != 0 || len(r.Rounds[0].Gates) != 0 {
		t.Errorf("report = %+v", r)
	}
}

func TestATaskOfReportIsToldWhenItsIssuesGoToAPublicGitHub(t *testing.T) {
	for _, onGitHub := range []bool{true, false} {
		saw := filepath.Join(t.TempDir(), "prompt")
		s, f := setup(t, `printf '%s' "$prompt" > `+saw)
		e := Exec{Store: s, Factory: f, Settings: func(string) config.TaskSettings { return config.TaskSettings{Public: true} },
			GitHubIssuesFor: func(string) bool { return onGitHub }}
		task, _ := s.Add(store.Task{Source: source(t), Text: "Review what reached production", ReportOnly: true})
		s.Start(task.ID)
		if _, err := e.Run(context.Background(), task, nil); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(saw); len(b) == 0 || strings.Contains(string(b), "GitHub, which is public") != onGitHub {
			t.Errorf("with its issues on GitHub %v its agent was told:\n%s", onGitHub, b)
		}
	}
}

func TestEachRoundPassesTheGatesItsRepositoryHasAsItStarts(t *testing.T) {
	marks := t.TempDir()
	// The agent changes something each round, for each to leave commits.
	s, f := setup(t, "echo more >> done.txt")
	src := source(t)
	cfg := config.Config{Repos: []config.Repo{{Source: src, Gates: []string{"web= false"}}}}
	e := Exec{Store: s, Factory: f, GatesFor: func(source string) ([]gates.Gate, bool) { return cfg.GatesOf(source) }}
	e.Factory.Limits.Rounds = 2
	made, _ := cfg.GatesOf(src)
	task, _ := s.Add(store.Task{Source: src, Text: "Add done.txt", Gates: made})
	own, _ := s.Add(store.Task{Source: src, Text: "Add done.txt", Gates: gates.Parse([]string{"mine= grep -q more done.txt"}), OwnGates: true})
	unknown, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt", Gates: gates.Parse([]string{"kept= true"})})

	// Once the task is made, its repository gets other gates; the first round's gate changes them again, as someone
	// does in Settings while the task works, and fails: the second round passes the newest.
	changed := filepath.Join(marks, "changed")
	cfg.Repos[0].Gates = []string{"ui= touch '" + changed + "'; false"}
	e.GatesFor = func(source string) ([]gates.Gate, bool) {
		if _, err := os.Stat(changed); err == nil {
			cfg.Repos[0].Gates = []string{"ui= true", "plugin= true"}
		}
		return cfg.GatesOf(source)
	}
	for _, c := range []struct {
		task store.Task
		want [][]string
	}{
		{task, [][]string{{"ui"}, {"ui", "plugin"}}},
		{own, [][]string{{"mine"}}},
		{unknown, [][]string{{"kept"}}},
	} {
		if err := s.Start(c.task.ID); err != nil {
			t.Fatal(err)
		}
		kept, _ := s.Get(c.task.ID)
		if _, err := e.Run(context.Background(), kept, nil); err != nil {
			t.Fatal(err)
		}
		got, _ := s.Get(c.task.ID)
		var r factory.Report
		if err := json.Unmarshal(got.Report, &r); err != nil || got.State != store.Done {
			t.Fatalf("the task ended %s, %v", got.State, err)
		}
		var ran [][]string
		for _, rd := range r.Rounds {
			var names []string
			for _, g := range rd.Gates {
				names = append(names, g.Gate.Name)
			}
			ran = append(ran, names)
		}
		t.Logf("made with %v, own %v: its rounds ran %v", c.task.Gates, c.task.OwnGates, ran)
		if !reflect.DeepEqual(ran, c.want) {
			t.Errorf("the rounds ran %v, not %v", ran, c.want)
		}
	}
}
