package demo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheDemoTakesItsTaskFromPlanToPullRequest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	res, err := Run(context.Background(), dir, nil)
	if err != nil {
		t.Fatalf("the demo failed: %v\n%+v", err, res.Report)
	}
	r := res.Report
	if !r.Done() || r.Plan == nil || !r.Plan.Ready() || !strings.Contains(r.Plan.Text, "**What to do**") {
		t.Fatalf("report = %+v", r)
	}
	if len(r.Rounds) != 2 {
		t.Fatalf("the demo took %d rounds, not 2", len(r.Rounds))
	}
	first, second := r.Rounds[0], r.Rounds[1]
	if len(first.Gates) != 1 || first.Gates[0].OK || first.Review != nil {
		t.Errorf("round 1 should fail its gate and skip the reviewer: %+v", first)
	}
	if len(second.Gates) != 1 || !second.Gates[0].OK || !second.Tried || second.Review == nil || !second.Review.Approved() {
		t.Errorf("round 2 should pass its gate, be tried and approved: %+v", second)
	}
	if len(second.Unproven) > 0 || len(second.Undone) > 0 || !strings.Contains(second.Verified, "Hello, Ada!") {
		t.Errorf("round 2's maps and trial: unproven %v, undone %v, verified %q", second.Unproven, second.Undone, second.Verified)
	}
	if len(second.Evidence) == 0 {
		t.Errorf("round 2 kept no evidence")
	}
	if res.PR.Number != 1 || !strings.HasPrefix(res.PR.URL, "file://") {
		t.Errorf("pull request = %+v", res.PR)
	}
	pr, err := os.ReadFile(res.PRFile)
	if err != nil || !strings.Contains(string(pr), "into main") || !strings.Contains(string(pr), r.Worktree.Branch) {
		t.Errorf("the pull request's file: %v\n%s", err, pr)
	}
	// The example repository got the branch, with greet.sh as the task left it.
	out, err := exec.Command("git", "-C", res.Repo, "show", r.Worktree.Branch+":greet.sh").Output()
	if err != nil || !strings.Contains(string(out), `echo "Hello, ${1:-world}!"`) {
		t.Errorf("greet.sh on the pushed branch: %v\n%s", err, out)
	}
	if _, err := Run(context.Background(), dir, nil); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("a second demo in the same folder: %v", err)
	}
}
