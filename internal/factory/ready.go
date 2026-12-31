package factory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/disk"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/vault"
)

// ReadyRepo is a repository this computer keeps a worktree ready for: its base, empty for its default branch, the
// setup that readies a worktree, the files whose change has the setup run again, and what the setup gets: the
// repository's secrets and, when set, the GitHub token to fetch it with.
type ReadyRepo struct {
	Source  string            `json:"source"`
	Base    string            `json:"base,omitempty"`
	Setup   string            `json:"setup"`
	Deps    []string          `json:"deps,omitempty"`
	Secrets map[string]string `json:"secrets,omitempty"`
	// Hosted are its secrets with hosts, which the setup gets a marker of.
	Hosted []secretproxy.Secret `json:"hosted_secrets,omitempty"`
	Token  string               `json:"github,omitempty"`
	// Stopped says kamar's server has an alert up of this setup on this computer: it is not tried again until the user
	// says so, which takes the alert down, or its command or its secrets change.
	Stopped bool `json:"stopped,omitempty"`
}

// readyWorktree is a worktree kept ready, detached at Commit of its base with Setup run in it.
type readyWorktree struct {
	Source string `json:"source"`
	Base   string `json:"base"`
	Setup  string `json:"setup"`
	// Secrets is a digest of the secrets the setup ran with, which a task with others does not take it with.
	Secrets string    `json:"secrets,omitempty"`
	Deps    []string  `json:"deps"`
	Dir     string    `json:"dir"`
	Commit  string    `json:"commit"`
	At      time.Time `json:"at"`
	// Leaks are the requests of its setup kamar cut, which the task that takes it tells as its own.
	Leaks []secretproxy.Leak `json:"leaks,omitempty"`
}

// readyPrefix starts the folder of a worktree made ready, under worktrees/: a task that takes it works there.
const readyPrefix = "ready-"

// readyFile is where kamar keeps what is ready for a repository's base, under ready/ in its data folder.
func readyFile(data, source, base string) string {
	sum := sha256.Sum256([]byte(source + "\n" + base))
	return filepath.Join(data, "ready", repo.Name(source)+"-"+hex.EncodeToString(sum[:4])+".json")
}

// secretsDigest stands for a setup's secrets, empty when there are none, so that a change of any of them shows; of one
// with hosts, whose value the setup never has, only its name counts.
func secretsDigest(secrets map[string]string, hosted []secretproxy.Secret) string {
	if len(secrets)+len(hosted) == 0 {
		return ""
	}
	all := secretEnv(secrets)
	for _, s := range hosted {
		all = append(all, s.Name)
	}
	sum := sha256.Sum256([]byte(strings.Join(all, "\x00")))
	return hex.EncodeToString(sum[:])
}

// takenFile is where kamar notes that the worktree made ready at dir is a task's now, with the task's id: it is pruned
// no more, whatever its branch, and goes when the task is cleaned up.
func takenFile(data, dir string) string {
	return filepath.Join(data, "ready", "taken", filepath.Base(dir))
}

// takenBy are the worktrees made ready that the task took, by where they are.
func takenBy(data, id string) []string {
	files, _ := filepath.Glob(filepath.Join(data, "ready", "taken", readyPrefix+"*"))
	var dirs []string
	for _, f := range files {
		if got, err := os.ReadFile(f); err == nil && strings.TrimSpace(string(got)) == id {
			dirs = append(dirs, filepath.Join(data, "worktrees", filepath.Base(f)))
		}
	}
	return dirs
}

func readReady(file string) (readyWorktree, bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return readyWorktree{}, false
	}
	var rw readyWorktree
	if json.Unmarshal(data, &rw) != nil || rw.Dir == "" || rw.Commit == "" {
		return readyWorktree{}, false
	}
	if _, err := os.Stat(rw.Dir); err != nil {
		return readyWorktree{}, false
	}
	return rw, true
}

func writeReady(file string, rw readyWorktree) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(rw)
	if err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// dropReady removes a worktree made ready, with the clone's lock held.
