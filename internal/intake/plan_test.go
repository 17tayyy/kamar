package intake

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// planClaude is a claude that plans, implements and reviews. As the planner, its k-th run answers what state/plan-<k>
// holds; as the implementer, it commits a change, leaves out.txt in its evidence and maps it to as many points as
// state/points says; as the reviewer, it approves.
type planClaude struct {
	bin   string
	state string
}

func newPlanClaude(t *testing.T) planClaude {
	t.Helper()
	state := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
S="` + state + `"
n=$(( $(cat "$S/count" 2>/dev/null || echo 0) + 1 )); echo $n > "$S/count"
for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "$S/args-$n"
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > "$S/prompt-$n" ;; *) cat > "$S/prompt-$n" ;; esac
if grep -q "you turn the issue into its task" "$S/prompt-$n" || grep -q "The user answered your questions" "$S/prompt-$n"; then
	k=$(( $(cat "$S/plans" 2>/dev/null || echo 0) + 1 )); echo $k > "$S/plans"
	cp "$S/prompt-$n" "$S/plan-prompt-$k"; cp "$S/args-$n" "$S/plan-args-$k"
	printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"planned","session_id":"plan-1","structured_output":'"$(cat "$S/plan-$k")"'}'
	exit 0
fi
case " $* " in
*" --json-schema "*)
	echo '{"type":"result","subtype":"success","is_error":false,"result":"reviewed","session_id":"rev-'$n'","structured_output":{"summary":"Looks right.","findings":[]}}' ;;
*)
	echo i >> "$S/implemented"
	echo "change $n" >> work.txt && git add work.txt && git commit --quiet -m "work $n"
	echo "go test: ok" > "$KAMAR_EVIDENCE/out.txt"
	m=""; i=1; while [ $i -le $(cat "$S/points" 2>/dev/null || echo 0) ]; do m="$m\n$i: out.txt"; i=$((i+1)); done
	if grep -q "WORK MAP" "$S/prompt-$n"; then
		l=$(wc -l < work.txt | tr -d ' ')
		m="$m\n\nWORK MAP"
		for p in $(sed 's/\\n/\n/g' "$S/prompt-$n" | sed -n '/The task says what to do:$/,/^After your evidence map/p' | grep -oE '^[0-9]+\.' | tr -d .); do m="$m\n$p: work.txt:$l"; done
		m="$m\n\nREMOVED\n- nothing\n"
	fi
	printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"Did it.\n\nEVIDENCE MAP'"$m"'\nVerified: ran it","session_id":"impl-1","num_turns":2}' ;;
