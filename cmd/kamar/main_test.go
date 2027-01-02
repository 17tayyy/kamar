package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return executeCtx(t, context.Background(), args...)
}

func executeCtx(t *testing.T, ctx context.Context, args ...string) (string, error) {
	t.Helper()
	cmd := newRootCmd()
	cmd.SetContext(ctx)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// executeUntil runs kamar until what it prints says want, and gives what it printed.
func executeUntil(t *testing.T, want string, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out := &untilWriter{want: want, cancel: cancel}
	cmd := newRootCmd()
	cmd.SetContext(ctx)
	cmd.SetOut(out)
	cmd.SetErr(out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	if ctx.Err() == context.DeadlineExceeded {
		t.Errorf("%v never said %q", args, want)
	}
	return out.String(), err
}

// untilWriter keeps what is written to it, and calls cancel once it holds want.
type untilWriter struct {
	syncBuffer
	want   string
	cancel func()
}

func (w *untilWriter) Write(p []byte) (int, error) {
	n, err := w.syncBuffer.Write(p)
	if strings.Contains(w.String(), w.want) {
		w.cancel()
	}
	return n, err
}

func TestVersion(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}} {
		if out, err := execute(t, args...); err != nil || out != "kamar dev\n" {
			t.Errorf("%v = %q, %v", args, out, err)
		}
	}
}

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

func TestRunShowsTheAgentAndTheGates(t *testing.T) {
	src := source(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > /dev/null ;; *) cat > /dev/null ;; esac
case " $* " in *" --json-schema "*) echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"r","structured_output":{"summary":"Looks right.","findings":[]}}'; exit 0;; esac
printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"Adding the file.\nMore."},{"type":"tool_use","name":"Write","input":{"file_path":"/x/y/done.txt"}}]}}'
echo hello > done.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Added done.txt.","session_id":"s-1","num_turns":2,"total_cost_usd":0.12}'
`
	exetest.Write(t, bin, script)
	out, err := execute(t, "run", "--repo", src, "--task", "Add done.txt", "--claude", bin, "--author", "Ada <ada@example.com>",
		"--gate", "file=grep -q hello done.txt", "--gate", "true")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"committing as Ada <ada@example.com>", "  . Adding the file.\n", "  > Write done.txt\n", "agent: success in 2 turns", "says: Added done.txt.",
		"kamar committed what the agent left uncommitted", "  ok   file", "  ok   true", "review: approved. Looks right.", "\ndone\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}

	st, err := store.Open(filepath.Join(os.Getenv("KAMAR_DATA"), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SavePull(store.Pull{Repo: repo.Name(src), Pull: github.Pull{Number: 7, Title: "Drop it", State: "open"}, Files: []github.File{{Path: "done.txt"}}}); err != nil {
		t.Fatal(err)
	}
	out, err = execute(t, "run", "--repo", src, "--task", "Add done.txt", "--claude", bin, "--author", "Ada <ada@example.com>", "--gate", "false")
	if !strings.Contains(out, "changed already:\n  #7 Drop it: done.txt\n") {
		t.Errorf("run does not say the other work on its files:\n%s", out)
	}
	if !errors.Is(err, errQuiet) || !strings.Contains(out, "round 2\n") || !strings.Contains(out, "\nneeds a human: the gates still fail after 2 rounds: false\n") {
		t.Errorf("a failing gate: %v\n%s", err, out)
	}
	if _, err := execute(t, "run", "--repo", src); err == nil {
		t.Error("a run without a task was accepted")
	}
}

// reporter is a claude that writes a report proposing an issue, and a reviewer that approves it or, with findings, does not.
func reporter(t *testing.T, findings string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
[ "$1" = auth ] && { echo '{"loggedIn": false}'; exit 1; }
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > /dev/null ;; *) cat > /dev/null ;; esac
case " $* " in *" --json-schema "*) echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"r","structured_output":{"summary":"It holds.","findings":[` + findings + `]}}'; exit 0;; esac
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"s-1","num_turns":2,"result":"# The pagers\n\nBoth skip the last row.\n\nISSUES FOR LINEAR\n[{\"title\":\"Read the last row\",\"body\":\"Both stop one short.\",\"team\":\"ENG\",\"labels\":[\"bug\"]}]"}'
`
	exetest.Write(t, bin, script)
	return bin
}

