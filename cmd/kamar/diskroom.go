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
	"github.com/17tayyy/kamar/internal/store"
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
	// took, when set, takes each measure, nil when kamar cannot tell, and says whether the disk has no room for new work.
	took func(now *disk.Space) (none bool)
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
	unkept   bool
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
	s.Cleaning = s.Low() && (r.cleaning.Load() || r.due())
	return &s
}

// none says whether the disk has no room for new work, by what it measures as it is asked.
func (r *diskRoom) none() bool {
	if now := r.now(); r.took != nil {
		return r.took(now)
	} else {
		return now != nil && now.None()
	}
}

// judge has st say, of each measure of the disk of kamar's server, whether it has no room for new work.
func (r *diskRoom) judge(st *store.Store) {
	r.took = func(now *disk.Space) bool {
		none, changed, err := st.SetRoom(store.ServerMachine, now)
		r.saying(err)
		if changed && r.changed != nil {
			r.changed()
		}
		return none
	}
}

// saying says once why what is measured cannot be kept, until it can.
func (r *diskRoom) saying(err error) {
	r.mu.Lock()
	first := err != nil && !r.unkept
	r.unkept = err != nil
	r.mu.Unlock()
	if first {
		r.say(err.Error())
	}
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
	if r.took != nil {
		r.took(now)
	}
	r.mu.Lock()
	differs := (now == nil) != (r.last == nil) || now != nil && disk.Differs(*r.last, *now)
	if differs {
		r.last = now
	}
	r.mu.Unlock()
	if differs && r.changed != nil {
		r.changed()
	}
	if now == nil || !now.Low() || !r.due() || !r.cleaning.CompareAndSwap(false, true) {
		return
	}
	r.stamp()
	r.cleans.Go(func() {
		defer r.cleaning.Store(false)
		r.say(fmt.Sprintf("little room left on this computer's disk, %s of %s: %s", amount(now.Free), amount(now.Total), r.clean(ctx)))
	})
}

func (r *diskRoom) stampFile() string { return filepath.Join(r.data, "go-cache-cleaned") }

// due says whether kamar may clean again.
func (r *diskRoom) due() bool {
	r.mu.Lock()
	now, last := r.time(), r.cleaned
	r.mu.Unlock()
	if data, err := os.ReadFile(r.stampFile()); err == nil {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data))); err == nil && t.After(last) {
			last = t
		}
	}
	since := now.Sub(last)
	return since < 0 || since >= cleanEvery
}

// stamp keeps that kamar cleans now, in its data folder too, for a restart to clean no sooner.
func (r *diskRoom) stamp() {
	now := r.time()
	r.mu.Lock()
	r.cleaned = now
	r.mu.Unlock()
	// A full disk may not take it: r.cleaned holds until kamar restarts.
	_ = os.WriteFile(r.stampFile(), []byte(now.UTC().Format(time.RFC3339)+"\n"), 0o600)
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
