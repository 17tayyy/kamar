package api

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestWhatIsSlowToReadIsKeptAndReadAgainInTheBackground(t *testing.T) {
	k := setup(t)
	var reads atomic.Int32
	value := "one"
	read := func(context.Context) ([]byte, error) {
		reads.Add(1)
		return []byte(value), nil
	}
	ctx := context.Background()
	if got, err := k.s.keep(ctx, "issues:x", time.Minute, read); err != nil || string(got) != "one" || reads.Load() != 1 {
		t.Fatalf("the first time = %q, %v after %d reads", got, err, reads.Load())
	}
	if got, _ := k.s.keep(ctx, "issues:x", time.Minute, read); string(got) != "one" || reads.Load() != 1 {
		t.Fatalf("a fresh one was read again: %q after %d reads", got, reads.Load())
	}
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	value = "two"
	k.s.stale("issues:x")
	if got, _ := k.s.keep(ctx, "issues:x", time.Minute, read); string(got) != "one" {
		t.Errorf("a stale one is not answered at once: %q", got)
	}
	select {
	case e := <-events:
		if e.Type != "changed" {
			t.Errorf("event = %+v", e)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the apps are not told it changed")
	}
	if got, _ := k.s.keep(ctx, "issues:x", time.Minute, read); string(got) != "two" {
		t.Errorf("after reading it again = %q", got)
	}
	k.s.stale("issues:x")
	read = func(context.Context) ([]byte, error) { return nil, errors.New("linear is down") }
	k.s.keep(ctx, "issues:x", time.Minute, read)
	waitFor(t, "the failed read", func() bool { c, _, _ := k.s.Store.Cached("issues:x"); return c.Error != "" })
	if got, err := k.s.keep(ctx, "issues:x", time.Minute, read); err != nil || string(got) != "two" {
		t.Errorf("a failure loses what was read: %q, %v", got, err)
	}
	k.s.Store.ForgetCached("issues")
	if _, ok, _ := k.s.Store.Cached("issues:x"); ok {
		t.Error("forgetting the issues kept them")
	}
}

func TestWhoWaitsForWhatWasNeverReadTriesAgainEachTime(t *testing.T) {
	k := setup(t)
	reads := 0
	read := func(context.Context) ([]byte, error) {
		if reads++; reads < 3 {
			return nil, errors.New("linear is down")
		}
		return []byte("one"), nil
	}
	for range 2 {
		if got, err := k.s.keep(context.Background(), "issues:x", time.Minute, read); err == nil || err.Error() != "linear is down" {
			t.Errorf("while it fails = %q, %v", got, err)
		}
	}
	if got, err := k.s.keep(context.Background(), "issues:x", time.Minute, read); err != nil || string(got) != "one" {
		t.Errorf("once it answers = %q, %v", got, err)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("waited in vain for %s", what)
}
