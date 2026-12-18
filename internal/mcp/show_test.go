package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestShow(t *testing.T) {
	ok := []struct {
		args string
		want Shown
	}{
		{`{"view":"task","id":"abc"}`, Shown{View: "task", ID: "abc", Place: "panel"}},
		{`{"view":"pull","id":"o/r#3","place":"main"}`, Shown{View: "pull", ID: "o/r#3", Place: "main"}},
		{`{"view":"section","id":"pulls"}`, Shown{View: "section", ID: "pulls", Place: "panel"}},
		{`{"html":"<b>hi</b>","title":"Plan"}`, Shown{HTML: true, Title: "Plan"}},
	}
	for _, c := range ok {
		got, err := show(context.Background(), nil, json.RawMessage(c.args))
		if err != nil || got != c.want {
			t.Errorf("show(%s) = %+v, %v; want %+v", c.args, got, err, c.want)
		}
	}
	for _, args := range []string{`{}`, `{"view":"task"}`, `{"view":"section","id":"brain"}`, `{"view":"pull","id":"o/r/3"}`, `{"view":"task","id":"a","html":"x"}`, `{"open":"x"}`} {
		if _, err := show(context.Background(), nil, json.RawMessage(args)); err == nil {
			t.Errorf("show(%s) took it", args)
		}
	}
}

func TestAConversationOfTheAppIsNotToldToWatch(t *testing.T) {
	s := &Server{InChat: true}
	got := s.instructionsFor(context.Background(), ClaudeCode)
	if !strings.Contains(got, "never start kamar watch") || strings.Contains(got, "start kamar watch with the Monitor tool") {
		t.Errorf("a conversation of the app is told:\n%s", got)
	}
	if got := (&Server{}).instructionsFor(context.Background(), ClaudeCode); !strings.Contains(got, "start kamar watch with the Monitor tool") {
		t.Errorf("a session of Claude Code is no longer told to watch:\n%s", got)
	}
}

func TestAConversationOnAnotherComputerIsNotToldToWatch(t *testing.T) {
	s := &Server{}
	if got := s.instructionsFor(WithChat(context.Background()), ClaudeCode); !strings.Contains(got, "never start kamar watch") {
		t.Errorf("a conversation the bridge says is one is told:\n%s", got)
	}
}