func TestRunOfAReportPrintsItOnceWithItsIssues(t *testing.T) {
	src := source(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	run := func(findings string) (string, error) {
		return execute(t, "run", "--repo", src, "--task", "Compare the two pagers", "--report", "--claude", reporter(t, findings), "--author", "Ada <ada@example.com>")
	}
	out, err := run("")
	if err != nil {
		t.Fatalf("a report that changes nothing: %v\n%s", err, out)
	}
	for _, want := range []string{"\nreport:\n\n# The pagers\n\nBoth skip the last row.\n", "\nissues it proposes:\n1. Read the last row (team ENG) [bug]\n   Both stop one short.\n",
		"review: approved. It holds.", "\ndone\n"} {
		if strings.Count(out, want) != 1 {
			t.Errorf("the output has %q %d times, want once:\n%s", want, strings.Count(out, want), out)
		}
	}
	if n := strings.Count(out, "Both skip the last row."); n != 1 {
		t.Errorf("the report is there %d times:\n%s", n, out)
	}
	for _, not := range []string{"commits:", "committing as", "ISSUES FOR LINEAR", "pull request"} {
		if strings.Contains(out, not) {
			t.Errorf("the output has %q:\n%s", not, out)
		}
	}
	// One its reviewer sends back each time fails, and prints the last one alone.
	out, err = run(`{"file":"report","severity":"major","problem":"It does not say why."}`)
	if !errors.Is(err, errQuiet) || !strings.Contains(out, "round 2\n") || strings.Count(out, "Both skip the last row.") != 1 || !strings.Contains(out, "\nneeds a human: ") {
		t.Errorf("a report that is not approved: %v\n%s", err, out)
	}
}

func TestAReportThatEndsAskingTellsWhatItsAgentSaid(t *testing.T) {
	server, here := connectedToAServer(t)
	said := func(n int, text string) factory.Round {
		return factory.Round{Number: n, Agent: agent.Result{SessionID: "s", Subtype: "success", Text: text, Turns: 1}}
	}
	asks := said(2, "I read both pagers.")
	asks.Asked = "Which of the two stays?"
	for name, r := range map[string]factory.Report{
		"a question":              {Rounds: []factory.Round{said(1, "Both skip a row."), asks}, Question: asks.Asked},
		"a question in the past":  {Rounds: []factory.Round{said(1, "Both skip a row."), asks, said(3, "Both skip a row.")}},
		"a secret without a why":  {Rounds: []factory.Round{said(1, "Both skip a row."), said(2, "I read both pagers.")}, Question: "API_KEY", Secret: "API_KEY"},
		"a run that stopped half": {Rounds: []factory.Round{said(1, "Both skip a row."), {Number: 2, Agent: agent.Result{SessionID: "s", Subtype: "error_max_turns", IsError: true, Text: "I read both pagers."}}}},
	} {
		r.ReportOnly, r.Written = true, "Both skip a row."
		r.Issues = []factory.IssueDraft{{Title: "Read the last row", Body: "Both stop one short.", Team: "ENG"}}
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		for where, s := range map[string]*store.Store{"": server, "--local": here} {
			task, _ := s.Add(store.Task{Source: "/code/api", Text: "Compare them", ReportOnly: true})
			if err := s.Start(task.ID); err != nil {
				t.Fatal(err)
			}
			state := store.NeedsHuman
			if r.Question != "" {
				state = store.Waiting
			}
			if err := s.Finish(task.ID, state, raw, ""); err != nil {
				t.Fatal(err)
			}
			args := []string{"task", task.ID}
			if where != "" {
				args = append(args, where)
			}
			out, err := execute(t, args...)
			for want, n := range map[string]int{"    says: I read both pagers.\n": 1, "says: ": 1, "\nreport:\n\nBoth skip a row.\n": 1,
				"\nissues it proposes:\n1. Read the last row (team ENG)\n   Both stop one short.\n": 1, "commits:": 0} {
				if got := strings.Count(out, want); err != nil || got != n {
					t.Errorf("%s, task %s: %q is there %d times, want %d: %v\n%s", name, where, want, got, n, err, out)
				}
			}
		}
	}
}

func TestAReportFromTheQueueEndsDoneWithoutAChange(t *testing.T) {
	src := source(t)
	conf := t.TempDir()
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", conf)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(conf, "kamar"), 0o700); err != nil {
		t.Fatal(err)
	}
	// A gate that always fails: no report passes it.
	if err := os.WriteFile(filepath.Join(conf, "kamar", "kamar.yaml"), []byte("repos:\n  - source: "+src+"\n    gates: [\"false\"]\nbrain: {off: true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--pr"}, {"--gate", "true"}} {
		for _, cmd := range []string{"add", "run"} {
			_, err := execute(t, append([]string{cmd, "--repo", src, "--task", "x", "--report"}, args...)...)
			if err == nil || !strings.Contains(err.Error(), "--report and "+args[0]+" do not go together") {
				t.Errorf("%s --report %s: %v", cmd, args[0], err)
			}
		}
	}
	out, err := execute(t, "add", "--repo", src, "--task", "Compare them later", "--report", "--backlog")
	if err != nil || !strings.HasSuffix(out, "to the backlog, started by hand, ends with a report\n") {
		t.Errorf("add --report --backlog = %q, %v", out, err)
	}
	out, err = execute(t, "add", "--repo", src, "--task", "Compare the two pagers", "--report")
	byHand, ok := strings.CutSuffix(strings.TrimPrefix(out, "queued "), ", ends with a report\n")
	if err != nil || !ok {
		t.Fatalf("add --report = %q, %v", out, err)
	}
	var added struct{ ID string }
	if err := json.Unmarshal([]byte(tool(t, "", "add_task", fmt.Sprintf(`{"repo":%q,"task":"Compare the two loggers","start":true,"report":true}`, src))), &added); err != nil {
		t.Fatal(err)
	}
	if out, err := executeUntil(t, added.ID+" done in 1 round", "serve", "--claude", reporter(t, ""), "--author", "Ada <ada@example.com>", "--agents", "1", "--listen", "127.0.0.1:0"); err != nil {
		t.Fatalf("serve = %v\n%s", err, out)
	}
	st, err := store.Open(filepath.Join(os.Getenv("KAMAR_DATA"), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, id := range []string{byHand, added.ID} {
		task, err := st.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		var r factory.Report
		if err := json.Unmarshal(task.Report, &r); err != nil {
			t.Fatal(err)
		}
		if task.State != store.Done || !task.ReportOnly || task.WantsPR || task.PRURL != "" || len(r.Commits) != 0 || len(r.Last().Gates) != 0 ||
			r.Written != "# The pagers\n\nBoth skip the last row." || len(r.Issues) != 1 {
			t.Errorf("the task %s ended %s with %+v", id, task.State, r)
		}
	}
}

func TestRunWithPRChecksTheTokenBeforeTheAgent(t *testing.T) {
	src := source(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ran := filepath.Join(t.TempDir(), "ran")
	bin := filepath.Join(t.TempDir(), "claude")
	exetest.Write(t, bin, "#!/bin/sh\ntouch "+ran+"\n")
	_, err := execute(t, "run", "--repo", src, "--task", "x", "--claude", bin, "--author", "Ada <ada@example.com>", "--pr")
	if err == nil || !strings.Contains(err.Error(), "connect GitHub") {
		t.Errorf("a run with --pr and no token: %v", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the agent ran before the token was checked")
	}
}

func TestIdentity(t *testing.T) {
	if id, err := identity("  Ada Lovelace <ada@example.com> "); err != nil || id.Name != "Ada Lovelace" || id.Email != "ada@example.com" {
		t.Errorf("identity = %+v, %v", id, err)
	}
	for _, bad := range []string{"Ada", "<ada@example.com>", "Ada <ada>"} {
		if _, err := identity(bad); err == nil {
			t.Errorf("identity(%q) was taken", bad)
		}
	}
}

func TestTheQueueFromTheCommandLine(t *testing.T) {
	src := source(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\n" + `[ "$1" = auth ] && { echo '{"loggedIn": false}'; exit 1; }` + "\n" + `case " $* " in *" stream-json "*" stream-json "*) read -r _ ;; *) cat > /dev/null ;; esac` + "\n" + `case " $* " in *" --json-schema "*) echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"r","structured_output":{"summary":"Looks right.","findings":[]}}'; exit 0;; esac` + "\necho hi > done.txt\n" +
		`echo '{"type":"result","subtype":"success","is_error":false,"result":"Added it.","session_id":"s","num_turns":2}'` + "\n"
	exetest.Write(t, bin, script)
	ids := make([]string, 2)
	for i, text := range []string{"Add done.txt", "Something else"} {
		out, err := execute(t, "add", "--repo", src, "--task", text, "--gate", "grep -q hi done.txt")
		if err != nil || !strings.HasPrefix(out, "queued ") {
			t.Fatalf("add = %q, %v", out, err)
		}
		ids[i] = strings.TrimSpace(strings.TrimPrefix(out, "queued "))
	}
	if out, err := execute(t, "cancel", ids[1][:4]); err != nil || out != "cancelled "+ids[1]+"\n" {
		t.Errorf("cancel = %q, %v", out, err)
	}
	if _, err := execute(t, "cancel", ids[1]); err == nil || !strings.Contains(err.Error(), "is cancelled: it has ended") {
		t.Errorf("cancelling twice: %v", err)
	}
	out, _ := execute(t, "tasks")
	if !strings.Contains(out, ids[0]+"  queued") || !strings.Contains(out, ids[1]+"  cancelled") {
		t.Errorf("tasks before serving:\n%s", out)
	}
	if out, err := execute(t, "tasks", "--running"); err != nil || out != "" {
		t.Errorf("tasks --running with none running = %q, %v", out, err)
	}
	if out, err := execute(t, "pause", "--status"); err != nil || out != "not paused\n" {
		t.Errorf("pause --status before pausing = %q, %v", out, err)
	}
	execute(t, "pause")
	if out, err := execute(t, "pause", "--status"); err != nil || !strings.HasPrefix(out, "paused since ") {
		t.Errorf("pause --status once paused = %q, %v", out, err)
	}
	execute(t, "resume")
	out, err := executeUntil(t, ids[0]+" done in 1 round", "serve", "--claude", bin, "--author", "Ada <ada@example.com>", "--agents", "1", "--listen", "127.0.0.1:0")
	if err != nil || !strings.Contains(out, ids[0]+" started: Add done.txt") || !strings.Contains(out, ids[0]+" done in 1 round") {
		t.Errorf("serve = %v\n%s", err, out)
	}
	out, err = execute(t, "task", ids[0])
	for _, want := range []string{"task " + ids[0] + ": done", "asked: Add done.txt", "says: Added it.", "  ok   grep"} {
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("task lacks %q: %v\n%s", want, err, out)
		}
	}
	if _, err := execute(t, "publish", ids[1]); err == nil || !strings.Contains(err.Error(), "not done") {
		t.Errorf("publishing a cancelled task: %v", err)
	}
}

func TestATaskAddedWithGatesKeepsThemAndOneWithoutTakesItsRepositorys(t *testing.T) {
	src := source(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	settings := func(gate string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(cfg, "kamar"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cfg, "kamar", "kamar.yaml"), []byte("repos:\n  - source: "+src+"\n    gates: [\""+gate+"\"]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\n" + `[ "$1" = auth ] && { echo '{"loggedIn": false}'; exit 1; }` + "\n" + `case " $* " in *" stream-json "*" stream-json "*) read -r _ ;; *) cat > /dev/null ;; esac` + "\n" + `case " $* " in *" --json-schema "*) echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"r","structured_output":{"summary":"Looks right.","findings":[]}}'; exit 0;; esac` + "\necho hi > done.txt\n" +
		`echo '{"type":"result","subtype":"success","is_error":false,"result":"Added it.","session_id":"s","num_turns":2}'` + "\n"
	exetest.Write(t, bin, script)
	settings("old= false")
	add := func(args ...string) string {
		t.Helper()
		out, err := execute(t, append([]string{"add", "--repo", src, "--task", "Add done.txt"}, args...)...)
		if err != nil {
			t.Fatalf("add = %q, %v", out, err)
		}
		return strings.TrimSpace(strings.TrimPrefix(out, "queued "))
	}
	own, plain := add("--gate", "mine=grep -q hi done.txt"), add()
	settings("new= true")
	if out, err := executeUntil(t, plain+" done in 1 round", "serve", "--claude", bin, "--author", "Ada <ada@example.com>", "--agents", "1", "--listen", "127.0.0.1:0"); err != nil {
		t.Fatalf("serve = %v\n%s", err, out)
	}
	for id, want := range map[string]string{own: "  ok   mine", plain: "  ok   new"} {
		out, err := execute(t, "task", id)
		if err != nil || !strings.Contains(out, want) || strings.Count(out, "  ok   ") != 1 {
			t.Errorf("task lacks %q, alone: %v\n%s", want, err, out)
		}
		t.Logf("%s", out)
	}
}

func TestLinearSaysWhatIsMissing(t *testing.T) {
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	if out, err := execute(t, "linear"); err != nil || !strings.Contains(out, "no repository in kamar.yaml takes Linear issues") {
		t.Errorf("without a config: %q, %v", out, err)
	}
	if err := os.MkdirAll(filepath.Join(cfg, "kamar"), 0o700); err != nil {
		t.Fatal(err)
	}
	yaml := "repos:\n  - source: /code/api\n    linear:\n      team: ENG\n"
	if err := os.WriteFile(filepath.Join(cfg, "kamar", "kamar.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := execute(t, "linear"); err == nil || !strings.Contains(err.Error(), "linear-token") {
		t.Errorf("without a key: %v", err)
	}
}

func executeIn(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	cmd := newRootCmd()
	cmd.SetContext(context.Background())
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestProposalsShowsThoseWithAnIssueThatWasNotCreated(t *testing.T) {
	data, conf := t.TempDir(), t.TempDir()
	t.Setenv("KAMAR_DATA", data)
	t.Setenv("XDG_CONFIG_HOME", conf)
	if _, err := execute(t, "tasks"); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, _ := st.Propose(store.Proposal{Why: "The report.", Items: []store.Item{{Kind: store.ItemIssue, Title: "Rotate the logs", Team: "OPS"}}})
	if _, err := st.Approve(p.ID, []int{0}); err != nil {
		t.Fatal(err)
	}
	is := func(state, outcome string) {
		if _, _, err := st.ChangeItem(p.ID, 0, func(it *store.Item) bool {
			it.Made, it.Outcome = &store.IssueMade{State: state}, outcome
			return true
		}); err != nil {
			t.Fatal(err)
		}
	}
	is(store.IssueFailed, "not created: no room")
	out, err := execute(t, "proposals")
	if err != nil || !strings.Contains(out, "approved ") || !strings.Contains(out, "1. not created: no room") || !strings.Contains(out, "in kamar's app") || strings.Contains(out, "kamar approve") {
		t.Errorf("proposals = %v\n%s", err, out)
	}
	is(store.IssueUnsure, "maybe created: the answer was lost")
	if out, err := execute(t, "proposals"); err != nil || !strings.Contains(out, "1. maybe created: ") || !strings.Contains(out, "may be there") {
		t.Errorf("proposals with one that may be there = %v\n%s", err, out)
	}
	is(store.IssueCreated, "created OPS-1")
	if out, err := execute(t, "proposals"); err != nil || !strings.Contains(out, "no proposals wait for you") {
		t.Errorf("proposals once it is created = %v\n%s", err, out)
	}
}

func TestDecidingWhatKamarProposes(t *testing.T) {
	data, conf := t.TempDir(), t.TempDir()
	t.Setenv("KAMAR_DATA", data)
	t.Setenv("XDG_CONFIG_HOME", conf)
	if err := os.MkdirAll(filepath.Join(conf, "kamar"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conf, "kamar", "kamar.yaml"), []byte("repos:\n  - source: /code/api\n    gates: [\"go test ./...\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := execute(t, "tasks"); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	items := []store.Item{{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Fix the pager.\nIt pages twice.", PR: true},
		{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Bump the logger", Base: "next"}}
	first, _ := st.Propose(store.Proposal{Why: "The pager and the logger.", Items: items})
	if out, err := execute(t, "proposals"); err != nil || !strings.Contains(out, "kamar proposes "+first.ID+": The pager and the logger.\n  1. task on acme/api (draft PR)\n       Fix the pager.\n       It pages twice.\n  2. task on acme/api (no PR, from next)") {
		t.Errorf("proposals = %v\n%s", err, out)
	}
	if out, err := execute(t, "approve", first.ID, "1"); err != nil || !strings.Contains(out, "  1. put in the backlog as task ") || !strings.Contains(out, "  2. dropped") {
		t.Errorf("approve one = %v\n%s", err, out)
	}
	second, _ := st.Propose(store.Proposal{Why: "Again.", Items: items})
	if out, err := execute(t, "approve", second.ID, "2", "--start"); err != nil || !strings.Contains(out, "  1. dropped\n  2. queued as task ") {
		t.Errorf("approve = %v\n%s", err, out)
	}
	if out, err := execute(t, "approve", second.ID); err == nil {
		t.Errorf("approving twice = %s", out)
	}
	third, _ := st.Propose(store.Proposal{Why: "Once more.", Items: items})
	if out, err := execute(t, "approve", third.ID, "3"); err == nil || !strings.Contains(err.Error(), "items 1 to 2") {
		t.Errorf("approving an item it has not = %v\n%s", err, out)
	}
	if out, err := execute(t, "reject", third.ID); err != nil || !strings.Contains(out, "rejected "+third.ID) {
		t.Errorf("reject = %v\n%s", err, out)
	}
	tasks, _ := st.List(10)
	if len(tasks) != 2 || tasks[0].Proposal != second.ID || tasks[0].Base != "next" || tasks[1].Proposal != first.ID || !tasks[1].WantsPR {
		t.Errorf("the approved tasks = %+v", tasks)
	}
	if tasks[0].State != store.Queued || tasks[1].State != store.Backlog {
		t.Errorf("approved with --start and without: %s, %s", tasks[0].State, tasks[1].State)
	}
	if out, err := execute(t, "start", tasks[1].ID); err != nil || !strings.Contains(out, "started "+tasks[1].ID+": queued to run on kamar's server") {
		t.Errorf("start = %v\n%s", err, out)
	}
	if _, err := execute(t, "start", tasks[1].ID); err == nil || !strings.Contains(err.Error(), "not in the backlog") {
		t.Errorf("starting it twice: %v", err)
	}
}

func TestAnIssueApprovedInTheTerminalIsCreatedInLinear(t *testing.T) {
	conf, data := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", conf)
	t.Setenv("KAMAR_DATA", data)
	if err := os.MkdirAll(filepath.Join(conf, "kamar"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conf, "kamar", "linear-token"), []byte("lin_key"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Header.Get("Authorization") != "lin_key":
			w.WriteHeader(http.StatusUnauthorized)
		case strings.Contains(string(body), "issueCreate"):
			io.WriteString(w, `{"data":{"issueCreate":{"success":true,"issue":{"id":"u1","identifier":"OPS-1","title":"t","url":"https://linear.example/OPS-1","team":{"key":"OPS"},"state":{"name":"Backlog"}}}}}`)
		default:
			io.WriteString(w, `{"data":{"teams":{"nodes":[{"id":"team-ops","labels":{"nodes":[]}}]},"issueLabels":{"nodes":[]}}}`)
		}
	}))
	defer srv.Close()
	t.Setenv(linear.EndpointEnv, srv.URL)
	st, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.Propose(store.Proposal{Why: "A defect of the code.", Items: []store.Item{{Kind: store.ItemIssue, Team: "OPS", Title: "Mark a message sent once it is", Body: "log.go marks it when it queues it."}}})
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	if out, err := execute(t, "approve", p.ID, "1"); err != nil || !strings.Contains(out, "  1. created OPS-1") {
		t.Errorf("approve = %v\n%s", err, out)
	}
}

func TestStartingATaskSaysTheOtherWorkOnItsFiles(t *testing.T) {
	data := t.TempDir()
	t.Setenv("KAMAR_DATA", data)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	st, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	src := "https://github.com/acme/api.git"
	if err := st.SavePull(store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 7, Title: "Page once", State: "open"},
		Files: []github.File{{Path: "internal/pager.go"}}}); err != nil {
		t.Fatal(err)
	}
	add := func(text string) store.Task {
		task, err := st.Add(store.Task{Source: src, Text: text, State: store.Backlog})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	warned, quiet := add("Rework internal/pager.go"), add("Rework internal/log.go")
	want := "other work touches the files it names or changed already:\n  #7 Page once: internal/pager.go\n"
	if out, err := execute(t, "start", warned.ID); err != nil || !strings.HasSuffix(out, "queued to run on kamar's server\n"+want) {
		t.Errorf("start = %v\n%s", err, out)
	}
	if out, err := execute(t, "start", quiet.ID); err != nil || strings.Contains(out, "other work") {
		t.Errorf("start of one on its own files = %v\n%s", err, out)
	}
	if out, err := execute(t, "add", "--repo", src, "--task", "Split internal/pager.go"); err != nil ||
		!strings.HasSuffix(out, "\n"+strings.Replace(want, "  #7", "  task "+warned.ID+" (queued) Rework internal/pager.go: internal/pager.go\n  #7", 1)) {
		t.Errorf("add = %v\n%s", err, out)
	}
	// One that starts on its own says it as it is added.
	if out, err := execute(t, "add", "--repo", src, "--start", "auto", "--task", "Tidy internal/log.go"); err != nil ||
		!strings.Contains(out, "other work") || !strings.Contains(out, "task "+quiet.ID+" (queued)") {
		t.Errorf("add --start auto = %v\n%s", err, out)
	}
	if out, err := execute(t, "add", "--repo", src, "--start", "auto", "--after", quiet.ID, "--task", "Tidy internal/log.go"); err != nil ||
		!strings.Contains(out, "after "+quiet.ID) || strings.Contains(out, "other work") {
		t.Errorf("add --start auto --after = %v\n%s", err, out)
	}
	if out, err := execute(t, "add", "--repo", src, "--backlog", "--task", "Tidy internal/log.go"); err != nil || strings.Contains(out, "other work") {
		t.Errorf("add --backlog = %v\n%s", err, out)
	}
}

func TestPairingRunsOnlyAtATerminal(t *testing.T) {
	t.Setenv("KAMAR_DATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := execute(t, "pair", "ABCD-EFGH"); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Errorf("pair without a terminal = %v", err)
	}
	if out, err := execute(t, "devices"); err != nil || !strings.Contains(out, "no devices paired") {
		t.Errorf("devices = %v\n%s", err, out)
	}
}

func TestRunTakesTheModelAndEffortOfKamarYAML(t *testing.T) {
	src := source(t)
	t.Setenv("KAMAR_DATA", t.TempDir())
	conf := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", conf)
	os.MkdirAll(filepath.Join(conf, "kamar"), 0o700)
	if err := os.WriteFile(filepath.Join(conf, "kamar", "kamar.yaml"), []byte("agents:\n  task:\n    model: sonnet\n    effort: high\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	said := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line ;; *) cat > /dev/null ;; esac
for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "` + said + `/args-$$"
case " $* " in *" --json-schema "*) echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"r","structured_output":{"summary":"Looks right.","findings":[]}}'; exit 0;; esac
echo hello > done.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"Added done.txt.","session_id":"s-1","num_turns":1}'
`
	exetest.Write(t, bin, script)
	if out, err := execute(t, "run", "--repo", src, "--task", "Add done.txt", "--claude", bin, "--author", "Ada <ada@example.com>"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	files, _ := os.ReadDir(said)
	var implement, review string
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(said, f.Name()))
		switch {
		case strings.Contains(string(b), "--json-schema"):
			review = string(b)
		case strings.Contains(string(b), "--permission-prompt-tool") && !strings.Contains(string(b), "--resume"):
			implement = string(b)
		}
	}
	if !strings.Contains(implement, "--model\nsonnet\n--effort\nhigh\n") {
		t.Errorf("the agent of the task ran with:\n%s", implement)
	}
	if !strings.Contains(review, "--model\nclaude-opus-5-5\n--effort\nmedium\n") {
		t.Errorf("the reviewer ran with:\n%s", review)
	}
}