esac
`
	exetest.Write(t, bin, script)
	return planClaude{bin: bin, state: state}
}

func (c planClaude) set(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(c.state, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (c planClaude) get(name string) string {
	data, _ := os.ReadFile(filepath.Join(c.state, name))
	// The task's agent reads its prompt as a stream-json message.
	var m struct {
		Type    string `json:"type"`
		Message struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(data, &m) == nil && m.Type == "user" && len(m.Message.Content) == 1 {
		return m.Message.Content[0].Text
	}
	return string(data)
}

type publisher struct {
	mu  sync.Mutex
	prs []github.PR
}

func (p *publisher) Push(context.Context, repo.Worktree) error { return nil }

// Public says the repository is private.
func (p *publisher) Public(context.Context) (bool, error) { return false, nil }

func (p *publisher) OpenPR(_ context.Context, pr github.PR) (github.Opened, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prs = append(p.prs, pr)
	return github.Opened{Number: len(p.prs), URL: "https://github.com/acme/api/pull/1"}, nil
}

// pagerRepo is a repository whose main has the pager the issues below are about.
func pagerRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "--quiet", "--initial-branch=main")
	if err := os.MkdirAll(filepath.Join(dir, "pager"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pager", "pager.go"), []byte("package pager\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "--quiet", "-m", "init")
	return dir
}

type planned struct {
	l      *Linear
	f      *fakeLinear
	claude planClaude
	exec   queue.Exec
	pub    *publisher
}

const pagerIssue = `{"id":"u-ENG-9","identifier":"ENG-9","title":"The pager skips the last page","description":"With 21 items and 10 a page, page 3 is missing.",` +
	`"url":"https://linear.app/x/ENG-9","team":{"key":"ENG"},"project":{"name":"API"},"state":{"name":"Todo","type":"unstarted"},"labels":{"nodes":[{"name":"Agent"}]}}`

func setupPlanned(t *testing.T, plan *bool) planned {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	src := pagerRepo(t)
	f := &fakeLinear{issues: pagerIssue, comments: map[string]string{
		"ENG-9": `{"body":"It happens on the API's list of invoices too.","createdAt":"2026-11-20T10:00:00Z","user":{"name":"Ana"}}`}}
	cfg := config.Fixed(config.Config{Linear: config.Linear{Label: "Agent", Plan: plan}, Strange: config.Strange{Language: "español"},
		Repos: []config.Repo{{Source: src, Linear: config.LinearRepo{Team: "ENG", Project: "API"}}}})
	l := &Linear{Client: f.client(t), Store: s, Config: cfg, Address: func() string { return "https://kamar.example.com" }}
	c := newPlanClaude(t)
	pub := &publisher{}
	fac := factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: c.bin}, Review: true,
		Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"}, Language: func() string { return "español" }}
	e := queue.Exec{Store: s, Factory: fac, OnPlanned: l.Planned, OnFinish: l.Finished, IssueFor: l.IssueText,
		Publisher: func(context.Context, string) (factory.Publisher, error) { return pub, nil }}
	return planned{l: l, f: f, claude: c, exec: e, pub: pub}
}

// run runs the queued task of ENG-9 as kamar serve does, and returns it as it ended.
func (p planned) run(t *testing.T) (store.Task, factory.Report) {
	t.Helper()
	claimed, ok, err := p.l.Store.Claim()
	if err != nil || !ok {
		t.Fatalf("Claim = %v, %v", ok, err)
	}
	if _, err := p.exec.Run(context.Background(), claimed, nil); err != nil {
		t.Fatalf("the task's run: %v", err)
	}
	task, err := p.l.Store.Get(claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	var r factory.Report
	if err := json.Unmarshal(task.Report, &r); err != nil {
		t.Fatal(err)
	}
	return task, r
}

func (p planned) lastComment(t *testing.T) string {
	t.Helper()
	cs := p.f.of("commentCreate")
	if len(cs) == 0 {
		t.Fatal("kamar wrote nothing on the issue")
	}
	last := cs[len(cs)-1]
	if last.Variables["issue"] != "ENG-9" {
		t.Errorf("kamar wrote on %v", last.Variables["issue"])
	}
	return last.Variables["body"].(string)
}

const readyPlan = `{"verdict":"ready","why":"The last page of a list never shows, so its items cannot be reached.",` +
	`"what":["Round the number of pages up in ` + "`pager/pager.go`" + `."],` +
	`"done_when":[{"point":"A list of 21 items at 10 a page has 3 pages","proof":"a test in pager/pager_test.go"},` +
	`{"point":"The list of invoices shows its last page","proof":"go test ./... output"}],` +
	`"out":["How many items a page has."],"decided":["Pages start at 1, as the issue says."],"questions":[],"done_in":""}`

func TestAClearIssueStartsAsAPlannedTask(t *testing.T) {
	p := setupPlanned(t, nil)
	p.claude.set(t, "plan-1", readyPlan)
	p.claude.set(t, "points", "2")
	if _, err := p.l.TakeByID(context.Background(), "ENG-9"); err != nil {
		t.Fatal(err)
	}
	task, r := p.run(t)
	if task.State != store.Done || len(r.Rounds) != 1 {
		t.Fatalf("the task ended %s, %q, with %d rounds", task.State, r.Why, len(r.Rounds))
	}
	asked := p.claude.get("plan-prompt-1")
	for _, want := range []string{"With 21 items and 10 a page, page 3 is missing.", "Ana, 2026-11-20:", "It happens on the API's list of invoices too.",
		"no network"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the planner was not told %q:\n%s", want, asked)
		}
	}
	if strings.Contains(asked, "plan-brain") {
		t.Errorf("the planner was told of a brain it does not have:\n%s", asked)
	}
	// The paths of its rules are left out: they name what the computer has beside it, as the folder of another test.
	args := regexp.MustCompile(`Read\([^)]*\)`).ReplaceAllString(p.claude.get("plan-args-1"), "Read")
	if !strings.Contains(args, "--tools\nRead,Bash\n") || strings.Contains(args, "WebFetch") || strings.Contains(args, "Edit") {
		t.Errorf("the planner may do more than read:\n%s", args)
	}
	for _, want := range []string{"The pager skips the last page\n\n**Por qué**\nThe last page", "**Qué hacer**\n- Round the number",
		"**Hecho cuando**\n- A list of 21 items at 10 a page has 3 pages. Prueba: a test in pager/pager_test.go\n",
		"**Fuera**\n- How many items", "**Decidido**\n- Pages start at 1"} {
		if !strings.Contains(task.Text, want) {
			t.Errorf("the task lacks %q:\n%s", want, task.Text)
		}
	}
	impl := p.claude.get("prompt-2")
	if !strings.Contains(impl, "**Hecho cuando**") || !strings.Contains(impl, "1. A list of 21 items at 10 a page has 3 pages. Prueba:") {
		t.Errorf("the agent did not start on the planned task:\n%s", impl)
	}
	if rd := r.Rounds[0]; len(rd.Proofs) != 2 || len(rd.Unproven) != 0 || rd.Review == nil || !rd.Review.Approved() {
		t.Errorf("the round's evidence map and review: %+v, %v, %+v", rd.Proofs, rd.Unproven, rd.Review)
	}
	if r.Plan == nil || !r.Plan.Ready() || r.Plan.Waited {
		t.Errorf("the report's plan: %+v", r.Plan)
	}
	var plannedComment string
	for _, c := range p.f.of("commentCreate") {
		if b := c.Variables["body"].(string); strings.Contains(b, "kamar made this into the task below") {
			plannedComment = b
		}
	}
	if !strings.Contains(plannedComment, "https://kamar.example.com/tasks/"+task.ID) || !strings.Contains(plannedComment, "**Hecho cuando**") {
		t.Errorf("the issue was not told the planned task:\n%s", plannedComment)
	}
	if len(p.pub.prs) != 1 || !strings.Contains(p.pub.prs[0].Body, "**Hecho cuando**") {
		t.Errorf("the pull request does not carry the planned task: %+v", p.pub.prs)
	}
}

func TestAnIssueThatNeedsADecisionWaitsWithItsQuestions(t *testing.T) {
	p := setupPlanned(t, nil)
	p.claude.set(t, "plan-1", `{"verdict":"decision","why":"","what":[],"done_when":[],"out":[],"decided":[],`+
		`"questions":["Should the last page also show when it is empty: yes, or no (I would pick no)?"],"done_in":""}`)
	if _, err := p.l.TakeByID(context.Background(), "ENG-9"); err != nil {
		t.Fatal(err)
	}
	task, r := p.run(t)
	if task.State != store.Waiting || len(r.Rounds) != 0 || p.claude.get("implemented") != "" {
		t.Fatalf("the task is %s with %d rounds, and an agent implemented: %q", task.State, len(r.Rounds), p.claude.get("implemented"))
	}
	if !strings.Contains(r.Question, "1. Should the last page also show when it is empty") {
		t.Errorf("the task asks %q", r.Question)
	}
	comment := p.lastComment(t)
	for _, want := range []string{"needs a decision of yours", "1. Should the last page also show when it is empty", "https://kamar.example.com/tasks/" + task.ID} {
		if !strings.Contains(comment, want) {
			t.Errorf("the comment lacks %q:\n%s", want, comment)
		}
	}
	if !strings.HasPrefix(task.Text, "The pager skips the last page\n\nWith 21 items") {
		t.Errorf("a task that waits says %q", task.Text)
	}

	p.claude.set(t, "plan-2", readyPlan)
	p.claude.set(t, "points", "2")
	if err := p.l.Store.Answer(task.ID, "No: an empty list has no pages."); err != nil {
		t.Fatal(err)
	}
	task, r = p.run(t)
	if task.State != store.Done || len(r.Rounds) != 1 || !strings.Contains(task.Text, "**Hecho cuando**") {
		t.Fatalf("after the answer the task ended %s, %q, with %d rounds:\n%s", task.State, r.Why, len(r.Rounds), task.Text)
	}
	if again := p.claude.get("plan-prompt-2"); !strings.Contains(again, "No: an empty list has no pages.") {
		t.Errorf("the planner was not given the answer:\n%s", again)
	}
	if args := p.claude.get("plan-args-2"); !strings.Contains(args, "--resume\nplan-1") {
		t.Errorf("the planner did not go on in its session:\n%s", args)
	}
	if r.Plan == nil || !r.Plan.Waited || len(r.Plan.Answers) != 1 {
		t.Errorf("the report's plan: %+v", r.Plan)
	}
}

func TestAnIssueDoneInMainWaitsAndSaysWhere(t *testing.T) {
	p := setupPlanned(t, nil)
	p.claude.set(t, "plan-1", `{"verdict":"done","why":"","what":[],"done_when":[],"out":[],"decided":[],`+
		`"questions":["Close the issue, or is something still missing?"],"done_in":"`+"`pager/pager.go`"+` already rounds up, since commit abc1234."}`)
	if _, err := p.l.TakeByID(context.Background(), "ENG-9"); err != nil {
		t.Fatal(err)
	}
	task, r := p.run(t)
	if task.State != store.Waiting || len(r.Rounds) != 0 || p.claude.get("implemented") != "" {
		t.Fatalf("the task is %s with %d rounds", task.State, len(r.Rounds))
	}
	if !strings.Contains(r.Question, "`pager/pager.go` already rounds up, since commit abc1234.") {
		t.Errorf("the task asks %q", r.Question)
	}
	comment := p.lastComment(t)
	for _, want := range []string{"it looks done already", "`pager/pager.go` already rounds up, since commit abc1234.", "1. Close the issue"} {
		if !strings.Contains(comment, want) {
			t.Errorf("the comment lacks %q:\n%s", want, comment)
		}
	}
}

func TestWithoutThePlannerTheTaskIsTheIssue(t *testing.T) {
	off := false
	p := setupPlanned(t, &off)
	if _, err := p.l.TakeByID(context.Background(), "ENG-9"); err != nil {
		t.Fatal(err)
	}
	task, r := p.run(t)
	want := "The pager skips the last page\n\nWith 21 items and 10 a page, page 3 is missing."
	if task.Text != want || task.Plan || r.Plan != nil {
		t.Errorf("the task says %q, planned %v, %+v", task.Text, task.Plan, r.Plan)
	}
	if task.State != store.Done || p.claude.get("plans") != "" {
		t.Errorf("the task ended %s, and a planner ran %q times", task.State, p.claude.get("plans"))
	}
	if impl := p.claude.get("prompt-1"); !strings.Contains(impl, "Task:\n"+want) {
		t.Errorf("the agent was not given the issue as it is:\n%s", impl)
	}
	comments := p.f.of("commentCreate")
	if len(comments) == 0 || !strings.Contains(comments[0].Variables["body"].(string), "a draft pull request will follow here") {
		t.Errorf("comments = %+v", comments)
	}
}

func TestThePlannerReadsTheCommentsAsTheyAreWhenItStarts(t *testing.T) {
	p := setupPlanned(t, nil)
	p.claude.set(t, "plan-1", `{"verdict":"decision","why":"","what":[],"done_when":[],"out":[],"decided":[],`+
		`"questions":["Round up, or show a partial page?"],"done_in":""}`)
	if _, err := p.l.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _, _ := p.l.Store.ForIssue("ENG-9")
	p.f.comments["ENG-9"] += `,{"body":"Only on the web, not in the CLI.","createdAt":"2026-11-21T09:00:00Z","user":{"name":"Luis"}}`
	if err := p.l.Store.Begin(task.ID, ""); err != nil {
		t.Fatal(err)
	}
	p.run(t)
	if asked := p.claude.get("plan-prompt-1"); !strings.Contains(asked, "Only on the web, not in the CLI.") {
		t.Errorf("the planner did not read the comment made while the task was in the backlog:\n%s", asked)
	}

	p.f.comments["ENG-9"] += `,{"body":"And the CSV export too.","createdAt":"2026-11-22T09:00:00Z","user":{"name":"Ana"}}`
	p.claude.set(t, "plan-2", readyPlan)
	p.claude.set(t, "points", "2")
	if err := p.l.Store.Answer(task.ID, "Round up."); err != nil {
		t.Fatal(err)
	}
	if got, _ := p.run(t); got.State != store.Done {
		t.Fatalf("after the answer the task is %s", got.State)
	}
	again := p.claude.get("plan-prompt-2")
	if !strings.Contains(again, "Round up.") || !strings.Contains(again, "The issue changed since you read it") || !strings.Contains(again, "And the CSV export too.") {
		t.Errorf("the planner did not go on with the answer and the issue as it is now:\n%s", again)
	}
}

func TestTheUsersEditOfTheTaskGoesFirstWithTheIssueReadAgain(t *testing.T) {
	p := setupPlanned(t, nil)
	p.claude.set(t, "plan-1", readyPlan)
	p.claude.set(t, "points", "2")
	if _, err := p.l.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _, _ := p.l.Store.ForIssue("ENG-9")
	edited := "Fix the pager of invoices only\n\nLeave the CLI's pager as it is."
	if err := p.l.Store.SetText(task.ID, edited); err != nil {
		t.Fatal(err)
	}
	p.f.comments["ENG-9"] += `,{"body":"Only on the web, not in the CLI.","createdAt":"2026-11-21T09:00:00Z","user":{"name":"Luis"}}`
	if err := p.l.Store.Begin(task.ID, ""); err != nil {
		t.Fatal(err)
	}
	got, _ := p.run(t)
	asked := p.claude.get("plan-prompt-1")
	at := strings.Index(asked, "Leave the CLI's pager as it is.")
	if at < 0 || !strings.Contains(asked, "The user edited the task above") || strings.Index(asked, "Only on the web, not in the CLI.") < at ||
		!strings.Contains(asked, "With 21 items and 10 a page") {
		t.Errorf("the planner did not read the user's text first and then the issue as it is now:\n%s", asked)
	}
	if !strings.HasPrefix(got.Text, "Fix the pager of invoices only\n\n**Por qué**") || strings.Contains(got.Text, "Fixes ENG-9") {
		t.Errorf("the planned task says:\n%s", got.Text)
	}
}

func TestWithLinearDownTheAnswerGoesOnWithWhatThePlannerLastRead(t *testing.T) {
	p := setupPlanned(t, nil)
	p.claude.set(t, "plan-1", `{"verdict":"decision","why":"","what":[],"done_when":[],"out":[],"decided":[],`+
		`"questions":["Round up, or show a partial page?"],"done_in":""}`)
	if _, err := p.l.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _, _ := p.l.Store.ForIssue("ENG-9")
	p.f.comments["ENG-9"] += `,{"body":"Only on the web, not in the CLI.","createdAt":"2026-11-21T09:00:00Z","user":{"name":"Luis"}}`
	if err := p.l.Store.Begin(task.ID, ""); err != nil {
		t.Fatal(err)
	}
	p.run(t)
	p.f.mu.Lock()
	p.f.down = true
	p.f.mu.Unlock()
	p.claude.set(t, "plan-2", readyPlan)
	p.claude.set(t, "points", "2")
	if err := p.l.Store.Answer(task.ID, "Round up."); err != nil {
		t.Fatal(err)
	}
	if got, _ := p.run(t); got.State != store.Done {
		t.Fatalf("after the answer the task is %s", got.State)
	}
	again := p.claude.get("plan-prompt-2")
	if !strings.Contains(again, "Round up.") || strings.Contains(again, "The issue changed") {
		t.Errorf("with Linear down the planner was told the issue changed:\n%s", again)
	}
}

func TestTheIssueIsLinkedByThePullRequestNotByTheTask(t *testing.T) {
	for _, plan := range []bool{true, false} {
		t.Run(fmt.Sprintf("planner %v", plan), func(t *testing.T) {
			p := setupPlanned(t, &plan)
			p.claude.set(t, "plan-1", readyPlan)
			p.claude.set(t, "points", "2")
			if _, err := p.l.TakeByID(context.Background(), "ENG-9"); err != nil {
				t.Fatal(err)
			}
			task, _ := p.run(t)
			if task.State != store.Done || strings.Contains(task.Text, "Fixes ENG-9") {
				t.Errorf("the task ended %s and says:\n%s", task.State, task.Text)
			}
			for _, read := range []string{"plan-prompt-1", "prompt-1", "prompt-2"} {
				if strings.Contains(p.claude.get(read), "Fixes ENG-9") {
					t.Errorf("%s links the issue:\n%s", read, p.claude.get(read))
				}
			}
			if len(p.pub.prs) != 1 || !strings.Contains(p.pub.prs[0].Body, "\nFixes ENG-9\n") {
				t.Fatalf("the pull requests: %+v", p.pub.prs)
			}
		})
	}
}
