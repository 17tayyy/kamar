package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func source(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "--quiet", "--initial-branch=main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "init")
	return dir
}

// fake is a claude that is the implementer, or the reviewer when it gets a schema. Asked for the pull request's
// description, it gives the one in state/description and, when state/title has one, that title. It keeps each call's
// prompt and arguments in its state folder. The implementer commits a change to work.txt, unless state/implementer says to do
// something else, and says what state/says-<n> holds, as JSON string content, for the n-th call, which ends in error
// with the subtype in state/error-<n> when there is one. The reviewer gives the verdict in state/verdict-<n> for its n-th review: approve when there is none,
// "major" or "minor" for one finding of that severity, "tamper" to change a file, "none" for no verdict, or the verdict
// itself as JSON; and "major", another each time, for any review whose prompt says what state/major-when holds, as a
// reviewer that takes it for a problem would. Reading a review's findings again to confirm them, it keeps its prompt in state/confirm-prompt-<n>,
// counted apart, and gives the verdict in state/confirm-<n>, or says nothing of any, with which all stand.
type fake struct {
	bin   string
	state string
}

func newFake(t *testing.T) fake {
	t.Helper()
	state := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
S="` + state + `"
case " $* " in *'"stands"'*)
	c=$(( $(cat "$S/confirms" 2>/dev/null || echo 0) + 1 )); echo $c > "$S/confirms"
	` + takePrompt(`"$S/confirm-prompt-$c"`) + `
	if [ -f "$S/tamper-confirm" ]; then echo x > confirm-tampered.txt; fi
	echo '{"type":"result","subtype":"success","is_error":false,"result":"confirmed","session_id":"confirm-'$c'","total_cost_usd":0.05,"structured_output":'"$(cat "$S/confirm-$c" 2>/dev/null || echo '{"verdicts":[]}')"'}'
	exit 0 ;;
esac
n=$(( $(cat "$S/count" 2>/dev/null || echo 0) + 1 )); echo $n > "$S/count"
for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "$S/args-$n"
` + takePrompt(`"$S/prompt-$n"`) + `
if grep -q "Before kamar keeps the notes you proposed" "$S/prompt-$n"; then
	out=$( (cat "$S/consolidated" 2>/dev/null || echo '{"decisions":[]}') | sed 's/\\/\\\\/g; s/"/\\"/g'); f=$(printf '\140\140\140')
	printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"Weighed.\n\n'"$f"'json\n'"$out"'\n'"$f"'","session_id":"impl-1","num_turns":1}'
	exit 0
fi
if grep -q "The work is over" "$S/prompt-$n"; then
	out=$( (cat "$S/learned" 2>/dev/null || echo '{"notes":[]}') | sed 's/\\/\\\\/g; s/"/\\"/g'); f=$(printf '\140\140\140')
	printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"Learned.\n\n'"$f"'json\n'"$out"'\n'"$f"'","session_id":"impl-1"}'
	exit 0
fi
if grep -q "write the pull request's description" "$S/prompt-$n"; then
	d=$(cat "$S/description" 2>/dev/null || echo 'The README now greets its readers.')
	h=""; if [ -s "$S/title" ]; then h='TITLE: '$(cat "$S/title")'\n'; fi
	printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"Here it is.\n'"$h"'DESCRIPTION\n'"$d"'\nEND DESCRIPTION","session_id":"impl-1"}'
	exit 0
fi
if grep -q "Kamar keeps on its own the ones you approve" "$S/prompt-$n"; then
	prev=""; for a in "$@"; do if [ "$prev" = "--add-dir" ]; then (cd "$a" && find . -type f | sort | while read -r f; do echo "== $f"; cat "$f"; done) > "$S/brain-$n"; fi; prev=$a; done
	if [ -f "$S/tamper-notes" ]; then echo x > notes-tampered.txt; fi
	printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"judged","session_id":"notes-'$n'","structured_output":'"$(cat "$S/verdicts" 2>/dev/null || echo '{"verdicts":[]}')"'}'
	exit 0
