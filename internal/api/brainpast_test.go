package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

func (r pastRow) says() string {
	by := r.By
	if r.Machine != "" {
		by += "@" + r.Machine
	}
	if r.Task != "" {
		by += "#" + r.Task + "(" + r.TaskIs + ")"
	}
	name := strings.TrimSuffix(r.Path[strings.LastIndexByte(r.Path, '/')+1:], ".md")
	if r.Count > 0 {
		name = fmt.Sprint(r.Count)
	}
	return strings.TrimSpace(strings.Join([]string{r.What, name, by}, " "))
}

func (v brainView) past() []string {
	out := []string{}
	for _, d := range v.Past {
		for _, r := range d.Rows {
			out = append(out, r.says())
		}
	}
	return out
}

func (k brainKit) changes(query string) []string {
	k.t.Helper()
	return k.brain("?view=changes" + query).past()
}

// last is what changed last, once what was just written is of now.
func (k brainKit) last() string {
	k.t.Helper()
	all := k.changes("")
	if len(all) == 0 {
		return ""
	}
	return all[0]
}

func (k brainKit) post(path string, body any, want int) map[string]any {
	k.t.Helper()
	data, _ := json.Marshal(body)
	code, got := k.do("POST", path, string(data))
	if code != want {
		k.t.Fatalf("POST %s = %d, want %d: %s", path, code, want, got)
	}
	out := map[string]any{}
	json.Unmarshal([]byte(got), &out)
	return out
}

// seqs are the changes of a note, the latest first.
func (k brainKit) seqs(ref string) []int64 {
	k.t.Helper()
	code, body := k.do("GET", "/api/brain/note?ref="+url.QueryEscape(ref), "")
	var v struct{ Changes []brainChange }
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the note %s = %d %s", ref, code, body)
	}
	var out []int64
	for _, c := range v.Changes {
		out = append(out, c.Seq)
	}
	return out
}

func (k brainKit) change(seq int64) brainChanged {
	k.t.Helper()
	code, body := k.do("GET", fmt.Sprintf("/api/brain/change/%d", seq), "")
	var v brainChanged
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the change %d = %d %s", seq, code, body)
	}
	return v
}

func (c brainChanged) diff() string {
	var out []string
	for _, l := range c.Lines {
		if sign := map[string]string{"added": "+", "removed": "-"}[l.Op]; sign != "" {
			out = append(out, sign+l.Text)
		}
	}
	return strings.Join(out, "\n")
}

func (k brainKit) content(path string) string {
	k.t.Helper()
	f, err := k.s.Store.BrainFile(path)
	if err != nil {
		return ""
	}
	return string(f.Content)
}

const limitPath = "projects/backend/limit.md"