func dropReady(ctx context.Context, clone repo.Clone, dir string) {
	ctx = context.WithoutCancel(ctx)
	if err := clone.RemoveWorktree(ctx, repo.Worktree{Dir: dir}); err != nil {
		_ = os.RemoveAll(dir)
		_ = clone.PruneWorktrees(ctx)
	}
}

// touchesDeps are the files of changed that match any of the patterns: by name, or by path from the root when the
// pattern has a slash.
func touchesDeps(changed, patterns []string) []string {
	var hit []string
	for _, f := range changed {
		for _, p := range patterns {
			name := path.Base(f)
			if strings.Contains(p, "/") {
				name = f
			}
			if ok, _ := path.Match(strings.TrimPrefix(p, "/"), name); ok {
				hit = append(hit, f)
				break
			}
		}
	}
	return hit
}

// takeReady has a new task of the clone's base start on the worktree kept ready for it, if there is one made with the
// task's setup, on a new branch at the base as it is now. It reports how the setup went: already run, or nil when the
// base changed a dependency file since and the setup has to run again. Without one ready it takes nothing. The clone's
// lock is held and the clone is up to date.
func (f Factory) takeReady(ctx context.Context, clone repo.Clone, t Task, id, base, branch string) (repo.Worktree, *gates.Outcome, bool) {
	if t.Setup == "" {
		return repo.Worktree{}, nil, false
	}
	file := readyFile(f.Data, t.Source, base)
	rw, ok := readReady(file)
	if !ok {
		return repo.Worktree{}, nil, false
	}
	_ = os.Remove(file)
	target, err := clone.Resolve(ctx, "origin/"+base)
	if rw.Setup != t.Setup || rw.Secrets != secretsDigest(t.Secrets, t.Hosted) || err != nil {
		dropReady(ctx, clone, rw.Dir)
		return repo.Worktree{}, nil, false
	}
	var changed []string
	if rw.Commit != target {
		if changed, err = clone.ChangedFiles(ctx, rw.Commit, target); err != nil {
			dropReady(ctx, clone, rw.Dir)
			return repo.Worktree{}, nil, false
		}
	}
	w := repo.Worktree{Dir: rw.Dir}
	if err := w.Switch(ctx, branch, target); err != nil {
		dropReady(ctx, clone, rw.Dir)
		return repo.Worktree{}, nil, false
	}
	w.Branch, w.Base = branch, "origin/"+base
	t.proxy.Had(rw.Leaks)
	if err := os.MkdirAll(filepath.Dir(takenFile(f.Data, w.Dir)), 0o700); err == nil {
		_ = os.WriteFile(takenFile(f.Data, w.Dir), []byte(id+"\n"), 0o600)
	}
	if len(touchesDeps(changed, rw.Deps)) > 0 {
		return w, nil, true
	}
	said := fmt.Sprintf("kamar took a worktree it had ready at %s, with the setup already run", short(rw.Commit))
	if rw.Commit != target {
		said += fmt.Sprintf(", and brought it up to %s, whose changes touch no dependency file", short(target))
	}
	return w, &gates.Outcome{Gate: gates.Gate{Name: "setup", Command: t.Setup}, OK: true, Output: said}, true
}

// tasksHere counts the tasks that run on this computer, and stops the worktree being made ready, if any, when one
// starts: a computer makes worktrees ready only while it is free.
var tasksHere struct {
	sync.Mutex
	n         int
	preparing context.CancelCauseFunc
}

// errTaskStarted is why a worktree being made ready stops: a task started on this computer.
var errTaskStarted = errors.New("a task started on this computer")

func taskStarts() (ends func()) {
	tasksHere.Lock()
	tasksHere.n++
	if tasksHere.preparing != nil {
		tasksHere.preparing(errTaskStarted)
	}
	tasksHere.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			tasksHere.Lock()
			tasksHere.n--
			tasksHere.Unlock()
		})
	}
}

// Busy says whether a task runs on this computer.
func Busy() bool {
	tasksHere.Lock()
	defer tasksHere.Unlock()
	return tasksHere.n > 0
}

