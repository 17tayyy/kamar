package watch

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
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

func commit(t *testing.T, dir, file string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(file+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "add "+file)
	return git(t, dir, "rev-parse", "HEAD")
}

// world is a repository as GitHub keeps it: v1.0.0, then #6 merged and released as v1.1.0, and #7 and #8 open.
type world struct {
	src          string
	base         string
	merge6       string
	head6        string
	head7, head8 string
	store        *store.Store
	db           string
	watcher      *Watcher
	prompts      string
	taskID       string
	// branch7 is the head of #7: kamar/<task> unless a test names it otherwise.
	branch7 string
	public  bool
	// closed7 says #7, the task's, is merged, by merge7 when a test merged it in the repository, else at its head.
	closed7 bool
	merge7  string
	// extra answers what the world does not, when it says it did.
	extra func(http.ResponseWriter, *http.Request) bool
	// updated is when GitHub says #8 last moved: an hour before the world was made unless a test moves it.
	updated time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{src: t.TempDir()}
	git(t, w.src, "init", "--quiet", "--initial-branch=main")
	w.base = commit(t, w.src, "README.md")
	git(t, w.src, "tag", "v1.0.0")
	git(t, w.src, "switch", "--quiet", "-c", "six")
	w.head6 = commit(t, w.src, "six.go")
	git(t, w.src, "switch", "--quiet", "main")
	git(t, w.src, "merge", "--quiet", "--no-ff", "-m", "Merge pull request #6", "six")
	w.merge6 = git(t, w.src, "rev-parse", "HEAD")
	git(t, w.src, "tag", "v1.1.0")
	for n, file := range map[int]string{7: "retry.go", 8: "pager.go"} {
		git(t, w.src, "switch", "--quiet", "-c", fmt.Sprint("b", n), w.merge6)
		head := commit(t, w.src, file)
		git(t, w.src, "update-ref", fmt.Sprintf("refs/pull/%d/head", n), head)
		if n == 7 {
			w.head7 = head
		} else {
			w.head8 = head
		}
	}
	git(t, w.src, "update-ref", "refs/pull/6/head", w.head6)
	git(t, w.src, "switch", "--quiet", "main")

	var err error
	w.db = filepath.Join(t.TempDir(), "kamar.db")
	if w.store, err = store.Open(w.db); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.store.Close() })
	task, _ := w.store.Add(store.Task{Source: w.src, Text: "Retry the webhooks", Issue: "ENG-1"})
	w.taskID = task.ID
	w.branch7 = "kamar/" + task.ID

	made := time.Now().UTC().Truncate(time.Second)
	now := made.Format(time.RFC3339)
	w.updated = made.Add(-time.Hour)
	pull := func(n int, state, head, sha, merged, mergeCommit string) string {
		updated := now
		if n == 8 {
			updated = w.updated.UTC().Format(time.RFC3339)
		}
		return fmt.Sprintf(`{"number":%d,"title":"Pull %d","body":"Body of %d","user":{"login":"bob"},"state":%q,"draft":false,`+
			`"head":{"ref":%q,"sha":%q},"base":{"ref":"main","sha":%q},"html_url":"u","merge_commit_sha":%s,`+
			`"created_at":%q,"updated_at":%q,"merged_at":%s}`, n, n, n, state, head, sha, w.base, mergeCommit, now, updated, merged)
	}
	api := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if w.extra != nil && w.extra(rw, r) {
			return
		}
		switch {
		case r.URL.Path == "/repos/acme/api":
			fmt.Fprintf(rw, `{"private":%v,"visibility":%q}`, !w.public, map[bool]string{true: "public", false: "private"}[w.public])
		case strings.HasSuffix(r.URL.Path, "/pulls"):
			// As GitHub does, the most recently updated first: kamar stops reading at the first older than it asked for.
			listed := []string{
				func() string {
					if w.closed7 {
						return pull(7, "closed", w.branch7, w.head7, fmt.Sprintf("%q", now), fmt.Sprintf("%q", cmp.Or(w.merge7, w.head7)))
					}
					return pull(7, "open", w.branch7, w.head7, "null", "null")
				}(),
				pull(6, "closed", "six", w.head6, fmt.Sprintf("%q", now), fmt.Sprintf("%q", w.merge6)),
			}
			if eight := pull(8, "open", "b8", w.head8, "null", "null"); w.updated.Truncate(time.Second).Before(made) {
				listed = append(listed, eight)
			} else {
				listed = append([]string{eight}, listed...)
			}
			rw.Write([]byte("[" + strings.Join(listed, ",") + "]"))
		case strings.HasSuffix(r.URL.Path, "/pulls/7/files"):
			rw.Write([]byte(`[{"filename":"retry.go","status":"added"},{"filename":"webhooks.go","status":"modified"}]`))
		case strings.HasSuffix(r.URL.Path, "/pulls/8/files"):
			rw.Write([]byte(`[{"filename":"webhooks.go","status":"modified"}]`))
		case r.Method == http.MethodGet && (r.URL.Path == "/repos/acme/api/pulls/7" || r.URL.Path == "/repos/acme/api/pulls/8"):
			head := map[bool]string{true: w.head7, false: w.head8}[strings.HasSuffix(r.URL.Path, "/7")]
			fmt.Fprintf(rw, `{"state":"open","draft":false,"merged":false,"mergeable":true,"mergeable_state":"clean","head":{"sha":%q},"base":{"ref":"main","sha":%q}}`, head, w.merge6)
		default:
			rw.Write([]byte(`[{"filename":"six.go","status":"added"}]`))
		}
	}))
	t.Cleanup(api.Close)

	w.prompts = t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
