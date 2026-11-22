// Package upgrade updates kamar serve to the newest build of kamar that CI made and passed, once no task runs, and
// goes back to the version before when the new one does not start.
package upgrade

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

// Queue is kamar's queue of tasks, as the updater sees it.
type Queue interface {
	// Running is how many tasks run now, on kamar's server or on any computer.
	Running() (int, error)
	// Paused says whether the queue is paused, and why.
	Paused() (bool, string, error)
	Pause(why string) error
	Resume() error
}

// Updater keeps kamar serve on the newest build of kamar, as kamar.yaml's update says.
type Updater struct {
	// Data is kamar's data folder: update.json, and the dist folder the user's computers download kamar from.
	Data string
	// Exe is the program of this kamar, Version its version.
	Exe     string
	Version string
	// Settings is kamar.yaml's update as it is now.
	Settings func() config.Update
	// Client is how kamar reaches the GitHub of s, for the repository r.
	Client func(ctx context.Context, s config.Update, r github.Repo) (github.Client, error)
	Queue  Queue
	Say    func(string)
	// Restart stops kamar serve and runs Exe in its stead.
	Restart func()

	// How often it looks at the running tasks while it waits for them, how long it lets a task that was being
	// started when it paused the queue land, how long a new version has to serve, how long it stays on trial, and
	// how many times it may start while on trial.
	Poll      time.Duration
	Settle    time.Duration
	Startup   time.Duration
	Probation time.Duration
	MaxStarts int

	mu      sync.Mutex
	said    map[string]bool
	waiting string
	retry   retry
}

// ErrRolledBack says kamar put the version before back in place of a new one that did not start: kamar serve runs
// it in its stead.
var ErrRolledBack = errors.New("rolled back")

func (u *Updater) say(line string) {
	if u.Say != nil {
		u.Say(line)
	}
}

// sayOnce says line, and notes it as the last problem, only the first time.
func (u *Updater) sayOnce(line string) { u.once(line, true) }

func (u *Updater) once(line string, note bool) {
	u.mu.Lock()
	if u.said == nil {
		u.said = map[string]bool{}
	}
	seen := u.said[line]
	u.said[line] = true
	u.mu.Unlock()
	if seen {
		return
	}
	u.say(line)
	if note {
		u.problem(line)
	}
}

func (u *Updater) problem(line string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	st, err := loadState(u.Data)
	if err != nil {
		return
	}
	st.Problem, st.ProblemAt = line, time.Now()
	_ = saveState(u.Data, st)
}

