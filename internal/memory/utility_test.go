package memory

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory/note"
	"github.com/17tayyy/kamar/internal/memory/search"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheSearchMovesANoteByItsUtilityOnlyWithinItsWeight(t *testing.T) {
	b := brain(t)
	for _, n := range []string{
		"---\nname: retry-budget\ndescription: Retries share one budget across the workers\nkind: pitfall\n---\n\nKeep one budget.\n",
		"---\nname: retry-backoff\ndescription: Retries of the workers share one budget, then back off\nkind: pitfall\n---\n\nBack off.\n",
		"---\nname: queue-names\ndescription: The workers name their queue after the repository, for retries\nkind: pitfall\n---\n\nName it so.\n",
	} {
		// Two of them are near alike on purpose, which Create refuses: they go in as a computer's push does.
		parsed, _ := note.Parse([]byte(n))
		if _, err := b.Store.PutBrain("projects/demo/"+parsed.Name+".md", []byte(n), "", "test", "push"); err != nil {
			t.Fatal(err)
		}
	}
	text := "the retries of the workers share one budget"
	names := func(b Brain) ([]string, map[string]float64) {
		var out []string
		scores := map[string]float64{}
		for _, r := range b.Rank(text, []string{"demo"}, "api") {
			if r.Score > 0 {
				out = append(out, r.Note.Name)
				scores[r.Note.Name] = r.Score
			}
		}
		return out, scores
	}
	plain, scores := names(b)
	if len(plain) != 3 || plain[0] != "retry-budget" || plain[2] != "queue-names" {
		t.Fatalf("the search alone: %v %v", plain, scores)
	}
	now := time.Now()
	var marks []store.NoteMark
	for range 6 {
		marks = append(marks, store.NoteMark{At: now, Path: "projects/demo/retry-backoff.md", Kind: "helped"},
			store.NoteMark{At: now, Path: "projects/demo/queue-names.md", Kind: "helped"},
			store.NoteMark{At: now, Path: "projects/demo/retry-budget.md", Kind: "confused"})
	}
	if err := b.Store.SetNoteMarks("t1", marks); err != nil {
		t.Fatal(err)
	}
	if got, _ := names(b); !slices.Equal(got, plain) {
		t.Errorf("the search moved notes by their utility without being told to: %v", got)
	}
	use := config.NoteUse{SearchWeight: 0.3}
	nudged, after := names(Brain{Store: b.Store, Use: &use})
	w := use.Weight()
	for i, x := range plain {
		for _, y := range plain[i+1:] {
			swapped := slices.Index(nudged, y) < slices.Index(nudged, x)
			within := scores[x]/scores[y] < (1+w)/(1-w)
			if swapped && !within {
				t.Errorf("%s (%.2f) climbed over %s (%.2f), further apart than the weight %.2f allows", y, scores[y], x, scores[x], w)
			}
		}
	}
	if scores["retry-budget"]/scores["retry-backoff"] >= (1+w)/(1-w) {
		t.Fatalf("the two notes on retries score too far apart for the test: %v", scores)
	}
	if slices.Index(nudged, "retry-backoff") > slices.Index(nudged, "retry-budget") {
		t.Errorf("the note that helped did not climb over the one that confused, close as they score: %v %v", nudged, after)
	}
	off := config.NoteUse{SearchOff: true}
	if got, _ := names(Brain{Store: b.Store, Use: &off}); !slices.Equal(got, plain) {
		t.Errorf("the search moved notes with it turned off: %v", got)
	}
}

func TestTheHookSearchMovesNotesByTheUtilitiesKamarLastGave(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "projects", "demo")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, desc := range map[string]string{"retry-budget": "Retries share one budget across the workers",
		"retry-backoff": "Retries of the workers share one budget, then back off"} {
		if err := os.WriteFile(filepath.Join(folder, name+".md"), []byte("---\nname: "+name+"\ndescription: "+desc+"\nkind: pitfall\n---\n\nBody.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	first := func() string {
		r, err := RankFolder(dir, filepath.Join("projects", "demo"), search.Query{Text: "the retries of the workers share one budget"})
		if err != nil || len(r) == 0 {
			t.Fatal(r, err)
		}
		return r[0].Note.Name
	}
	if got := first(); got != "retry-budget" {
		t.Fatalf("first with no utilities: %s", got)
	}
	if err := search.SaveUtilities(dir, search.Utilities{Weight: 0.3, Notes: map[string]float64{
		"projects/demo/retry-backoff.md": 0.8, "projects/demo/retry-budget.md": -0.6}}); err != nil {
		t.Fatal(err)
	}
	if got := first(); got != "retry-backoff" {
		t.Errorf("first with the utilities kamar gave: %s", got)
	}
}
