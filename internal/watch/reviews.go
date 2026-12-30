package watch

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
)

// Where the review of a pull request of a person kamar reviews stands: it waits for its commits to stop or its checks to
// end, its task waits in the queue or runs, it is reviewed as it is now, or it is not, for one of the reasons below.
const (
	ReviewWaitsCommits = "waiting_for_commits"
	ReviewWaitsCI      = "waiting_for_ci"
	ReviewQueued       = "queued"
	ReviewRunning      = "reviewing"
	ReviewedNow        = "reviewed"
	NotReviewed        = "not_reviewed"
)

// Why a pull request is not reviewed yet. Each passes: kamar reviews it once it does.
const (
	NoPlan     = "plan_limit"
	NoMore     = "daily_limit"
	NoComputer = "no_computer"
	NoLuck     = "failed"
	NoStopped  = "stopped"
)

const (
	// ciPatience is how long past the wait for its commits a review waits for checks that still run.
	ciPatience = time.Hour
	// reviewTries is how many times in a row a review may fail before it waits, reviewRest at first and twice as long
	// each time after, up to maxReviewRest.
	reviewTries   = 2
	reviewRest    = time.Hour
	maxReviewRest = 24 * time.Hour
)

// chosen are the open pull requests of a repository whose authors kamar reviews: none of a task of kamar's.
func (w *Watcher) chosen(cfg config.Config, r config.Repo, name string) ([]store.Pull, error) {
	pulls, err := w.Store.OpenPulls(name)
	return slices.DeleteFunc(pulls, func(p store.Pull) bool {
		return p.TaskID != "" || !p.Pull.Open() || !cfg.ReviewsPullsOf(r.Source, p.Pull.Author)
	}), err
}

// reviewedRepo is a repository of kamar's with the open pull requests in it that kamar reviews, as the store has them.
// Reached says kamar gets to it on GitHub now, with client.
type reviewedRepo struct {
	repo    config.Repo
	name    string
	gr      github.Repo
	client  github.Client
	reached bool
	pulls   []store.Pull
}

// reviewed are the repositories kamar reviews pull requests in, or did, with those to review; and which of its
// repositories it cannot tell the name of on GitHub now, by their sources.
func (w *Watcher) reviewed(ctx context.Context, cfg config.Config, open []store.PullReview) (out []reviewedRepo, unnamed []string, err error) {
	states, err := w.Store.PullReviewStates("")
	if err != nil {
		return nil, nil, err
	}
	for _, r := range cfg.Repos {
		if len(cfg.ProjectNamed(r.InProject()).ReviewsOf) == 0 && len(open) == 0 && len(states) == 0 {
			continue
		}
		gr, client, gerr := w.GitHub(ctx, r.Source)
		if gerr != nil {
			// Sync says so. What kamar has of its pull requests goes by its name alone.
			if gr, err = github.Upstream(ctx, r.Source); err != nil {
				unnamed = append(unnamed, r.Source)
				continue
			}
		}
		rr := reviewedRepo{repo: r, name: gr.String(), gr: gr, client: client, reached: gerr == nil}
		if rr.pulls, err = w.chosen(cfg, r, rr.name); err != nil {
			return nil, nil, err
		}
		out = append(out, rr)
	}
	// Cut halfway, as when kamar stops, it may have missed the name of a repository that has one.
	return out, unnamed, ctx.Err()
}

// StopReviews stops the reviews of the pull requests that are no longer to review, as those merged or closed or of
// someone no longer chosen, for them to leave their slot, and forgets where they stood. It reads no pull request from
// GitHub, for one repository kamar does not reach to keep none of the others.
func (w *Watcher) StopReviews(ctx context.Context) error {
	open, err := w.Store.OpenPullReviews()
	if err != nil {
		return err
	}
	repos, unnamed, err := w.reviewed(ctx, w.Config.Get(), open)
	if err != nil {
		return err
	}
	return w.stopReviews(open, repos, unnamed)
}

