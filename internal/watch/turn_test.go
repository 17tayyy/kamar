package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// lineWorld is a repository with pull requests of tasks that all change the same line of shared.go, so that merging one
// into main has the others conflict: GitHub says of each what git says of merging it now.
type lineWorld struct {
	src     string
	db      string
	store   *store.Store
	watcher *Watcher
	repo    config.Repo
	api     string
	tasks   map[int]string
	bases   map[int]string
	// unknown are the pull requests GitHub is still working out.
	unknown map[int]bool
	// drafts are the ones that are a draft, red those whose check failed at a commit, and did what GitHub was asked to do.
	drafts map[int]bool
	red    map[string]bool
	did    []string
	merged int
	said   []string
}

// newLineWorld opens pull requests by these numbers, each of a done task approved an hour after the one before, and
// then has someone else's #1 merge into main, which conflicts with all of them.
func newLineWorld(t *testing.T, numbers ...int) *lineWorld {
	t.Helper()
	w := &lineWorld{src: t.TempDir(), db: filepath.Join(t.TempDir(), "kamar.db"), tasks: map[int]string{}, bases: map[int]string{}, unknown: map[int]bool{},
		drafts: map[int]bool{}, red: map[string]bool{}}
	git(t, w.src, "init", "--quiet", "--initial-branch=main")
	w.write(t, "shared.go", "package api\n")
	git(t, w.src, "add", ".")
	git(t, w.src, "commit", "--quiet", "-m", "An API")
	git(t, w.src, "branch", "next")
	api := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var n int
		switch {
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			sha := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/repos/acme/api/commits/"), "/check-runs")
			fmt.Fprintf(rw, `{"check_runs":[{"id":1,"name":"test","status":"completed","conclusion":%q}]}`, map[bool]string{false: "success", true: "failure"}[w.red[sha]])
		case strings.HasSuffix(r.URL.Path, "/status"):
			rw.Write([]byte(`{"statuses":[]}`))
		case r.URL.Path == "/graphql":
			body, _ := io.ReadAll(r.Body)
			_, id, _ := strings.Cut(string(body), "PR_")
			fmt.Sscanf(id, "%d", &n)
			if draft := strings.Contains(string(body), "convertPullRequestToDraft"); draft || strings.Contains(string(body), "markPullRequestReadyForReview") {
				w.drafts[n] = draft
				w.did = append(w.did, fmt.Sprintf("%s %d", map[bool]string{false: "ready", true: "draft"}[draft], n))
			}
			rw.Write([]byte(`{"data":{}}`))
		case strings.HasSuffix(r.URL.Path, "/merge"):
			var in struct{ SHA string }
			json.NewDecoder(r.Body).Decode(&in)
			fmt.Sscanf(r.URL.Path, "/repos/acme/api/pulls/%d/merge", &n)
			w.did = append(w.did, fmt.Sprintf("merge %d at %s", n, in.SHA))
			rw.Write([]byte(`{"merged":true}`))
		default:
			if _, err := fmt.Sscanf(r.URL.Path, "/repos/acme/api/pulls/%d", &n); err != nil {
				http.NotFound(rw, r)
				return
			}
			p, err := w.store.GetPull("acme/api", n)
			if err != nil {
				http.NotFound(rw, r)
				return
			}
			mergeable, state := "true", "clean"
			if w.unknown[n] {
				mergeable, state = "null", "unknown"
			} else if w.conflicts(p) {
				mergeable, state = "false", "dirty"
			}
			if w.drafts[n] && state == "clean" {
				state = "draft"
			}
			fmt.Fprintf(rw, `{"node_id":"PR_%d","state":%q,"draft":%v,"merged":%v,"mergeable":%s,"mergeable_state":%q,"head":{"sha":%q},"base":{"ref":%q,"sha":%q}}`,
				n, p.Pull.State, w.drafts[n], p.Pull.Merged != nil, mergeable, state, p.Pull.HeadSHA, p.Pull.Base, w.rev(p.Pull.Base))
		}
	}))
	t.Cleanup(api.Close)
	w.api = api.URL
	w.repo = config.Repo{Source: w.src}
	w.start(t)
	for i, n := range numbers {
		w.open(t, n, "main", time.Date(2026, 12, 1, 10+i, 0, 0, 0, time.UTC))
	}
	w.mergeOther(t, 1)
	return w
}

