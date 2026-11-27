// Package busy counts what kamar serve is doing itself, by kind, such as a merge or a summary: what stopping it
// would cut.
package busy

import (
	"maps"
	"sync"
)

// What kamar serve does itself besides its tasks and conversations.
const (
	Merge   = "merge"
	Publish = "publish"
	Summary = "summary"
	Notes   = "notes"
	Revert  = "revert"
)

// Work is what kamar serve is doing now. The zero Work is ready, and a nil one counts nothing.
type Work struct {
	mu sync.Mutex
	n  map[string]int
}

// Start counts one more of kind until the done it returns is called.
func (w *Work) Start(kind string) (done func()) {
	if w == nil {
		return func() {}
	}
	w.mu.Lock()
	if w.n == nil {
		w.n = map[string]int{}
	}
	w.n[kind]++
	w.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.n[kind]--; w.n[kind] <= 0 {
				delete(w.n, kind)
			}
		})
	}
}

// Now is how many of each kind run now.
func (w *Work) Now() map[string]int {
	if w == nil {
		return map[string]int{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return maps.Clone(w.n)
}
