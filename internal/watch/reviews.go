package watch

import (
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

// ReviewNext moves on the reviews of the pull requests of the people each project has chosen: it stops those of pull
// requests that are no longer to review, and queues, one at a time, the next one that has waited what it has to. The
// review itself is a task, which runs wherever tasks do: this only reads GitHub, and takes no longer than that.
func (w *Watcher) ReviewNext(ctx context.Context) error {
	cfg := w.Config.Get()
	open, err := w.Store.OpenPullReviews()
	if err != nil {
		return err
	}
	busy := len(open)
	wanted := map[string]bool{}
	type next struct {
		repo config.Repo
		name string
		pull store.Pull
		step reviewStep
	}
	var ready []next
	var errs []error
	read := true
	for _, r := range cfg.Repos {
		people := cfg.ProjectNamed(r.InProject()).ReviewsOf
		if len(people) == 0 && busy == 0 {
			continue
		}
		gr, client, err := w.GitHub(ctx, r.Source)
		if err != nil {
			// Sync says so.
			read = false
			continue
		}
		name := gr.String()
		if err := w.readOlder(ctx, gr, client, people); err != nil {
			errs = append(errs, err)
		}
		pulls, err := w.chosen(cfg, r, name)
		if err != nil {
			return err
		}
		if err := w.forgetReviews(name, pulls); err != nil {
			return err
		}
		for _, p := range pulls {
			key := fmt.Sprintf("%s#%d", name, p.Pull.Number)
			wanted[key] = true
			step, err := w.reviewStep(ctx, cfg, r, gr, client, p)
			if err != nil {
				errs = append(errs, fmt.Errorf("the review of %s: %w", key, err))
				continue
			}
			if step.drop != "" {
				if _, err := w.Store.Cancel(step.drop, store.Stop{By: store.StopByKamar, Name: store.PartPull, Reason: "the pull request changed before its review began"}); err != nil {
					errs = append(errs, err)
				} else {
					busy--
				}
			}
			if step.start {
				ready = append(ready, next{r, name, p, step})
				step.state = store.PullReviewState{State: ReviewQueued}
			}
			if step.state.State != "" {
				if err := w.keepReview(p, step.state); err != nil {
					return err
				}
			}
		}
	}
	// Those of pull requests merged or closed, or of someone no longer chosen, stop and leave their slot.
	for _, o := range open {
		if key := fmt.Sprintf("%s#%d", o.Repo, o.Number); !wanted[key] && read {
			if _, err := w.Store.Cancel(o.Task, store.Stop{By: store.StopByKamar, Name: store.PartPull, Reason: "the pull request is no longer one to review"}); err != nil && !errors.Is(err, store.ErrNotFound) {
				errs = append(errs, err)
			}
			w.say("%s is no longer to review: kamar stops its review", key)
		}
	}
	if len(ready) == 0 || busy > 0 || ctx.Err() != nil {
		return errors.Join(errs...)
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
	if err := w.startReview(ctx, cfg, n.repo, n.name, n.pull, n.step); err != nil {
		errs = append(errs, fmt.Errorf("the review of %s#%d: %w", n.name, n.pull.Pull.Number, err))
	}
	return errors.Join(errs...)
}

// reviewStep is what the review of a pull request does next: where it stands, the task to drop, as one queued for a
// commit that is no longer its head, and whether it can start, by hand or not, with how its checks are.
type reviewStep struct {
	state  store.PullReviewState
	drop   string
	start  bool
	byHand bool
	ci     factory.PullCI
}

func (w *Watcher) reviewStep(ctx context.Context, cfg config.Config, r config.Repo, gr github.Repo, client github.Client, p store.Pull) (reviewStep, error) {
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
	held := ""
	if w.PlanHeld != nil {
		held = w.PlanHeld()
	}
	ours := func(v store.PullReview) bool { return v.SHA == p.Pull.HeadSHA && v.Base == p.Pull.Base }
	if len(reviews) > 0 && reviews[0].State == store.ReviewOpen {
		last := reviews[0]
		t, err := w.Store.Glance(last.Task)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return out, err
		}
		switch {
		case t.State == store.Running:
			out.state.State = ReviewRunning
			return out, nil
		case ours(last) && held != "":
			return not(NoPlan, held, time.Time{})
		case ours(last) && !w.computerFor(r.Source):
			return not(NoComputer, noComputerWhy, time.Time{})
		case ours(last):
			out.state.State = ReviewQueued
			return out, nil
		}
		// It waits in the queue for a commit or a base that is no longer its own: it starts again from the wait.
		out.drop, reviews = last.Task, reviews[1:]
		if last.ByHand {
			kept.Asked = last.Asked
		}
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
	if out.ci, err = readCI(ctx, client, gr, p.Pull.HeadSHA); err != nil && now.Before(quiet.Add(ciPatience)) && !out.byHand {
		return out, err
	}
	if out.ci.State == factory.CIRunning && !out.byHand && now.Before(quiet.Add(ciPatience)) {
		out.state = store.PullReviewState{State: ReviewWaitsCI, Until: quiet.Add(ciPatience)}
		return out, nil
	}
	switch {
	case held != "":
		return not(NoPlan, held, time.Time{})
	case !w.computerFor(r.Source):
		return not(NoComputer, noComputerWhy, time.Time{})
	}
	out.start = true
	return out, nil
}

const noComputerWhy = "no computer that is on takes the tasks of its repository"

// planFull says a review ended for the plan's limit, which counts neither as a failure nor as one of the day's.
func planFull(v store.PullReview) bool {
	var r factory.PullReview
	return v.State == store.ReviewFailed && json.Unmarshal(v.Result, &r) == nil && r.PlanFull
}

// computerFor says whether a computer that is on may run the reviews of the repository at source, busy or not.
func (w *Watcher) computerFor(source string) bool {
	places, err := w.Store.Places(time.Now())
	if err != nil {
		return false
	}
	machine := store.MachineKey(queue.MachineOf(w.Store, w.Config.Get(), "", source))
	return slices.ContainsFunc(places, func(p store.Place) bool {
		if !p.On || p.Slots == 0 || p.NoReviews {
			return false
		}
		if machine == store.AnyMachine {
			return p.TakesAny(source)
		}
		return p.Name == machine && p.Takes(source)
	})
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

// forgetReviews forgets where the reviews stand of the pull requests of a repository that are not among pulls.
func (w *Watcher) forgetReviews(name string, pulls []store.Pull) error {
	states, err := w.Store.PullReviewStates(name)
	if err != nil {
		return err
	}
	for _, v := range states {
		if !slices.ContainsFunc(pulls, func(p store.Pull) bool { return p.Pull.Number == v.Number }) {
			if err := w.Store.DropPullReviewState(name, v.Number); err != nil {
				return err
			}
		}
	}
	return nil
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
func (w *Watcher) startReview(ctx context.Context, cfg config.Config, r config.Repo, name string, p store.Pull, step reviewStep) error {
	gr, client, err := w.GitHub(ctx, r.Source)
	if err != nil {
		return err
	}
	ask := factory.PullAsk{Repo: name, Number: p.Pull.Number, FetchURL: w.fetchURL(gr), Title: p.Pull.Title, Body: p.Pull.Body, Author: p.Pull.Author,
		Head: p.Pull.Head, HeadSHA: p.Pull.HeadSHA, Base: p.Pull.Base, CI: step.ci, Issue: w.linkedIssue(ctx, client, gr, r, p)}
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
	if st.Mergeable != nil {
		conflicts := !*st.Mergeable
		ask.Conflicts = &conflicts
	}
	if b, ok := readBrief(p); ok && b.Good() {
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
		Machine: queue.MachineOf(w.Store, cfg, "", r.Source), Placed: true}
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
	closesRE = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?|part of|refs?)\b:?\s+#(\d+)\b`)
	linearRE = regexp.MustCompile(`\b[A-Z][A-Z0-9]{0,9}-[0-9]+\b`)
)

// linkedIssue is the text of the issue a pull request links: the one of its repository its description closes, or the
// one of Linear its description, its title or its branch names; empty when it links none kamar can read.
func (w *Watcher) linkedIssue(ctx context.Context, client github.Client, gr github.Repo, r config.Repo, p store.Pull) string {
	if m := closesRE.FindStringSubmatch(p.Pull.Body); m != nil {
		n, _ := strconv.Atoi(m[1])
		if i, err := client.Issue(ctx, gr, n); err == nil {
			return fmt.Sprintf("#%d %s\n\n%s", n, i.Title, i.Body)
		}
	}
	if w.LinearIssue == nil {
		return ""
	}
	if ref := linearRE.FindString(p.Pull.Title + "\n" + p.Pull.Body + "\n" + strings.ToUpper(p.Pull.Head)); ref != "" {
		return w.LinearIssue(ctx, ref)
	}
	return ""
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