// start has kamar start on what its store keeps.
func (w *lineWorld) start(t *testing.T) {
	t.Helper()
	if w.store != nil {
		w.store.Close()
	}
	st, err := store.Open(w.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	w.store = st
	w.watcher = &Watcher{
		Store:   st,
		Factory: factory.Factory{Data: filepath.Join(filepath.Dir(w.db), "data")},
		Config:  config.Fixed(config.Config{Repos: []config.Repo{w.repo}}),
		GitHub: func(context.Context, string) (github.Repo, github.Client, error) {
			return github.Repo{Owner: "acme", Name: "api"}, github.Client{Token: "tok", API: w.api}, nil
		},
		Say:   func(s string) { w.said = append(w.said, s) },
		fetch: func(github.Repo) string { return w.src },
	}
}

func (w *lineWorld) write(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(w.src, file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (w *lineWorld) rev(name string) string {
	out, _ := exec.Command("git", "-C", w.src, "rev-parse", name).Output()
	return strings.TrimSpace(string(out))
}

func (w *lineWorld) conflicts(p store.Pull) bool {
	return exec.Command("git", "-C", w.src, "merge-tree", "--write-tree", p.Pull.Base, p.Pull.HeadSHA).Run() != nil
}

// open opens pull request n of a task on a base, approved at a time.
func (w *lineWorld) open(t *testing.T, n int, base string, approved time.Time) {
	t.Helper()
	git(t, w.src, "switch", "--quiet", "-c", fmt.Sprint("b", n), base)
	w.write(t, "shared.go", fmt.Sprintf("package api\n\n// By #%d.\n", n))
	git(t, w.src, "commit", "--quiet", "-am", fmt.Sprintf("Change %d", n))
	task, err := w.store.Add(store.Task{Source: w.src, Text: fmt.Sprintf("Change %d", n), Gates: []gates.Gate{{Name: "vet", Command: "true"}}})
	if err != nil {
		t.Fatal(err)
	}
	w.tasks[n], w.bases[n] = task.ID, base
	w.store.SetPR(task.ID, n, fmt.Sprintf("https://github.com/acme/api/pull/%d", n))
	w.end(t, n, store.Done, approved)
	w.save(t, n)
}

// save has kamar keep pull request n as it is on GitHub now, open.
func (w *lineWorld) save(t *testing.T, n int) {
	t.Helper()
	head := w.rev(fmt.Sprint("b", n))
	git(t, w.src, "update-ref", fmt.Sprintf("refs/pull/%d/head", n), head)
	at := time.Now().UTC()
	if err := w.store.SavePull(store.Pull{Repo: "acme/api", TaskID: w.tasks[n], Files: []github.File{{Path: "shared.go", Status: "modified"}},
		Pull: github.Pull{Number: n, Title: fmt.Sprintf("Change %d", n), State: "open", Head: fmt.Sprint("b", n), HeadSHA: head, Base: w.bases[n],
			Draft: w.drafts[n], Created: at, Updated: at}}); err != nil {
		t.Fatal(err)
	}
}

// end has the run of the task of pull request n end so, with the reviewer's approval at a time when there is one.
func (w *lineWorld) end(t *testing.T, n int, state store.State, approved time.Time) {
	t.Helper()
	task, err := w.store.Get(w.tasks[n])
	if err != nil {
		t.Fatal(err)
	}
	w.store.Start(w.tasks[n])
	round := factory.Round{Number: 1, Told: task.Reply}
	if !approved.IsZero() {
		round.Review = &factory.Review{Summary: "Good.", At: approved}
	}
	w.finish(t, n, state, "", round)
}

// finish has the run of the task of pull request n end so with the rounds it has had, at the head of its branch.
func (w *lineWorld) finish(t *testing.T, n int, state store.State, failure string, rounds ...factory.Round) {
	t.Helper()
	rep := factory.Report{Rounds: rounds, Log: []repo.Made{{SHA: w.rev(fmt.Sprint("b", n))}}}
	rep.Worktree.Dir = "/w"
	data, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.store.Finish(w.tasks[n], state, data, failure); err != nil {
		t.Fatal(err)
	}
}

// catchUp has the agent of pull request n merge its base into it, as kamar told it, and kamar push it.
func (w *lineWorld) catchUp(t *testing.T, n int) {
	t.Helper()
	git(t, w.src, "switch", "--quiet", fmt.Sprint("b", n))
	git(t, w.src, "merge", "--quiet", "-X", "ours", "-m", "Merge "+w.bases[n], w.bases[n])
	w.end(t, n, store.Done, time.Now().UTC())
	w.save(t, n)
}

// close has pull request n merged into its base, or closed without merging.
func (w *lineWorld) close(t *testing.T, n int, merge bool) {
	t.Helper()
	p, err := w.store.GetPull("acme/api", n)
	if err != nil {
		t.Fatal(err)
	}
	p.Pull.State = "closed"
	if merge {
		git(t, w.src, "switch", "--quiet", p.Pull.Base)
		git(t, w.src, "merge", "--quiet", "--no-ff", "-m", fmt.Sprintf("Merge #%d", n), p.Pull.Head)
		w.merged++
		at := time.Now().UTC().Add(time.Duration(w.merged) * time.Minute)
		p.Pull.Merged, p.Pull.Updated = &at, at
	}
	if err := w.store.SavePull(p); err != nil {
		t.Fatal(err)
	}
}

// mergeOther has someone else's pull request n change the same line of main.
func (w *lineWorld) mergeOther(t *testing.T, n int) {
	t.Helper()
	git(t, w.src, "switch", "--quiet", "-c", fmt.Sprint("b", n), "main")
	w.write(t, "shared.go", fmt.Sprintf("package api\n\n// By someone else, in #%d.\n", n))
	git(t, w.src, "commit", "--quiet", "-am", fmt.Sprintf("Change %d", n))
	w.bases[n] = "main"
	w.save(t, n)
	w.close(t, n, true)
}

// look has kamar follow the pull requests once, and says which ones have their task go on.
func (w *lineWorld) look(t *testing.T) []int {
	t.Helper()
	if err := w.watcher.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.watcher.Wait()
	var going []int
	for n := range w.tasks {
		if s := w.state(t, n); s == store.Queued || s == store.Running {
			going = append(going, n)
		}
	}
	slices.Sort(going)
	return going
}

func (w *lineWorld) wantLook(t *testing.T, when string, want ...int) {
	t.Helper()
	if got := w.look(t); !slices.Equal(got, want) {
		t.Fatalf("%s, the tasks of %v go on, not those of %v; kamar said:\n%s", when, got, want, strings.Join(w.said, "\n"))
	}
}

func (w *lineWorld) state(t *testing.T, n int) store.State {
	t.Helper()
	task, err := w.store.Get(w.tasks[n])
	if err != nil {
		t.Fatal(err)
	}
	return task.State
}

func (w *lineWorld) waits(t *testing.T, n int) *Waiting {
	t.Helper()
	p, err := w.store.GetPull("acme/api", n)
	if err != nil {
		t.Fatal(err)
	}
	return WaitsTurn(w.store, p)
}

// wantLine says that these pull requests wait, in this order, behind the first one, whose turn it is.
func (w *lineWorld) wantLine(t *testing.T, turn int, waiting ...int) {
	t.Helper()
	before := turn
	for _, n := range waiting {
		if got := w.waits(t, n); got == nil || got.Behind != before || got.Turn != turn || got.Base != "main" {
			t.Errorf("#%d waits %+v, not behind #%d with the turn of #%d", n, got, before, turn)
		}
		before = n
	}
	if got := w.waits(t, turn); got != nil {
		t.Errorf("#%d has the turn and waits for it: %+v", turn, got)
	}
}

func (w *lineWorld) tries(n int) int {
	raw, _, _ := w.store.Flag(baseFixFlag(w.tasks[n]))
	return tryOf(raw).n
}

func TestPullRequestsThatConflictWithTheirBaseCatchUpOneAtATime(t *testing.T) {
	w := newLineWorld(t, 7, 8, 9)
	w.wantLook(t, "once #1 merged", 7)
	w.wantLine(t, 7, 8, 9)
	w.wantLook(t, "while #7 catches up", 7)
	for _, n := range []int{8, 9} {
		if replies, _ := w.store.RepliesOf(w.tasks[n]); len(replies) != 0 || w.tries(n) != 0 || w.state(t, n) != store.Done {
			t.Errorf("#%d spent a round or a try waiting: %v, %d", n, replies, w.tries(n))
		}
	}
	w.catchUp(t, 7)
	w.wantLook(t, "with #7 up to date and not merged")
	w.wantLine(t, 7, 8, 9)
	w.close(t, 7, true)
	w.wantLook(t, "once #7 merged", 8)
	w.wantLine(t, 8, 9)
	w.catchUp(t, 8)
	w.wantLook(t, "with #8 up to date and not merged")
	w.close(t, 8, true)
	w.wantLook(t, "once #8 merged", 9)
	w.catchUp(t, 9)
	w.wantLook(t, "with #9 up to date and not merged")
	w.close(t, 9, true)
	w.wantLook(t, "once all merged")
	for n, id := range w.tasks {
		if replies, _ := w.store.RepliesOf(id); len(replies) != 1 {
			t.Errorf("the task of #%d went on %d times, not once", n, len(replies))
		}
	}
	if left, _ := w.store.FlagsWith(baseWaits); len(left) != 0 {
		t.Errorf("kamar still keeps who waits: %v", left)
	}
	if turn, _, _ := w.store.Flag(BaseTurn("acme/api", "main")); turn != "" {
		t.Errorf("the turn is still #%s's", turn)
	}
	t.Logf("kamar said:\n%s", strings.Join(w.said, "\n"))
}

// One in red that has to catch up works on nothing until its turn, asked to go next or not: what failed is of before.
func TestOneInRedThatWaitsForItsTurnFixesItsCIOnceItIsUpToDate(t *testing.T) {
	w := newLineWorld(t, 7, 8, 9)
	w.red[w.rev("b9")] = true
	w.wantLook(t, "with #9 in red", 7)
	w.wantLook(t, "while #7 catches up", 7)
	w.goFirst(t, 9)
	w.wantLook(t, "once the user puts #9 next", 7)
	w.wantLine(t, 7, 9, 8)
	fixes := func() string { v, _, _ := w.store.Flag(ciFixFlag(w.tasks[9])); return v }
	if replies, _ := w.store.RepliesOf(w.tasks[9]); len(replies) != 0 || fixes() != "" {
		t.Errorf("#9 spent a round or a try waiting: %v, %q", replies, fixes())
	}
	w.catchUp(t, 7)
	w.close(t, 7, true)
	w.wantLook(t, "once #7 merged", 9)
	if task, _ := w.store.Get(w.tasks[9]); !reason.Tells(task.Reply, reason.BaseConflicts) || fixes() != "" {
		t.Errorf("in its turn #9 is told %q, with its CI tried %q", task.Reply, fixes())
	}
	w.catchUp(t, 9)
	w.red[w.rev("b9")] = true
	w.wantLook(t, "with #9 up to date and in red still", 9)
	if task, _ := w.store.Get(w.tasks[9]); !reason.Tells(task.Reply, reason.CIFailed) || fixes() != "1 "+w.rev("b9") {
		t.Errorf("up to date #9 is told %q, with its CI tried %q", task.Reply, fixes())
	}
	w.wantLine(t, 9, 8)
}

func TestOneInRedThatItsBaseBreaksWaitsForItsTurnToo(t *testing.T) {
	w, _ := newBrokenWorld(t)
	w.red[w.rev("b12")] = true
	w.wantLook(t, "with #12 in red", 7)
	if got := w.waits(t, 12); got == nil || !got.Breaks || got.Behind != 7 {
		t.Errorf("#12 waits %+v", got)
	}
}

func TestAPullRequestBroughtUpToDateThatConflictsAgainSpendsNoTries(t *testing.T) {
	for _, seen := range []bool{true, false} {
		t.Run(fmt.Sprintf("seen up to date %v", seen), func(t *testing.T) {
			w := newLineWorld(t, 7)
			for i := range 4 {
				w.wantLook(t, fmt.Sprintf("the time %d it conflicts", i+1), 7)
				if n := w.tries(7); n != 1 {
					t.Fatalf("the time %d it conflicts is try %d", i+1, n)
				}
				w.catchUp(t, 7)
				if seen {
					w.wantLook(t, "once it is up to date")
				}
				w.mergeOther(t, 20+i)
			}
			if s := w.state(t, 7); s != store.Done {
				t.Errorf("its task is %s", s)
			}
		})
	}
}

func TestARoundThatLeavesTheConflictWithTheSameBaseSpendsATry(t *testing.T) {
	w := newLineWorld(t, 7, 8)
	for i := range BaseFixes {
		w.wantLook(t, "with the conflict there", 7)
		if n := w.tries(7); n != i+1 {
			t.Fatalf("the round %d is try %d", i+1, n)
		}
		// Its agent pushes something else, and leaves the conflict.
		git(t, w.src, "switch", "--quiet", "b7")
		git(t, w.src, "commit", "--quiet", "--allow-empty", "-m", "Not what it was told")
		w.end(t, 7, store.Done, time.Now())
		w.save(t, 7)
	}
	w.wantLook(t, "with the tries spent", 8)
	if s := w.state(t, 7); s != store.NeedsHuman {
		t.Errorf("the task of #7 is %s after %d tries", s, BaseFixes)
	}
}

// spend has the agent of #7 go on until its tries are spent, each time leaving the conflict there.
func (w *lineWorld) spend(t *testing.T) {
	t.Helper()
	for range BaseFixes {
		w.wantLook(t, "with the conflict there", 7)
		git(t, w.src, "switch", "--quiet", "b7")
		git(t, w.src, "commit", "--quiet", "--allow-empty", "-m", "Not what it was told")
		w.end(t, 7, store.Done, time.Now())
		w.save(t, 7)
	}
}

func TestTheTriesStartAgainOnceTheUserHasTheTaskSettleIt(t *testing.T) {
	for _, seen := range []bool{true, false} {
		t.Run(fmt.Sprintf("seen up to date %v", seen), func(t *testing.T) {
			w := newLineWorld(t, 7)
			w.spend(t)
			w.wantLook(t, "with the tries spent")
			if s := w.state(t, 7); s != store.NeedsHuman {
				t.Fatalf("with the tries spent the task is %s", s)
			}
			if err := w.store.Answer(w.tasks[7], "Keep what #7 says"); err != nil {
				t.Fatal(err)
			}
			w.catchUp(t, 7)
			if seen {
				w.wantLook(t, "once the user had it settle the conflict")
			}
			w.mergeOther(t, 20)
			w.wantLook(t, "once another merge conflicts with it", 7)
			if n := w.tries(7); n != 1 {
				t.Errorf("a new conflict is try %d", n)
			}
		})
	}
}

func TestTheTriesSpentBeforeKamarKeptTheTurnsGoOnceThereIsNoConflict(t *testing.T) {
	w := newLineWorld(t, 7)
	w.wantLook(t, "once #1 merged", 7)
	w.catchUp(t, 7)
	w.store.SetFlag(baseFixFlag(w.tasks[7]), "2 "+w.rev("b7~1")+" "+w.rev("main"))
	w.wantLook(t, "with #7 up to date")
	w.mergeOther(t, 20)
	w.wantLook(t, "once another merge conflicts with it", 7)
	if n := w.tries(7); n != 1 {
		t.Errorf("a new conflict is try %d", n)
	}
}

func TestAConflictThatGoesAwayBeforeTheRoundRunsLeavesNoTries(t *testing.T) {
	w := newLineWorld(t, 7)
	w.wantLook(t, "once #1 merged", 7)
	w.end(t, 7, store.Done, time.Now())
	w.mergeOther(t, 20)
	w.wantLook(t, "with nothing pushed and another merge", 7)
	if n := w.tries(7); n != 2 {
		t.Fatalf("the second round is try %d", n)
	}
	// Someone settles it by hand while the task waits in the queue.
	git(t, w.src, "switch", "--quiet", "b7")
	git(t, w.src, "merge", "--quiet", "-X", "ours", "-m", "Merge main", "main")
	w.save(t, 7)
	w.wantLook(t, "with the conflict settled by hand")
	if n := w.tries(7); n != 0 || w.state(t, 7) != store.Done {
		t.Errorf("the task is %s with %d tries spent", w.state(t, 7), n)
	}
}

func TestTheTurnPassesOnWhenItsTaskStopsShort(t *testing.T) {
	ends := map[string]func(*testing.T, *lineWorld){
		"failed":             func(t *testing.T, w *lineWorld) { w.end(t, 7, store.Failed, time.Time{}) },
		"not done":           func(t *testing.T, w *lineWorld) { w.end(t, 7, store.NotDone, time.Time{}) },
		"asks the user":      func(t *testing.T, w *lineWorld) { w.end(t, 7, store.Waiting, time.Time{}) },
		"needs a person":     func(t *testing.T, w *lineWorld) { w.end(t, 7, store.NeedsHuman, time.Time{}) },
		"closed, not merged": func(t *testing.T, w *lineWorld) { w.catchUp(t, 7); w.close(t, 7, false) },
		"cancelled": func(t *testing.T, w *lineWorld) {
			if _, err := w.store.Cancel(w.tasks[7], store.Stop{}); err != nil {
				t.Fatal(err)
			}
		},
		"settled nothing": func(t *testing.T, w *lineWorld) {
			w.end(t, 7, store.Done, time.Now())
			w.watcher.now = func() time.Time { return time.Now().Add(baseSettle + time.Minute) }
		},
	}
	for how, end := range ends {
		t.Run(how, func(t *testing.T) {
			w := newLineWorld(t, 7, 8, 9)
			w.wantLook(t, "once #1 merged", 7)
			end(t, w)
			w.wantLook(t, "once the task of #7 "+how, 8)
			w.wantLine(t, 8, 9)
		})
	}
}

func TestTheTurnOutlivesARestart(t *testing.T) {
	w := newLineWorld(t, 7, 8, 9)
	w.wantLook(t, "once #1 merged", 7)
	w.start(t)
	w.wantLook(t, "started again as #7 catches up", 7)
	w.catchUp(t, 7)
	w.start(t)
	w.wantLine(t, 7, 8, 9)
	w.wantLook(t, "started again with #7 up to date and not merged")
	w.close(t, 7, true)
	w.start(t)
	w.wantLook(t, "started again once #7 merged", 8)
}

func TestTheOneAlreadyCatchingUpHasTheTurnWhenKamarKeptNone(t *testing.T) {
	w := newLineWorld(t, 7, 8, 9)
	if err := w.store.GoOnForKamar(w.tasks[9], BaseFix+" #9, main, moved on"); err != nil {
		t.Fatal(err)
	}
	w.wantLook(t, "with #9 going on from before", 9)
	w.wantLine(t, 9, 7, 8)
}

func TestTheLineGoesByWhatMergesAloneThenByWhenItWasApproved(t *testing.T) {
	w := newLineWorld(t, 7, 8, 9, 10)
	w.end(t, 7, store.Done, time.Time{})
	w.store.SetFlag(AutoMerge("acme/api", 10), "squash")
	w.wantLook(t, "once #1 merged", 10)
	w.wantLine(t, 10, 8, 9, 7)
}

func TestTheOneTheUserAsksToMergeGoesNextOnceTheRoundEnds(t *testing.T) {
	w := newLineWorld(t, 7, 8, 9)
	w.wantLook(t, "once #1 merged", 7)
	if first, err := GoFirst(w.store, "acme/api", 9); err != nil || !first {
		t.Fatalf("#9 does not go first: %v %v", first, err)
	}
	w.wantLook(t, "while the round of #7 runs", 7)
	w.wantLine(t, 7, 9, 8)
	w.catchUp(t, 7)
	w.wantLook(t, "once the round of #7 ended", 9)
	// #7, up to date, gets the turn back before #8 has it.
	if got := w.waits(t, 8); got == nil || got.Behind != 7 || got.Turn != 9 {
		t.Errorf("#8 waits %+v, not behind #7 with the turn of #9", got)
	}
	if first, _ := GoFirst(w.store, "acme/api", 9); first {
		t.Error("#9 goes first with the turn already")
	}
	if first, err := GoFirst(w.store, "acme/api", 77); first || err != nil {
		t.Errorf("a pull request kamar does not follow goes first: %v %v", first, err)
	}
}

// newPassedWorld is a lineWorld where #9, which the user asked to merge, goes before #7, up to date and with the turn.
func newPassedWorld(t *testing.T) *lineWorld {
	t.Helper()
	w := newLineWorld(t, 7, 8, 9, 10)
	w.wantLook(t, "once #1 merged", 7)
	w.catchUp(t, 7)
	w.wantLook(t, "with #7 up to date and not merged")
	w.goFirst(t, 9)
	w.wantLook(t, "once the user asked to merge #9", 9)
	return w
}

func (w *lineWorld) goFirst(t *testing.T, n int) {
	t.Helper()
	if first, err := GoFirst(w.store, "acme/api", n); err != nil || !first {
		t.Fatalf("#%d does not go first: %v %v", n, first, err)
	}
}

// settle has the agent of pull request n leave what its base says, so that merging it conflicts with no other.
func (w *lineWorld) settle(t *testing.T, n int) {
	t.Helper()
	git(t, w.src, "switch", "--quiet", fmt.Sprint("b", n))
	git(t, w.src, "merge", "--quiet", "-X", "theirs", "-m", "Merge "+w.bases[n], w.bases[n])
	w.end(t, n, store.Done, time.Now().UTC())
	w.save(t, n)
}

func TestOneUpToDateGetsTheTurnBackOnceTheOneTheUserPutBeforeItEnds(t *testing.T) {
	ends := map[string]func(*testing.T, *lineWorld){
		"merged": func(t *testing.T, w *lineWorld) {
			w.settle(t, 9)
			w.wantLook(t, "with #9 up to date and not merged")
			w.close(t, 9, true)
		},
		"closed":        func(t *testing.T, w *lineWorld) { w.settle(t, 9); w.close(t, 9, false) },
		"stopped short": func(t *testing.T, w *lineWorld) { w.end(t, 9, store.NeedsHuman, time.Time{}) },
	}
	for how, end := range ends {
		for _, again := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, restarted %v", how, again), func(t *testing.T) {
				w := newPassedWorld(t)
				// #8 goes on once #7 does, not once #9 does.
				for n, want := range map[int]Waiting{8: {Base: "main", Behind: 7, Turn: 9}, 10: {Base: "main", Behind: 8, Turn: 9}} {
					if got := w.waits(t, n); got == nil || *got != want {
						t.Errorf("#%d waits %+v, not %+v", n, got, want)
					}
				}
				if again {
					w.start(t)
				}
				end(t, w)
				w.wantLook(t, "with #9 "+how+" and #7 up to date and not merged")
				w.wantLine(t, 7, 8, 10)
				w.wantLook(t, "looking again")
				w.close(t, 7, true)
				w.wantLook(t, "once #7 merged", 8)
				w.wantLine(t, 8, 10)
				if replies, _ := w.store.RepliesOf(w.tasks[7]); len(replies) != 1 {
					t.Errorf("the task of #7 went on %d times, not once", len(replies))
				}
			})
		}
	}
}

