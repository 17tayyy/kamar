package agent

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestARunCutShortKeepsItsSessionToGoOnIn(t *testing.T) {
	bin, _ := fakeClaude(t, `echo '{"type":"system","subtype":"init","session_id":"s-cut"}'; sleep 30`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cutOnInit := func(e Event) {
		if e.Subtype == "init" {
			cancel()
		}
	}
	res, err := Runner{Binary: bin, OnEvent: cutOnInit, Grace: 300 * time.Millisecond}.Run(ctx, Spec{Dir: t.TempDir()})
	if !errors.Is(err, context.Canceled) || res.SessionID != "s-cut" {
		t.Errorf("res = %+v, err = %v", res, err)
	}
}

func TestNoTurnLimitUnlessOneIsSet(t *testing.T) {
	if args := (Spec{}).args(); contains(args, "--max-turns") {
		t.Errorf("args = %v", args)
	}
	if args := (Spec{MaxTurns: 5}).args(); !contains(args, "--max-turns") {
		t.Errorf("args = %v", args)
	}
}

func contains(args []string, s string) bool {
	for _, a := range args {
		if a == s {
			return true
		}
	}
	return false
}
