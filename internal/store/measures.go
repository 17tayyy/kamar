package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/reason"
)

// measured is what a task's report says of how its work went, as factory.Report has it.
type measured struct {
	Plan *struct {
		Agent     agent.Result `json:"agent"`
		Verdict   string       `json:"verdict"`
		Text      string       `json:"text"`
		Questions []string     `json:"questions"`
		Waited    bool         `json:"waited"`
		Invalid   string       `json:"invalid"`
	}
	Setup                       *gates.Outcome
	Rounds                      []measuredRound
	Describe, Learn, NoteReview *agent.Result
	Learned                     []struct{}
}

type measuredRound struct {
	Agent  agent.Result
	Trial  *agent.Result
	Review *struct {
		Agent    agent.Result
		Confirm  *agent.Result
		Tampered bool
		Invalid  string
		Findings []struct {
			Severity    string `json:"severity"`
			Unconfirmed string `json:"unconfirmed"`
		} `json:"findings"`
	}
	Tried            bool
	Verified         string
	Gates            []gates.Outcome
	Told, Asked      string
	Cut, Minors      bool
	Unproven, Undone []string
}

// Why a round was needed.
const (
	WhyTask       = "task"       // the first one, at the task itself
	WhyGates      = "gates"      // the gates failed on the round before
	WhyReview     = "review"     // the reviewer found something that blocks
	WhyMinors     = "minors"     // the minor findings of a review that approved the change
	WhyEvidence   = "evidence"   // the evidence map or the work map lacked something
	WhyUnfinished = "unfinished" // the agent stopped short in the round before
	WhyCut        = "cut"        // the round before was cut, as its computer stopped or the task moved
	WhyCI         = "ci"         // the CI of its pull request failed
	WhyConflicts  = "conflicts"  // its pull request conflicts with its base
	WhyBase       = "base"       // the gates failed on it merged into its base, which moved
	WhyDecisions  = "decisions"  // kamar, on its own, wanted changed what it decided against the project's decisions
	WhyUser       = "user"       // the user told it something
)

// How the first round of a task went: approved, or judged by nothing, which counts as approved once the task ends done.
const (
	FirstApproved = "approved"
	FirstUnjudged = "unjudged"
)

// What a planner made of its issue: a task ready to start, one that waited for the user, or nothing kamar could take.
const (
	PlanReady   = "ready"
	PlanWaited  = "waited"
	PlanInvalid = "invalid"
)

// Whether the agent of a round tried its change end to end on its turn to.
const (
	TrialTried  = "tried"
	TrialNotRun = "not_run"
)

// What the reviewer said of a round: approved, approved with minor findings, sent back, or nothing that counts.
const (
	ReviewApproved  = "approved"
	ReviewMinors    = "minors"
	ReviewSentBack  = "sent_back"
	ReviewNoVerdict = "no_verdict"
)

// Measure is what is kept of the report of a task that ended. How the task stands, its pull request and what the user
// said to it are not here: they change later without its report.
type Measure struct {
	First  string         `json:"first,omitempty"`
	Rounds []RoundMeasure `json:"rounds,omitempty"`
	// PlanUSD is what its planner cost, LearnUSD what it cost to say what it learned and what its pull request does, and
	// NotesUSD what the reviewer of the notes it learned did.
	PlanUSD  float64 `json:"plan_usd,omitempty"`
	LearnUSD float64 `json:"learn_usd,omitempty"`
	NotesUSD float64 `json:"notes_usd,omitempty"`
	// Plan is what its planner made of its issue, when it had one.
	Plan string `json:"plan,omitempty"`
	// Described says that an agent wrote its pull request's description, Learned how many notes it proposed, none at all
	// when nobody asked it what it learned, and Reviewed that the reviewer of the notes looked at them.
	Described bool `json:"described,omitempty"`
	Learned   *int `json:"learned,omitempty"`
	Reviewed  bool `json:"reviewed,omitempty"`
	// Took is how long each step was at the work, none when its report does not say so of all that ran in it.
	Took *Took `json:"took,omitempty"`
}

// Took is how many seconds each step was at a work, in all its rounds and without what it waited: its planner and the
// setup of its worktree, its agent, its gates, its trials, and its reviewer.
type Took struct {
	Prepare float64 `json:"prepare"`
	Build   float64 `json:"build"`
	Check   float64 `json:"check"`
	Try     float64 `json:"try"`
	Review  float64 `json:"review"`
}

