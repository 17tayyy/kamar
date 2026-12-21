package main

import (
	"context"
	"errors"
	"testing"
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
