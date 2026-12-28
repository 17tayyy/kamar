package frame

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

type window struct {
	states []State
	bounds Rect
}

// State gives the states one after another, and stays in the last.
func (w *window) State() State {
	s := w.states[0]
	if len(w.states) > 1 {
		w.states = w.states[1:]
	}
	return s
}
func (w *window) Bounds() Rect { return w.bounds }

func normal(r Rect) *window    { return &window{[]State{Normal}, r} }
func maximised(r Rect) *window { return &window{[]State{Maximised}, r} }

var (
	desk   = Screen{Work: Rect{0, 0, 1920, 1040}, Primary: true}
	beside = Screen{Work: Rect{1920, 0, 2560, 1400}}
	laptop = Screen{Work: Rect{0, 0, 1280, 680}, Primary: true}
)

func remembered(t *testing.T, windows ...*window) *Memory {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Kamar", "window.json")
	m := Remember(path)
	for _, w := range windows {
		m.Look(w)
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	return Remember(path)
}

func TestTheWindowOpensWhereItWasLeft(t *testing.T) {
	at := Rect{200, 100, 1000, 700}
	for _, c := range []struct {
		name      string
		left      []*window
		screens   []Screen
		want      Rect
		maximised bool
	}{
		{"the first time, in the middle", nil, []Screen{desk}, Rect{300, 90, 1320, 860}, false},
		{"the first time, on a small screen", nil, []Screen{laptop}, Rect{0, 0, 1280, 680}, false},
		{"where it was", []*window{normal(at)}, []Screen{desk}, at, false},
		{"on the other screen", []*window{normal(Rect{2100, 300, 1000, 700})}, []Screen{desk, beside}, Rect{2100, 300, 1000, 700}, false},
		{"across two screens", []*window{normal(Rect{1500, 100, 1000, 700})}, []Screen{desk, beside}, Rect{1500, 100, 1000, 700}, false},
		{"beside the edge, with the border Windows does not draw outside", []*window{normal(Rect{-8, 0, 976, 1048})}, []Screen{desk}, Rect{-8, 0, 976, 1048}, false},
		{"in the middle when its screen is gone", []*window{normal(Rect{2100, 300, 1000, 700})}, []Screen{desk}, Rect{460, 170, 1000, 700}, false},
		{"in the middle when its screen is gone, and only its border is in the other", []*window{normal(Rect{1912, 0, 1000, 700})}, []Screen{desk}, Rect{460, 170, 1000, 700}, false},
		{"in the middle when most of it is gone", []*window{normal(Rect{1700, 100, 1000, 700})}, []Screen{desk}, Rect{460, 170, 1000, 700}, false},
		{"inside when a piece of it is out", []*window{normal(Rect{1100, 500, 1000, 700})}, []Screen{desk}, Rect{928, 348, 1000, 700}, false},
		{"smaller on a smaller screen", []*window{normal(Rect{100, 50, 1800, 950})}, []Screen{laptop}, Rect{0, 0, 1280, 680}, false},
		{"never less than its least", []*window{normal(Rect{100, 50, 200, 160})}, []Screen{desk}, Rect{100, 50, MinWidth, MinHeight}, false},
		{"maximised, with its size of before", []*window{normal(at), maximised(Rect{-8, -8, 1936, 1056})}, []Screen{desk}, at, true},
		{"maximised where it was, though its size of before is of another screen", []*window{normal(at), maximised(Rect{1912, -8, 2576, 1416})}, []Screen{desk, beside}, Rect{2700, 350, 1000, 700}, true},
		{"maximised in the middle when its screen is gone", []*window{normal(Rect{2100, 300, 1000, 700}), maximised(Rect{1912, -8, 2576, 1416})}, []Screen{desk}, Rect{460, 170, 1000, 700}, true},
		{"no longer maximised", []*window{maximised(Rect{-8, -8, 1936, 1056}), normal(at)}, []Screen{desk}, at, false},
		{"as before it was minimised", []*window{normal(at), {[]State{Away}, Rect{-32000, -32000, 160, 28}}}, []Screen{desk}, at, false},
		{"as before it closed", []*window{normal(at), normal(Rect{})}, []Screen{desk}, at, false},
		{"as before a change halfway", []*window{normal(at), {[]State{Normal, Maximised}, Rect{-8, -8, 1936, 1056}}}, []Screen{desk}, at, false},
		{"without a screen to look at", []*window{normal(at)}, nil, at, false},
	} {
		got, maximised := remembered(t, c.left...).Opens(c.screens)
		if got != c.want || maximised != c.maximised {
			t.Errorf("%s: opens at %v, maximised %v, and not at %v, %v", c.name, got, maximised, c.want, c.maximised)
		}
	}
}

func TestAChangeIsSavedShortlyWithoutClosingTheWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Kamar", "window.json")
	m := Remember(path)
	m.after = 20 * time.Millisecond
	for x := range 5 {
		m.Look(normal(Rect{x, 10, 1000, 700}))
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("each change is saved at once")
	}
	want := Rect{4, 10, 1000, 700}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got, _ := Remember(path).Opens([]Screen{desk}); got == want {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the last change is not saved")
		}
		time.Sleep(5 * time.Millisecond)
	}
	m.Look(maximised(Rect{-8, -8, 1936, 1056}))
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	if got, is := Remember(path).Opens([]Screen{desk}); got != want || !is {
		t.Errorf("maximised later, it opens at %v, maximised %v", got, is)
	}
}

func TestAFileThatCannotBeReadIsAsNone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	if err := os.WriteFile(path, []byte(`{"bounds": {"x": 5, "width": 900, "height": 900}, "maximised": 3`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, is := Remember(path).Opens([]Screen{desk}); got != (Rect{300, 90, 1320, 860}) || is {
		t.Errorf("opens at %v, maximised %v", got, is)
	}
}

func TestTheBackgroundIsThatOfTheDesign(t *testing.T) {
	design, err := os.ReadFile("../../docs/app/DESIGN.md")
	if err != nil {
		t.Fatal(err)
	}
	said := regexp.MustCompile("(?m)^\\| `app-bg` \\| `([^`]+)` \\| `([^`]+)` \\|").FindSubmatch(design)
	if said == nil {
		t.Fatal("DESIGN.md has no app-bg")
	}
	for i, dark := range []bool{false, true} {
		r, g, b := Background(dark)
		got := fmt.Sprintf("#%02x%02x%02x", r, g, b)
		if want := string(said[i+1]); got != want && !(want == "#fff" && got == "#ffffff") {
			t.Errorf("dark %v: the window is %s and the page %s", dark, got, want)
		}
	}
}
