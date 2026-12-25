package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

func (k brainKit) workNotes(id string) (*workNotes, map[string]any) {
	k.t.Helper()
	code, body := k.do("GET", "/api/work/"+id, "")
	var v struct {
		Notes *workNotes     `json:"notes"`
		Task  map[string]any `json:"task"`
	}
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the work %s = %d %s", id, code, body)
	}
	return v.Notes, v.Task
}

func (n *workNotes) says() string {
	if n == nil {
		return "nothing"
	}
	var out []string
	for _, x := range n.Knew {
		out = append(out, fmt.Sprintf("%s|%s|%s|%s", x.Path, x.Title, x.Kind, x.Said))
	}
	return strings.Join(out, "\n")
}

const givenNotes = `"Received":{"block":["me/short.md","projects/backend/limit.md"],"files":["projects/backend/cents.md","projects/backend/limit.md"]}`

func TestAWorkSaysWhatItKnew(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	at := historyNow.Add(-time.Hour)
	served := `,"Served":[{"path":"projects/backend/cents.md","verdict":"helped","why":"it held"},{"path":"projects/backend/limit.md","verdict":"confused","why":"it is 200"},{"path":"me/short.md","verdict":"unused"}]`
	k.addRaw("dddd0001", store.Running, `{"Received":{"block":["me/short.md","projects/backend/limit.md"]}}`, at, nil)
	k.addRaw("dddd0002", store.Waiting, `{"Received":{"block":["me/short.md"]}}`, at, nil)
	k.addRaw("dddd0003", store.Done, `{`+givenNotes+served+`}`, at, nil)
	k.addRaw("dddd0004", store.Failed, `{`+givenNotes+`}`, at, nil)
	k.addRaw("dddd0005", store.Done, `{`+givenNotes+served+`,"ReportOnly":true,"Written":"What was found."}`, at, map[string]any{"report_only": 1})
	// From before kamar kept what a task is given, one that has not started and one whose report is not one.
	k.addRaw("dddd0006", store.Done, `{"Rounds":[]}`, at, nil)
	k.addRaw("dddd0007", store.Backlog, "", at, nil)
	k.addRaw("dddd0008", store.Failed, "not a report", at, nil)
	short, limit, cents := "me/short.md|About short|preference|", "projects/backend/limit.md|About limit|pitfall|", "projects/backend/cents.md|About cents|decision|"
	for id, want := range map[string]struct {
		knew  string
		soFar bool
	}{
		"dddd0001": {short + "\n" + limit, true},
		"dddd0002": {short, true},
		"dddd0003": {cents + "helped\n" + limit + "confused\n" + short, false},
		"dddd0004": {short + "\n" + limit + "\n" + cents, false},
		"dddd0005": {cents + "helped\n" + limit + "confused\n" + short, false},
		"dddd0006": {"nothing", false},
		"dddd0007": {"nothing", false},
		"dddd0008": {"nothing", false},
	} {
		n, task := k.workNotes(id)
		if n.says() != want.knew || n != nil && n.SoFar != want.soFar {
			t.Errorf("%s knew\n%s\nwant\n%s", id, n.says(), want.knew)
		}
		if raw, _ := json.Marshal(task); strings.Contains(string(raw), "projects/backend") {
			t.Errorf("what get_task says of %s has the notes it was given: %s", id, raw)
		}
	}
	if n, _ := k.workNotes("dddd0003"); n.Knew[0].Why != "it held" || n.Knew[1].Why != "it is 200" {
		t.Errorf("why = %+v", n.Knew)
	}
}

func TestAWorkFollowsItsNotesWhereverTheyAre(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	k.addRaw("dddd0001", store.Done, `{`+givenNotes+`}`, historyNow.Add(-time.Hour), nil)
	if err := k.s.Store.SetLearned("dddd0001", []store.LearnedNote{{Name: "cents", Shelf: "backend", Outcome: store.NoteKept, Path: "projects/backend/cents.md", At: historyNow}}); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{"rename": `{"path":"projects/backend/limit.md","name":"rows an hour"}`, "delete": `{"path":"projects/backend/cents.md"}`} {
		if code, said := k.do("POST", "/api/wong/notes/"+path, body); code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, code, said)
		}
	}
	n, _ := k.workNotes("dddd0001")
	if want := "me/short.md|About short|preference|\nprojects/backend/rows-an-hour.md|About limit|pitfall|\n|About cents||"; n.says() != want {
		t.Errorf("knew\n%s\nwant\n%s", n.says(), want)
	}
	if l := n.Learned[0]; l.Path != "" || l.Title != "About cents" {
		t.Errorf("the one it learned that is gone = %+v", l)
	}
}