// RoundMeasure is why a round was needed, with the first line of what the user asked in it, and what its agent, its trial
// and its reviewer cost.
type RoundMeasure struct {
	Why       string  `json:"why"`
	Said      string  `json:"said,omitempty"`
	USD       float64 `json:"usd,omitempty"`
	TrialUSD  float64 `json:"trial_usd,omitempty"`
	ReviewUSD float64 `json:"review_usd,omitempty"`
	// Trial is whether its agent tried the change, and Review what its reviewer said, each only when it had one.
	Trial  string `json:"trial,omitempty"`
	Review string `json:"review,omitempty"`
}

// measureOf is what a report says of its task's work, and what all its runs cost, zero when none said so. One that is
// no report says nothing.
func measureOf(report string) (Measure, float64) {
	var r measured
	var m Measure
	if report == "" || json.Unmarshal([]byte(report), &r) != nil {
		return m, 0
	}
	var runs []*agent.Result
	if r.Plan != nil {
		runs = append(runs, &r.Plan.Agent)
	}
	for i := range r.Rounds {
		rd := &r.Rounds[i]
		runs = append(runs, &rd.Agent, rd.Trial)
		if rd.Review != nil {
			runs = append(runs, &rd.Review.Agent, rd.Review.Confirm)
		}
	}
	spent := agent.Spent(append(runs, r.Describe, r.Learn, r.NoteReview))
	total := 0.0
	for _, usd := range spent {
		total += usd
	}
	if r.Plan != nil {
		m.PlanUSD = millionths(spent[&r.Plan.Agent])
		m.Plan = r.planned()
	}
	m.LearnUSD, m.NotesUSD = millionths(spent[r.Describe]+spent[r.Learn]), millionths(spent[r.NoteReview])
	m.Described, m.Reviewed = r.Describe != nil, r.NoteReview != nil
	if r.Learn != nil {
		m.Learned = new(len(r.Learned))
	}
	for i := range r.Rounds {
		rd := &r.Rounds[i]
		k := RoundMeasure{USD: millionths(spent[&rd.Agent]), TrialUSD: millionths(spent[rd.Trial])}
		if rd.Review != nil {
			k.ReviewUSD = millionths(spent[&rd.Review.Agent] + spent[rd.Review.Confirm])
		}
		k.Why, k.Said = whyRound(r.Rounds, i)
		k.Trial, k.Review = rd.tried(), rd.reviewed()
		m.Rounds = append(m.Rounds, k)
	}
	if len(r.Rounds) > 0 {
		m.First = r.Rounds[0].passed(len(r.Rounds) == 1)
	}
	m.Took = r.took()
	return m, millionths(total)
}

// took is how long each step was at the work. With anything that ran and does not say for how long, as in the reports of
// before kamar kept it, nothing is said of any: the rest alone would look quicker than it was.
func (r measured) took() *Took {
	var t Took
	kept := true
	ran := func(step *float64, res *agent.Result) {
		if res == nil {
			return
		}
		*step += res.Duration.Seconds()
		kept = kept && (res.Duration > 0 || res.SessionID == "" && res.CostUSD == 0 && res.Turns == 0)
	}
	command := func(step *float64, o gates.Outcome) {
		*step += o.Duration.Seconds()
		kept = kept && (o.Duration > 0 || !o.OK || o.Skipped != "")
	}
	if r.Plan != nil {
		ran(&t.Prepare, &r.Plan.Agent)
	}
	if r.Setup != nil {
		command(&t.Prepare, *r.Setup)
	}
	for i := range r.Rounds {
		rd := &r.Rounds[i]
		ran(&t.Build, &rd.Agent)
		ran(&t.Try, rd.Trial)
		for _, g := range rd.Gates {
			command(&t.Check, g)
		}
		if rd.Review != nil {
			ran(&t.Review, &rd.Review.Agent)
			ran(&t.Review, rd.Review.Confirm)
		}
	}
	if !kept || t.Build == 0 {
		return nil
	}
	return &t
}

// planned is what the planner made of its issue, as metrics.AgentsOf tells it.
func (r measured) planned() string {
	ready := r.Plan.Verdict == PlanReady && r.Plan.Text != ""
	switch {
	case r.Plan.Invalid != "":
		return PlanInvalid
	case r.Plan.Waited || !ready && len(r.Plan.Questions) > 0:
		return PlanWaited
	case ready:
		return PlanReady
	}
	return PlanInvalid
}

// tried is whether the agent of a round tried its change, by what it says it ran; empty when it had no turn to.
func (rd measuredRound) tried() string {
	if !rd.Tried && rd.Trial == nil {
		return ""
	}
	if NotRun(strings.TrimPrefix(strings.TrimSpace(rd.Verified), "Verified:")) {
		return TrialNotRun
	}
	return TrialTried
}

