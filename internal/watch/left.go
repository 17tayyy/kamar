package watch

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// What kamar still has to do on an open pull request that waits for the user, by Left.
const (
	LeftNothing  = ""
	LeftBrief    = "brief"    // to brief its commit
	LeftChecks   = "checks"   // to read the checks of its commit
	LeftCI       = "ci"       // nothing but wait for its CI to end
	LeftFix      = "fix"      // to have its agent go on with a failed CI
	LeftBase     = "base"     // to run its gates on its base as it is now
	LeftConflict = "conflict" // to see whether the round that brought it up to date did
)

// checksAppear is how long after a push GitHub may take to list the checks it starts.
const checksAppear = 5 * time.Minute

// conflictSeen is how long after a round to settle a conflict kamar holds the task when it did not: once pushing had
// time, the next time Follow looks.
const conflictSeen = baseSettle + 10*time.Minute

// Left is what kamar itself still has to do on an open pull request that waits for the user, LeftNothing once it is
// theirs alone, by the rules Follow and BriefNext go by. t is its task, nil for one that undoes another; visibility is
// what the store has of its repository; and since is when it began to wait.
func Left(s *store.Store, cfg config.Config, r config.Repo, p store.Pull, t *store.Task, visibility string, since, now time.Time) string {
	name, number, head := p.Repo, p.Pull.Number, p.Pull.HeadSHA
	if p.BriefSHA != head && (Automatic(r.Briefs, visibility) || p.AskedNow()) {
		return LeftBrief
	}
	if t == nil {
		return LeftNothing
	}
	flag := func(key string) string {
		v, _, _ := s.Flag(key)
		return v
	}
	fixes := cfg.FixesCI()
	mark := flag(ByKamar(name, number))
	if !fixes && !r.MergesSafe() && (mark == "" || mark == Declined) && flag(AutoMerge(name, number)) == "" {
		// Follow looks at none of its checks.
		return LeftNothing
	}
	var read Checked
	if json.Unmarshal([]byte(flag(ChecksRead(name, number))), &read) != nil || read.SHA != head {
		return LeftChecks
	}
	if read.Pending > 0 || read.Total == 0 && now.Sub(since) < checksAppear {
		return LeftCI
	}
	if flag(BasePending(name, number)) != "" {
		return LeftBase
	}
	if !fixes || t.State != store.Done || !hasWorktree(*t) {
		return LeftNothing
	}
	if read.Failed > 0 {
		// A CI that could not start is not the agent's to fix.
		notRun, _, _ := strings.Cut(flag(ciNotRunFlag(t.ID)), " ")
		if _, left := ciTries(flag(ciFixFlag(t.ID)), head); left && notRun != head {
			return LeftFix
		}
	}
	_, pair, _ := baseFixed(flag(baseFixFlag(t.ID)))
	if was, _, _ := strings.Cut(pair, " "); was == head && head != "" && now.Sub(t.Finished) < conflictSeen {
		return LeftConflict
	}
	return LeftNothing
}

func hasWorktree(t store.Task) bool {
	var rep factory.Report
	return json.Unmarshal(t.Outlined(), &rep) == nil && rep.Worktree.Dir != ""
}
