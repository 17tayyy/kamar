package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// undoWorld is a world where kamar merged #7, the task's, by itself: squashed onto main as merge7. GitHub opens the
// pull requests asked of it as #9 on, and keeps the branches pushed to the repository.
type undoWorld struct {
	*world
	opened []github.PR
	merges []string
	said   []string
}

func newUndoWorld(t *testing.T) *undoWorld {
	t.Helper()
	w := &undoWorld{world: newWorld(t)}
	git(t, w.src, "merge", "--quiet", "--squash", "b7")
	git(t, w.src, "commit", "--quiet", "-m", "Retry the webhooks (#7)")
	w.merge7 = git(t, w.src, "rev-parse", "HEAD")
	w.closed7 = true
	w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/api/pulls":
			var pr github.PR
			json.NewDecoder(r.Body).Decode(&pr)
			w.opened = append(w.opened, pr)
			n := 8 + len(w.opened)
			rw.WriteHeader(http.StatusCreated)
			fmt.Fprintf(rw, `{"number":%d,"html_url":"https://github.com/acme/api/pull/%d"}`, n, n)
		case strings.HasPrefix(r.URL.Path, "/repos/acme/api/git/ref/heads/"):
			branch := strings.TrimPrefix(r.URL.Path, "/repos/acme/api/git/ref/heads/")
			sha, err := gitOut(w.src, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
			if err != nil {
				http.NotFound(rw, r)
				return true
			}
			fmt.Fprintf(rw, `{"object":{"sha":%q}}`, sha)
		case strings.HasSuffix(r.URL.Path, "/merge") && r.Method == http.MethodPut:
			w.merges = append(w.merges, r.URL.Path)
			rw.Write([]byte(`{"merged":true}`))
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			rw.Write([]byte(`{"check_runs":[{"id":1,"name":"test","status":"completed","conclusion":"success"}]}`))
		case strings.HasSuffix(r.URL.Path, "/status"):
			rw.Write([]byte(`{"statuses":[]}`))
		default:
			return false
		}
		return true
	}
	w.watcher.Factory.Identity = repo.Identity{Name: "kamar", Email: "kamar@example.com"}
	w.watcher.Say = func(s string) { w.said = append(w.said, s) }
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := w.store.SetFlag(MergedAlone+w.taskID, "acme/api#7"); err != nil {
		t.Fatal(err)
	}
	return w
}