func TestTheTurnGoesBackToTheLastOnePassedFirst(t *testing.T) {
	w := newPassedWorld(t)
	w.settle(t, 9)
	w.goFirst(t, 10)
	w.wantLook(t, "once the user asked to merge #10 too", 10)
	if got := w.waits(t, 8); got == nil || got.Behind != 7 || got.Turn != 10 {
		t.Errorf("#8 waits %+v", got)
	}
	w.settle(t, 10)
	w.close(t, 10, true)
	w.wantLook(t, "once #10 merged, with #9 and #7 up to date")
	if turn, _, _ := w.store.Flag(BaseTurn("acme/api", "main")); turn != "9 7" {
		t.Errorf("the turn is %q", turn)
	}
	w.close(t, 9, true)
	w.wantLook(t, "once #9 merged, with #7 up to date")
	w.wantLine(t, 7, 8)
	w.close(t, 7, true)
	w.wantLook(t, "once #7 merged", 8)
}

func TestTheTurnDoesNotGoBackToOneThatNoLongerWaitsToBeMerged(t *testing.T) {
	for how, leave := range map[string]func(*testing.T, *lineWorld){
		"closed":        func(t *testing.T, w *lineWorld) { w.close(t, 7, false) },
		"stopped short": func(t *testing.T, w *lineWorld) { w.end(t, 7, store.NeedsHuman, time.Time{}) },
		// Approved last, it goes after the others.
		"conflicting again": func(t *testing.T, w *lineWorld) { w.mergeOther(t, 20) },
	} {
		t.Run(how, func(t *testing.T) {
			w := newPassedWorld(t)
			leave(t, w)
			w.wantLook(t, "while #9 catches up", 9)
			w.end(t, 9, store.NeedsHuman, time.Time{})
			w.wantLook(t, "once #9 stopped, with #7 "+how, 8)
			if turn, _, _ := w.store.Flag(BaseTurn("acme/api", "main")); turn != "8" {
				t.Errorf("the turn is %q", turn)
			}
		})
	}
}