P="` + w.prompts + `/$(git rev-parse --short HEAD)"
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > "$P" ;; *) cat > "$P" ;; esac
if [ -f "` + w.prompts + `/fail" ]; then
  echo '{"type":"result","subtype":"error_max_turns","is_error":true,"result":"","session_id":"b"}'
  exit 0
fi
echo '{"type":"result","subtype":"success","is_error":false,"result":"x","session_id":"b","num_turns":2,"structured_output":{"summary":"It does a thing.","why":"Because.","changes":[],"decisions":[],"risks":[],"check":[],"beyond":"","mixed":""}}'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	w.watcher = &Watcher{
		Store:   w.store,
		Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin}},
		Config:  config.Fixed(config.Config{Repos: []config.Repo{{Source: w.src}}}),
		GitHub: func(context.Context, string) (github.Repo, github.Client, error) {
			return github.Repo{Owner: "acme", Name: "api"}, github.Client{Token: "tok", API: api.URL}, nil
		},
		fetch: func(github.Repo) string { return w.src },
	}
	return w
}

func TestSyncFollowsEveryPullRequestAndRelease(t *testing.T) {
	w := newWorld(t)
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	pulls, _ := w.store.Pulls("acme/api", false, 10)
	if len(pulls) != 3 {
		t.Fatalf("pulls = %+v", pulls)
	}
	seven, _ := w.store.GetPull("acme/api", 7)
	if seven.TaskID != w.taskID || len(seven.Files) != 2 || !seven.Stale() {
		t.Errorf("#7 = %+v", seven)
	}
	if eight, _ := w.store.GetPull("acme/api", 8); eight.TaskID != "" {
		t.Errorf("#8 is a task's: %+v", eight)
	}
	rels, _ := w.store.Releases("acme/api", 10)
	if len(rels) != 2 || rels[0].Name != "v1.1.0" || !slices.Equal(rels[0].Pulls, []int{6}) || len(rels[1].Pulls) != 0 {
		t.Errorf("releases = %+v", rels)
	}
	if got := Overlaps(pulls); !slices.Equal(got["acme/api#7"], []int{8}) || !slices.Equal(got["acme/api#8"], []int{7}) || got["acme/api#6"] != nil {
		t.Errorf("overlaps = %v", got)
	}
	if synced, _ := w.store.Synced("acme/api"); synced.IsZero() {
		t.Error("the repository was not marked synced")
	}
}

