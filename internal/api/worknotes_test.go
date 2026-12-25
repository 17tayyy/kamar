package api

import (
	"encoding/json"
	"fmt"
	"net/http"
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
	// One kamar passed over as it settled the others was not kept; with none settled yet, it is still proposed.
	k.addRaw("dddd0003", store.Done, `{"Learned":[{"name":"limit","description":"The limit again"},{"name":"cents","description":"The cents again"}]}`, historyNow.Add(-time.Hour), nil)
	if n, _ := k.workNotes("dddd0003"); len(n.Learned) != 2 || n.Learned[0].Outcome != "proposed" || n.Learned[1].Outcome != "proposed" {
		t.Errorf("before kamar settles them = %+v", n.Learned)
	}
	if err := k.s.Store.SetLearned("dddd0003", learned[:1]); err != nil {
		t.Fatal(err)
	}
	if n, _ := k.workNotes("dddd0003"); len(n.Learned) != 2 || n.Learned[0].Outcome != store.NoteKept || n.Learned[1].Outcome != store.NoteDropped || n.Learned[1].Title != "The cents again" {
		t.Errorf("once kamar settled one and passed over the other = %+v", n.Learned)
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
