package settings

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
)

func trackerNames(live *config.Live) []string {
	var out []string
	for _, e := range live.Get().Errors {
		out = append(out, e.Name)
	}
	slices.Sort(out)
	return out
}

func TestChangingATrackerLeavesTheOthers(t *testing.T) {
	live := open(t)
	one := func(name string) config.ErrorTracker {
		return config.ErrorTracker{Name: name, URL: "https://errors.example.com", Token: "ERRORS_TOKEN"}
	}
	// Several added at once, as from two devices, are all kept.
	var wg sync.WaitGroup
	for _, name := range []string{"a", "b", "c", "d"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := SaveTracker(live, "", one(" "+name+" ")); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if err := SaveTracker(live, "b", one("beta")); err != nil {
		t.Fatal(err)
	}
	if err := RemoveTracker(live, "c"); err != nil {
		t.Fatal(err)
	}
	if got := trackerNames(live); !slices.Equal(got, []string{"a", "beta", "d"}) {
		t.Errorf("the trackers are %v", got)
	}

	wrong := one("e")
	wrong.Token = "the value of the key"
	for _, c := range []struct {
		what        string
		err         error
		code, field string
	}{
		{"one that is gone", SaveTracker(live, "b", one("again")), RefusedGone, ""},
		{"removing one that is gone", RemoveTracker(live, "c"), RefusedGone, ""},
		{"removing none", RemoveTracker(live, ""), RefusedGone, ""},
		{"a name that is taken", SaveTracker(live, "", one("a")), RefusedTracker, "name"},
		{"a key in the place of its name", SaveTracker(live, "", wrong), RefusedTracker, "token"},
	} {
		var refused *Refusal
		if !errors.As(c.err, &refused) || refused.Code != c.code || c.field != "" && refused.Data["field"] != c.field {
			t.Errorf("%s: %v", c.what, c.err)
		}
	}
	if got := trackerNames(live); !slices.Equal(got, []string{"a", "beta", "d"}) {
		t.Errorf("what was refused changed them: %v", got)
	}
	for _, name := range []string{"a", "beta", "d"} {
		if err := RemoveTracker(live, name); err != nil {
			t.Fatal(err)
		}
	}
	if live.Get().Errors != nil {
		t.Errorf("with none left: %v", live.Get().Errors)
	}
}
