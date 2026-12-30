// Package frame is where the app's window opens, as the user left it, and what is behind its page: apart from Wails, so
// that it can be tested anywhere.
package frame

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	width, height = 1320, 860
	// MinWidth and MinHeight are the least the window measures.
	MinWidth, MinHeight = 380, 520
	// border is what Windows counts as the window's and draws nothing in, at its sides and its foot: one put beside the
	// edge of the screen has it outside.
	border = 8
	// saveAfter is how long a change waits to be saved, with those that come meanwhile.
	saveAfter = 500 * time.Millisecond
)

// Background is app-bg of docs/app/DESIGN.md, which the window has until its page is drawn.
func Background(dark bool) (r, g, b uint8) {
	if dark {
		return 0x18, 0x18, 0x1a
	}
	return 0xfc, 0xfc, 0xfd
}

// Rect is a place on the screens.
type Rect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

func (r Rect) area() int { return max(r.Width, 0) * max(r.Height, 0) }

// common is how much of r is in o.
func (r Rect) common(o Rect) int {
	x, y := max(r.X, o.X), max(r.Y, o.Y)
	return Rect{Width: min(r.X+r.Width, o.X+o.Width) - x, Height: min(r.Y+r.Height, o.Y+o.Height) - y}.area()
}

// drawn is what is seen of a window at r.
func (r Rect) drawn() Rect {
	return Rect{X: r.X + border, Y: r.Y, Width: r.Width - 2*border, Height: r.Height - border}
}

// Screen is what a screen leaves for windows.
type Screen struct {
	Work    Rect
	Primary bool
}

// State is how the window is.
type State int

const (
	Normal State = iota
	Maximised
	// Away is minimised or on the whole screen, which is not remembered.
	Away
)

// Window is the app's window.
type Window interface {
	State() State
	Bounds() Rect
}

// place is how the user left the window: its bounds when it is not maximised and, when it is, where that was.
type place struct {
	Bounds    Rect `json:"bounds"`
	Maximised bool `json:"maximised,omitempty"`
	On        Rect `json:"on,omitzero"`
}

// Memory remembers the window in a file.
type Memory struct {
	path  string
	after time.Duration

	looking sync.Mutex
	mu      sync.Mutex
	last    place
	saved   place
	timer   *time.Timer
}

// Remember is the memory kept in the file at path, empty when there is none that can be read.
func Remember(path string) *Memory {
	m := &Memory{path: path, after: saveAfter}
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &m.saved) != nil {
		m.saved = place{}
	}
	m.last = m.saved
	return m
}

// Look takes how w is now, after it changed, and saves it shortly.
func (m *Memory) Look(w Window) {
	m.looking.Lock()
	defer m.looking.Unlock()
	state, bounds := w.State(), w.Bounds()
	// One that changed while it was looked at changes once more, and is looked at again; one that closed measures nothing.
	if state == Away || state != w.State() || bounds.area() == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if state == Maximised {
		m.last.Maximised, m.last.On = true, bounds
	} else {
		m.last = place{Bounds: bounds}
	}
	if m.last != m.saved && m.timer == nil {
		m.timer = time.AfterFunc(m.after, func() { _ = m.Save() })
	}
}

// Save writes what changed and is not saved yet.
func (m *Memory) Save() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	if m.last == m.saved {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m.last, "", "  ")
	if err != nil {
		return err
	}
	// Written beside it first: one the app leaves halfway would lose what there was.
	if err := os.WriteFile(m.path+".new", data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(m.path+".new", m.path); err != nil {
		return err
	}
	m.saved = m.last
	return nil
}

// Opens is where the window opens on screens, not maximised, and whether it is to be maximised then. What it gives is
// always within them.
func (m *Memory) Opens(screens []Screen) (Rect, bool) {
	m.mu.Lock()
	last := m.last
	m.mu.Unlock()
	r, first := last.Bounds, last.Bounds.area() == 0
	if first {
		r = Rect{Width: width, Height: height}
	}
	r.Width, r.Height = max(r.Width, MinWidth), max(r.Height, MinHeight)
	if len(screens) == 0 {
		return r, last.Maximised
	}
	if last.Maximised {
		on, there := best(last.On, screens)
		if at, _ := best(r, screens); !there || at != on {
			return centred(r, on.Work), true
		}
	}
	if first {
		on, _ := best(Rect{}, screens)
		return centred(r, on.Work), last.Maximised
	}
	return within(r, screens), last.Maximised
}

// best is the screen with most of r, or the primary one, and false, when none has any of it.
func best(r Rect, screens []Screen) (Screen, bool) {
	most, on := 0, screens[0]
	for _, s := range screens {
		if c := r.drawn().common(s.Work); c > most {
			most, on = c, s
		} else if most == 0 && s.Primary {
			on = s
		}
	}
	return on, most > 0
}

// within is r where it is seen whole: as it is, moved inside the screen that has most of it or, when less than half of it
// is there, in the middle of that one.
func within(r Rect, screens []Screen) Rect {
	seen := 0
	for _, s := range screens {
		seen += r.drawn().common(s.Work)
	}
	if seen == r.drawn().area() {
		return r
	}
	on, _ := best(r, screens)
	if 2*r.drawn().common(on.Work) < r.drawn().area() {
		return centred(r, on.Work)
	}
	w := on.Work
	r = sized(r, w)
	r.X = min(max(r.X, w.X-border), w.X+w.Width+border-r.Width)
	r.Y = min(max(r.Y, w.Y), w.Y+w.Height+border-r.Height)
	return r
}

func centred(r, work Rect) Rect {
	r = sized(r, work)
	r.X, r.Y = work.X+(work.Width-r.Width)/2, work.Y+(work.Height-r.Height)/2
	return r
}

// sized is r no larger than work.
func sized(r, work Rect) Rect {
	r.Width, r.Height = min(r.Width, work.Width), min(r.Height, work.Height)
	return r
}
