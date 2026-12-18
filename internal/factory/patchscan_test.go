package factory

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/repo"
)

// tokenTail is the part of a GitHub token the tests below put after its prefix themselves, so that this file holds
// no credential's shape.
const tokenTail = "R7kQ2mX9vL4pT8wN3bY6cJ1hF5dS0aZeUiOq"

// scannedDiff is a diff of no context, as repo.Worktree.Patch gives: a token added on line 12 of a file, a workflow
// removed, a dependency and a script added to a manifest, a URL moved from one file to another, a new one, and one
// that reaches nothing outside the computer.
var scannedDiff = strings.Join([]string{
	"diff --git a/internal/app/config.go b/internal/app/config.go",
	"index 1111111..2222222 100644",
	"--- a/internal/app/config.go",
	"+++ b/internal/app/config.go",
	"@@ -10,0 +11,2 @@ package app",
	"+// the token of the API",
	`+const token = "gh` + `p_` + tokenTail + `"`,
	"diff --git a/.github/workflows/release.yml b/.github/workflows/release.yml",
	"deleted file mode 100644",
	"index 3333333..0000000",
	"--- a/.github/workflows/release.yml",
	"+++ /dev/null",
	"@@ -1,2 +0,0 @@",
	"-on: push",
	"-jobs: {}",
	"diff --git a/web/package.json b/web/package.json",
	"index 4444444..5555555 100644",
	"--- a/web/package.json",
	"+++ b/web/package.json",
	"@@ -5,0 +6,3 @@",
	`+    "left-pad": "^1.3.0",`,
	"+  },",
	`+  // a comment`,
	"diff --git a/docs/old.md b/docs/new.md",
	"similarity 90%",
	"rename from docs/old.md",
	"rename to docs/new.md",
	"index 6666666..7777777 100644",
	"--- a/docs/old.md",
	"+++ b/docs/new.md",
	"@@ -3 +3 @@",
	"-See https://docs.acme.dev/start for more.",
	"+See https://docs.acme.dev/start, or https://status.acme.dev.",
	"+Run it at http://localhost:3000 or https://app.example.com/x.",
}, "\n")

func TestTheScanOfAPatchFindsWhatItAdds(t *testing.T) {
	s := ScanPatch(scannedDiff)
	if want := []string{"internal/app/config.go:12 (GitHub token)"}; !slices.Equal(s.Secrets, want) {
		t.Errorf("secrets = %q, want %q", s.Secrets, want)
	}
	if want := []string{".github/workflows/release.yml"}; !slices.Equal(s.CI, want) {
		t.Errorf("CI = %q, want %q", s.CI, want)
	}
	if want := []string{`web/package.json: "left-pad": "^1.3.0",`}; !slices.Equal(s.Dependencies, want) {
		t.Errorf("dependencies = %q, want %q", s.Dependencies, want)
	}
	if want := []string{"https://status.acme.dev"}; !slices.Equal(s.URLs, want) {
		t.Errorf("URLs = %q, want %q: the moved one and those that reach no one stay out", s.URLs, want)
	}
	for _, f := range s.Secrets {
		if strings.Contains(f, tokenTail) {
			t.Errorf("a finding holds the secret: %q", f)
		}
	}
}

func TestAPatchWithNothingToSayWarnsOfNothing(t *testing.T) {
	s := ScanPatch("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-package a\n+package b")
	if s.Warns() || len(s.Secrets) > 0 {
		t.Errorf("scan = %+v", s)
	}
	if lookAt(&s, english) != "" || lookAt(nil, english) != "" {
		t.Error("a pull request of a plain change has a section to look at")
	}
}

