package watch

import (
	"cmp"
	"encoding/json"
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
		if o.Task != want[i].Task || o.Pull != want[i].Pull || !slices.Equal(o.Files, []string{"internal/retry.go"}) || o.Title == "" {
			t.Errorf("overlap %d = %+v, want %+v", i, o, want[i])
		}
	}

	// Those that start after another do not find it running yet.
	if got, err = OverlapsAtStart(st, "acme/api", mine); err != nil || len(got) != 5 || got[3].Task != queued.ID || !got[3].Queued || got[0].Queued || got[4].Pull != 8 {
		t.Errorf("as it starts = %+v, %v", got, err)
	}

	// Once it changed something, that counts and not what its text names, and its own pull request never does.
	running(mine)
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
