package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/disk"
)

const (
	// cleanEvery is how often at most kamar cleans Go's build cache, and unusedFor how long what it removes was unused.
	cleanEvery = time.Hour
	unusedFor  = 24 * time.Hour
)

// diskRoom watches the room left on the disk of kamar's data folder, and with little left cleans Go's build cache on it.
type diskRoom struct {
	data string
	say  func(string)
	// changed, when set, hears that what shown says changed.
	changed func()
	// every is how often keep looks, 15 seconds when zero.
	every time.Duration
	// These are the disk, the build cache's folder and the clock, unless a test says otherwise.
	look  func(dir string) (disk.Space, error)
	same  func(a, b string) (bool, error)
	cache func() string
	clock func() time.Time

	mu       sync.Mutex
	last     *disk.Space
	cleaned  time.Time
	cleaning atomic.Bool
	cleans   sync.WaitGroup
}

// now is the disk as it is, or nil when kamar cannot tell.
func (r *diskRoom) now() *disk.Space {
	look := r.look
	if look == nil {
		look = disk.Of
	}
	s, err := look(r.data)
	if err != nil || !s.Valid() {
		return nil
	}
	return &s
}

// shown is the disk as the apps show it, which follows only the changes they show.
func (r *diskRoom) shown() *disk.Space {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

func (r *diskRoom) time() time.Time {
	if r.clock != nil {
		return r.clock()
	}
	return time.Now()
}

// keep looks at the disk until ctx ends. A cleaning goes on apart, so that it holds up nothing.
func (r *diskRoom) keep(ctx context.Context) {
	every := r.every
	if every <= 0 {
		every = 15 * time.Second
	}
	defer r.cleans.Wait()
	for {
		r.check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

func (r *diskRoom) check(ctx context.Context) {
	now := r.now()
	r.mu.Lock()
	differs := (now == nil) != (r.last == nil) || now != nil && disk.Differs(*r.last, *now)
	if differs {
		r.last = now
	}
	r.mu.Unlock()
	if differs && r.changed != nil {
		r.changed()
	}
	if now == nil || !now.Low() || r.cleaning.Load() || !r.due() {
		return
	}
	r.cleaning.Store(true)
	r.cleans.Go(func() {
		defer r.cleaning.Store(false)
		r.say(fmt.Sprintf("little room left on this computer's disk, %s of %s: %s", amount(now.Free), amount(now.Total), r.clean(ctx)))
	})
}

// due says whether kamar may clean again, and keeps that it does now, in its data folder too, for a restart to clean no
// sooner.
func (r *diskRoom) due() bool {
	now, stamp := r.time(), filepath.Join(r.data, "go-cache-cleaned")
	last := r.cleaned
	if data, err := os.ReadFile(stamp); err == nil {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data))); err == nil && t.After(last) {
			last = t
		}
	}
	if since := now.Sub(last); since >= 0 && since < cleanEvery {
		return false
	}
	r.cleaned = now
	// A full disk may not take it: r.cleaned holds until kamar restarts.
	_ = os.WriteFile(stamp, []byte(now.UTC().Format(time.RFC3339)+"\n"), 0o600)
	return true
}

// clean removes from Go's build cache what was long unused, and returns what it did, or why it did nothing.
func (r *diskRoom) clean(ctx context.Context) string {
	dir, same := "", r.same
	if r.cache != nil {
		dir = r.cache()
	} else {
		dir = agent.GoEnv(r.data, "GOCACHE")
	}
	if same == nil {
		same = disk.Same
	}
	if dir == "" || dir == "off" {
		return "Go has no build cache here to clean"
	}
	if on, err := same(r.data, dir); errors.Is(err, os.ErrNotExist) {
		return "Go has no build cache here to clean"
	} else if err != nil {
		return "Go's build cache stays as it is: " + err.Error()
	} else if !on {
		return "Go's build cache, " + dir + ", is on another disk and stays as it is"
	}
	did, err := disk.CleanGoCache(ctx, dir, r.time().Add(-unusedFor))
	if errors.Is(err, disk.ErrNotGoCache) {
		return dir + " is not a build cache of Go, or is a link, and stays as it is"
	}
	said := fmt.Sprintf("freed %s of Go's build cache, %s, unused for over a day", amount(did.Bytes), pieces(did.Pieces))
	if did.Pieces == 0 {
		said = "nothing in Go's build cache was unused for over a day"
	}
	if did.Failed > 0 {
		said += fmt.Sprintf("; %s could not be removed: %v", pieces(did.Failed), did.Err)
	}
	if err != nil {
		said += "; it stopped before the end: " + err.Error()
	}
	return said
}

func pieces(n int) string { return fmt.Sprintf("%d %s", n, plural(n, "piece", "pieces")) }

func amount(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
	}
	return fmt.Sprintf("%.1f KB", float64(bytes)/(1<<10))
}