func TestEachBaseHasItsTurnAndOthersPullRequestsHaveNone(t *testing.T) {
	w := newLineWorld(t, 7, 8)
	w.open(t, 11, "next", time.Now())
	git(t, w.src, "switch", "--quiet", "next")
	w.write(t, "shared.go", "package api\n\n// Next.\n")
	git(t, w.src, "commit", "--quiet", "-am", "Next")
	// Someone else's, open, conflicts with main too.
	git(t, w.src, "switch", "--quiet", "-c", "b5", "main~1")
	w.write(t, "shared.go", "package api\n\n// Someone else's.\n")
	git(t, w.src, "commit", "--quiet", "-am", "Someone else's")
	w.bases[5] = "main"
	w.save(t, 5)
	w.wantLook(t, "with two bases", 7, 11)
	w.wantLine(t, 7, 8)
	if got := w.waits(t, 5); got != nil {
		t.Errorf("someone else's pull request waits for a turn: %+v", got)
	}
}

func TestWhileGitHubWorksOutTheFirstOfTheLineNobodyTakesItsTurn(t *testing.T) {
	w := newLineWorld(t, 7, 8, 9)
	w.wantLook(t, "once #1 merged", 7)
	w.catchUp(t, 7)
	w.close(t, 7, true)
	w.unknown[8] = true
	w.wantLook(t, "with GitHub working out #8")
	w.unknown[8] = false
	w.wantLook(t, "once GitHub says it", 8)
}