fi
case " $* " in
*" --json-schema "*)
	r=$(( $(cat "$S/reviews" 2>/dev/null || echo 0) + 1 )); echo $r > "$S/reviews"; echo "$KAMAR_TASK" >> "$S/review-names"
	v=$(cat "$S/verdict-$r" 2>/dev/null || echo approve)
	if [ -s "$S/major-when" ] && grep -qF "$(cat "$S/major-when")" "$S/prompt-$n"; then v=major; which=", the $r-th"; fi
	case $v in
	approve) out='"structured_output":{"summary":"Looks right.","findings":[]}' ;;
	major|minor) out='"structured_output":{"summary":"One problem.","findings":[{"file":"work.txt","line":1,"severity":"'$v'","problem":"the '"$v"' problem'"$which"'","fix":"do it right"}]}' ;;
	tamper) o=${PWD##*/review-}; o=${o%-*-*}; echo x > "../$o/tampered.txt"; out='"structured_output":{"summary":"Fine.","findings":[]}' ;;
	scratch) echo x > scratch.txt; git add scratch.txt; git commit --quiet -m scratch; pwd > "$S/review-dir"; echo "$COMPOSE_PROJECT_NAME" > "$S/review-compose"; ls -a > "$S/review-ls"
		sleep 300 > /dev/null 2>&1 & echo $! > "$S/review-pid"
		out='"structured_output":{"summary":"Looks right.","findings":[]}' ;;
	none) out='"x":0' ;;
	"{"*) out='"structured_output":'"$v" ;;
	esac
	if [ -f "$S/hangs-$r" ]; then echo '{"type":"system","subtype":"task_started","task_id":"t1","task_type":"local_agent","is_backgrounded":true}'; fi
	echo '{"type":"result","subtype":"success","is_error":false,"result":"reviewed","session_id":"rev-'$n'",'"$out"'}'
	if [ -f "$S/hangs-$r" ]; then sleep 60; fi ;;
*)
	if [ -f "$S/implementer" ]; then sh "$S/implementer"; else echo "change $n" >> work.txt && git add work.txt && git commit --quiet -m "work $n"; fi
	res=$(cat "$S/says-$n" 2>/dev/null || echo "Did it.")
	sub=success; err=false
	if [ -f "$S/error-$n" ]; then sub=$(cat "$S/error-$n"); err=true; fi
	printf '%s\n' '{"type":"result","subtype":"'"$sub"'","is_error":'"$err"',"result":"'"$res"'","session_id":"impl-1","num_turns":2}' ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return fake{bin: bin, state: state}
}

func (f fake) set(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.state, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f fake) get(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.state, name))
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(name, "prompt-") {
		return promptText(data)
	}
	return string(data)
}

// takePrompt is how a claude double reads its prompt into dest: its first line when it comes as stream-json, since
// kamar keeps the input open to answer what the agent asks, or all of it otherwise.
func takePrompt(dest string) string {
	return `case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > ` + dest + ` ;; *) cat > ` + dest + ` ;; esac`
}

// promptText is the prompt a claude double read, its text when it came as a stream-json message.
func promptText(data []byte) string {
	var m struct {
		Type    string `json:"type"`
		Message struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(data, &m) != nil || m.Type != "user" || len(m.Message.Content) != 1 {
		return string(data)
	}
	return m.Message.Content[0].Text
}

func (f fake) factory(t *testing.T, review bool) Factory {
	return Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: f.bin}, Review: review,
		Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"}}
}

