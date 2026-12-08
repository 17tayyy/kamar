package store

import "testing"

func TestOnlyAutoAndManualStartAlone(t *testing.T) {
	for _, c := range []struct {
		start          Start
		manual, starts bool
	}{
		{Auto, false, true}, {Auto, true, true},
		{Manual, false, false}, {Manual, true, true}, {"", true, true},
		{Ask, false, false}, {Ask, true, false},
		{"unknown", true, false},
	} {
		if got := c.start.Alone(c.manual); got != c.starts {
			t.Errorf("%q with manual %v starts alone %v, want %v", c.start, c.manual, got, c.starts)
		}
	}
}
