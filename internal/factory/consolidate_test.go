package factory

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/memory"
)

const retries = "---\nname: webhook-retries\ndescription: The payment provider retries a webhook until it gets a 200\nkind: pitfall\n" +
	"scope: project:demo\ntags: [payments]\nsources: [file:demo/webhooks.go]\n---\n\nAnswer 200 at once and do the work after, or the provider sends it again.\n"

const exports = "---\nname: csv-exports\ndescription: Exports write CSV with a BOM for spreadsheets\nkind: decision\n" +
	"scope: project:demo\ntags: [exports]\nsources: [file:demo/export.go]\n---\n\nSpreadsheets open UTF-8 right only with the BOM.\n"

func TestALessonAlmostLikeANoteIsProposedAsAnUpdateOfIt(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "learned", `{"notes":[{"name":"webhooks-retry","description":"The payment provider retries webhooks until it gets a 200",`+
		`"kind":"pitfall","body":"Answer 200 at once; the provider retries for three days.","sources":["file:demo/webhooks.go"],"tags":["payments"]},`+
		`{"name":"greeting-style","description":"Greetings end with an exclamation mark","kind":"decision","body":"So says the style guide.","sources":["file:demo/greet.sh"]}]}`)
	fk.set(t, "consolidated", `{"decisions":[{"name":"webhooks-retry","action":"update","target":"projects/demo/webhook-retries.md",`+
		`"note":{"name":"webhook-retries","description":"The payment provider retries a webhook for three days until it gets a 200","kind":"pitfall",`+
		`"body":"Answer 200 at once and do the work after: the provider retries for three days.","sources":["file:demo/retry.go"],"tags":["payments"]},`+
		`"why":"the brain has this note; it only adds how long"},{"name":"greeting-style","action":"add","why":"no note on greetings"}]}`)
	f := fk.factory(t, false)
	f.Learn = func() bool { return true }
	brain := map[string]string{"projects/demo/webhook-retries.md": retries, "projects/demo/csv-exports.md": exports,
		"waiting/webhooks-again.md": strings.ReplaceAll(retries, "webhook-retries", "webhooks-again")}
	words := map[string]string{"projects/demo/webhook-retries.md": "It is three days.\n", "projects/demo/archive/webhook-limits.md": "There is no limit."}
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Brain: brain, NoteWords: words})
	if err != nil {
		t.Fatal(err)
	}
	// The agent, the run that writes the pull request's title and description, learning, and then the weighing.
	weigh := fk.get(t, "prompt-4")
	if !strings.Contains(weigh, "## Your note webhooks-retry") || !strings.Contains(weigh, "### projects/demo/webhook-retries.md") ||
		strings.Contains(weigh, "waiting/") || !strings.Contains(fk.get(t, "args-4"), "--resume\nimpl-1\n") {
		t.Errorf("the run that weighs the lessons was told:\n%s", weigh)
	}
	if _, archive, _ := strings.Cut(weigh, "## What the user said of notes now in the archive"); !strings.Contains(archive, "The note at projects/demo/archive/webhook-limits.md: There is no limit.") ||
		strings.Contains(archive, "It is three days.") || strings.Count(weigh, "It is three days.") != 1 {
		t.Errorf("what the user said of the notes, beside each, and apart of those in the archive:\n%s", weigh)
	}
	if len(r.Learned) != 2 {
		t.Fatalf("learned = %+v", r.Learned)
	}
	up := r.Learned[0]
	if up.Action != memory.Update || up.Target != "projects/demo/webhook-retries.md" || up.Name != "webhook-retries" ||
		!strings.Contains(up.Body, "three days") || !slices.Equal(up.Sources, []string{"file:demo/retry.go", "file:demo/webhooks.go"}) {
		t.Errorf("the lesson almost like a note is not an update of it: %+v", up)
	}
	if add := r.Learned[1]; add.Action != "" || add.Target != "" || add.Name != "greeting-style" || strings.Contains(weigh, "greeting-style") {
		t.Errorf("a lesson no note is close to: %+v", add)
	}
	if r.Learn == nil || r.Learn.Turns != 1 {
		t.Errorf("the weighing did not count as learning's: %+v", r.Learn)
	}
}