func TestADoneTaskWasCheckedAndReviewed(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: src, Text: "Add work.txt\nwith more detail.",
		Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 1 || r.Rounds[0].Review == nil || !r.Rounds[0].Review.Approved() || r.Rounds[0].Review.Summary != "Looks right." {
		t.Fatalf("report = %+v", r)
	}
	if r.Worktree.Branch != "kamar/"+r.ID || len(r.Commits) != 1 || r.Commits[0] != "work 1" {
		t.Errorf("report = %+v", r)
	}
	if got := git(t, r.Worktree.Dir, "log", "-1", "--format=%an <%ae>"); got != "Ada <ada@example.com>" {
		t.Errorf("the agent committed as %s", got)
	}
	impl, rev := fk.get(t, "prompt-1"), fk.get(t, "prompt-2")
	if !strings.Contains(impl, "Add work.txt\nwith more detail.") || !strings.Contains(impl, "Do not push") {
		t.Errorf("the implementer was told:\n%s", impl)
	}
	if !strings.Contains(rev, "thrown away when you end") || !strings.Contains(rev, "git diff origin/main...HEAD") || !strings.Contains(rev, "Add work.txt") ||
		!strings.Contains(rev, "would you merge it?") || !strings.Contains(rev, "from inside this folder") {
		t.Errorf("the reviewer was told:\n%s", rev)
	}
	args := fk.get(t, "args-2")
	if !strings.Contains(args, "--json-schema") || !strings.Contains(args, "--tools\ndefault\n") || !strings.Contains(args, workRules) ||
		strings.Contains(args, "Edit(/"+r.Worktree.Dir+"/**)") || strings.Contains(args, "--resume") {
		t.Errorf("the reviewer ran with:\n%s", args)
	}
	if !strings.Contains(fk.get(t, "args-1"), `"autoMemoryEnabled":false`) {
		t.Error("the implementer ran without kamar's settings")
	}
	if _, err := os.Stat(filepath.Join(src, "work.txt")); err == nil {
		t.Error("the work reached the user's checkout")
	}
}

func TestARoundKeepsWhenItsAgentFinishedAndItsReviewerJudged(t *testing.T) {
	before := time.Now().UTC().Add(-time.Second)
	fk := newFake(t)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt",
		Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}})
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now().UTC().Add(time.Second)
	rd := r.Rounds[0]
	in := func(at time.Time) bool { return at.After(before) && at.Before(after) }
	if !in(rd.Started) || !in(rd.Worked) || rd.Review == nil || !in(rd.Review.At) || !in(rd.Ended) ||
		rd.Worked.Before(rd.Started) || rd.Review.At.Before(rd.Worked) || rd.Ended.Before(rd.Review.At) {
		t.Errorf("started %v, worked %v, reviewed %+v, ended %v", rd.Started, rd.Worked, rd.Review, rd.Ended)
	}
}

func TestTheAgentFixesWhatTheReviewerFound(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: src, Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 2 || r.Rounds[0].Review.Approved() || !r.Rounds[1].Review.Approved() || len(r.Commits) != 2 {
		t.Fatalf("report = %+v", r)
	}
	fix := fk.get(t, "prompt-3")
	if !strings.Contains(fix, "needs another round") || !strings.Contains(fix, "[major] work.txt:1: the major problem Fix: do it right") {
		t.Errorf("the fix was asked as:\n%s", fix)
	}
	if args := fk.get(t, "args-3"); !strings.Contains(args, "--resume\nimpl-1\n") {
		t.Errorf("the fix did not resume the implementer's session:\n%s", args)
	}
	again := fk.get(t, "prompt-4")
	if !strings.Contains(again, "already read this change") || !strings.Contains(again, "the major problem") || !strings.Contains(again, "..HEAD") {
		t.Errorf("the second review was asked as:\n%s", again)
	}
}

func TestATaskTheReviewerKeepsRejectingNeedsAHuman(t *testing.T) {
	t.Parallel()
	src := source(t)
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	fk.set(t, "verdict-2", "major")
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: src, Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Done() || !r.NeedsHuman || len(r.Rounds) != 2 || !strings.Contains(r.Why, "reviewer still finds problems after 2 rounds") {
		t.Errorf("report = %+v", r)
	}
	if !r.Publishable() {
		t.Error("a task that needs a human cannot be published for one to look at")
	}
}

func TestAMajorFindingAfterTheMinorRoundGoesBackAsBefore(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "verdict-2", "major")
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() || len(r.Rounds) != 3 || !r.Rounds[1].Minors || r.Rounds[1].Review.Approved() || r.Rounds[2].Minors {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if fix := fk.get(t, "prompt-5"); !strings.Contains(fix, "needs another round") || !strings.Contains(fix, "[major] work.txt:1: the major problem") {
		t.Errorf("the major finding went back as:\n%s", fix)
	}

	fk = newFake(t)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "verdict-2", "major")
	fk.set(t, "verdict-3", newMajor(3))
	fk.set(t, "verdict-4", newMajor(4))
	r, err = fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || r.Done() || !r.NeedsHuman || len(r.Rounds) != 4 || !strings.Contains(r.Why, "after 2 rounds") {
		t.Errorf("report = %+v, %v", r, err)
	}
}