// whileFree is ctx for making a worktree ready, which ends when a task starts on this computer; not ok when one runs.
func whileFree(ctx context.Context) (context.Context, func(), bool) {
	tasksHere.Lock()
	defer tasksHere.Unlock()
	if tasksHere.n > 0 || tasksHere.preparing != nil {
		return ctx, func() {}, false
	}
	ctx, cancel := context.WithCancelCause(ctx)
	tasksHere.preparing = cancel
	return ctx, func() {
		tasksHere.Lock()
		tasksHere.preparing = nil
		tasksHere.Unlock()
		cancel(nil)
	}, true
}

// Prepare keeps a worktree of the repository's base ready on this computer, with its setup run, while no task runs
// here, and when the repository has a clone here: it makes one, or brings the one there is up to date, running the
// setup again when the base changed a dependency file. The setup runs in this computer's heavy turn. One that failed is
// tried again when the base moves, or failedWait later, until it failed too many times in a row. It says what it did,
// nothing when there was nothing to do, and stops when a task starts.
func (f Factory) Prepare(ctx context.Context, rr ReadyRepo) (string, error) {
	clone := repo.Clone{Dir: repo.CloneDir(f.Data, rr.Source), Source: rr.Source}
	if rr.Setup == "" {
		return "", nil
	}
	if _, err := os.Stat(filepath.Join(clone.Dir, ".git")); err != nil {
		return "", nil
	}
	failed := f.setupFailedOf(rr)
	if failed.Told && rr.Stopped {
		return "", nil
	}
	if failed.Told {
		// The user had it tried again, so what failed before counts no more.
		failed = setupFailed{}
	}
	ctx, done, ok := whileFree(ctx)
	if !ok {
		return "", nil
	}
	defer done()
	token := rr.Token
	if token == "" {
		token = f.token(rr.Source)
	}
	deps := rr.Deps
	if len(deps) == 0 {
		deps = []string{}
	}
	var file, base, target, said string
	var w repo.Worktree
	var leaks []secretproxy.Leak
	var err error
	repo.Locked(clone.Dir, func() {
		if clone, err = repo.Sync(ctx, rr.Source, clone.Dir, token); err != nil {
			return
		}
		if base = rr.Base; base == "" {
			if base, err = clone.DefaultBranch(ctx); err != nil {
				return
			}
		}
		if target, err = clone.Resolve(ctx, "origin/"+base); err != nil {
			return
		}
		file = readyFile(f.Data, rr.Source, base)
		if failed.Times > 0 && failed.Commit == target && time.Since(failed.At) < failedWait {
			file = ""
			return
		}
		rw, had := readReady(file)
		if had && (rw.Setup != rr.Setup || rw.Secrets != secretsDigest(rr.Secrets, rr.Hosted)) {
			_ = os.Remove(file)
			dropReady(ctx, clone, rw.Dir)
			had = false
		}
		if had && rw.Commit == target {
			if !slices.Equal(rw.Deps, deps) {
				rw.Deps = deps
				err = writeReady(file, rw)
			}
			file = ""
			return
		}
		if had {
			// Taken off the shelf while it changes, so that no task starts on it halfway.
			_ = os.Remove(file)
			changed, cerr := clone.ChangedFiles(ctx, rw.Commit, target)
			w = repo.Worktree{Dir: rw.Dir}
			if cerr != nil || w.Detach(ctx, target) != nil {
				dropReady(ctx, clone, rw.Dir)
			} else if touched := touchesDeps(changed, deps); len(touched) == 0 {
				rw.Commit, rw.Deps, rw.At = target, deps, time.Now().UTC()
				err, file = writeReady(file, rw), ""
				said = fmt.Sprintf("brought the worktree ready for %s up to %s, with no change to its dependency files", base, short(target))
				return
			} else {
				leaks = rw.Leaks
				said = fmt.Sprintf("brought the worktree ready for %s up to %s and ran its setup again, since %s changed", base, short(target),
					strings.Join(touched, ", "))
				return
			}
		}
		w, err = clone.AddDetached(ctx, filepath.Join(f.Data, "worktrees", readyPrefix+newID()), target)
		said = fmt.Sprintf("made a worktree of %s at %s ready, with its setup run", base, short(target))
	})
	if ctx.Err() != nil {
		if w.Dir != "" && file != "" {
			repo.Locked(clone.Dir, func() { dropReady(ctx, clone, w.Dir) })
		}
		return "", context.Cause(ctx)
	}
	if err != nil || file == "" {
		return said, err
	}
	o, cut := f.readySetup(ctx, rr, clone, w)
	leaks = slices.Concat(leaks, cut)
	if !o.OK {
		// Measured with the worktree still there, as it may be what filled the disk.
		noRoom := f.noRoom()
		repo.Locked(clone.Dir, func() { dropReady(ctx, clone, w.Dir) })
		if ctx.Err() != nil {
			return "", context.Cause(ctx)
		}
		out := strings.TrimSpace(o.Output)
		if r := []rune(out); len(r) > 500 {
			out = "…" + string(r[len(r)-500:])
		}
		if noRoom || disk.SaysFull(o.Output) {
			// It says nothing of the setup, which is tried again once there is room.
			return "", fmt.Errorf("its setup failed for want of room on the disk, which does not count: %s", out)
		}
		now := time.Now().UTC()
		if failed.Times == 0 {
			failed.Since = now
		}
		failed.Source, failed.Base, failed.Setup, failed.Secrets = rr.Source, rr.Base, rr.Setup, secretsDigest(rr.Secrets, rr.Hosted)
		failed.Commit, failed.Why, failed.At = target, out, now
		failed.Times++
		if err := failed.save(failedFile(f.Data, rr)); err != nil {
			return "", fmt.Errorf("its setup failed, and kamar could not keep that it did, %w: %s", err, out)
		}
		return "", fmt.Errorf("its setup failed, %d in a row: %s", failed.Times, out)
	}
	_ = os.Remove(failedFile(f.Data, rr))
	repo.Locked(clone.Dir, func() {
		err = writeReady(file, readyWorktree{Source: rr.Source, Base: base, Setup: rr.Setup, Secrets: secretsDigest(rr.Secrets, rr.Hosted), Deps: deps, Dir: w.Dir, Commit: target,
			At: time.Now().UTC(), Leaks: leaks})
	})
	return said, err
}

