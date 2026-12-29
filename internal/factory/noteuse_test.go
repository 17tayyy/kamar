package factory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/noteuse"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory/notemarks"
	"github.com/17tayyy/kamar/internal/store"
)

func TestWhatLearnAndTheReviewerSayOfTheNotesReachTheirUtility(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "learned", `{"notes":[],"notes_used":[`+
		`{"path":"projects/demo/retry-budget.md","verdict":"helped","why":"kept the retries in one budget"},`+
		`{"path":"old-queue","verdict":"confused","why":"it names a queue that is gone"},`+
		`{"path":"projects/demo/nobody-gave-it.md","verdict":"helped"},`+
		`{"path":"projects/demo/pager.md","verdict":"wonderful"}]}`)
	fk.set(t, "verdict-1", `{"summary":"One thing.","findings":[{"file":"work.txt","severity":"minor",`+
		`"problem":"the retries do not share one budget","note":"pager"}]}`)
	f := fk.factory(t, true)
	f.Learn = func() bool { return true }
	paths := []string{"projects/demo/retry-budget.md", "projects/demo/old-queue.md", "projects/demo/pager.md"}
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", NotePaths: paths,
		Notes: "### retry-budget (pitfall)\nRetries share one budget.\n\n### old-queue (decision)\nJobs go through the old queue.\n\n### pager (pitfall)\nPage once.\n"})
	if err != nil {
		t.Fatal(err)
	}
	var learn, review string
	for i := 1; ; i++ {
		p, err := readState(fk, i)
		if err != nil {
			break
		}
		if strings.Contains(p, "The work is over") {
			learn = p
		} else if review == "" && strings.Contains(p, "conventions of the user's") {
			review = p
		}
	}
	for _, p := range paths {
		if !strings.Contains(learn, "- "+strings.TrimSuffix(filepath.Base(p), ".md")+" ("+p+")") {
			t.Errorf("the learn run was not told it got %s:\n%s", p, learn)
		}
	}
	if !strings.Contains(learn, "notes_used") || !strings.Contains(review, "put that note's name in the finding's note") {
		t.Errorf("learn and the reviewer were not asked to mark the notes:\n%s\n---\n%s", learn, review)
	}
	want := []noteuse.Served{{Path: "projects/demo/retry-budget.md", Verdict: "helped", Why: "kept the retries in one budget"},
		{Path: "projects/demo/old-queue.md", Verdict: "confused", Why: "it names a queue that is gone"}}
	if len(r.Served) != len(want) || r.Served[0] != want[0] || r.Served[1] != want[1] {
		t.Errorf("served = %+v, want %+v", r.Served, want)
	}
	if r.Rounds[0].Review == nil || len(r.Rounds[0].Review.Findings) != 1 || r.Rounds[0].Review.Findings[0].Note != "pager" {
		t.Fatalf("the reviewer's finding lost its note: %+v", r.Rounds[0].Review)
	}

	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, p := range paths {
		name := strings.TrimSuffix(filepath.Base(p), ".md")
		if _, err := st.PutBrain(p, []byte("---\nname: "+name+"\ndescription: about "+name+"\nkind: pitfall\n---\n\nBody.\n"), "", "test", "test"); err != nil {
			t.Fatal(err)
		}
	}
	task, err := st.Add(store.Task{Source: src, Text: "Add work.txt", State: store.Queued})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(r)
	if err := st.Finish(task.ID, store.Done, data, ""); err != nil {
		t.Fatal(err)
	}
	of, err := notemarks.Load(st, config.NoteUse{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	helped, confused, repeated := of["projects/demo/retry-budget.md"], of["projects/demo/old-queue.md"], of["projects/demo/pager.md"]
	if helped == nil || helped.Shown < 0.99 || helped.Helped < 0.99 || helped.Score <= 0 {
		t.Errorf("the note that helped: %+v", helped)
	}
	if confused == nil || confused.Confused < 0.99 || !confused.Confuses() || confused.Score >= 0 || confused.Why != "it names a queue that is gone" || confused.Task != task.ID {
		t.Errorf("the note that confused: %+v", confused)
	}
	if repeated == nil || repeated.Repeated < 0.99 || repeated.Helped != 0 {
		t.Errorf("the note the reviewer repeated: %+v", repeated)
	}
	if of["projects/demo/nobody-gave-it.md"] != nil {
		t.Error("a verdict on a note the task was not given counted")
	}
}

// readState is the n-th prompt the fake read, or an error once there is none.
func readState(fk fake, n int) (string, error) {
	data, err := os.ReadFile(filepath.Join(fk.state, "prompt-"+strconv.Itoa(n)))
	if err != nil {
		return "", err
	}
	return promptText(data), nil
}

func TestServedKeepsOneVerdictForEachNoteGiven(t *testing.T) {
	given := []string{"projects/demo/a.md", "me/b.md"}
	reply := "Done.\n```json\n" + `{"notes":[],"notes_used":[{"path":"a","verdict":"unused","why":" not needed "},` +
		`{"path":"projects/demo/a.md","verdict":"helped"},{"path":"me/b.md","verdict":"confused"},{"path":"c","verdict":"helped"}]}` + "\n```"
	got := servedIn(reply, given)
	if len(got) != 2 || got[0] != (noteuse.Served{Path: "projects/demo/a.md", Verdict: "unused", Why: "not needed"}) ||
		got[1] != (noteuse.Served{Path: "me/b.md", Verdict: "confused"}) {
		t.Errorf("servedIn = %+v", got)
	}
	if servedIn(reply, nil) != nil || servedIn("no json", given) != nil {
		t.Error("a reply with nothing to judge gave verdicts")
	}
	if n := lessonsIn(reply, 3); len(n) != 0 {
		t.Errorf("the notes of a reply with verdicts: %+v", n)
	}
}