func TestAMajorAfterTheMinorRoundDoesNotSpendTheLastRound(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "verdict-2", "major")
	f := fk.factory(t, true)
	f.Limits.Rounds = 1
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() || r.NeedsHuman || len(r.Rounds) != 3 || r.Rounds[1].Review.Approved() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if fix := fk.get(t, "prompt-5"); !strings.Contains(fix, "needs another round") || !strings.Contains(fix, "[major] work.txt:1: the major problem") {
		t.Errorf("the major finding went back as:\n%s", fix)
	}
}

func TestTheMinorRoundCannotSpendTheLastRound(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "verdict-1", "minor")
	f := fk.factory(t, true)
	f.Limits.Rounds = 1
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt",
		Gates: []gates.Gate{{Name: "not-two", Command: "test $(wc -l < work.txt) -ne 2 || { echo two lines; exit 1; }"}}})
	if err != nil || !r.Done() || r.NeedsHuman || len(r.Rounds) != 3 || !r.Rounds[1].Minors || gates.Passed(r.Rounds[1].Gates) {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if fix := fk.get(t, "prompt-4"); !strings.Contains(fix, "These checks failed") || !strings.Contains(fix, "needs another round") {
		t.Errorf("the minor round's broken gates went back as:\n%s", fix)
	}
}

func TestAnAgentThatStopsInTheMinorRoundGetsARoundToFinish(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "error-3", "error_during_execution")
	f := fk.factory(t, true)
	f.Limits.Rounds = 1
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() || r.NeedsHuman || r.Why != "" || len(r.Rounds) != 3 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if rd := r.Rounds[1]; !rd.Minors || !rd.Agent.IsError || rd.Gates != nil || rd.Review != nil {
		t.Errorf("the minor round = %+v", rd)
	}
	fix := fk.get(t, "prompt-4")
	if !strings.Contains(fix, "needs another round") || !strings.Contains(fix, "stopped before it finished (error_during_execution)") ||
		!strings.Contains(fix, "[minor] work.txt:1: the minor problem") {
		t.Errorf("the round to finish was asked as:\n%s", fix)
	}
	if rd := r.Rounds[2]; rd.Minors || rd.Review == nil || !rd.Review.Approved() {
		t.Errorf("the round to finish = %+v", rd)
	}
}

func TestTheFixOfWhatTheMinorRoundBrokeDoesNotCount(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "verdict-1", "minor")
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt",
		Gates: []gates.Gate{{Name: "not-2-or-3", Command: "l=$(wc -l < work.txt); test $l -ne 2 -a $l -ne 3 || { echo $l lines; exit 1; }"}}})
	if err != nil || !r.Done() || r.NeedsHuman || len(r.Rounds) != 4 {
		t.Fatalf("report = %+v, %v", r, err)
	}
}

func TestThePullRequestListsOnlyWhatIsStillNotFixed(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "verdict-2", "major")
	fk.set(t, "says-3", `Left one.\nNot fixed: the minor problem, for now.\nVerified: ran it.`)
	fk.set(t, "says-5", `Fixed both.\nVerified: ran it.`)
	f := fk.factory(t, true)
	task := Task{Source: source(t), Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || len(r.Rounds) != 3 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if fix := fk.get(t, "prompt-5"); !strings.Contains(fix, "[minor] work.txt:1: the minor problem") || !strings.Contains(fix, `"Not fixed:"`) {
		t.Errorf("the round after the minor one was not asked what it still leaves:\n%s", fix)
	}
	if body := f.PullRequest(r, task, false).Body; strings.Contains(body, "chose not to fix") {
		t.Errorf("the body lists what a later round fixed:\n%s", body)
	}

	fk = newFake(t)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "says-3", `Looking at them.\nQUESTION FOR THE USER\nKeep the name?`)
	fk.set(t, "says-4", `Kept the name.\nNot fixed: the minor problem, as the user said.\nVerified: ran it.`)
	f = fk.factory(t, true)
	r, err = f.Run(context.Background(), task)
	if err != nil || r.Question != "Keep the name?" || !r.Rounds[1].Minors {
		t.Fatalf("report = %+v, %v", r, err)
	}
	task.Prior, task.Reply = &r, "Keep it."
	r2, err := f.Run(context.Background(), task)
	if err != nil || !r2.Done() || len(r2.Rounds) != 3 {
		t.Fatalf("after the answer: %+v, %v", r2, err)
	}
	if goOn := fk.get(t, "prompt-4"); !strings.Contains(goOn, "[minor] work.txt:1: the minor problem") {
		t.Errorf("the round that went on was not reminded of the minor findings:\n%s", goOn)
	}
	if body := f.PullRequest(r2, task, false).Body; !strings.Contains(body, "## What the agent chose not to fix\n\n- the minor problem, as the user said.\n") {
		t.Errorf("the body lacks what the agent left after going on:\n%s", body)
	}
}

