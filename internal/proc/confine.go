package proc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Slice is the systemd user slice that holds every process Command starts once Confine has set it up, unless
// SliceName says another.
const Slice = "kamar.slice"

// SliceEnv names a slice of its own for a kamar that runs apart from the user's, with the same user, such as one
// tried in isolation: without it, its limit would be set on the user's kamar.slice.
const SliceEnv = "KAMAR_SLICE"

// SliceName is the slice Confine holds the processes to: SliceEnv's, when it names a slice, else Slice.
func SliceName() string {
	if s := os.Getenv(SliceEnv); strings.HasSuffix(s, ".slice") && !strings.ContainsAny(s, "/ ") {
		return s
	}
	return Slice
}

// hold is the shell a confined command starts as: it waits on fd 3 until Start has moved it into its slice, then
// becomes the command, keeping its pid.
const hold = `read _ <&3; exec 3<&-; exec "$@"`

type confinement struct {
	dir   string
	slice string
	limit int64
	warn  func(error)
	// cgroup is the slice's cgroup folder, once a process went into it.
	cgroup atomic.Pointer[string]
}

var (
	current atomic.Pointer[confinement]
	failing atomic.Bool
	scopes  atomic.Uint64
	problem atomic.Pointer[Problem]
)

// The kinds of Problem, which say how to fix it.
const (
	// ProblemOS is a system with no systemd, as any but Linux: nothing holds the tasks to a limit there.
	ProblemOS = "os"
	// ProblemManager is a Linux with no systemd user manager or user bus to ask, as without linger for a user with no
	// session open, or without dbus-user-session.
	ProblemManager = "manager"
	// ProblemSystemd is a systemd that would not take the limit or a process.
	ProblemSystemd = "systemd"
	// ProblemSize is a limit that is no amount of memory.
	ProblemSize = "size"
)

// Problem is why the tasks kamar starts run with no memory limit: Kind says what is wrong, for the apps to say how to
// fix it, Detail what failed, and User the user kamar runs as, whom the fix names.
type Problem struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
	User   string `json:"user,omitempty"`
}

func (p *Problem) Error() string {
	if p.Detail == "" {
		return p.Kind
	}
	return p.Detail
}

func newProblem(kind string, err error) *Problem {
	p := &Problem{Kind: kind, User: userName()}
	if err != nil {
		p.Detail = err.Error()
	}
	return p
}

func userName() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return os.Getenv("USER")
}

// Status is how the processes Command makes run now: held together to Limit bytes of memory, 0 for no limit, and
// Problem, when there is one, why they run with no limit, all or some.
type Status struct {
	Limit   int64
	Problem *Problem
}

// Memory is how the processes Command makes run now.
func Memory() Status {
	st := Status{Problem: problem.Load()}
	if c := current.Load(); c != nil {
		st.Limit = c.limit
	}
	return st
}

// Command is exec.Command, for a process Start moves into the slice Confine set up, when it did, before it runs, so
// that it and all it starts share its memory limit.
func Command(name string, args ...string) *exec.Cmd {
	if current.Load() == nil {
		return exec.Command(name, args...)
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return exec.Command(name, args...)
	}
	return exec.Command("sh", append([]string{"-c", hold, "kamar-held", path}, args...)...)
}

func held(cmd *exec.Cmd) bool {
	return len(cmd.Args) > 3 && cmd.Args[1] == "-c" && cmd.Args[2] == hold
}

// Start starts a command Command made, in the slice Confine set up when it did. When systemd cannot take it, such as
// when the user's manager has gone, the command runs with no limit, and Confine's warn hears of it once, until
// systemd takes one again. It uses the command's fd 3.
func Start(cmd *exec.Cmd) error {
	c := current.Load()
	if c == nil || !held(cmd) {
		scoreFirst(cmd)
		if err := cmd.Start(); err != nil {
			return err
		}
		adjustOOM(cmd.Process.Pid)
		return nil
	}
	aerr, err := c.start(cmd)
	if err != nil {
		return err
	}
	if aerr == nil {
		if failing.Swap(false) {
			problem.Store(nil)
		}
	} else {
		problem.Store(newProblem(ProblemSystemd, aerr))
		if !failing.Swap(true) && c.warn != nil {
			c.warn(aerr)
		}
	}
	return nil
}

// start starts a held command, moves it into the slice and lets it go on, wherever it ends up: err says it did not
// start, and aerr that it runs outside the slice.
func (c *confinement) start(cmd *exec.Cmd) (aerr, err error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer w.Close()
	cmd.ExtraFiles = []*os.File{r}
	err = cmd.Start()
	r.Close()
	if err != nil {
		return nil, err
	}
	aerr = c.attach(cmd.Process.Pid)
	adjustOOM(cmd.Process.Pid)
	_, _ = w.Write([]byte("\n"))
	return aerr, nil
}

