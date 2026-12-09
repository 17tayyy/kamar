package proc

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestCommandIsHeldOnceConfined(t *testing.T) {
	if cmd := Command("sh", "-c", "true"); !slices.Equal(cmd.Args, []string{"sh", "-c", "true"}) {
		t.Fatalf("unconfined Command args = %q", cmd.Args)
	}
	current.Store(&confinement{dir: t.TempDir(), slice: "kamar-test.slice"})
	t.Cleanup(func() { current.Store(nil) })
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	want := []string{"sh", "-c", hold, "kamar-held", sh, "-c", "true"}
	if cmd := Command("sh", "-c", "true"); !slices.Equal(cmd.Args, want) {
		t.Errorf("confined Command args = %q, want %q", cmd.Args, want)
	}
}

func TestACommandSystemdCannotTakeRunsUnconfinedAndSaysSoOnce(t *testing.T) {
	var warned []error
	current.Store(&confinement{dir: t.TempDir(), slice: "kamar-test.slice", warn: func(err error) { warned = append(warned, err) }})
	failing.Store(false)
	t.Cleanup(func() { current.Store(nil); failing.Store(false) })

	cmd := Command("sh", "-c", "cat; exit 3")
	cmd.Stdin = strings.NewReader("its stdin")
	var out strings.Builder
	cmd.Stdout = &out
	if err := Start(cmd); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &exit) || exit.ExitCode() != 3 || out.String() != "its stdin" {
		t.Errorf("the command ended with %v, saying %q, want its own exit 3 and its stdin", err, out.String())
	}

	cmd = Command("sh", "-c", "echo ok")
	out.Reset()
	cmd.Stdout = &out
	if err := Start(cmd); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil || out.String() != "ok\n" {
		t.Errorf("the second command = %q, %v", out.String(), err)
	}
	if len(warned) != 1 {
		t.Errorf("warned %d times: %v", len(warned), warned)
	}
}

func TestStartLeavesCommandsItDidNotHoldAlone(t *testing.T) {
	current.Store(&confinement{dir: t.TempDir(), slice: "kamar-test.slice", warn: func(err error) { t.Errorf("warned: %v", err) }})
	t.Cleanup(func() { current.Store(nil) })
	cmd := exec.Command("sh", "-c", "exit 4")
	if err := Start(cmd); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Error("exit 4 passed")
	}
}

func TestMemoryProperties(t *testing.T) {
	got := MemoryProperties(10 << 30)
	want := []string{"MemoryHigh=9126805504", "MemoryMax=10737418240", "MemorySwapMax=0"}
	if !slices.Equal(got, want) {
		t.Errorf("MemoryProperties(10G) = %q, want %q", got, want)
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"10G": 10 << 30, "512M": 512 << 20, "1.5g": 3 << 29, "2048": 2048, " 4GB ": 4 << 30} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "G", "ten", "10X", "-1G", "0"} {
		if _, err := ParseSize(in); err == nil {
			t.Errorf("ParseSize(%q) took it", in)
		}
	}
}

func TestConfineHoldsProcessesToTheLimit(t *testing.T) {
	if os.Getenv("KAMAR_TEST_SYSTEMD") == "" {
		t.Skip("set KAMAR_TEST_SYSTEMD to try it with this computer's systemd user manager")
	}
	const slice = "kamar-test.slice"
	dir, err := runtimeDir()
	if err != nil {
		t.Fatal(err)
	}
	systemctl := func(args ...string) {
		t.Helper()
		cmd := exec.Command("systemctl", append([]string{"--user"}, args...)...)
		cmd.Env = append(CleanEnv(), "XDG_RUNTIME_DIR="+dir)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("systemctl --user %s: %v: %s", strings.Join(args, " "), err, out)
		}
	}
	t.Cleanup(func() {
		current.Store(nil)
		systemctl("revert", slice)
		systemctl("stop", slice)
	})
	if err := confine(context.Background(), slice, 1<<30, func(err error) { t.Errorf("warned: %v", err) }); err != nil {
		t.Fatal(err)
	}
	run := func() {
		t.Helper()
		cmd := Command("sh", "-c", `cat /sys/fs/cgroup$(cut -d: -f3 /proc/self/cgroup)/../memory.max; exit 5`)
		cmd.Env = CleanEnv()
		var out strings.Builder
		cmd.Stdout = &out
		if err := Start(cmd); err != nil {
			t.Fatal(err)
		}
		var exit *exec.ExitError
		if err := cmd.Wait(); !errors.As(err, &exit) || exit.ExitCode() != 5 {
			t.Errorf("the command ended with %v, want its own exit 5", err)
		}
		if strings.TrimSpace(out.String()) != "1073741824" {
			t.Errorf("memory.max of the slice = %q", out.String())
		}
	}
	run()
	// As when the user's manager comes back without the properties it had.
	systemctl("revert", slice)
	systemctl("stop", slice)
	run()
}

