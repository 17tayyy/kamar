package scripts

import (
	"context"
	"encoding/base64"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
)

// localGitHub starts verify-kamar's local GitHub with the repository acme/api, whose main has one commit, and makes it
// the GitHub kamar works with. It returns a checkout of the repository and what somebody does on that GitHub.
func localGitHub(t *testing.T) (checkout string, client github.Client, does func(what, body string)) {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	for k, v := range map[string]string{"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1", "GIT_AUTHOR_NAME": "me", "GIT_AUTHOR_EMAIL": "me@example.com",
		"GIT_COMMITTER_NAME": "me", "GIT_COMMITTER_EMAIL": "me@example.com"} {
		t.Setenv(k, v)
	}
	dir := t.TempDir()
	bare := filepath.Join(dir, "repos", "acme", "api.git")
	checkout = filepath.Join(dir, "checkout")
	inGit(t, dir, "init", "-q", "--bare", "-b", "main", bare)
	inGit(t, bare, "config", "http.receivepack", "true")
	inGit(t, dir, "init", "-q", "-b", "main", checkout)
	writeFile(t, filepath.Join(checkout, "a.txt"), "one\n")
	inGit(t, checkout, "add", "-A")
	inGit(t, checkout, "commit", "-qm", "first")
	inGit(t, checkout, "push", "-q", bare, "main")

	const key = "local-key"
	writeFile(t, filepath.Join(dir, "key"), key)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	cmd := exec.Command(python, "-I", filepath.Join("..", ".claude", "skills", "verify-kamar", "bin", "github.py"), dir, strconv.Itoa(port), filepath.Join(dir, "key"))
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })

	was := config.GitHubNow()
	github.Use(config.GitHub{Web: "http://127.0.0.1:" + strconv.Itoa(port)})
	t.Cleanup(func() { github.Use(was) })
	client = github.Client{Token: key}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, err := client.User(t.Context()); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	return checkout, client, func(what, body string) {
		t.Helper()
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, config.GitHubNow().Web+"/_verify/"+what, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s %s: %s", what, body, resp.Status)
		}
	}
}

func inGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTheLocalGitHubTakesAPullRequestToItsMerge(t *testing.T) {
	checkout, c, does := localGitHub(t)
	ctx := t.Context()
	r := github.Repo{Owner: "acme", Name: "api"}
	if err := c.CheckAccess(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := (github.Client{Token: "another"}).CheckAccess(ctx, r); err == nil {
		t.Error("another token reaches it")
	}

	push := func(text string) string {
		t.Helper()
		writeFile(t, filepath.Join(checkout, "b.txt"), text)
		inGit(t, checkout, "add", "-A")
		inGit(t, checkout, "commit", "-qm", "feat: "+strings.TrimSpace(text))
		if err := (repo.Worktree{Dir: checkout, Branch: "change/x"}).Push(ctx, r.CloneURL(), c.Token); err != nil {
			t.Fatal(err)
		}
		return inGit(t, checkout, "rev-parse", "HEAD")
	}
	inGit(t, checkout, "checkout", "-qb", "change/x")
	first := push("two\n")
	if sha, err := c.BranchHead(ctx, r, "change/x"); sha != first || err != nil {
		t.Fatalf("the branch is at %q, %v", sha, err)
	}
	in := github.PR{Title: "Add b", Head: "change/x", Base: "main", Body: "Why.", Draft: true}
	pr, err := c.OpenPR(ctx, r, in)
	if err != nil || !strings.HasPrefix(pr.URL, config.GitHubNow().Web+"/acme/api/pull/") {
		t.Fatalf("OpenPR = %+v, %v", pr, err)
	}
	if again, err := c.OpenPR(ctx, r, in); again != pr || err != nil {
		t.Errorf("opened again, it is %+v, %v", again, err)
	}

	head := push("three\n")
	pulls, err := c.Pulls(ctx, r, time.Time{}, 10)
	if err != nil || len(pulls) != 1 || pulls[0].HeadSHA != head || !pulls[0].Draft || pulls[0].State != "open" {
		t.Fatalf("after a push, Pulls = %+v, %v", pulls, err)
	}
	inGit(t, checkout, "-c", "http.extraHeader=Authorization: Basic "+base64.StdEncoding.EncodeToString([]byte("x-access-token:"+c.Token)),
		"fetch", "-q", r.CloneURL(), "refs/pull/"+strconv.Itoa(pr.Number)+"/head:refs/heads/pulled")
	if got := inGit(t, checkout, "rev-parse", "pulled"); got != head {
		t.Errorf("refs/pull has %s, not its head %s", got, head)
	}
	if files, err := c.Files(ctx, r, pr.Number); err != nil || len(files) != 1 || files[0].Path != "b.txt" || files[0].Additions != 1 {
		t.Errorf("Files = %+v, %v", files, err)
	}
	if commits, err := c.PullCommits(ctx, r, pr.Number); err != nil || len(commits) != 2 || commits[1].SHA != head {
		t.Errorf("PullCommits = %+v, %v", commits, err)
	}

	does("check", `{"repo":"acme/api","number":`+strconv.Itoa(pr.Number)+`,"name":"tests","conclusion":"failure","summary":"b.txt is wrong"}`)
	checks, err := c.AllChecks(ctx, r, head)
	if err != nil || len(checks) != 1 || !checks[0].Failed() {
		t.Fatalf("AllChecks = %+v, %v", checks, err)
	}
	if notes, err := c.Annotations(ctx, r, checks[0].ID); err != nil || len(notes) != 1 || notes[0].Message != "b.txt is wrong" {
		t.Errorf("Annotations = %+v, %v", notes, err)
	}
	does("check", `{"repo":"acme/api","number":`+strconv.Itoa(pr.Number)+`,"name":"tests","conclusion":"success"}`)
	if checks, err := c.AllChecks(ctx, r, head); err != nil || len(checks) != 1 || checks[0].Conclusion != "success" {
		t.Errorf("run again, AllChecks = %+v, %v", checks, err)
	}
	if err := c.ReviewPull(ctx, r, pr.Number, "APPROVE", "Good."); err != nil {
		t.Error(err)
	}
	if reviews, err := c.Reviews(ctx, r, pr.Number); err != nil || len(reviews) != 1 || reviews[0].State != "APPROVED" {
		t.Errorf("Reviews = %+v, %v", reviews, err)
	}

	if err := c.Merge(ctx, r, pr.Number, "squash", head); err == nil {
		t.Error("a draft was merged")
	}
	if err := c.Ready(ctx, r, pr.Number); err != nil {
		t.Fatal(err)
	}
	st, err := c.PullState(ctx, r, pr.Number)
	if err != nil {
		t.Fatal(err)
	}
	if needs, err := c.ReviewDecision(ctx, st.NodeID); err != nil || needs != "" {
		t.Errorf("ReviewDecision = %q, %v", needs, err)
	}
	if err := c.Draft(ctx, r, pr.Number, st.NodeID); err != nil {
		t.Fatal(err)
	}
	if st, err := c.PullState(ctx, r, pr.Number); err != nil || !st.Draft {
		t.Errorf("made a draft again = %+v, %v", st, err)
	}
	if err := c.Ready(ctx, r, pr.Number); err != nil {
		t.Fatal(err)
	}
	if err := c.Merge(ctx, r, pr.Number, "squash", first); err == nil {
		t.Error("merged at a commit that is no longer its head")
	}
	if st, err := c.PullState(ctx, r, pr.Number); err != nil || st.Draft || st.Mergeable == nil || !*st.Mergeable || st.MergeableState != "clean" {
		t.Errorf("PullState = %+v, %v", st, err)
	}
	if err := c.Merge(ctx, r, pr.Number, "squash", head); err != nil {
		t.Fatal(err)
	}
	pulls, err = c.Pulls(ctx, r, time.Time{}, 10)
	tip, terr := c.BranchHead(ctx, r, "main")
	if err != nil || terr != nil || len(pulls) != 1 || pulls[0].Merged == nil || pulls[0].MergeCommit != tip {
		t.Errorf("merged, Pulls = %+v, %v; main is at %s, %v", pulls, err, tip, terr)
	}
	clone, err := repo.Sync(ctx, r.CloneURL(), filepath.Join(t.TempDir(), "clone"), c.Token)
	if err != nil {
		t.Fatal(err)
	}
	if got := inGit(t, clone.Dir, "show", "origin/main:b.txt"); got != "three" {
		t.Errorf("main has b.txt with %q", got)
	}
}

func TestTheLocalGitHubRunsActionsAgain(t *testing.T) {
	_, c, does := localGitHub(t)
	r := github.Repo{Owner: "acme", Name: "api"}
	ctx := context.Background()
	does("run", `{"repo":"acme/api","branch":"main","name":"ci","conclusion":"failure","log":"boom"}`)
	runs, err := c.Runs(ctx, r, "main")
	if err != nil || len(runs) != 1 || runs[0].Conclusion != "failure" || runs[0].Attempt != 1 {
		t.Fatalf("Runs = %+v, %v", runs, err)
	}
	if err := c.RerunFailed(ctx, r, runs[0].ID); err != nil {
		t.Fatal(err)
	}
	if run, err := c.Run(ctx, r, runs[0].ID); err != nil || run.Status != "queued" || run.Attempt != 2 {
		t.Errorf("run again, Run = %+v, %v", run, err)
	}
	does("run", `{"repo":"acme/api","branch":"main","name":"ci","conclusion":"success"}`)
	if run, err := c.Run(ctx, r, runs[0].ID); err != nil || !run.Green() || run.Attempt != 2 {
		t.Errorf("once it passes, Run = %+v, %v", run, err)
	}
}
