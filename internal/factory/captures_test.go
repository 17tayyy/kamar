package factory

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheCapturesOfATaskAreFilesOutsideItsRepository(t *testing.T) {
	f := Factory{Data: t.TempDir()}
	task := Task{Captures: []store.Capture{{ID: "f1-a.png", Name: "a.png"}, {ID: "f2-a.png", Name: "../a.png"}},
		OpenCapture: func(id string) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("of " + id)), nil }}
	task, err := f.placeCaptures(task, "abc")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"1-a.png": "of f1-a.png", "2-a.png": "of f2-a.png"} {
		path := filepath.Join(CapturesDir(f.Data, "abc"), name)
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("%s says %q, %v", name, got, err)
		}
		if !strings.Contains(task.capturesNote(), path) {
			t.Errorf("the agent is not told of %s: %s", path, task.capturesNote())
		}
	}
	if spec := workSpec(task, "", "/evidence"); len(spec.Dirs) != 2 || spec.Dirs[1] != CapturesDir(f.Data, "abc") {
		t.Errorf("the agent works in %v", spec.Dirs)
	}
	if got := (Task{}).capturesNote(); got != "" {
		t.Errorf("a task with no captures says %q", got)
	}
	task.OpenCapture = func(string) (io.ReadCloser, error) { return nil, errors.New("gone") }
	if _, err := f.placeCaptures(task, "abc"); err == nil || !strings.Contains(err.Error(), "a.png") {
		t.Errorf("a capture that cannot be read = %v", err)
	}
}

func TestAnIssueReadsAsThePlannerWritesATask(t *testing.T) {
	d := store.Definition{Why: "They ask for it.", What: []string{"Sell them"}, DoneWhen: []store.Point{{Point: "One can be bought.", Proof: "a test"}},
		Decided: []store.Decision{{What: "They do not expire.", By: store.ByPerson}, {What: "Codes of 12 letters", By: store.ByAgent}}}
	i := store.OwnIssue{Title: "Gift cards", Text: "as I said", Definition: d}
	want := "Gift cards\n\n**Why**\nThey ask for it.\n\n**What to do**\n- Sell them\n\n**Done when**\n- One can be bought. Proof: a test\n\n**Out**\nNothing.\n\n" +
		"**Decided**\n- They do not expire (decided by the user)\n- Codes of 12 letters (decided by the agent)"
	if got := IssueTask(i, ""); got != want {
		t.Errorf("the task says\n%s\nwant\n%s", got, want)
	}
	if got := IssueTask(i, "es"); !strings.Contains(got, "**Hecho cuando**\n- One can be bought. Prueba: a test") || !strings.Contains(got, "(lo decidió la persona)") {
		t.Errorf("in Spanish it says\n%s", got)
	}
	if len(donePoints(want)) != 1 || len(todoPoints(want)) != 1 {
		t.Errorf("kamar reads %v and %v of it", donePoints(want), todoPoints(want))
	}
	i.Definition = store.Definition{Why: "They ask for it."}
	if got := IssueTask(i, ""); got != "Gift cards\n\nas I said\n\n**Why**\nThey ask for it." {
		t.Errorf("half defined it says\n%s", got)
	}
}

func TestAPullRequestNamesAnIssueOfKamarsOwnButNotInPublic(t *testing.T) {
	r := Report{Rounds: []Round{{Number: 1}}, Commits: []string{"feat: sell gift cards"}, Worktree: repo.Worktree{Branch: "kamar/abc"}}
	task := Task{Text: "Gift cards", OwnIssue: "BLO-12", Source: "https://github.com/acme/api.git"}
	f := Factory{}
	if pr := f.PullRequest(r, task, false); !strings.Contains(pr.Body, "\nIssue: BLO-12\n") || strings.Contains(pr.Body, "Fixes") {
		t.Errorf("in private it says\n%s", pr.Body)
	}
	if pr := f.PullRequest(r, task, true); strings.Contains(pr.Title+pr.Body, "BLO") {
		t.Errorf("in public it says\n%s\n%s", pr.Title, pr.Body)
	}
	if BranchOf("abc", task.Issue) != "kamar/abc" || strings.Contains(PublicBranchOf("abc", task.Issue), "blo") {
		t.Error("the branch names the issue, which Linear could take for its own")
	}
}
