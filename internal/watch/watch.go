// Package watch follows the pull requests and releases of the repositories kamar works on, everyone's and not only
// kamar's, and has each pull request briefed for a person.
package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
)

// GitHub is how the watcher reaches a repository's GitHub: the repository its source stands for, and a client.
type GitHub func(ctx context.Context, source string) (github.Repo, github.Client, error)

// Watcher keeps the configured repositories' pull requests and releases in the store and briefs the pull requests.
// Since is how far back it looks the first time, and how old a merged pull request may be to be briefed. Say, when
// set, gets a line on each brief and each thing that went wrong.
type Watcher struct {
	Store   *store.Store
	Factory factory.Factory
	Config  *config.Live
	GitHub  GitHub
	Since   time.Duration
	Say     func(string)
	// Closed, when set, hears of each pull request of a task's that got merged or closed, by the task's id, once.
	Closed func(ctx context.Context, task string)
	// Merged, when set, hears of each pull request kamar merges when ready, by "owner/name" and number, before kamar reads
	// it again from GitHub.
	Merged func(repo string, number int)
	// Decisions, when set, are the decision notes of the user's brain for a repository, by "owner/name", which the
	// briefer compares a change's decisions with.
	Decisions func(ctx context.Context, repo string) []memory.DecisionNote
	// Briefed, when set, hears of each brief written of a pull request, by "owner/name" and number.
	Briefed func(ctx context.Context, repo string, number int)
	// Secrets, when set, are the secrets of a repository, by its source, which the setup and the gates get when kamar
	// runs them on a pull request merged into its base.
	Secrets func(source string) map[string]string
	// Hosted, when set, are those with hosts, which they get a marker of.
	Hosted func(source string) []secretproxy.Secret
	now    func() time.Time
	fetch  func(github.Repo) string
	// PlanHeld, when set, says why the plan of the account the tasks of a computer go to, kamar's server when empty, keeps
	// them from starting there now, empty when it does not: no review of a pull request goes there then.
	PlanHeld func(machine string) string
	// LinearIssue, when set, is the text of an issue of Linear by its reference, empty when there is none, with an error
	// when there may be one and kamar cannot read it, or it is of another project than that of kamar's called project.
	LinearIssue func(ctx context.Context, project, ref string) (string, error)
	// NoRoom, when set, says whether the disk of kamar's server has no room for new work: it checks no pull request then.
	NoRoom func() bool
	// checkMerge, when set, stands for Factory.CheckMerged, as in tests.
	checkMerge func(context.Context, factory.MergeCheck) (factory.MergeChecked, error)
	mu         sync.Mutex
	// forbidden are the repositories whose checks GitHub would not let kamar read, already said.
	forbidden map[string]bool
	// oldWorkers are the checks, by task and computer, said to wait for kamar on that computer to be updated.
	oldWorkers map[string]bool
	// Streak is how many failures in a row of the check of a pull request on its moved base stop it until the user sees
	// to it in the Inbox, store.DefaultStreak unless set.
	Streak *store.Streak
	// undoing keeps the user from undoing a pull request twice at once.
	undoing sync.Mutex
	// Work, when set, counts the checks of pull requests on their moved base as merges kamar serve is doing.
	Work *busy.Work
	// checking is held while the checks of pull requests on their moved base run, and checks counts them.
	checking sync.Mutex
	checks   sync.WaitGroup
	// turns is held while the turn to catch up with a base is given, and what waits for it is kept.
	turns sync.Mutex
}

// Sync reads each configured repository's pull requests updated since it last looked, and its new releases.
func (w *Watcher) Sync(ctx context.Context) error {
	var errs []error
	for _, r := range w.Config.Get().Repos {
		if err := w.sync(ctx, r); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", repo.Name(r.Source), err))
		}
	}
	return errors.Join(errs...)
}