func (w *Watcher) stopReviews(open []store.PullReview, repos []reviewedRepo, unnamed []string) error {
	wanted := func(repo string, number int) bool {
		return slices.ContainsFunc(repos, func(r reviewedRepo) bool {
			return r.name == repo && slices.ContainsFunc(r.pulls, func(p store.Pull) bool { return p.Pull.Number == number })
		})
	}
	var errs []error
	for _, o := range open {
		if wanted(o.Repo, o.Number) {
			continue
		}
		if t, err := w.Store.Glance(o.Task); err == nil && slices.Contains(unnamed, t.Source) {
			continue
		}
		if asked, err := w.Store.StopAsked(o.Task); err == nil && asked {
			// It stops already, once its computer hears of it.
			continue
		}
		if _, err := w.Store.Cancel(o.Task, store.Stop{By: store.StopByKamar, Name: store.PartPull, Reason: "the pull request is no longer one to review"}); err != nil && !errors.Is(err, store.ErrNotFound) {
			errs = append(errs, err)
			continue
		}
		w.say("%s#%d is no longer to review: kamar stops its review", o.Repo, o.Number)
	}
	states, err := w.Store.PullReviewStates("")
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, v := range states {
		if len(unnamed) > 0 && !slices.ContainsFunc(repos, func(r reviewedRepo) bool { return r.name == v.Repo }) {
			// It may be of one whose name kamar cannot tell now, and hold that the user asked for it.
			continue
		}
		if !wanted(v.Repo, v.Number) {
			errs = append(errs, w.Store.DropPullReviewState(v.Repo, v.Number))
		}
	}
	return errors.Join(errs...)
}

// ReviewNext moves on the reviews of the pull requests of the people each project has chosen: it stops those that are no
// longer to do, and queues, one at a time, the next one that has waited what it has to. One queued for a computer that
// cannot take it now, as one that is off, leaves the queue for the others to go on. The review itself is a task, which
// runs wherever tasks do: this only reads GitHub, and takes no longer than that.
func (w *Watcher) ReviewNext(ctx context.Context) error {
	cfg := w.Config.Get()
	open, err := w.Store.OpenPullReviews()
	if err != nil {
		return err
	}
	repos, unnamed, err := w.reviewed(ctx, cfg, open)
	if err != nil {
		return err
	}
	type next struct {
		in   reviewedRepo
		pull store.Pull
		step reviewStep
	}
	var ready []next
	var errs []error
	for i, r := range repos {
		if !r.reached {
			// All that can be told of its reviews is whether the one in the queue can run where it is.
			for _, p := range r.pulls {
				if !slices.ContainsFunc(open, func(o store.PullReview) bool { return o.Repo == p.Repo && o.Number == p.Pull.Number }) {
					continue
				}
				if step, err := w.reviewStep(ctx, cfg, r, p); err != nil {
					errs = append(errs, fmt.Errorf("the review of %s#%d: %w", r.name, p.Pull.Number, err))
				} else if step.state.State != "" {
					if err := w.keepReview(p, step.state); err != nil {
						return err
					}
				}
			}
			continue
		}
		if err := w.readOlder(ctx, r.gr, r.client, cfg.ProjectNamed(r.repo.InProject()).ReviewsOf); err != nil {
			errs = append(errs, err)
		}
		if repos[i].pulls, err = w.chosen(cfg, r.repo, r.name); err != nil {
			return err
		}
		for _, p := range repos[i].pulls {
			step, err := w.reviewStep(ctx, cfg, r, p)
			if err != nil {
				errs = append(errs, fmt.Errorf("the review of %s#%d: %w", r.name, p.Pull.Number, err))
				continue
			}
			if step.start {
				ready = append(ready, next{r, p, step})
				step.state = store.PullReviewState{State: ReviewQueued}
			}
			if step.state.State != "" {
				if err := w.keepReview(p, step.state); err != nil {
					return err
				}
			}
		}
	}
	if err := w.stopReviews(open, repos, unnamed); err != nil {
		errs = append(errs, err)
	}
	if open, err = w.Store.OpenPullReviews(); err != nil || len(open) > 0 || len(ready) == 0 || ctx.Err() != nil {
		return errors.Join(append(errs, err)...)
	}
	// What the user asked for goes first, then the pull request that has waited longest.
	slices.SortStableFunc(ready, func(a, b next) int {
		if a.step.byHand != b.step.byHand {
			if a.step.byHand {
				return -1
			}
			return 1
		}
		return a.pull.Pull.Created.Compare(b.pull.Pull.Created)
	})
	n := ready[0]
	if err := w.startReview(ctx, cfg, n.in, n.pull, n.step); err != nil {
		errs = append(errs, fmt.Errorf("the review of %s#%d: %w", n.in.name, n.pull.Pull.Number, err))
	}
	return errors.Join(errs...)
}