func TestAWorkLearnedANoteWhereAnotherWas(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	p, at := "projects/backend/cents.md", historyNow.Add(-time.Hour)
	k.file(p, "", "laptop", "push", at.Add(-time.Hour))
	k.file(p, brainNote("cents", "Prices go in euros", "pitfall", "Never in cents.", ""), "kamar", "note", at)
	k.addRaw("dddd0001", store.Done, `{"Rounds":[]}`, at.Add(-time.Hour), nil)
	if err := k.s.Store.SetLearned("dddd0001", []store.LearnedNote{{Name: "cents", Outcome: store.NoteKept, Path: p, At: at.Add(-5 * time.Second)}}); err != nil {
		t.Fatal(err)
	}
	if n, _ := k.workNotes("dddd0001"); n.Learned[0].Path != p || n.Learned[0].Title != "Prices go in euros" || n.Learned[0].Changed {
		t.Errorf("learned %+v", n.Learned[0])
	}
}

func TestAWorkSaysWhatItLearned(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	at := historyNow
	learned := []store.LearnedNote{
		{Name: "limit", Description: "As the task said it", Outcome: store.NoteKept, Path: "projects/backend/limit.md", At: historyNow.Add(200 * time.Millisecond)},
		{Name: "people", Description: "Who else to ask", Outcome: store.NoteAccepted, Path: "projects/frontend/people.md", At: at},
		{Name: "seen", Description: "Seen already", Outcome: store.NoteDropped, Reason: "trivial", Why: "anyone sees it", At: at},
		{Name: "odd", Outcome: store.NoteDropped, Reason: "from-the-future", Why: "A reason of another version", At: at},
		{Name: "taste", Description: "Blue is better", Outcome: store.NoteWaiting, Reason: "preference", At: at},
	}
	for _, id := range []string{"dddd0001", "dddd0002"} {
		k.addRaw(id, map[string]store.State{"dddd0001": store.Done, "dddd0002": store.Failed}[id], `{"Rounds":[]}`, historyNow.Add(-time.Hour), nil)
		if err := k.s.Store.SetLearned(id, learned); err != nil {
			t.Fatal(err)
		}
		n, _ := k.workNotes(id)
		var got []string
		for _, l := range n.Learned {
			got = append(got, fmt.Sprintf("%s|%s|%s|%s|%s|%v|%v", l.Path, l.Title, l.Kind, l.Outcome, l.Reason, l.Changed, l.ForUser))
		}
		want := strings.Join([]string{
			"projects/backend/limit.md|About limit|pitfall|kept||false|false",
			"projects/frontend/people.md|About people|other|accepted||true|false",
			"|Seen already||dropped|trivial|false|false",
			"|odd||dropped|from-the-future|false|false",
			"|Blue is better||waiting|preference|false|false",
		}, "\n")
		if strings.Join(got, "\n") != want || len(n.Knew) != 0 || n.Learned[3].Why != "A reason of another version" {
			t.Errorf("%s learned\n%s\nwant\n%s", id, strings.Join(got, "\n"), want)
		}
	}
	// With the review of the notes off, what waits is for the user to decide.
	off := false
	if err := k.s.Config.Update(func(c *config.Config) error { c.ReviewNotes = &off; return nil }); err != nil {
		t.Fatal(err)
	}
	if n, _ := k.workNotes("dddd0001"); !n.Learned[4].ForUser {
		t.Errorf("it waits for the user = %+v", n.Learned[4])
	}
}

