package repo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// kamar may be told to stop at any moment, also while git writes the configuration of the clone.
func TestACloneIsStillOfUseAfterStoppingAsItIsMadeReady(t *testing.T) {
	src := source(t)
	c, err := Sync(t.Context(), src, filepath.Join(t.TempDir(), "api"), "")
	if err != nil {
		t.Fatal(err)
	}
	run(t, c.Dir, "git", "config", "--unset", "remote.origin.pushurl")
	// Git takes long enough to write a configuration this large for the stop to find it halfway.
	config, err := os.OpenFile(filepath.Join(c.Dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.WriteString(strings.Repeat("# "+strings.Repeat("x", 97)+"\n", 200_000)); err != nil {
		t.Fatal(err)
	}
	if err := config.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	synced := make(chan struct{})
	go func() {
		defer close(synced)
		_, _ = Sync(ctx, src, c.Dir, "")
	}()
	appears(t, filepath.Join(c.Dir, ".git", "config.lock"))
	stop()
	<-synced
	if _, err := Sync(t.Context(), src, c.Dir, ""); err != nil {
		t.Errorf("after stopping: %v", err)
	}
	if got := run(t, c.Dir, "git", "remote", "get-url", "--push", "origin"); got != noPush {
		t.Errorf("the clone pushes to %q", got)
	}
}

func TestAWorktreeIsStillOfUseAfterStoppingAsItsChangesAreCommitted(t *testing.T) {
	src := source(t)
	if err := os.WriteFile(filepath.Join(src, ".gitattributes"), []byte("*.txt filter=slow\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, src, "git", "add", ".")
	run(t, src, "git", "commit", "--quiet", "-m", "filter")
	c, err := Sync(t.Context(), src, filepath.Join(t.TempDir(), "api"), "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := c.AddWorktree(t.Context(), filepath.Join(t.TempDir(), "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Dir, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	started := filepath.Join(t.TempDir(), "started")
	run(t, c.Dir, "git", "config", "filter.slow.clean", "touch '"+started+"'; sleep 30; cat")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ada := Identity{Name: "Ada", Email: "ada@example.com"}
	committed := make(chan error, 1)
	go func() { committed <- w.CommitAll(ctx, ada, "new") }()
	appears(t, started)
	stop()
	if err := <-committed; err == nil {
		t.Fatal("the changes were committed though git was stopped")
	}
	run(t, c.Dir, "git", "config", "filter.slow.clean", "cat")
	if err := w.CommitAll(t.Context(), ada, "new"); err != nil {
		t.Errorf("after stopping: %v", err)
	}
}

// appears waits until there is a file at path.
func appears(t *testing.T, path string) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("waited in vain for %s", path)
		}
	}
}

// The git of an agent, in a worktree of the clone, writes in the same configuration.
func TestACloneIsBroughtUpToDateWhileAnotherGitWritesItsConfiguration(t *testing.T) {
	src := source(t)
	c, err := Sync(t.Context(), src, filepath.Join(t.TempDir(), "api"), "")
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(c.Dir, ".git", "config.lock")
	if err := os.WriteFile(lock, []byte("half of it"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, src, "git", "commit", "--quiet", "--allow-empty", "-m", "more")
	if _, err := Sync(t.Context(), src, c.Dir, ""); err != nil {
		t.Error(err)
	}
	if got, want := run(t, c.Dir, "git", "rev-parse", "origin/main"), run(t, src, "git", "rev-parse", "main"); got != want {
		t.Errorf("the clone has %s, not %s", got, want)
	}
	if left, err := os.ReadFile(lock); err != nil || string(left) != "half of it" {
		t.Errorf("the lock of the other git: %q, %v", left, err)
	}
}

// Such as the filters and hooks of the user's own git, which may start a daemon.
func TestAWorktreeIsMadeThoughGitLeavesSomethingRunning(t *testing.T) {
	src := source(t)
	if err := os.WriteFile(filepath.Join(src, ".gitattributes"), []byte("README.md filter=daemon\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, src, "git", "add", ".")
	run(t, src, "git", "commit", "--quiet", "-m", "filter")
	c, err := Sync(t.Context(), src, filepath.Join(t.TempDir(), "api"), "")
	if err != nil {
		t.Fatal(err)
	}
	pid := filepath.Join(t.TempDir(), "pid")
	run(t, c.Dir, "git", "config", "filter.daemon.smudge", "sleep 60 > /dev/null & echo $! > '"+pid+"'; cat")
	w, err := c.AddWorktree(t.Context(), filepath.Join(t.TempDir(), "t1"), "kamar/t1", "main")
	left, readErr := os.ReadFile(pid)
	if readErr != nil {
		t.Fatal(readErr)
	}
	defer run(t, c.Dir, "kill", strings.TrimSpace(string(left)))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(w.Dir, "README.md")); err != nil || string(got) != "hello\n" {
		t.Errorf("README.md: %q, %v", got, err)
	}
}
