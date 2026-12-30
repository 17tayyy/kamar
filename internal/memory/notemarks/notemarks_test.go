package notemarks

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/noteuse"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestOlderMarksWeighLess(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	p := "projects/demo/a.md"
	marks := []store.NoteMark{
		{Task: "t1", At: now, Path: p, Kind: noteuse.Helped},
		{Task: "t2", At: now.AddDate(0, 0, -7*8), Path: p, Kind: noteuse.Helped},
		{Task: "t3", At: now.AddDate(0, 0, -7*16), Path: p, Kind: noteuse.Confused, Why: "old"},
		{Task: "t4", At: now.AddDate(0, 0, -7*4), Path: p, Kind: noteuse.Confused, Why: "newer"},
	}
	reads := []store.NoteRead{{At: now, Path: p, Via: "search"}}
	u := Of(marks, reads, now, 8)[p]
	if !near(u.Helped, 1.5) || !near(u.Confused, 0.25+math.Pow(0.5, 0.5)) || !near(u.Read, 1) {
		t.Errorf("utility = %+v", u)
	}
	if u.Why != "newer" || u.Task != "t4" {
		t.Errorf("why = %q from %s, want the latest confusion's", u.Why, u.Task)
	}
	if !u.Confuses() {
		t.Error("a confusion four weeks ago, with a half-life of eight, no longer counts")
	}
	if Of(marks[2:3], nil, now, 8)[p].Confuses() {
		t.Error("a confusion two half-lives old still counts")
	}
	if Of(marks[:1], nil, now, 8)[p].Score <= 0 || Of(marks[3:], nil, now, 8)[p].Score >= 0 {
		t.Error("a note that helped does not score above 0, or one that confused below")
	}
}

func TestAShownNoteNobodyUsesIsIgnored(t *testing.T) {
	now := time.Now()
	var marks []store.NoteMark
	for _, task := range []string{"a", "b", "c"} {
		marks = append(marks, store.NoteMark{Task: task, At: now, Path: "x.md", Kind: noteuse.Shown}, store.NoteMark{Task: task, At: now, Path: "y.md", Kind: noteuse.Shown})
	}
	marks = append(marks, store.NoteMark{Task: "c", At: now, Path: "y.md", Kind: noteuse.Helped})
	of := Of(marks, nil, now, 8)
	if !of["x.md"].Ignored(3) || of["x.md"].Ignored(4) || of["y.md"].Ignored(3) {
		t.Errorf("ignored: x %+v, y %+v", of["x.md"], of["y.md"])
	}
}

func brainOf(t *testing.T, st *store.Store, notes map[string]string) {
	t.Helper()
	for p, content := range notes {
		if _, err := st.PutBrain(p, []byte(content), "", "test", "test"); err != nil {
			t.Fatal(err)
		}
	}
}