func TestCheckPatchRefusesABranchWithASecret(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "--quiet", "--initial-branch=main")
	git(t, dir, "commit", "--quiet", "--allow-empty", "-m", "start")
	git(t, dir, "checkout", "--quiet", "-b", "task")
	writeFiles(t, dir, map[string]string{"config.go": "package config\n\nconst token = \"gh" + "p_" + tokenTail + "\"\n"})
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "add the config")
	r := Report{Worktree: repo.Worktree{Dir: dir, Branch: "task", Base: "main"}, Commits: []string{"add the config"}}
	err := CheckPatch(context.Background(), &r)
	var refused SecretInPatch
	added := git(t, dir, "rev-parse", "--short", "HEAD")
	if !errors.As(err, &refused) || !slices.Equal(refused.Found, []string{"config.go:3 (GitHub token) in commit " + added}) {
		t.Fatalf("CheckPatch = %v", err)
	}
	p := &fakePublisher{}
	if _, err := (Factory{}).Publish(context.Background(), doneReportIn(r), Task{Text: "Add the config"}, p); !errors.As(err, new(PushFailed)) ||
		!errors.As(err, &refused) || p.pushed != "" {
		t.Errorf("Publish = %v, pushed %q", err, p.pushed)
	}

	// Once the secret is gone from the branch, it goes.
	git(t, dir, "reset", "--quiet", "--hard", "main")
	writeFiles(t, dir, map[string]string{"config.go": "package config\n\nconst token = \"\"\n"})
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "add the config")
	if _, err := (Factory{}).Publish(context.Background(), doneReportIn(r), Task{Text: "Add the config"}, p); err != nil || p.pushed != "task" {
		t.Errorf("Publish of a clean branch = %v, pushed %q", err, p.pushed)
	}
}

// TestCheckPatchScansTheBranchItPushes has the scan look at the branch a push sends, not at where the worktree's HEAD
// was left: an agent that leaves HEAD detached, or on another branch, does not hide a secret its branch has.
func TestCheckPatchScansTheBranchItPushes(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "--quiet", "--initial-branch=main")
	git(t, dir, "commit", "--quiet", "--allow-empty", "-m", "start")
	git(t, dir, "checkout", "--quiet", "-b", "task")
	writeFiles(t, dir, map[string]string{"config.go": "package config\n\nconst token = \"gh" + "p_" + tokenTail + "\"\n"})
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "add the config")
	added := git(t, dir, "rev-parse", "--short", "HEAD")
	r := Report{Worktree: repo.Worktree{Dir: dir, Branch: "task", Base: "main"}, Commits: []string{"add the config"}}
	for _, leave := range [][]string{{"checkout", "--quiet", "--detach", "main"}, {"checkout", "--quiet", "-b", "elsewhere", "main"}} {
		git(t, dir, leave...)
		err := CheckPatch(context.Background(), &r)
		var refused SecretInPatch
		if !errors.As(err, &refused) || !slices.Equal(refused.Found, []string{"config.go:3 (GitHub token) in commit " + added}) {
			t.Errorf("after git %s, CheckPatch = %v", strings.Join(leave, " "), err)
		}
		p := &fakePublisher{}
		if _, err := (Factory{}).Publish(context.Background(), doneReportIn(r), Task{Text: "Add the config"}, p); !errors.As(err, &refused) || p.pushed != "" {
			t.Errorf("after git %s, Publish = %v, pushed %q", strings.Join(leave, " "), err, p.pushed)
		}
	}
}

func TestCheckPatchRefusesASecretOneCommitAddsAndTheNextTakesOut(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "--quiet", "--initial-branch=main")
	git(t, dir, "commit", "--quiet", "--allow-empty", "-m", "start")
	git(t, dir, "checkout", "--quiet", "-b", "task")
	writeFiles(t, dir, map[string]string{"config.go": "package config\n\nconst token = \"gh" + "p_" + tokenTail + "\"\n"})
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "add the config")
	added := git(t, dir, "rev-parse", "--short", "HEAD")
	writeFiles(t, dir, map[string]string{"config.go": "package config\n\nconst token = \"\"\n"})
	git(t, dir, "commit", "--quiet", "-am", "take the token out")
	r := Report{Worktree: repo.Worktree{Dir: dir, Branch: "task", Base: "main"}}
	if diff, _ := r.Worktree.Patch(context.Background()); strings.Contains(diff, tokenTail) {
		t.Fatalf("the branch's whole diff still has the token: the test does not test what it says")
	}
	err := CheckPatch(context.Background(), &r)
	var refused SecretInPatch
	if !errors.As(err, &refused) || !slices.Equal(refused.Found, []string{"config.go:3 (GitHub token) in commit " + added}) {
		t.Fatalf("CheckPatch = %v: a push would take the token to the remote's history", err)
	}
	p := &fakePublisher{}
	if _, err := (Factory{}).Publish(context.Background(), doneReportIn(r), Task{Text: "Add the config"}, p); !errors.As(err, &refused) || p.pushed != "" {
		t.Errorf("Publish = %v, pushed %q", err, p.pushed)
	}
}