func TestAWorkSaysWhatCameOfTheNotesKamarPassedOver(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	k.note("projects/backend/gone.md", "pitfall", "It was deleted before.", "", 3)
	k.file("projects/backend/gone.md", "", "laptop", "push", historyNow.AddDate(0, 0, -2))
	k.note("projects/backend/later.md", "pitfall", "It came after.", "", 0)
	says := func(id string) string {
		n, _ := k.workNotes(id)
		var out []string
		for _, l := range n.Learned {
			out = append(out, fmt.Sprintf("%s|%s|%s", l.Title, l.Outcome, l.Reason))
		}
		return strings.Join(out, " ")
	}
	lesson := func(name, more string) string {
		return fmt.Sprintf(`{"name":%q,"description":%q,"kind":"pitfall","body":"B."%s}`, name, name, more)
	}
	hourAgo := historyNow.Add(-time.Hour)
	k.addRaw("dddd0011", store.Done, `{"Learned":[`+lesson("cents", "")+`]}`, hourAgo, nil)
	if got := says("dddd0011"); got != "cents|dropped|ya-en-cerebro" {
		t.Errorf("the only note of a work, whose name the brain had = %s", got)
	}
	// One of another project, one deleted by then, one the brain was given after and one of the user's preferences.
	k.addRaw("dddd0012", store.Failed, `{"Learned":[`+strings.Join([]string{lesson("words", ""), lesson("gone", ""), lesson("later", ""), lesson("short", `,"everywhere":true`)}, ",")+`]}`, hourAgo, nil)
	if got := says("dddd0012"); got != "words|dropped| gone|dropped| About later|accepted| short|dropped|ya-en-cerebro" {
		t.Errorf("the notes kamar said nothing of = %s", got)
	}
	// What the reviewer said of one stays, and so does what kamar settled.
	k.addRaw("dddd0013", store.Done, `{"Learned":[`+lesson("cents", "")+","+lesson("trap", "")+","+lesson("limit", "")+`],"NoteVerdicts":[{"name":"trap","keep":false,"reason":"trivial"},{"name":"cents","keep":true}]}`, hourAgo, nil)
	if err := k.s.Store.SetLearned("dddd0013", []store.LearnedNote{{Name: "limit", Shelf: "backend", Outcome: store.NoteKept, Path: "projects/backend/limit.md", At: hourAgo}}); err != nil {
		t.Fatal(err)
	}
	if got := says("dddd0013"); got != "About limit|kept| cents|dropped|ya-en-cerebro trap|dropped|trivial" {
		t.Errorf("beside one kamar settled = %s", got)
	}
	// One that has just ended, or goes on, is still to be settled.
	k.addRaw("dddd0014", store.Done, `{"Learned":[`+lesson("cents", "")+`]}`, historyNow.Add(-2*time.Minute-10*time.Second), nil)
	k.addRaw("dddd0015", store.Running, `{"Learned":[`+lesson("cents", "")+`]}`, hourAgo, nil)
	for _, id := range []string{"dddd0014", "dddd0015"} {
		if got := says(id); got != "cents|proposed|" {
			t.Errorf("%s, before kamar settles it = %s", id, got)
		}
	}
}