func TestEachThingThatHappensToANoteIsALine(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	must := func(_, _ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	rewrite := func(machine, kind, path, body string) {
		t.Helper()
		f, _ := k.s.Store.BrainFile(path)
		_, err := b.RewriteNotes(machine, kind, []memory.Rewrite{{Path: path, Base: f.Sha, Content: []byte(strings.Replace(string(f.Content), "\n---\n\n", "\n---\n\n"+body+"\n\n", 1))}})
		must(nil, nil, err)
	}
	people := k.seqs("people")[0]
	k.addRaw("aaaa1111", store.Done, "", historyNow, nil)
	k.addRaw("bbbb2222", store.Done, "", historyNow, nil)
	learned := func(task, path string, at time.Time) {
		t.Helper()
		k.dated(at)
		if err := k.s.Store.SetLearned(task, []store.LearnedNote{{Path: path, Outcome: store.NoteKept, At: at.Add(time.Second)}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		what string
		do   func()
	}{
		{"learned pool task#aaaa1111(Do number aaaa1111)", func() {
			_, err := b.Create("backend", []byte(brainNote("pool", "The pool closes idle connections", "pitfall", "After a minute.", "sources: [\"file:api/pool.go\"]\n")), "reviewer")
			must(nil, nil, err)
			learned("aaaa1111", "projects/backend/pool.md", time.Now().Add(-2*time.Minute))
		}},
		{"changed pool task#bbbb2222(Do number bbbb2222)", func() {
			rewrite("reviewer", strange.OpReviewed, "projects/backend/pool.md", "Said again.")
			learned("bbbb2222", "projects/backend/pool.md", time.Now().Add(-time.Minute))
		}},
		{"noted tide session@laptop", func() {
			k.file("projects/manual/tide.md", brainNote("tide", "About tide", "reference", "It rises.", ""), "laptop", "push", time.Now())
		}},
		{"changed tide session@laptop", func() {
			k.file("projects/manual/tide.md", brainNote("tide", "About tide", "reference", "It falls.", ""), "laptop", "push", time.Now())
		}},
		{"changed cents reviewer", func() { rewrite("reviewer", strange.OpReviewed, "projects/backend/cents.md", "Always.") }},
		{"changed cents user", func() {
			f, _ := k.s.Store.BrainFile("projects/backend/cents.md")
			k.post("/api/wong/notes/describe", map[string]string{"path": f.Path, "base": f.Sha, "description": "Prices are in cents"}, 200)
		}},
		{"corrected limit user", func() {
			k.post("/api/wong/notes/correct", map[string]string{"path": limitPath, "text": "It is 200 now."}, 200)
		}},
		{"forgotten cache user", func() { k.post("/api/wong/notes/forget", map[string]string{"path": "projects/frontend/cache.md"}, 200) }},
		{"recovered cache user", func() {
			k.post("/api/wong/notes/recover", map[string]string{"path": "projects/frontend/cache.md"}, 200)
		}},
		{"taught prices-show-taxes user", func() {
			_, _, err := b.Teach("phone", "backend", "Prices show taxes.", false)
			must(nil, nil, err)
		}},
		{"renamed guests user", func() { must(b.RenameNote("phone", "people", "guests")) }},
		{"moved guests user", func() { must(b.MoveNote("phone", "guests", "manual")) }},
		{"archived guests user", func() { must(b.ArchiveNote("phone", "guests", false)) }},
		{"unarchived guests user", func() { must(b.ArchiveNote("phone", "guests", true)) }},
		{"undone guests user", func() {
			k.post(fmt.Sprintf("/api/brain/change/%d/undo", k.seqs("guests")[0]), map[string]string{}, 200)
		}},
		{"recovered people user", func() {
			// Where guests was: it is another note.
			k.post(fmt.Sprintf("/api/wong/changes/%d/restore", people), map[string]string{"base": ""}, 200)
		}},
		{"undone legacy user", func() {
			// Where a computer took it from: it is another note too.
			const legacy, older = "projects/old/legacy.md", "projects/old/older.md"
			conflicts, err := k.s.Store.PutMoved(store.BrainWrite{Path: older, Content: []byte(k.content(legacy))}, store.BrainWrite{Path: legacy, Base: k.sha(legacy)}, "laptop")
			if err != nil || len(conflicts) > 0 {
				t.Fatal(conflicts, err)
			}
			var gone int64
			must(nil, nil, k.s.Store.DB().QueryRow(`SELECT MAX(seq) FROM brain_history WHERE path = ?`, legacy).Scan(&gone))
			k.post(fmt.Sprintf("/api/wong/changes/%d/undo", gone), map[string]string{}, 200)
		}},
		{"deleted words session@laptop", func() { k.file("projects/manual/words.md", "", "laptop", "remove", time.Now()) }},
	} {
		step.do()
		if got := k.last(); got != step.what {
			t.Errorf("the last line is %q, want %q", got, step.what)
		}
	}
	for path, want := range map[string]string{"projects/frontend/people.md": "recovered created user", "projects/old/legacy.md": "undone created user"} {
		if got := k.told(path); !slices.Equal(got, []string{want}) {
			t.Errorf("the panel of %s tells %q, want %q alone", path, got, want)
		}
	}
	for _, line := range k.changes("&limit=200") {
		if strings.Contains(line, "MEMORY") || strings.Contains(line, "remotes") || strings.Contains(line, "home") {
			t.Errorf("a line is of no note, or of one that stays on its computer: %q", line)
		}
	}
	v := k.brain("?view=changes&limit=1")
	if r := v.Past[0].Rows[0]; r.Title != "About words" || r.Kind != "other" || r.Project != "docs" || !r.Gone || r.Day != v.Past[0].Day || r.At.IsZero() || v.Rows != nil || v.Days != nil || len(v.Cards) == 0 {
		t.Errorf("the line is %+v", r)
	}
}

func TestWhatChangedGoesWithTheFiltersAndOnToItsEnd(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	if _, _, err := b.Forget("phone", "legacy"); err != nil {
		t.Fatal(err)
	}
	k.dated(historyNow)
	names := func(query string) string {
		var out []string
		for _, l := range k.changes(query) {
			out = append(out, strings.Fields(l)[1])
		}
		slices.Sort(out)
		return strings.Join(slices.Compact(out), " ")
	}
	for query, want := range map[string]string{
		"&project=Shop":              "cache cents dusty limit people",
		"&card=me":                   "short typed",
		"&card=others":               "legacy lost",
		"&card=docs":                 "words",
		"&kind=decision":             "cents",
		"&kind=pitfall":              "cache dusty legacy limit",
		"&kind=pitfall&project=Shop": "cache dusty limit",
	} {
		if got := names(query); got != want {
			t.Errorf("what changed with %s = %q, want %q", query, got, want)
		}
	}
	all := k.brain("?view=changes&limit=200")
	if n := len(all.past()); all.Changes != n || n < 10 {
		t.Errorf("it counts %d changes, and there are %d", all.Changes, n)
	}
	var on []string
	pages := 0
	for next := ""; pages == 0 || next != ""; pages++ {
		v := k.brain("?view=changes&limit=3&after=" + next)
		if pages == 0 && v.Changes != all.Changes {
			t.Errorf("the first three say there are %d changes, want %d", v.Changes, all.Changes)
		}
		if pages == 1 {
			// What comes in meanwhile moves nothing.
			k.note("projects/backend/fresh.md", "pitfall", "New.", "", 0)
		}
		on, next = append(on, v.past()...), v.Next
	}
	if !slices.Equal(on, all.past()) || pages < 4 {
		t.Errorf("three at a time in %d pages:\n%q\nand all at once:\n%q", pages, on, all.past())
	}
	for i, d := range all.Past {
		if i > 0 && d.Day >= all.Past[i-1].Day {
			t.Errorf("the day %s comes after %s", d.Day, all.Past[i-1].Day)
		}
	}
	for _, bad := range []string{"?view=other", "?view=changes&q=cache", "?view=changes&by=useful", "?view=changes&after=x"} {
		if code, body := k.do("GET", "/api/brain"+bad, ""); code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", bad, code, body)
		}
	}
}

func TestABrainWhereNothingChangedSaysSo(t *testing.T) {
	k := setupBrain(t)
	if v := k.brain("?view=changes"); v.Past == nil || len(v.Past) > 0 || v.Next != "" {
		t.Errorf("nothing changed = %+v", v.Past)
	}
}

func TestANightIsOneLineWithItsDetailAndWithout(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	night := func(at time.Time) []string {
		var ws []memory.Rewrite
		for _, p := range []string{limitPath, "projects/backend/cents.md"} {
			f, _ := k.s.Store.BrainFile(p)
			ws = append(ws, memory.Rewrite{Path: p, Base: f.Sha, Content: append(f.Content, []byte("\nOf "+at.Format(time.DateOnly)+".\n")...)})
		}
		one, err := b.RewriteNotes("librarian", strange.OpLibrarianNotes, ws)
		if err != nil {
			t.Fatal(err)
		}
		k.dated(at)
		f, _ := k.s.Store.BrainFile("projects/frontend/cache.md")
		two, err := b.RewriteNotes("reviewer", strange.OpReviewed, []memory.Rewrite{{Path: f.Path, Base: f.Sha, Content: append(f.Content, []byte("\nOf "+at.Format(time.DateOnly)+".\n")...)}})
		if err != nil {
			t.Fatal(err)
		}
		k.dated(at.Add(time.Minute))
		return []string{one, two}
	}
	old, late := historyNow.AddDate(0, 0, -20), historyNow.Add(-8*time.Hour)
	before, now := night(old), night(late)
	approved, _ := json.Marshal(map[string]time.Time{before[1]: old})
	runs, _ := json.Marshal(map[string]any{"runs": []strange.LibrarianRun{{At: late, Shelves: []strange.ShelfKept{{Shelf: "backend", Keys: []string{limitPath}, Ops: now}}}}})
	for name, v := range map[string][]byte{"librarian": runs, "librarian-approved": approved} {
		if err := k.s.Store.SetFlag(name, string(v)); err != nil {
			t.Fatal(err)
		}
	}
	var nights []pastRow
	for _, d := range k.brain("?view=changes").Past {
		for _, r := range d.Rows {
			if r.By == byReviewer || r.What == pastChanged {
				t.Errorf("%s has a line of its own", r.says())
			}
			if r.What == pastNight {
				nights = append(nights, r)
			}
		}
	}
	if len(nights) != 2 || nights[0].Count != 3 || nights[1].Count != 3 {
		t.Fatalf("the nights are %+v", nights)
	}
	if n := nights[0]; n.History != "brain:"+late.Format(time.RFC3339Nano) || n.HistoryDay != "2026-12-22" || n.Notes != nil {
		t.Errorf("the night the history has = %+v", n)
	}
	if n := nights[1]; n.History != "" || len(n.Notes) != 3 || n.Notes[0].Path != "projects/frontend/cache.md" || n.Notes[0].Seq == 0 || n.Notes[0].Title != "About cache" {
		t.Errorf("the night the history has no more = %+v", n)
	}
	if got := k.brain("?view=changes&card=Shop&kind=decision").past(); !slices.Contains(got, "night 1") {
		t.Errorf("the night with a filter = %q", got)
	}

	// Undoing it in one of its notes leaves the others.
	seq := k.seqs(limitPath)[0]
	if c := k.change(seq); c.Can != canUndo || c.diff() != "+\n+Of 2026-12-22." {
		t.Errorf("the change of the night = %+v", c)
	}
	k.post(fmt.Sprintf("/api/brain/change/%d/undo", seq), map[string]string{}, 200)
	if strings.Contains(k.content(limitPath), "2026-12-22") || !strings.Contains(k.content("projects/backend/cents.md"), "2026-12-22") {
		t.Error("undoing the change of a note undid that of another, or not its own")
	}
	if got := k.last(); got != "undone limit user" {
		t.Errorf("the last line is %q", got)
	}
	// Among the changes of the note, each says who made it, and not the device.
	var who []string
	for _, c := range k.open("limit").Changes {
		who = append(who, c.Is+" "+c.Who+c.Machine)
	}
	if want := []string{"undone user", "changed night", "changed night", "noted sessionlaptop"}; !slices.Equal(who, want) {
		t.Errorf("its changes are %q, want %q", who, want)
	}
}

func TestAMergeIsANoteThatChangedAndOneArchivedThatSaysWhereItWent(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	merge := func(keep, gone, supersedes string) {
		t.Helper()
		f, _ := k.s.Store.BrainFile(keep)
		if _, err := b.RewriteNotes("reviewer", strange.OpReviewed, []memory.Rewrite{{Path: keep, Base: f.Sha, Content: []byte(strings.Replace(string(f.Content), "\n---\n\n", "\n"+supersedes+"---\n\nAnd more. ", 1))}}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := b.ArchiveNotes("reviewer", strange.OpReviewed, []string{gone}); err != nil {
			t.Fatal(err)
		}
	}
	merge(limitPath, "projects/backend/cents.md", "supersedes: [cents]\n")
	if got := k.changes("")[:2]; !slices.Equal(got, []string{"archived cents reviewer", "changed limit reviewer"}) {
		t.Errorf("a merge = %q", got)
	}
	if r := k.brain("?view=changes").Past[0].Rows[0]; r.Into == nil || r.Into.Path != limitPath || r.Into.Title != "About limit" {
		t.Errorf("the archived note is now in %+v", r.Into)
	}
	merge("projects/frontend/cache.md", "projects/frontend/people.md", "")
	if r := k.brain("?view=changes").Past[0].Rows[0]; r.What != pastArchived || r.Into != nil {
		t.Errorf("with no note that supersedes it = %+v", r)
	}
}

func TestTheFirstUploadOfAComputerIsOneLine(t *testing.T) {
	k := setupBrain(t)
	for i := range 34 {
		k.file(fmt.Sprintf("projects/backend/old-%02d.md", i), brainNote(fmt.Sprintf("old-%02d", i), "Old", "pitfall", fmt.Sprintf("Number %d.", i), ""), "desk", "push", historyNow.AddDate(0, 0, -9).Add(time.Duration(i)*time.Second))
	}
	k.note("projects/backend/limit.md", "pitfall", "One an hour.", "", 2)
	if got := k.changes(""); !slices.Equal(got, []string{"noted limit session@laptop", "upload 34 @desk"}) {
		t.Errorf("what changed = %q", got)
	}
	if v := k.brain("?view=changes"); v.Past[1].Rows[0].Notes != nil {
		t.Error("the upload brings all its notes")
	}
}

func TestTheLastChangeIsUndoneAndTheNoteFollowed(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	undo := func(ref string, want int) map[string]any {
		t.Helper()
		return k.post(fmt.Sprintf("/api/brain/change/%d/undo", k.seqs(ref)[0]), map[string]string{}, want)
	}
	if _, _, err := b.ArchiveNote("phone", "limit", false); err != nil {
		t.Fatal(err)
	}
	if got := undo("limit", 200); got["path"] != limitPath || got["gone"] != false {
		t.Errorf("out of the archive the note is at %v", got)
	}
	if _, _, err := b.RenameNote("phone", "limit", "rows"); err != nil {
		t.Fatal(err)
	}
	if got := undo("rows", 200); got["path"] != limitPath || k.content("projects/backend/rows.md") != "" {
		t.Errorf("with its name back the note is at %v", got)
	}

	// A computer that moves a note says it as two files: both go back.
	was := k.content(limitPath)
	k.file(limitPath, "", "laptop", "remove", time.Now())
	k.file("projects/manual/limit.md", was, "laptop", "push", time.Now())
	if got := undo("limit", 200); got["path"] != limitPath || k.content(limitPath) != was || k.content("projects/manual/limit.md") != "" {
		t.Errorf("a move of a computer undone = %v", got)
	}
	k.file(limitPath, "", "laptop", "remove", time.Now())
	if got := undo("limit", 200); got["path"] != limitPath || k.content(limitPath) != was {
		t.Errorf("a note a computer removed, back = %v", got)
	}
	if index := k.content("projects/backend/MEMORY.md"); !strings.Contains(index, "2 more notes") {
		t.Errorf("the index has not the note that came back:\n%s", index)
	}
	if got := undo("words", 200); got["gone"] != true || k.content("projects/manual/words.md") != "" {
		t.Errorf("what made a note undone = %v", got)
	}
}

func TestAChangeThatCannotBeUndoneOffersNothingAndSaysSo(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	k.note("projects/backend/cents.md", "decision", "See [[limit]].", "", 0)
	if _, _, err := b.RenameNote("phone", "limit", "rows"); err != nil {
		t.Fatal(err)
	}
	renamed := k.seqs("rows")[0]
	if c := k.change(renamed); c.Can != canUndo {
		t.Errorf("the renaming may be undone: %+v", c)
	}
	k.note("projects/backend/cents.md", "decision", "See [[rows]], and more.", "", 0)
	if c := k.change(renamed); c.Can != "" {
		t.Errorf("once a note that followed it changed = %+v", c)
	}
	was := k.content("projects/backend/rows.md")
	if got := k.post(fmt.Sprintf("/api/brain/change/%d/undo", renamed), map[string]string{}, 409); got["error"] == "" || k.content("projects/backend/rows.md") != was {
		t.Errorf("undoing it = %v", got)
	}

	seqs := k.seqs("short")
	base := k.sha("me/short.md")
	k.note("me/short.md", "preference", "Keep it long.", "", 0)
	k.post(fmt.Sprintf("/api/brain/change/%d/undo", seqs[0]), map[string]string{}, 409)
	k.post(fmt.Sprintf("/api/brain/change/%d/back", seqs[0]), map[string]string{"base": base}, 409)
	if !strings.Contains(k.content("me/short.md"), "long") {
		t.Error("what changed meanwhile was written over")
	}
	if code, _ := k.do("GET", "/api/brain/change/99999", ""); code != http.StatusNotFound {
		t.Errorf("a change there never was = %d", code)
	}
}

func (k brainKit) sha(path string) string {
	f, _ := k.s.Store.BrainFile(path)
	return f.Sha
}

func TestGoingBackToBeforeACorrectionEndsIt(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	k.note(limitPath, "pitfall", "The store reads 150 rows an hour.", "", 0)
	k.post("/api/wong/notes/correct", map[string]string{"path": limitPath, "text": "It is 200 now."}, 200)
	if k.open("limit").Words == nil {
		t.Fatal("the correction does not hold")
	}
	seqs := k.seqs("limit")
	first := seqs[len(seqs)-1]
	c := k.change(first)
	if c.Can != canBack || c.Base != k.sha(limitPath) {
		t.Fatalf("the first change offers %+v", c)
	}
	if got := k.post(fmt.Sprintf("/api/brain/change/%d/back", first), map[string]string{"base": c.Base}, 200); got["path"] != limitPath {
		t.Errorf("going back = %v", got)
	}
	v := k.open("limit")
	if v.Words != nil || !strings.Contains(v.Body, "100 rows") || strings.Contains(v.Content, "200") {
		t.Errorf("back at the first version the note says %q, with the words %+v", v.Body, v.Words)
	}
	if w, _ := k.s.Store.WordsOn(limitPath); w != nil {
		t.Errorf("the correction is still to write: %+v", w)
	}
	if got := k.last(); got != "restored limit user" {
		t.Errorf("the last line is %q", got)
	}

	// Going back is undone too, and the correction holds again.
	k.post(fmt.Sprintf("/api/brain/change/%d/undo", k.seqs("limit")[0]), map[string]string{}, 200)
	if v := k.open("limit"); v.Words == nil || v.Words.Said != "It is 200 now." {
		t.Errorf("once that is undone the words are %+v", v.Words)
	}
}

func TestGoingBackToBeforeACorrectionAndANameEndsIt(t *testing.T) {
	const rows = "projects/backend/rows.md"
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	k.note(limitPath, "pitfall", "The store reads 150 rows an hour.", "", 0)
	seqs := k.seqs("limit")
	k.post("/api/wong/notes/correct", map[string]string{"path": limitPath, "text": "It is 200 now."}, 200)
	if _, _, err := b.RenameNote("phone", "limit", "rows"); err != nil {
		t.Fatal(err)
	}
	// To what it said just before, and to what it said long before.
	for i, says := range []string{"150 rows", "100 rows"} {
		k.post(fmt.Sprintf("/api/brain/change/%d/back", seqs[i]), map[string]string{"base": k.sha(rows)}, 200)
		if v := k.open("limit"); v.Path != limitPath || v.Words != nil || !strings.Contains(v.Body, says) || strings.Contains(v.Content, "200") {
			t.Errorf("back at %q, the note at %s says %q, with the words %+v", says, v.Path, v.Body, v.Words)
		}
		if w, _ := k.s.Store.WordsOn(limitPath); w != nil {
			t.Errorf("back at %q, the correction is still to write: %+v", says, w)
		}
		k.post(fmt.Sprintf("/api/brain/change/%d/undo", k.seqs("limit")[0]), map[string]string{}, 200)
		if v := k.open("rows"); v.Path != rows || v.Words == nil || v.Words.Said != "It is 200 now." || !strings.Contains(v.Content, "200") {
			t.Errorf("with that undone, the note at %s says %q, with the words %+v", v.Path, v.Content, v.Words)
		}
	}
}

func TestGoingBackToBeforeACorrectionOnAnotherShelfEndsIt(t *testing.T) {
	const moved = "projects/frontend/limit.md"
	k := setupBrain(t)
	k.fill()
	k.note(limitPath, "pitfall", "The store reads 150 rows an hour.", "", 0)
	seqs := k.seqs("limit")
	k.post("/api/wong/notes/correct", map[string]string{"path": limitPath, "text": "It is 200 now."}, 200)
	if _, _, err := (memory.Brain{Store: k.s.Store}).MoveNote("phone", "limit", "frontend"); err != nil {
		t.Fatal(err)
	}
	// To what it said just before, and to what it said long before.
	for i, says := range []string{"150 rows", "100 rows"} {
		k.post(fmt.Sprintf("/api/brain/change/%d/back", seqs[i]), map[string]string{"base": k.sha(moved)}, 200)
		if c := k.content(moved); !strings.Contains(c, says) || !strings.Contains(c, "project:frontend") {
			t.Errorf("back at %q, the note says %s", says, c)
		}
		if w, _ := k.s.Store.WordsOn(moved); w != nil {
			t.Errorf("back at %q, the correction is still to write: %+v", says, w)
		}
		k.post(fmt.Sprintf("/api/brain/change/%d/undo", k.seqs("limit")[0]), map[string]string{}, 200)
		if w, _ := k.s.Store.WordsOn(moved); w == nil || w.Said != "It is 200 now." || w.State != store.WordsWaiting || !strings.Contains(k.content(moved), "200") {
			t.Errorf("with that undone, the words are %+v and the note says %s", w, k.content(moved))
		}
	}
}

// Going back, the correction that held then does again, wherever the note went since, and undoing it brings the last one back.
func TestGoingBackBetweenCorrectionsLeavesTheOneThatHeldThen(t *testing.T) {
	const rows, moved = "projects/backend/rows.md", "projects/frontend/limit.md"
	for _, c := range []struct {
		name, at, back string
		after          func(b memory.Brain) error
	}{
		{"where it was", limitPath, limitPath, func(memory.Brain) error { return nil }},
		{"with another name", rows, limitPath, func(b memory.Brain) error { _, _, err := b.RenameNote("phone", "limit", "rows"); return err }},
		{"on another shelf", moved, moved, func(b memory.Brain) error { _, _, err := b.MoveNote("phone", "limit", "frontend"); return err }},
	} {
		t.Run(c.name, func(t *testing.T) {
			k := setupBrain(t)
			k.fill()
			// The versions each correction leaves, the first of all being before any.
			seqs, said := []int64{k.seqs("limit")[0]}, []string{"", "It is 200 now.", "It is 300 now.", "It is 400 now."}
			for _, text := range said[1:] {
				k.post("/api/wong/notes/correct", map[string]string{"path": limitPath, "text": text}, 200)
				seqs = append(seqs, k.seqs("limit")[0])
			}
			if err := c.after(memory.Brain{Store: k.s.Store}); err != nil {
				t.Fatal(err)
			}
			holds := func(when, path, want string) {
				t.Helper()
				w, err := k.s.Store.WordsOn(path)
				if err != nil {
					t.Fatal(err)
				}
				got := ""
				if w != nil {
					got = w.Said
				}
				if got != want || w != nil && w.State != store.WordsWaiting || !strings.Contains(k.content(path), want) {
					t.Errorf("%s, what holds is %q, want %q: %+v", when, got, want, w)
				}
				if all, _ := k.s.Store.NoteWords(); want != "" && len(all) != 1 || want == "" && len(all) != 0 {
					t.Errorf("%s, %d corrections hold", when, len(all))
				}
			}
			for i := len(said) - 2; i >= 0; i-- {
				k.post(fmt.Sprintf("/api/brain/change/%d/back", seqs[i]), map[string]string{"base": k.sha(c.at)}, 200)
				holds(fmt.Sprintf("back at version %d", i), c.back, said[i])
				k.post(fmt.Sprintf("/api/brain/change/%d/undo", k.seqs("limit")[0]), map[string]string{}, 200)
				holds(fmt.Sprintf("with going back to version %d undone", i), c.at, said[3])
			}
		})
	}
}

func TestGoingBackToAVersionACorrectionLeftKeepsIt(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	before := k.seqs("limit")[0]
	k.note(limitPath, "pitfall", "The store reads 150 rows an hour.", "", 0)
	k.post("/api/wong/notes/correct", map[string]string{"path": limitPath, "text": "It is 200 now."}, 200)
	k.note(limitPath, "pitfall", "The store reads 200 rows an hour.", "", 0)
	after := k.seqs("limit")[0]
	k.note(limitPath, "pitfall", "The store reads 200 rows an hour, or fewer.", "", 0)
	back := func(seq int64) *store.Words {
		t.Helper()
		k.post(fmt.Sprintf("/api/brain/change/%d/back", seq), map[string]string{"base": k.sha(limitPath)}, 200)
		w, err := k.s.Store.WordsOn(limitPath)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	if w := back(before); w != nil {
		t.Fatalf("back at before it, the correction holds: %+v", w)
	}
	gone := k.seqs("limit")[0]
	k.post(fmt.Sprintf("/api/brain/change/%d/undo", gone), map[string]string{}, 200)
	if w := back(after); w == nil {
		t.Error("back at a version from after it, the correction does not hold")
	}
	if w := back(gone); w != nil {
		t.Errorf("back at what going back left, the correction holds: %+v", w)
	}
}

// Whatever was done and undone in between, back at any version the note has the correction that version had, and with
// that undone, the one it had before going back.
func TestBackAtEachVersionANoteHasTheCorrectionItHadThen(t *testing.T) {
	const rows, moved = "projects/backend/rows.md", "projects/frontend/limit.md"
	for _, c := range []struct{ name, at string }{{"where it was", limitPath}, {"with another name", rows}, {"on another shelf", moved}} {
		t.Run(c.name, func(t *testing.T) {
			k := setupBrain(t)
			k.fill()
			b := memory.Brain{Store: k.s.Store}
			type version struct {
				seq  int64
				said string
			}
			said := func(path string) string {
				t.Helper()
				w, err := k.s.Store.WordsOn(path)
				if err != nil {
					t.Fatal(err)
				}
				if w == nil {
					return ""
				}
				return w.Said
			}
			var vs []version
			then := func(want string) {
				t.Helper()
				if got := said(limitPath); got != want {
					t.Fatalf("after %d changes what holds is %q, want %q", len(vs), got, want)
				}
				vs = append(vs, version{k.seqs("limit")[0], want})
			}
			edit := func(text string) { t.Helper(); k.note(limitPath, "pitfall", text, "", 0) }
			correct := func(text string) {
				t.Helper()
				k.post("/api/wong/notes/correct", map[string]string{"path": limitPath, "text": text}, 200)
			}
			back := func(path string, seq int64) {
				t.Helper()
				k.post(fmt.Sprintf("/api/brain/change/%d/back", seq), map[string]string{"base": k.sha(path)}, 200)
			}
			undo := func() {
				t.Helper()
				k.post(fmt.Sprintf("/api/brain/change/%d/undo", k.seqs("limit")[0]), map[string]string{}, 200)
			}

			then("")
			edit("The store reads 150 rows an hour.")
			then("")
			correct("It is 200 now.")
			then("It is 200 now.")
			undo()
			then("")
			edit("The store reads 160 rows an hour.")
			then("")
			back(limitPath, vs[2].seq)
			then("It is 200 now.")
			edit("The store reads 200 rows an hour.")
			then("It is 200 now.")
			correct("It is 300 now.")
			then("It is 300 now.")
			edit("The store reads 300 rows an hour.")
			then("It is 300 now.")
			back(limitPath, vs[0].seq)
			then("")
			back(limitPath, vs[7].seq)
			then("It is 300 now.")

			switch c.at {
			case rows:
				if _, _, err := b.RenameNote("phone", "limit", "rows"); err != nil {
					t.Fatal(err)
				}
			case moved:
				if _, _, err := b.MoveNote("phone", "limit", "frontend"); err != nil {
					t.Fatal(err)
				}
			}
			to := c.at
			if to == rows {
				to = limitPath
			}
			for i, v := range vs[:len(vs)-1] {
				if v.seq == vs[7].seq && c.at != rows {
					continue // It is what the note says now, and going back to it changes nothing.
				}
				back(c.at, v.seq)
				if got := said(to); got != v.said {
					t.Errorf("back at version %d, what holds is %q, want %q", i, got, v.said)
				}
				undo()
				if got := said(c.at); got != "It is 300 now." {
					t.Errorf("with going back to version %d undone, what holds is %q", i, got)
				}
			}
			// From one to another, with nothing undone in between, and then all of it undone from the last on.
			for i, step := range []int{0, 2, 6, 4, 8} {
				at := to
				if i == 0 {
					at = c.at
				}
				back(at, vs[step].seq)
				if got := said(to); got != vs[step].said {
					t.Errorf("from one to version %d, what holds is %q, want %q", step, got, vs[step].said)
				}
				undo()
				before := "It is 300 now."
				if i > 0 {
					before = vs[[]int{0, 2, 6, 4, 8}[i-1]].said
				}
				if got := said(at); got != before {
					t.Errorf("and with that undone, %q, want %q", got, before)
				}
				back(at, vs[step].seq)
				if got := said(to); got != vs[step].said {
					t.Errorf("and back there again, %q, want %q", got, vs[step].said)
				}
			}
			if all, _ := k.s.Store.NoteWords(); len(all) != 1 {
				t.Errorf("%d corrections hold", len(all))
			}
		})
	}
}

// What the first start with the table fills it with, from the history alone, says of each version what is written down as
// it goes.
func TestWhatHeldAtEachVersionIsKnownFromTheHistoryToo(t *testing.T) {
	const rows, moved, kept = "projects/backend/rows.md", "projects/frontend/rows.md", "projects/frontend/kept.md"
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	ok := func(_, _ string, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	correct := func(path, text string) {
		t.Helper()
		k.post("/api/wong/notes/correct", map[string]string{"path": path, "text": text}, 200)
	}
	undo := func(seq int64) {
		t.Helper()
		k.post(fmt.Sprintf("/api/wong/changes/%d/undo", seq), map[string]string{}, 200)
	}
	history := func() []store.BrainChange {
		t.Helper()
		var last int64
		if err := k.s.Store.DB().QueryRow(`SELECT MAX(seq) FROM brain_history`).Scan(&last); err != nil {
			t.Fatal(err)
		}
		var out []store.BrainChange
		for seq := int64(1); seq <= last; seq++ {
			v, err := k.s.Store.BrainVersion(seq)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		return out
	}
	// One that moves three times, twice by hand and once on a computer, corrected before each, and back a step.
	correct(limitPath, "It is 200 now.")
	k.note(limitPath, "pitfall", "The store reads 200 rows an hour.", "", 0)
	ok(b.RenameNote("phone", "limit", "rows"))
	correct(rows, "It is 300 now.")
	ok(b.MoveNote("phone", "rows", "frontend"))
	was := k.content(moved)
	conflicts, err := k.s.Store.PutMoved(store.BrainWrite{Path: kept, Content: []byte(strings.Replace(was, "name: rows", "name: kept", 1))}, store.BrainWrite{Path: moved, Base: k.sha(moved)}, "laptop")
	if err != nil || len(conflicts) > 0 {
		t.Fatal(conflicts, err)
	}
	correct(kept, "It is 400 now.")
	k.note(kept, "pitfall", "The store reads 400 rows an hour.", "", 0)
	// One undone, and that undone; one in the archive and out; one gone and back; and one forgotten and back.
	const cents, cache, people, words = "projects/backend/cents.md", "projects/frontend/cache.md", "projects/frontend/people.md", "projects/manual/words.md"
	correct(cents, "Prices go in euros.")
	undo(k.seqs("cents")[0])
	undo(k.seqs("cents")[0])
	k.note(cents, "decision", "Prices go in euros, always.", "", 0)
	correct(cache, "It lasts an hour.")
	k.post("/api/wong/notes/archive", map[string]any{"path": cache}, 200)
	k.post("/api/wong/notes/archive", map[string]any{"path": "projects/frontend/archive/cache.md", "back": true}, 200)
	correct(people, "Ask nobody.")
	k.post("/api/wong/notes/delete", map[string]string{"path": people}, 200)
	undo(k.seqs("people")[0])
	correct(words, "No words to avoid.")
	k.post("/api/wong/notes/forget", map[string]string{"path": words}, 200)
	k.post("/api/wong/notes/recover", map[string]string{"path": words}, 200)
	// One the user decided otherwise of, as the second thing they said of it, that changes and moves after.
	const lost = "projects/nowhere/lost.md"
	later := 0
	edit := func(path, text string) {
		t.Helper()
		later++
		k.file(path, brainNote("lost", "About lost", "project", text, ""), "laptop", "push", time.Now().Add(time.Duration(later)*time.Minute))
	}
	correct(lost, "Someone has it.")
	correct(lost, "Two have it.")
	k.note(lost, "project", "Two have it now.", "", 0)
	if err := k.s.Store.EndWords(lost); err != nil {
		t.Fatal(err)
	}
	edit(lost, "One has it.")
	edit(lost, "One has it again.")
	// And one corrected once, that then moves twice.
	const legacy = "projects/old/legacy.md"
	correct(legacy, "It is gone.")
	legacyCorrected := strconv.FormatInt(k.seqs("legacy")[0], 10)
	ok(b.RenameNote("phone", "legacy", "older"))
	ok(b.MoveNote("phone", "older", "frontend"))

	db := k.s.Store.DB()
	held := func() map[int64]int64 {
		t.Helper()
		out := map[int64]int64{}
		for _, v := range history() {
			id, err := k.s.Store.WordsAt(v.Path, v.Seq)
			if err != nil {
				t.Fatal(err)
			}
			if out[v.Seq] = id; v.Sha == "" {
				out[v.Seq] = 0 // Nothing says what holds of a note that is not there.
			}
		}
		return out
	}
	want := held()
	fill, err := os.ReadFile("../store/migrations/202612252243-create-note-held.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TRIGGER note_words_said; DROP TRIGGER note_words_held; DROP TABLE note_held;` + string(fill)); err != nil {
		t.Fatal(err)
	}
	got, some := held(), 0
	for _, v := range history() {
		if want[v.Seq] != 0 {
			some++
		}
		if got[v.Seq] != want[v.Seq] {
			t.Errorf("at the version %d, of %s by %s, what held is %d, want %d", v.Seq, v.Path, v.Op, got[v.Seq], want[v.Seq])
		}
	}
	if some < 15 {
		t.Errorf("a correction held at %d versions only", some)
	}

	// What the user decided otherwise of stays so as a change made since is undone, or the note goes back to one.
	for _, turn := range []string{"undo", "back"} {
		k.post(fmt.Sprintf("/api/brain/change/%d/%s", k.seqs("lost")[map[string]int{"undo": 0, "back": 1}[turn]], turn), map[string]string{"base": k.sha(lost)}, 200)
		if w, err := k.s.Store.WordsOn(lost); err != nil || w != nil {
			t.Errorf("after %s, what holds of the note is %+v: %v", turn, w, err)
		}
	}
	// And from there on, undoing the last correction brings back the one before it, said before the note moved, and the
	// one of a note that moved twice goes with it as the last move is undone, and that undone.
	last := func(ref string) int64 { t.Helper(); return k.seqs(ref)[0] }
	undo(last("kept"))
	k.post("/api/wong/notes/undo-correction", map[string]string{"path": kept}, 200)
	if w, err := k.s.Store.WordsOn(kept); err != nil || w == nil || w.Said != "It is 300 now." {
		t.Errorf("with the last one undone, what holds is %+v: %v", w, err)
	}
	for _, at := range []string{"projects/old/older.md", "projects/frontend/older.md"} {
		k.post(fmt.Sprintf("/api/brain/change/%d/undo", last("change:"+legacyCorrected)), map[string]string{}, 200)
		if w, err := k.s.Store.WordsOn(at); err != nil || w == nil || w.Said != "It is gone." {
			t.Errorf("with a move undone, what holds of %s is %+v: %v", at, w, err)
		}
	}
}

// What the user taught is of the note at each of its versions: going back to one, undoing it, or forgetting the note and
// having it back leaves what they said as it was.
func TestANoteTheUserTaughtIsStillTheirsAtEachOfItsVersions(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	path := k.post("/api/wong/notes/teach", map[string]string{"text": "The export runs at night."}, 200)["path"].(string)
	ref := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".md")
	holds := func(when string) {
		t.Helper()
		if w, err := k.s.Store.WordsOn(path); err != nil || w == nil || !w.Taught() || w.Said != "The export runs at night." {
			t.Errorf("%s, what holds is %+v, %v", when, w, err)
		}
	}
	undo := func() {
		t.Helper()
		k.post(fmt.Sprintf("/api/brain/change/%d/undo", k.seqs(ref)[0]), map[string]string{}, 200)
	}
	taught := k.seqs(ref)[0]
	k.note(path, "decision", "The export runs at two.", "", 0)
	k.note(path, "decision", "The export runs at three.", "", 0)
	holds("edited")
	undo()
	holds("with an edit undone")
	k.post(fmt.Sprintf("/api/brain/change/%d/back", taught), map[string]string{"base": k.sha(path)}, 200)
	holds("back at what they taught")
	undo()
	holds("with that undone")
	k.post("/api/wong/notes/forget", map[string]string{"path": path}, 200)
	k.post("/api/wong/notes/recover", map[string]string{"path": path}, 200)
	holds("forgotten and back")
}

// A version of the path a note had, written there again by the app of before or by a computer, is another note: what the
// user said stays with theirs, wherever it is by now.
func TestACorrectionStaysWithItsNoteWhenWhereItWasIsWrittenAgain(t *testing.T) {
	const rows, moved = "projects/backend/rows.md", "projects/frontend/limit.md"
	for _, where := range []struct{ name, at string }{{"with another name", rows}, {"on another shelf", moved}} {
		for _, how := range []string{"restored", "pushed"} {
			for _, twice := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, %s, corrected again %t", where.name, how, twice), func(t *testing.T) {
					k := setupBrain(t)
					k.fill()
					b := memory.Brain{Store: k.s.Store}
					correct := func(path, text string) {
						t.Helper()
						k.post("/api/wong/notes/correct", map[string]string{"path": path, "text": text}, 200)
					}
					holds := func(when, want string) {
						t.Helper()
						if w, err := k.s.Store.WordsOn(where.at); err != nil || w == nil || w.Said != want {
							t.Errorf("%s, what holds of the note is %+v, want %q: %v", when, w, want, err)
						}
						if w, err := k.s.Store.WordsOn(limitPath); err != nil || w != nil {
							t.Errorf("%s, what holds where it was is %+v, %v", when, w, err)
						}
					}
					correct(limitPath, "It is 200 now.")
					corrected, content, want := k.seqs("limit")[0], k.content(limitPath), "It is 200 now."
					if where.at == rows {
						if _, _, err := b.RenameNote("phone", "limit", "rows"); err != nil {
							t.Fatal(err)
						}
					} else if _, _, err := b.MoveNote("phone", "limit", "frontend"); err != nil {
						t.Fatal(err)
					}
					if twice {
						want = "It is 300 now."
						correct(where.at, want)
					}
					holds("moved", want)
					if how == "restored" {
						k.post(fmt.Sprintf("/api/wong/changes/%d/restore", corrected), map[string]string{"base": ""}, 200)
					} else {
						k.file(limitPath, content, "laptop", "push", historyNow)
					}
					if k.content(limitPath) != content {
						t.Fatal("it is not back where it was")
					}
					holds("written again where it was", want)
					k.note(limitPath, "pitfall", "Another thing.", "", 0)
					k.post(fmt.Sprintf("/api/brain/change/%d/undo", k.seqs(limitPath)[0]), map[string]string{}, 200)
					holds("and with a change there undone", want)
					if twice {
						k.post("/api/wong/notes/undo-correction", map[string]string{"path": where.at}, 200)
						holds("and with the second one undone", "It is 200 now.")
					}
				})
			}
		}
	}
}

func TestANoteMovedBackToWhereOneWasForgottenHasItsCorrectionAgain(t *testing.T) {
	const rows = "projects/backend/rows.md"
	k := setupBrain(t)
	k.fill()
	for _, text := range []string{"It is 200 now.", "It is 300 now."} {
		k.post("/api/wong/notes/correct", map[string]string{"path": limitPath, "text": text}, 200)
	}
	first := k.seqs("limit")[1]
	if _, _, err := (memory.Brain{Store: k.s.Store}).RenameNote("phone", "limit", "rows"); err != nil {
		t.Fatal(err)
	}
	corrected := k.content(rows)
	k.post(fmt.Sprintf("/api/brain/change/%d/back", first), map[string]string{"base": k.sha(rows)}, 200)
	k.note(rows, "decision", "The rows come sorted.", "", 0)
	k.post("/api/wong/notes/forget", map[string]string{"path": rows}, 200)
	conflicts, err := k.s.Store.PutMoved(store.BrainWrite{Path: rows, Content: []byte(corrected)}, store.BrainWrite{Path: limitPath, Base: k.sha(limitPath)}, "phone")
	if err != nil || len(conflicts) > 0 {
		t.Fatalf("moving it back = %v, %v", conflicts, err)
	}
	if all, _ := k.s.Store.NoteWords(); len(all) != 1 || all[0].Path != rows || all[0].Said != "It is 300 now." {
		t.Errorf("what holds is %+v", all)
	}
}

func TestGoingBackTakesTheNameAndStaysOnTheShelf(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	k.note("projects/backend/cents.md", "decision", "See [[limit]].", "", 0)
	first := k.seqs("limit")[0]
	if _, _, err := b.RenameNote("phone", "limit", "rows"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.MoveNote("phone", "rows", "frontend"); err != nil {
		t.Fatal(err)
	}
	got := k.post(fmt.Sprintf("/api/brain/change/%d/back", first), map[string]string{"base": k.sha("projects/frontend/rows.md")}, 200)
	if got["path"] != "projects/frontend/limit.md" || !strings.Contains(k.content("projects/frontend/limit.md"), "project:frontend") || !strings.Contains(k.content("projects/backend/cents.md"), "[[limit]]") {
		t.Errorf("back with its name = %v\n%s", got, k.content("projects/backend/cents.md"))
	}
}

// told are the changes of a note as its panel tells them, the latest first: what each was, what it did to it and who made it.
func (k brainKit) told(ref string) []string {
	var out []string
	for _, c := range k.open(ref).Changes {
		out = append(out, c.Is+" "+c.What+" "+c.Who)
	}
	return out
}

func TestANoteThatOnlyFollowsAnotherDoesNotSayWhatHappenedToIt(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	const cents = "projects/backend/cents.md"
	k.note(cents, "decision", "See [[limit]] before.", "", 0)
	top := func(ref string, n int, want ...string) {
		t.Helper()
		if got := k.told(ref)[:n]; !slices.Equal(got, want) {
			t.Errorf("the changes of %s are %q, want %q", ref, got, want)
		}
	}

	k.post("/api/wong/notes/forget", map[string]string{"path": limitPath}, 200)
	if strings.Contains(k.content(cents), "[[limit]]") {
		t.Fatal("the note still links to the one forgotten")
	}
	top("cents", 1, "changed edited user")
	forgotten := k.seqs("limit")[0]
	if got := k.told("limit")[0]; got != "forgotten deleted user" {
		t.Errorf("the note forgotten says %q", got)
	}
	k.post(fmt.Sprintf("/api/brain/change/%d/undo", forgotten), map[string]string{}, 200)
	if !strings.Contains(k.content(cents), "[[limit]]") {
		t.Fatal("the link did not come back")
	}
	top("cents", 2, "changed edited user", "changed edited user")
	top("limit", 1, "recovered restored user")

	first := k.seqs("limit")[len(k.seqs("limit"))-1]
	if _, _, err := b.RenameNote("phone", "limit", "rows"); err != nil {
		t.Fatal(err)
	}
	top("cents", 1, "changed relinked user")
	k.post(fmt.Sprintf("/api/brain/change/%d/back", first), map[string]string{"base": k.sha("projects/backend/rows.md")}, 200)
	top("limit", 1, "restored restored user")
	top("cents", 1, "changed relinked user")
	k.post(fmt.Sprintf("/api/brain/change/%d/undo", k.seqs("limit")[0]), map[string]string{}, 200)
	top("rows", 1, "undone undone user")
	top("cents", 1, "changed relinked user")
	for _, line := range k.changes("&limit=200") {
		if strings.Contains(line, "cents") && strings.HasSuffix(line, "user") {
			t.Errorf("the list has a line of a note that only followed another: %q", line)
		}
	}
}

func TestANameGivenBackAndForthTakesTheLinksWithIt(t *testing.T) {
	const cents, rows = "projects/backend/cents.md", "projects/backend/rows.md"
	for name, rename := range map[string]func(k brainKit, b memory.Brain) error{
		"a renaming": func(k brainKit, b memory.Brain) error {
			_, _, err := b.RenameNote("phone", "limit", "rows")
			return err
		},
		"a change the reviewer approved": func(k brainKit, b memory.Brain) error {
			_, _, err := b.RewriteRenamed("reviewer", "reviewed", memory.Rewrite{Path: limitPath, Base: k.sha(limitPath), Content: []byte(k.content(limitPath))}, "rows")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			k := setupBrain(t)
			k.fill()
			b := memory.Brain{Store: k.s.Store}
			k.note(cents, "decision", "See [[limit]].", "", 0)
			first := k.seqs("limit")[0]
			if err := rename(k, b); err != nil {
				t.Fatal(err)
			}
			at := func(when, path, link string) {
				t.Helper()
				if k.content(path) == "" || !strings.Contains(k.content(cents), "[["+link+"]]") {
					t.Fatalf("%s, the note is not at %s or the link is another:\n%s", when, path, k.content(cents))
				}
			}
			undo := func(ref string) {
				t.Helper()
				seq := k.seqs(ref)[0]
				if c := k.change(seq); c.Can != canUndo {
					t.Fatalf("the last change of %s offers %+v", ref, c)
				}
				k.post(fmt.Sprintf("/api/brain/change/%d/undo", seq), map[string]string{}, 200)
			}
			at("renamed", rows, "rows")
			undo("rows")
			at("undone", limitPath, "limit")
			undo("limit")
			at("with the undoing undone", rows, "rows")
			undo("rows")
			at("undone a third time", limitPath, "limit")
			undo("limit")

			k.post(fmt.Sprintf("/api/brain/change/%d/back", first), map[string]string{"base": k.sha(rows)}, 200)
			at("back at the first version", limitPath, "limit")
			undo("limit")
			at("with the going back undone", rows, "rows")

			// Once who links to it changed, there is nothing to press, and nothing is left halfway.
			k.note(cents, "decision", "See [[rows]], and more.", "", 0)
			last := k.seqs("rows")[0]
			if c := k.change(last); c.Can != "" {
				t.Errorf("once a note that followed it changed = %+v", c)
			}
			k.post(fmt.Sprintf("/api/brain/change/%d/undo", last), map[string]string{}, 409)
			at("not undone", rows, "rows")
		})
	}
}

func TestANameAnotherNoteHasSaysSo(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	first := k.seqs("limit")[0]
	if _, _, err := b.RenameNote("phone", "limit", "rows"); err != nil {
		t.Fatal(err)
	}
	k.note(limitPath, "pitfall", "Another note took the name.", "", 0)
	if got := k.post(fmt.Sprintf("/api/brain/change/%d/back", first), map[string]string{"base": k.sha("projects/backend/rows.md")}, 409); got["code"] != "taken" {
		t.Errorf("going back to a name another note has = %v", got)
	}
	if got := k.post(fmt.Sprintf("/api/brain/change/%d/undo", k.seqs("rows")[0]), map[string]string{}, 409); got["code"] != "taken" {
		t.Errorf("undoing the renaming = %v", got)
	}
	if got := k.post(fmt.Sprintf("/api/brain/change/%d/back", first), map[string]string{"base": "old"}, 409); got["code"] != nil {
		t.Errorf("a note that changed meanwhile = %v", got)
	}
}

func TestAForgottenNoteSaysWhatItSaidAndComesBack(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	k.post("/api/wong/notes/forget", map[string]string{"path": limitPath}, 200)
	code, body := k.do("GET", "/api/brain/note?ref="+url.QueryEscape(limitPath), "")
	var g brainGone
	if err := json.Unmarshal([]byte(body), &g); code != 200 || err != nil || !g.Gone || !strings.Contains(g.Body, "100 rows") || g.Kind != "pitfall" || g.Recovers == 0 {
		t.Fatalf("the forgotten note = %d %s", code, body)
	}
	if got := k.post(fmt.Sprintf("/api/brain/change/%d/undo", g.Recovers), map[string]string{}, 200); got["path"] != limitPath || got["gone"] != false {
		t.Errorf("recovering it = %v", got)
	}
	if w, _ := k.s.Store.WordsOn(limitPath); w != nil || !strings.Contains(k.content(limitPath), "100 rows") {
		t.Errorf("it is still forgotten: %+v", w)
	}
	if got := k.last(); got != "recovered limit user" {
		t.Errorf("the last line is %q", got)
	}
}

func TestANoteIsFoundByOneOfItsChanges(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	seq := k.seqs("limit")[0]
	if _, _, err := (memory.Brain{Store: k.s.Store}).RenameNote("phone", "limit", "rows"); err != nil {
		t.Fatal(err)
	}
	if v := k.open(fmt.Sprintf("change:%d", seq)); v.Path != "projects/backend/rows.md" {
		t.Errorf("the change is of %s", v.Path)
	}
	if index, err := k.s.Store.BrainLatest("projects/backend/MEMORY.md"); err != nil || k.open(fmt.Sprintf("change:%d", index)).Path != "projects/backend/rows.md" {
		t.Errorf("the change of the index, %d, is of another note (%v)", index, err)
	}
	if code, _ := k.do("GET", "/api/brain/note?ref=change:99999", ""); code != http.StatusNotFound {
		t.Errorf("no change = %d", code)
	}
}
