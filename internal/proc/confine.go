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

var prefix atomic.Pointer[[]string]

// Command is exec.Command, inside the slice Confine set up when it did, so that the process and all it starts share
// its memory limit. The process keeps its pid, since systemd-run --scope becomes the command it runs.
func Command(name string, args ...string) *exec.Cmd {
	p := prefix.Load()
	if p == nil {
		return exec.Command(name, args...)
	}
	if !strings.ContainsRune(name, filepath.Separator) {
		if path, err := exec.LookPath(name); err == nil {
			name = path
		}
	}
	all := append(append(append([]string(nil), (*p)[1:]...), name), args...)
	return exec.Command((*p)[0], all...)
}

// confined is the command line that runs a command in slice through the systemd user manager at runtimeDir.
func confined(runtimeDir, slice string) []string {
	return []string{"env", "XDG_RUNTIME_DIR=" + runtimeDir, "systemd-run", "--user", "--scope", "--quiet", "--collect",
		"--slice=" + slice, "--"}
}

// Confine has every process Command starts from now on run in Slice, which holds them together to limit bytes of
// memory, and reclaims memory from them past 85% of it. It fails, and leaves them unconfined, when this computer
// has no systemd user manager to ask.
func Confine(ctx context.Context, limit int64) error {
	if runtime.GOOS != "linux" {
		return errors.New("only Linux has systemd")
	}
	if limit <= 0 {
		return errors.New("the memory limit must be above zero")
	}
	dir, err := runtimeDir()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	env := append(CleanEnv(), "XDG_RUNTIME_DIR="+dir)
	set := exec.CommandContext(ctx, "systemctl", append([]string{"--user", "set-property", "--runtime", Slice}, MemoryProperties(limit)...)...)
	set.Env = env
	if out, err := set.CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl --user set-property: %v: %s", err, strings.TrimSpace(string(out)))
	}
	p := confined(dir, Slice)
	try := exec.CommandContext(ctx, p[0], append(p[1:], "true")...)
	try.Env = env
	if out, err := try.CombinedOutput(); err != nil {
		return fmt.Errorf("systemd-run --user --scope: %v: %s", err, strings.TrimSpace(string(out)))
	}
	prefix.Store(&p)
	return nil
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
		if _, err := os.Stat(filepath.Join(d, "systemd", "private")); err == nil {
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
