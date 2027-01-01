package watch

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

// With automerge: safe, kamar marks a pull request of one of its tasks to be merged when ready, squashed, once it
// meets every condition Assess checks, and takes its mark off as soon as one fails. It never takes off a mark the user
// put, and never puts one again where the user took off kamar's.

// ByKamar is the flag that says kamar marked a pull request to be merged on its own: the commit it marked it at, or
// Declined once the user took kamar's mark off.
func ByKamar(name string, number int) string {
	return fmt.Sprintf("automerge-by-kamar:%s#%d", name, number)
}

// Declined is what ByKamar keeps once the user took off kamar's mark.
const Declined = "declined"

// MergedAlone is the prefix of the flags that say, by a task's id, that its pull request was merged with nobody
// asking, and which one.
const MergedAlone = "merged-alone:"

// ChecksRead is the flag that keeps the checks of a pull request as kamar last read them, as Checked.
func ChecksRead(name string, number int) string { return fmt.Sprintf("checks:%s#%d", name, number) }

// Checked is what kamar last read of a pull request's checks on a commit.
type Checked struct {
	SHA     string `json:"sha"`
	Total   int    `json:"total"`
	Pending int    `json:"pending"`
	Failed  int    `json:"failed"`
	Passed  int    `json:"passed"`
}

// CheckedOf sums up checks read on a commit.
func CheckedOf(sha string, checks []github.Check) Checked {
	c := Checked{SHA: sha, Total: len(checks)}
	for _, ch := range checks {
		switch {
		case ch.Status != "completed":
			c.Pending++
		case ch.Failed():
			c.Failed++
		case ch.Conclusion == "success":
			c.Passed++
		}
	}
	return c
}

// KeepChecks keeps what kamar read of a pull request's checks.
func KeepChecks(s *store.Store, name string, number int, c Checked) error {
	checked, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return s.SetFlag(ChecksRead(name, number), string(checked))
}

// Missing is a condition a pull request does not meet to be merged on its own, by its code, with what it found.
type Missing struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

func (m Missing) String() string {
	if m.Detail == "" {
		return m.Code
	}
	return m.Code + " (" + m.Detail + ")"
}

// The conditions a pull request may miss.
const (
	MissTask      = "task"      // its task did not end done; Detail is its state
	MissReview    = "review"    // its reviewer did not approve it, or left findings unfixed; Detail is accepted when it approved it again and accepted something new since
	MissGates     = "gates"     // the gates of its last round did not pass
	MissProofs    = "proofs"    // the evidence map of its last round is missing or incomplete
	MissHead      = "head"      // its commit is not the one its reviewer read
	MissChecks    = "checks"    // Detail: none, pending, failed, unread when kamar has not read them on its commit, stale when they passed before its base moved and the gates fail on it merged into the base as it is now, or rechecking while kamar has yet to run the gates on it so after a merge that touches it
	MissProtected = "protected" // it touches a protected path; Detail is the first
	MissSize      = "size"      // it changes too many lines; Detail is how many, and the most it may
	MissBrief     = "brief"     // Detail: stale when its brief did not read its commit, risks when it marks new ones
	MissTests     = "tests"     // it weakens tests, or kamar could not read them, as its last round found; Detail is the first
)

// Verdict is whether kamar merges a pull request of one of its tasks on its own: the repository's setting, and what
// the pull request misses, nothing when it meets every condition.
type Verdict struct {
	Mode    string    `json:"mode"`
	Ready   bool      `json:"ready"`
	Missing []Missing `json:"missing"`
	// Marked says kamar marked it to be merged, and Declined that the user took kamar's mark off.
	Marked   bool `json:"marked,omitempty"`
	Declined bool `json:"declined,omitempty"`
}

// Assess says whether kamar merges an open pull request of one of its tasks on its own, from what the store knows of
// it: its task, its brief and its checks as kamar last read them. It is for showing it: it reads no whole report.
func Assess(s *store.Store, r config.Repo, p store.Pull) Verdict {
	t, err := s.Glance(p.TaskID)
	if err != nil {
		t = store.Task{}
	}
	return assess(s, r, p, t)
}