// newBrokenWorld is a lineWorld with #7 catching up and #12, of a task, waiting behind it: it does not conflict, and its
// gates fail merged into main while the bool it returns says so.
func newBrokenWorld(t *testing.T) (*lineWorld, *bool) {
	t.Helper()
	w := newLineWorld(t, 7)
	w.repo.Gates = []string{"vet=true"}
	w.start(t)
	git(t, w.src, "switch", "--quiet", "-c", "b12", "main")
	w.write(t, "other.go", "package api\n")
	git(t, w.src, "add", ".")
	git(t, w.src, "commit", "--quiet", "-m", "Another file")
	task, err := w.store.Add(store.Task{Source: w.src, Text: "Another file"})
	if err != nil {
		t.Fatal(err)
	}
	w.tasks[12], w.bases[12] = task.ID, "main"
	w.end(t, 12, store.Done, time.Now())
	w.save(t, 12)
	fails := new(true)
	w.watcher.checkMerge = func(context.Context, factory.MergeCheck) (factory.MergeChecked, error) {
		return factory.MergeChecked{Tip: w.rev("main"), Gates: []gates.Outcome{{Gate: gates.Gate{Name: "vet"}, OK: !*fails, ExitCode: 1, Output: "undefined: Shared"}}}, nil
	}
	w.wantLook(t, "once #1 merged", 7)
	w.mergeOther(t, 30)
	w.wantLook(t, "once #30 breaks #12", 7)
	if got := w.waits(t, 12); got == nil || !got.Breaks || got.Behind != 7 || w.tries(12) != 0 {
		t.Fatalf("#12 waits %+v, with %d tries", got, w.tries(12))
	}
	return w, fails
}

func TestAPullRequestItsBaseBreaksThatGoesOnForSomethingElseIsCheckedAgain(t *testing.T) {
	for _, pushed := range []bool{true, false} {
		t.Run(fmt.Sprintf("pushed %v", pushed), func(t *testing.T) {
			w, _ := newBrokenWorld(t)
			if err := w.store.Answer(w.tasks[12], "Rename it"); err != nil {
				t.Fatal(err)
			}
			w.wantLook(t, "while the user has #12 go on", 7, 12)
			if got := w.waits(t, 12); got != nil {
				t.Errorf("#12, at work, waits: %+v", got)
			}
			if pushed {
				git(t, w.src, "switch", "--quiet", "b12")
				git(t, w.src, "commit", "--quiet", "--allow-empty", "-m", "Rename it")
				w.save(t, 12)
			}
			w.end(t, 12, store.Done, time.Now())
			w.wantLook(t, "once #12 is done", 7)
			if pending, _, _ := w.store.Flag(BasePending("acme/api", 12)); pushed && pending == "" {
				t.Error("the new commit of #12 can merge with no check on its base")
			}
			w.wantLook(t, "on the next look", 7)
			if got := w.waits(t, 12); got == nil || !got.Breaks || got.Behind != 7 {
				t.Errorf("#12, broken still, waits %+v", got)
			}
			if stale, _, _ := w.store.Flag(StaleChecks("acme/api", 12)); stale != w.rev("b12") {
				t.Errorf("the checks of #12 are stale at %q, not at its head", stale)
			}
		})
	}
}

func TestWhatItsBaseBreaksAndWhatConflictsShareTheTurn(t *testing.T) {
	for _, broken := range []bool{true, false} {
		t.Run(fmt.Sprintf("still broken at its turn %v", broken), func(t *testing.T) {
			w, fails := newBrokenWorld(t)
			*fails = broken
			w.catchUp(t, 7)
			w.close(t, 7, true)
			if !broken {
				w.wantLook(t, "once #7 merged and #12 passes")
				if got := w.waits(t, 12); got != nil {
					t.Errorf("#12 still waits: %+v", got)
				}
				return
			}
			w.wantLook(t, "once #7 merged", 12)
			if told, _ := w.store.Get(w.tasks[12]); !strings.HasPrefix(told.Reply, BaseBroke) || !strings.Contains(told.Reply, "undefined: Shared") {
				t.Errorf("the task of #12 is told %q", told.Reply)
			}
			// Each time its agent settles it, what breaks it next is new.
			for i := range BaseFixes {
				w.catchUp(t, 12)
				w.mergeOther(t, 40+i)
				w.wantLook(t, "once another merge breaks #12", 12)
				if n := w.tries(12); n != 1 {
					t.Fatalf("a base that breaks #12 anew is try %d", n)
				}
			}
			// One that pushes nothing spends its tries, and keeps nobody behind.
			w.open(t, 14, "main", time.Now())
			w.mergeOther(t, 50)
			w.end(t, 12, store.Done, time.Now())
			w.wantLook(t, "with nothing pushed to #12 and another merge", 12)
			if n := w.tries(12); n != 2 {
				t.Fatalf("a round of #12 that pushed nothing leaves the next one as try %d", n)
			}
			w.end(t, 12, store.Done, time.Now())
			w.wantLook(t, "with #12 just ended")
			w.watcher.now = func() time.Time { return time.Now().Add(baseSettle + time.Minute) }
			w.wantLook(t, "with nothing pushed to #12", 14)
		})
	}
}

