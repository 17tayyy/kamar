package store

import "testing"

func TestAPauseSaysWhy(t *testing.T) {
	s, _ := open(t)
	if err := s.PauseFor(true, "kamar is updating itself to abc1234"); err != nil {
		t.Fatal(err)
	}
	paused, _, _ := s.Paused()
	why, _ := s.PausedWhy()
	if !paused || why != "kamar is updating itself to abc1234" {
		t.Errorf("paused %v, why %q", paused, why)
	}
	if err := s.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	if why, _ := s.PausedWhy(); why != "" {
		t.Errorf("a pause of the user's keeps the reason of another: %q", why)
	}
	s.PauseFor(true, "x")
	if err := s.SetPaused(false); err != nil {
		t.Fatal(err)
	}
	paused, _, _ = s.Paused()
	if why, _ := s.PausedWhy(); paused || why != "" {
		t.Errorf("resumed: paused %v, why %q", paused, why)
	}
}