func TestTheReviewerJudgesAgainstTheTask(t *testing.T) {
	p, err := reviewPrompt(repo.Worktree{Branch: "kamar/x", Base: "origin/main"}, "Add work.txt", "", nil, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"goes against what the task asks", "or against what the user said after it, is at least major",
		"do not make up problems"} {
		if !strings.Contains(p, want) {
			t.Errorf("the reviewer's prompt lacks %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "would be nice but need not") {
		t.Errorf("the reviewer is still told minor findings need not be fixed:\n%s", p)
	}
}

func TestTheAgentFixesWhatTheGatesFound(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: src, Text: "Add work.txt",
		Gates: []gates.Gate{{Name: "twice", Command: "test $(wc -l < work.txt) -ge 2 || { echo only one line; exit 1; }"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 2 || r.Rounds[0].Review != nil || gates.Passed(r.Rounds[0].Gates) || r.Rounds[1].Review == nil {
		t.Fatalf("report = %+v", r)
	}
	if fix := fk.get(t, "prompt-2"); !strings.Contains(fix, "These checks failed") || !strings.Contains(fix, "only one line") {
		t.Errorf("the fix was asked as:\n%s", fix)
	}
}

func TestAReviewerThatChangesFilesIsUndone(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "verdict-1", "tamper")
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: src, Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Done() || !r.NeedsHuman || !r.Rounds[0].Review.Tampered || !strings.Contains(r.Why, "reviewer changed files") {
		t.Errorf("report = %+v", r)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree.Dir, "tampered.txt")); err == nil {
		t.Error("the reviewer's file is still there")
	}
}

func TestAReviewerWorksInACopyOfTheWorktreeThatGoesAway(t *testing.T) {
	t.Parallel()
	src := source(t)
	fk := newFake(t)
	fk.set(t, "verdict-1", "scratch")
	databases := t.TempDir()
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: src, Text: "Add work.txt",
		Setup: `touch set-up.txt; mkdir "` + databases + `/$KAMAR_TASK"; echo "$COMPOSE_PROJECT_NAME" > compose.txt; cp compose.txt "` + databases + `/$KAMAR_TASK"`})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || r.Rounds[0].Review.Tampered || len(r.Commits) != 1 {
		t.Errorf("report = %+v", r)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree.Dir, "scratch.txt")); err == nil {
		t.Error("what the reviewer wrote in its copy reached the task's worktree")
	}
	dir := strings.TrimSpace(fk.get(t, "review-dir"))
	if dir == r.Worktree.Dir {
		t.Errorf("the reviewer worked in the task's worktree %s", dir)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the reviewer's copy %s is still there: %v", dir, err)
	}
	// The copy got the repository's setup, as the task's worktree did.
	if ls := fk.get(t, "review-ls"); !strings.Contains(ls, "set-up.txt") {
		t.Errorf("the reviewer's copy was not set up; it held:\n%s", ls)
	}
	// What a setup names after its task, such as a database, is not the same in both.
	if made, _ := os.ReadDir(databases); len(made) != 2 || !slices.ContainsFunc(made, func(d os.DirEntry) bool { return d.Name() == r.ID }) {
		t.Errorf("the setups of %s and of its reviewer's copy made %v", r.ID, made)
	}
	// What it starts with Compose is a project of the copy's own, in its setup too, whatever name the compose file fixes.
	own := strings.TrimSpace(fk.get(t, "review-compose"))
	if inSetup, _ := os.ReadFile(filepath.Join(databases, r.ID+"r", "compose.txt")); own != filepath.Base(dir) || strings.TrimSpace(string(inSetup)) != own {
		t.Errorf("in the copy %s, Compose's project is %q, and %q in its setup", dir, own, inSetup)
	}
	// What the reviewer left running in its copy ended with it.
	pid := strings.TrimSpace(fk.get(t, "review-pid"))
	if stat, err := os.ReadFile("/proc/" + pid + "/stat"); err == nil && !strings.Contains(string(stat), ") Z ") {
		t.Errorf("what the reviewer started in its copy, pid %s, still runs: %s", pid, stat)
	}
}