// readySetup runs the setup in a worktree being made ready, as a task's would but with no task, in this computer's
// heavy turn, and gives the requests of it kamar cut.
func (f Factory) readySetup(ctx context.Context, rr ReadyRepo, clone repo.Clone, w repo.Worktree) (gates.Outcome, []secretproxy.Leak) {
	env := []string{"KAMAR_WORKTREE=" + w.Dir, "KAMAR_CLONE=" + clone.Dir}
	if l, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
		env = append(env, fmt.Sprintf("KAMAR_PORT=%d", l.Addr().(*net.TCPAddr).Port))
		l.Close()
	}
	if !heavyTurn(ctx) {
		return gates.Outcome{Gate: gates.Gate{Name: "setup", Command: rr.Setup}, ExitCode: -1}, nil
	}
	defer func() { <-heavySlot }()
	t, _, closeProxy, err := f.withProxy(Task{ID: filepath.Base(w.Dir), Secrets: rr.Secrets, Hosted: rr.Hosted})
	if err != nil {
		return gates.Outcome{Gate: gates.Gate{Name: "setup", Command: rr.Setup}, ExitCode: -1, Output: err.Error()}, nil
	}
	defer closeProxy()
	f, dropTemp, err := f.withTemp(newID())
	if err != nil {
		return gates.Outcome{Gate: gates.Gate{Name: "setup", Command: rr.Setup}, ExitCode: -1, Output: err.Error()}, nil
	}
	defer dropTemp(ctx)
	noteCompose(ctx, w.Dir)
	o := gates.Setup(ctx, w.Dir, rr.Setup, f.limit(f.Limits.Gate, 15*time.Minute), slices.Concat(f.Env, env, t.secretEnv()))
	o.Output = vault.Redact(o.Output, t.Hidden())
	leaks := t.proxy.Leaks()
	for _, l := range leaks {
		log.Printf("making a worktree of %s ready, kamar cut a request that carried the secret %s to %s", repo.Name(rr.Source), l.Name, l.Host)
	}
	if len(leaks) > 0 && f.OnReadyCut != nil {
		f.OnReadyCut(rr.Source, leaks)
	}
	if o.OK && ctx.Err() == nil {
		if err := w.IgnoreUntracked(ctx); err != nil {
			o.OK, o.Output = false, o.Output+"\nkamar could not keep what the setup made out of commits: "+err.Error()
		}
	} else if ctx.Err() != nil {
		o.OK = false
	}
	return o, leaks
}