func (w *Watcher) sync(ctx context.Context, r config.Repo) error {
	gr, client, err := w.GitHub(ctx, r.Source)
	if err != nil {
		return err
	}
	name := gr.String()
	public, verr := client.Public(ctx, gr)
	if verr == nil {
		if err := w.Store.SetVisibility(name, public); err != nil {
			return err
		}
	}
	last, err := w.Store.Synced(name)
	if err != nil {
		return err
	}
	started := w.clock()
	since := started.Add(-w.since())
	if !last.IsZero() {
		since = last.Add(-time.Hour)
	}
	pulls, err := client.Pulls(ctx, gr, since, 300)
	if err != nil {
		return err
	}
	for _, p := range pulls {
		files, err := client.Files(ctx, gr, p.Number)
		if err != nil {
			return err
		}
		task := ""
		if id, ok := factory.TaskOfBranch(p.Head); ok {
			if t, err := w.Store.Get(id); err == nil && t.ID == id {
				task = id
			}
		} else if factory.PublicBranch(p.Head) {
			if task, err = w.Store.TaskOnBranch(p.Head); err != nil {
				return err
			}
		}
		before, berr := w.Store.GetPull(name, p.Number)
		if err := w.Store.SavePull(store.Pull{Repo: name, Pull: p, Files: files, TaskID: task}); err != nil {
			return err
		}
		// What merged before kamar last looked is not measured by the limits of now.
		if task != "" && p.Merged != nil && !last.IsZero() && p.Merged.After(since) {
			if err := w.keepMiss(r, name, p.Number); err != nil {
				return err
			}
		}
		if w.Closed != nil && task != "" && !p.Open() && (berr != nil || before.Pull.Open()) {
			w.Closed(ctx, task)
		}
		if task == "" && p.Open() && (berr != nil || before.Pull.HeadSHA != p.HeadSHA) {
			if err := w.pushed(name, p, berr != nil); err != nil {
				return err
			}
		}
	}
	// Only a repository GitHub says is public, or does not say, has the open pull requests of its tasks rewritten:
	// marking one public in kamar.yaml changes what kamar writes from then on, not what it wrote before.
	if public || verr != nil {
		if err := w.publicTexts(ctx, gr, client); err != nil {
			return err
		}
	}
	if err := w.releases(ctx, r, gr, client.Token); err != nil {
		return err
	}
	if r.Release.Branch == "" || w.Config.Get().ShipsOnMerge(r, name) {
		if err := w.ci(ctx, r, gr, client); err != nil {
			return err
		}
	}
	return w.Store.SetSynced(name, started)
}

// PublicText is the flag kept once kamar rewrote the title and text of a task's pull request for anyone to read.
func PublicText(name string, number int) string {
	return fmt.Sprintf("public-text:%s#%d", name, number)
}

// publicTexts rewrites, once, the title and text of the open pull requests of the tasks of a repository that is
// public now, or whose visibility GitHub did not say, when they were opened for a private one. Their branches stay as
// they are: kamar pushes nothing.
func (w *Watcher) publicTexts(ctx context.Context, gr github.Repo, client github.Client) error {
	name := gr.String()
	pulls, err := w.Store.Pulls(name, true, 1000)
	if err != nil {
		return err
	}
	for _, p := range pulls {
		if p.TaskID == "" || !p.Pull.Open() {
			continue
		}
		if done, _, err := w.Store.Flag(PublicText(name, p.Pull.Number)); err != nil {
			return err
		} else if done != "" {
			continue
		}
		t, err := w.Store.Get(p.TaskID)
		if err != nil {
			continue
		}
		var r factory.Report
		if json.Unmarshal(t.Report, &r) != nil || r.Public {
			continue
		}
		if err := client.EditPR(ctx, gr, p.Pull.Number, w.Factory.PullRequest(r, queue.TaskOf(t, w.Config.Get().TaskSettings(t.Source)), true)); err != nil {
			w.say("%s#%d, of task %s, still says what only made sense in kamar: %v", name, p.Pull.Number, t.ID, err)
			continue
		}
		if err := w.Store.SetFlag(PublicText(name, p.Pull.Number), "done"); err != nil {
			return err
		}
		w.say("%s is public: kamar rewrote the title and text of #%d, of task %s, for anyone to read", name, p.Pull.Number, t.ID)
	}
	return nil
}

