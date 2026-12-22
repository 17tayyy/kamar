package main

import (
	"context"
	"errors"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

type polled func() (int, error)

func (p polled) Poll(context.Context) (int, error) { return p() }

func TestAPlaceOfIssuesThatFailsDoesNotKeepKamarFromTheOthers(t *testing.T) {
	down := errors.New("linear: 502")
	n, err := intakes{polled(func() (int, error) { return 1, down }), polled(func() (int, error) { return 2, nil })}.Poll(context.Background())
	if n != 3 || !errors.Is(err, down) {
		t.Errorf("Poll = %d, %v", n, err)
	}
	if n, err := (intakes{polled(func() (int, error) { return 0, nil })}).Poll(context.Background()); n != 0 || err != nil {
		t.Errorf("Poll = %d, %v", n, err)
	}
}

func TestThePlannerReadsAnIssueFromWhereItIs(t *testing.T) {
	from := func(place string) func(context.Context, store.Task) string {
		return func(context.Context, store.Task) string { return place }
	}
	read := issueText(from("Linear"), from("GitHub"))
	for issue, want := range map[string]string{"acme/api#7": "GitHub", "ENG-1": "Linear", "": "Linear"} {
		if got := read(context.Background(), store.Task{Issue: issue}); got != want {
			t.Errorf("%q is read from %s", issue, got)
		}
	}
}
