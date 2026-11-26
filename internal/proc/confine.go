package proc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Slice is the systemd user slice that holds every process Command starts once Confine has set it up.
const Slice = "kamar.slice"

// hold is the shell a confined command starts as: it waits on fd 3 until Start has moved it into its slice, then
// becomes the command, keeping its pid.
const hold = `read _ <&3; exec 3<&-; exec "$@"`

type confinement struct {
	dir   string
	slice string
	limit int64
	warn  func(error)
}

var (
	current atomic.Pointer[confinement]
	failing atomic.Bool
	scopes  atomic.Uint64
)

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
		failing.Store(false)
	} else if !failing.Swap(true) && c.warn != nil {
		c.warn(aerr)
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
	unit := fmt.Sprintf("kamar-%d-%d.scope", pid, scopes.Add(1))
	call := exec.CommandContext(ctx, "busctl", "--user", "call", "org.freedesktop.systemd1", "/org/freedesktop/systemd1",
		"org.freedesktop.systemd1.Manager", "StartTransientUnit", "ssa(sv)a(sa(sv))", unit, "fail",
		"3", "Slice", "s", c.slice, "PIDs", "au", "1", strconv.Itoa(pid), "CollectMode", "s", "inactive-or-failed", "0")
	call.Env = append(CleanEnv(), "XDG_RUNTIME_DIR="+c.dir)
	if out, err := call.CombinedOutput(); err != nil {
		return fmt.Errorf("systemd's user manager did not take it: %v: %s", err, strings.TrimSpace(string(out)))
	}
	for {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
		if err != nil {
			return err
		}
		if dir, ok := sliceDir(string(data), c.slice); ok {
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

// Confine has every process Command makes and Start starts from now on run in Slice, which holds them together to
// limit bytes of memory, and reclaims memory from them past 85% of it; warn hears when systemd cannot take one, which
// then runs with no limit. It fails, and leaves them unconfined, when this computer has no systemd user manager to ask.
func Confine(ctx context.Context, limit int64, warn func(error)) error {
	return confine(ctx, Slice, limit, warn)
}

func confine(ctx context.Context, slice string, limit int64, warn func(error)) error {
	if runtime.GOOS != "linux" {
		return errors.New("only Linux has systemd")
	}
	limit = pageLimit(limit)
	if limit <= 0 {
		return errors.New("the memory limit must be at least a page of memory")
	}
	dir, err := runtimeDir()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := &confinement{dir: dir, slice: slice, limit: limit, warn: warn}
	if err := c.limitSlice(ctx); err != nil {
		return err
	}
	try := exec.Command("sh", "-c", hold, "kamar-held", "true")
	aerr, err := c.start(try)
	if err == nil {
		err = try.Wait()
	}
	if err = errors.Join(aerr, err); err != nil {
		return err
	}
	failing.Store(false)
	current.Store(c)
	return nil
}

// pageLimit is limit rounded down to a whole page, as the kernel writes it in memory.max.
func pageLimit(limit int64) int64 {
	page := int64(os.Getpagesize())
	return limit / page * page
}

// MemoryProperties are the systemd properties that hold a slice to limit bytes, reclaiming from it past 85% of them.
func MemoryProperties(limit int64) []string {
	return []string{fmt.Sprintf("MemoryHigh=%d", limit*85/100), fmt.Sprintf("MemoryMax=%d", limit)}
}

// runtimeDir is where the user's systemd manager listens: XDG_RUNTIME_DIR, or /run/user/<uid> when kamar was started
// without it, as when Windows starts it in WSL.
func runtimeDir() (string, error) {
	dirs := []string{fmt.Sprintf("/run/user/%d", os.Getuid())}
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		dirs = append([]string{d}, dirs...)
	}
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