// gitOut is git's output in dir, or its error, for the fake GitHub, which has no test to fail.
func gitOut(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

func TestUndoingAPullRequestKamarMergedOpensOneWithTheInverseDiff(t *testing.T) {
	w := newUndoWorld(t)
	// Something else merged after it, which the revert keeps.
	later := commit(t, w.src, "later.go")

	opened, err := w.watcher.Revert(context.Background(), "acme/api", 7, "It broke the retries in production.")
	if err != nil {
		t.Fatal(err)
	}
	if opened.Number != 9 || len(w.opened) != 1 {
		t.Fatalf("opened %+v, GitHub got %+v", opened, w.opened)
	}
	pr := w.opened[0]
	if pr.Head != "revert-7" || pr.Base != "main" || pr.Draft {
		t.Errorf("the pull request goes from %q to %q, draft %v", pr.Head, pr.Base, pr.Draft)
	}
	if pr.Title != `Revert "Pull 7"` {
		t.Errorf("title %q", pr.Title)
	}
	for _, want := range []string{"#7", `"Pull 7"`, "It broke the retries in production.", "kamar task " + w.taskID} {
		if !strings.Contains(pr.Body, want) {
			t.Errorf("the body does not say %q:\n%s", want, pr.Body)
		}
	}

	// The branch is on GitHub, one commit over main, and it takes out exactly what #7 put in.
	head := git(t, w.src, "rev-parse", "revert-7")
	if parent := git(t, w.src, "rev-parse", "revert-7^"); parent != later {
		t.Errorf("the revert starts at %s, not at main's head %s", parent, later)
	}
	undo := git(t, w.src, "diff", "revert-7^", "revert-7")
	inverse := git(t, w.src, "diff", w.merge7, w.merge7+"^")
	if undo != inverse || undo == "" {
		t.Errorf("the revert's diff is not #7's, inverted:\n%s\nwant:\n%s", undo, inverse)
	}
	if out := git(t, w.src, "ls-tree", "--name-only", "revert-7"); strings.Contains(out, "retry.go") || !strings.Contains(out, "later.go") {
		t.Errorf("the revert's tree is %s", out)
	}
	t.Logf("git diff main revert-7:\n%s", git(t, w.src, "diff", "main", "revert-7"))

	// Kamar keeps which undoes which, shows the new one at once, and leaves nothing behind in its clone.
	if v, _, _ := w.store.Flag(RevertedBy("acme/api", 7)); v != "9" {
		t.Errorf("RevertedBy = %q", v)
	}
	if v, _, _ := w.store.Flag(RevertOf("acme/api", 9)); v != "7" {
		t.Errorf("RevertOf = %q", v)
	}
	p, err := w.store.GetPull("acme/api", 9)
	if err != nil || !p.Pull.Open() || p.Pull.HeadSHA != head || p.TaskID != "" {
		t.Errorf("the store has #9 as %+v, %v", p, err)
	}
	clone := repo.CloneDir(w.watcher.Factory.Data, w.src)
	if out := git(t, clone, "branch", "--list", "revert-*"); out != "" {
		t.Errorf("the clone keeps %q", out)
	}
	if out := git(t, clone, "worktree", "list"); strings.Count(out, "\n") != 0 {
		t.Errorf("the clone keeps worktrees:\n%s", out)
	}

	// Asking again gives the same pull request back.
	again, err := w.watcher.Revert(context.Background(), "acme/api", 7, "")
	if err != nil || again.Number != 9 || len(w.opened) != 1 {
		t.Errorf("asking again: %+v, %v, opened %d", again, err, len(w.opened))
	}
}

func TestAnUndoThatConflictsOpensNothingAndSaysWhichFiles(t *testing.T) {
	w := newUndoWorld(t)
	if err := os.WriteFile(filepath.Join(w.src, "retry.go"), []byte("retry.go, changed after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, w.src, "commit", "--quiet", "-am", "change the retries")

	_, err := w.watcher.Revert(context.Background(), "acme/api", 7, "")
	var conflict *RevertConflict
	if !errors.As(err, &conflict) {
		t.Fatalf("Revert = %v, want a conflict", err)
	}
	if !slices.Equal(conflict.Files, []string{"retry.go"}) {
		t.Errorf("the conflict is in %v", conflict.Files)
	}
	if !strings.Contains(err.Error(), "retry.go") || !strings.Contains(err.Error(), "opened nothing") {
		t.Errorf("it says %q", err)
	}
	t.Logf("Revert said: %v", err)
	if len(w.opened) != 0 {
		t.Errorf("it opened %+v", w.opened)
	}
	if out := git(t, w.src, "branch", "--list", "revert-*"); out != "" {
		t.Errorf("it pushed %q", out)
	}
	if v, _, _ := w.store.Flag(RevertedBy("acme/api", 7)); v != "" {
		t.Errorf("RevertedBy = %q", v)
	}
	clone := repo.CloneDir(w.watcher.Factory.Data, w.src)
	if out := git(t, clone, "status", "--porcelain"); out != "" {
		t.Errorf("the clone is left with %q", out)
	}
	if out := git(t, clone, "worktree", "list"); strings.Count(out, "\n") != 0 {
		t.Errorf("the clone keeps worktrees:\n%s", out)
	}
}

func TestOnlyWhatKamarMergedByItselfIsUndone(t *testing.T) {
	w := newUndoWorld(t)
	if err := w.store.SetFlag(MergedAlone+w.taskID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.watcher.Revert(context.Background(), "acme/api", 7, ""); !errors.Is(err, ErrNotAlone) {
		t.Errorf("undoing what the user merged: %v", err)
	}
	if _, err := w.watcher.Revert(context.Background(), "acme/api", 6, ""); !errors.Is(err, ErrNotAlone) {
		t.Errorf("undoing someone else's: %v", err)
	}
	if len(w.opened) != 0 {
		t.Errorf("it opened %+v", w.opened)
	}
}

func TestThePullRequestThatUndoesNeverMergesByItself(t *testing.T) {
	w := newUndoWorld(t)
	w.watcher.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: w.src, AutoMerge: config.AutoMergeSafe}}})
	if _, err := w.watcher.Revert(context.Background(), "acme/api", 7, ""); err != nil {
		t.Fatal(err)
	}
	// Even were it taken for a task's, with every condition met as far as kamar can tell, it waits for the user.
	p, err := w.store.GetPull("acme/api", 9)
	if err != nil {
		t.Fatal(err)
	}
	p.TaskID = w.taskID
	p.Files = []github.File{{Path: "retry.go", Status: "removed", Deletions: 1}}
	if err := w.store.SavePull(p); err != nil {
		t.Fatal(err)
	}
	sw := &safeWorld{world: w.world}
	sw.head7, sw.branch7 = p.Pull.HeadSHA, p.Pull.Head
	sw.finish(t, store.Done, func(*factory.Report) {})
	brief, _ := json.Marshal(factory.Brief{Summary: "Takes the retries out.", SHA: p.Pull.HeadSHA})
	if err := w.store.SetBrief("acme/api", 9, p.Pull.HeadSHA, brief); err != nil {
		t.Fatal(err)
	}
	extra := w.extra
	w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet && r.URL.Path == "/repos/acme/api/pulls/9" {
			fmt.Fprintf(rw, `{"state":"open","draft":false,"merged":false,"mergeable":true,"mergeable_state":"clean","head":{"sha":%q}}`, p.Pull.HeadSHA)
			return true
		}
		return extra(rw, r)
	}
	for range 2 {
		if err := w.watcher.Follow(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if method, _, _ := w.store.Flag(AutoMerge("acme/api", 9)); method != "" {
		t.Errorf("kamar marked it to merge by itself: %q", method)
	}
	if mark, _, _ := w.store.Flag(ByKamar("acme/api", 9)); mark != "" {
		t.Errorf("kamar put its mark on it: %q", mark)
	}
	if len(w.merges) != 0 {
		t.Errorf("kamar merged %v", w.merges)
	}
	if got, _ := w.store.GetPull("acme/api", 9); !got.Pull.Open() {
		t.Errorf("it is no longer open: %+v", got.Pull)
	}
}

func TestOnAPublicRepositoryTheUndoSaysNothingOfKamarOrTheTask(t *testing.T) {
	w := newUndoWorld(t)
	w.public = true
	w.watcher.Factory.Language = func() string { return "español" }
	w.watcher.Factory.Address = func() string { return "https://kamar.example.com" }
	if _, err := w.watcher.Revert(context.Background(), "acme/api", 7, "Rompe los reintentos."); err != nil {
		t.Fatal(err)
	}
	pr := w.opened[0]
	text := strings.ToLower(pr.Title + "\n" + pr.Head + "\n" + pr.Body)
	for _, leak := range []string{"kamar", strings.ToLower(w.taskID), "example.com"} {
		if strings.Contains(text, leak) {
			t.Errorf("the public pull request says %q:\n%s", leak, text)
		}
	}
	if !strings.Contains(pr.Body, "Reverts #7") || !strings.Contains(pr.Body, "Rompe los reintentos.") {
		t.Errorf("body:\n%s", pr.Body)
	}
	if log := git(t, w.src, "log", "-1", "--format=%an %ae%n%B", "revert-7"); strings.Contains(strings.ToLower(log), w.taskID) {
		t.Errorf("the commit names the task:\n%s", log)
	}
}

func TestOnAPrivateRepositoryMarkedPublicTheUndoSaysNothingOfKamarOrTheTask(t *testing.T) {
	w := newUndoWorld(t)
	w.watcher.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: w.src, Public: true}}})
	w.watcher.Factory.Language = func() string { return "español" }
	w.watcher.Factory.Address = func() string { return "https://kamar.example.com" }
	if _, err := w.watcher.Revert(context.Background(), "acme/api", 7, "Rompe los reintentos."); err != nil {
		t.Fatal(err)
	}
	pr := w.opened[0]
	text := strings.ToLower(pr.Title + "\n" + pr.Head + "\n" + pr.Body)
	for _, leak := range []string{"kamar", strings.ToLower(w.taskID), "example.com", "deshace"} {
		if strings.Contains(text, leak) {
			t.Errorf("the pull request of a repository marked public says %q:\n%s", leak, text)
		}
	}
	if !strings.Contains(pr.Body, "Reverts #7") || !strings.Contains(pr.Body, "Rompe los reintentos.") {
		t.Errorf("body:\n%s", pr.Body)
	}
	if log := git(t, w.src, "log", "-1", "--format=%an %ae%n%B", "revert-7"); strings.Contains(strings.ToLower(log), w.taskID) {
		t.Errorf("the commit names the task:\n%s", log)
	}
}