func TestSyncFindsTheTaskOfABranchNamedAfterItsLinearIssue(t *testing.T) {
	w := newWorld(t)
	w.branch7 = factory.BranchOf(w.taskID, "ENG-1")
	if w.branch7 != "kamar/"+w.taskID+"-eng-1" {
		t.Fatalf("branch = %q", w.branch7)
	}
	var closed []string
	w.watcher.Closed = func(_ context.Context, task string) { closed = append(closed, task) }
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if seven, _ := w.store.GetPull("acme/api", 7); seven.TaskID != w.taskID {
		t.Errorf("#7 = %+v", seven)
	}
	w.closed7 = true
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(closed, []string{w.taskID}) {
		t.Errorf("closed = %v", closed)
	}
}

func TestSyncFindsTheTaskOfABranchOnAPublicRepository(t *testing.T) {
	w := newWorld(t)
	w.public = true
	w.branch7 = factory.PublicBranchOf(w.taskID, "ENG-1")
	if _, err := w.store.Add(store.Task{Source: w.src, Text: "Another task"}); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Finish(w.taskID, store.Done, []byte(`{"Worktree":{"Dir":"/w","Branch":"`+w.branch7+`"},"Public":true}`), ""); err != nil {
		t.Fatal(err)
	}
	var closed []string
	w.watcher.Closed = func(_ context.Context, task string) { closed = append(closed, task) }
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if seven, _ := w.store.GetPull("acme/api", 7); seven.TaskID != w.taskID {
		t.Errorf("#7 = %+v", seven)
	}
	if eight, _ := w.store.GetPull("acme/api", 8); eight.TaskID != "" {
		t.Errorf("#8 = %+v", eight)
	}
	w.closed7 = true
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(closed, []string{w.taskID}) {
		t.Errorf("closed = %v", closed)
	}
}

func TestBriefNextBriefsWhatNeedsIt(t *testing.T) {
	w := newWorld(t)
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if wanting, _ := w.watcher.Wanting(); len(wanting) != 3 {
		t.Fatalf("wanting = %d", len(wanting))
	}
	n, err := w.watcher.BriefNext(context.Background(), 10)
	if err != nil || n != 3 {
		t.Fatalf("BriefNext = %d, %v", n, err)
	}
	seven, _ := w.store.GetPull("acme/api", 7)
	if seven.Stale() || !strings.Contains(string(seven.Brief), `"summary":"It does a thing."`) || seven.BriefSHA != w.head7 {
		t.Errorf("#7 = %+v", seven)
	}
	prompt, err := os.ReadFile(filepath.Join(w.prompts, w.head7[:7]))
	if err != nil || !strings.Contains(string(prompt), "kamar made it as task "+w.taskID+", for the Linear issue ENG-1") || !strings.Contains(string(prompt), "Retry the webhooks") {
		t.Errorf("the brief of #7 was asked as:\n%s", prompt)
	}
	if wanting, _ := w.watcher.Wanting(); len(wanting) != 0 {
		t.Errorf("still wanting a brief: %+v", wanting)
	}

	first := w.head7
	git(t, w.src, "switch", "--quiet", "b7")
	w.head7 = commit(t, w.src, "retry_test.go")
	git(t, w.src, "update-ref", "refs/pull/7/head", w.head7)
	git(t, w.src, "switch", "--quiet", "main")
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n, err := w.watcher.BriefNext(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("briefing #7 again = %d, %v", n, err)
	}
	prompt, _ = os.ReadFile(filepath.Join(w.prompts, w.head7[:7]))
	if !strings.Contains(string(prompt), "You briefed this pull request before, at "+first) || !strings.Contains(string(prompt), "git diff "+first+"..HEAD") {
		t.Errorf("the second brief of #7 was asked as:\n%s", prompt)
	}
	seven, _ = w.store.GetPull("acme/api", 7)
	if !strings.Contains(string(seven.Brief), `"before":"`+first+`"`) {
		t.Errorf("the second brief of #7 does not say what it followed: %s", seven.Brief)
	}

	os.WriteFile(filepath.Join(w.prompts, "fail"), nil, 0o644)
	git(t, w.src, "switch", "--quiet", "b7")
	second := w.head7
	w.head7 = commit(t, w.src, "retry_more.go")
	git(t, w.src, "update-ref", "refs/pull/7/head", w.head7)
	git(t, w.src, "switch", "--quiet", "main")
	w.watcher.Sync(context.Background())
	if n, err := w.watcher.BriefNext(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("a failing brief of #7 = %d, %v", n, err)
	}
	seven, _ = w.store.GetPull("acme/api", 7)
	if seven.BriefSHA != w.head7 || !strings.Contains(string(seven.Brief), `"summary":"It does a thing."`) ||
		!strings.Contains(string(seven.Brief), `"sha":"`+second+`"`) || !strings.Contains(string(seven.Brief), `"error":"the briefer stopped`) {
		t.Errorf("after a failing brief, #7 keeps %s at %s", seven.Brief, seven.BriefSHA)
	}
}