// reviewStep is what the review of a pull request does next: where it stands, and whether it can start, on the computer
// machine names as a task does, by hand or not, with how its checks are.
type reviewStep struct {
	state   store.PullReviewState
	start   bool
	machine string
	byHand  bool
	ci      factory.PullCI
}

// reviewStep takes the task of a review out of the queue when it can no longer run as it is there: its pull request has
// another head or base, or no computer it may run on can take it now.
func (w *Watcher) reviewStep(ctx context.Context, cfg config.Config, r reviewedRepo, p store.Pull) (reviewStep, error) {
	var out reviewStep
	now := w.clock()
	reviews, err := w.Store.PullReviews(p.Repo, p.Pull.Number)
	if err != nil {
		return out, err
	}
	kept, _, err := w.Store.PullReviewStateOf(p.Repo, p.Pull.Number)
	if err != nil {
		return out, err
	}
	not := func(reason, why string, until time.Time) (reviewStep, error) {
		out.state = store.PullReviewState{State: NotReviewed, Reason: reason, Why: why, Until: until}
		return out, nil
	}
	ours := func(v store.PullReview) bool { return v.SHA == p.Pull.HeadSHA && v.Base == p.Pull.Base }
	if len(reviews) > 0 && reviews[0].State == store.ReviewOpen {
		last := reviews[0]
		t, err := w.Store.Glance(last.Task)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return out, err
		}
		if t.State == store.Running {
			out.state.State = ReviewRunning
			return out, nil
		}
		reason, why := "", "the pull request changed before its review began"
		if ours(last) {
			var on string
			on, reason, why, err = w.reviewOn(t.Machine, t.Source)
			if err == nil && reason == "" && on != t.Machine {
				err = w.Store.ChangeMachineOfIdle(t.ID, on)
			}
			if err != nil || reason == "" {
				out.state.State = ReviewQueued
				return out, err
			}
		}
		stopping, err := w.Store.Cancel(last.Task, store.Stop{By: store.StopByKamar, Name: store.PartPull, Reason: why})
		if err != nil {
			return out, err
		}
		if last.ByHand {
			// It is still to do, as the user asked.
			if err := w.Store.AskPullReview(p.Repo, p.Pull.Number, last.Asked); err != nil {
				return out, err
			}
			kept.Asked = last.Asked
		}
		if stopping {
			// A computer took it in between: the next pass sees how it ended.
			out.state.State = ReviewRunning
			return out, nil
		}
		if !r.reached {
			if reason == "" {
				return out, nil
			}
			return not(reason, why, time.Time{})
		}
		reviews = reviews[1:]
	}
	out.byHand = !kept.Asked.IsZero()
	if !out.byHand {
		if i := slices.IndexFunc(reviews, func(v store.PullReview) bool { return v.State == store.ReviewDone }); i >= 0 && ours(reviews[i]) {
			out.state.State = ReviewedNow
			return out, nil
		}
		if p.Pull.Draft {
			return out, w.Store.DropPullReviewState(p.Repo, p.Pull.Number)
		}
	}
	pushed, err := w.lastPush(p)
	if err != nil {
		return out, err
	}
	quiet := pushed.Add(cfg.BriefQuiet())
	if !out.byHand && now.Before(quiet) {
		out.state = store.PullReviewState{State: ReviewWaitsCommits, Until: quiet}
		return out, nil
	}
	if !out.byHand {
		var failed []store.PullReview
		for _, v := range reviews {
			if !ours(v) || v.State != store.ReviewFailed {
				break
			}
			if !planFull(v) {
				failed = append(failed, v)
			}
		}
		if len(reviews) > 0 && ours(reviews[0]) && reviews[0].State == store.ReviewStopped && !reviews[0].StoppedByKamar() {
			return not(NoStopped, "someone stopped its review: ask for it again, or it is reviewed with its next commit", time.Time{})
		}
		if n := len(failed) - reviewTries; n >= 0 {
			until := failed[0].Asked.Add(min(reviewRest<<min(n, 10), maxReviewRest))
			if now.Before(until) {
				return not(NoLuck, fmt.Sprintf("its review failed %d times in a row: %s", len(failed), failed[0].Why), until)
			}
		}
		day := now.In(cfg.Location())
		midnight := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
		today := 0
		for _, v := range reviews {
			if !v.ByHand && !v.Asked.Before(midnight) && !planFull(v) && v.State != store.ReviewStopped {
				today++
			}
		}
		if most := cfg.BriefsADay(); today >= most {
			return not(NoMore, fmt.Sprintf("kamar reviewed it %d times today, the most it does on its own in a day", today), midnight.AddDate(0, 0, 1))
		}
	}
	if out.ci, err = readCI(ctx, r.client, r.gr, p.Pull.HeadSHA); err != nil && now.Before(quiet.Add(ciPatience)) && !out.byHand {
		return out, err
	}
	if out.ci.State == factory.CIRunning && !out.byHand && now.Before(quiet.Add(ciPatience)) {
		out.state = store.PullReviewState{State: ReviewWaitsCI, Until: quiet.Add(ciPatience)}
		return out, nil
	}
	on, reason, why, err := w.reviewOn(queue.MachineOf(w.Store, cfg, "", r.repo.Source), r.repo.Source)
	switch {
	case err != nil:
		return out, err
	case reason != "":
		return not(reason, why, time.Time{})
	}
	out.start, out.machine = true, on
	return out, nil
}

