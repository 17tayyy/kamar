package proc

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestCommandRunsInTheSliceOnceConfined(t *testing.T) {
	if cmd := Command("sh", "-c", "true"); !slices.Equal(cmd.Args, []string{"sh", "-c", "true"}) {
		t.Fatalf("unconfined Command args = %q", cmd.Args)
	}
	p := confined("/run/user/1000", Slice)
	prefix.Store(&p)
	t.Cleanup(func() { prefix.Store(nil) })
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	cmd := Command("sh", "-c", "true")
	want := []string{"env", "XDG_RUNTIME_DIR=/run/user/1000", "systemd-run", "--user", "--scope", "--quiet", "--collect",
		"--slice=kamar.slice", "--", sh, "-c", "true"}
	if !slices.Equal(cmd.Args, want) {
		t.Errorf("confined Command args = %q, want %q", cmd.Args, want)
	}
}

func TestMemoryProperties(t *testing.T) {
	got := MemoryProperties(10 << 30)
	want := []string{"MemoryHigh=9126805504", "MemoryMax=10737418240"}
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
	t.Cleanup(func() { prefix.Store(nil) })
	if err := Confine(context.Background(), 1<<30); err != nil {
		t.Fatal(err)
	}
	cmd := Command("sh", "-c", `cat /sys/fs/cgroup$(cut -d: -f3 /proc/self/cgroup)/../memory.max`)
	cmd.Env = CleanEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if strings.TrimSpace(string(out)) != "1073741824" {
		t.Errorf("memory.max of the slice = %s", out)
	}
}