func TestAPublicRepositoryIsBriefedOnlyWhenAsked(t *testing.T) {
	w := newWorld(t)
	w.public = true
	ctx := context.Background()
	if err := w.watcher.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if seen, _ := w.store.Visibilities(); seen["acme/api"] != "public" {
		t.Fatalf("visibilities = %v", seen)
	}
	if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != 0 {
		t.Fatalf("a public repository was briefed on its own: %d, %v", n, err)
	}
	if err := w.store.AskBrief("acme/api", 7); err != nil {
		t.Fatal(err)
	}
	if n, err := w.watcher.BriefNext(ctx, 10); err != nil || n != 1 {
		t.Fatalf("briefing what was asked = %d, %v", n, err)
	}
	if seven, _ := w.store.GetPull("acme/api", 7); seven.Stale() || seven.Asked != w.head7 {
		t.Errorf("#7 after asking = %+v", seven)
	}

	git(t, w.src, "switch", "--quiet", "b7")
	w.head7 = commit(t, w.src, "more.go")
	git(t, w.src, "update-ref", "refs/pull/7/head", w.head7)
	git(t, w.src, "switch", "--quiet", "main")
	w.watcher.Sync(ctx)
	if n, _ := w.watcher.BriefNext(ctx, 10); n != 0 {
		t.Errorf("new commits on a public pull request were briefed without being asked: %d", n)
	}

	w.watcher.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: w.src, Briefs: config.BriefsAuto}}})
	if n, _ := w.watcher.BriefNext(ctx, 10); n != 3 {
		t.Errorf("with briefs: auto, briefed %d", n)
	}
}