// NotRun says whether what an agent says after "Verified:" is that it did not try its change, or nothing.
func NotRun(verified string) bool {
	said := strings.ToLower(strings.TrimSpace(verified))
	return said == "" || strings.HasPrefix(said, "not run")
}

// reviewed is what the reviewer of a round said of it; empty when none looked at it.
func (rd measuredRound) reviewed() string {
	v := rd.Review
	switch {
	case v == nil:
		return ""
	case v.Agent.IsError || v.Tampered || v.Invalid != "":
		return ReviewNoVerdict
	case !rd.approved():
		return ReviewSentBack
	}
	for _, f := range v.Findings {
		if f.Unconfirmed == "" {
			return ReviewMinors
		}
	}
	return ReviewApproved
}

// passed is how a round went, as Measure.First says it. Only says it was the only one.
func (rd measuredRound) passed(only bool) string {
	switch {
	case rd.Cut || rd.Asked != "" || rd.Agent.IsError || len(rd.Unproven) > 0 || len(rd.Undone) > 0 || !gates.Passed(rd.Gates):
		return ""
	case rd.Review != nil && !rd.approved():
		return ""
	case rd.Review != nil || len(rd.Gates) > 0:
		return FirstApproved
	case only:
		return FirstUnjudged
	}
	return ""
}

// approved says whether its reviewer approved it, as factory.Review.Approved does. A reviewer that failed left no finding
// and no verdict.
func (rd measuredRound) approved() bool {
	v := rd.Review
	return !v.Agent.IsError && !v.Tampered && v.Invalid == "" && !slices.ContainsFunc(v.Findings, func(f struct {
		Severity    string `json:"severity"`
		Unconfirmed string `json:"unconfirmed"`
	}) bool {
		return f.Severity == "blocker" || f.Severity == "major"
	})
}

// whyRound is why a round was needed, and the first line of what the user asked in it: also in the first one, when the task
// starts again with something they said because it could not start before.
func whyRound(rounds []measuredRound, i int) (why, said string) {
	rd := rounds[i]
	if i == 0 {
		_, said = whyTold(rd.Told)
		return WhyTask, said
	}
	if rd.Told != "" {
		return whyTold(rd.Told)
	}
	before := rounds[i-1]
	switch {
	case rd.Minors:
		return WhyMinors, ""
	case !gates.Passed(before.Gates):
		return WhyGates, ""
	case len(before.Unproven) > 0 || len(before.Undone) > 0:
		return WhyEvidence, ""
	case before.Review != nil && !before.approved():
		return WhyReview, ""
	}
	return WhyUnfinished, ""
}

// whyTold is why a round that was told something was needed, by how that starts: what kamar tells on its own always starts
// the same way. A round that goes on after a cut may be told again what the user asked in the one before, and one with
// decisions to change may be told what the user added to them.
func whyTold(told string) (why, said string) {
	told = strings.TrimSpace(told)
	for _, start := range []string{ComputerBack, PausedBack, MovedOn} {
		if rest, ok := strings.CutPrefix(told, start); ok {
			_, rest, _ = strings.Cut(rest, strings.TrimSpace(toldBefore))
			if rest = strings.TrimSpace(rest); rest != "" {
				_, said = whyTold(rest)
			}
			return WhyCut, said
		}
	}
	if reason.Tells(told, reason.DecisionsAgainst) {
		if _, more, ok := strings.Cut(told, userAlso); ok {
			_, said = whyTold(more)
		}
		return WhyDecisions, said
	}
	for _, k := range []struct {
		code reason.Code
		why  string
	}{{reason.CIFailed, WhyCI}, {reason.BaseConflicts, WhyConflicts}, {reason.BaseBroke, WhyBase}, {reason.SecretStored, WhyUser}} {
		if reason.Tells(told, k.code) {
			return k.why, ""
		}
	}
	return WhyUser, firstSaid(told)
}

// firstSaid is the first line of what the user asked in what a task was told.
func firstSaid(told string) string {
	line, _, _ := strings.Cut(asked(told), "\n")
	text := []rune(strings.TrimSpace(line))
	if len(text) > saidMost {
		return string(text[:saidMost-1]) + "…"
	}
	return string(text)
}

// saidMost is how many characters are kept of the first line of what the user asked.
const saidMost = 200