func TestCheckPatchRefusesASecretAMergeBringsIn(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "--quiet", "--initial-branch=main")
	writeFiles(t, dir, map[string]string{"config.go": "package config\n\nconst token = \"\"\n"})
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "start")
	git(t, dir, "checkout", "--quiet", "-b", "task")
	writeFiles(t, dir, map[string]string{"config.go": "package config\n\nconst token = \"branch\"\n"})
	git(t, dir, "commit", "--quiet", "-am", "the branch's token")
	git(t, dir, "checkout", "--quiet", "main")
	writeFiles(t, dir, map[string]string{"config.go": "package config\n\nconst token = \"main\"\n"})
	git(t, dir, "commit", "--quiet", "-am", "main's token")
	git(t, dir, "checkout", "--quiet", "task")
	// Bringing the branch up to date with main, the conflict is resolved with a credential that no commit adds. The
	// merge stops on the conflict, so it runs without git's helper, but with its identity: without one, newer versions
	// of git refuse to start the merge at all.
	cmd := exec.Command("git", "merge", "--quiet", "main")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); !strings.Contains(string(out), "CONFLICT") {
		t.Fatalf("git merge = %v, without a conflict:\n%s", err, out)
	}
	writeFiles(t, dir, map[string]string{"config.go": "package config\n\nconst token = \"gh" + "p_" + tokenTail + "\"\n"})
	git(t, dir, "commit", "--quiet", "-am", "merge main")
	if parents := strings.Fields(git(t, dir, "rev-list", "--parents", "-n1", "HEAD")); len(parents) != 3 {
		t.Fatalf("the last commit has parents %q: it is not a merge, and the test does not test what it says", parents[1:])
	}
	r := Report{Worktree: repo.Worktree{Dir: dir, Branch: "task", Base: "main"}}
	if commits, _ := r.Worktree.CommitPatches(context.Background()); strings.Contains(commits, tokenTail) {
		t.Fatalf("a commit shows the token: the test does not test what it says")
	}
	err := CheckPatch(context.Background(), &r)
	var refused SecretInPatch
	if !errors.As(err, &refused) || !slices.Equal(refused.Found, []string{"config.go:3 (GitHub token)"}) {
		t.Fatalf("CheckPatch = %v: a push would take the token a merge brought in", err)
	}
}

func TestEachSecretIsListedOnce(t *testing.T) {
	got := mergeSecrets([]secretAt{{"a.go:3 (GitHub token)", "a"}, {"b.go:1 (Slack token)", "b"}}, []secretAt{{"a.go:3 (GitHub token) in commit abc1234", "a"}})
	if want := []string{"a.go:3 (GitHub token) in commit abc1234", "b.go:1 (Slack token)"}; !slices.Equal(got, want) {
		t.Errorf("mergeSecrets = %q, want %q", got, want)
	}

	// A later commit that adds lines above it moves its line in the whole diff, and it is still listed once, by the
	// commit that added it.
	dir := t.TempDir()
	git(t, dir, "init", "--quiet", "--initial-branch=main")
	git(t, dir, "commit", "--quiet", "--allow-empty", "-m", "start")
	git(t, dir, "checkout", "--quiet", "-b", "task")
	writeFiles(t, dir, map[string]string{"config.go": "package config\n\nconst token = \"gh" + "p_" + tokenTail + "\"\n"})
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "add the config")
	added := git(t, dir, "rev-parse", "--short", "HEAD")
	writeFiles(t, dir, map[string]string{"config.go": "// Package config is the settings.\n\npackage config\n\nconst token = \"gh" + "p_" + tokenTail + "\"\n"})
	git(t, dir, "commit", "--quiet", "-am", "document the config")
	r := Report{Worktree: repo.Worktree{Dir: dir, Branch: "task", Base: "main"}}
	var refused SecretInPatch
	if err := CheckPatch(context.Background(), &r); !errors.As(err, &refused) || !slices.Equal(refused.Found, []string{"config.go:3 (GitHub token) in commit " + added}) {
		t.Errorf("CheckPatch of a secret a later commit moved = %v", err)
	}
}

