package note

import (
	"strings"
	"testing"
)

func TestStateIsHowWorkStandsWithoutSources(t *testing.T) {
	for _, c := range []struct {
		description, body string
		sources           []string
		want              string
	}{
		{"La migración de pagos está en marcha", "", nil, "en marcha"},
		{"Billing export", "The new export is not deployed yet.", nil, "not deployed"},
		{"Release", "Next steps: tag it and announce it.", nil, "next steps"},
		{"Cambio de proveedor", "El 2026-12-01 haremos el cambio de proveedor.", nil, "a plan with a date (haremos … 2026-12-01)"},
		{"Rollout", "Scheduled for 2027-01-15.", nil, "a plan with a date (scheduled … 2027-01-15)"},
		{"La migración de pagos está en marcha", "", []string{"linear:PAY-12"}, ""},
		{"Los ids se generan en el cliente", "Desde el 2026-11-20 el servidor no genera ids: el cliente los manda.", nil, ""},
		{"Markets", "Marchando hacia el sur, the markets run fine.", nil, ""},
		{"Example", "Write it as `in progress` in the config.", nil, ""},
	} {
		n := &Note{Description: c.description, Body: c.body, Sources: c.sources}
		if got := State(n); got != c.want {
			t.Errorf("State(%q, %q) = %q, want %q", c.description, strings.TrimSpace(c.body), got, c.want)
		}
	}
}

func TestPitfallsDecisionsAndReferencesAreCited(t *testing.T) {
	for k, want := range map[Kind]bool{Pitfall: true, Decision: true, Reference: true, Preference: false, Project: false, Person: false, Client: false} {
		if Cited(k) != want {
			t.Errorf("Cited(%s) = %v", k, !want)
		}
	}
}