func TestOnAPrivateRepositoryTheUndoSpeaksTheUsersLanguageAndLinksTheTask(t *testing.T) {
	w := newUndoWorld(t)
	w.watcher.Factory.Language = func() string { return "español" }
	w.watcher.Factory.Address = func() string { return "https://kamar.example.com" }
	if _, err := w.watcher.Revert(context.Background(), "acme/api", 7, ""); err != nil {
		t.Fatal(err)
	}
	body := w.opened[0].Body
	for _, want := range []string{"Deshace #7, «Pull 7», que kamar mergeó solo.", "https://kamar.example.com/tasks/" + w.taskID} {
		if !strings.Contains(body, want) {
			t.Errorf("the body does not say %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "## Motivo") {
		t.Errorf("with no reason, it has one:\n%s", body)
	}
}

func TestAnUndoKamarCannotTakeToGitHubSaysWhy(t *testing.T) {
	w := newUndoWorld(t)
	w.watcher.GitHub = func(context.Context, string) (github.Repo, github.Client, error) {
		return github.Repo{Owner: "acme", Name: "api"}, github.Client{}, errors.New("connect GitHub in kamar's settings")
	}
	_, err := w.watcher.Revert(context.Background(), "acme/api", 7, "")
	if err == nil || !strings.Contains(err.Error(), "connect GitHub in kamar's settings") {
		t.Errorf("Revert = %v", err)
	}
	if _, err := w.watcher.Revert(context.Background(), "other/repo", 7, ""); err == nil {
		t.Error("undoing in a repository kamar does not follow")
	}
}

func TestOnceTheUndoIsClosedWithoutMergingItCanBeUndoneAgain(t *testing.T) {
	w := newUndoWorld(t)
	if _, err := w.watcher.Revert(context.Background(), "acme/api", 7, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := UndoneBy(w.store, "acme/api", 7); !ok {
		t.Fatal("#9 does not count as undoing #7")
	}
	p, _ := w.store.GetPull("acme/api", 9)
	p.Pull.State = "closed"
	if err := w.store.SavePull(p); err != nil {
		t.Fatal(err)
	}
	if _, ok := UndoneBy(w.store, "acme/api", 7); ok {
		t.Error("#9, closed without merging, still undoes #7")
	}
	git(t, w.src, "branch", "-D", "revert-7")
	again, err := w.watcher.Revert(context.Background(), "acme/api", 7, "")
	if err != nil || again.Number != 10 || len(w.opened) != 2 {
		t.Errorf("undoing again: %+v, %v, opened %d", again, err, len(w.opened))
	}
	if by, ok := UndoneBy(w.store, "acme/api", 7); !ok || by.Pull.Number != 10 {
		t.Errorf("UndoneBy = %d, %v", by.Pull.Number, ok)
	}
}