// pushedPublisher is fakePublisher on a repository whose branch has the report's last commit already, as when opening
// the pull request failed once the push went.
type pushedPublisher struct{ fakePublisher }

func (p *pushedPublisher) Pushed(context.Context, string, string) (bool, error) { return true, nil }

func TestAPullRequestOpenedAfterItsPushSaysWhatToLookAt(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "--quiet", "--initial-branch=main")
	git(t, dir, "commit", "--quiet", "--allow-empty", "-m", "start")
	git(t, dir, "checkout", "--quiet", "-b", "task")
	writeFiles(t, dir, map[string]string{".github/workflows/ci.yml": "on: push\n"})
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "add the workflow")
	r := doneReportIn(Report{Worktree: repo.Worktree{Dir: dir, Branch: "task", Base: "main"}})
	r.Log = []repo.Made{{SHA: git(t, dir, "rev-parse", "HEAD")}}
	p := &pushedPublisher{}
	if _, err := (Factory{}).Publish(context.Background(), r, Task{Text: "Add the workflow"}, p); err != nil {
		t.Fatal(err)
	}
	if p.pushed != "" || !strings.Contains(p.pr.Body, "- CI it changes:\n  - `.github/workflows/ci.yml`") {
		t.Errorf("pushed %q; the pull request:\n%s", p.pushed, p.pr.Body)
	}
}

func TestCheckPatchRefusesABranchItCannotRead(t *testing.T) {
	r := Report{Worktree: repo.Worktree{Dir: t.TempDir(), Branch: "task", Base: "main"}}
	if err := CheckPatch(context.Background(), &r); err == nil {
		t.Error("kamar would push a branch it could not read")
	}
}

// doneReportIn is doneReport on the worktree of r.
func doneReportIn(r Report) Report {
	d := doneReport()
	d.Worktree = r.Worktree
	return d
}

func TestWhatToLookAtIsInEveryPullRequestAndWrittenAnewEachRound(t *testing.T) {
	r := doneReport()
	r.Scan = &PatchScan{CI: []string{".github/workflows/ci.yml"}, URLs: []string{"https://api.acme.dev/x`y"}}
	private := Factory{}.PullRequest(r, Task{Text: "Call the API"}, false).Body
	public := Factory{}.PullRequest(r, Task{Text: "Call the API"}, true).Body
	for _, body := range []string{private, public} {
		for _, want := range []string{"## Before merging, look at\n\n- CI it changes:\n  - `.github/workflows/ci.yml`\n",
			"- URLs it adds:\n  - `` https://api.acme.dev/x`y ``\n"} {
			if !strings.Contains(body, want) {
				t.Errorf("the pull request lacks %q:\n%s", want, body)
			}
		}
		if strings.Contains(body, "dependencies") {
			t.Errorf("the pull request names a kind it found nothing of:\n%s", body)
		}
	}
	spanish := Factory{Language: func() string { return "español" }}.PullRequest(r, Task{Text: "Llama a la API"}, false).Body
	if !strings.Contains(spanish, "## Antes de mergear, mira\n\n- Lo que cambia del CI:") {
		t.Errorf("the pull request in Spanish:\n%s", spanish)
	}
	// The section is kamar's: the next round writes it anew, and once the branch has nothing to look at, it goes.
	others, ours := kamarParts(private)
	if strings.Contains(others, "Before merging") || !strings.Contains(ours, "Before merging") {
		t.Errorf("the section is not one of kamar's: others %q", others)
	}
	r.Scan = &PatchScan{}
	body, _ := keepWritten(private, Factory{}.PullRequest(r, Task{Text: "Call the API"}, false).Body, "")
	if strings.Contains(body, "Before merging") {
		t.Errorf("the section stayed once the branch had nothing to look at:\n%s", body)
	}
}