// releases records the repository's releases it has not yet: each new tag that matches its pattern, with the merged
// pull requests it is the first to carry, or each merge into its release branch.
func (w *Watcher) releases(ctx context.Context, r config.Repo, gr github.Repo, token string) error {
	name := gr.String()
	known, err := w.Store.Releases(name, 1000)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, k := range known {
		seen[k.Name] = true
	}
	pulls, err := w.Store.Pulls(name, false, 1000)
	if err != nil {
		return err
	}
	if r.Release.Branch != "" {
		for _, p := range pulls {
			if p.Pull.Merged == nil || p.Pull.Base != r.Release.Branch || seen[fmt.Sprintf("#%d", p.Pull.Number)] {
				continue
			}
			rel := store.Release{Repo: name, Name: fmt.Sprintf("#%d", p.Pull.Number), SHA: p.Pull.MergeCommit, At: *p.Pull.Merged, Pulls: []int{p.Pull.Number}}
			if err := w.Store.SaveRelease(rel); err != nil {
				return err
			}
		}
		return nil
	}
	pattern := r.Release.TagPattern()
	dir := repo.CloneDir(w.Factory.Data, r.Source)
	var tags []repo.Tag
	var clone repo.Clone
	repo.Locked(dir, func() {
		if clone, err = repo.Sync(ctx, r.Source, dir, token); err != nil {
			return
		}
		if err = clone.Fetch(ctx, w.fetchURL(gr), token, "+refs/tags/*:refs/tags/*"); err != nil {
			return
		}
		tags, err = clone.Tags(ctx, pattern)
	})
	if err != nil {
		return err
	}
	oldest := w.clock().Add(-w.since())
	for i, t := range tags {
		if seen[t.Name] || t.At.Before(oldest) {
			continue
		}
		rel := store.Release{Repo: name, Name: t.Name, SHA: t.SHA, At: t.At}
		for _, p := range pulls {
			if p.Pull.Merged == nil || p.Pull.MergeCommit == "" || !clone.Contains(ctx, t.SHA, p.Pull.MergeCommit) {
				continue
			}
			if i > 0 && clone.Contains(ctx, tags[i-1].SHA, p.Pull.MergeCommit) {
				continue
			}
			rel.Pulls = append(rel.Pulls, p.Pull.Number)
		}
		slices.Sort(rel.Pulls)
		if err := w.Store.SaveRelease(rel); err != nil {
			return err
		}
	}
	return nil
}

// Wanting lists the pull requests that need a brief, newest first: the open ones whose brief read an older commit, or
// that have none, and the merged ones never briefed that are no older than Since.
func (w *Watcher) Wanting() ([]store.Pull, error) {
	pulls, err := w.Store.Pulls("", false, 1000)
	if err != nil {
		return nil, err
	}
	oldest := w.clock().Add(-w.since())
	var out []store.Pull
	for _, p := range pulls {
		merged := p.Pull.Merged != nil && p.Pull.Merged.After(oldest) && len(p.Brief) == 0
		if p.Stale() || merged {
			out = append(out, p)
		}
	}
	return out, nil
}

// Automatic says whether kamar briefs a repository's pull requests on its own, by the repository's briefs setting
// and its visibility: on its own when it is private, and only when asked when it is public, where anyone may open a
// pull request, or when kamar does not know yet.
func Automatic(briefs, visibility string) bool {
	switch briefs {
	case config.BriefsAuto:
		return true
	case config.BriefsAsk:
		return false
	}
	return visibility == "private"
}