// planFull says a review ended for the plan's limit, which counts neither as a failure nor as one of the day's.
func planFull(v store.PullReview) bool {
	var r factory.PullReview
	return v.State == store.ReviewFailed && json.Unmarshal(v.Result, &r) == nil && r.PlanFull
}

// reviewOn is where a review of the repository at source that may run on machine, as a task keeps it, runs now, busy or
// not; or, when no computer can take it, the reason and why. One for any computer goes to a computer of its own when the
// plan holds one that goes before it, which would keep the review waiting for it.
func (w *Watcher) reviewOn(machine, source string) (on, reason, why string, err error) {
	places, err := w.Store.Places(time.Now())
	if err != nil {
		return "", "", "", err
	}
	held := ""
	for _, p := range places {
		if machine == store.AnyMachine && !p.TakesAny(source) || machine != store.AnyMachine && (p.Name != store.MachineKey(machine) || !p.Takes(source)) ||
			!p.On || p.Slots == 0 || p.NoReviews {
			continue
		}
		here := p.Name
		if here == store.ServerMachine {
			here = ""
		}
		if w.PlanHeld != nil {
			if why := w.PlanHeld(here); why != "" {
				held = cmp.Or(held, why)
				continue
			}
		}
		if held == "" {
			here = machine
		}
		return here, "", "", nil
	}
	switch {
	case held != "":
		return "", NoPlan, held, nil
	case machine == store.AnyMachine:
		return "", NoComputer, "no computer that can take work now takes the tasks of its repository", nil
	}
	return "", NoComputer, cmp.Or(machine, "kamar's server") + ", where it goes, cannot take work now: it is off, paused, without room, or does not take the tasks of its repository", nil
}

// readCI reads how the checks of a commit stand; unread, with the error, when it cannot, and with none when GitHub does
// not let kamar.
func readCI(ctx context.Context, client github.Client, gr github.Repo, sha string) (factory.PullCI, error) {
	checks, err := client.Checks(ctx, gr, sha)
	if err != nil {
		if strings.Contains(err.Error(), ": 403 ") {
			err = nil
		}
		return factory.PullCI{State: factory.CIUnread}, err
	}
	ci := factory.PullCI{State: factory.CIPassed}
	for _, c := range checks {
		switch {
		case c.Failed():
			ci.Failed = append(ci.Failed, c.Name)
		case c.Status != "completed":
			ci.Running = append(ci.Running, c.Name)
		}
	}
	switch {
	case len(checks) == 0:
		ci.State = factory.CINone
	case len(ci.Running) > 0:
		ci.State = factory.CIRunning
	case len(ci.Failed) > 0:
		ci.State = factory.CIFailed
	}
	return ci, nil
}

