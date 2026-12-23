// Package upgrade updates kamar serve to the newest signed release of kamar, or to the newest build of main that CI made
// and passed, once nothing runs on the server itself, and goes back to the version before when the new one does not
// start: the kamar before watches the first start of the new one, so that going back needs nothing of the new one.
package upgrade

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

// Kinds of what runs on kamar's server itself, besides what busy counts.
const (
	Tasks = "tasks"
	Chats = "chats"
)

// Queue is kamar's queue, as the updater sees it.
type Queue interface {
	// Here is what runs on kamar's server itself now, by kind, which a restart cuts. The tasks of the user's computers
	// are not here: they go on there while kamar restarts, and tell it how they went once it answers again.
	Here() (map[string]int, error)
	// Held says whether kamar's server starts nothing of its own now, since when, and why. Hold and Release start and
	// end that; the user's computers take their tasks either way.
	Held() (bool, time.Time, string, error)
	Hold(why string) error
	Release() error
	// Paused and Resume are the pause of the whole queue, which a kamar before this one held while it updated itself.
	Paused() (bool, string, error)
	Resume() error
}

// Updater keeps kamar serve on the newest version of kamar, as kamar.yaml's update says.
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
	// FirstStart is how long the first start of a new version may take to serve before Watch goes back.
	FirstStart time.Duration

	// programs holds one download of Program's at a time.
	programs sync.Mutex

	mu   sync.Mutex
	said map[string]bool
	// brought is when BringProgram last tried each system.
	brought map[string]time.Time
	waiting string
	since   time.Time
	here    map[string]int
	retry   retry
	// placed is the program this kamar last installed.
	placed os.FileInfo
	// now is the clock of Update's patience and longest hold; tests set theirs.
	now func() time.Time
	// trusted is whose signatures of releases count, Sigstore's public instance unless a test sets its own.
	trusted func(ctx context.Context) (trust, error)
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

