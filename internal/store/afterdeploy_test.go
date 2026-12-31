package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/github"
)

// leaving is a report whose reviews leave each a list to do after deploying.
func leaving(reviews ...[]string) string {
	var rounds []string
	for _, whats := range reviews {
		var left []string
		for _, w := range whats {
			left = append(left, fmt.Sprintf(`{"what":%q,"why":"Only production has it."}`, w))
		}
		rounds = append(rounds, `{"Review":{"summary":"Fine.","findings":[],"after_deploy":[`+strings.Join(left, ",")+`]}}`)
	}
	return `{"Rounds":[` + strings.Join(rounds, ",") + `]}`
}

func leftIn(t *testing.T, s *Store, repo string) string {
	t.Helper()
	all, err := s.AfterDeploys(repo)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range all {
		out = append(out, fmt.Sprintf("%s#%d %s", d.Repo, d.Pull.Number, d.What))
	}
	return strings.Join(out, ", ")
}

func TestWhatADeployLeavesWaitsUntilItIsMarkedAsDone(t *testing.T) {
	s, _ := open(t)
	task, err := s.Add(Task{Source: "https://github.com/acme/api", Text: "Take payments"})
	if err != nil {
		t.Fatal(err)
	}
	ends := func(report string) {
		t.Helper()
		if _, err := s.db.Exec(`UPDATE tasks SET state = 'done', report = ? WHERE id = ?`, report, task.ID); err != nil {
			t.Fatal(err)
		}
		if err := keepCost(s.db, task.ID); err != nil {
			t.Fatal(err)
		}
	}
	merged := time.Now().Add(-time.Hour).UTC()
	pull := Pull{Repo: "acme/api", TaskID: task.ID, Pull: github.Pull{Number: 7, Title: "Payments", State: "open"}}
	s.SavePull(pull)

	// Only the last review counts, and nothing is to be done in production before it merges.
	ends(leaving([]string{"Look at the logs"}, []string{"Pay with a real card", "See the nightly run"}))
	if of, err := s.AfterDeployOf(task.ID); err != nil || len(of) != 2 || of[0].What != "Pay with a real card" || of[0].Why == "" || of[0].Repo != "" {
		t.Fatalf("of the task = %+v, %v", of, err)
	}
	if got := leftIn(t, s, ""); got != "" {
		t.Errorf("before it merges there is %s", got)
	}

	pull.Pull.Merged, pull.Pull.State = &merged, "closed"
	s.SavePull(pull)
	if got, want := leftIn(t, s, "Acme/API"), "acme/api#7 Pay with a real card, acme/api#7 See the nightly run"; got != want {
		t.Fatalf("once merged there is %q, not %q", got, want)
	}
	if got := leftIn(t, s, "acme/web"); got != "" {
		t.Errorf("another repository has %s", got)
	}

	id := func() int64 { all, _ := s.AfterDeploys("acme/api"); return all[0].ID }()
	if _, there, err := s.CheckAfterDeploy("acme/web", id, Actor{User: true}, true); there || err != nil {
		t.Errorf("it was marked in another repository: %v, %v", there, err)
	}
	c, there, err := s.CheckAfterDeploy("acme/api", id, Actor{Session: "s-1"}, true)
	if !there || err != nil || c.By.Session != "s-1" || c.At.IsZero() {
		t.Fatalf("marking it = %+v, %v, %v", c, there, err)
	}
	if again, _, _ := s.CheckAfterDeploy("acme/api", id, Actor{User: true}, true); again.By.Session != "s-1" {
		t.Errorf("marking it again takes it from who did it: %+v", again)
	}

	// Neither a release nor the task that ends again brings it back, nor takes away what is not done.
	s.SaveRelease(Release{Repo: "acme/api", Name: "v1.0.0", SHA: "a", At: time.Now(), Pulls: []int{7}})
	ends(leaving([]string{"Pay with a real card"}))
	if got, want := leftIn(t, s, "acme/api"), "acme/api#7 See the nightly run"; got != want {
		t.Errorf("after the release there is %q, not %q", got, want)
	}
	s.CheckAfterDeploy("acme/api", id, Actor{User: true}, false)
	if got := leftIn(t, s, "acme/api"); !strings.Contains(got, "Pay with a real card") {
		t.Errorf("marked as not done, there is %q", got)
	}

	// What went in is still to be done once its task is deleted, also as its pull request is read again with no task.
	if err := s.Delete(task.ID); err != nil {
		t.Fatal(err)
	}
	pull.TaskID = ""
	s.SavePull(pull)
	if got := leftIn(t, s, "acme/api"); !strings.Contains(got, "See the nightly run") {
		t.Errorf("once the task is deleted there is %q", got)
	}
}

func TestDeletingATaskKeepsWhatItsOpenPullRequestLeavesToDoAfterDeploying(t *testing.T) {
	merged, closed := time.Now().UTC(), time.Now().UTC()
	for name, c := range map[string]struct {
		// known is the pull request as kamar has it when the task is deleted, if it read it yet.
		known *github.Pull
		want  string
	}{
		"open":                   {&github.Pull{Number: 7, State: "open"}, "acme/api#7 Pay with a real card"},
		"open and not read yet":  {nil, "acme/api#7 Pay with a real card"},
		"closed without merging": {&github.Pull{Number: 7, State: "closed", Closed: &closed}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := open(t)
			task, err := s.Add(Task{Source: "https://github.com/acme/api", Text: "Take payments"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`UPDATE tasks SET state = 'done', pr_url = 'https://github.com/acme/api/pull/7', pr_number = 7 WHERE id = ?`, task.ID); err != nil {
				t.Fatal(err)
			}
			if err := keepAfterDeploy(s.db, task.ID, leaving([]string{"Pay with a real card"})); err != nil {
				t.Fatal(err)
			}
			if c.known != nil {
				s.SavePull(Pull{Repo: "acme/api", TaskID: task.ID, Pull: *c.known})
			}
			if err := s.Delete(task.ID); err != nil {
				t.Fatal(err)
			}
			if got := leftIn(t, s, ""); got != "" {
				t.Errorf("before it merges there is %q", got)
			}
			// Its pull request is read again once it merged, with no task.
			s.SavePull(Pull{Repo: "acme/api", Pull: github.Pull{Number: 7, State: "closed", Merged: &merged}})
			if got := leftIn(t, s, "acme/api"); got != c.want {
				t.Errorf("once merged there is %q, not %q", got, c.want)
			}
		})
	}
}

func TestATaskThatNeverMergedLeavesNothingToDoAfterDeploying(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "https://github.com/acme/api", Text: "Take payments"})
	keep := func(report string) {
		t.Helper()
		if err := keepAfterDeploy(s.db, task.ID, report); err != nil {
			t.Fatal(err)
		}
	}
	keep(leaving([]string{"Pay with a real card"}))
	keep(leaving([]string{"See the nightly run"}))
	if of, _ := s.AfterDeployOf(task.ID); len(of) != 1 || of[0].What != "See the nightly run" {
		t.Errorf("a later review leaves %+v", of)
	}
	cut, _ := json.Marshal(map[string]any{"Rounds": []any{map[string]any{"Cut": true}}})
	keep(string(cut))
	if _, err := s.db.Exec(`UPDATE tasks SET state = 'failed' WHERE id = ?`, task.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(task.ID); err != nil {
		t.Fatal(err)
	}
	if of, _ := s.AfterDeployOf(task.ID); len(of) != 0 {
		t.Errorf("deleted, it leaves %+v", of)
	}
}