func (w *Watcher) keepReview(p store.Pull, v store.PullReviewState) error {
	v.Repo, v.Number, v.SHA, v.Base = p.Repo, p.Pull.Number, p.Pull.HeadSHA, p.Pull.Base
	changed, err := w.Store.SetPullReviewState(v)
	if changed && v.State == NotReviewed {
		w.say("%s#%d is not reviewed: %s", p.Repo, p.Pull.Number, v.Why)
	}
	return err
}

// readOlder reads, once for each person a project chooses, the pull requests they had open from before kamar looks at
// the repository, for them to be reviewed too.
func (w *Watcher) readOlder(ctx context.Context, gr github.Repo, client github.Client, people []string) error {
	name := gr.String()
	flag := func(login string) string { return fmt.Sprintf("reviews-older:%s:%s", name, strings.ToLower(login)) }
	var unread []string
	for _, l := range people {
		if done, _, err := w.Store.Flag(flag(l)); err != nil {
			return err
		} else if done == "" {
			unread = append(unread, l)
		}
	}
	if len(unread) == 0 {
		return nil
	}
	pulls, err := client.Pulls(ctx, gr, time.Time{}, 1000)
	if err != nil {
		return err
	}
	for _, p := range pulls {
		if !p.Open() || !slices.ContainsFunc(unread, func(l string) bool { return strings.EqualFold(l, p.Author) }) {
			continue
		}
		if _, err := w.Store.GetPull(name, p.Number); err == nil {
			continue
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		files, err := client.Files(ctx, gr, p.Number)
		if err != nil {
			return err
		}
		if err := w.Store.SavePull(store.Pull{Repo: name, Pull: p, Files: files}); err != nil {
			return err
		}
	}
	for _, l := range unread {
		if err := w.Store.SetFlag(flag(l), "read"); err != nil {
			return err
		}
	}
	return nil
}

// startReview queues the task that reviews a pull request, with all its agent is given.
func (w *Watcher) startReview(ctx context.Context, cfg config.Config, in reviewedRepo, p store.Pull, step reviewStep) error {
	r, name, gr, client := in.repo, in.name, in.gr, in.client
	var err error
	ask := factory.PullAsk{Repo: name, Number: p.Pull.Number, FetchURL: w.fetchURL(gr), Title: p.Pull.Title, Body: p.Pull.Body, Author: p.Pull.Author,
		Head: p.Pull.Head, HeadSHA: p.Pull.HeadSHA, Base: p.Pull.Base, CI: step.ci}
	ask.Issues, ask.Unread = w.linkedIssues(ctx, cfg, in, p)
	if ask.Said, err = saidOf(ctx, client, gr, p.Pull.Number); err != nil {
		return err
	}
	st, err := client.PullState(ctx, gr, p.Pull.Number)
	if err != nil {
		return err
	}
	if st.State != "" && st.State != "open" {
		return nil
	}
	// One of an earlier commit, as what is left when the last one failed, would tell of another change.
	if b, ok := readBrief(p); ok && b.Good() && b.SHA == p.Pull.HeadSHA {
		ask.Brief = briefText(b)
	}
	open, err := w.Store.OpenPulls(name)
	if err != nil {
		return err
	}
	for _, o := range open {
		if o.Pull.Head == p.Pull.Base && o.Pull.Number != p.Pull.Number {
			ask.After = o.Pull.Number
		}
	}
	reviews, err := w.Store.PullReviews(name, p.Pull.Number)
	if err != nil {
		return err
	}
	for _, v := range reviews {
		var before factory.PullReview
		if v.State == store.ReviewDone && json.Unmarshal(v.Result, &before) == nil {
			ask.Before = &before
			break
		}
	}
	seen, err := w.Store.Visibilities()
	if err != nil {
		return err
	}
	// One whose visibility kamar does not know counts as public, as everywhere it writes for GitHub.
	ask.Public = r.Public || seen[name] != "private"
	data, err := json.Marshal(ask)
	if err != nil {
		return err
	}
	title := "Review of pull request %s#%d: %s"
	if factory.Spanish(cfg.TaskSettings(r.Source).Language) {
		title = "Revisión del PR %s#%d: %s"
	}
	t := store.Task{Source: r.Source, Base: p.Pull.Base, Text: fmt.Sprintf(title, name, p.Pull.Number, p.Pull.Title),
		Machine: step.machine, Placed: true}
	t.Gates, _ = cfg.GatesOf(r.Source)
	added, err := w.Store.AddPullReview(t, store.PullReview{Repo: name, Number: p.Pull.Number, SHA: p.Pull.HeadSHA, Base: p.Pull.Base, ByHand: step.byHand, Ask: data}, w.clock())
	if err != nil {
		return err
	}
	w.say("task %s reviews %s#%d: %s", added.ID, name, p.Pull.Number, p.Pull.Title)
	return nil
}

// saidOf is what people said of a pull request on GitHub: its reviews, its comments and those on its lines, oldest first.
func saidOf(ctx context.Context, client github.Client, gr github.Repo, number int) ([]factory.PullSaid, error) {
	reviews, err := client.Reviews(ctx, gr, number)
	if err != nil {
		return nil, err
	}
	comments, err := client.IssueComments(ctx, gr, number, 100)
	if err != nil {
		return nil, err
	}
	lines, err := client.LineComments(ctx, gr, number)
	if err != nil {
		return nil, err
	}
	var out []factory.PullSaid
	for _, r := range reviews {
		out = append(out, factory.PullSaid{Author: r.Author, At: r.At, Review: strings.ToLower(r.State), Body: cutText(r.Body, 4000)})
	}
	for _, c := range comments {
		out = append(out, factory.PullSaid{Author: c.Author, At: c.At, Body: cutText(c.Body, 4000)})
	}
	for _, l := range lines {
		out = append(out, factory.PullSaid{Author: l.Author, At: l.At, Path: l.Path, Line: l.Line, Body: cutText(l.Body, 4000)})
	}
	slices.SortStableFunc(out, func(a, b factory.PullSaid) int { return a.At.Compare(b.At) })
	if most := 60; len(out) > most {
		out = out[len(out)-most:]
	}
	return out, nil
}

func cutText(s string, n int) string {
	if r := []rune(strings.TrimSpace(s)); len(r) > n {
		return string(r[:n]) + "…"
	}
	return strings.TrimSpace(s)
}

func briefText(b factory.Brief) string {
	lines := []string{b.Summary, b.Why}
	for _, r := range b.Risks {
		lines = append(lines, "Risk, "+r.Level+": "+r.What)
	}
	for _, c := range b.Check {
		lines = append(lines, "To look at: "+c)
	}
	if b.Beyond != "" {
		lines = append(lines, "Beyond what it was asked: "+b.Beyond)
	}
	return strings.Join(slices.DeleteFunc(lines, func(l string) bool { return l == "" }), "\n")
}

var (
	// closesRE and issueURL find an issue as #12, owner/name#12 or its whole address: the first after a word that links
	// it, as GitHub takes them, the second anywhere.
	closesRE = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?|part of|refs?)\b:?\s+([\w.-]+/[\w.-]+)?#(\d+)\b`)
	issueURL = regexp.MustCompile(`(https?://[^\s/]+/[\w.-]+/[\w.-]+)/issues/(\d+)\b`)
	linearRE = regexp.MustCompile(`\b[A-Z][A-Z0-9]{0,9}-[0-9]+\b`)
)