// judge is Assess for kamar to go by: from the whole report of the task as it is at that moment, since a round may have
// ended after the pass began and brought the briefs up to date.
func judge(s *store.Store, r config.Repo, p store.Pull) Verdict {
	t, err := s.Get(p.TaskID)
	if err != nil {
		t = store.Task{}
	}
	return assess(s, r, p, t)
}

func assess(s *store.Store, r config.Repo, p store.Pull, t store.Task) Verdict {
	v := Verdict{Mode: config.AutoMergeOff, Missing: []Missing{}}
	if r.MergesSafe() {
		v.Mode = config.AutoMergeSafe
	}
	var checked *Checked
	if raw, _, _ := s.Flag(ChecksRead(p.Repo, p.Pull.Number)); raw != "" {
		var c Checked
		if json.Unmarshal([]byte(raw), &c) == nil {
			checked = &c
		}
	}
	v.Missing = append(v.Missing, Lacks(r, p, t, checked, baseState(s, p))...)
	v.Ready = v.Mode == config.AutoMergeSafe && len(v.Missing) == 0 && p.Pull.Open()
	mark, _, _ := s.Flag(ByKamar(p.Repo, p.Pull.Number))
	method, _, _ := s.Flag(AutoMerge(p.Repo, p.Pull.Number))
	v.Marked = method != "" && mark != "" && mark != Declined
	v.Declined = mark == Declined
	return v
}

// keepMiss keeps the first condition a merged pull request of a task did not meet to go in on its own, as kamar first sees
// it merged, with its brief, which only the whole pull request has.
func (w *Watcher) keepMiss(r config.Repo, name string, number int) error {
	if _, kept, err := w.Store.MergeMissOf(name, number); err != nil || kept {
		return err
	}
	p, err := w.Store.GetPull(name, number)
	if err != nil {
		return err
	}
	m := store.MergeMiss{Repo: name, Number: number, Task: p.TaskID, At: *p.Pull.Merged}
	alone, _, err := w.Store.Flag(MergedAlone + p.TaskID)
	if err != nil {
		return err
	}
	if alone != name+"#"+strconv.Itoa(number) {
		v := judge(w.Store, r, p)
		switch {
		case v.Mode == config.AutoMergeOff:
			m.Code = store.MissOff
		case len(v.Missing) > 0:
			m.Code, m.Detail = v.Missing[0].Code, v.Missing[0].Detail
		}
	}
	return w.Store.KeepMergeMiss(m)
}

// OnlyWaits says whether nothing is missing but what still runs to end.
func OnlyWaits(missing []Missing) bool {
	return !slices.ContainsFunc(missing, func(m Missing) bool { return m.Code != MissChecks || m.Detail != "pending" && m.Detail != "rechecking" })
}

// baseState is how the pull request stands with what came into its base since its checks on GitHub ran: stale when
// its gates failed on its head merged into its base as it is now, rechecking while kamar has yet to run them on it after
// a merge that touches it, and empty otherwise.
func baseState(s *store.Store, p store.Pull) string {
	stale, _, _ := s.Flag(StaleChecks(p.Repo, p.Pull.Number))
	pending, _, _ := s.Flag(BasePending(p.Repo, p.Pull.Number))
	return BaseState(p, stale, pending)
}

// BaseState is what Lacks takes of how a pull request stands with its base, by the flags StaleChecks and BasePending.
func BaseState(p store.Pull, stale, pending string) string {
	switch {
	case stale != "" && stale == p.Pull.HeadSHA:
		return "stale"
	case pending != "":
		return "rechecking"
	}
	return ""
}