func TestALimitOffAPageHoldsToWhatTheKernelWrites(t *testing.T) {
	const limit = 1000000000
	page := int64(os.Getpagesize())
	want := limit / page * page
	if limit%page == 0 {
		t.Skipf("%d is a whole number of %d-byte pages", limit, page)
	}
	if got := pageLimit(limit); got != want {
		t.Fatalf("pageLimit(%d) = %d, want %d", limit, got, want)
	}
	cgroup := t.TempDir()
	if err := os.WriteFile(filepath.Join(cgroup, "memory.max"), []byte(strconv.FormatInt(want, 10)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	c := &confinement{dir: t.TempDir(), slice: "kamar-test.slice", limit: pageLimit(limit)}
	if err := c.limited(context.Background(), cgroup); err != nil {
		t.Errorf("the slice at %d bytes did not hold to it: %v", want, err)
	}
}

func TestSliceDir(t *testing.T) {
	cgroup := "0::/user.slice/user-1000.slice/user@1000.service/kamar.slice/kamar-test.slice/kamar-1-1.scope\n"
	if dir, ok := sliceDir(cgroup, "kamar-test.slice"); !ok || dir != "/sys/fs/cgroup/user.slice/user-1000.slice/user@1000.service/kamar.slice/kamar-test.slice" {
		t.Errorf("sliceDir = %q, %v", dir, ok)
	}
	if dir, ok := sliceDir(cgroup, "kamar.slice"); !ok || !strings.HasSuffix(dir, "/user@1000.service/kamar.slice") {
		t.Errorf("sliceDir of the parent = %q, %v", dir, ok)
	}
	if _, ok := sliceDir("0::/init.scope\n", "kamar.slice"); ok {
		t.Error("a process out of the slice is in it")
	}
}

// With no systemd user manager to ask, as in a WSL without linger, the tasks run with no limit, and kamar keeps why,
// for the apps to say how to fix it.
func TestWithNoSystemdTheTasksRunUnlimitedAndKamarSaysWhy(t *testing.T) {
	empty := t.TempDir()
	was := runtimeDirs
	runtimeDirs = func() []string { return []string{empty} }
	t.Cleanup(func() { runtimeDirs = was; Unconfine(context.Background()) })
	err := Confine(context.Background(), 1<<30, nil)
	var p *Problem
	if !errors.As(err, &p) {
		t.Fatalf("Confine with no systemd: %v, want a Problem", err)
	}
	want := ProblemManager
	if runtime.GOOS != "linux" {
		want = ProblemOS
	}
	if p.Kind != want || p.User == "" {
		t.Errorf("the problem: %+v, want kind %s and the user to fix it for", p, want)
	}
	st := Memory()
	if st.Limit != 0 || st.Problem == nil || st.Problem.Kind != want {
		t.Errorf("Memory() = %+v, want no limit and the problem", st)
	}
	cmd := Command("sh", "-c", "exit 3")
	if held(cmd) {
		t.Error("a process is held for a slice that is not there")
	}
	Unconfine(context.Background())
	if st := Memory(); st.Problem != nil || st.Limit != 0 {
		t.Errorf("with no limit asked, Memory() = %+v", st)
	}
}

// A bus whose manager is gone, as systemctl says it, is no manager to ask either.
func TestASystemctlThatReachesNoBusIsNoManager(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux has systemd")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bus"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	was := runtimeDirs
	runtimeDirs = func() []string { return []string{dir} }
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\necho 'Failed to connect to bus: No medium found' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Cleanup(func() { runtimeDirs = was; Unconfine(context.Background()) })
	var p *Problem
	if err := Confine(context.Background(), 1<<30, nil); !errors.As(err, &p) || p.Kind != ProblemManager {
		t.Errorf("Confine with a bus no manager answers: %v", err)
	}
}

// A kamar run apart from the user's, with the same user, holds its tasks to a slice of its own, not the user's.
func TestKamarSliceNamesASliceOfItsOwn(t *testing.T) {
	for env, want := range map[string]string{"": Slice, "kamar_verify.slice": "kamar_verify.slice", "kamar_verify": Slice,
		"a/b.slice": Slice, "a b.slice": Slice} {
		t.Setenv(SliceEnv, env)
		if got := SliceName(); got != want {
			t.Errorf("with %s=%q, the slice is %q, not %q", SliceEnv, env, got, want)
		}
	}
}
