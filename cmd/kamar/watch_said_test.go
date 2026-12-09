package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/github"
)

// Without GitHub, the watch says so once, not on each of its rounds, and says the other errors as they come.
func TestTheWatchSaysOnceThatGitHubIsNotConnected(t *testing.T) {
	var said []string
	say := func(s string) { said = append(said, s) }
	var o saidOnce
	unconnected := errors.Join(fmt.Errorf("api: %w", github.ErrNotConnected), fmt.Errorf("web: %w", github.ErrNotConnected))
	for range 3 {
		if err := o.filter(unconnected, say); err != nil {
			t.Fatalf("filter = %v", err)
		}
	}
	if len(said) != 1 || !strings.Contains(said[0], "GitHub is not connected") {
		t.Fatalf("said = %q", said)
	}
	other := errors.New("docs: the network is down")
	if err := o.filter(errors.Join(fmt.Errorf("api: %w", github.ErrNotConnected), other), say); err == nil || err.Error() != other.Error() {
		t.Errorf("the other errors = %v", err)
	}
	if len(said) != 1 {
		t.Errorf("said again = %q", said)
	}
	// Once GitHub is reached, losing it again is said again.
	if err := o.filter(nil, say); err != nil {
		t.Fatal(err)
	}
	_ = o.filter(unconnected, say)
	if len(said) != 2 {
		t.Errorf("after reaching GitHub, said = %q", said)
	}
}