// Lacks lists every condition the pull request does not meet, in the order they are checked. Base is what BaseState
// says of it.
func Lacks(r config.Repo, p store.Pull, t store.Task, checked *Checked, base string) []Missing {
	var out []Missing
	miss := func(code, detail string) { out = append(out, Missing{Code: code, Detail: detail}) }
	var rep factory.Report
	if report := t.Outlined(); len(report) > 0 {
		_ = json.Unmarshal(report, &rep)
	}
	last := rep.Last()
	var b factory.Brief
	briefed := json.Unmarshal(p.Brief, &b) == nil
	// A list's task has no whole report: the brief keeps for it what was accepted since.
	accepted := b.AcceptedSince
	if len(t.Report) > 0 {
		accepted = rep.AcceptedSince()
	}

	if t.ID == "" || t.State != store.Done {
		miss(MissTask, string(t.State))
	}
	if v := last.Review; v == nil || !v.Approved() || len(v.Open()) > 0 || len(last.Left) > 0 {
		miss(MissReview, "")
	} else if len(accepted) > 0 {
		miss(MissReview, "accepted")
	}
	if len(last.Gates) == 0 || !gates.Passed(last.Gates) {
		miss(MissGates, "")
	}
	// The round at the minor findings, and one that kept the trial of the approved change, are not tried again: the
	// evidence map of the round the reviewer approved stands.
	proven := rep.Proven()
	if len(proven.Proofs) == 0 || len(proven.Unproven) > 0 || slices.ContainsFunc(proven.Proofs, func(pr factory.Proof) bool {
		return pr.NotDone == "" && len(pr.Files) == 0
	}) {
		miss(MissProofs, "")
	}
	if len(rep.Log) == 0 || rep.Log[len(rep.Log)-1].SHA != p.Pull.HeadSHA {
		miss(MissHead, "")
	}
	switch {
	case base != "":
		miss(MissChecks, base)
	case checked == nil || checked.SHA != p.Pull.HeadSHA:
		miss(MissChecks, "unread")
	case checked.Total == 0:
		miss(MissChecks, "none")
	case checked.Failed > 0:
		miss(MissChecks, "failed")
	case checked.Pending > 0:
		miss(MissChecks, "pending")
	case checked.Passed == 0:
		miss(MissChecks, "none")
	}
	if rep.Weakened.Any() {
		miss(MissTests, rep.Weakened.Lines()[0])
	}
	if path := protectedIn(p.Files, r.Protected()); path != "" {
		miss(MissProtected, path)
	}
	lines := 0
	for _, f := range p.Files {
		lines += f.Additions + f.Deletions
	}
	if lines > r.MaxLines() {
		miss(MissSize, fmt.Sprintf("%d/%d", lines, r.MaxLines()))
	}
	switch {
	case p.BriefSHA != p.Pull.HeadSHA || !briefed || !b.Good() || b.Error != "" || b.Tampered ||
		(b.SHA != "" && b.SHA != p.Pull.HeadSHA):
		miss(MissBrief, "stale")
	case slices.ContainsFunc(b.Risks, func(k factory.BriefRisk) bool { return k.New }):
		miss(MissBrief, "risks")
	}
	return out
}

// protectedIn is the first path of files, or where one of them was before it was renamed, that matches one of the
// patterns, where ** spans folders; empty when none does.
func protectedIn(files []github.File, patterns []string) string {
	var res []*regexp.Regexp
	for _, p := range patterns {
		if p = strings.TrimPrefix(strings.TrimSpace(p), "/"); p != "" {
			res = append(res, globRE(p))
		}
	}
	for _, f := range files {
		for _, path := range []string{f.Path, f.Previous} {
			if path != "" && slices.ContainsFunc(res, func(re *regexp.Regexp) bool { return re.MatchString(path) }) {
				return path
			}
		}
	}
	return ""
}