func finished(t *testing.T, st *store.Store, report any) store.Task {
	t.Helper()
	task, err := st.Add(store.Task{Source: "/home/user/code/api", Text: "Do it", State: store.Queued})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(report)
	if err := st.Finish(task.ID, store.Done, data, ""); err != nil {
		t.Fatal(err)
	}
	task, err = st.Get(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestTheReportsThatLeftTheirMarksAreNotReadAgain(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	finished(t, st, map[string]any{"Received": map[string]any{"block": []string{"a.md"}}})
	if of, err := Load(st, config.NoteUse{}, time.Now()); err != nil || of["a.md"] == nil {
		t.Fatalf("the utilities are %v, %v", of, err)
	}
	if _, err := st.DB().Exec(`ALTER TABLE tasks RENAME COLUMN report TO gone`); err != nil {
		t.Fatal(err)
	}
	if of, err := Load(st, config.NoteUse{}, time.Now()); err != nil || of["a.md"] == nil {
		t.Errorf("without the reports, the utilities are %v, %v", of, err)
	}
}

func TestAFindingThatNamesNoNoteRepeatsTheOneItScoresFor(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	brainOf(t, st, map[string]string{
		"projects/demo/pager.md":   "---\nname: pager\ndescription: The pager pages once per incident\nkind: pitfall\nsources: [file:api/internal/pager/pager.go]\n---\n\nDeduplicate pages by incident id before sending.\n",
		"projects/demo/billing.md": "---\nname: billing\ndescription: Invoices round to cents at the end\nkind: decision\n---\n\nRound once.\n",
	})
	report := map[string]any{
		"Received": map[string]any{"block": []string{"projects/demo/pager.md", "projects/demo/billing.md"}},
		"Rounds": []any{map[string]any{"Number": 1, "Review": map[string]any{"findings": []any{
			map[string]any{"file": "internal/pager/pager.go", "severity": "major", "problem": "The pager sends two pages for one incident", "fix": "deduplicate by incident id"},
			map[string]any{"file": "README.md", "severity": "minor", "problem": "A typo in the title"},
			map[string]any{"file": "billing.go", "severity": "minor", "problem": "It rounds twice", "note": "billing", "was": "major", "unconfirmed": "billing.go:4 rounds once"},
		}}}},
	}
	task := finished(t, st, report)
	of, err := Load(st, config.NoteUse{RepeatScore: config.MinRepeatScore}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if u := of["projects/demo/pager.md"]; u == nil || u.Repeated < 0.99 {
		t.Errorf("the finding on the pager did not repeat its note: %+v", u)
	}
	if u := of["projects/demo/billing.md"]; u == nil || u.Repeated != 0 || u.Shown < 0.99 {
		t.Errorf("billing: %+v", u)
	}
	if of, _ := Load(st, config.NoteUse{RepeatScore: config.MaxRepeatScore}, time.Now()); of["projects/demo/pager.md"].Repeated < 0.99 {
		t.Error("the marks of a task were made again without it ending again")
	}

	if err := st.Answer(task.ID, "go on"); err != nil {
		t.Fatal(err)
	}
	if err := st.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.Finish(task.ID, store.Done, []byte(`{"Received":{"block":["projects/demo/billing.md"]},"Served":[{"path":"projects/demo/billing.md","verdict":"helped"}]}`), ""); err != nil {
		t.Fatal(err)
	}
	of, err = Load(st, config.NoteUse{RepeatScore: config.MinRepeatScore}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if of["projects/demo/pager.md"] != nil || of["projects/demo/billing.md"].Helped < 0.99 || of["projects/demo/billing.md"].Shown > 1.01 {
		t.Errorf("a task that ended again kept its old marks: pager %+v, billing %+v", of["projects/demo/pager.md"], of["projects/demo/billing.md"])
	}
}

// fillers are n notes of a shelf that say nothing of the pager.
func fillers(n int) []store.BrainFile {
	things := []string{"invoices", "exports", "logins", "avatars", "reports", "webhooks", "backups", "themes", "labels", "searches"}
	var out []store.BrainFile
	for i := range n {
		thing := fmt.Sprintf("%s%d", things[i%len(things)], i)
		out = append(out, store.BrainFile{Path: "projects/demo/" + thing + ".md", Content: []byte("---\nname: " + thing + "\ndescription: How the " + thing +
			" of the service work and what a change there has to keep\nkind: decision\n---\n\nThe " + thing + " run after each request and the service keeps them for a week.\n")})
	}
	return out
}

func TestAFindingRepeatsItsNoteHoweverSmallTheShelf(t *testing.T) {
	pager := store.BrainFile{Path: "projects/demo/pager.md", Content: []byte("---\nname: pager\ndescription: The pager sends one page per incident, whatever how many alerts it gets\n" +
		"kind: pitfall\nsources: [file:api/internal/pager/pager.go]\n---\n\nDeduplicate the pages by the incident's id before sending, under the lock of the incident: " +
		"two alerts that arrive together would both send a page and wake the person on call twice, and the second closes the first without an acknowledgement.\n")}
	says := Finding{File: "internal/pager/pager.go", Problem: "The pager sends a page per alert, whatever how many alerts an incident gets: two that arrive together would both send one and wake the person on call twice, and the second closes the first without its acknowledgement",
		Fix: "Deduplicate the pages by the incident's id before sending, under its lock"}
	other := Finding{File: "internal/exports/csv.go", Problem: "The header of the file is written again after each request when the service restarts", Fix: "Write it once"}
	// It names the note's file, and says nothing of what the note says.
	names := Finding{File: "internal/pager/pager.go", Problem: "The licence header of internal/pager/pager.go is not the one of the other files, and api/internal/pager/pager.go has a typo in it",
		Fix: "Copy it from internal/exports/csv.go into pager.go"}
	saysAndNames := says
	saysAndNames.Problem += ", at internal/pager/pager.go"
	score := config.NoteUse{}.Score()
	for _, size := range []int{1, 3, 10, 40, 170, 300} {
		files := append(fillers(size-1), pager)
		var received []string
		for _, f := range files {
			received = append(received, f.Path)
		}
		b := NewBrain(files)
		for _, f := range []Finding{says, saysAndNames} {
			if p, sc := b.Repeats(f, "api", received, score); p != pager.Path {
				_, had := b.Repeats(f, "api", received, 0)
				t.Errorf("in a shelf of %d, the finding repeats %q with %.0f, its note with %.0f of %.0f", size, p, sc, had, score)
			}
		}
		for _, f := range []Finding{other, names} {
			if p, sc := b.Repeats(f, "api", received, score); p != "" {
				t.Errorf("in a shelf of %d, a finding on something else repeats %s with %.0f: %s", size, p, sc, f.Problem)
			}
		}
	}
}

func TestUtilitiesNameTheNotesThatConfuse(t *testing.T) {
	now := time.Now()
	of := Of([]store.NoteMark{{At: now, Path: "a.md", Kind: noteuse.Confused, Why: "wrong"}, {At: now, Path: "b.md", Kind: noteuse.Helped}}, nil, now, 8)
	u := Utilities(of, config.NoteUse{SearchWeight: 0.3})
	if u.Weight != 0.3 || u.Confused["a.md"] != "wrong" || len(u.Confused) != 1 || u.Notes["b.md"] <= 0 || u.Notes["a.md"] >= 0 {
		t.Errorf("utilities = %+v", u)
	}
	if Utilities(of, config.NoteUse{SearchOff: true}).Weight != 0 {
		t.Error("the search moves notes though it was turned off")
	}
}

func TestOldRepeatScoresCountAsUnset(t *testing.T) {
	for _, score := range []float64{0, 6, 9.5} {
		if got := (config.NoteUse{RepeatScore: score}).Score(); got != config.DefaultRepeatScore {
			t.Errorf("repeat_score %v reads as %v, want the default %v", score, got, config.DefaultRepeatScore)
		}
	}
	if got := (config.NoteUse{RepeatScore: 600}).Score(); got != config.MaxRepeatScore {
		t.Errorf("repeat_score 600 reads as %v", got)
	}
}

func TestLoadMakesTheUtilityAgainOnlyWhenMarksOrReadsChange(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	if err := st.SetNoteMarks("t1", []store.NoteMark{{At: now, Path: "a.md", Kind: noteuse.Helped}}); err != nil {
		t.Fatal(err)
	}
	first, err := Load(st, config.NoteUse{}, now)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := Load(st, config.NoteUse{}, now)
	if again["a.md"] != first["a.md"] {
		t.Error("the same marks and reads made the utility again")
	}
	if err := st.AddNoteReads([]store.NoteRead{{At: now, Path: "a.md", Via: "search"}}); err != nil {
		t.Fatal(err)
	}
	read, _ := Load(st, config.NoteUse{}, now)
	if read["a.md"].Read < 0.99 {
		t.Errorf("a new read did not reach the utility: %+v", read["a.md"])
	}
	if err := st.SetNoteMarks("t2", []store.NoteMark{{At: now, Path: "a.md", Kind: noteuse.Confused}}); err != nil {
		t.Fatal(err)
	}
	if marked, _ := Load(st, config.NoteUse{}, now); marked["a.md"].Confused < 0.99 {
		t.Errorf("a new mark did not reach the utility: %+v", marked["a.md"])
	}
	if later, _ := Load(st, config.NoteUse{}, now.Add(2*time.Hour)); later["a.md"] == read["a.md"] {
		t.Error("an hour later the marks weigh as before")
	}
}
