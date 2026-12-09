package factory

import (
	"slices"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
)

// A check did not fit only when all that failed in it, setup or gates, the kernel killed for memory: one gate that
// failed otherwise says the pull request fails.
func TestACheckDidNotFitOnlyWhenAllThatFailedRanOutOfMemory(t *testing.T) {
	ok := gates.Outcome{Gate: gates.Gate{Name: "lint"}, OK: true}
	oom := gates.Outcome{Gate: gates.Gate{Name: "test"}, ExitCode: 137, OutOfMemory: true}
	red := gates.Outcome{Gate: gates.Gate{Name: "vet"}, ExitCode: 1}
	setup := gates.Outcome{Gate: gates.Gate{Name: "setup"}, ExitCode: 137, OutOfMemory: true}
	for name, c := range map[string]struct {
		res  MergeChecked
		want []string
	}{
		"passed":              {MergeChecked{Gates: []gates.Outcome{ok}}, nil},
		"red":                 {MergeChecked{Gates: []gates.Outcome{ok, red}}, nil},
		"out of memory":       {MergeChecked{Gates: []gates.Outcome{ok, oom}}, []string{"test"}},
		"out of memory a red": {MergeChecked{Gates: []gates.Outcome{oom, red}}, nil},
		"setup":               {MergeChecked{Setup: &setup}, []string{"setup"}},
	} {
		if got := c.res.OutOfMemory(); !slices.Equal(got, c.want) {
			t.Errorf("%s: OutOfMemory() = %q, want %q", name, got, c.want)
		}
	}
}
