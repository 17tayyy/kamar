package watch

import (
	"encoding/json"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

// WentIn says whether a task that ended went in with p, its pull request, also when it did not make it and that merged
// after. One that ended short once it had merged went in all the same when kamar had it go on by itself, or stopped it for
// what a merged pull request no longer has: nothing is left to do. It did not when the last it went on with was asked by
// the user, as asked says, nor when its base may be broken: what it did then is in no pull request.
func WentIn(t store.Task, p store.Pull, asked bool) bool {
	if p.Pull.Merged == nil {
		return false
	}
	if !ShortAfter(t, p) {
		return true
	}
	switch reason.CodeOf(whyShort(t)) {
	case reason.BaseBroken:
		return false
	case reason.Conflicts, reason.ConflictsStill, reason.FailsMerged:
		return true
	}
	return !asked
}

// ShortAfter says whether a task ended without making it once p, its pull request, had merged.
func ShortAfter(t store.Task, p store.Pull) bool {
	return p.Pull.Merged != nil && Short(t.State) && t.Finished.After(*p.Pull.Merged)
}

// Short says whether a task in that state ended without making it.
func Short(s store.State) bool {
	return s == store.Failed || s == store.NotDone || s == store.NeedsHuman
}

func whyShort(t store.Task) string {
	if t.Error != "" {
		return t.Error
	}
	var r factory.Report
	_ = json.Unmarshal(t.Outlined(), &r)
	return r.Why
}