// BriefNext briefs up to n of the pull requests that need it, those of repositories briefed on their own and those
// the user asked for, and returns how many it briefed. One no task of kamar's made, and the user did not ask for,
// waits until the quiet time of kamar.yaml has gone by since its last push, and until the next day once it got the day's
// briefs. A brief after an
// earlier one tells what changed since. A brief that fails is kept with its error, so the same commit is not tried
// again, along with the earlier brief, which still tells what the pull request was.
func (w *Watcher) BriefNext(ctx context.Context, n int) (int, error) {
	pulls, err := w.Wanting()
	if err != nil {
		return 0, err
	}
	sources := map[string]config.Repo{}
	clients := map[string]github.Client{}
	for _, r := range w.Config.Get().Repos {
		gr, c, err := w.GitHub(ctx, r.Source)
		if err != nil {
			continue
		}
		sources[gr.String()], clients[gr.String()] = r, c
	}
	seen, err := w.Store.Visibilities()
	if err != nil {
		return 0, err
	}
	cfg := w.Config.Get()
	day := w.clock().In(cfg.Location()).Format(time.DateOnly)
	done := 0
	for _, p := range pulls {
		if done == n || ctx.Err() != nil {
			break
		}
		r, ok := sources[p.Repo]
		asked := p.AskedNow()
		if !ok || !(Automatic(r.Briefs, seen[p.Repo]) || asked) {
			continue
		}
		mine := p.TaskID != ""
		if !asked && !mine {
			if hold, err := w.holdBrief(p, cfg, day); err != nil {
				return done, err
			} else if hold {
				continue
			}
		}
		gr, _ := github.Named(p.Repo)
		var before *factory.Brief
		if old, ok := readBrief(p); ok && old.Good() {
			before = &old
		}
		token := clients[p.Repo].Token
		if _, c, err := w.GitHub(ctx, r.Source); err == nil {
			token = c.Token
		}
		review, since := w.reviewOf(p)
		b, err := w.Factory.Brief(ctx, factory.PullRequest{
			Source: r.Source, FetchURL: w.fetchURL(gr), Token: token, Number: p.Pull.Number,
			Title: p.Pull.Title, Body: p.Pull.Body, Author: p.Pull.Author, Head: p.Pull.Head, HeadSHA: p.Pull.HeadSHA,
			Base: p.Pull.Base, BaseSHA: p.Pull.BaseSHA, Context: w.context(p), Before: before, Review: review, Decisions: w.decisions(ctx, p.Repo),
		})
		if ctx.Err() != nil {
			return done, nil
		}
		if err != nil {
			if before != nil {
				b = *before
			}
			b.Error = err.Error()
			w.say("%s#%d: %v", p.Repo, p.Pull.Number, err)
		} else {
			b.AcceptedSince = since
			w.say("briefed %s#%d: %s", p.Repo, p.Pull.Number, p.Pull.Title)
		}
		data, merr := json.Marshal(b)
		if merr != nil {
			return done, merr
		}
		if err := w.Store.SetBrief(p.Repo, p.Pull.Number, p.Pull.HeadSHA, data); err != nil {
			return done, err
		}
		if err == nil && w.Briefed != nil {
			w.Briefed(ctx, p.Repo, p.Pull.Number)
		}
		if err == nil && !asked && !mine {
			if err := w.countBrief(p, day); err != nil {
				return done, err
			}
		}
		done++
	}
	return done, nil
}

// reviewOf is how the reviewer of the task that made a pull request left its head, for its brief, empty without a task, and
// what it accepted once the change had gone out.
func (w *Watcher) reviewOf(p store.Pull) (string, []factory.Settled) {
	if p.TaskID == "" {
		return "", nil
	}
	t, err := w.Store.Get(p.TaskID)
	r := reportOf(t)
	if err != nil || !r.ApprovedAt(p.Pull.HeadSHA) {
		return factory.BriefUnapproved, nil
	}
	return factory.BriefApproved, r.AcceptedSince()
}

// ApprovedHead says the reviewer of the task that made a pull request approved the very commit it is at. Once the user
// removed the task, which the next sync takes off the pull request too, the brief of that commit still says so, unless it
// waited to be written again or could not be: only one of a task's is ever approved.
func ApprovedHead(s *store.Store, p store.Pull) bool {
	if p.TaskID != "" {
		if t, err := s.Get(p.TaskID); !errors.Is(err, store.ErrNotFound) {
			return err == nil && reportOf(t).ApprovedAt(p.Pull.HeadSHA)
		}
	}
	b, ok := readBrief(p)
	return ok && b.Approved() && b.Error == "" && b.SHA == p.Pull.HeadSHA && p.BriefSHA == b.SHA
}

// reportOf is the whole report of a task, empty when it has none to read.
func reportOf(t store.Task) factory.Report {
	var r factory.Report
	if json.Unmarshal(t.Report, &r) != nil {
		return factory.Report{}
	}
	return r
}

// refused says the reviewer of the task that made a pull request read its head once more and did not approve it, once the
// task no longer runs nor is queued: until then, its next round may well bring another commit.
func (w *Watcher) refused(p store.Pull) bool {
	t, err := w.Store.Get(p.TaskID)
	return err == nil && t.State != store.Queued && t.State != store.Running && reportOf(t).RefusedAt(p.Pull.HeadSHA)
}

