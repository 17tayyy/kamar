//go:build unix

package upgrade

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// installed puts a new version in place that runs body, a script of sh, and is the watcher of its first start: the
// kamar before it, which runs from the program kept.
func installed(t *testing.T, body string) (*rig, *Updater) {
	t.Helper()
	r := newRig(t)
	r.install()
	if err := os.WriteFile(r.exe, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	u := r.updater(oldSHA[:7])
	if got := u.Previous(); got != r.exe+".prev" {
		t.Fatalf("the first start of a new version is watched by %q, want %q", got, r.exe+".prev")
	}
	return r, u
}

func TestAVersionThatDiesAsItStartsGivesWayToTheOneBefore(t *testing.T) {
	for name, c := range map[string]struct{ body, why string }{
		"it exits with an error":      {"#!/bin/sh\necho cannot start >&2\nexit 3\n", "exit status 3"},
		"it exits with none":          {"#!/bin/sh\nexit 0\n", "exit status 0"},
		"a signal kills it":           {"#!/bin/sh\nkill -SEGV $$\n", "segmentation fault"},
		"it is no program":            {"\x7fELF of another system", "it cannot run"},
		"its interpreter is not here": {"#!/nowhere/loader\n", "it cannot run"},
	} {
		t.Run(name, func(t *testing.T) {
			r, u := installed(t, c.body)
			if _, next := u.Watch([]string{"kamar", "serve"}, nil); !next {
				t.Fatal("the watcher does not run the kamar before")
			}
			checkRolledBack(t, r, c.why)
			if got := u.Previous(); got != "" {
				t.Errorf("the kamar before starts watched by %q", got)
			}
			if c, err := u.Check(context.Background()); c != nil || err != nil {
				t.Errorf("it would install it again: %+v, %v", c, err)
			}
		})
	}
}

func TestAVersionThatHangsAsItStartsGivesWayToTheOneBefore(t *testing.T) {
	r, u := installed(t, "#!/bin/sh\nexec sleep 60\n")
	u.FirstStart = 50 * time.Millisecond
	if _, next := u.Watch([]string{"kamar", "serve"}, nil); !next {
		t.Fatal("the watcher does not run the kamar before")
	}
	checkRolledBack(t, r, "it did not serve within 50ms")
}

// served is a script that notes in update.json that its version served, as Confirm does, and then runs rest.
func served(t *testing.T, r *rig, rest string) {
	t.Helper()
	st, err := loadState(r.data)
	if err != nil {
		t.Fatal(err)
	}
	st.Trying.Starts, st.Trying.Serving, st.Trying.Served = 1, true, true
	other := t.TempDir()
	if err := saveState(other, st); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("#!/bin/sh\necho \"$@\" > %s/args\ncp %s %s\n%s\n", other, statePath(other), statePath(r.data), rest)
	if err := os.WriteFile(r.exe, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if b, _ := os.ReadFile(filepath.Join(other, "args")); strings.TrimSpace(string(b)) != "serve --agents 2" {
			t.Errorf("it ran with %q", b)
		}
	})
}

func TestTheWatcherKeepsAVersionThatServed(t *testing.T) {
	for name, c := range map[string]struct {
		rest string
		code int
		next bool
	}{
		"it ends well":                 {"exit 0", 0, false},
		"it fails later":               {"exit 4", 4, false},
		"memory runs out":              {"kill -KILL $$", 1, false},
		"it installed another version": {fmt.Sprintf("exit %d", RunNext), 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			r, u := installed(t, "")
			served(t, r, c.rest)
			if code, next := u.Watch([]string{"kamar", "serve", "--agents", "2"}, nil); code != c.code || next != c.next {
				t.Errorf("Watch = %d, %v; want %d, %v", code, next, c.code, c.next)
			}
			if st, _ := loadState(r.data); st.Trying == nil || len(st.Failed) > 0 {
				t.Errorf("update.json: %+v", st)
			}
		})
	}
}

// ready is a script that makes the file it is given once it takes SIGTERM, and then waits for it.
func ready(file string) string {
	return "#!/bin/sh\ntrap 'exit 0' TERM\ntouch " + file + "\nwhile :; do sleep 0.02; done\n"
}