// A setup may make a database with the name it is given, and what the reviewer runs then look for it by that name: a
// task's reviews share one, instead of leaving one each, also as one goes on in its session once it has its turn.
func TestTheReviewsOfATaskWorkWithOneName(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "verdict-1", `{"summary":"It may not start.","findings":[],"try":true}`)
	fk.set(t, "verdict-2", "major")
	names := filepath.Join(t.TempDir(), "names")
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt", Verify: "Run the app",
		Setup: `echo "$KAMAR_TASK" >> "` + names + `"`})
	if err != nil || len(r.Rounds) != 2 || r.Rounds[1].Review == nil {
		t.Fatalf("report = %+v, %v", r, err)
	}
	got, _ := os.ReadFile(names)
	if want := r.ID + "\n" + r.ID + "r\n" + r.ID + "r\n"; string(got) != want {
		t.Errorf("the setups of the task and of its two reviews were named %q, want %q", got, want)
	}
	if got, want := fk.get(t, "review-names"), strings.Repeat(r.ID+"r\n", 3); got != want {
		t.Errorf("the reviewers worked as %q, want %q", got, want)
	}
}

func TestAReviewWithoutAVerdictNeedsAHuman(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "verdict-1", "none")
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.NeedsHuman || r.Rounds[0].Review.Invalid == "" {
		t.Errorf("report = %+v, %v", r, err)
	}
}

func TestWithoutReviewTheGatesAreEnough(t *testing.T) {
	fk := newFake(t)
	r, err := fk.factory(t, false).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil || !r.Done() || len(r.Rounds) != 1 || r.Rounds[0].Review != nil || fk.get(t, "count") != "2\n" {
		t.Errorf("report = %+v, %v", r, err)
	}
}

func TestATaskWithoutChangesIsNotDone(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "true")
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Nothing"})
	if err != nil || r.Done() || r.NeedsHuman || r.Why != "the agent left no changes" {
		t.Errorf("report = %+v, %v", r, err)
	}
}

func TestWhatTheAgentLeftIsCommitted(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "echo hi > left.txt")
	r, err := fk.factory(t, false).Run(context.Background(), Task{Source: source(t), Text: "Add left.txt"})
	if err != nil || !r.Done() || !r.Rounds[0].CommittedBy || !strings.Contains(r.DiffStat, "1 file changed") {
		t.Errorf("report = %+v, %v", r, err)
	}
}

func TestTasksOfOneRepositoryRunAtOnce(t *testing.T) {
	src := source(t)
	f := newFake(t).factory(t, false)
	f.Runner.Binary = writeScript(t, takePrompt("/dev/null")+`; echo "$PWD" > done.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"s","num_turns":1}'`)
	errs := make(chan error, 4)
	for i := range 4 {
		go func() {
			r, err := f.Run(context.Background(), Task{ID: fmt.Sprintf("t%d", i), Source: src, Text: "x"})
			if err == nil && (r.ID != fmt.Sprintf("t%d", i) || !r.Done()) {
				err = fmt.Errorf("report = %+v", r)
			}
			errs <- err
		}()
	}
	for range 4 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}