// Measures are those of the tasks of ids that ended, by id.
func (s *Store) Measures(ids []string) (map[string]Measure, error) {
	type kept struct {
		task string
		m    Measure
	}
	found, err := many(s.read, `SELECT task, measure FROM task_measures WHERE task IN (SELECT value FROM json_each(?))`, func(row scanner) (kept, error) {
		var k kept
		var text string
		if err := row.Scan(&k.task, &text); err != nil {
			return k, err
		}
		return k, json.Unmarshal([]byte(text), &k.m)
	}, jsonList(ids))
	out := make(map[string]Measure, len(found))
	for _, k := range found {
		out[k.task] = k.m
	}
	return out, err
}

// Spoken is one time the user, or a session of theirs, told a task something. To go on, After is how the task stood and
// Round the round it went on to, as Reply has them; while it worked there is neither, and Said is the first line of it.
type Spoken struct {
	Task  string
	After State
	Round int
	Said  string
}

// SpokenTo is every time the user, or a session of theirs, told the tasks of ids something, by task, in order.
func (s *Store) SpokenTo(ids []string) (map[string][]Spoken, error) {
	list := jsonList(ids)
	found, err := many(s.read, `SELECT task, after, round, '' AS text, at FROM task_replies WHERE by != ? AND task IN (SELECT value FROM json_each(?))
		UNION ALL SELECT task, '', 0, text, at FROM task_messages WHERE sender = '' AND task IN (SELECT value FROM json_each(?)) ORDER BY at`, func(row scanner) (Spoken, error) {
		var sp Spoken
		var text, at string
		err := row.Scan(&sp.Task, &sp.After, &sp.Round, &text, &at)
		sp.Said = firstSaid(strings.TrimSpace(text))
		return sp, err
	}, ByKamar, list, list)
	out := map[string][]Spoken{}
	for _, sp := range found {
		out[sp.Task] = append(out[sp.Task], sp)
	}
	return out, err
}

// IssuesNoted are when the issues of kamar's own of refs were noted, by their reference.
func (s *Store) IssuesNoted(refs []string) (map[string]time.Time, error) {
	type noted struct {
		ref string
		at  time.Time
	}
	found, err := many(s.read, `SELECT ref, created_at FROM own_issues WHERE ref IN (SELECT value FROM json_each(?))`, func(row scanner) (noted, error) {
		var n noted
		var at string
		err := row.Scan(&n.ref, &at)
		n.at = parse(at)
		return n, err
	}, jsonList(refs))
	out := make(map[string]time.Time, len(found))
	for _, n := range found {
		if !n.at.IsZero() {
			out[n.ref] = n.at
		}
	}
	return out, err
}

// MissOff is the code of a MergeMiss whose repository merges no pull request on its own.
const MissOff = "off"

// MergeMiss is what a task's pull request lacked to go in on its own as kamar saw it merged: the first of its conditions
// it did not meet, MissOff, or no code when it lacked nothing.
type MergeMiss struct {
	Repo   string
	Number int
	Task   string
	Code   string
	Detail string
	At     time.Time
}

// KeepMergeMiss keeps what a pull request lacked, once: what it lacks later is not what it lacked as it merged.
func (s *Store) KeepMergeMiss(m MergeMiss) error {
	_, err := s.db.Exec(`INSERT INTO merge_misses (repo, number, task, code, detail, at) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		m.Repo, m.Number, m.Task, m.Code, m.Detail, stamp(m.At))
	return err
}

// MergeMissOf is what a pull request lacked as it merged, and whether kamar kept it.
func (s *Store) MergeMissOf(repo string, number int) (MergeMiss, bool, error) {
	m := MergeMiss{Repo: repo, Number: number}
	var at string
	err := s.read.QueryRow(`SELECT task, code, detail, at FROM merge_misses WHERE repo = ? AND number = ?`, repo, number).Scan(&m.Task, &m.Code, &m.Detail, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return m, false, nil
	}
	m.At = parse(at)
	return m, err == nil, err
}

// MergeMisses are what the pull requests of refs lacked as they merged, of those kamar kept it of.
func (s *Store) MergeMisses(refs []PullRef) (map[PullRef]MergeMiss, error) {
	found, err := many(s.read, `SELECT repo, number, task, code, detail, at FROM json_each(?) r CROSS JOIN merge_misses
		ON repo = r.value ->> '$.repo' AND number = r.value ->> '$.number'`, func(row scanner) (MergeMiss, error) {
		var m MergeMiss
		var at string
		err := row.Scan(&m.Repo, &m.Number, &m.Task, &m.Code, &m.Detail, &at)
		m.At = parse(at)
		return m, err
	}, jsonList(refs))
	out := make(map[PullRef]MergeMiss, len(found))
	for _, m := range found {
		out[PullRef{Repo: m.Repo, Number: m.Number}] = m
	}
	return out, err
}