// SettleBriefs brings the briefs up to date with what the reviewer said of the commit their pull request is at, in every
// pass, since no other brief is written of a commit that has one. One written before it was approved, as when the user has a
// stopped task go on, loses its risks; one of an open pull request whose task stopped with its reviewer no longer
// approving the same commit is as one of an older commit, for BriefNext to write it again with its risks; and an open one
// keeps what was accepted once the change had gone out, for the lists, which read no whole report. It runs no agent, so it
// does not wait for the plan.
func (w *Watcher) SettleBriefs() error {
	pulls, err := w.Store.Pulls("", false, 1000)
	if err != nil {
		return err
	}
	oldest := w.clock().Add(-w.since())
	for _, p := range pulls {
		if p.TaskID == "" || !p.Pull.Open() && (p.Pull.Merged == nil || p.Pull.Merged.Before(oldest)) {
			continue
		}
		b, ok := readBrief(p)
		if !ok || b.Review != factory.BriefUnapproved && !p.Pull.Open() {
			continue
		}
		review, since := w.reviewOf(p)
		sha, ofHead := p.BriefSHA, b.SHA == p.Pull.HeadSHA
		switch {
		case review == factory.BriefApproved && (b.Review == factory.BriefUnapproved || sha == "" && ofHead || !slices.Equal(b.AcceptedSince, since)):
			if b.Review == factory.BriefUnapproved {
				b.Settle()
			}
			if b.AcceptedSince = since; ofHead {
				sha = b.SHA
			}
		case b.Approved() && ofHead && sha == b.SHA && b.Error == "" && w.refused(p):
			// With an error, it is one that could not be written again, which is not tried twice at the same commit.
			sha = ""
		default:
			continue
		}
		data, err := json.Marshal(b)
		if err != nil {
			return err
		}
		if err := w.Store.SetBrief(p.Repo, p.Pull.Number, sha, data); err != nil {
			return err
		}
	}
	return nil
}

// BriefsOnDay is the flag that keeps how many briefs kamar wrote on its own of a pull request no task of kamar's made,
// and on which day, in the user's time zone, as "2006-01-02 n".
func BriefsOnDay(name string, number int) string {
	return fmt.Sprintf("briefs-day:%s#%d", name, number)
}

// PushedAt is the flag that keeps the head of a pull request no task of kamar's made and when kamar saw it pushed,
// as "<sha> <RFC 3339 time>".
func PushedAt(name string, number int) string {
	return fmt.Sprintf("pushed-at:%s#%d", name, number)
}

// pushed records that a pull request no task of kamar's made has a new head: now, or, the first time kamar sees the
// pull request, when GitHub says it last moved, if that was earlier.
func (w *Watcher) pushed(name string, p github.Pull, first bool) error {
	at := w.clock()
	if first && !p.Updated.IsZero() && p.Updated.Before(at) {
		at = p.Updated
	}
	return w.Store.SetFlag(PushedAt(name, p.Number), p.HeadSHA+" "+at.UTC().Format(time.RFC3339))
}

// lastPush is when kamar saw the pull request's head pushed, or, when it kept no record of that head, when GitHub
// says the pull request last moved.
func (w *Watcher) lastPush(p store.Pull) (time.Time, error) {
	v, _, err := w.Store.Flag(PushedAt(p.Repo, p.Pull.Number))
	if err != nil {
		return time.Time{}, err
	}
	if sha, at, ok := strings.Cut(v, " "); ok && sha == p.Pull.HeadSHA {
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			return t, nil
		}
	}
	return p.Pull.Updated, nil
}

// holdBrief says whether a pull request no task of kamar's made waits for its brief: while it is open and its last
// push is within the quiet time, so that a run of pushes gets one brief and not one each, or once kamar wrote on its
// own as many of its briefs as it may on day.
func (w *Watcher) holdBrief(p store.Pull, cfg config.Config, day string) (bool, error) {
	if p.Pull.Open() {
		last, err := w.lastPush(p)
		if err != nil {
			return false, err
		}
		if w.clock().Sub(last) < cfg.BriefQuiet() {
			return true, nil
		}
	}
	n, err := w.briefsOn(p, day)
	return n >= cfg.BriefsADay(), err
}

// briefsOn is how many briefs kamar wrote on its own of a pull request on day.
func (w *Watcher) briefsOn(p store.Pull, day string) (int, error) {
	v, _, err := w.Store.Flag(BriefsOnDay(p.Repo, p.Pull.Number))
	if err != nil {
		return 0, err
	}
	on, count, _ := strings.Cut(v, " ")
	if on != day {
		return 0, nil
	}
	n, _ := strconv.Atoi(count)
	return n, nil
}

// countBrief counts one more brief kamar wrote on its own of a pull request on day; those that failed do not count.
func (w *Watcher) countBrief(p store.Pull, day string) error {
	n, err := w.briefsOn(p, day)
	if err != nil {
		return err
	}
	return w.Store.SetFlag(BriefsOnDay(p.Repo, p.Pull.Number), fmt.Sprintf("%s %d", day, n+1))
}

