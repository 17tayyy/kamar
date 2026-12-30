package factory

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/settings"
)

// roundsOf is a factory whose rounds come from kamar.yaml's rounds, as kamar serve and run read them, set to n as
// set_setting sets it; none when n is 0.
func roundsOf(t *testing.T, fk fake, n int) Factory {
	t.Helper()
	live, err := config.Open(filepath.Join(t.TempDir(), "kamar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if n > 0 {
		if _, _, err := settings.Set(live, "rounds", json.RawMessage(strconv.Itoa(n)), nil); err != nil {
			t.Fatal(err)
		}
	}
	f := fk.factory(t, true)
	f.Rounds = func() int { return live.Get().ReviewRounds() }
	return f
}

// newMajor is the verdict of a review that finds a major problem no other review found, the i-th.
func newMajor(i int) string {
	return `{"summary":"One problem.","findings":[{"file":"work.txt","severity":"major","problem":"problem ` + strconv.Itoa(i) + `"}]}`
}

func TestTheRoundsSettingIsHowManyRoundsTheReviewerGetsBeforeAPerson(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	for i := 1; i <= 4; i++ {
		fk.set(t, "verdict-"+strconv.Itoa(i), newMajor(i))
	}
	r, err := roundsOf(t, fk, 4).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Done() || !r.NeedsHuman || len(r.Rounds) != 4 || !strings.Contains(r.Why, "reviewer still finds problems after 4 rounds") {
		t.Errorf("with rounds 4, report = %+v", r)
	}
}

func TestWithTheRoundsSettingATaskStillFixesWhatTheReviewerFindsPastTheSecondRound(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	for i := 1; i <= 3; i++ {
		fk.set(t, "verdict-"+strconv.Itoa(i), newMajor(i))
	}
	r, err := roundsOf(t, fk, 4).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || r.NeedsHuman || len(r.Rounds) != 4 || !r.Rounds[3].Review.Approved() {
		t.Errorf("approved at the fourth round, report = %+v", r)
	}
}

func TestWithoutTheRoundsSettingATaskNeedsAPersonAfterTwoRounds(t *testing.T) {
	fk := newFake(t)
	for i := 1; i <= 3; i++ {
		fk.set(t, "verdict-"+strconv.Itoa(i), "major")
	}
	r, err := roundsOf(t, fk, 0).Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.NeedsHuman || len(r.Rounds) != 2 || !strings.Contains(r.Why, "after 2 rounds") {
		t.Errorf("by default, report = %+v", r)
	}
}

func TestTheRoundsFlagGoesOverTheSetting(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "verdict-1", "major")
	f := roundsOf(t, fk, 4)
	f.Limits.Rounds = 1
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: "Add work.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.NeedsHuman || len(r.Rounds) != 1 || !strings.Contains(r.Why, "after 1 rounds") {
		t.Errorf("with --rounds 1 over rounds 4, report = %+v", r)
	}
}