// PruneReady removes the worktrees kept ready on this computer that serve none of repos any more, as when a
// repository is no longer kamar's, its setup is gone or its base changed, and those a kamar that stopped left half made.
func (f Factory) PruneReady(ctx context.Context, repos []ReadyRepo) {
	files, _ := filepath.Glob(filepath.Join(f.Data, "ready", "*.json"))
	kept := map[string]bool{}
	for _, file := range files {
		rw, ok := readReady(file)
		serves := ok && slices.ContainsFunc(repos, func(rr ReadyRepo) bool {
			return rr.Source == rw.Source && rr.Setup != "" && (rr.Base == "" || rr.Base == rw.Base)
		})
		if serves {
			kept[rw.Dir] = true
			continue
		}
		_ = os.Remove(file)
		if !ok {
			continue
		}
		clone := repo.Clone{Dir: repo.CloneDir(f.Data, rw.Source)}
		repo.Locked(clone.Dir, func() { dropReady(ctx, clone, rw.Dir) })
	}
	failures, _ := filepath.Glob(filepath.Join(f.Data, "ready", "*"+failedExt))
	for _, file := range failures {
		if !slices.ContainsFunc(repos, func(rr ReadyRepo) bool { return failedFile(f.Data, rr) == file }) {
			_ = os.Remove(file)
		}
	}
	marks, _ := filepath.Glob(filepath.Join(f.Data, "ready", "taken", readyPrefix+"*"))
	for _, m := range marks {
		if _, err := os.Stat(filepath.Join(f.Data, "worktrees", filepath.Base(m))); errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(m)
		}
	}
	tasksHere.Lock()
	busy := tasksHere.preparing != nil
	tasksHere.Unlock()
	if busy {
		return
	}
	clones, _ := filepath.Glob(filepath.Join(f.Data, "repos", "*"))
	for _, dir := range clones {
		clone := repo.Clone{Dir: dir}
		repo.Locked(dir, func() {
			all, err := clone.Worktrees(ctx)
			if err != nil {
				return
			}
			for _, w := range all {
				if w.Branch == "" && strings.HasPrefix(filepath.Base(w.Dir), readyPrefix) && !kept[w.Dir] && !taken(f.Data, w.Dir) {
					dropReady(ctx, clone, w.Dir)
				}
			}
		})
	}
}

// taken says a task took the worktree made ready at dir.
func taken(data, dir string) bool {
	_, err := os.Stat(takenFile(data, dir))
	return err == nil
}

func (f Factory) noRoom() bool { return f.NoRoom != nil && f.NoRoom() }

// KeepReady prunes the worktrees kept ready on this computer to those of repos, and then, one repository after
// another and while no task runs here and its disk has room, makes ready or brings up to date the worktree of each.
// say hears what it did, and tell, when set, takes to kamar's server which setups stop being tried, and which go well
// again.
func (f Factory) KeepReady(ctx context.Context, repos []ReadyRepo, tell func(context.Context, SetupReport) error, say func(string)) {
	f.PruneReady(ctx, repos)
	for _, rr := range repos {
		if ctx.Err() != nil || Busy() || f.noRoom() {
			return
		}
		did, err := f.Prepare(ctx, rr)
		switch {
		case errors.Is(err, errTaskStarted):
			return
		case err != nil && ctx.Err() == nil:
			say(fmt.Sprintf("keeping a worktree of %s ready: %v", repo.Name(rr.Source), err))
		case did != "":
			say(repo.Name(rr.Source) + ": " + did)
		}
		if tell == nil || ctx.Err() != nil {
			continue
		}
		if terr := f.tellSetup(ctx, rr, err == nil, tell); terr != nil {
			say(fmt.Sprintf("telling kamar's server how the setup of %s goes: %v", repo.Name(rr.Source), terr))
		}
	}
}