func (w *Watcher) decisions(ctx context.Context, name string) []memory.DecisionNote {
	if w.Decisions == nil || len(w.Config.Get().PullDecisions.Asked()) == 0 {
		return nil
	}
	return w.Decisions(ctx, name)
}

func readBrief(p store.Pull) (factory.Brief, bool) {
	var b factory.Brief
	return b, len(p.Brief) > 0 && json.Unmarshal(p.Brief, &b) == nil
}

// context is what kamar knows of why a pull request was made: the task it came from, what its agent said and what
// its reviewer found.
// notesMonth is how far back kamar writes the notes of releases on its own, and notesEach how many of the latest
// releases of each repository: older ones get theirs when the user opens them.
const (
	notesMonth = 30 * 24 * time.Hour
	notesEach  = 3
)

// NotesNext writes the notes of up to n releases that have none, newest first: the latest few of each repository
// briefed on its own, from the last month, once each pull request they carry has its brief, or an hour after they
// went out; from their commits, when they carry no pull requests. It returns how many it wrote.
func (w *Watcher) NotesNext(ctx context.Context, n int) (int, error) {
	seen, err := w.Store.Visibilities()
	if err != nil {
		return 0, err
	}
	repos := map[string]config.Repo{}
	for _, r := range w.Config.Get().Repos {
		if gr, _, err := w.GitHub(ctx, r.Source); err == nil {
			repos[gr.String()] = r
		}
	}
	rels, err := w.Store.Releases("", 1000)
	if err != nil {
		return 0, err
	}
	now := w.clock()
	each := map[string]int{}
	done := 0
	for k, rel := range rels {
		if done == n || ctx.Err() != nil {
			break
		}
		r, ok := repos[rel.Repo]
		if !ok || !Automatic(r.Briefs, seen[rel.Repo]) {
			continue
		}
		each[rel.Repo]++
		if each[rel.Repo] > notesEach || now.Sub(rel.At) > notesMonth || len(rel.Notes) > 0 {
			continue
		}
		if !w.briefed(rel) && now.Sub(rel.At) < time.Hour {
			continue
		}
		in := ReleaseInput(ctx, w.Store, repo.CloneDir(w.Factory.Data, r.Source), r.Release.TagPattern(), rel, Previous(rels[k+1:], rel.Repo))
		if len(in.Pulls) == 0 && len(in.Commits) == 0 {
			continue
		}
		notes, err := w.Factory.ReleaseNotes(ctx, in)
		if ctx.Err() != nil {
			return done, nil
		}
		if err != nil {
			notes = factory.ReleaseNotes{Error: err.Error(), Written: now.UTC()}
		}
		data, err := json.Marshal(notes)
		if err != nil {
			return done, err
		}
		if err := w.Store.SetReleaseNotes(rel.Repo, rel.Name, data); err != nil {
			return done, err
		}
		done++
		w.say("wrote the notes of %s %s", rel.Repo, rel.Name)
	}
	return done, nil
}

// briefed says whether each pull request a release carries that kamar follows has its brief, or tried for one.
func (w *Watcher) briefed(rel store.Release) bool {
	for _, n := range rel.Pulls {
		if p, err := w.Store.GetPull(rel.Repo, n); err == nil && len(p.Brief) == 0 {
			return false
		}
	}
	return true
}

// Previous is the name of the release of repo that came before, in releases older than it, newest first.
func Previous(older []store.Release, repo string) string {
	for _, o := range older {
		if o.Repo == repo {
			return o.Name
		}
	}
	return ""
}

// releaseCommits is how many of a release's commits its notes read, at most.
const releaseCommits = 150