func TestKamarWritesTheNotesOfNewReleasesItself(t *testing.T) {
	w := newWorld(t)
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n, err := w.watcher.NotesNext(context.Background(), 5); err != nil || n != 1 {
		t.Fatalf("before the pull requests were briefed, only the release without any gets notes: %d, %v", n, err)
	}
	first, _ := w.store.GetRelease("acme/api", "v1.0.0")
	if len(first.Notes) == 0 {
		t.Error("the release without pull requests got no notes from its commits")
	}
	if v11, _ := w.store.GetRelease("acme/api", "v1.1.0"); len(v11.Notes) != 0 {
		t.Error("a release got notes before its pull requests were briefed")
	}
	if _, err := w.watcher.BriefNext(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	n, err := w.watcher.NotesNext(context.Background(), 5)
	if err != nil || n != 1 {
		t.Fatalf("NotesNext = %d, %v", n, err)
	}
	rel, err := w.store.GetRelease("acme/api", "v1.1.0")
	if err != nil || !strings.Contains(string(rel.Notes), `"written"`) {
		t.Errorf("v1.1.0 = %+v, %v", rel, err)
	}
	if n, _ := w.watcher.NotesNext(context.Background(), 5); n != 0 {
		t.Errorf("notes were written twice: %d", n)
	}
}

func TestAMergedPullRequestOfATaskIsHeardOfOnce(t *testing.T) {
	w := newWorld(t)
	var heard []string
	w.watcher.Closed = func(_ context.Context, task string) { heard = append(heard, task) }
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(heard) != 0 {
		t.Fatalf("an open pull request was heard of as closed: %v", heard)
	}
	w.closed7 = true
	w.watcher.Sync(context.Background())
	w.watcher.Sync(context.Background())
	if len(heard) != 1 || heard[0] != w.taskID {
		t.Errorf("heard %v", heard)
	}
}

func TestKamarFollowsItsPullRequestsAfterOpeningThem(t *testing.T) {
	w := newWorld(t)
	var merged []string
	w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
		switch {
		case strings.HasSuffix(r.URL.Path, "/commits/"+w.head7+"/check-runs"):
			rw.Write([]byte(`{"check_runs":[{"id":41,"name":"test","status":"completed","conclusion":"failure","html_url":"https://ci/41","output":{"title":"2 tests failed","summary":"TestRetry failed"}}]}`))
		case strings.HasSuffix(r.URL.Path, "/check-runs/41/annotations"):
			rw.Write([]byte(`[{"path":"retry.go","start_line":12,"annotation_level":"failure","message":"want 3 tries, got 1"}]`))
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			rw.Write([]byte(`{"check_runs":[{"id":1,"name":"test","status":"completed","conclusion":"success"}]}`))
		case strings.HasSuffix(r.URL.Path, "/status"):
			rw.Write([]byte(`{"statuses":[]}`))
		case r.URL.Path == "/repos/acme/api/pulls/8" && r.Method == http.MethodGet:
			rw.Write([]byte(`{"state":"open","draft":false,"merged":false,"mergeable":true,"mergeable_state":"clean","head":{"sha":"` + w.head8 + `"}}`))
		case r.URL.Path == "/repos/acme/api/pulls/8/merge" && r.Method == http.MethodPut:
			var in map[string]string
			json.NewDecoder(r.Body).Decode(&in)
			merged = append(merged, in["merge_method"])
			rw.Write([]byte(`{"merged":true}`))
		default:
			return false
		}
		return true
	}
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.store.Start(w.taskID)
	w.store.Finish(w.taskID, store.Done, []byte(`{"Worktree":{"Dir":"/w"},"Rounds":[{"Agent":{"SessionID":"s"}}]}`), "")
	w.store.SetFlag(AutoMerge("acme/api", 8), "rebase")

	if err := w.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _ := w.store.Get(w.taskID)
	if task.State != store.Queued || !strings.Contains(task.Reply, "test (failure) https://ci/41") || !strings.Contains(task.Reply, "retry.go:12 [failure] want 3 tries, got 1") {
		t.Errorf("the task does not go on with its failing CI: %s %q", task.State, task.Reply)
	}
	if len(merged) != 1 || merged[0] != "rebase" {
		t.Errorf("#8 was merged %v", merged)
	}
	if m, _, _ := w.store.Flag(AutoMerge("acme/api", 8)); m != "" {
		t.Errorf("#8 still waits to be merged: %q", m)
	}

	w.store.Start(w.taskID)
	w.store.Finish(w.taskID, store.Done, []byte(`{"Worktree":{"Dir":"/w"},"Rounds":[{"Agent":{"SessionID":"s"}}]}`), "")
	w.watcher.Follow(context.Background())
	if task, _ := w.store.Get(w.taskID); task.State != store.Done {
		t.Errorf("the task goes on again for the same commit: %s", task.State)
	}
}

const notStartedNote = "The job was not started because recent account payments have failed or your spending limit needs to be increased. Please check the 'Billing & plans' section in your settings"