func writeScript(t *testing.T, body string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestANewWorktreeIsSetUpBeforeItsAgentStarts(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, true)
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Setup: `printf "%s %s" "$KAMAR_TASK" "$KAMAR_PORT" > .kamar-setup && test -d "$KAMAR_CLONE"`})
	if err != nil || r.Setup == nil || !r.Setup.OK || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if commits, _ := r.Worktree.Changes(context.Background(), 1<<20); slices.ContainsFunc(commits, func(c repo.Change) bool { return c.Path == ".kamar-setup" }) {
		t.Error("what the setup made was committed")
	}
	got, _ := os.ReadFile(filepath.Join(r.Worktree.Dir, ".kamar-setup"))
	if f := strings.Fields(string(got)); len(f) != 2 || f[0] != r.ID || f[1] == "0" {
		t.Errorf("the setup got %q", got)
	}

	r, err = f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Setup: "echo no venv here; exit 3"})
	if err != nil || r.Setup == nil || r.Setup.OK || !r.NeedsHuman || !strings.Contains(r.Why, "setup") || len(r.Rounds) != 0 {
		t.Fatalf("a failed setup: %+v, %v", r, err)
	}
	if !strings.Contains(r.Setup.Output, "no venv here") {
		t.Errorf("the setup's output = %q", r.Setup.Output)
	}
}

func TestTasksOnOneComputerTakeTurnsForTheirSetupAndGates(t *testing.T) {
	src, shared := source(t), t.TempDir()
	f := newFake(t).factory(t, false)
	f.Runner.Binary = writeScript(t, takePrompt("/dev/null")+`; echo "$PWD" > done.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"s","num_turns":1}'`)
	heavy := `mkdir "` + shared + `/busy" 2>/dev/null || echo "$KAMAR_TASK" >> "` + shared + `/overlaps"; sleep 0.2; rmdir "` + shared + `/busy" 2>/dev/null; true`
	errs := make(chan error, 4)
	for i := range 4 {
		go func() {
			r, err := f.Run(context.Background(), Task{ID: fmt.Sprintf("t%d", i), Source: src, Text: "x", Setup: heavy,
				Gates: []gates.Gate{{Name: "tests", Command: heavy}, {Name: "lint", Command: heavy}}})
			if err == nil && !r.Done() {
				err = fmt.Errorf("report = %+v", r)
			}
			errs <- err
		}()
	}
	for range 4 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if overlaps, err := os.ReadFile(filepath.Join(shared, "overlaps")); err == nil {
		t.Errorf("setups or gates of two tasks ran at once, seen by %q", overlaps)
	}
}

func TestTheAgentSetupAndGatesGetTheFactorysEnv(t *testing.T) {
	seen := t.TempDir()
	f := newFake(t).factory(t, false)
	f.Env = []string{"PYTEST_XDIST_AUTO_NUM_WORKERS=5"}
	f.Runner.Binary = writeScript(t, takePrompt("/dev/null")+`; echo "$PYTEST_XDIST_AUTO_NUM_WORKERS" > "`+seen+`/agent"; echo x > done.txt
echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"s","num_turns":1}'`)
	check := `test "$PYTEST_XDIST_AUTO_NUM_WORKERS" = 5`
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "x", Setup: check, Gates: []gates.Gate{{Name: "tests", Command: check}}})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if got, _ := os.ReadFile(filepath.Join(seen, "agent")); strings.TrimSpace(string(got)) != "5" {
		t.Errorf("the agent got PYTEST_XDIST_AUTO_NUM_WORKERS=%q", got)
	}
}

func TestPytestWorkersShareTheCoresAmongTheSlots(t *testing.T) {
	t.Setenv("PYTEST_XDIST_AUTO_NUM_WORKERS", "")
	os.Unsetenv("PYTEST_XDIST_AUTO_NUM_WORKERS")
	for _, c := range []struct{ cores, slots, want int }{{16, 3, 5}, {16, 1, 16}, {4, 3, 2}, {2, 4, 2}, {8, 0, 8}} {
		if got, want := PytestWorkers(c.cores, c.slots), fmt.Sprintf("PYTEST_XDIST_AUTO_NUM_WORKERS=%d", c.want); got != want {
			t.Errorf("PytestWorkers(%d, %d) = %q, want %q", c.cores, c.slots, got, want)
		}
	}
	t.Setenv("PYTEST_XDIST_AUTO_NUM_WORKERS", "3")
	if got := PytestWorkers(16, 3); got != "PYTEST_XDIST_AUTO_NUM_WORKERS=3" {
		t.Errorf("with it in the environment, PytestWorkers = %q", got)
	}
}