func globRE(pattern string) *regexp.Regexp {
	if strings.HasSuffix(pattern, "/") {
		pattern += "**"
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); {
		switch {
		case strings.HasPrefix(pattern[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 3
		case strings.HasPrefix(pattern[i:], "**"):
			b.WriteString(".*")
			i += 2
		case pattern[i] == '*':
			b.WriteString("[^/]*")
			i++
		case pattern[i] == '?':
			b.WriteString("[^/]")
			i++
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
			i++
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// automerging says whether Follow looks at a pull request for automerge: one of a task's, on a repository with
// automerge: safe or that kamar marked before. One that undoes another never is.
func (w *Watcher) automerging(r config.Repo, name string, p store.Pull) bool {
	if p.TaskID == "" {
		return false
	}
	if undoes, _, _ := w.Store.Flag(RevertOf(name, p.Pull.Number)); undoes != "" {
		return false
	}
	mark, _, _ := w.Store.Flag(ByKamar(name, p.Pull.Number))
	return r.MergesSafe() || (mark != "" && mark != Declined)
}

// automerge keeps what kamar read of a pull request's checks, when it could read them, and marks the pull
// request to be merged, or takes kamar's mark off, by Assess. It returns how the pull request is to be merged now,
// empty when it is not.
func (w *Watcher) automerge(r config.Repo, name string, p store.Pull, method string, checks []github.Check, read bool) (string, error) {
	if p.TaskID == "" {
		return method, nil
	}
	if read {
		if err := KeepChecks(w.Store, name, p.Pull.Number, CheckedOf(p.Pull.HeadSHA, checks)); err != nil {
			return method, err
		}
	}
	mark, _, _ := w.Store.Flag(ByKamar(name, p.Pull.Number))
	mine := mark != "" && mark != Declined
	if method != "" && !mine {
		return method, nil
	}
	v := judge(w.Store, r, p)
	if !read {
		// Without the checks of now, kamar puts no mark, and keeps its own unless something else says to take it off.
		if !mine || method == "" {
			return method, nil
		}
		v.Missing = slices.DeleteFunc(v.Missing, func(m Missing) bool { return m == Missing{Code: MissChecks, Detail: "unread"} })
		v.Ready = v.Mode == config.AutoMergeSafe && len(v.Missing) == 0 && p.Pull.Open()
	}
	switch {
	case v.Ready && method == "" && mark != Declined:
		if err := w.Store.SetFlag(ByKamar(name, p.Pull.Number), p.Pull.HeadSHA); err != nil {
			return "", err
		}
		if err := errors.Join(w.Store.SetFlag(AutoMerge(name, p.Pull.Number), "squash"), w.Store.SetFlag(AskedAt(name, p.Pull.Number), "")); err != nil {
			return "", err
		}
		w.say("%s#%d meets every condition: kamar merges it by itself once GitHub lets it", name, p.Pull.Number)
		return "squash", nil
	case v.Ready:
		return method, nil
	case method != "":
		if err := w.unmark(name, p.Pull.Number); err != nil {
			return method, err
		}
		why := "automerge is off"
		if v.Mode == config.AutoMergeSafe && len(v.Missing) > 0 {
			why = v.Missing[0].String()
		}
		w.say("%s#%d no longer merges by itself: %s", name, p.Pull.Number, why)
	}
	return "", nil
}

func (w *Watcher) unmark(name string, number int) error {
	return errors.Join(Unasked(w.Store, name, number), w.Store.SetFlag(ByKamar(name, number), ""))
}

// markedAt is the commit kamar marked a pull request to be merged at, empty when the mark, if any, is the user's.
func (w *Watcher) markedAt(name string, number int) string {
	mark, _, _ := w.Store.Flag(ByKamar(name, number))
	if mark == Declined {
		return ""
	}
	return mark
}

// merged says a pull request was merged when ready and, when kamar marked it, keeps that its task's pull request was
// merged with nobody asking.
func (w *Watcher) merged(name string, p store.Pull) error {
	if w.Merged != nil {
		w.Merged(name, p.Pull.Number)
	}
	if w.markedAt(name, p.Pull.Number) == "" {
		w.say("merged %s#%d, as asked, now that it was ready", name, p.Pull.Number)
		return nil
	}
	w.say("merged %s#%d by itself: %s", name, p.Pull.Number, p.Pull.Title)
	if p.TaskID != "" {
		if err := w.Store.SetFlag(MergedAlone+p.TaskID, name+"#"+strconv.Itoa(p.Pull.Number)); err != nil {
			return err
		}
	}
	return w.Store.SetFlag(ByKamar(name, p.Pull.Number), "")
}