// ReleaseInput is what kamar knows of a release to write its notes: each pull request it carries, with its brief,
// or, when it carries none, its commits since the release before, read from kamar's clone at dir.
func ReleaseInput(ctx context.Context, s *store.Store, dir, tags string, rel store.Release, previous string) factory.ReleaseInput {
	in := factory.ReleaseInput{Repo: rel.Repo, Name: rel.Name, Previous: previous, At: rel.At}
	if len(rel.Pulls) == 0 && dir != "" {
		to := rel.SHA
		if to == "" {
			to = rel.Name
		}
		repo.Locked(dir, func() {
			in.Commits, _ = repo.Clone{Dir: dir}.Commits(ctx, previous, to, tags, releaseCommits)
		})
		return in
	}
	for _, n := range rel.Pulls {
		rp := factory.ReleasePull{Number: n}
		if p, err := s.GetPull(rel.Repo, n); err == nil {
			rp.Title, rp.Author, rp.Body = p.Pull.Title, p.Pull.Author, p.Pull.Body
			var b factory.Brief
			if json.Unmarshal(p.Brief, &b) == nil && b.Good() {
				rp.Summary, rp.Why = b.Summary, b.Why
				for _, c := range b.Changes {
					rp.Areas = append(rp.Areas, strings.TrimSpace(c.Area+": "+c.What))
				}
				for _, k := range b.Risks {
					rp.Risks = append(rp.Risks, k.Level+": "+k.What)
				}
			}
			// A brief of before, with the risks it found, keeps them.
			rp.Approved = len(rp.Risks) == 0 && ApprovedHead(s, p)
		}
		in.Pulls = append(in.Pulls, rp)
	}
	return in
}

func (w *Watcher) context(p store.Pull) string {
	if p.TaskID == "" {
		return ""
	}
	t, err := w.Store.Get(p.TaskID)
	if err != nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "kamar made it as task %s", t.ID)
	if t.Issue != "" {
		fmt.Fprintf(&b, ", for the Linear issue %s", t.Issue)
	}
	b.WriteString(". The task:\n" + strings.TrimSpace(t.Text) + "\n")
	var r factory.Report
	if json.Unmarshal(t.Report, &r) == nil {
		last := r.Last()
		if s := strings.TrimSpace(last.Agent.Text); s != "" {
			b.WriteString("\nWhat its agent said when it finished:\n" + s + "\n")
		}
		if verified, _ := r.Verified(); last.Minors && verified != "" {
			// The round at the minor findings does not try the change again: the trial of the approved change stands.
			b.WriteString("\nHow its agent tried the change the reviewer approved, before its round at the minor findings: " + verified + "\n")
		} else if last.Kept > 0 && verified != "" {
			b.WriteString("\nHow its agent tried the change the reviewer had approved, which stands since nothing that runs changed in it: " + verified + "\n")
		}
		if v := r.Judged().Review; v != nil && v.Summary != "" {
			b.WriteString("\nWhat its reviewer said: " + v.Summary + "\n")
			for _, f := range v.Findings {
				fmt.Fprintf(&b, "- [%s] %s: %s", f.Severity, f.File, f.Problem)
				if !f.Open() {
					fmt.Fprintf(&b, " (found as %s; a second reading of the code did not confirm it, and nobody has to fix it: %s)", f.Was, f.Unconfirmed)
				}
				b.WriteString("\n")
			}
		}
	}
	return b.String()
}

// Overlaps lists, for each open pull request, by "owner/name#number", the other open ones of its repository that
// touch one of its files.
func Overlaps(pulls []store.Pull) map[string][]int {
	byFile := map[string][]store.Pull{}
	for _, p := range pulls {
		if !p.Pull.Open() {
			continue
		}
		for _, f := range p.Files {
			byFile[p.Repo+":"+f.Path] = append(byFile[p.Repo+":"+f.Path], p)
		}
	}
	out := map[string][]int{}
	for _, ps := range byFile {
		for _, a := range ps {
			key := fmt.Sprintf("%s#%d", a.Repo, a.Pull.Number)
			for _, b := range ps {
				if b.Pull.Number != a.Pull.Number && !slices.Contains(out[key], b.Pull.Number) {
					out[key] = append(out[key], b.Pull.Number)
				}
			}
		}
	}
	for k := range out {
		slices.Sort(out[k])
	}
	return out
}

// fetchURL is where the repository's refs are fetched from: its GitHub address, unless a test sets another.
func (w *Watcher) fetchURL(gr github.Repo) string {
	if w.fetch != nil {
		return w.fetch(gr)
	}
	return gr.CloneURL()
}

func (w *Watcher) since() time.Duration {
	if w.Since > 0 {
		return w.Since
	}
	return 14 * 24 * time.Hour
}

func (w *Watcher) clock() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}

func (w *Watcher) say(format string, args ...any) {
	if w.Say != nil {
		w.Say(fmt.Sprintf(format, args...))
	}
}
