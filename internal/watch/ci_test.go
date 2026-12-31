package watch

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/github"
)

func TestCIOfTheMainBranch(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 9, 0, 0, 0, time.UTC) }
	run := func(name, status, conclusion string, d int) github.Run {
		return github.Run{Workflow: name, Branch: "main", Event: "push", Status: status, Conclusion: conclusion, Created: day(d), URL: name + "/" + conclusion}
	}
	for _, c := range []struct {
		name  string
		runs  []github.Run
		state string
		since int
		flow  string
	}{
		{"every workflow passed", []github.Run{run("test", "completed", "success", 20), run("deploy", "completed", "success", 19)}, "passing", 20, "test"},
		{"failing since the first failure in a row",
			[]github.Run{run("deploy", "completed", "failure", 22), run("test", "completed", "success", 22), run("deploy", "completed", "startup_failure", 18),
				run("deploy", "completed", "success", 17)}, "failing", 18, "deploy"},
		{"a run in progress does not hide a failure", []github.Run{run("deploy", "in_progress", "", 23), run("deploy", "completed", "failure", 21)}, "failing", 21, "deploy"},
		{"none completed yet", []github.Run{run("deploy", "queued", "", 23)}, "running", 23, "deploy"},
		{"a cancelled run with a newer one going leaves it as it was, green",
			[]github.Run{run("test", "in_progress", "", 23), run("test", "completed", "cancelled", 22), run("test", "completed", "success", 21)}, "passing", 21, "test"},
		{"or failing",
			[]github.Run{run("test", "queued", "", 23), run("test", "completed", "cancelled", 22), run("test", "completed", "failure", 21)}, "failing", 21, "test"},
		{"or with nothing said yet", []github.Run{run("test", "queued", "", 23), run("test", "completed", "cancelled", 22)}, "running", 23, "test"},
		{"failing since the run that failed, with cancelled ones before, between and after",
			[]github.Run{run("test", "in_progress", "", 26), run("test", "completed", "cancelled", 25), run("test", "completed", "failure", 24),
				run("test", "completed", "cancelled", 23), run("test", "completed", "failure", 22), run("test", "completed", "cancelled", 21),
				run("test", "completed", "success", 20)}, "failing", 22, "test"},
		{"a cancelled run with no newer one counts, whatever another workflow did",
			[]github.Run{run("lint", "completed", "success", 23), run("test", "completed", "cancelled", 22), run("test", "completed", "cancelled", 21),
				run("test", "completed", "success", 20)}, "failing", 22, "test"},
		{"the oldest failure of two workflows", []github.Run{run("a", "completed", "failure", 21), run("b", "completed", "timed_out", 19)}, "failing", 19, "b"},
	} {
		ci, ok := CIOf(c.runs, "main")
		if !ok || ci.State != c.state || !ci.Since.Equal(day(c.since)) || ci.Workflow != c.flow || ci.Branch != "main" {
			t.Errorf("%s: %+v, %v", c.name, ci, ok)
		}
	}
	other := github.Run{Workflow: "x", Branch: "feature", Event: "push", Status: "completed", Conclusion: "failure"}
	pr := github.Run{Workflow: "x", Branch: "main", Event: "pull_request", Status: "completed", Conclusion: "failure"}
	if _, ok := CIOf([]github.Run{other, pr}, "main"); ok {
		t.Error("runs of other branches or of pull requests say how main goes")
	}
}

func TestLastGreenCommitOfTheMainBranch(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2026, 11, 20, h, 0, 0, 0, time.UTC) }
	run := func(sha, name, status, conclusion string, h int) github.Run {
		return github.Run{SHA: sha, Workflow: name, Branch: "main", Event: "push", Status: status, Conclusion: conclusion, Created: at(h - 1), Updated: at(h)}
	}
	runs := []github.Run{
		run("c3", "test", "in_progress", "", 12),
		run("cancelled", "test", "completed", "cancelled", 12),
		run("cancelled", "build", "completed", "success", 12),
		run("c2", "test", "completed", "failure", 11),
		run("c2", "build", "completed", "success", 11),
		run("c1", "test", "completed", "success", 9),
		run("c1", "build", "completed", "skipped", 10),
		{SHA: "pr", Workflow: "test", Branch: "main", Event: "pull_request", Status: "completed", Conclusion: "success", Updated: at(13)},
	}
	if sha, ended := LastGreen(runs, "main"); sha != "c1" || !ended.Equal(at(10)) {
		t.Errorf("last green = %s at %v, want c1 at %v", sha, ended, at(10))
	}
	if sha, _ := LastGreen(runs[:5], "main"); sha != "" {
		t.Errorf("last green with none green = %q", sha)
	}
}

func TestSyncKeepsHowTheCIOfTheMainBranchGoes(t *testing.T) {
	w := newWorld(t)
	asked := ""
	w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/actions/runs") {
			return false
		}
		asked = r.URL.Query().Get("branch")
		rw.Write([]byte(`{"workflow_runs":[
			{"id":2,"name":"deploy","head_branch":"main","event":"push","status":"completed","conclusion":"failure","created_at":"2026-11-20T10:00:00Z","html_url":"https://ci/2"},
			{"id":1,"name":"deploy","head_branch":"main","event":"push","status":"completed","conclusion":"failure","created_at":"2026-11-18T10:00:00Z","html_url":"https://ci/1"}]}`))
		return true
	}
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	ci, ok, err := w.store.BranchCIOf("acme/api")
	if err != nil || !ok || asked != "main" || ci.State != "failing" || ci.URL != "https://ci/2" || ci.Since.Format(time.DateOnly) != "2026-11-18" || ci.Read.IsZero() {
		t.Errorf("ci = %+v, %v, %v; asked for %q", ci, ok, err, asked)
	}
}

func TestSyncGoesOnWhenGitHubDoesNotShowTheRuns(t *testing.T) {
	w := newWorld(t)
	w.extra = func(rw http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/actions/runs") {
			return false
		}
		rw.WriteHeader(http.StatusForbidden)
		return true
	}
	if err := w.watcher.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := w.store.BranchCIOf("acme/api"); ok {
		t.Error("kamar keeps a CI it could not read")
	}
}