func (u *Updater) clock() time.Time {
	if u.now != nil {
		return u.now()
	}
	return time.Now()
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

// Platform is where the server's kamar of a build of main runs; tests set theirs.
var Platform = "linux/amd64"

// Candidate is a kamar newer than the one that runs: a signed release, a file of a prerelease of CI, or an artifact of a
// run of it from before CI published its builds so.
type Candidate struct {
	Version  string
	Commit   string
	Run      int64
	Artifact github.Artifact
	Asset    github.Asset
	repo     github.Repo
	// files are those of a release, by name, and nil for a build.
	files map[string]github.Asset
}

func (c *Candidate) name() string {
	if c.Asset.URL != "" {
		return c.Asset.Name
	}
	return c.Artifact.Name
}

// releasedBranch is the branch whose builds CI publishes as prereleases tagged build-<version>, with the zip
// kamar-<version>.zip.
const releasedBranch = "main"

// Check looks for the newest signed release, or the newest build of the branch whose CI passed, as Channel says, and
// returns it when it comes after the kamar that runs. It returns nothing while updates are off, when kamar cannot replace its own program, and for a version that
// failed to start before.
func (u *Updater) Check(ctx context.Context) (*Candidate, error) {
	s := u.Settings()
	if !s.On {
		return nil, nil
	}
	if u.commit() == "" {
		u.sayOnce(fmt.Sprintf("kamar %s was not built from a commit, so it does not update itself", u.Version))
		return nil, nil
	}
	from := u.Channel()
	if from == config.UpdateReleases && !slices.Contains(Platforms, thisPlatform()) {
		u.sayOnce(fmt.Sprintf("kamar's releases are for %s, not %s, so kamar does not update itself here", strings.Join(Platforms, ", "), thisPlatform()))
		return nil, nil
	}
	if from == config.UpdateMain && Platform != thisPlatform() {
		u.sayOnce(fmt.Sprintf("kamar's builds of main are for %s, not %s, so kamar does not update itself here: update.channel: %s in kamar.yaml takes the releases, which are for %s",
			Platform, thisPlatform(), config.UpdateReleases, strings.Join(Platforms, ", ")))
		return nil, nil
	}
	if !writable(u.Exe) {
		u.sayOnce(cannotWrite(u.Exe))
		return nil, nil
	}
	name, branch := s.From()
	owner, repoName, _ := strings.Cut(name, "/")
	r := github.Repo{Owner: owner, Name: repoName}
	c, err := u.client(ctx, r, from == config.UpdateReleases)
	if err != nil {
		return nil, err
	}
	st, err := loadState(u.Data)
	if err != nil {
		return nil, err
	}
	if from == config.UpdateReleases {
		return u.newestRelease(ctx, c, r, st)
	}
	bs, err := builds(ctx, c, r, branch)
	if err != nil || len(bs) == 0 {
		return nil, err
	}
	// A run again of CI on an older commit publishes its build as the newest: a build counts only when its commit comes
	// after the best one so far.
	var best *Candidate
	for _, b := range bs {
		if b.Version == u.Version || b.Version == u.commit() {
			continue
		}
		if !strings.HasPrefix(b.Commit, b.Version) {
			u.sayOnce(fmt.Sprintf("the build %s of %s is of commit %s, which its name does not start: kamar does not install it", b.name(), r, b.Commit))
			continue
		}
		if why, ok := st.Failed[b.Version]; ok {
			u.once(fmt.Sprintf("kamar does not install %s again: %s", b.Version, why), false)
			continue
		}
		base := u.commit()
		if best != nil {
			base = best.Commit
		}
		ahead, err := c.Compare(ctx, r, base, b.Commit)
		if err != nil {
			return nil, err
		}
		switch {
		case ahead == "ahead":
			best = b
		case ahead == "" && best == nil:
			u.sayOnce(fmt.Sprintf("%s has no commit %s, the one kamar runs, so kamar does not update itself from it", r, u.commit()))
		}
	}
	if best != nil {
		best.repo = r
	}
	return best, nil
}

// maxBuilds is how many prereleases of CI kamar weighs at most.
const maxBuilds = 10

// builds lists the builds of branch in r, the newest first: the prereleases of CI with their zip, or, when there is
// none or kamar cannot list them, the artifact of the newest of the last five green runs of CI that kept one.
func builds(ctx context.Context, c github.Client, r github.Repo, branch string) ([]*Candidate, error) {
	var listed error
	if branch == releasedBranch {
		rels, err := c.Releases(ctx, r)
		listed = err
		var out []*Candidate
		for _, rel := range rels {
			version, ok := strings.CutPrefix(rel.Tag, "build-")
			if !ok || version == "" || !rel.Prerelease || rel.Draft {
				continue
			}
			for _, a := range rel.Assets {
				if a.Name == "kamar-"+version+".zip" && a.URL != "" {
					out = append(out, &Candidate{Version: version, Commit: rel.Target, Asset: a})
					break
				}
			}
			if len(out) == maxBuilds {
				break
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	b, err := newestArtifact(ctx, c, r, branch)
	switch {
	case b != nil:
		return []*Candidate{b}, nil
	case listed != nil:
		return nil, listed
	}
	return nil, err
}

func newestArtifact(ctx context.Context, c github.Client, r github.Repo, branch string) (*Candidate, error) {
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
		for _, a := range arts {
			if strings.HasPrefix(a.Name, "kamar-") && !a.Expired && a.Download != "" {
				return &Candidate{Version: strings.TrimPrefix(a.Name, "kamar-"), Commit: run.SHA, Run: run.ID, Artifact: a}, nil
			}
		}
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

// Run looks for a new build every while, and installs it once nothing runs on kamar's server itself. It returns when ctx ends, or once it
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

// Update waits for a moment with nothing running on kamar's server itself, which a restart would cut, and then
// installs c and calls Restart. After the patience of the settings it holds what would start on the server, so that
// what runs there is the last, for up to its longest hold; past that it lets the server go on and waits without
// holding it. The user's computers take tasks all along: a restart does not cut what they run. A hold it leaves in
// place for the restart ends once the new kamar serves; it releases any other.
func (u *Updater) Update(ctx context.Context, c *Candidate) (restarted bool, err error) {
	since := u.clock()
	u.setWaiting(c.Version, since)
	defer u.setWaiting("", time.Time{})
	ours, waitSaid, gaveUp := "", false, false
	release := func() {
		if ours != "" {
			u.release(ours)
			ours = ""
		}
	}
	defer func() {
		if !restarted {
			release()
		}
	}()
	// Only updates hold the server: one this kamar finds in place, as one a kamar before left, is this update's, and
	// counts for its longest hold.
	if held, _, why, err := u.Queue.Held(); err == nil && held {
		ours = why
	}
	hold := func(why string) error {
		if err := u.Queue.Hold(why); err != nil {
			return err
		}
		if held, _, now, err := u.Queue.Held(); err == nil && held && now == why {
			ours = why
		}
		return nil
	}
	for {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if !u.Settings().On {
			return false, nil
		}
		here, err := u.Queue.Here()
		if err != nil {
			return false, err
		}
		u.setHere(here)
		n := count(here)
		if ours != "" {
			if held, _, why, err := u.Queue.Held(); err != nil {
				return false, err
			} else if !held || why != ours {
				ours = ""
			}
		}
		if n == 0 {
			if ours != "" {
				break
			}
			// What was being started as the server's hold began shows up as running within this while.
			if err := hold(fmt.Sprintf("kamar is updating itself to %s", c.Version)); err != nil {
				return false, err
			}
			sleep(ctx, dur(u.Settle, 5*time.Second))
			continue
		}
		s := u.Settings()
		switch {
		case ours == "" && !gaveUp && u.clock().Sub(since) >= s.Patience():
			if err := hold(fmt.Sprintf("kamar waits for %s to end to update itself to %s", Describe(here), c.Version)); err != nil {
				return false, err
			}
			if ours != "" {
				u.say(fmt.Sprintf("kamar's server still runs %s after %s: it starts nothing more there, for up to %s, so that kamar updates itself to %s once that ends; the user's computers go on taking tasks",
					Describe(here), short(s.Patience()), short(s.Hold()), c.Version))
			}
		case ours != "" && gaveUp:
			// Something started on the server while kamar made sure nothing ran there: it goes on, unheld.
			release()
		case ours != "":
			if _, at, _, err := u.Queue.Held(); err == nil && u.clock().Sub(at) >= s.Hold() {
				release()
				gaveUp = true
				u.say(fmt.Sprintf("kamar's server still runs %s after holding it for %s: it goes on starting tasks and conversations, and kamar updates itself to %s once nothing runs there",
					Describe(here), short(s.Hold()), c.Version))
			}
		}
		if !waitSaid {
			u.say(fmt.Sprintf("kamar %s is out: kamar installs it once what runs on its server ends: %s", c.Version, Describe(here)))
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

// short writes d without the zero minutes and seconds it ends with, such as 15m for 15m0s.
func short(d time.Duration) string {
	out := d.String()
	if strings.HasSuffix(out, "m0s") {
		out = strings.TrimSuffix(out, "0s")
	}
	if strings.HasSuffix(out, "h0m") {
		out = strings.TrimSuffix(out, "0m")
	}
	return out
}

func count(here map[string]int) int {
	n := 0
	for _, k := range here {
		n += k
	}
	return n
}

// names are what Describe calls each kind, one and many.
var names = map[string][2]string{
	Tasks:        {"task", "tasks"},
	Chats:        {"conversation", "conversations"},
	busy.Merge:   {"merge", "merges"},
	busy.Publish: {"publication", "publications"},
	busy.Summary: {"summary", "summaries"},
	busy.Notes:   {"release notes", "release notes"},
	busy.Revert:  {"revert", "reverts"},
}

// Describe says in short what runs on kamar's server, such as "2 tasks, 1 merge".
func Describe(here map[string]int) string {
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(here)) {
		n := here[k]
		if n <= 0 {
			continue
		}
		name, ok := names[k]
		if !ok {
			name = [2]string{k, k}
		}
		parts = append(parts, fmt.Sprintf("%d %s", n, name[min(n-1, 1)]))
	}
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, ", ")
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (u *Updater) setWaiting(v string, since time.Time) {
	u.mu.Lock()
	u.waiting, u.since, u.here = v, since, nil
	u.mu.Unlock()
}

func (u *Updater) waitingFor() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.waiting
}

func (u *Updater) setHere(here map[string]int) {
	u.mu.Lock()
	u.here = here
	u.mu.Unlock()
}

// release lets kamar's server go on when it still holds it for why.
func (u *Updater) release(why string) {
	if held, _, now, err := u.Queue.Held(); err == nil && held && now == why {
		if err := u.Queue.Release(); err != nil {
			u.say("letting kamar's server go on: " + err.Error())
		}
	}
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

// install stages c, puts its dist and its kamar in place and notes the attempt, with the hold of the server it leaves.
func (u *Updater) install(ctx context.Context, c *Candidate, held string) error {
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
	u.placed, _ = os.Stat(u.Exe)
	st.Trying = &Attempt{Version: c.Version, Commit: c.Commit, Previous: u.Version, At: time.Now()}
	st.Held = held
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
	if a.Aside {
		// The kamar that installed it ended before its watcher put it in place: this one, even if it is the same version
		// deployed by hand, is not the one on trial.
		if _, err := os.Stat(u.Exe + ".next"); err == nil || a.Version != u.Version {
			err := u.discard(&st)
			u.mu.Unlock()
			return err
		}
		a.Aside = false
	}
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

// JustUpdated says whether this kamar is a version on trial in its first start since it was installed, which it has
// not served before: Started has counted that start. A later start on trial, as after a crash, is not.
func (u *Updater) JustUpdated() bool {
	st, err := loadState(u.Data)
	return err == nil && st.Trying != nil && st.Trying.Version == u.Version && st.Trying.Starts == 1 && !st.Trying.Served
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

// Confirm is called once kamar serve runs: it asks probe until kamar answers, and then lets kamar's server go on if
// it was held to update itself, resumes a queue a kamar before this one paused for that, and notes the update. When a version on trial does not answer within Startup, it goes back to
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
	paused, kept := st.Paused, st.Held
	st.Paused, st.Held = "", ""
	if trying {
		a := st.Trying
		a.Serving, a.Served, a.Failures = true, true, 0
		st.Installed, st.From, st.InstalledAt = a.Version, a.Previous, time.Now()
		st.Problem, st.ProblemAt = "", time.Time{}
		u.say(fmt.Sprintf("updated itself to %s, from %s", a.Version, a.Previous))
	}
	_ = saveState(u.Data, st)
	u.mu.Unlock()
	if u.Queue != nil {
		if paused != "" {
			u.resume(paused)
		}
		// Only updates hold the server: a hold left by a kamar that stopped while it waited ends here too, unless an
		// update of this kamar holds it already.
		if held, _, why, err := u.Queue.Held(); err == nil && held && (why == kept || u.waitingFor() == "") {
			if err := u.Queue.Release(); err != nil {
				u.say("letting kamar's server go on: " + err.Error())
			}
		}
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
	Channel     string     `json:"channel"`
	Repo        string     `json:"repo"`
	Branch      string     `json:"branch"`
	Installed   string     `json:"installed,omitempty"`
	From        string     `json:"from,omitempty"`
	InstalledAt *time.Time `json:"installed_at,omitempty"`
	Trying      string     `json:"trying,omitempty"`
	Waiting     string     `json:"waiting,omitempty"`
	// WaitingSince is since when kamar waits to install Waiting, and Here what runs on its server meanwhile, by kind.
	WaitingSince *time.Time     `json:"waiting_since,omitempty"`
	Here         map[string]int `json:"here,omitempty"`
	// HoldingSince is since when kamar's server starts nothing of its own, for the update; MaxHold is the longest it
	// does, as the settings say.
	HoldingSince *time.Time `json:"holding_since,omitempty"`
	MaxHold      string     `json:"max_hold"`
	// MachineHold is the longest one of the user's computers with an older kamar takes no new tasks, to update.
	MachineHold string     `json:"machine_hold"`
	Problem     string     `json:"problem,omitempty"`
	ProblemAt   *time.Time `json:"problem_at,omitempty"`
	Failed      []string   `json:"failed,omitempty"`
}

// Status says what version runs and how its updates went.
func (u *Updater) Status() Status {
	s := u.Settings()
	repo, branch := s.From()
	out := Status{Version: u.Version, On: s.On, Channel: u.Channel(), Repo: repo, Branch: branch, MaxHold: short(s.Hold()),
		MachineHold: short(s.ComputerHold())}
	u.mu.Lock()
	out.Waiting = u.waiting
	if u.waiting != "" {
		since := u.since
		out.WaitingSince, out.Here = &since, maps.Clone(u.here)
	}
	st, _ := loadState(u.Data)
	u.mu.Unlock()
	if out.Waiting != "" && u.Queue != nil {
		if held, at, _, err := u.Queue.Held(); err == nil && held {
			out.HoldingSince = &at
		}
	}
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