// ciWorld is a world whose #7, the task's done pull request, has these check runs on its head, each with its
// annotations by id; what Follow says is kept in said, and how many times it read annotations in asked.
func ciWorld(t *testing.T, runs string, notes map[int]string) (*world, *[]string, *int) {
	t.Helper()
	w := newWorld(t)
	asked := new(int)
	w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
		switch {
		case strings.HasSuffix(r.URL.Path, "/commits/"+w.head7+"/check-runs"):
			rw.Write([]byte(`{"check_runs":[` + runs + `]}`))
		case strings.HasSuffix(r.URL.Path, "/annotations"):
			*asked++
			var id int
			fmt.Sscanf(r.URL.Path[strings.Index(r.URL.Path, "/check-runs/")+len("/check-runs/"):], "%d", &id)
			rw.Write([]byte(cmp.Or(notes[id], "[]")))
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			rw.Write([]byte(`{"check_runs":[{"id":1,"name":"test","status":"completed","conclusion":"success"}]}`))
		case strings.HasSuffix(r.URL.Path, "/status"):
			rw.Write([]byte(`{"statuses":[]}`))
		default:
			return false
		}
		return true
	}
	said := &[]string{}
	w.watcher.Say = func(s string) { *said = append(*said, s) }
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.store.Start(w.taskID)
	w.store.Finish(w.taskID, store.Done, []byte(`{"Worktree":{"Dir":"/w"},"Rounds":[{"Agent":{"SessionID":"s"}}]}`), "")
	return w, said, asked
}

func notStartedRun(id int, name string) string {
	return fmt.Sprintf(`{"id":%d,"name":%q,"status":"completed","conclusion":"failure","html_url":"https://ci/%d","output":{"title":"","summary":""}}`, id, name, id)
}

func notStartedNotes(ids ...int) map[int]string {
	notes := map[int]string{}
	for _, id := range ids {
		notes[id] = fmt.Sprintf(`[{"path":".github","start_line":1,"annotation_level":"failure","message":%q}]`, notStartedNote)
	}
	return notes
}

