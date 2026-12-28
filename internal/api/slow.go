package api

import (
	"slices"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// The rows of what slows kamar down. A work may be in more than one.
const (
	slowRounds = "rounds" // it needed another round, and not only because the user asked for it
	slowUser   = "user"   // the user stepped in
	slowPulls  = "pulls"  // its pull request went in, and not on its own
	slowFailed = "failed" // it did not make it, as the history tells it
)

// Why a work needed another round.
const (
	causeReview = "review" // what the reviewer found, or what kamar did on reviewing its pull request
	causeMinors = "minors"
	causeChecks = "checks"
	causeProofs = "proofs"
	causeCI     = "ci"
	causeBase   = "base" // what came into its base: it conflicts with it, or its gates fail on it
	causeCut    = "cut"  // its computer cut it, or its agent stopped short
)

var causes = []string{causeReview, causeMinors, causeChecks, causeProofs, causeCI, causeBase, causeCut}

// causeOfRound has every reason of a round but the first one and what the user asked for, which slow nothing down by
// themselves.
var causeOfRound = map[string]string{
	store.WhyReview: causeReview, store.WhyDecisions: causeReview, store.WhyMinors: causeMinors, store.WhyGates: causeChecks,
	store.WhyEvidence: causeProofs, store.WhyCI: causeCI, store.WhyConflicts: causeBase, store.WhyBase: causeBase,
	store.WhyCut: causeCut, store.WhyUnfinished: causeCut,
}

// How the user stepped in.
const (
	wayAnswered = "answered" // answered its agent's question
	wayAfter    = "after"    // asked for something once it had ended
	wayResumed  = "resumed"  // had it go on once it was cut, failed or was cancelled
	waySaid     = "said"     // told it something while it worked
)

var ways = []string{wayAnswered, wayAfter, wayResumed, waySaid}

type slowRow struct {
	Row   string     `json:"row"`
	Works []slowWork `json:"works"`
}

// slowWork is a work of a row, with what that row says of it.
type slowWork struct {
	historyRow
	// Causes are its rounds by why they were needed, and Ways the times the user stepped in by how, the most first.
	Causes []slowCount `json:"causes,omitempty"`
	Ways   []slowCount `json:"ways,omitempty"`
	// Said is the first line of the last thing the user told it.
	Said string `json:"said,omitempty"`
	// Lacked is the first thing its pull request lacked as it merged: with no code, nothing. It is missing when kamar did
	// not keep it.
	Lacked *watch.Missing `json:"lacked,omitempty"`
}

type slowCount struct {
	Of string `json:"of"`
	N  int    `json:"n"`
}

// slowOf are the rows of a week that have works, the one with most first, each with all of them, the latest first.
func (h *historyReads) slowOf(at int, works []performanceWork) ([]slowRow, error) {
	var refs []store.PullRef
	for _, w := range works {
		if w.week == at && w.enteredByHand() {
			refs = append(refs, w.pullRef())
		}
	}
	misses, err := h.Store.MergeMisses(refs)
	if err != nil {
		return nil, err
	}
	of := map[string][]slowWork{}
	for _, w := range works {
		if w.week != at || !w.counts() {
			continue
		}
		add := func(row string, sw slowWork) {
			if sw.historyRow = w.row; row != slowFailed || sw.WhyCode == "" {
				// What kamar did not write stays in the work.
				sw.Why = ""
			}
			of[row] = append(of[row], sw)
		}
		if by := w.causes(); len(by) > 0 {
			add(slowRounds, slowWork{Causes: by})
		}
		if w.stepped {
			add(slowUser, slowWork{Ways: w.ways(), Said: w.lastSaid()})
		}
		if w.enteredByHand() {
			sw := slowWork{}
			if m, kept := misses[w.pullRef()]; kept {
				sw.Lacked = &watch.Missing{Code: m.Code, Detail: m.Detail}
			}
			add(slowPulls, sw)
		}
		if w.row.Kind == historyFailed {
			add(slowFailed, slowWork{})
		}
	}
	out := []slowRow{}
	for _, row := range []string{slowRounds, slowUser, slowPulls, slowFailed} {
		if len(of[row]) == 0 {
			continue
		}
		slices.SortStableFunc(of[row], func(x, y slowWork) int {
			if unknown := row == slowPulls && x.Lacked == nil; unknown != (row == slowPulls && y.Lacked == nil) {
				if unknown {
					return 1
				}
				return -1
			}
			return latestRow(x.historyRow, y.historyRow)
		})
		out = append(out, slowRow{Row: row, Works: of[row]})
	}
	slices.SortStableFunc(out, func(x, y slowRow) int { return len(y.Works) - len(x.Works) })
	return out, nil
}

// enteredByHand says whether its pull request merged and kamar did not merge it on its own.
func (w performanceWork) enteredByHand() bool { return w.merged && !w.row.Alone }

func (w performanceWork) pullRef() store.PullRef {
	return store.PullRef{Repo: w.pull.Repo, Number: w.pull.Pull.Number}
}

func (w performanceWork) causes() []slowCount {
	n := map[string]int{}
	for _, rd := range w.measure.Rounds {
		if cause := causeOfRound[rd.Why]; cause != "" {
			n[cause]++
		}
	}
	return mostFirst(causes, n)
}

// ways are how the user stepped in, by what is kept of each time. Before kamar kept them only the rounds say so: those
// the times kept do not explain are the first ones, and whether the agent had asked is not known of them.
func (w performanceWork) ways() []slowCount {
	n := map[string]int{}
	report := outlineOf(w.task)
	replies := 0
	for _, sp := range w.spoken {
		n[wayOf(sp, report)]++
		if sp.After != "" {
			replies++
		}
	}
	var told []int
	heard := map[string]bool{}
	for i, rd := range w.measure.Rounds {
		// A round that goes on after a cut may be told again what the one before was.
		if rd.Why == store.WhyUser || rd.Said != "" && !heard[rd.Said] {
			told = append(told, i)
		}
		heard[rd.Said] = true
	}
	for _, i := range told[:max(0, len(told)-replies)] {
		if cutBefore(report, i) {
			n[wayResumed]++
		} else {
			n[wayAfter]++
		}
	}
	return mostFirst(ways, n)
}

func wayOf(sp store.Spoken, report factory.Report) string {
	switch sp.After {
	case "":
		return waySaid
	case store.Waiting:
		return wayAnswered
	case store.Failed, store.Cancelled:
		return wayResumed
	case store.NeedsHuman:
		// One kamar could not have go on after its computer cut it waits for a person.
		if cutBefore(report, sp.Round-1) {
			return wayResumed
		}
	}
	return wayAfter
}

// cutBefore says whether the round before the one at i was cut.
func cutBefore(report factory.Report, i int) bool {
	return i > 0 && i <= len(report.Rounds) && report.Rounds[i-1].Cut
}

func (w performanceWork) lastSaid() string {
	last := ""
	for _, rd := range w.measure.Rounds {
		if rd.Said != "" {
			last = rd.Said
		}
	}
	for _, sp := range slices.Backward(w.spoken) {
		said := sp.Said
		switch {
		case sp.After == "":
		case sp.Round < 1:
			// From before kamar kept which round it went on to.
			said = last
		case sp.Round <= len(w.measure.Rounds):
			said = w.measure.Rounds[sp.Round-1].Said
		}
		if said != "" {
			return said
		}
	}
	return last
}

// mostFirst are the counts of n, the most first, and those of as many in the order of names.
func mostFirst(names []string, n map[string]int) []slowCount {
	var out []slowCount
	for _, name := range names {
		if n[name] > 0 {
			out = append(out, slowCount{Of: name, N: n[name]})
		}
	}
	slices.SortStableFunc(out, func(x, y slowCount) int { return y.N - x.N })
	return out
}
