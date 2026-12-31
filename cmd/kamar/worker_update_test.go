//go:build unix

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/remote"
)

func kamarServer(t *testing.T, version string, body []byte) remote.Client {
	sum := sha256.Sum256(body)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Kamar-Sha256", hex.EncodeToString(sum[:]))
		w.Header().Set("X-Kamar-Version", version)
		half := len(body) / 2
		w.Write(body[:half])
		w.(http.Flusher).Flush()
		time.Sleep(100 * time.Millisecond)
		w.Write(body[half:])
	}))
	t.Cleanup(srv.Close)
	return remote.Client{Server: srv.URL, Token: "t"}
}

func TestTwoUpdatesAtOnceLeaveTheNewKamar(t *testing.T) {
	body := make([]byte, 1<<20)
	for i := range body {
		body[i] = byte(i)
	}
	c := kamarServer(t, "v2", body)
	dir := t.TempDir()
	exe := filepath.Join(dir, "kamar")
	exetest.Write(t, exe, "old")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = replaceFile(context.Background(), c, exe, "v2")
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	got, _ := os.ReadFile(exe)
	info, _ := os.Stat(exe)
	if string(got) != string(body) || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("kamar is %d bytes of %d, mode %v", len(got), len(body), info.Mode())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".kamar-*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestTheWorkerWaitsForAnotherUpdate(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	unlock, ok := updateLock()
	if !ok {
		t.Fatal("could not take the lock")
	}
	disk := "v1"
	var mu sync.Mutex
	go func() {
		time.Sleep(200 * time.Millisecond)
		mu.Lock()
		disk = "v2"
		mu.Unlock()
		unlock()
	}()
	var replaced, ran bool
	u := selfUpdater{
		exe: "kamar",
		lock: func(ctx context.Context) (func(), error) {
			return waitUpdateLock(ctx, 5*time.Second, 20*time.Millisecond)
		},
		version: func(context.Context, string) string {
			mu.Lock()
			defer mu.Unlock()
			return disk
		},
		replace: func(context.Context) error { replaced = true; return nil },
		exec:    func() error { ran = true; return nil },
	}
	if err := u.update(context.Background(), "v2"); err != nil {
		t.Fatal(err)
	}
	if replaced || !ran {
		t.Errorf("downloaded %v, ran the new kamar %v", replaced, ran)
	}
	if again, ok := updateLock(); !ok {
		t.Error("the worker kept the lock")
	} else {
		again()
	}
}

func TestTheWorkerGivesUpWaitingAndTriesLater(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	unlock, _ := updateLock()
	defer unlock()
	u := selfUpdater{
		exe: "kamar",
		lock: func(ctx context.Context) (func(), error) {
			return waitUpdateLock(ctx, 100*time.Millisecond, 20*time.Millisecond)
		},
		version: func(context.Context, string) string { return "v1" },
		replace: func(context.Context) error { t.Error("downloaded while another update ran"); return nil },
		exec:    func() error { t.Error("ran kamar"); return nil },
	}
	if err := u.update(context.Background(), "v2"); err == nil {
		t.Error("no error")
	}
}

func TestTheWorkerRunsTheKamarOnDiskWhenItIsTheServersVersion(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	exe := filepath.Join(t.TempDir(), "kamar")
	exetest.Write(t, exe, "#!/bin/sh\necho kamar v2\n")
	if v := versionOf(context.Background(), exe); v != "v2" {
		t.Fatalf("the kamar on disk is %q", v)
	}
	var ran bool
	u := selfUpdater{
		exe:     exe,
		lock:    func(context.Context) (func(), error) { return nil, errors.New("took the lock") },
		version: versionOf,
		replace: func(context.Context) error { t.Error("downloaded"); return nil },
		exec:    func() error { ran = true; return nil },
	}
	if err := u.update(context.Background(), "v2"); err != nil || !ran {
		t.Errorf("ran %v: %v", ran, err)
	}
}

func TestTheWorkerDownloadsWhenTheKamarOnDiskIsOld(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	var replaced, ran bool
	u := selfUpdater{
		exe: "kamar",
		lock: func(ctx context.Context) (func(), error) {
			return waitUpdateLock(ctx, time.Second, 20*time.Millisecond)
		},
		version: func(context.Context, string) string { return "v1" },
		replace: func(context.Context) error { replaced = true; return nil },
		exec:    func() error { ran = true; return nil },
	}
	if err := u.update(context.Background(), "v2"); err != nil || !replaced || !ran {
		t.Errorf("downloaded %v, ran %v: %v", replaced, ran, err)
	}
}

func TestTheWorkerStopsRemoteControlOnlyToRunTheNewKamar(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	unlock, _ := updateLock()
	var mu sync.Mutex
	var events []string
	note := func(e string) {
		mu.Lock()
		events = append(events, e)
		mu.Unlock()
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		note("unlocked")
		unlock()
	}()
	fail := errors.New("text file busy")
	u := selfUpdater{
		exe: "kamar",
		lock: func(ctx context.Context) (func(), error) {
			return waitUpdateLock(ctx, 5*time.Second, 10*time.Millisecond)
		},
		version: func(context.Context, string) string { return "v1" },
		replace: func(context.Context) error { note("downloaded"); return nil },
		exec:    func() error { note("ran"); return fail },
		pause:   func() { note("paused") },
		resume:  func() { note("resumed") },
	}
	if err := u.update(context.Background(), "v2"); err != fail {
		t.Errorf("the update said %v", err)
	}
	if want := "unlocked downloaded paused ran resumed"; strings.Join(events, " ") != want {
		t.Errorf("the update did %v, not %s", events, want)
	}

	events = nil
	u.replace = func(context.Context) error { return errors.New("disk full") }
	err := u.update(context.Background(), "v2")
	if err == nil || len(events) != 0 {
		t.Errorf("a failed download did %v: %v", events, err)
	}
}

func TestTheDeadlinesOfAnUpdateKeepTheirOrder(t *testing.T) {
	if updateLimit >= lockWait {
		t.Errorf("the worker waits %s for another update, which may take %s", lockWait, updateLimit)
	}
	if lockWait >= lockStale {
		t.Errorf("a lock counts as left behind after %s, while the worker still waits up to %s for it", lockStale, lockWait)
	}

	t.Setenv("TMPDIR", t.TempDir())
	unlock, ok := updateLock()
	if !ok {
		t.Fatal("the lock is taken from the start")
	}
	defer unlock()
	path := filepath.Join(os.TempDir(), fmt.Sprintf("kamar-update-%d.lock", os.Getuid()))
	for _, at := range []struct {
		age   time.Duration
		taken bool
	}{{updateLimit, true}, {lockWait, true}, {lockStale + time.Minute, false}} {
		then := time.Now().Add(-at.age)
		if err := os.Chtimes(path, then, then); err != nil {
			t.Fatal(err)
		}
		if _, ok := updateLock(); ok == at.taken {
			t.Errorf("a lock %s old: another update takes it: %v, want %v", at.age, ok, !at.taken)
		}
	}
}
