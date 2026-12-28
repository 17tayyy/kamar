package factory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/memory"
)

const threeNotes = `{"notes":[` +
	`{"name":"work-file","description":"work.txt only grows","kind":"pitfall","body":"Append, never rewrite."},` +
	`{"name":"work-log","description":"work.txt is a log","kind":"pitfall","body":"It says what each run did."},` +
	`{"name":"no-mocks","description":"The user wants no mocks","kind":"preference","body":"Real services.","everywhere":true}]}`

func TestAReviewerJudgesTheNotesOfTheProjectAgainstTheCodeAndTheBrain(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "learned", threeNotes)
	fk.set(t, "verdicts", `{"verdicts":[{"name":"work-file","keep":true,"why":"True in work.txt and nowhere else."},`+
		`{"name":"work-log","keep":false,"reason":"ya-en-cerebro","why":"projects/x/work.md says it."},`+
		`{"name":"no-mocks","keep":true,"why":"not asked"},{"name":"work-file","keep":false,"reason":"falsa","why":"twice"}]}`)
	f := fk.factory(t, false)
	f.Learn = func() bool { return true }
	f.ReviewNotes = func() bool { return true }
	brain := map[string]string{"projects/x/work.md": "---\nname: work\n---\nwork.txt is a log.\n", "waiting/other.md": "---\nname: other\n---\nWaits.\n"}
	words := map[string]string{"projects/x/work.md": "it has one line.", "projects/x/archive/old-log.md": "it was never a log.", "me/tone.md": "be brief."}
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Brain: brain, NoteWords: words})
	if err != nil {
		t.Fatal(err)
	}
	if fk.get(t, "count") != "4\n" {
		t.Fatalf("runs = %s, want the agent, the pull request's title and description, learn and the reviewer of the notes", fk.get(t, "count"))
	}
	prompt, args := fk.get(t, "prompt-4"), fk.get(t, "args-4")
	if !strings.Contains(prompt, `"work-file"`) || !strings.Contains(prompt, `"work-log"`) || strings.Contains(prompt, `"no-mocks"`) {
		t.Errorf("the reviewer of the notes judges those of the project, not the user's preferences:\n%s", prompt)
	}
	for _, want := range []string{"ya-en-docs", "CLAUDE.md", "AGENTS.md", ".claude/skills", "waiting"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	if !strings.Contains(prompt, "The note at projects/x/work.md: it has one line.") || !strings.Contains(prompt, "The note at projects/x/archive/old-log.md: it was never a log.") ||
		strings.Contains(prompt, "be brief.") {
		t.Errorf("what the user said of the project's notes, in the archive too, and not of their own:\n%s", prompt)
	}
	if strings.Contains(args, "--resume") || strings.Contains(args, "Edit") || strings.Contains(args, "Write") ||
		!strings.Contains(args, "--setting-sources\nuser\n") || !strings.Contains(args, "Bash(git log *)") || strings.Contains(args, "curl") {
		t.Errorf("the reviewer of the notes does not run apart, reading only:\n%s", args)
	}
	got := fk.get(t, "brain-4")
	if !strings.Contains(got, "== ./projects/x/work.md\n") || !strings.Contains(got, "work.txt is a log.") || !strings.Contains(got, "== ./waiting/other.md\n") {
		t.Errorf("the reviewer did not get the brain of the shelf and the notes that wait:\n%s", got)
	}
	if entries, _ := os.ReadDir(filepath.Join(f.Data, "notes-brain")); len(entries) != 0 {
		t.Errorf("the copy of the brain outlived the review: %v", entries)
	}
	want := []memory.NoteVerdict{{Name: "work-file", Keep: true, Why: "True in work.txt and nowhere else."},
		{Name: "work-log", Reason: "ya-en-cerebro", Why: "projects/x/work.md says it."}}
	if !slices.Equal(r.NoteVerdicts, want) || r.NoteReview == nil || len(r.Learned) != 3 {
		t.Errorf("verdicts = %+v, want %+v", r.NoteVerdicts, want)
	}
	if spent := Spent(&r); spent[r.NoteReview] != r.NoteReview.CostUSD {
		t.Errorf("the reviewer of the notes is not counted on its own: %v", spent)
	}
}