// hidden is what a description has out of sight, such as the "Closes #1" of an example in its template.
var hidden = regexp.MustCompile(`(?s)<!--.*?-->`)

// MayBeFor are the references of the issues somebody's pull request may be for, the likeliest first: those its branch or
// its title name, as in Linear, and those its description links on GitHub. They only look like it: UTF-8 does too. A bot's
// has none, as what it names is of the packages it updates.
func MayBeFor(p store.Pull) []string {
	if strings.HasSuffix(p.Pull.Author, "[bot]") {
		return nil
	}
	refs := linearRE.FindAllString(strings.ToUpper(p.Pull.Head)+"\n"+p.Pull.Title, -1)
	for _, m := range closesRE.FindAllStringSubmatch(hidden.ReplaceAllString(p.Pull.Body, ""), -1) {
		refs = append(refs, cmp.Or(m[1], p.Repo)+"#"+m[2])
	}
	var out []string
	for _, ref := range refs {
		if !slices.Contains(out, ref) && len(out) < mostRefs {
			out = append(out, ref)
		}
	}
	return out
}

// mostRefs is how many issues a pull request seems to name kamar tries to read at most.
const mostRefs = 8

// linearPatience is how long kamar waits in all for Linear to give the issues a pull request names.
const linearPatience = 30 * time.Second