// Before kamar wrote down what came of each note, all of them waited for the user on a proposal.
func TestAWorkSaysWhatTheUserDecidedOfItsNotesBeforeKamarWroteItDown(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	ended, decided := historyNow.Add(-50*time.Hour), historyNow.Add(-26*time.Hour)
	propose := func(task string, state store.ProposalState, at time.Time, items ...store.Item) string {
		t.Helper()
		p, err := k.s.Store.Propose(store.Proposal{Task: task, Why: "What it learned", Items: items})
		if err != nil {
			t.Fatal(err)
		}
		if state == store.Pending {
			return p.ID
		}
		if _, err := k.s.Store.DB().Exec(`UPDATE proposals SET state = ?, created_at = ?, decided_at = ? WHERE id = ?`, state, at.UTC().Format(time.RFC3339), at.UTC().Format(time.RFC3339), p.ID); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	item := func(name, outcome string) store.Item {
		return store.Item{Kind: store.ItemNote, Shelf: "backend", Note: brainNote(name, "About "+name, "pitfall", "B.", ""), Task: name + ": About " + name,
			Kept: outcome != "", Outcome: outcome}
	}
	var lessons []string
	for _, name := range []string{"taken", "moved", "turned-down", "still-waits", "not-written", "no-word", "folded"} {
		lessons = append(lessons, fmt.Sprintf(`{"name":%q,"description":"About %s","kind":"pitfall","body":"B."}`, name, name))
	}
	k.addRaw("dddd0021", store.Done, `{"Learned":[`+strings.Join(lessons, ",")+`]}`, ended, nil)
	k.addRaw("dddd0022", store.Done, `{"Learned":[`+lessons[0]+`]}`, ended, nil)
	// The proposal another took the place of says nothing.
	propose("dddd0021", store.Superseded, decided, item("taken", ""), item("no-word", ""))
	propose("dddd0021", store.Approved, decided, item("taken", "wrote the note projects/backend/taken.md"), item("moved", "wrote the note projects/backend/moved.md"),
		item("turned-down", ""), item("not-written", "not written: it looks like a secret"),
		// One that went into a note the brain had, which keeps its name.
		store.Item{Kind: store.ItemNote, Path: "projects/frontend/people.md", Note: brainNote("people", "About people", "reference", "B.", ""), Task: "folded: About folded", Kept: true, Outcome: "rewrote the note projects/frontend/people.md"})
	propose("dddd0021", store.Pending, time.Time{}, item("still-waits", ""))
	for _, name := range []string{"taken", "moved"} {
		k.file("projects/backend/"+name+".md", brainNote(name, "About "+name, "pitfall", "B.", ""), "Strange", "", decided.Add(time.Second))
	}
	k.file("projects/backend/moved.md", "", "laptop", "push", historyNow.AddDate(0, 0, -1))
	n, _ := k.workNotes("dddd0021")
	got := map[string]string{}
	for _, l := range n.Learned {
		got[l.Title] = fmt.Sprintf("%s|%s|%s|%t", l.Path, l.Outcome, l.Reason, l.Changed)
	}
	for title, want := range map[string]string{
		"About taken":       "projects/backend/taken.md|accepted||false",
		"About moved":       "|accepted||false",
		"About turned-down": "|rejected||false",
		"About still-waits": "|waiting||false",
		"About not-written": "|dropped|checks|false",
		"About no-word":     "|dropped||false",
		"About people":      "projects/frontend/people.md|accepted||true",
	} {
		if got[title] != want {
			t.Errorf("%s = %q, want %q", title, got[title], want)
		}
	}
	// With no proposal that names the task, the brain says it: the note came to its shelf after the task ended.
	if n, _ := k.workNotes("dddd0022"); len(n.Learned) != 1 || n.Learned[0].Outcome != store.NoteAccepted || n.Learned[0].Path != "projects/backend/taken.md" {
		t.Errorf("a note the brain got after = %+v", n.Learned)
	}
	// A proposal of another task that proposed the same notes took the place of this one's: it says what came of them.
	k.addRaw("dddd0023", store.Done, `{"Learned":[`+strings.Join(lessons[1:4], ",")+`]}`, ended, nil)
	propose("dddd0023", store.Superseded, decided, item("turned-down", ""), item("still-waits", ""))
	propose("dddd0021", store.Rejected, decided, item("turned-down", ""))
	propose("dddd0022", store.Pending, time.Time{}, item("still-waits", ""))
	n, _ = k.workNotes("dddd0023")
	var said []string
	for _, l := range n.Learned {
		said = append(said, l.Title+"|"+l.Outcome)
	}
	if got := strings.Join(said, " "); got != "About moved|accepted About turned-down|rejected About still-waits|waiting" {
		t.Errorf("the notes another task proposed too = %s", got)
	}
	// So it does of one kamar wrote down as waiting, on the proposal that gave way.
	k.addRaw("dddd0024", store.Done, `{"Learned":[`+strings.Join(lessons[:4], ",")+`]}`, ended, nil)
	var waiting []store.LearnedNote
	for _, name := range []string{"taken", "moved", "turned-down", "still-waits"} {
		waiting = append(waiting, store.LearnedNote{Name: name, Description: "About " + name, Shelf: "backend", Outcome: store.NoteWaiting, Reason: store.WaitsUnreviewed, At: ended})
	}
	if err := k.s.Store.SetLearned("dddd0024", waiting); err != nil {
		t.Fatal(err)
	}
	dropped := item("moved", "")
	dropped.Outcome = "dropped by the reviewer of the notes: trivial: anyone sees it"
	propose("dddd0024", store.Superseded, decided, item("taken", ""), item("moved", ""), item("turned-down", ""))
	propose("dddd0021", store.Approved, decided, item("taken", "wrote the note projects/backend/taken.md"), item("turned-down", ""))
	propose("dddd0021", store.Superseded, decided, dropped)
	n, _ = k.workNotes("dddd0024")
	said = nil
	for _, l := range n.Learned {
		said = append(said, strings.Join([]string{l.Title, l.Outcome, l.Reason, l.Path}, "|"))
	}
	if got := strings.Join(said, " "); got != "About taken|accepted||projects/backend/taken.md About moved|dropped|trivial| About turned-down|rejected|| About still-waits|waiting|not-reviewed|" {
		t.Errorf("the notes that waited where another task's took their place = %s", got)
	}
}

// Another task that repeats some of the notes of a proposal that waits takes only those from it, and the proposal says
// nothing of them any more.
func TestAWorkSaysWhatCameOfTheNotesThatAnotherTookFromItsProposal(t *testing.T) {
	for _, before := range []bool{false, true} {
		k := setupBrain(t)
		k.fill()
		st := k.s.Store
		ended := historyNow.Add(-50 * time.Hour)
		propose := func(task string, names ...string) store.Proposal {
			t.Helper()
			var items []store.Item
			for _, name := range names {
				items = append(items, store.Item{Kind: store.ItemNote, Shelf: "backend", Note: brainNote(name, "About "+name, "pitfall", "B.", ""), Task: name + ": About " + name})
			}
			p, err := st.Propose(store.Proposal{Task: task, Why: "What it learned", Items: items})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.DB().Exec(`UPDATE proposals SET created_at = ? WHERE id = ?`, ended.UTC().Format(time.RFC3339), p.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := st.Prune(func(o store.Proposal, i int) (string, bool) {
				return p.ID, o.ID != p.ID && slices.ContainsFunc(items, func(it store.Item) bool { return it.Task == o.Items[i].Task })
			}); err != nil {
				t.Fatal(err)
			}
			return p
		}
		names := []string{"kept", "reviewed", "archived", "renamed", "trivial", "unwritten", "refused", "put-away", "fixed", "its-own"}
		var lessons []string
		for _, name := range names {
			lessons = append(lessons, fmt.Sprintf(`{"name":%q,"description":"About %s","kind":"pitfall","body":"B."}`, name, name))
		}
		k.addRaw("dddd0031", store.Done, `{"Learned":[`+strings.Join(lessons, ",")+`]}`, ended, nil)
		first := propose("dddd0031", names...)
		if !before {
			var waiting []store.LearnedNote
			for _, name := range names {
				waiting = append(waiting, store.LearnedNote{Name: name, Description: "About " + name, Shelf: "backend", Outcome: store.NoteWaiting,
					Reason: store.WaitsUnreviewed, Proposal: first.ID, At: ended})
			}
			if err := st.SetLearned("dddd0031", waiting); err != nil {
				t.Fatal(err)
			}
		}
		says := func() string {
			t.Helper()
			n, _ := k.workNotes("dddd0031")
			var out []string
			for _, l := range n.Learned {
				reason := l.Reason
				if l.Outcome == store.NoteWaiting {
					reason = ""
				}
				if l.Changed {
					reason += "changed"
				}
				if l.Path != "" {
					reason += "linked"
				}
				out = append(out, strings.Join([]string{strings.TrimPrefix(l.Title, "About "), l.Outcome, reason, l.Why}, "|"))
			}
			return strings.Join(out, " ")
		}
		second := propose("dddd0032", "kept", "reviewed", "archived", "renamed", "trivial", "unwritten", "refused", "of-the-second")
		if p, _ := st.GetProposal(first.ID); p.State != store.Pending || p.ReplacedBy != "" || len(p.Items) != 3 {
			t.Fatalf("the proposal that lost some of its notes = %+v", p)
		}
		if got := says(); got != "kept|waiting|| reviewed|waiting|| archived|waiting|| renamed|waiting|| trivial|waiting|| unwritten|waiting|| refused|waiting|| put-away|waiting|| fixed|waiting|| its-own|waiting||" {
			t.Errorf("before %t, while all wait = %s", before, got)
		}
		// The reviewer of the notes drops one of the second proposal and keeps three, once it wrote each where another note had
		// been, deleted, archived or renamed since, and the user decides the others.
		k.file("projects/backend/reviewed.md", brainNote("reviewed", "About the one before", "pitfall", "Old.", ""), "laptop", "push", ended.Add(-9*time.Hour))
		k.file("projects/backend/reviewed.md", "", "laptop", "push", ended.Add(-8*time.Hour))
		k.file("projects/backend/reviewed.md", brainNote("reviewed", "About reviewed", "pitfall", "B.", ""), "reviewer", "reviewed", ended.Add(2*time.Hour))
		for name, to := range map[string]string{"archived": "projects/backend/archive/archived.md", "renamed": "projects/backend/of-before.md"} {
			from, before := "projects/backend/"+name+".md", brainNote(name, "About the "+name+" before", "pitfall", "Old, "+name+".", "")
			k.file(from, before, "laptop", "push", ended.Add(-9*time.Hour))
			k.file(from, "", "laptop", "rename:"+name, ended.Add(-8*time.Hour))
			k.file(to, before, "laptop", "rename:"+name, ended.Add(-8*time.Hour))
			k.file(from, brainNote(name, "About "+name, "pitfall", "B.", ""), "reviewer", "reviewed", ended.Add(2*time.Hour))
		}
		if err := st.SettleItems(second.ID, func(it store.Item) (store.Item, bool) {
			if name, _, _ := strings.Cut(it.Task, ": "); slices.Contains([]string{"reviewed", "archived", "renamed"}, name) {
				it.Kept, it.Outcome = true, "wrote the note projects/backend/"+name+".md"
				return it, true
			}
			it.Outcome = "dropped by the reviewer of the notes: trivial: anyone sees it"
			return it, strings.HasPrefix(it.Task, "trivial: ")
		}); err != nil {
			t.Fatal(err)
		}
		left, err := st.GetProposal(second.ID)
		if err != nil || len(left.Items) != 4 {
			t.Fatalf("what is left of the second proposal = %+v, %v", left, err)
		}
		left.Items[0].Kept, left.Items[0].Outcome = true, "wrote the note projects/backend/kept.md"
		left.Items[1].Kept, left.Items[1].Outcome = true, "not written: the note changed since this was proposed"
		if err := st.SetItems(second.ID, left.Items); err != nil {
			t.Fatal(err)
		}
		if err := st.Decide(second.ID, store.Approved); err != nil {
			t.Fatal(err)
		}
		k.file("projects/backend/kept.md", brainNote("kept", "About kept", "pitfall", "B.", ""), "Strange", "", historyNow.Add(-26*time.Hour))
		// What others propose of the same note later is not of this task's.
		if err := st.Decide(propose("dddd0033", "kept", "refused").ID, store.Rejected); err != nil {
			t.Fatal(err)
		}
		// kamar's own upkeep of the brain archives one and fixes another, which is not what this work learned.
		put, err := st.Propose(store.Proposal{Why: "Tidy", Items: []store.Item{
			{Kind: store.ItemNote, Path: "projects/backend/put-away.md", Archive: true, Kept: true, Outcome: "archived the note projects/backend/put-away.md as archive/put-away.md"},
			{Kind: store.ItemNote, Path: "projects/backend/fixed.md", Kept: true, Outcome: "rewrote the note projects/backend/fixed.md"}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(st.SetItems(first.ID, first.Items[len(names)-1:]), st.Decide(put.ID, store.Approved)); err != nil {
			t.Fatal(err)
		}
		if got := says(); got != "kept|accepted|linked| reviewed|kept|linked| archived|kept|linked| renamed|kept|linked| trivial|dropped|trivial|anyone sees it unwritten|dropped|checks|the note changed since this was proposed refused|rejected|| put-away|dropped|replaced|another proposal on that note took its place fixed|dropped|replaced|another proposal on that note took its place its-own|waiting||" {
			t.Errorf("before %t, once decided = %s", before, got)
		}
	}
}