func watchUntil(t *testing.T, u *Updater, file string, then func()) (int, bool) {
	t.Helper()
	told := make(chan os.Signal, 1)
	go func() {
		for {
			if _, err := os.Stat(file); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		then()
		told <- syscall.SIGTERM
	}()
	return u.Watch([]string{"kamar", "serve"}, told)
}

func TestToldToStopBeforeTheNewVersionServesLeavesTheOneBefore(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ready")
	r, u := installed(t, ready(file))
	if code, next := watchUntil(t, u, file, func() {}); code != 0 || next {
		t.Fatalf("Watch = %d, %v; want it to end as told", code, next)
	}
	if got := r.exeSays(); got != oldSHA[:7] {
		t.Errorf("the next start runs kamar %q, want %s", got, oldSHA[:7])
	}
	if got := r.read("dist/kamar-darwin-arm64"); got != "darwin "+oldSHA[:7] {
		t.Errorf("dist/kamar-darwin-arm64 = %q", got)
	}
	if c, err := u.Check(context.Background()); c == nil || err != nil {
		t.Errorf("Check = %v, %v; want the version again, as it did not fail", c, err)
	}
}

func TestAKamarDeployedDuringTheFirstStartStays(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ready")
	r, u := installed(t, ready(file))
	if _, next := watchUntil(t, u, file, func() {
		os.Remove(r.exe)
		os.WriteFile(r.exe, script("deployed"), 0o755)
	}); next {
		t.Error("the watcher runs another kamar though it was told to stop")
	}
	if got := r.exeSays(); got != "deployed" {
		t.Errorf("the program says kamar %q", got)
	}
}

func TestOnlyTheFirstStartOfANewVersionIsWatched(t *testing.T) {
	r := newRig(t)
	if got := r.updater(oldSHA[:7]).Previous(); got != "" {
		t.Errorf("with no update, %q watches", got)
	}
	r.install()
	next := r.updater(newSHA[:7])
	if got := next.Previous(); got == "" {
		t.Error("nobody watches the first start")
	}
	if err := next.Started(); err != nil {
		t.Fatal(err)
	}
	if got := next.Previous(); got != "" {
		t.Errorf("once it started, %q watches", got)
	}
}

func TestWatchedOnlyByItsParent(t *testing.T) {
	for pid, want := range map[string]bool{fmt.Sprint(os.Getppid()): true, "1000000000": false, "": false} {
		t.Setenv(watchedBy, pid)
		if got := Watched()(); got != want {
			t.Errorf("%s=%q: watched %v, want %v", watchedBy, pid, got, want)
		}
		if _, ok := os.LookupEnv(watchedBy); ok {
			t.Errorf("the programs kamar runs get %s", watchedBy)
		}
	}
}

func TestAKamarToldToStopAfterItInstalledAnotherTakesItBack(t *testing.T) {
	r := newRig(t)
	r.newBuild(buildZip(t, newSHA[:7], nil))
	u := r.updater(oldSHA[:7])
	c, err := u.Check(context.Background())
	if err != nil || c == nil {
		t.Fatalf("Check = %v, %v", c, err)
	}
	u.TakeBack()
	if got := r.exeSays(); got != oldSHA[:7] {
		t.Fatalf("with nothing installed, the program says kamar %q", got)
	}
	if _, err := u.Update(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	u.TakeBack()
	if got := r.exeSays(); got != oldSHA[:7] {
		t.Errorf("the next start runs kamar %q, which nobody would watch; want %s", got, oldSHA[:7])
	}
	if got := r.read("dist/kamar-darwin-arm64"); got != "darwin "+oldSHA[:7] {
		t.Errorf("dist/kamar-darwin-arm64 = %q", got)
	}
	if again, err := u.Check(context.Background()); again == nil || err != nil {
		t.Errorf("Check = %v, %v; want the version again, as it did not fail", again, err)
	}
}

func TestTakingBackLeavesAKamarDeployedMeanwhile(t *testing.T) {
	r := newRig(t)
	r.newBuild(buildZip(t, newSHA[:7], nil))
	u := r.updater(oldSHA[:7])
	c, err := u.Check(context.Background())
	if err != nil || c == nil {
		t.Fatalf("Check = %v, %v", c, err)
	}
	if _, err := u.Update(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	// Beside the one installed and then in its place, so that it is another file for sure.
	if err := os.WriteFile(r.exe+".deploy", script("deployed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(r.exe+".deploy", r.exe); err != nil {
		t.Fatal(err)
	}
	u.TakeBack()
	if got := r.exeSays(); got != "deployed" {
		t.Errorf("the program says kamar %q", got)
	}
}

func TestAVersionThatServedIsNotTakenBack(t *testing.T) {
	r := newRig(t)
	r.install()
	next := r.updater(newSHA[:7])
	next.Started()
	next.Confirm(context.Background(), func(context.Context) error { return nil })
	next.TakeBack()
	if got := r.exeSays(); got != newSHA[:7] {
		t.Errorf("the program says kamar %q, want %s", got, newSHA[:7])
	}
}

// setAside is a kamar that installed another and closes to give way to it.
func setAside(t *testing.T) (*rig, *Updater) {
	t.Helper()
	r := newRig(t)
	r.newBuild(buildZip(t, newSHA[:7], nil))
	u := r.updater(oldSHA[:7])
	c, err := u.Check(context.Background())
	if err != nil || c == nil {
		t.Fatalf("Check = %v, %v", c, err)
	}
	if _, err := u.Update(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	u.SetAside()
	u.SetAside()
	if got := r.exeSays(); got != oldSHA[:7] {
		t.Fatalf("while nobody watches, the program in place is kamar %q, want %s", got, oldSHA[:7])
	}
	return r, u
}

func TestAKamarKilledBeforeItsWatcherTakesOverStartsAgainAsItWas(t *testing.T) {
	r, _ := setAside(t)
	again := r.updater(oldSHA[:7])
	if err := again.Started(); err != nil {
		t.Fatal(err)
	}
	if got := again.Status(); got.Trying != "" || got.Problem != "" {
		t.Errorf("status = %+v", got)
	}
	if got := r.read("dist/kamar-darwin-arm64"); got != "darwin "+oldSHA[:7] {
		t.Errorf("dist/kamar-darwin-arm64 = %q", got)
	}
	if _, err := os.Stat(r.exe + ".next"); !os.IsNotExist(err) {
		t.Errorf("the version set aside is still there: %v", err)
	}
	if c, err := again.Check(context.Background()); c == nil || err != nil {
		t.Errorf("Check = %v, %v; want the version again, as it did not fail", c, err)
	}
}

func TestTheWatcherPutsTheVersionSetAsideInPlace(t *testing.T) {
	r, _ := setAside(t)
	watcher := r.updater(oldSHA[:7])
	if watcher.Previous() == "" {
		t.Fatal("nobody watches the version set aside")
	}
	watcher.PutForward()
	if got := r.exeSays(); got != newSHA[:7] {
		t.Errorf("the program says kamar %q, want %s", got, newSHA[:7])
	}
	if got := watcher.Previous(); got != r.exe+".prev" {
		t.Errorf("its first start is watched by %q", got)
	}
}

func TestAVersionSetAsideIsTakenBack(t *testing.T) {
	r, u := setAside(t)
	u.TakeBack()
	if got := r.exeSays(); got != oldSHA[:7] {
		t.Errorf("the program says kamar %q, want %s", got, oldSHA[:7])
	}
	if got := r.read("dist/kamar-darwin-arm64"); got != "darwin "+oldSHA[:7] {
		t.Errorf("dist/kamar-darwin-arm64 = %q", got)
	}
	if got := u.Status().Trying; got != "" {
		t.Errorf("%s is still on trial", got)
	}
}

// A deploy by hand puts another program in place and then its own dist, whatever kamar is doing: neither may go back to
// what was there before it, and nothing of the version set aside stays.
func TestAKamarDeployedWhileTheNewOneIsSetAsideStays(t *testing.T) {
	for name, c := range map[string]struct {
		version string
		then    func(t *testing.T, r *rig, closing *Updater)
	}{
		"its watcher takes over": {"deployed", func(_ *testing.T, r *rig, _ *Updater) { r.updater(oldSHA[:7]).PutForward() }},
		"it is told to stop":     {"deployed", func(_ *testing.T, _ *rig, closing *Updater) { closing.TakeBack() }},
		"it starts": {"deployed", func(t *testing.T, r *rig, _ *Updater) {
			if err := r.updater("deployed").Started(); err != nil {
				t.Error(err)
			}
		}},
		"it starts, and is the version set aside": {newSHA[:7], func(t *testing.T, r *rig, _ *Updater) {
			if err := r.updater(newSHA[:7]).Started(); err != nil {
				t.Error(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r, closing := setAside(t)
			if err := os.WriteFile(r.exe+".deploy", script(c.version), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(r.exe+".deploy", r.exe); err != nil {
				t.Fatal(err)
			}
			deployed, err := os.Stat(r.exe)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(r.data, "dist", "kamar-darwin-arm64"), []byte("darwin deployed"), 0o755); err != nil {
				t.Fatal(err)
			}
			c.then(t, r, closing)
			if now, err := os.Stat(r.exe); err != nil || !os.SameFile(deployed, now) {
				t.Errorf("the program in place is kamar %q (%v), not the one deployed", r.exeSays(), err)
			}
			if got := r.read("dist/kamar-darwin-arm64"); got != "darwin deployed" {
				t.Errorf("the user's computers download %q", got)
			}
			if _, err := os.Stat(r.exe + ".next"); !os.IsNotExist(err) {
				t.Errorf("the version set aside is still there: %v", err)
			}
			if st, err := loadState(r.data); err != nil || st.Trying != nil || st.Problem != "" {
				t.Errorf("update.json: on trial %+v, problem %q, %v", st.Trying, st.Problem, err)
			}
			if said := r.saidAll(); strings.Contains(said, "back in place") {
				t.Errorf("it said the version before is back:\n%s", said)
			}
		})
	}
}
