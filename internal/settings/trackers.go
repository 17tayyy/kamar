package settings

import (
	"fmt"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
)

// SaveTracker gives the error tracker called was what to says, or adds it when was is empty. The others stay as kamar.yaml
// has them at that moment, so that one added from elsewhere meanwhile is not lost.
func SaveTracker(live *config.Live, was string, to config.ErrorTracker) error {
	for _, field := range []*string{&to.Name, &to.Kind, &to.URL, &to.Token, &to.Project, &to.Environment, &to.Query, &to.Every} {
		*field = strings.TrimSpace(*field)
	}
	return changeTrackers(live, was, true, func(list []config.ErrorTracker, i int) []config.ErrorTracker {
		if was == "" {
			return append(list, to)
		}
		list[i] = to
		return list
	})
}

// RemoveTracker takes the error tracker of a name out, and leaves the others.
func RemoveTracker(live *config.Live, name string) error {
	return changeTrackers(live, name, false, func(list []config.ErrorTracker, i int) []config.ErrorTracker {
		return slices.Delete(list, i, i+1)
	})
}

func changeTrackers(live *config.Live, name string, adds bool, change func(list []config.ErrorTracker, i int) []config.ErrorTracker) error {
	err := live.Update(func(c *config.Config) error {
		i := slices.IndexFunc(c.Errors, func(e config.ErrorTracker) bool { return e.Name == name })
		if i < 0 && (name != "" || !adds) {
			return &Refusal{Code: RefusedGone, err: fmt.Errorf("kamar has no error tracker named %q", name)}
		}
		if c.Errors = change(slices.Clone(c.Errors), i); len(c.Errors) == 0 {
			c.Errors = nil
		}
		return nil
	})
	if err == nil {
		return nil
	}
	o, _ := Find("error_trackers")
	return refusal(o, nil, err)
}
