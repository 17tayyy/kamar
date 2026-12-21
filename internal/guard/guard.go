// Package guard runs the guards: what kamar does on its own when something happens in the user's repositories, the CI
// of a main branch going red, a new error in an error tracker, or someone else's pull request sitting idle.
package guard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// GitHub is how a guard reaches a repository's GitHub, as the watcher does.
type GitHub func(ctx context.Context, source string) (github.Repo, github.Client, error)

// Runner looks at each guard that is on every Every, a minute unless set, and acts on what it finds. Secrets are the
// secrets of a repository, by its source, where an error tracker's token is. Pause is the plan's threshold: while
// the plan is over it, no guard makes a task, and what would make one waits. Streak is how many failures in a row stop
// a guard until the user sees to it, store.DefaultStreak unless set.
type Runner struct {
	Store   *store.Store
	Config  func() config.Config
	GitHub  GitHub
	Secrets func(source string) map[string]string
	Pause   plan.Limits
	// Usage, when set, is the plan's usage the tasks go by, and when it was read; the store's otherwise.
	Usage  func() (agent.Usage, time.Time, error)
	Every  time.Duration
	HTTP   *http.Client
	Say    func(string)
	Streak *store.Streak
	// Linear, when set, comments body on the issue of Linear issue, for the report on an error the user has kamar
	// leave on it.
	Linear func(ctx context.Context, issue, body string) error
	now    func() time.Time
	mu     sync.Mutex
	polled map[string]time.Time
	logins map[string]string
	// other are the error trackers of no kind that turned out not to be Sentry, by their name and address.
	other map[string]bool
}

// Day is how long a guard's cap of tasks counts back.
const Day = 24 * time.Hour

// Problem is the flag that keeps why a guard cannot look now, such as an error tracker with no token.
func Problem(id string) string { return "guard-problem:" + id }

// AlertKey is the key of the alert that stops a guard that kept failing.
func AlertKey(id string) string { return store.AlertGuard + ":" + id }

// What the user can do about a guard that kept failing, as its alert says: the codes the app turns into words.
const (
	// FixTracker: the error tracker is not in Settings, or not as kamar reads it.
	FixTracker = "tracker"
	// FixSecret: the repository lacks the secret with the tracker's token.
	FixSecret = "secret"
	// FixToken: the tracker does not take the token in its secret.
	FixToken = "token"
	// FixGitHub: GitHub does not take kamar's token, or it expired.
	FixGitHub = "github"
	// FixSearch: the tracker refuses the search kamar asks it.
	FixSearch = "search"
	// FixGuard: the guard itself names what is not there.
	FixGuard = "guard"
	// FixRetry: nothing kamar can name; the error says what failed.
	FixRetry = "retry"
)

// fixed is an error with what the user can do about it.
type fixed struct {
	fix string
	err error
}

func (f fixed) Error() string { return f.err.Error() }
func (f fixed) Unwrap() error { return f.err }

func fix(code string, err error) error { return fixed{code, err} }

// FixOf is what the user can do about err, one of the Fix codes.
func FixOf(err error) string {
	var f fixed
	if errors.As(err, &f) {
		return f.fix
	}
	if strings.Contains(err.Error(), "the token is not valid, or it expired") {
		return FixGitHub
	}
	return FixRetry
}

// errNotYet is a guard that did not look, as it is not its time: neither a failure nor a success.
var errNotYet = errors.New("not yet")

// Pass looks at each guard that is on, at now. A guard that fails again and again, as Streak says, raises an alert and
// is not looked at again until the user clears it, edits the guard or turns it off and on.
func (r *Runner) Pass(ctx context.Context, now time.Time) error {
	guards, err := r.Store.Guards()
	if err != nil {
		return err
	}
	var errs []error
	for _, g := range guards {
		if !g.On || ctx.Err() != nil {
			continue
		}
		if a, err := r.Store.AlertOf(AlertKey(g.ID)); err != nil {
			return err
		} else if a != nil {
			continue
		}
		var err error
		switch g.Kind {
		case store.GuardCI:
			err = r.ci(ctx, g, now)
		case store.GuardErrors:
			err = r.newErrors(ctx, g, now)
		case store.GuardStale:
			err = r.stale(ctx, g, now)
		}
		if errors.Is(err, errNotYet) {
			continue
		}
		why := ""
		if err != nil {
			why = err.Error()
			stopped, aerr := r.failed(g, err, now)
			if aerr != nil {
				return aerr
			}
			if stopped {
				err = fmt.Errorf("%w; it failed too many times in a row, so kamar stops it until you see to it in the Inbox", err)
			}
			errs = append(errs, fmt.Errorf("guard %s: %w", g.Name, err))
		} else {
			r.streak().Clear(AlertKey(g.ID))
		}
		if was, _, _ := r.Store.Flag(Problem(g.ID)); was != why {
			if err := r.Store.SetFlag(Problem(g.ID), why); err != nil {
				return err
			}
		}
	}
	return errors.Join(errs...)
}