func TestLessonsWithNoNoteCloseAreNotWeighed(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "learned", `{"notes":[{"name":"greeting-style","description":"Greetings end with an exclamation mark","kind":"decision","body":"So says the style guide.","sources":["file:demo/greet.sh"]}]}`)
	f := fk.factory(t, false)
	f.Learn = func() bool { return true }
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Brain: map[string]string{"projects/demo/webhook-retries.md": retries}})
	if err != nil {
		t.Fatal(err)
	}
	// The agent, the pull request's title and description, and learning: no weighing.
	if fk.get(t, "count") != "3\n" || len(r.Learned) != 1 || r.Learned[0].Action != "" {
		t.Errorf("a lesson no note is close to was weighed: %+v", r.Learned)
	}
}

func TestDecisionsKamarCannotTakeLeaveTheLessonToBeAdded(t *testing.T) {
	lessons := []memory.Lesson{{Name: "a", Description: "d", Kind: "pitfall", Body: "b"}, {Name: "b", Description: "d", Kind: "pitfall", Body: "b"},
		{Name: "c", Description: "d", Kind: "pitfall", Body: "b"}}
	closer := closestNotes(map[string]string{"projects/demo/webhook-retries.md": retries, "projects/demo/csv-exports.md": exports},
		[]memory.Lesson{{Name: "webhook", Body: "webhook provider retries"}, {Name: "csv", Body: "CSV exports BOM"}, {Name: "csv", Body: "CSV exports"}}, "demo")
	got := decided("```json\n"+`{"decisions":[`+
		`{"name":"a","action":"update","target":"projects/demo/csv-exports.md","note":{"name":"x","description":"d","kind":"pitfall","body":"b"}},`+
		`{"name":"b","action":"merge","target":"projects/demo/csv-exports.md","supersedes":["webhook-retries"],"note":{"name":"x","description":"","kind":"decision","body":"merged"}},`+
		`{"name":"c","action":"none","target":"csv-exports","why":"the brain says it"}]}`+"\n```", lessons, closer)
	if got[0].Action != "" || got[0].Target != "" {
		t.Errorf("an update of a note not among the closest: %+v", got[0])
	}
	if got[1].Action != memory.Update || got[1].Target != "projects/demo/csv-exports.md" || got[1].Description != "Exports write CSV with a BOM for spreadsheets" || got[1].Supersedes != nil {
		t.Errorf("a merge with no other close note to supersede: %+v", got[1])
	}
	if got[2].Action != memory.None || got[2].Target != "projects/demo/csv-exports.md" || got[2].Why != "the brain says it" {
		t.Errorf("a lesson the brain has: %+v", got[2])
	}
}

func TestAPreferenceIsWeighedAgainstTheUsersOwnNotes(t *testing.T) {
	prefs := "---\nname: no-mocks\ndescription: The user wants tests without mocks of the payment provider\nkind: preference\nscope: global\n---\n\nReal sandbox calls.\n"
	brain := map[string]string{"projects/demo/webhook-retries.md": retries, "me/no-mocks.md": prefs}
	lessons := []memory.Lesson{
		{Name: "sandbox-tests", Description: "Tests call the payment provider's sandbox, no mocks", Kind: "preference", Body: "No mocks of the payment provider.", Everywhere: true},
		{Name: "webhooks", Description: "The payment provider retries webhooks", Kind: "pitfall", Body: "Answer 200 at once."},
	}
	closer := closestNotes(brain, lessons, "demo")
	if len(closer[0]) != 1 || closer[0][0].path != "me/no-mocks.md" {
		t.Errorf("a preference is weighed against %+v, want the user's own notes only", closer[0])
	}
	if len(closer[1]) != 1 || closer[1][0].path != "projects/demo/webhook-retries.md" {
		t.Errorf("a lesson of the project is weighed against %+v, want the project's notes only", closer[1])
	}
	got := decided("```json\n"+`{"decisions":[{"name":"sandbox-tests","action":"update","target":"me/no-mocks.md",`+
		`"note":{"name":"no-mocks","description":"No mocks of the payment provider: its sandbox","kind":"preference","body":"Real sandbox calls, in every project."},"why":"same preference"}]}`+"\n```", lessons, closer)
	if got[0].Action != memory.Update || got[0].Target != "me/no-mocks.md" || !got[0].Everywhere {
		t.Errorf("the preference's update: %+v", got[0])
	}
}