func dur(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// commit is the commit this kamar was built from, as git describe --always names it, or "" when it was not.
func (u *Updater) commit() string {
	v := strings.TrimSuffix(u.Version, "-dirty")
	if v == "" || v == "dev" {
		return ""
	}
	return v
}

// Platform is where the server's kamar of a build runs; tests set theirs.
var Platform = "linux/amd64"

// Candidate is a build of kamar newer than the one that runs.
type Candidate struct {
	Version  string
	Commit   string
	Run      int64
	Artifact github.Artifact
	client   github.Client
}

// Check looks for the newest build of the branch whose CI passed and kept kamar as an artifact, and returns it when
// it comes after the commit that runs. It returns nothing while updates are off, when kamar cannot replace its own
// program, and for a version that failed to start before.
func (u *Updater) Check(ctx context.Context) (*Candidate, error) {
	s := u.Settings()
	if !s.On {
		return nil, nil
	}
	if u.commit() == "" {
		u.sayOnce(fmt.Sprintf("kamar %s was not built from a commit, so it does not update itself", u.Version))
		return nil, nil
	}
	if Platform != runtime.GOOS+"/"+runtime.GOARCH {
		u.sayOnce(fmt.Sprintf("kamar's builds are for %s, not %s/%s, so kamar does not update itself here", Platform, runtime.GOOS, runtime.GOARCH))
		return nil, nil
	}
	if !writable(u.Exe) {
		u.sayOnce(cannotWrite(u.Exe))
		return nil, nil
	}
	name, branch := s.From()
	owner, repoName, _ := strings.Cut(name, "/")
	r := github.Repo{Owner: owner, Name: repoName}
	c, err := u.Client(ctx, s, r)
	if err != nil {
		return nil, err
	}
	runs, err := c.Runs(ctx, r, branch)
	if err != nil {
		return nil, err
	}
	looked := 0
	for _, run := range runs {
		if run.Branch != branch || run.Event != "push" || !run.Green() {
			continue
		}
		if looked++; looked > 5 {
			break
		}
		arts, err := c.Artifacts(ctx, r, run.ID)
		if err != nil {
			return nil, err
		}
		var art *github.Artifact
		for _, a := range arts {
			if strings.HasPrefix(a.Name, "kamar-") && !a.Expired && a.Download != "" {
				art = &a
				break
			}
		}
		if art == nil {
			continue
		}
		version := strings.TrimPrefix(art.Name, "kamar-")
		if version == u.Version || version == u.commit() {
			return nil, nil
		}
		if !strings.HasPrefix(run.SHA, version) {
			u.sayOnce(fmt.Sprintf("the build %s of %s is of commit %s, which its name does not start: kamar does not install it", art.Name, r, run.SHA))
			return nil, nil
		}
		st, err := loadState(u.Data)
		if err != nil {
			return nil, err
		}
		if why, ok := st.Failed[version]; ok {
			u.once(fmt.Sprintf("kamar does not install %s again: %s", version, why), false)
			return nil, nil
		}
		ahead, err := c.Compare(ctx, r, u.commit(), run.SHA)
		if err != nil {
			return nil, err
		}
		switch ahead {
		case "ahead":
			return &Candidate{Version: version, Commit: run.SHA, Run: run.ID, Artifact: *art, client: c}, nil
		case "":
			u.sayOnce(fmt.Sprintf("%s has no commit %s, the one kamar runs, so kamar does not update itself from it", r, u.commit()))
		}
		return nil, nil
	}
	return nil, nil
}

func cannotWrite(exe string) string {
	who, home := "the user of kamar's service", "~"
	if me, err := user.Current(); err == nil {
		who, home = me.Username, me.HomeDir
	}
	return fmt.Sprintf("kamar cannot update itself: %s may not write in %s, where its program %s is. Install kamar where %s can write, "+
		"such as %s, and point the ExecStart of kamar's systemd service to it", who, filepath.Dir(exe), exe, who,
		filepath.Join(home, ".local", "bin", "kamar"))
}

// Run looks for a new build every while, and installs it once no task runs. It returns when ctx ends, or once it
// has called Restart.
func (u *Updater) Run(ctx context.Context) {
	for ctx.Err() == nil {
		c, err := u.Check(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			u.sayOnce("looking for a new build of kamar: " + err.Error())
		case c != nil:
			if u.attempt(ctx, c) {
				return
			}
		}
		every := u.Settings().Interval()
		if !u.Settings().On {
			// Updates turned on in kamar.yaml count within a minute.
			every = time.Minute
		}
		sleep(ctx, every)
	}
}

// attempt updates to c unless an update to c failed a short while ago: after each failure in a row, it waits twice
// as long before trying c again, from the interval of the settings up to six hours, and says each error only once.
func (u *Updater) attempt(ctx context.Context, c *Candidate) (restarted bool) {
	u.mu.Lock()
	r := u.retry
	u.mu.Unlock()
	if r.version == c.Version && time.Now().Before(r.at) {
		return false
	}
	restarted, err := u.Update(ctx, c)
	if err == nil || ctx.Err() != nil {
		return restarted
	}
	if r.version != c.Version {
		r = retry{version: c.Version}
	}
	wait := u.Settings().Interval() << min(r.failures, 10)
	r.failures++
	r.at = time.Now().Add(min(wait, 6*time.Hour))
	u.mu.Lock()
	u.retry = r
	u.mu.Unlock()
	u.once(fmt.Sprintf("updating kamar to %s: %v", c.Version, err), false)
	return false
}

// retry is when kamar tries again a version whose update failed, after how many failures in a row.
type retry struct {
	version  string
	failures int
	at       time.Time
}

// Update waits for a moment with no task running, pausing the queue so that none starts meanwhile, or, after the
// patience of the settings, so that those that run are the last; it cuts none. Then it installs c and calls Restart.
// It resumes the queue it paused unless it restarts: then the new kamar does, once it serves.
func (u *Updater) Update(ctx context.Context, c *Candidate) (restarted bool, err error) {
	u.setWaiting(c.Version)
	defer u.setWaiting("")
	since := time.Now()
	ours, waitSaid, resumed := "", false, false
	defer func() {
		if !restarted && ours != "" {
			u.resume(ours)
		}
	}()
	for {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if !u.Settings().On {
			return false, nil
		}
		n, err := u.Queue.Running()
		if err != nil {
			return false, err
		}
		paused, why, err := u.Queue.Paused()
		if err != nil {
			return false, err
		}
		if ours != "" && (!paused || why != ours) {
			// Someone resumed the queue, or paused it for something else: the pause is no longer kamar's.
			ours, resumed = "", true
		}
		if n == 0 && paused {
			break
		}
		if n == 0 || (!paused && !resumed && time.Since(since) >= u.Settings().Patience()) {
			why := fmt.Sprintf("kamar is updating itself to %s", c.Version)
			if n > 0 {
				why = fmt.Sprintf("kamar waits for the running tasks to end to update itself to %s", c.Version)
				u.say(fmt.Sprintf("%d tasks still run after %s: the queue is paused so that kamar updates itself to %s once they end",
					n, u.Settings().Patience(), c.Version))
			}
			if err := u.Queue.Pause(why); err != nil {
				return false, err
			}
			ours = why
			if n == 0 {
				// A task that was being started as the queue paused shows up as running within this while.
				sleep(ctx, dur(u.Settle, 5*time.Second))
				continue
			}
		}
		if !waitSaid {
			u.say(fmt.Sprintf("kamar %s is out: kamar installs it once the %d running tasks end", c.Version, n))
			waitSaid = true
		}
		sleep(ctx, dur(u.Poll, 30*time.Second))
	}
	if err := u.install(ctx, c, ours); err != nil {
		if errors.Is(err, errBad) {
			u.fail(c.Version, err.Error())
		}
		u.problem(fmt.Sprintf("installing kamar %s: %v", c.Version, err))
		return false, err
	}
	u.say(fmt.Sprintf("installed kamar %s; kamar restarts on it", c.Version))
	if u.Restart != nil {
		u.Restart()
	}
	return true, nil
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (u *Updater) setWaiting(v string) {
	u.mu.Lock()
	u.waiting = v
	u.mu.Unlock()
}

// resume resumes the queue when it is still paused for why.
func (u *Updater) resume(why string) {
	if paused, now, err := u.Queue.Paused(); err == nil && paused && now == why {
		if err := u.Queue.Resume(); err != nil {
			u.say("resuming the queue: " + err.Error())
		}
	}
}

// fail notes that version is not to be installed again.
func (u *Updater) fail(version, why string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	st, err := loadState(u.Data)
	if err != nil {
		return
	}
	if st.Failed == nil {
		st.Failed = map[string]string{}
	}
	st.Failed[version] = why
	_ = saveState(u.Data, st)
}

// install stages c, puts its dist and its kamar in place and notes the attempt, with the pause it leaves.
func (u *Updater) install(ctx context.Context, c *Candidate, paused string) error {
	if !writable(u.Exe) {
		return errors.New(cannotWrite(u.Exe))
	}
	staged, err := u.stage(ctx, c)
	if err != nil {
		return err
	}
	defer os.RemoveAll(filepath.Join(u.Data, "update"))
	u.mu.Lock()
	defer u.mu.Unlock()
	st, err := loadState(u.Data)
	if err != nil {
		return err
	}
	if err := u.putDist(staged); err != nil {
		return fmt.Errorf("putting the programs for the user's computers in place: %w", err)
	}
	if err := u.putBinary(staged); err != nil {
		_ = u.restoreDist()
		return fmt.Errorf("putting kamar in place of %s: %w", u.Exe, err)
	}
	st.Trying = &Attempt{Version: c.Version, Commit: c.Commit, Previous: u.Version, At: time.Now()}
	st.Paused = paused
	return saveState(u.Data, st)
}

// Started is the first thing kamar serve does. When this version is on trial, it counts the start; once it has
// started more than MaxStarts times, as when systemd restarts it again and again, it puts the version before back
// and returns ErrRolledBack, for kamar serve to run Exe again.
func (u *Updater) Started() error {
	u.mu.Lock()
	st, err := loadState(u.Data)
	if err != nil || st.Trying == nil {
		u.mu.Unlock()
		return err
	}
	a := st.Trying
	if a.Version != u.Version {
		st.Trying = nil
		st.Problem, st.ProblemAt = fmt.Sprintf("kamar installed %s, but kamar %s runs", a.Version, u.Version), time.Now()
		err := saveState(u.Data, st)
		u.mu.Unlock()
		return err
	}
	if a.Serving {
		// The start before served: only the starts that come one after another without serving count.
		a.Starts, a.Serving = 0, false
	}
	a.Starts++
	if a.Starts > orDefault(u.MaxStarts, 3) {
		u.mu.Unlock()
		return u.rollBack(fmt.Sprintf("it started %d times in a row without staying up", a.Starts))
	}
	err = saveState(u.Data, st)
	u.mu.Unlock()
	return err
}

func orDefault(n, def int) int {
	if n > 0 {
		return n
	}
	return def
}

// Trying says whether this kamar is a version on trial.
func (u *Updater) Trying() bool {
	st, err := loadState(u.Data)
	return err == nil && st.Trying != nil && st.Trying.Version == u.Version
}

// Failed is what kamar serve calls when it ends with err. A version on trial that ended before it ever served goes
// back to the one before, and Failed returns ErrRolledBack. One that served before goes back only once it fails
// MaxStarts starts in a row, so that a single failed restart, as when its port is not free yet, keeps it.
func (u *Updater) Failed(err error) error {
	u.mu.Lock()
	st, lerr := loadState(u.Data)
	if lerr != nil || st.Trying == nil || st.Trying.Version != u.Version || st.Trying.Serving {
		u.mu.Unlock()
		return nil
	}
	a := st.Trying
	if !a.Served {
		u.mu.Unlock()
		u.say(fmt.Sprintf("kamar %s stopped before it ever served (%v): kamar goes back to %s", a.Version, err, a.Previous))
		return u.rollBack("it stopped: " + err.Error())
	}
	a.Failures++
	most := orDefault(u.MaxStarts, 3)
	if a.Failures >= most {
		u.mu.Unlock()
		u.say(fmt.Sprintf("kamar %s served before, but failed %d starts in a row (the last: %v): kamar goes back to %s",
			a.Version, a.Failures, err, a.Previous))
		return u.rollBack(fmt.Sprintf("it served, then failed %d starts in a row: %v", a.Failures, err))
	}
	serr := saveState(u.Data, st)
	u.mu.Unlock()
	u.say(fmt.Sprintf("kamar %s failed to start (%v), but it served before, so kamar keeps it: it goes back to %s only after %d failed starts in a row, and this is %d of them",
		a.Version, err, a.Previous, most, a.Failures))
	return serr
}

// Confirm is called once kamar serve runs: it asks probe until kamar answers, and then resumes the queue it paused
// to update itself and notes the update. When a version on trial does not answer within Startup, it goes back to
// the one before and calls Restart. After Probation, the version is on trial no more.
func (u *Updater) Confirm(ctx context.Context, probe func(ctx context.Context) error) {
	trying := u.Trying()
	if trying {
		deadline := time.Now().Add(dur(u.Startup, 2*time.Minute))
		for {
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := probe(pctx)
			cancel()
			if err == nil {
				break
			}
			if ctx.Err() != nil {
				return
			}
			if time.Now().After(deadline) {
				if u.rollBack(fmt.Sprintf("it did not answer within %s: %v", dur(u.Startup, 2*time.Minute), err)) == ErrRolledBack && u.Restart != nil {
					u.Restart()
				}
				return
			}
			sleep(ctx, 500*time.Millisecond)
		}
	}
	u.mu.Lock()
	st, err := loadState(u.Data)
	if err != nil {
		u.mu.Unlock()
		return
	}
	paused := st.Paused
	st.Paused = ""
	if trying {
		a := st.Trying
		a.Serving, a.Served, a.Failures = true, true, 0
		st.Installed, st.From, st.InstalledAt = a.Version, a.Previous, time.Now()
		st.Problem, st.ProblemAt = "", time.Time{}
		u.say(fmt.Sprintf("updated itself to %s, from %s", a.Version, a.Previous))
	}
	_ = saveState(u.Data, st)
	u.mu.Unlock()
	if paused != "" && u.Queue != nil {
		u.resume(paused)
	}
	if !trying {
		return
	}
	sleep(ctx, dur(u.Probation, 10*time.Minute))
	if ctx.Err() != nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if st, err := loadState(u.Data); err == nil && st.Trying != nil && st.Trying.Version == u.Version {
		st.Trying = nil
		_ = saveState(u.Data, st)
	}
}

// rollBack puts the version before the one on trial back in place, with its dist, and notes the one on trial as
// failed. It returns ErrRolledBack once it has, for kamar serve to run Exe again.
func (u *Updater) rollBack(why string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	st, err := loadState(u.Data)
	if err != nil {
		return err
	}
	a := st.Trying
	if a == nil {
		return nil
	}
	if st.Failed == nil {
		st.Failed = map[string]string{}
	}
	st.Failed[a.Version] = why
	st.Trying = nil
	st.ProblemAt = time.Now()
	prev := u.Exe + ".prev"
	if err := os.Rename(prev, u.Exe); err != nil {
		st.Problem = fmt.Sprintf("kamar %s did not start (%s), and kamar cannot go back to %s: %v", a.Version, why, a.Previous, err)
		_ = saveState(u.Data, st)
		u.say(st.Problem)
		return err
	}
	if err := u.restoreDist(); err != nil {
		u.say("putting back the programs for the user's computers: " + err.Error())
	}
	st.Problem = fmt.Sprintf("kamar %s did not start (%s): rolled back to %s", a.Version, why, a.Previous)
	if err := saveState(u.Data, st); err != nil {
		return err
	}
	u.say(fmt.Sprintf("rolled back to %s: kamar %s did not start (%s), and kamar does not install it again", a.Previous, a.Version, why))
	return ErrRolledBack
}

// Status is what the apps show of kamar's updates.
type Status struct {
	Version     string     `json:"version"`
	On          bool       `json:"on"`
	Repo        string     `json:"repo"`
	Branch      string     `json:"branch"`
	Installed   string     `json:"installed,omitempty"`
	From        string     `json:"from,omitempty"`
	InstalledAt *time.Time `json:"installed_at,omitempty"`
	Trying      string     `json:"trying,omitempty"`
	Waiting     string     `json:"waiting,omitempty"`
	Problem     string     `json:"problem,omitempty"`
	ProblemAt   *time.Time `json:"problem_at,omitempty"`
	Failed      []string   `json:"failed,omitempty"`
}

// Status says what version runs and how its updates went.
func (u *Updater) Status() Status {
	s := u.Settings()
	repo, branch := s.From()
	out := Status{Version: u.Version, On: s.On, Repo: repo, Branch: branch}
	u.mu.Lock()
	out.Waiting = u.waiting
	st, _ := loadState(u.Data)
	u.mu.Unlock()
	out.Installed, out.From = st.Installed, st.From
	if !st.InstalledAt.IsZero() {
		out.InstalledAt = &st.InstalledAt
	}
	if st.Trying != nil {
		out.Trying = st.Trying.Version
	}
	out.Problem = st.Problem
	if !st.ProblemAt.IsZero() {
		out.ProblemAt = &st.ProblemAt
	}
	for v := range st.Failed {
		out.Failed = append(out.Failed, v)
	}
	slices.Sort(out.Failed)
	return out
}