// onDesk has the task of pull request n run on a computer of the user's, and returns what has that computer on or off.
func (w *lineWorld) onDesk(t *testing.T, n int) func(on bool) {
	t.Helper()
	d, _, err := w.store.AddDevice("desk (worker)")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.store.SetMachine(d.ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.ChangeMachine(w.tasks[n], "desk"); err != nil {
		t.Fatal(err)
	}
	return func(on bool) {
		w.watcher.now = nil
		if !on {
			w.watcher.now = func() time.Time { return time.Now().Add(store.MachineGone + time.Second) }
		}
	}
}

func TestATaskWhoseComputerIsOffKeepsNobodyBehind(t *testing.T) {
	t.Run("off before its turn", func(t *testing.T) {
		w := newLineWorld(t, 7, 8, 9)
		w.onDesk(t, 7)(false)
		w.wantLook(t, "with the computer of #7 off", 8)
		w.wantLine(t, 8, 9, 7)
	})
	t.Run("off once its round waits in the queue", func(t *testing.T) {
		w := newLineWorld(t, 7, 8, 9)
		desk := w.onDesk(t, 7)
		w.wantLook(t, "with the computer of #7 on", 7)
		desk(false)
		w.wantLook(t, "once the computer of #7 is off", 8)
		w.wantLine(t, 8, 9, 7)
		if replies, _ := w.store.RepliesOf(w.tasks[7]); len(replies) != 0 || w.tries(7) != 0 {
			t.Errorf("#7 spent a round or a try with its computer off: %v, %d", replies, w.tries(7))
		}
		desk(true)
		w.wantLook(t, "with the computer of #7 on again", 8)
		w.wantLine(t, 8, 7, 9)
		w.catchUp(t, 8)
		w.close(t, 8, true)
		w.wantLook(t, "once #8 merged", 7)
	})
	t.Run("says it waits for its computer", func(t *testing.T) {
		w := newLineWorld(t, 7, 8, 9)
		desk := w.onDesk(t, 7)
		desk(false)
		w.wantLook(t, "with the computer of #7 off", 8)
		if seven, nine := w.waits(t, 7), w.waits(t, 9); seven == nil || seven.Computer != "desk" || nine == nil || nine.Computer != "" {
			t.Errorf("with the desk off #7, which goes on there, waits %+v, and #9, on the server, %+v", seven, nine)
		}
		desk(true)
		w.wantLook(t, "with the computer of #7 on again", 8)
		if seven := w.waits(t, 7); seven == nil || seven.Computer != "" {
			t.Errorf("with the desk on again #7 waits %+v", seven)
		}
	})
	t.Run("asked to merge first", func(t *testing.T) {
		w := newLineWorld(t, 7, 8, 9)
		desk := w.onDesk(t, 9)
		w.wantLook(t, "once #1 merged", 7)
		if first, err := GoFirst(w.store, "acme/api", 9); err != nil || !first {
			t.Fatalf("#9 does not go first: %v %v", first, err)
		}
		w.catchUp(t, 7)
		w.close(t, 7, true)
		w.wantLook(t, "once #7 merged", 9)
		desk(false)
		w.wantLook(t, "once the computer of #9 is off", 8)
		w.wantLine(t, 8, 9)
		desk(true)
		w.catchUp(t, 8)
		w.wantLook(t, "with the computer of #9 on again and #8 not merged", 9)
		w.catchUp(t, 9)
		w.wantLook(t, "with #9 up to date and not merged")
		if first, _, _ := w.store.Flag(BaseFirst("acme/api", 9)); first != "" {
			t.Errorf("#9 still goes first once its round ran: %q", first)
		}
	})
	t.Run("asked to merge before one up to date", func(t *testing.T) {
		w := newLineWorld(t, 7, 8, 9)
		desk := w.onDesk(t, 9)
		w.wantLook(t, "once #1 merged", 7)
		w.catchUp(t, 7)
		w.goFirst(t, 9)
		w.wantLook(t, "once the user asked to merge #9", 9)
		desk(false)
		w.wantLook(t, "with the computer of #9 off, and #7 up to date and not merged")
		w.wantLine(t, 7, 8, 9)
		desk(true)
		w.wantLook(t, "with the computer of #9 on again", 9)
		w.end(t, 9, store.NeedsHuman, time.Time{})
		w.wantLook(t, "once #9 stopped, with #7 up to date and not merged")
		w.wantLine(t, 7, 8)
	})
	t.Run("off while it runs", func(t *testing.T) {
		w := newLineWorld(t, 7, 8)
		desk := w.onDesk(t, 7)
		w.wantLook(t, "with the computer of #7 on", 7)
		w.store.Start(w.tasks[7])
		desk(false)
		w.wantLook(t, "with the round of #7 begun", 7)
		w.wantLine(t, 7, 8)
	})
	t.Run("nobody else to go", func(t *testing.T) {
		w := newLineWorld(t, 7)
		w.onDesk(t, 7)(false)
		w.wantLook(t, "with the computer of #7 off", 7)
		w.wantLook(t, "on the next look", 7)
	})
}

func TestOneItsBaseBreaksWhoseComputerIsOffWaitsAgain(t *testing.T) {
	w, _ := newBrokenWorld(t)
	desk := w.onDesk(t, 12)
	w.catchUp(t, 7)
	w.close(t, 7, true)
	// The check of #12 merged into main after #7 is the desk's: what #30 broke is still so.
	w.wantLook(t, "once #7 merged", 12)
	w.open(t, 14, "main", time.Now())
	w.mergeOther(t, 50)
	desk(false)
	w.wantLook(t, "once the computer of #12 is off", 14)
	got := w.waits(t, 12)
	if got == nil || !got.Breaks || got.Behind != 14 || w.tries(12) != 0 {
		t.Fatalf("#12 waits %+v, with %d tries", got, w.tries(12))
	}
	if b, _ := behindOf(w.store, "acme/api", 12); !strings.HasPrefix(b.Reply, BaseBroke) || b.Since.IsZero() || b.Head != w.rev("b12") {
		t.Errorf("kamar keeps of #12 %+v", b)
	}
}

func TestOneTakenBackStillWaitsWhenTheNextCannotGoOn(t *testing.T) {
	w, _ := newBrokenWorld(t)
	desk := w.onDesk(t, 12)
	if first, err := GoFirst(w.store, "acme/api", 12); err != nil || !first {
		t.Fatalf("#12 does not go first: %v %v", first, err)
	}
	w.catchUp(t, 7)
	w.close(t, 7, true)
	w.wantLook(t, "once #7 merged", 12)
	w.open(t, 14, "main", time.Now())
	w.open(t, 15, "main", time.Now().Add(time.Hour))
	w.mergeOther(t, 50)
	desk(false)
	say := w.watcher.Say
	w.watcher.Say = func(s string) {
		say(s)
		if strings.Contains(s, "which is off") {
			// The user has the next one go on just then.
			if err := w.store.Answer(w.tasks[14], "Rename it"); err != nil {
				t.Error(err)
			}
		}
	}
	if err := w.watcher.Follow(context.Background()); err == nil || !strings.Contains(err.Error(), "can go on") {
		t.Fatalf("the next one goes on: %v", err)
	}
	w.watcher.Wait()
	if b, ok := behindOf(w.store, "acme/api", 12); !ok || !b.Breaks || !strings.HasPrefix(b.Reply, BaseBroke) || w.state(t, 12) != store.Done || w.tries(12) != 0 {
		t.Errorf("kamar keeps of #12, taken back, %+v, with its task %s and %d tries", b, w.state(t, 12), w.tries(12))
	}
	w.wantLook(t, "on the next look", 14, 15)
	if got := w.waits(t, 12); got == nil || !got.Breaks || got.Behind != 15 {
		t.Errorf("#12 waits %+v", got)
	}
	desk(true)
	w.catchUp(t, 15)
	w.wantLook(t, "with the computer of #12, asked to merge first, on again and #15 not merged", 12, 14)
}

// newAskedWorld is a lineWorld with #7 catching up and #9, a draft, that the user asked to merge as it waits for its turn.
func newAskedWorld(t *testing.T) *lineWorld {
	t.Helper()
	w := newLineWorld(t, 7, 8, 9)
	w.drafts[9] = true
	w.save(t, 9)
	w.wantLook(t, "once #1 merged", 7)
	w.goFirst(t, 9)
	for key, value := range map[string]string{AutoMerge("acme/api", 9): "squash", AskedAt("acme/api", 9): w.rev("b9"), AskedInTurn("acme/api", 9): w.rev("b9")} {
		w.store.SetFlag(key, value)
	}
	w.wantLook(t, "while #7 catches up", 7)
	w.wantAsked(t, "while it waits for its turn", w.rev("b9"), "")
	return w
}

// wantAsked says that #9 is still to be merged as the user asked at a commit, none when it no longer is, for a reason.
func (w *lineWorld) wantAsked(t *testing.T, when, at, stayed string, did ...string) {
	t.Helper()
	method, _, _ := w.store.Flag(AutoMerge("acme/api", 9))
	asked, _, _ := w.store.Flag(AskedAt("acme/api", 9))
	why, _, _ := w.store.Flag(Stayed("acme/api", 9))
	in, _, _ := w.store.Flag(AskedInTurn("acme/api", 9))
	first, _, _ := w.store.Flag(BaseFirst("acme/api", 9))
	if _, why, _ = strings.Cut(why, " "); why == "" && method == "" && asked != "" {
		why = StayedMoved
	}
	if (method != "") != (at != "") || at != "" && asked != at || at == "" && in+first != "" || why != stayed || !slices.Equal(w.did, did) {
		t.Fatalf("%s, #9 is to be merged as %q at %q, not at %q, in its turn %q %q, and stayed out for %q; GitHub was asked to %v; kamar said:\n%s",
			when, method, asked, at, in, first, why, w.did, strings.Join(w.said, "\n"))
	}
}

func TestOneAskedForInItsTurnGoesInAtTheCommitThatBringsItUpToDate(t *testing.T) {
	w := newAskedWorld(t)
	w.catchUp(t, 7)
	w.close(t, 7, true)
	w.wantLook(t, "once #7 merged", 9)
	saw := w.rev("b9")
	w.wantAsked(t, "as it catches up", saw, "")
	w.start(t)
	// It ends, and GitHub has yet to have what it did.
	git(t, w.src, "switch", "--quiet", "b9")
	git(t, w.src, "merge", "--quiet", "-X", "ours", "-m", "Merge main", "main")
	w.end(t, 9, store.Done, time.Now())
	w.wantLook(t, "with nothing pushed yet")
	w.wantAsked(t, "with nothing pushed yet", saw, "")
	w.save(t, 9)
	w.wantLook(t, "once it is up to date")
	w.wantAsked(t, "once it is up to date", w.rev("b9"), "", "ready 9")
	w.save(t, 9)
	w.look(t)
	if want := []string{"ready 9", "merge 9 at " + w.rev("b9")}; !slices.Equal(w.did, want) {
		t.Errorf("GitHub was asked to %v, not %v; kamar said:\n%s", w.did, want, strings.Join(w.said, "\n"))
	}
}

func TestOneAskedForInItsTurnThatConflictsAgainGoesOnCatchingUp(t *testing.T) {
	w := newAskedWorld(t)
	w.catchUp(t, 7)
	w.close(t, 7, true)
	w.wantLook(t, "once #7 merged", 9)
	w.catchUp(t, 9)
	w.mergeOther(t, 20)
	w.wantLook(t, "with another merge that conflicts with it", 9)
	w.wantAsked(t, "as it catches up again", w.rev("b9"), "")
	w.catchUp(t, 9)
	w.wantLook(t, "once it is up to date")
	w.wantAsked(t, "once it is up to date", w.rev("b9"), "", "ready 9")
}

func TestOneAskedForInItsTurnWhoseRoundIsTakenBackStillGoesInOnceItRuns(t *testing.T) {
	w := newAskedWorld(t)
	desk := w.onDesk(t, 9)
	w.catchUp(t, 7)
	w.close(t, 7, true)
	w.wantLook(t, "once #7 merged", 9)
	desk(false)
	w.wantLook(t, "once the computer of #9 is off", 8)
	w.wantAsked(t, "with its computer off", w.rev("b9"), "")
	desk(true)
	w.catchUp(t, 8)
	w.wantLook(t, "with the computer of #9 on again", 9)
	w.catchUp(t, 9)
	w.wantLook(t, "once it is up to date")
	w.wantAsked(t, "once it is up to date", w.rev("b9"), "", "ready 9")
}

func TestOneAskedForInItsTurnWhoseRoundIsCutStillGoesInOnceItGoesOn(t *testing.T) {
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for how, c := range map[string]struct {
		// cut stops the run, which ends with why, and back lets it go on, on machine, told so.
		cut           func(s *store.Store, id string) error
		why           string
		back          func(s *store.Store) error
		machine, told string
	}{
		"its computer stopped": {why: reason.WorkerStopped.Text("name", "desk"), machine: "desk", told: store.ComputerBack},
		"its computer was paused": {
			cut: func(s *store.Store, _ string) error {
				_, err := s.PauseMachine("desk", store.MachinePause{Stop: true})
				return err
			},
			why:     "its computer was paused",
			back:    func(s *store.Store) error { _, err := s.ResumeMachine("desk"); return err },
			machine: "desk", told: store.PausedBack,
		},
		"the user moved it": {
			cut:  func(s *store.Store, id string) error { _, err := s.ChangeMachine(id, ""); return err },
			why:  "it was moved",
			told: store.MovedOn,
		},
	} {
		t.Run(how, func(t *testing.T) {
			w := newAskedWorld(t)
			w.onDesk(t, 9)
			w.catchUp(t, 7)
			w.close(t, 7, true)
			w.wantLook(t, "once #7 merged", 9)
			saw := w.rev("b9")
			// claim has a computer start the task, and says what it is told.
			claim := func(machine string) string {
				t.Helper()
				got, ok, err := w.store.ClaimFor(machine, machine)
				if err != nil || !ok || got.ID != w.tasks[9] {
					t.Fatalf("%q claimed %+v, %v, %v", machine, got, ok, err)
				}
				return got.Reply
			}
			first := factory.Round{Number: 1, Told: claim("desk"), Agent: agent.Result{SessionID: "s1"}, Cut: true}
			if c.cut != nil {
				must(t, c.cut(w.store, w.tasks[9]))
			}
			w.finish(t, 9, store.Cancelled, c.why, first)
			w.wantLook(t, "with its round cut", 9)
			w.wantAsked(t, "with its round cut", saw, "")
			if c.back != nil {
				must(t, c.back(w.store))
			}
			told := claim(c.machine)
			if !strings.HasPrefix(told, c.told) {
				t.Fatalf("it goes on told %q", told)
			}
			git(t, w.src, "switch", "--quiet", "b9")
			git(t, w.src, "merge", "--quiet", "-X", "ours", "-m", "Merge main", "main")
			w.finish(t, 9, store.Done, "", first, factory.Round{Number: 2, Told: told, Agent: agent.Result{SessionID: "s1"}})
			w.save(t, 9)
			w.wantLook(t, "once it is up to date")
			w.wantAsked(t, "once it is up to date", w.rev("b9"), "", "ready 9")
			w.save(t, 9)
			w.look(t)
			if want := []string{"ready 9", "merge 9 at " + w.rev("b9")}; !slices.Equal(w.did, want) {
				t.Errorf("GitHub was asked to %v, not %v; kamar said:\n%s", w.did, want, strings.Join(w.said, "\n"))
			}
		})
	}
}

func TestOneAskedForInItsTurnWaitsForTheUserAgainAfterAnythingElse(t *testing.T) {
	push := func(t *testing.T, w *lineWorld) {
		git(t, w.src, "switch", "--quiet", "b9")
		git(t, w.src, "commit", "--quiet", "--allow-empty", "-m", "Not seen")
		w.save(t, 9)
	}
	upToDate := func(t *testing.T, w *lineWorld) {
		w.catchUp(t, 7)
		w.close(t, 7, true)
		w.wantLook(t, "once #7 merged", 9)
		w.catchUp(t, 9)
	}
	for how, c := range map[string]struct {
		do     func(*testing.T, *lineWorld)
		stayed string
		did    []string
	}{
		"somebody else's commit as it waits": {push, StayedMoved, nil},
		"somebody else's commit as its round runs": {func(t *testing.T, w *lineWorld) {
			w.catchUp(t, 7)
			w.close(t, 7, true)
			w.wantLook(t, "once #7 merged", 9)
			push(t, w)
		}, StayedMoved, nil},
		"somebody else's commit over that of its round": {func(t *testing.T, w *lineWorld) { upToDate(t, w); push(t, w) }, StayedMoved, nil},
		"a later round of its task, as it is up to date": {func(t *testing.T, w *lineWorld) {
			upToDate(t, w)
			if err := w.store.Answer(w.tasks[9], "Call it otherwise"); err != nil {
				t.Fatal(err)
			}
			git(t, w.src, "switch", "--quiet", "b9")
			git(t, w.src, "commit", "--quiet", "--allow-empty", "-m", "Not seen")
			w.end(t, 9, store.Done, time.Now())
			w.save(t, 9)
		}, StayedMoved, nil},
		"a later round of its task that was cut and went on": {func(t *testing.T, w *lineWorld) {
			upToDate(t, w)
			base := factory.Round{Number: 1, Told: BaseFix + " #9, main, moved on"}
			if err := w.store.Answer(w.tasks[9], "Call it otherwise"); err != nil {
				t.Fatal(err)
			}
			git(t, w.src, "switch", "--quiet", "b9")
			git(t, w.src, "commit", "--quiet", "--allow-empty", "-m", "Not seen")
			w.store.Start(w.tasks[9])
			w.finish(t, 9, store.Done, "", base, factory.Round{Number: 2, Told: "Call it otherwise", Cut: true}, factory.Round{Number: 3, Told: store.ComputerBack})
			w.save(t, 9)
		}, StayedMoved, nil},
		"a check that fails as it waits":           {func(t *testing.T, w *lineWorld) { w.red[w.rev("b9")] = true }, StayedChecks, nil},
		"a check that fails once it is up to date": {func(t *testing.T, w *lineWorld) { upToDate(t, w); w.red[w.rev("b9")] = true }, StayedChecks, nil},
		"a check that fails once kamar marked it ready": {func(t *testing.T, w *lineWorld) {
			upToDate(t, w)
			w.look(t)
			w.save(t, 9)
			w.red[w.rev("b9")] = true
		}, StayedChecks, []string{"ready 9", "draft 9"}},
		"a round that needs a person": {func(t *testing.T, w *lineWorld) {
			w.catchUp(t, 7)
			w.close(t, 7, true)
			w.wantLook(t, "once #7 merged", 9)
			w.end(t, 9, store.NeedsHuman, time.Time{})
		}, StayedConflicts, nil},
	} {
		t.Run(how, func(t *testing.T) {
			w := newAskedWorld(t)
			c.do(t, w)
			w.look(t)
			w.wantAsked(t, "after "+how, "", c.stayed, c.did...)
			// Nor does it go in later.
			clear(w.red)
			w.look(t)
			if !slices.Equal(w.did, c.did) {
				t.Errorf("later, GitHub was asked to %v", w.did)
			}
			if how == "a check that fails as it waits" {
				w.wantLook(t, "with #9 waiting behind #7, once in red", 7)
			}
		})
	}
}

// agentOf is a factory whose agent makes the change of pull request n at first and brings it up to date with main from
// then on, and whose reviewer approves it and keeps what it is told in the file it returns.
func (w *lineWorld) agentOf(t *testing.T, n int) (factory.Factory, string) {
	t.Helper()
	dir := t.TempDir()
	bin, told := filepath.Join(dir, "claude"), filepath.Join(dir, "told")
	script := fmt.Sprintf(`#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r p ;; *) p=$(cat) ;; esac
said='"result":"Did it."'
case $p in
*"You are reviewing a change"*) printf '%%s\n' "$p" > %q; said='"result":"Read.","structured_output":{"summary":"It is right.","findings":[]}' ;;
*"write the pull request's description"*) ;;
*) if git merge-base --is-ancestor origin/b%[2]d HEAD; then git merge --quiet -X ours -m "Merge main" origin/main; else git reset --quiet --hard origin/b%[2]d; fi ;;
esac
echo '{"type":"result","subtype":"success","is_error":false,"session_id":"a","num_turns":1,'"$said"'}'
`, told, n)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	f := w.watcher.Factory
	f.Runner, f.Review, f.Identity = agent.Runner{Binary: bin}, true, repo.Identity{Name: "Ada", Email: "ada@example.com"}
	return f, told
}

// What kamar tells a task as its turn comes has its reviewer read only what changed since it approved the change, whatever
// merged while it waited.
func TestOneThatCatchesUpInItsTurnIsReviewedOnlyByWhatChanged(t *testing.T) {
	for n, world := range map[int]func(*testing.T) *lineWorld{
		8: func(t *testing.T) *lineWorld {
			w := newLineWorld(t, 7, 8)
			w.wantLook(t, "once #1 merged", 7)
			return w
		},
		12: func(t *testing.T) *lineWorld { w, _ := newBrokenWorld(t); return w },
	} {
		t.Run(map[int]string{8: "for a conflict", 12: "for what its base breaks"}[n], func(t *testing.T) {
			w := world(t)
			f, told := w.agentOf(t, n)
			task := factory.Task{Source: w.src, Base: "main", Text: "Change it"}
			rep, err := f.Run(context.Background(), task)
			approved := w.rev(fmt.Sprint("b", n))
			if err != nil || !rep.Done() || rep.Last().Review.Head != approved {
				t.Fatalf("report = %+v, %v", rep, err)
			}
			w.catchUp(t, 7)
			w.close(t, 7, true)
			w.wantLook(t, "once #7 merged", n)
			on, err := w.store.Get(w.tasks[n])
			if err != nil {
				t.Fatal(err)
			}
			task.Prior, task.Reply = &rep, on.Reply
			if rep, err = f.Run(context.Background(), task); err != nil || !rep.Done() || len(rep.Rounds) != 2 {
				t.Fatalf("report = %+v, %v", rep, err)
			}
			if last := rep.Last(); last.Approved != approved || last.Review.Since != approved || last.Review.Head == approved {
				t.Errorf("its round = %+v, reviewed as %+v", last, last.Review)
			}
			if said, _ := os.ReadFile(told); !strings.Contains(string(said), "approved it at commit "+approved) || !strings.Contains(string(said), "up to "+w.rev("main")) {
				t.Errorf("its reviewer is told:\n%s", said)
			}
		})
	}
}