func TestOnlyLearningGetsTheUsersOwnNotes(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "learned", `{"notes":[{"name":"sandbox-tests","description":"The user wants tests against the payment provider's sandbox, no mocks",`+
		`"kind":"preference","body":"No mocks of the payment provider.","everywhere":true},`+
		`{"name":"webhooks-retry","description":"The payment provider retries webhooks until it gets a 200","kind":"pitfall","body":"Answer 200 at once.","sources":["file:demo/webhooks.go"]}]}`)
	f := fk.factory(t, false)
	f.Learn = func() bool { return true }
	f.ReviewNotes = func() bool { return true }
	prefs := "---\nname: no-mocks\ndescription: The user wants tests without mocks of the payment provider\nkind: preference\nscope: global\n---\n\nPRIVATE-PREFERENCE sandbox calls.\n"
	if _, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Brain: map[string]string{"projects/demo/webhook-retries.md": retries},
		Preferences: map[string]string{"me/no-mocks.md": prefs}}); err != nil {
		t.Fatal(err)
	}
	// The agent, the pull request's title and description, learning, the weighing and the reviewer of the notes.
	if weigh := fk.get(t, "prompt-4"); !strings.Contains(weigh, "### me/no-mocks.md") || !strings.Contains(weigh, "### projects/demo/webhook-retries.md") {
		t.Errorf("learning did not weigh the preference against the user's own notes:\n%s", weigh)
	}
	if brain := fk.get(t, "brain-5"); strings.Contains(brain, "PRIVATE-PREFERENCE") || strings.Contains(brain, "me/") || !strings.Contains(brain, "webhook-retries") {
		t.Errorf("the reviewer of the notes got the user's own notes:\n%s", brain)
	}
	for i := 1; i <= 5; i++ {
		if i != 4 && strings.Contains(fk.get(t, fmt.Sprintf("prompt-%d", i)), "PRIVATE-PREFERENCE") {
			t.Errorf("run %d got the user's own notes", i)
		}
	}
}

func TestANoteTheRepositorySharesIsWeighedButNeverChanged(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "learned", `{"notes":[{"name":"webhooks-retry","description":"The payment provider retries webhooks until it gets a 200",`+
		`"kind":"pitfall","body":"Answer 200 at once; the provider retries for three days.","sources":["file:demo/webhooks.go"],"tags":["payments"]}]}`)
	fk.set(t, "consolidated", `{"decisions":[{"name":"webhooks-retry","action":"update","target":"projects/common/webhook-retries.md",`+
		`"note":{"name":"webhook-retries","description":"d","kind":"pitfall","body":"REWRITTEN"},"why":"it adds how long"}]}`)
	f := fk.factory(t, false)
	f.Learn = func() bool { return true }
	shared := strings.ReplaceAll(retries, "project:demo", "project:common")
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt", Shelves: []string{"demo", "common"},
		Brain: map[string]string{"projects/common/webhook-retries.md": shared, "projects/demo/csv-exports.md": exports}})
	if err != nil {
		t.Fatal(err)
	}
	if weigh := fk.get(t, "prompt-4"); !strings.Contains(weigh, "### projects/common/webhook-retries.md"+sharedMark) || strings.Contains(weigh, "csv-exports.md"+sharedMark) {
		t.Errorf("the run that weighs the lesson does not hear which note is shared:\n%s", weigh)
	}
	if len(r.Learned) != 1 || r.Learned[0].Action != memory.Add || r.Learned[0].Target != "" || r.Learned[0].Name != "webhooks-retry" ||
		strings.Contains(r.Learned[0].Body, "REWRITTEN") {
		t.Errorf("a lesson that would change a shared note = %+v, want it added as it was", r.Learned)
	}
}

func TestANoteTheAgentIsNotShownWholeIsNotWrittenAgain(t *testing.T) {
	sized := func(size int) string {
		head := "---\nname: webhook-retries\ndescription: Webhook retries\nkind: pitfall\nscope: project:demo\n---\n\nWebhook retries.\n"
		return head + strings.Repeat("x", size-len(head))
	}
	lessons := []memory.Lesson{{Name: "webhooks", Description: "Webhook retries wait", Kind: "pitfall", Body: "Webhook retries wait."}}
	answer := "```json\n" + `{"decisions":[{"name":"webhooks","action":"update","target":"projects/demo/webhook-retries.md","note":{"name":"webhook-retries",` +
		`"description":"Both","kind":"pitfall","body":"Both."},"why":"same"}]}` + "\n```"
	for size, action := range map[int]string{memory.WholeNote: memory.Update, memory.WholeNote + 1: ""} {
		closer := closestNotes(map[string]string{"projects/demo/webhook-retries.md": sized(size)}, lessons, "demo")
		if len(closer[0]) != 1 {
			t.Fatalf("the closest notes = %+v", closer)
		}
		if got := decided(answer, lessons, closer); got[0].Action != action {
			t.Errorf("a note of %d bytes: the lesson is %q, want %q", size, got[0].Action, action)
		}
	}
}