// linkedIssues are the texts of the issues a pull request links in its description, on GitHub, or names in it, its title or
// its branch, in Linear, and, by their references, those there may be and it does not give: what looks like one of Linear
// may be anything, such as UTF-8, and one that is not there is left out. It gives none of another project: whoever wrote
// the pull request chose what it names, and its code runs beside what the agent reads.
func (w *Watcher) linkedIssues(ctx context.Context, cfg config.Config, in reviewedRepo, p store.Pull) (texts, unread []string) {
	type link struct {
		repo   string
		number int
	}
	var links []link
	add := func(repo, number string) {
		n, _ := strconv.Atoi(number)
		if l := (link{strings.ToLower(repo), n}); !slices.Contains(links, l) && len(links) < mostRefs {
			links = append(links, l)
		}
	}
	for _, m := range closesRE.FindAllStringSubmatch(p.Pull.Body, -1) {
		add(cmp.Or(m[1], in.name), m[2])
	}
	for _, m := range issueURL.FindAllStringSubmatch(p.Pull.Body, -1) {
		if gr, ok := github.ParseRemote(m[1]); ok {
			add(gr.String(), m[2])
		}
	}
	project := map[string]config.Repo{strings.ToLower(in.name): in.repo}
	if slices.ContainsFunc(links, func(l link) bool { return l.repo != strings.ToLower(in.name) }) {
		for _, r := range cfg.Repos {
			if gr, err := github.Upstream(ctx, r.Source); err == nil && r.InProject() == in.repo.InProject() {
				project[strings.ToLower(gr.String())] = r
			}
		}
	}
	for _, l := range links {
		if r, ok := project[l.repo]; ok {
			gr, client := in.gr, in.client
			var err error
			if r.Source != in.repo.Source {
				gr, client, err = w.GitHub(ctx, r.Source)
			}
			if err == nil {
				if i, err := client.Issue(ctx, gr, l.number); err == nil {
					texts = append(texts, fmt.Sprintf("%s#%d %s\n\n%s", gr, l.number, i.Title, i.Body))
					continue
				}
			}
		}
		unread = append(unread, fmt.Sprintf("%s#%d", l.repo, l.number))
	}
	if w.LinearIssue == nil {
		return texts, unread
	}
	var refs []string
	for _, ref := range linearRE.FindAllString(strings.ToUpper(p.Pull.Head)+"\n"+p.Pull.Title+"\n"+p.Pull.Body, -1) {
		if !slices.Contains(refs, ref) && len(refs) < mostRefs {
			refs = append(refs, ref)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, linearPatience)
	defer cancel()
	for _, ref := range refs {
		text, err := w.LinearIssue(ctx, in.repo.InProject(), ref)
		switch {
		case err != nil:
			w.say("the issue %s that %s#%d names: %v", ref, in.name, p.Pull.Number, err)
			unread = append(unread, ref)
		case text != "":
			texts = append(texts, text)
		}
	}
	return texts, unread
}

// ReviewNow is the review of a pull request as the user reads it: where it stands and why, until when it waits, and the
// last review there is, whole. Current says that review is of the pull request as it is now, and not of an earlier
// commit or of another base; Asked that the user asked for another by hand, which has not started.
type ReviewNow struct {
	State   string              `json:"state"`
	Reason  string              `json:"reason,omitempty"`
	Why     string              `json:"why,omitempty"`
	Until   *time.Time          `json:"until,omitempty"`
	Asked   bool                `json:"asked,omitempty"`
	Task    string              `json:"task,omitempty"`
	Current bool                `json:"current"`
	At      *time.Time          `json:"reviewed_at,omitempty"`
	Review  *factory.PullReview `json:"review,omitempty"`
}

// ReviewOf is the review of a pull request; nil when kamar neither reviews it nor did.
func ReviewOf(s *store.Store, p store.Pull) (*ReviewNow, error) {
	kept, ok, err := s.PullReviewStateOf(p.Repo, p.Pull.Number)
	if err != nil {
		return nil, err
	}
	reviews, err := s.PullReviews(p.Repo, p.Pull.Number)
	if err != nil || !ok && len(reviews) == 0 {
		return nil, err
	}
	v := &ReviewNow{State: kept.State, Reason: kept.Reason, Why: kept.Why, Asked: !kept.Asked.IsZero()}
	if !kept.Until.IsZero() {
		v.Until = &kept.Until
	}
	for _, r := range reviews {
		if r.State != store.ReviewDone {
			continue
		}
		var done factory.PullReview
		if err := json.Unmarshal(r.Result, &done); err != nil {
			return nil, fmt.Errorf("the review of %s#%d: %w", p.Repo, p.Pull.Number, err)
		}
		v.Review, v.At, v.Current = &done, &r.Ended, done.SHA == p.Pull.HeadSHA && done.Base == p.Pull.Base
		break
	}
	switch {
	case len(reviews) > 0 && reviews[0].State == store.ReviewOpen:
		v.Task = reviews[0].Task
		if t, err := s.Glance(v.Task); err == nil && t.State == store.Running {
			v.State, v.Reason, v.Why, v.Until = ReviewRunning, "", "", nil
		} else if v.State != NotReviewed {
			v.State, v.Reason, v.Why, v.Until = ReviewQueued, "", "", nil
		}
	case !p.Pull.Open():
		// Nobody reviews it any more: what there is, is how it was.
		v.State = ReviewedNow
		if !v.Current {
			v.State, v.Why = NotReviewed, "it is no longer open"
		}
		v.Until = nil
	case !ok:
		// Kamar does not review it now, as one of someone no longer chosen or a draft.
		if v.Review == nil {
			return nil, nil
		}
		v.State = ReviewedNow
		if !v.Current {
			v.State, v.Why = NotReviewed, "it changed since its review and kamar does not review it now: it is a draft, or nobody chose its author any more"
		}
	case v.Current && !v.Asked:
		v.State, v.Reason, v.Why, v.Until = ReviewedNow, "", "", nil
	case v.Asked && v.Reason != NoPlan && v.Reason != NoComputer:
		// Asked by hand it skips every other wait: it starts on the watcher's next pass.
		v.State, v.Reason, v.Why, v.Until = ReviewQueued, "", "", nil
	case v.State == "" || v.State == ReviewedNow || kept.SHA != p.Pull.HeadSHA || kept.Base != p.Pull.Base:
		// It changed since the watcher last looked, which has it wait for its commits to stop.
		v.State, v.Reason, v.Why, v.Until = ReviewWaitsCommits, "", "", nil
		if kept.State == ReviewRunning {
			v.State = ReviewQueued
		}
	}
	return v, nil
}

// AskReview has kamar review a pull request as it is now, without the wait nor the most of a day, once the user asks:
// one that is open and of a person the project of source has kamar review.
func AskReview(s *store.Store, cfg config.Config, source string, p store.Pull) error {
	switch {
	case !p.Pull.Open():
		return fmt.Errorf("%s#%d is not open: there is nothing to review before merging it", p.Repo, p.Pull.Number)
	case p.TaskID != "":
		return fmt.Errorf("%s#%d is of task %s, which has its own reviewer", p.Repo, p.Pull.Number, p.TaskID)
	case !cfg.ReviewsPullsOf(source, p.Pull.Author):
		return fmt.Errorf("%s is not one of the people whose pull requests kamar reviews in this project: choose them first", p.Pull.Author)
	}
	reviews, err := s.PullReviews(p.Repo, p.Pull.Number)
	if err != nil {
		return err
	}
	if len(reviews) > 0 && reviews[0].State == store.ReviewOpen && reviews[0].SHA == p.Pull.HeadSHA && reviews[0].Base == p.Pull.Base {
		return nil
	}
	return s.AskPullReview(p.Repo, p.Pull.Number, time.Now())
}