// attach asks the user's systemd manager for a scope in the slice with the process pid in it, as systemd-run --scope
// does for itself, and waits until the process is in it.
func (c *confinement) attach(pid int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// OOMPolicy=continue keeps systemd from stopping the whole scope, such as an agent, when the kernel kills one of
	// its processes, such as a command the agent ran, for going over the limit. A systemd older than 243 knows no
	// OOMPolicy, and gets the scope without it.
	props := [][]string{
		{"4", "Slice", "s", c.slice, "PIDs", "au", "1", strconv.Itoa(pid), "CollectMode", "s", "inactive-or-failed", "OOMPolicy", "s", "continue"},
		{"3", "Slice", "s", c.slice, "PIDs", "au", "1", strconv.Itoa(pid), "CollectMode", "s", "inactive-or-failed"},
	}
	var failed error
	for _, p := range props {
		unit := fmt.Sprintf("kamar-%d-%d.scope", pid, scopes.Add(1))
		args := append([]string{"--user", "call", "org.freedesktop.systemd1", "/org/freedesktop/systemd1",
			"org.freedesktop.systemd1.Manager", "StartTransientUnit", "ssa(sv)a(sa(sv))", unit, "fail"}, p...)
		call := exec.CommandContext(ctx, "busctl", append(args, "0")...)
		call.Env = append(CleanEnv(), "XDG_RUNTIME_DIR="+c.dir)
		out, err := call.CombinedOutput()
		if err == nil {
			failed = nil
			break
		}
		failed = fmt.Errorf("systemd's user manager did not take it: %v: %s", err, strings.TrimSpace(string(out)))
		if !strings.Contains(string(out), "OOMPolicy") {
			break
		}
	}
	if failed != nil {
		return failed
	}
	for {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
		if err != nil {
			return err
		}
		if dir, ok := sliceDir(string(data), c.slice); ok {
			c.cgroup.Store(&dir)
			return c.limited(ctx, dir)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("systemd did not move it into %s in time", c.slice)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// limited makes sure the slice, in the cgroup dir, holds to the limit, and limits it again when it does not, as when
// the user's manager went and came back without the properties Confine gave it.
func (c *confinement) limited(ctx context.Context, dir string) error {
	if memoryMax(dir) == c.limit {
		return nil
	}
	if err := c.limitSlice(ctx); err != nil {
		return err
	}
	if got := memoryMax(dir); got != c.limit {
		return fmt.Errorf("%s holds to %d bytes, not %d", c.slice, got, c.limit)
	}
	return nil
}

// limitSlice gives the slice its memory properties, for as long as the user's manager runs.
func (c *confinement) limitSlice(ctx context.Context) error {
	set := exec.CommandContext(ctx, "systemctl", append([]string{"--user", "set-property", "--runtime", c.slice}, MemoryProperties(c.limit)...)...)
	set.Env = append(CleanEnv(), "XDG_RUNTIME_DIR="+c.dir)
	if out, err := set.CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl --user set-property: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// sliceDir is the cgroup dir of slice, from what /proc/<pid>/cgroup says of a process in it.
func sliceDir(cgroup, slice string) (string, bool) {
	for _, line := range strings.Split(cgroup, "\n") {
		path, ok := strings.CutPrefix(line, "0::")
		if !ok {
			continue
		}
		if i := strings.Index(path+"/", "/"+slice+"/"); i >= 0 {
			return "/sys/fs/cgroup" + path[:i+1+len(slice)], true
		}
	}
	return "", false
}

// memoryMax is the most memory the cgroup at dir may take, or -1 when it has no limit or kamar cannot read it.
func memoryMax(dir string) int64 {
	data, err := os.ReadFile(filepath.Join(dir, "memory.max"))
	if err != nil {
		return -1
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return -1
	}
	return n
}

// Confine has every process Command makes and Start starts from now on run in SliceName, which holds them together to
// limit bytes of memory, with no swap; warn hears when systemd cannot take one, which
// then runs with no limit. Called again, it holds them to the new limit. It fails with a *Problem, and leaves them
// unconfined, when this computer has no systemd user manager to ask or the manager will not take the limit.
func Confine(ctx context.Context, limit int64, warn func(error)) error {
	return confine(ctx, SliceName(), limit, warn)
}

// ConfineSlice is Confine with a slice of its own, such as a test's, which leaves kamar.slice alone.
func ConfineSlice(ctx context.Context, slice string, limit int64, warn func(error)) error {
	return confine(ctx, slice, limit, warn)
}

func confine(ctx context.Context, slice string, limit int64, warn func(error)) error {
	err := confineTo(ctx, slice, limit, warn)
	if err != nil {
		current.Store(nil)
		problem.Store(err)
		return err
	}
	return nil
}

func confineTo(ctx context.Context, slice string, limit int64, warn func(error)) *Problem {
	if runtime.GOOS != "linux" {
		return newProblem(ProblemOS, errors.New("only Linux has systemd"))
	}
	limit = pageLimit(limit)
	if limit <= 0 {
		return newProblem(ProblemSize, errors.New("the memory limit must be at least a page of memory"))
	}
	dir, err := runtimeDir()
	if err != nil {
		return newProblem(ProblemManager, err)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := &confinement{dir: dir, slice: slice, limit: limit, warn: warn}
	if err := c.limitSlice(ctx); err != nil {
		// A bus left behind by a manager that went, or one systemctl cannot reach, is no manager to ask.
		if strings.Contains(err.Error(), "Failed to connect to bus") {
			return newProblem(ProblemManager, err)
		}
		return newProblem(ProblemSystemd, err)
	}
	try := exec.Command("sh", "-c", hold, "kamar-held", "true")
	aerr, err := c.start(try)
	if err == nil {
		err = try.Wait()
	}
	if err = errors.Join(aerr, err); err != nil {
		return newProblem(ProblemSystemd, err)
	}
	failing.Store(false)
	problem.Store(nil)
	current.Store(c)
	return nil
}

// Unconfine has the processes Command makes from now on run with no memory limit, and lifts the limit of the slice
// Confine set up, if any, from those that run in it.
func Unconfine(ctx context.Context) {
	problem.Store(nil)
	failing.Store(false)
	c := current.Swap(nil)
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	set := exec.CommandContext(ctx, "systemctl", "--user", "set-property", "--runtime", c.slice, "MemoryHigh=infinity", "MemoryMax=infinity", "MemorySwapMax=infinity")
	set.Env = append(CleanEnv(), "XDG_RUNTIME_DIR="+c.dir)
	_ = set.Run()
}

// OOMKills is how many processes the kernel has killed in the slice Confine set up for going over its limit, or -1
// when there is no such slice or kamar cannot read it.
func OOMKills() int64 {
	c := current.Load()
	if c == nil {
		return -1
	}
	dir := c.cgroup.Load()
	if dir == nil {
		return -1
	}
	events, err := os.ReadFile(filepath.Join(*dir, "memory.events"))
	if err != nil {
		return -1
	}
	for _, line := range strings.Split(string(events), "\n") {
		if n, ok := strings.CutPrefix(line, "oom_kill "); ok {
			if v, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
				return v
			}
		}
	}
	return -1
}

// pageLimit is limit rounded down to a whole page, as the kernel writes it in memory.max.
func pageLimit(limit int64) int64 {
	page := int64(os.Getpagesize())
	return limit / page * page
}

// MemoryProperties are the systemd properties that hold a slice to limit bytes, with no swap: on a computer with swap,
// what goes over the limit would otherwise go on into swap, filling it and slowing down the whole computer, rather than
// die. With no swap, MemoryHigh would not reclaim what a process holds either, only stall it below the limit until its
// timeout, so the slice has none: what goes over the limit is killed at once.
func MemoryProperties(limit int64) []string {
	return []string{"MemoryHigh=infinity", fmt.Sprintf("MemoryMax=%d", limit), "MemorySwapMax=0"}
}

// runtimeDirs are where the user's systemd manager may listen: XDG_RUNTIME_DIR, or /run/user/<uid> when kamar was
// started without it, as when Windows starts it in WSL.
var runtimeDirs = func() []string {
	dirs := []string{fmt.Sprintf("/run/user/%d", os.Getuid())}
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		dirs = append([]string{d}, dirs...)
	}
	return dirs
}

// runtimeDir is the first of runtimeDirs where the user's systemd manager listens.
func runtimeDir() (string, error) {
	dirs := runtimeDirs()
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, "bus")); err == nil {
			return d, nil
		}
	}
	return "", fmt.Errorf("no systemd user manager listens in %s", strings.Join(dirs, " nor "))
}

// ParseSize reads an amount of memory as systemd writes it, such as 10G or 512M: bytes, or K, M, G or T of them,
// each 1024 of the one before.
func ParseSize(s string) (int64, error) {
	s = strings.TrimSpace(s)
	num, mult := strings.TrimRight(s, "KMGTkmgtBb"), int64(1)
	unit := strings.ToUpper(strings.TrimSuffix(strings.TrimSuffix(s[len(num):], "B"), "b"))
	switch unit {
	case "":
	case "K":
		mult = 1 << 10
	case "M":
		mult = 1 << 20
	case "G":
		mult = 1 << 30
	case "T":
		mult = 1 << 40
	default:
		return 0, fmt.Errorf("%q is not an amount of memory, such as 10G", s)
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(num), 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%q is not an amount of memory, such as 10G", s)
	}
	return int64(n * float64(mult)), nil
}
