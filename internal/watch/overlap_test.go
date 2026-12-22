package watch

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func TestNamedFilesAreThoseATextNames(t *testing.T) {
	text := "Change internal/watch/revert.go:12 and `web/src/app.tsx` (see ./docs/a.md). Leave go.mod, internal/api and and/or alone. Since v1.2.3."
	if got := namedFiles(text); !slices.Equal(got, []string{"internal/watch/revert.go", "web/src/app.tsx", "docs/a.md", "go.mod"}) {
		t.Errorf("namedFiles = %q", got)
	}
}

func TestABareNameIsOnlyTheFileAtTheRoot(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{{"greet.sh", "greet.sh", true}, {"greet.sh", "scripts/greet.sh", false}, {"api/greet.sh", "internal/api/greet.sh", true}, {"api/greet.sh", "myapi/greet.sh", false}} {
		if sameFile(c.a, c.b) != c.same || sameFile(c.b, c.a) != c.same {
			t.Errorf("sameFile(%q, %q) is not %v", c.a, c.b, c.same)
		}
	}
}

func TestOverlapsAreTheOtherWorkOnTheSameFiles(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	add := func(source, text string) store.Task {
		t.Helper()
		task, err := st.Add(store.Task{Source: source, Text: text, WantsPR: true})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	running := func(task store.Task, changes ...string) {
		t.Helper()
		if err := st.Start(task.ID); err != nil {
			t.Fatal(err)
		}
		if len(changes) == 0 {
			return
		}
		var live repo.Live
		for _, c := range changes {
			from, to, _ := strings.Cut(c, " -> ")
			live.Files = append(live.Files, repo.Touched{Change: repo.Change{Path: cmp.Or(to, from), Previous: from}})
		}
		data, _ := json.Marshal(live)
		if err := st.LiveChanges(task.ID, data); err != nil {
			t.Fatal(err)
		}
	}
	pull := func(number int, state, task string, files ...string) {
		t.Helper()
		p := store.Pull{Repo: "acme/api", TaskID: task, Pull: github.Pull{Number: number, Title: "A pull", State: state}}
		for _, f := range files {
			p.Files = append(p.Files, github.File{Path: f})
		}
		if err := st.SavePull(p); err != nil {
			t.Fatal(err)
		}
	}
	changing := add("/api", "Rework the retries\nof cmd/pager.go")
	running(changing, "internal/retry.go -> internal/again.go")
	naming := add("/api", "Tidy internal/retry.go")
	running(naming)
	withPull := add("/api", "Go on with the pager")
	running(withPull)
	pull(5, "open", withPull.ID, "internal/pager.go", "internal/retry.go")
	running(add("/web", "Another repository's internal/retry.go"))
	queued := add("/api", "Waits in the queue for internal/retry.go")
	pull(8, "open", "", "internal/retry.go")
	pull(9, "open", "", "internal/other.go")
	pull(10, "closed", "", "internal/retry.go")

	mine := add("/api", "Wait between the tries in internal/retry.go, as cmd/pager.go does")
	got, err := OverlapsOf(st, "acme/api", mine)
	if err != nil {
		t.Fatal(err)
	}
	want := []factory.Overlap{{Task: changing.ID}, {Task: naming.ID}, {Task: withPull.ID, Pull: 5}, {Pull: 8}}
	if len(got) != len(want) {
		t.Fatalf("before it changes anything = %+v", got)
	}
	for i, o := range got {
		files := []string{"internal/retry.go"}
		if o.Task == changing.ID {
			// It has not touched the pager its text names yet, but may.
			files = []string{"cmd/pager.go", "internal/retry.go"}
		}
		if o.Task != want[i].Task || o.Pull != want[i].Pull || !slices.Equal(o.Files, files) || o.Title == "" {
			t.Errorf("overlap %d = %+v, want %+v", i, o, want[i])
		}
	}

	// Those that start after another do not find it running yet.
	if got, err = OverlapsAtStart(st, "acme/api", mine); err != nil || len(got) != 5 || got[3].Task != queued.ID || !got[3].Queued || got[0].Queued || got[4].Pull != 8 {
		t.Errorf("as it starts = %+v, %v", got, err)
	}

	// While it runs, what its text names counts beside what it changed.
	running(mine, "internal/other.go -> internal/other.go")
	mine, _ = st.Get(mine.ID)
	if got, err = OverlapsOf(st, "acme/api", mine); err != nil || len(got) != 5 || !slices.Equal(got[0].Files, []string{"cmd/pager.go", "internal/retry.go"}) || got[4].Pull != 9 {
		t.Errorf("with internal/other.go changed so far = %+v, %v", got, err)
	}

	// Once it ended, only what it changed does, and its own pull request never.
	report, _ := json.Marshal(factory.Report{Changes: []repo.Change{{Path: "internal/other.go"}}})
	if err := st.Finish(mine.ID, store.Done, report, ""); err != nil {
		t.Fatal(err)
	}
	pull(11, "open", mine.ID, "internal/other.go")
	mine, _ = st.Get(mine.ID)
	if got, err = OverlapsOf(st, "acme/api", mine); err != nil || len(got) != 1 || got[0].Pull != 9 {
		t.Errorf("once it changed internal/other.go = %+v, %v", got, err)
	}
}

func TestTwoChangedFilesAreOneOnlyByTheirWholePaths(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for n, file := range map[int]string{5: "src/index.ts", 6: "packages/ui/src/index.ts"} {
		if err := st.SavePull(store.Pull{Repo: "acme/api", Pull: github.Pull{Number: n, Title: "A pull", State: "open"}, Files: []github.File{{Path: file}}}); err != nil {
			t.Fatal(err)
		}
	}
	report, _ := json.Marshal(factory.Report{Changes: []repo.Change{{Path: "src/index.ts"}}})
	for _, c := range []struct {
		what  string
		task  store.Task
		pulls []int
	}{
		{"changed", store.Task{ID: "a", Text: "Tidy src/index.ts", State: store.Done, Report: report}, []int{5}},
		{"changed so far, as its text names it", store.Task{ID: "b", Text: "Tidy src/index.ts", State: store.Queued, Report: report}, []int{5}},
		{"only named", store.Task{ID: "c", Text: "Tidy src/index.ts", State: store.Queued}, []int{5, 6}},
	} {
		got, err := OverlapsOf(st, "acme/api", c.task)
		var pulls []int
		for _, o := range got {
			pulls = append(pulls, o.Pull)
		}
		slices.Sort(pulls)
		if err != nil || !slices.Equal(pulls, c.pulls) {
			t.Errorf("%s: the overlaps are %v, %v, want %v", c.what, pulls, err, c.pulls)
		}
	}
}

func TestAWordTwoTextsSayIsNoFileUnlessItIsAtTheRoot(t *testing.T) {
	data, src := t.TempDir(), t.TempDir()
	st, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	git(t, src, "init", "--quiet", "-b", "main")
	commit(t, src, "greet.sh")
	add := func(text string) store.Task {
		t.Helper()
		task, err := st.Add(store.Task{Source: src, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	first := add("Call store.Get from Node.js, in greet.sh")
	second := add("Say what store.Get gives to Node.js, and greet.sh prints")
	overlaps := func() []factory.Overlap {
		t.Helper()
		got, err := OverlapsAtStart(st, "acme/api", second)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := overlaps(); len(got) != 0 {
		t.Errorf("with no clone to tell what is a file = %+v", got)
	}
	if _, err := repo.Sync(t.Context(), src, repo.CloneDir(data, src), ""); err != nil {
		t.Fatal(err)
	}
	if got := overlaps(); len(got) != 1 || got[0].Task != first.ID || !slices.Equal(got[0].Files, []string{"greet.sh"}) {
		t.Errorf("two texts with the same words = %+v", got)
	}
	// One that a pull request changes is a file, also when it is not there yet.
	if err := st.SavePull(store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 7, Title: "Add it", State: "open"}, Files: []github.File{{Path: "Node.js"}}}); err != nil {
		t.Fatal(err)
	}
	if got := overlaps(); len(got) != 2 || got[1].Pull != 7 || !slices.Equal(got[1].Files, []string{"Node.js"}) {
		t.Errorf("with a pull request that changes one = %+v", got)
	}
}

func TestOnlyTheOpenPullRequestsAreForAnyoneToRead(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	with, err := st.Add(store.Task{Source: "/api", Text: "Go on, now in internal/secret.go"})
	if err != nil {
		t.Fatal(err)
	}
	apart, err := st.Add(store.Task{Source: "/api", Text: "Close the hole of internal/secret.go"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{with.ID, apart.ID} {
		if err := st.Start(id); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SavePull(store.Pull{Repo: "acme/api", TaskID: with.ID, Pull: github.Pull{Number: 7, Title: "Page", State: "open"}, Files: []github.File{{Path: "internal/pager.go"}}}); err != nil {
		t.Fatal(err)
	}
	report, _ := json.Marshal(factory.Report{Changes: []repo.Change{{Path: "internal/pager.go"}, {Path: "internal/secret.go"}}})
	mine := store.Task{ID: "a", Source: "/api", State: store.Done, Report: report}
	if got, err := OverlapsOf(st, "acme/api", mine); err != nil || len(got) != 2 || len(got[0].Files) != 2 {
		t.Errorf("for those who use kamar = %+v, %v", got, err)
	}
	got, err := OverlapsOpen(st, "acme/api", mine)
	if err != nil || len(got) != 1 || got[0].Pull != 7 || got[0].Task != "" || !slices.Equal(got[0].Files, []string{"internal/pager.go"}) {
		t.Errorf("the open pull requests = %+v, %v", got, err)
	}
}

func TestOneThatGoesAfterOthersDoesNotOverlapThem(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	add := func(source string, state store.State, after ...string) store.Task {
		t.Helper()
		task, err := st.Add(store.Task{Source: source, Text: "Rework internal/pager.go", WantsPR: true, State: state, After: after})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	start := func(task store.Task) {
		t.Helper()
		if err := st.Start(task.ID); err != nil {
			t.Fatal(err)
		}
	}
	pull := func(number int, task string) {
		t.Helper()
		if err := st.SavePull(store.Pull{Repo: "acme/api", TaskID: task, Pull: github.Pull{Number: number, Title: "A pull", State: "open"},
			Files: []github.File{{Path: "internal/pager.go"}}}); err != nil {
			t.Fatal(err)
		}
	}
	first := add("/api", store.Queued)
	start(first)
	pull(5, first.ID)
	second := add("/api", store.Backlog, first.ID)
	other := add("/api", store.Queued)
	start(other)
	pull(8, "")
	// Another repository's pull request 8 is not this one's.
	web := add("/web", store.Queued)
	if err := st.SetPR(web.ID, 8, "https://github.com/acme/web/pull/8"); err != nil {
		t.Fatal(err)
	}
	done := add("/api", store.Queued)
	start(done)
	if err := st.SetPR(done.ID, 6, "https://github.com/acme/api/pull/6"); err != nil {
		t.Fatal(err)
	}
	if err := st.Finish(done.ID, store.Done, nil, ""); err != nil {
		t.Fatal(err)
	}
	pull(6, "")

	overlaps := func(after ...string) []string {
		t.Helper()
		got, err := OverlapsInTurn(st, "acme/api", store.Task{ID: "mine", Source: "/api", Text: "Split internal/pager.go", State: store.Backlog, Start: store.Auto, After: after})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, o := range got {
			out = append(out, fmt.Sprintf("%s#%d", o.Task, o.Pull))
		}
		slices.Sort(out)
		return out
	}
	check := func(what string, got []string, want ...string) {
		t.Helper()
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: the overlaps are %q, want %q", what, got, want)
		}
	}
	check("after none", overlaps(), first.ID+"#5", other.ID+"#0", "#6", "#8")
	check("after the one that runs", overlaps(first.ID), other.ID+"#0", "#6", "#8")
	check("after one that waits for it", overlaps(second.ID), other.ID+"#0", "#6", "#8")
	check("after one whose pull request is open", overlaps(done.ID), first.ID+"#5", other.ID+"#0", "#8")
	check("after another repository's", overlaps(web.ID), first.ID+"#5", other.ID+"#0", "#6", "#8")
	check("after all", overlaps(second.ID, other.ID, done.ID), "#8")

	// One the user starts before its turn waits for none, and may be in with the first still at work.
	if err := st.Begin(second.ID, ""); err != nil {
		t.Fatal(err)
	}
	check("after one started before its turn", overlaps(second.ID), first.ID+"#5", other.ID+"#0", "#6", "#8")
}

func TestATaskThatWaitsToGoOnOverlapsByWhatItChangedBefore(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	before, err := st.Add(store.Task{Source: "/api", Text: "Read the page size"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Start(before.ID); err != nil {
		t.Fatal(err)
	}
	report, _ := json.Marshal(factory.Report{Changes: []repo.Change{{Path: "internal/page.go", Previous: "internal/pager.go"}}})
	if err := st.Finish(before.ID, store.NeedsHuman, report, ""); err != nil {
		t.Fatal(err)
	}
	if err := st.Answer(before.ID, "Go on"); err != nil {
		t.Fatal(err)
	}
	got, err := OverlapsAtStart(st, "acme/api", store.Task{ID: "mine", Source: "/api", Text: "Split internal/pager.go", State: store.Queued})
	if err != nil || len(got) != 1 || got[0].Task != before.ID || !got[0].Queued {
		t.Errorf("the overlaps are %+v, %v", got, err)
	}
}