// failed counts that g failed with err at now, and raises its alert when that makes too many in a row.
func (r *Runner) failed(g store.Guard, err error, now time.Time) (bool, error) {
	key := AlertKey(g.ID)
	times, since, due := r.streak().Fail(key, now)
	if !due {
		return false, nil
	}
	r.streak().Clear(key)
	a := store.Alert{Key: key, Kind: store.AlertGuard, Ref: g.ID, Name: g.Name, Fix: FixOf(err), Why: clip(err.Error(), 1000),
		Times: times, Since: since, At: now}
	if len(g.Repos) == 1 {
		a.Source = g.Repos[0]
	}
	return true, r.Store.RaiseAlert(a)
}

func (r *Runner) streak() *store.Streak {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Streak == nil {
		r.Streak = store.DefaultStreak()
	}
	return r.Streak
}

// Run passes every Every until ctx ends.
func (r *Runner) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if err := r.Pass(ctx, r.clock()); err != nil && ctx.Err() == nil {
			r.say("guards: %v", err)
		}
		d := r.Every
		if d <= 0 {
			d = time.Minute
		}
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	}
}

// held says why the plan keeps guards from making tasks now, or "".
func (r *Runner) held(now time.Time) string {
	usage := r.Store.Usage
	if r.Usage != nil {
		usage = r.Usage
	}
	u, _, err := usage()
	if err != nil {
		return ""
	}
	_, why := r.Pause.Wait(u, now)
	return why
}

// repos are the repositories of kamar's that a guard looks at.
func (r *Runner) repos(g store.Guard) []config.Repo {
	var out []config.Repo
	for _, rp := range r.config().Repos {
		if g.Watches(rp.Source) {
			out = append(out, rp)
		}
	}
	return out
}

// task is the task a guard makes in a repository, from its base with its gates, where the guard says it runs.
func (r *Runner) task(g store.Guard, source, text string) (*store.Task, error) {
	cfg := r.config()
	for _, rp := range cfg.Repos {
		if rp.Source == source {
			return &store.Task{Source: rp.Source, Base: rp.Base, Text: text, Gates: gates.Parse(rp.Gates), WantsPR: true,
				Machine: queue.MachineOf(r.Store, cfg, g.Machine, rp.Source), Placed: true}, nil
		}
	}
	return nil, fix(FixGuard, fmt.Errorf("%s is no longer one of kamar's repositories", repo.Name(source)))
}

// fire keeps that g went off, and says so.
func (r *Runner) fire(g store.Guard, run store.GuardRun, task *store.Task, now time.Time) (store.GuardRun, bool, error) {
	if run.At.IsZero() {
		run.At = now
	}
	got, fresh, err := r.Store.FireGuard(g, run, task, now.Add(-Day))
	if err != nil || !fresh {
		return got, fresh, err
	}
	switch got.Outcome {
	case store.GuardTask:
		r.say("guard %s on %s made task %s: %s", g.Name, got.Repo, got.Task, got.Subject)
	case store.GuardCapped:
		r.say("guard %s on %s made no task, as it made %d today: %s", g.Name, got.Repo, g.Cap, got.Subject)
	default:
		r.say("guard %s on %s went off (%s): %s", g.Name, got.Repo, got.Outcome, got.Subject)
	}
	return got, fresh, nil
}

// spanish says whether kamar writes to the user in Spanish, as Strange does.
func (r *Runner) spanish() bool {
	l := strings.ToLower(strings.TrimSpace(r.config().Strange.Language))
	return strings.HasPrefix(l, "es") || strings.HasPrefix(l, "spa")
}

func (r *Runner) config() config.Config {
	if r.Config != nil {
		return r.Config()
	}
	return config.Config{}
}

func (r *Runner) clock() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

func (r *Runner) say(format string, args ...any) {
	if r.Say != nil {
		r.Say(fmt.Sprintf(format, args...))
	}
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(s)
}
