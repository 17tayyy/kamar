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
	bin := writeScript(t, `cat > "`+state+`/prompt"; printf '%s\n' "$@" > "`+state+`/args"; ls > "`+state+`/files"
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
	if args, _ := os.ReadFile(filepath.Join(state, "args")); !strings.Contains(string(args), "--json-schema") || strings.Contains(string(args), "Edit") {
		t.Errorf("the briefer ran with:\n%s", args)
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
