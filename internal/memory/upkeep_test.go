package memory

import (
	"errors"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/memory/note"
	"github.com/17tayyy/kamar/internal/memory/shelfindex"
	"github.com/17tayyy/kamar/internal/store"
)

const (
	retries = "---\nname: retries\ndescription: Charges are not retried\nkind: pitfall\nscope: project:acme\nsources: [file:api/charge.go]\n---\n\nA charge that fails stays failed.\n"
	cron    = "---\nname: nightly-cron\ndescription: The cron cleans the cache at night\nkind: pitfall\nscope: project:acme\nsources: [file:api/cron.go]\n---\n\nAt night.\n"
)

func TestWhatTheLibrarianWritesUndoesAsOne(t *testing.T) {
	b := brain(t)
	for _, c := range []string{retries, cron} {
		if _, err := b.Create("acme", []byte(c), "PC"); err != nil {
			t.Fatal(err)
		}
	}
	before := index(t, b, "acme")
	f, _ := b.Store.BrainFile("projects/acme/retries.md")
	n, _ := note.Parse(f.Content)
	n.Keys = []string{"reintentos", "charge.go"}
	data, _ := n.Marshal()
	keys, err := b.RewriteNotes("librarian", "librarian", []Rewrite{{Path: f.Path, Base: f.Sha, Content: data}})
	if err != nil || !strings.HasPrefix(keys, "librarian:") {
		t.Fatalf("RewriteNotes = %q, %v", keys, err)
	}
	archived, moved, err := b.ArchiveNotes("librarian", "librarian-archive", []string{"projects/acme/nightly-cron.md", "projects/acme/none.md"})
	if err != nil || moved["projects/acme/nightly-cron.md"] != "projects/acme/archive/nightly-cron.md" || len(moved) != 1 {
		t.Fatalf("ArchiveNotes = %q, %v, %v", archived, moved, err)
	}
	drawn, err := b.SetMap("librarian", "librarian-map", "acme", []shelfindex.Topic{{Name: "Charges", Summary: "What fails", Notes: 1}}, 0)
	if err != nil || drawn == "" {
		t.Fatalf("SetMap = %q, %v", drawn, err)
	}
	if got := index(t, b, "acme"); !strings.Contains(got, "- **Charges** (1 note): What fails") || strings.Contains(got, "nightly-cron") {
		t.Errorf("the index =\n%s", got)
	}
	if again, err := b.SetMap("librarian", "librarian-map", "acme", []shelfindex.Topic{{Name: "Charges", Summary: "What fails", Notes: 1}}, 0); err != nil || again != "" {
		t.Errorf("the same map again = %q, %v", again, err)
	}

	if _, err := b.UndoOps("PC", []string{keys, archived, drawn}); err != nil {
		t.Fatal(err)
	}
	if got := index(t, b, "acme"); got != before {
		t.Errorf("the index once undone =\n%s\nwas\n%s", got, before)
	}
	if f, _ := b.Store.BrainFile("projects/acme/retries.md"); strings.Contains(string(f.Content), "keys") {
		t.Errorf("the keys stayed: %s", f.Content)
	}
	if _, err := b.Store.BrainFile("projects/acme/nightly-cron.md"); err != nil {
		t.Error("the archived note did not come back")
	}
}

func TestUndoingTheLibrarianStopsAtALaterChange(t *testing.T) {
	b := brain(t)
	if _, err := b.Create("acme", []byte(retries), "PC"); err != nil {
		t.Fatal(err)
	}
	f, _ := b.Store.BrainFile("projects/acme/retries.md")
	op, err := b.RewriteNotes("librarian", "librarian", []Rewrite{{Path: f.Path, Base: f.Sha, Content: []byte(strings.Replace(retries, "kind:", "keys: [x]\nkind:", 1))}})
	if err != nil {
		t.Fatal(err)
	}
	f, _ = b.Store.BrainFile("projects/acme/retries.md")
	if _, err := b.Store.PutBrain(f.Path, []byte(strings.Replace(string(f.Content), "stays failed", "stays failed for good", 1)), f.Sha, "PC", store.NewOp("edit")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.UndoOps("PC", []string{op}); !errors.Is(err, ErrNotLatest) {
		t.Errorf("undoing over a later edit = %v", err)
	}
	if _, err := b.RewriteNotes("librarian", "librarian", []Rewrite{{Path: f.Path, Base: f.Sha, Content: []byte(retries)}}); !errors.Is(err, ErrChanged) {
		t.Errorf("rewriting a note that changed since = %v", err)
	}
}