func TestACIThatCouldNotRunForBillingDoesNotHaveTheTaskGoOn(t *testing.T) {
	w, said, asked := ciWorld(t, notStartedRun(51, "test")+","+notStartedRun(52, "lint")+
		`,{"id":53,"name":"web","status":"completed","conclusion":"failure","html_url":"https://ci/53","output":{"title":"No minutes","summary":"You've used all of your included GitHub Actions minutes for this month."}}`,
		notStartedNotes(51, 52))
	for range 3 {
		if err := w.watcher.Follow(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if *asked != 3 {
		t.Errorf("kamar read the annotations of the same failed checks again: %d reads for 3 checks", *asked)
	}
	task, _ := w.store.Get(w.taskID)
	if task.State != store.Done || task.Reply != "" {
		t.Errorf("the task goes on with a CI that could not run: %s %q", task.State, task.Reply)
	}
	if tries, _, _ := w.store.Flag("cifix:" + w.taskID); tries != "" {
		t.Errorf("a CI that could not run spends a try: %q", tries)
	}
	if len(*said) != 1 || !strings.Contains((*said)[0], "could not run on #7") || !strings.Contains((*said)[0], "spending limit") {
		t.Errorf("kamar said %q, not once that the CI could not run and why", *said)
	}
	t.Logf("kamar said: %q", *said)
}

func TestAFailingCIStillHasTheTaskGoOn(t *testing.T) {
	w, said, _ := ciWorld(t,
		`{"id":41,"name":"test","status":"completed","conclusion":"failure","html_url":"https://ci/41","output":{"title":"2 tests failed","summary":"TestRetry failed"}}`,
		map[int]string{41: `[{"path":"retry.go","start_line":12,"annotation_level":"failure","message":"want 3 tries, got 1"}]`})
	if err := w.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _ := w.store.Get(w.taskID)
	if task.State != store.Queued || !strings.Contains(task.Reply, "test (failure) https://ci/41") || !strings.Contains(task.Reply, "retry.go:12 [failure] want 3 tries, got 1") {
		t.Errorf("the task does not go on with its failing CI: %s %q", task.State, task.Reply)
	}
	if !reason.Tells(task.Reply, reason.CIFailed) {
		t.Errorf("what it is told is not read as its CI's: %q", task.Reply)
	}
	if tries, _, _ := w.store.Flag("cifix:" + w.taskID); tries != "1 "+w.head7 {
		t.Errorf("the try is not counted: %q", tries)
	}
	if len(*said) != 1 || !strings.Contains((*said)[0], "goes on to fix it (1 of 2)") {
		t.Errorf("kamar said %q", *said)
	}
	t.Logf("kamar said: %q\nthe task's reply:\n%s", *said, task.Reply)
}

func TestAJobThatRanAndSpeaksOfLimitsStillHasTheTaskGoOn(t *testing.T) {
	w, said, _ := ciWorld(t,
		`{"id":41,"name":"test","status":"completed","conclusion":"failure","html_url":"https://ci/41","output":{"title":"1 test failed","summary":"TestBudget: the spending limit was not enforced"}}`,
		map[int]string{41: `[{"path":"budget_test.go","start_line":9,"annotation_level":"failure","message":"worker ran out of memory after 5 minutes"}]`})
	if err := w.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _ := w.store.Get(w.taskID)
	if task.State != store.Queued || !strings.Contains(task.Reply, "ran out of memory after 5 minutes") {
		t.Errorf("a job that ran is taken for one GitHub did not start: %s %q %q", task.State, task.Reply, *said)
	}
}

func TestATaskGoesOnOnlyWithTheFailuresOfACIThatRan(t *testing.T) {
	notes := notStartedNotes(51)
	notes[41] = `[{"path":"retry.go","start_line":12,"annotation_level":"failure","message":"want 3 tries, got 1"}]`
	w, said, _ := ciWorld(t, notStartedRun(51, "deploy-preview")+
		`,{"id":41,"name":"test","status":"completed","conclusion":"failure","html_url":"https://ci/41","output":{"title":"2 tests failed","summary":"TestRetry failed"}}`, notes)
	if err := w.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	task, _ := w.store.Get(w.taskID)
	if task.State != store.Queued || !strings.Contains(task.Reply, "test (failure) https://ci/41") || !strings.Contains(task.Reply, "want 3 tries, got 1") {
		t.Errorf("the task does not go on with the failure that ran: %s %q", task.State, task.Reply)
	}
	if strings.Contains(task.Reply, "deploy-preview") || strings.Contains(task.Reply, "spending limit") {
		t.Errorf("the task is told of a job that never started: %q", task.Reply)
	}
	if len(*said) != 1 || !strings.Contains((*said)[0], "goes on to fix it (1 of 2)") {
		t.Errorf("kamar said %q", *said)
	}
	t.Logf("kamar said: %q\nthe task's reply:\n%s", *said, task.Reply)
}

func TestAPullRequestOpenedBeforeItsRepositoryWasPublicIsRewrittenOnce(t *testing.T) {
	for _, public := range []bool{true, false} {
		w := newWorld(t)
		w.public = public
		// Marking the private repository public in kamar.yaml does not rewrite what kamar already wrote there.
		w.watcher.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: w.src, Public: true}}})
		report := `{"ID":"` + w.taskID + `","Worktree":{"Dir":"/w","Branch":"kamar/` + w.taskID + `","Base":"origin/main"},` +
			`"Commits":["Retry the webhooks"],"Rounds":[{"Number":1,"Agent":{"Text":"Done for Bob."},` +
			`"Gates":[{"Gate":{"Name":"test","Command":"go test ./..."},"OK":true}]}]}`
		if err := w.store.Finish(w.taskID, store.Done, []byte(report), ""); err != nil {
			t.Fatal(err)
		}
		var edits []github.PR
		w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodPatch || r.URL.Path != "/repos/acme/api/pulls/7" {
				return false
			}
			var pr github.PR
			json.NewDecoder(r.Body).Decode(&pr)
			edits = append(edits, pr)
			rw.Write([]byte(`{}`))
			return true
		}
		for range 2 {
			if err := w.watcher.Sync(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		if !public {
			if len(edits) != 0 {
				t.Errorf("a private repository's pull request was edited: %+v", edits)
			}
			continue
		}
		if len(edits) != 1 {
			t.Fatalf("edits = %+v", edits)
		}
		if e := edits[0]; e.Title != "Retry the webhooks" || e.Body != "Retry the webhooks\n\n## Checks\n\n- test: passed\n" {
			t.Errorf("the pull request was rewritten as %+v", e)
		}
	}
}