func TestNoReviewerOfTheNotesWhenTheSettingIsOffOrNothingIsTheProjects(t *testing.T) {
	for _, c := range []struct {
		name, learned string
		on            bool
	}{
		{"the setting off", threeNotes, false},
		{"only preferences", `{"notes":[{"name":"no-mocks","description":"d","kind":"preference","body":"b","everywhere":true}]}`, true},
		{"no notes", `{"notes":[]}`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			fk := newFake(t)
			fk.set(t, "learned", c.learned)
			fk.set(t, "verdicts", `{"verdicts":[{"name":"work-file","keep":true,"why":"x"}]}`)
			f := fk.factory(t, false)
			f.Learn = func() bool { return true }
			f.ReviewNotes = func() bool { return c.on }
			r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
			if err != nil {
				t.Fatal(err)
			}
			// The agent, the pull request's title and description, and learn.
			if fk.get(t, "count") != "3\n" || r.NoteReview != nil || r.NoteVerdicts != nil {
				t.Errorf("a reviewer of the notes ran: %s runs, %+v", fk.get(t, "count"), r.NoteVerdicts)
			}
		})
	}
}

func TestWhatTheReviewerOfTheNotesChangesIsUndone(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "learned", threeNotes)
	fk.set(t, "tamper-notes", "")
	f := fk.factory(t, false)
	f.Learn = func() bool { return true }
	f.ReviewNotes = func() bool { return true }
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree.Dir, "notes-tampered.txt")); !os.IsNotExist(err) {
		t.Errorf("the file the reviewer of the notes left is still there: %v", err)
	}
}

func TestVerdictsKeepOnePerNoteWithAReasonTheyMayGive(t *testing.T) {
	notes := []memory.Lesson{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	got := verdictsIn(json.RawMessage(`{"verdicts":[{"name":"a","keep":true,"reason":"falsa","why":"ok"},{"name":"b","keep":false,"reason":"meh"},`+
		`{"name":"c","keep":false,"reason":"trivial","why":"only here"},{"name":"z","keep":true},{"name":"a","keep":false,"reason":"falsa"}]}`), notes)
	want := []memory.NoteVerdict{{Name: "a", Keep: true, Why: "ok"}, {Name: "c", Reason: "trivial", Why: "only here"}}
	if !slices.Equal(got, want) {
		t.Errorf("verdictsIn = %+v, want %+v", got, want)
	}
}

func TestLearnOffersAFixBeforeANote(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "learned", `{"checks":[{"title":" A lint for work.txt ","body":"It was rewritten twice.","note":"work"},{"title":"","body":"No title."},{"title":"No body"}],"notes":[`+
		`{"name":"work-lies","description":"work.txt says done too early","kind":"pitfall","body":"Read the log.","defect":{"title":"Say done once it is","body":"work.txt says it first."}},`+
		`{"name":"no-mocks","description":"The user wants no mocks","kind":"preference","body":"Real services.","everywhere":true,"defect":{"title":"Not one","body":"x"}},`+
		`{"name":"work-file","description":"work.txt only grows","kind":"pitfall","body":"Append.","defect":{"title":" ","body":"x"}}]}`)
	fk.set(t, "verdicts", `{"verdicts":[{"name":"work-lies","keep":false,"reason":"defecto","why":"It does.","issue":{"title":"Say done last","body":"It says it first."}},`+
		`{"name":"work-file","keep":true,"why":"True.","issue":{"title":"Not asked","body":"x"}}]}`)
	f := fk.factory(t, false)
	f.Learn = func() bool { return true }
	f.ReviewNotes = func() bool { return true }
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []memory.Fix{{Title: "A lint for work.txt", Body: "It was rewritten twice.", Note: "work"}}; !slices.Equal(r.Checks, want) {
		t.Errorf("checks = %+v, want %+v", r.Checks, want)
	}
	if len(r.Learned) != 3 || r.Learned[0].Defect == nil || r.Learned[0].Defect.Title != "Say done once it is" || r.Learned[1].Defect != nil || r.Learned[2].Defect != nil {
		t.Errorf("learned = %+v", r.Learned)
	}
	if len(r.NoteVerdicts) != 2 || r.NoteVerdicts[0].Reason != memory.Defect || r.NoteVerdicts[0].Issue == nil || r.NoteVerdicts[0].Issue.Title != "Say done last" || r.NoteVerdicts[1].Issue != nil {
		t.Errorf("verdicts = %+v", r.NoteVerdicts)
	}
	learn, review := fk.get(t, "prompt-3"), fk.get(t, "prompt-4")
	if check, note := strings.Index(learn, "a check, in checks"), strings.Index(learn, "3. A note, for what fits neither"); check < 0 || note < check || !strings.Contains(learn, `"defect"`) {
		t.Errorf("learn is not told to offer a fix first:\n%s", learn)
	}
	if !strings.Contains(learn, "A limit of something outside it that this task met for the first time is no such mistake") {
		t.Errorf("learn is not told that an outside limit goes in a note:\n%s", learn)
	}
	if !strings.Contains(review, "- defecto: ") {
		t.Errorf("the reviewer of the notes is not told of defects:\n%s", review)
	}
}
