package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/disk"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/repo"
)

// TestMain lets a test's agent run this test binary as kamar, for the hooks kamar gives it, the test of an update run it
// as the kamar that watches the new one and as the new one, and that of a computer that joins as the kamar it gets. The tests run with a home folder of their own: kamar
// serve looks there for the Claude accounts of the computer, and those of whoever runs the tests are none of theirs.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && slices.Contains([]string{"hook", "note", "watch-update", "serve", "worker"}, os.Args[1]) {
		release = cmp.Or(os.Getenv("KAMAR_TEST_RELEASE"), release)
		cmd := newRootCmd()
		cmd.SetArgs(os.Args[1:])
		if cmd.Execute() != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	home, err := os.MkdirTemp("", "kamar-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// go, which some tests run, keeps its modules, builds and settings under the home folder: they stay where they were.
	if os.Getenv("GOPATH") == "" {
		os.Setenv("GOPATH", build.Default.GOPATH)
	}
	if c, err := os.UserCacheDir(); err == nil && os.Getenv("GOCACHE") == "" {
		os.Setenv("GOCACHE", filepath.Join(c, "go-build"))
	}
	if c, err := os.UserConfigDir(); err == nil && os.Getenv("GOENV") == "" {
		os.Setenv("GOENV", filepath.Join(c, "go", "env"))
	}
	os.Setenv("HOME", home)
	os.Unsetenv("CLAUDE_CONFIG_DIR")
	// The agent of a kamar task that works on kamar has it set, and it quiets the hooks the tests run.
	os.Unsetenv(agent.InFactory)
	// A kamar serve of a test on a computer with little room left would clean the user's own build cache.
	roomy := filepath.Join(home, "disk")
	if err := os.WriteFile(roomy, []byte("500G 300G\n"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv(disk.FileEnv, roomy)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

// hookAgent is a claude that, as the implementer, runs the PreToolUse hook its --settings give it as Claude Code would,
// before editing internal/pay/charge.go twice, and keeps what the hook answered each time in hook-<call>-<edit> in its
// state folder, with its arguments in args-<call>. As the reviewer, it asks for changes once.
const hookAgent = `#!/bin/sh
S="{{state}}"
n=$(( $(cat "$S/count" 2>/dev/null || echo 0) + 1 )); echo $n > "$S/count"
for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "$S/args-$n"
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > "$S/prompt-$n" ;; *) cat > /dev/null ;; esac
case " $* " in
*" --json-schema "*)
	if [ -f "$S/reviewed" ]; then v='"structured_output":{"summary":"Fine.","findings":[]}'
	else touch "$S/reviewed"; v='"structured_output":{"summary":"No.","findings":[{"file":"internal/pay/charge.go","line":1,"severity":"major","problem":"p","fix":"f"}]}'; fi
	echo '{"type":"result","subtype":"success","is_error":false,"result":"reviewed","session_id":"rev-'$n'",'"$v"'}'
	exit 0 ;;
esac
settings=""; prev=""
for a in "$@"; do if [ "$prev" = "--settings" ]; then settings=$a; fi; prev=$a; done
if [ -f "$settings" ]; then settings=$(cat "$settings"); fi
hook=$(printf '%s' "$settings" | sed -n 's/.*"PreToolUse":[^]]*"command":"\([^"]*\)".*/\1/p')
for k in 1 2; do
	if [ -n "$hook" ]; then
		printf '{"session_id":"s-%s","cwd":"%s","hook_event_name":"PreToolUse","tool_name":"Edit","tool_input":{"file_path":"%s/internal/pay/charge.go"}}' "$n" "$PWD" "$PWD" |
			eval "$hook" > "$S/hook-$n-$k"
	else
		: > "$S/hook-$n-$k"
	fi
done
echo "// $n" >> internal/pay/charge.go && git add -A && git commit --quiet -m "edit $n"
echo '{"type":"result","subtype":"success","is_error":false,"result":"Did it.","session_id":"impl-1","num_turns":1}'
`

const (
	pitfallNote = `---
name: cobro-redondea
description: el cobro redondea a la baja los céntimos
kind: pitfall
scope: project:acme
applies_to: [internal/pay/**]
---

Body.
`
	sourcedNote = `---
name: cobro-en-euros
description: los importes van en céntimos de euro
kind: decision
scope: project:acme
sources:
  - file:api/internal/pay/charge.go
---

Body.
`
	otherShelfNote = `---
name: nota-de-otro-proyecto
description: no es de este repositorio
kind: pitfall
scope: project:otro
applies_to: [internal/pay/**]
sources:
  - file:api/internal/pay/charge.go
---

Body.
`
)

// taskWithNotes runs a task on a repository of the shelf acme whose agent edits internal/pay/charge.go, with a brain
// that holds notes on it, and returns the state folder of its agent.
func taskWithNotes(t *testing.T) string {
	t.Helper()
	state, _ := runTaskWithNotes(t)
	return state
}

// runTaskWithNotes is taskWithNotes, with a block of notes for the agent's prompt, and the task's report.
func runTaskWithNotes(t *testing.T) (string, factory.Report) {
	t.Helper()
	return runTaskOn(t, func(ft *factory.Task) {
		ft.Brain = map[string]string{
			"projects/acme/cobro-redondea.md":        pitfallNote,
			"projects/acme/cobro-en-euros.md":        sourcedNote,
			"projects/otro/nota-de-otro-proyecto.md": otherShelfNote,
			"waiting/nota-que-espera.md":             strings.ReplaceAll(otherShelfNote, "nota-de-otro-proyecto", "nota-que-espera"),
		}
	})
}

// runTaskOn runs a task on a repository of the shelf acme whose agent edits internal/pay/charge.go, with the brain
// set gives it, and returns the state folder of its agent and the task's report.
func runTaskOn(t *testing.T, set func(*factory.Task)) (string, factory.Report) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "api")
	for _, args := range [][]string{{"init", "--quiet", "--initial-branch=main", src}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	os.MkdirAll(filepath.Join(src, "internal", "pay"), 0o755)
	os.WriteFile(filepath.Join(src, "internal", "pay", "charge.go"), []byte("package pay\n"), 0o644)
	for _, args := range [][]string{{"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = src
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	state := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte(strings.ReplaceAll(hookAgent, "{{state}}", state)), 0o755); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f := factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}, Review: true, Kamar: self,
		Identity: repo.Identity{Name: "Ada", Email: "ada@example.com"}}
	task := factory.Task{Source: src, Text: "Edit charge.go", Shelves: []string{"acme"},
		Notes: "What the user's brain says: prefer small commits", NotePaths: []string{"me/commits-pequenos.md"}}
	set(&task)
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || len(r.Rounds) != 2 {
		t.Fatalf("the task: %v\n%+v", err, r)
	}
	return state, r
}

func readState(t *testing.T, state, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(state, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestATasksAgentHearsOfAPitfallOnTheFileItEdits(t *testing.T) {
	state := taskWithNotes(t)
	got := readState(t, state, "hook-1-1")
	t.Logf("what the hook told the agent as it went to edit internal/pay/charge.go:\n%s", got)
	if !strings.Contains(got, `"hookEventName":"PreToolUse"`) || !strings.Contains(got, "cobro-redondea") ||
		!strings.Contains(got, "a pitfall: el cobro redondea a la baja los céntimos") {
		t.Errorf("the agent did not hear of the pitfall that applies to the file:\n%s", got)
	}
	if args := readState(t, state, "args-1"); !strings.Contains(args, "--include-hook-events") {
		t.Errorf("the hook's answer does not reach the run's log:\n%s", args)
	}
}

func TestATasksAgentHearsOfANoteThatCitesTheFileItEdits(t *testing.T) {
	got := readState(t, taskWithNotes(t), "hook-1-1")
	if !strings.Contains(got, "cobro-en-euros") || !strings.Contains(got, "los importes van en céntimos de euro") {
		t.Errorf("the agent did not hear of the note that cites the file in its sources:\n%s", got)
	}
	if strings.Index(got, "cobro-redondea") > strings.Index(got, "cobro-en-euros") {
		t.Errorf("the pitfall does not come first:\n%s", got)
	}
}

func TestATasksAgentHearsOfANoteOnceInTheTask(t *testing.T) {
	state := taskWithNotes(t)
	if first := readState(t, state, "hook-1-1"); !strings.Contains(first, "cobro-redondea") {
		t.Fatalf("the agent did not hear of the notes the first time:\n%s", first)
	}
	// Call 2 is the reviewer's and 3 the one that confirms what it found; 4 is the agent's next round, in the same task.
	for _, name := range []string{"hook-1-2", "hook-4-1", "hook-4-2"} {
		if got := readState(t, state, name); got != "" {
			t.Errorf("%s: the agent heard of the notes again:\n%s", name, got)
		}
	}
	for _, name := range []string{"args-2", "args-3"} {
		if args := readState(t, state, name); strings.Contains(args, "task-notes") {
			t.Errorf("%s: a reviewer got the hook of the task's agent:\n%s", name, args)
		}
	}
}

func TestATasksAgentDoesNotHearOfNotesOfAnotherShelf(t *testing.T) {
	got := readState(t, taskWithNotes(t), "hook-1-1")
	if !strings.Contains(got, "cobro-redondea") {
		t.Fatalf("the agent heard of no note of its own shelf:\n%s", got)
	}
	if strings.Contains(got, "nota-de-otro-proyecto") || strings.Contains(got, "nota-que-espera") {
		t.Errorf("the agent heard of a note that is not of its repository's shelf:\n%s", got)
	}
}

func TestATaskKeepsTheNotesItReceived(t *testing.T) {
	_, r := runTaskWithNotes(t)
	if r.Received == nil {
		t.Fatal("the task's report keeps no notes it received")
	}
	t.Logf("the notes the task received: block %v, files %v", r.Received.Block, r.Received.Files)
	if !slices.Equal(r.Received.Block, []string{"me/commits-pequenos.md"}) {
		t.Errorf("the notes of the block its prompt began with: %v", r.Received.Block)
	}
	if want := []string{"projects/acme/cobro-en-euros.md", "projects/acme/cobro-redondea.md"}; !slices.Equal(r.Received.Files, want) {
		t.Errorf("the notes the hook told it on the file it edited: %v, want %v", r.Received.Files, want)
	}
	if want := []string{"me/commits-pequenos.md", "projects/acme/cobro-en-euros.md", "projects/acme/cobro-redondea.md"}; !slices.Equal(r.Received.All(), want) {
		t.Errorf("all it received: %v, want %v", r.Received.All(), want)
	}
}

// shelfNotes are the notes of a task that does not learn: kamar gives them to it apart from the brain learning
// weighs against, which it does not get. The one on the shelf cites the repository by the folder the user keeps it
// in, payments-api, as remotes.yaml says, and was verified long before charge.go last changed.
var shelfNotes = map[string]memory.NoteCopy{
	"projects/acme/cobro-redondea.md": {Content: pitfallNote, Written: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
	"projects/acme/cobro-en-euros.md": {Content: strings.Replace(strings.ReplaceAll(sourcedNote, "file:api/", "file:payments-api/"),
		"---\n\nBody.", "verified: 2020-01-01\n---\n\nLos importes de los cobros viajan siempre en céntimos.", 1)},
	"me/commits-pequenos.md":                 {Content: "---\nname: commits-pequenos\ndescription: commits pequeños\nkind: preference\nscope: global\n---\n\nBody.\n"},
	"projects/otro/nota-de-otro-proyecto.md": {Content: otherShelfNote},
}

func TestATaskThatDoesNotLearnHearsOfTheNotesOnItsFiles(t *testing.T) {
	state, r := runTaskOn(t, func(ft *factory.Task) { ft.ShelfNotes, ft.RepoName = shelfNotes, "payments-api" })
	got := readState(t, state, "hook-1-1")
	t.Logf("what the hook told the agent as it went to edit internal/pay/charge.go:\n%s", got)
	for _, want := range []string{"cobro-redondea", "a pitfall: el cobro redondea a la baja los céntimos", "cobro-en-euros"} {
		if !strings.Contains(got, want) {
			t.Errorf("the agent did not hear %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "nota-de-otro-proyecto") {
		t.Errorf("the agent heard of a note of another shelf:\n%s", got)
	}
	if want := "  - to review: payments-api/internal/pay/charge.go changed on "; !strings.Contains(got, want) ||
		strings.Count(got, "to review") != 1 {
		t.Errorf("the note whose source changed since it was verified is not marked, or another is:\n%s", got)
	}
	if r.Received == nil || !slices.Equal(r.Received.Files, []string{"projects/acme/cobro-en-euros.md", "projects/acme/cobro-redondea.md"}) {
		t.Errorf("the notes the task received on its files: %+v", r.Received)
	}
}

func TestATasksAgentFindsANoteBySearching(t *testing.T) {
	state, _ := runTaskOn(t, func(ft *factory.Task) { ft.ShelfNotes = shelfNotes })
	var line struct {
		Message struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(readState(t, state, "prompt-1")), &line); err != nil || len(line.Message.Content) == 0 {
		t.Fatalf("the agent's prompt: %v", err)
	}
	prompt := line.Message.Content[0].Text
	m := regexp.MustCompile("`([^`]+ note search --brain [^`]+) <words>`").FindStringSubmatch(prompt)
	if m == nil {
		t.Fatalf("the agent's prompt does not say how to search the brain:\n%s", prompt)
	}
	if !strings.Contains(prompt, " note show --brain ") {
		t.Errorf("the agent's prompt does not say how to read a note:\n%s", prompt)
	}
	out, err := exec.Command("sh", "-c", m[1]+" importes cobros").CombinedOutput()
	t.Logf("%s importes cobros:\n%s", m[1], out)
	if err != nil || !strings.Contains(string(out), "projects/acme/cobro-en-euros.md") {
		t.Errorf("the search the prompt gives did not find the note: %v", err)
	}
	if strings.Contains(string(out), "nota-de-otro-proyecto") {
		t.Errorf("the search found a note of another shelf:\n%s", out)
	}
}
