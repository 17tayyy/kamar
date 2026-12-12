package memory

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/note"
)

func put(t *testing.T, b Brain, path, name, kind, body string) {
	t.Helper()
	content := fmt.Sprintf("---\nname: %s\ndescription: About %s\nkind: %s\nscope: global\n---\n\n%s\n", name, name, kind, body)
	if _, err := b.Store.PutBrain(path, []byte(content), "", "pc", "push"); err != nil {
		t.Fatal(err)
	}
}

func TestAgentsGetWhatTheBrainSaysForTheirProject(t *testing.T) {
	b := brain(t)
	if got := b.ForWork([]string{"api"}, "api", ""); got != "" {
		t.Errorf("an empty brain said %q", got)
	}
	put(t, b, "me/commits.md", "commits", "preference", "No trailers.")
	put(t, b, "me/blog.md", "blog", "decision", "Posts in their voice.")
	put(t, b, "projects/api/deploy.md", "deploy", "decision", "Deploys on tags.")
	put(t, b, "projects/api/migrations.md", "migrations", "pitfall", "Never edit an applied migration.")
	put(t, b, "projects/api/roadmap.md", "roadmap", "project", "What comes next.")
	put(t, b, "projects/api/archive/old.md", "old", "pitfall", "Gone.")
	put(t, b, "projects/web/css.md", "css", "pitfall", "Another project.")
	got := b.ForWork([]string{"api"}, "api", "")
	for _, want := range []string{"Never edit an applied migration.", "Deploys on tags.", "- commits: About commits"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	for _, not := range []string{"What comes next", "Gone.", "Another project", "blog"} {
		if strings.Contains(got, not) {
			t.Errorf("has %q:\n%s", not, got)
		}
	}
	if strings.Index(got, "migrations") > strings.Index(got, "deploy") {
		t.Errorf("the pitfalls should come first:\n%s", got)
	}
	web := "---\nname: web-build\ndescription: About the web build\nkind: pitfall\nscope: project:api\nsources:\n  - file:web/vite.config.ts\n---\n\nWeb.\n"
	mine := "---\nname: api-retry\ndescription: About retries\nkind: decision\nscope: project:api\nsources:\n  - file:api/retry.go\n---\n\nRetry.\n"
	b.Store.PutBrain("projects/api/web-build.md", []byte(web), "", "pc", "push")
	b.Store.PutBrain("projects/api/api-retry.md", []byte(mine), "", "pc", "push")
	got = b.ForWork([]string{"api"}, "api", "")
	if !(strings.Index(got, "api-retry") < strings.Index(got, "migrations") && strings.Index(got, "migrations") < strings.Index(got, "web-build")) {
		t.Errorf("the notes about this repository's files should come first, and those about another's last:\n%s", got)
	}

	for i := range 40 {
		put(t, b, fmt.Sprintf("projects/api/p%02d.md", i), fmt.Sprintf("p%02d", i), "pitfall", strings.Repeat("long ", 300))
	}
	if got := b.ForWork([]string{"api"}, "api", ""); len(got) > workBudget+200 || !strings.Contains(got, "in a line each") || !strings.Contains(got, "- commits: About commits") {
		t.Errorf("the brain took %d bytes of the prompt", len(got))
	}
}

func TestTheBlockSaysWhatItLeavesOutAndHowToSearchIt(t *testing.T) {
	b := brain(t)
	put(t, b, "projects/api/deploy.md", "deploy", "decision", "Deploys on tags.")
	if got := b.ForWork([]string{"api"}, "api", ""); strings.Contains(got, "Left out") {
		t.Errorf("a block that leaves nothing out says it does:\n%s", got)
	}
	for i := range 400 {
		put(t, b, fmt.Sprintf("projects/api/p%03d.md", i), fmt.Sprintf("p%03d", i), "pitfall", strings.Repeat("long ", 300))
	}
	w := b.ForTask([]string{"api"}, "api", "")
	t.Logf("the end of the block:\n%s", w.Text[max(0, len(w.Text)-400):])
	left := 401 - len(w.Paths)
	want := fmt.Sprintf("\nLeft out of this block for room: %d notes of the project. Search the brain's notes for the ones your work "+
		"needs, where and as kamar tells you.\n", left)
	if left <= 0 || !strings.HasSuffix(w.Text, want) {
		t.Errorf("the block does not say it left out %d notes:\n%s", left, w.Text[max(0, len(w.Text)-600):])
	}
	if len(w.Text) > workBudget+200 {
		t.Errorf("the block took %d bytes", len(w.Text))
	}
}

func TestTheBlockMarksTheNotesToReview(t *testing.T) {
	b := brain(t)
	put(t, b, "projects/api/deploy.md", "deploy", "decision", "Deploys on tags.")
	put(t, b, "projects/api/retry.md", "retry", "pitfall", "Retries share a budget.")
	b.Doubts = func(n *note.Note, written time.Time) string {
		if n.Name == "retry" && !written.IsZero() {
			return "to review: api/retry.go changed on 2026-11-29"
		}
		return ""
	}
	got := b.ForWork([]string{"api"}, "api", "")
	if !strings.Contains(got, "### retry (pitfall)\nAbout retry\n(to review: api/retry.go changed on 2026-11-29: check it against its sources before relying on it)\n") {
		t.Errorf("the note to review is not marked:\n%s", got)
	}
	if strings.Count(got, "to review") != 1 {
		t.Errorf("another note is marked:\n%s", got)
	}
}

func TestAPreferenceForTheSessionsStaysOutOfTheTasks(t *testing.T) {
	b := brain(t)
	pref := func(path, name, extra string) {
		t.Helper()
		content := "---\nname: " + name + "\ndescription: About " + name + "\n" + extra + "kind: preference\nscope: global\n---\n\nBody of " + name + ".\n"
		if _, err := b.Store.PutBrain(path, []byte(content), "", "pc", "push"); err != nil {
			t.Fatal(err)
		}
	}
	pref("me/commits.md", "commits", "")
	pref("me/dictation.md", "dictation", "audience: sessions\n")
	pref("me/chat-replies.md", "chat-replies", "metadata:\n  type: feedback\n  audience: sessions\n")
	pref("me/review.md", "review", "audience: everyone\n")
	put(t, b, "projects/api/deploy.md", "deploy", "decision", "Deploys on tags.")
	marked := "---\nname: rollout\ndescription: About rollout\nkind: decision\nscope: project:api\naudience: sessions\n---\n\nRolls out by region.\n"
	if _, err := b.Store.PutBrain("projects/api/rollout.md", []byte(marked), "", "pc", "push"); err != nil {
		t.Fatal(err)
	}

	w := b.ForTask([]string{"api"}, "api", "")
	for _, want := range []string{"- commits: About commits", "- review: About review", "Deploys on tags.", "Rolls out by region."} {
		if !strings.Contains(w.Text, want) {
			t.Errorf("the block lacks %q:\n%s", want, w.Text)
		}
	}
	for _, not := range []string{"dictation", "chat-replies", "Left out"} {
		if strings.Contains(w.Text, not) {
			t.Errorf("the block names %q:\n%s", not, w.Text)
		}
	}
	for _, p := range w.Paths {
		if p == "me/dictation.md" || p == "me/chat-replies.md" {
			t.Errorf("the block counts %s among the notes it names: %v", p, w.Paths)
		}
	}

	found, err := b.Notes("", false, "dictation")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 || found[0].Path != "me/dictation.md" {
		t.Errorf("the search of the sessions does not find the preference for them: %+v", found)
	}
	if _, err := b.Reindex("pc", 20000); err != nil {
		t.Fatal(err)
	}
	if ix := b.IndexOf("me"); !strings.Contains(ix, "dictation") || !strings.Contains(ix, "chat-replies") {
		t.Errorf("the index the sessions load lacks the preferences for them:\n%s", ix)
	}
}

func TestALessonBecomesANote(t *testing.T) {
	l := Lesson{Name: "Retry Budget", Description: "Retries share one budget", Kind: "pitfall", Body: "Do not add a retry loop.",
		Tags: []string{"Retries", "retries"}, Sources: []string{"file:api/retry.go"}, AppliesTo: []string{"internal/retry/**"}}
	shelf, content, err := l.Note("api")
	if err != nil {
		t.Fatal(err)
	}
	n, err := note.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	if shelf != "api" || n.Name != "retry-budget" || n.Scope != "project:api" || n.Kind != "pitfall" || len(n.Tags) != 1 ||
		n.Sources[0] != "file:api/retry.go" || n.AppliesTo[0] != "internal/retry/**" || !strings.Contains(n.Body, "Do not add a retry loop.") {
		t.Errorf("shelf %s, note %+v\n%s", shelf, n, content)
	}
	l.Everywhere = true
	if shelf, content, _ := l.Note("api"); shelf != "me" || !strings.Contains(string(content), "scope: global") {
		t.Errorf("a lesson for everywhere went to %s:\n%s", shelf, content)
	}
	for _, bad := range []Lesson{{Name: "x", Description: "d", Kind: "gossip", Body: "b"}, {Name: "x", Kind: "pitfall", Body: "b"},
		{Name: "x", Description: "d", Kind: "pitfall", Body: "export GITHUB_TOKEN=ghp_R8x2Kq9LmZ4vT7pW1nB6yH3cJ5dF0gA2sE8u"}} {
		if _, _, err := bad.Note("api"); err == nil {
			t.Errorf("kept %+v", bad)
		}
	}
}
