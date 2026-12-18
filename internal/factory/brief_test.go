package factory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
)

// pullSource is a repository with a pull request #7 from a branch, as GitHub keeps it under refs/pull.
func pullSource(t *testing.T) (dir, head, base string) {
	t.Helper()
	dir = source(t)
	base = git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "switch", "--quiet", "-c", "retry")
	os.WriteFile(filepath.Join(dir, "retry.go"), []byte("package api\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "retry webhooks")
	head = git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "update-ref", "refs/pull/7/head", head)
	git(t, dir, "switch", "--quiet", "main")
	return dir, head, base
}

func TestABriefIsWrittenAtThePullRequestsHead(t *testing.T) {
	src, head, base := pullSource(t)
	state := t.TempDir()
	bin := writeScript(t, `cat > "`+state+`/prompt"; for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "`+state+`/args"; ls > "`+state+`/files"
echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"b","num_turns":3,"structured_output":{"summary":"Retries webhooks.","why":"ENG-1 asks for it.","changes":[{"area":"webhooks","what":"retry three times"}],"decisions":["three tries"],"risks":[{"level":"medium","what":"duplicate events"}],"check":["the backoff"],"beyond":"","mixed":""}}'`)
	f := Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}}
	b, err := f.Brief(context.Background(), PullRequest{Source: src, FetchURL: src, Number: 7, Title: "Retry webhooks", Body: "Fixes ENG-1",
		Author: "bob", Head: "retry", HeadSHA: head, Base: "main", BaseSHA: base, Context: "Linear issue ENG-1: webhooks get lost."})
	if err != nil {
		t.Fatal(err)
	}
	if b.Summary != "Retries webhooks." || b.Why != "ENG-1 asks for it." || len(b.Changes) != 1 || b.Risks[0].Level != "medium" || b.SHA != head || b.Tampered {
		t.Errorf("brief = %+v", b)
	}
	prompt, _ := os.ReadFile(filepath.Join(state, "prompt"))
	for _, want := range []string{`Pull request #7, "Retry webhooks", by bob, from retry into main.`, "Fixes ENG-1", "webhooks get lost.", "git diff " + base + "...HEAD", "You only read"} {
		if !strings.Contains(string(prompt), want) {
			t.Errorf("the prompt lacks %q:\n%s", want, prompt)
		}
	}
	if files, _ := os.ReadFile(filepath.Join(state, "files")); !strings.Contains(string(files), "retry.go") {
		t.Errorf("the briefer did not run at the pull request's head: %s", files)
	}
	if args, _ := os.ReadFile(filepath.Join(state, "args")); !strings.Contains(string(args), "--json-schema") || strings.Contains(string(args), "Edit") ||
		!strings.Contains(string(args), "--setting-sources\nuser\n") || !strings.Contains(string(args), `"disableAllHooks":true`) ||
		strings.Contains(string(args), "Bash(find") || strings.Contains(string(args), "Bash(rg") || !strings.Contains(string(args), "Bash(* --output*)") {
		t.Errorf("the briefer ran with the pull request's own settings, or tools that run commands:\n%s", args)
	}
	if args, _ := os.ReadFile(filepath.Join(state, "args")); !strings.Contains(string(args), "--permission-mode\ndontAsk\n") || strings.Contains(string(args), "--permission-prompt-tool") {
		t.Errorf("the briefer may be asked for permissions:\n%s", args)
	}
	if entries, _ := os.ReadDir(filepath.Join(f.Data, "worktrees")); len(entries) != 0 {
		t.Errorf("the briefer's worktree was left: %v", entries)
	}
}

func TestABriefWithoutAnAnswerFails(t *testing.T) {
	src, head, base := pullSource(t)
	bin := writeScript(t, `cat > /dev/null; echo hi > stray.txt; echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"b"}'`)
	f := Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}}
	_, err := f.Brief(context.Background(), PullRequest{Source: src, FetchURL: src, Number: 7, HeadSHA: head, Base: "main", BaseSHA: base})
	if err == nil || !strings.Contains(err.Error(), "without a brief") {
		t.Errorf("err = %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(f.Data, "worktrees")); len(entries) != 0 {
		t.Errorf("the briefer's worktree was left: %v", entries)
	}
}

func TestABriefAfterAnotherSaysWhatChanged(t *testing.T) {
	src, head, base := pullSource(t)
	state := t.TempDir()
	bin := writeScript(t, `cat > "`+state+`/prompt"
echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"b","num_turns":3,"structured_output":{"summary":"Retries webhooks, tested.","why":"ENG-1.","changes":[{"area":"Webhooks","what":"retry","files":["retry.go"]}],"decisions":[],"risks":[{"level":"medium","area":"webhooks ","what":"Duplicates, still.","before":2},{"level":"low","area":"billing","what":"A new log line.","before":0},{"level":"low","area":"","what":"Made up.","before":9}],"check":[],"beyond":"","mixed":"","since":"Adds a test for the retries.","gone":[{"risk":1,"how":"The loop now stops after three tries."}]}}'`)
	f := Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}}
	before := &Brief{Summary: "Retries webhooks.", SHA: base, Risks: []BriefRisk{
		{Level: "high", Area: "webhooks", What: "It may retry forever."}, {Level: "medium", What: "Duplicate events."}}}
	pr := PullRequest{Source: src, FetchURL: src, Number: 7, Title: "Retry webhooks", HeadSHA: head, Base: "main", BaseSHA: base, Before: before}
	b, err := f.Brief(context.Background(), pr)
	if err != nil {
		t.Fatal(err)
	}
	if b.Before != base || b.Since != "Adds a test for the retries." || b.Changes[0].Files[0] != "retry.go" {
		t.Errorf("brief = %+v", b)
	}
	if r := b.Risks; r[0].Area != "Webhooks" || r[0].New || r[1].Area != "" || !r[1].New || !r[2].New {
		t.Errorf("risks = %+v", r)
	}
	if len(b.Resolved) != 1 || b.Resolved[0].What != "It may retry forever." || b.Resolved[0].Level != "high" ||
		b.Resolved[0].How != "The loop now stops after three tries." {
		t.Errorf("resolved = %+v", b.Resolved)
	}
	prompt, _ := os.ReadFile(filepath.Join(state, "prompt"))
	for _, want := range []string{"You briefed this pull request before, at " + base, "1. [high] It may retry forever.", "2. [medium] Duplicate events.",
		"git diff " + base + "..HEAD"} {
		if !strings.Contains(string(prompt), want) {
			t.Errorf("the prompt lacks %q:\n%s", want, prompt)
		}
	}

	before.SHA = strings.Repeat("e", 40)
	if _, err := f.Brief(context.Background(), pr); err != nil {
		t.Fatal(err)
	}
	if prompt, _ := os.ReadFile(filepath.Join(state, "prompt")); !strings.Contains(string(prompt), "That commit is gone") || strings.Contains(string(prompt), "git diff "+before.SHA) {
		t.Errorf("after a rewritten history, the prompt is:\n%s", prompt)
	}

	pr.Before = nil
	b, err = f.Brief(context.Background(), pr)
	if err != nil {
		t.Fatal(err)
	}
	if b.Before != "" || b.Since != "" || len(b.Resolved) != 0 || b.Risks[1].New {
		t.Errorf("a first brief = %+v", b)
	}
	if prompt, _ := os.ReadFile(filepath.Join(state, "prompt")); !strings.Contains(string(prompt), "This is the first brief") {
		t.Errorf("a first brief was asked as:\n%s", prompt)
	}
}
