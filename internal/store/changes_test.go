package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
)

// Two changes at once are kept both, also when each comes from a process of its own, as the server and the terminal.
func TestTwoChangesAtOnceAreBothKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	var stores []*Store
	for range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		stores = append(stores, s)
	}
	sc, err := stores[0].AddSchedule(Schedule{Name: "Review", Source: "/a", Text: "Look", When: config.When{Kind: config.WhenEvery, Every: "1d"}})
	if err != nil {
		t.Fatal(err)
	}
	g, err := stores[0].AddGuard(Guard{Name: "Red main", Kind: GuardCI, Start: Ask, Cap: 1})
	if err != nil {
		t.Fatal(err)
	}
	const each = 10
	failed := make(chan error, 4*each)
	var all sync.WaitGroup
	for i := range each {
		word := fmt.Sprintf(" %d.", i)
		for _, change := range []func() error{
			func() error {
				_, err := stores[0].ChangeSchedule(sc.ID, func(sc *Schedule) error { sc.Name += word; return nil })
				return err
			},
			func() error {
				_, err := stores[1].ChangeSchedule(sc.ID, func(sc *Schedule) error { sc.Text += word; return nil })
				return err
			},
			func() error {
				_, err := stores[0].ChangeGuard(g.ID, func(g *Guard) error { g.Name += word; return nil })
				return err
			},
			func() error {
				_, err := stores[1].ChangeGuard(g.ID, func(g *Guard) error { g.Cap++; return nil })
				return err
			},
		} {
			all.Go(func() { failed <- change() })
		}
	}
	all.Wait()
	close(failed)
	for err := range failed {
		if err != nil {
			t.Error(err)
		}
	}
	sc, _ = stores[0].GetSchedule(sc.ID)
	g, _ = stores[0].GetGuard(g.ID)
	if n := strings.Count(sc.Name, "."); n != each {
		t.Errorf("%d of %d changes of the name were kept: %q", n, each, sc.Name)
	}
	if n := strings.Count(sc.Text, "."); n != each {
		t.Errorf("%d of %d changes of the text were kept: %q", n, each, sc.Text)
	}
	if n := strings.Count(g.Name, "."); n != each || g.Cap != 1+each {
		t.Errorf("the guard is %q, with %d a day", g.Name, g.Cap)
	}
}

func TestAChangeThatIsNotTakenLeavesItAsItWas(t *testing.T) {
	s, _ := open(t)
	sc, err := s.AddSchedule(Schedule{Name: "Review", Source: "/a", Text: "Look", When: config.When{Kind: config.WhenEvery, Every: "1d"}})
	if err != nil {
		t.Fatal(err)
	}
	for want, change := range map[string]func(*Schedule) error{
		"a name":    func(sc *Schedule) error { sc.Name = " "; return nil },
		"6h or 2d":  func(sc *Schedule) error { sc.When.Every = "5m"; return nil },
		"no longer": func(sc *Schedule) error { sc.Name = "Other"; return errors.New("no longer") },
	} {
		if _, err := s.ChangeSchedule(sc.ID, change); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, not %q", err, want)
		}
	}
	if now, _ := s.GetSchedule(sc.ID); now.Name != "Review" || now.When.Every != "1d" {
		t.Errorf("it is %+v", now)
	}
	if _, err := s.ChangeSchedule("nobody", func(*Schedule) error { return nil }); !errors.Is(err, ErrNoSchedule) {
		t.Errorf("one that is not there: %v", err)
	}
	if _, err := s.ChangeGuard("nobody", func(*Guard) error { return nil }); !errors.Is(err, ErrNoGuard) {
		t.Errorf("a guard that is not there: %v", err)
	}
}
