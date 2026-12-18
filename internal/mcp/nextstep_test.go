package mcp

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestNextStep(t *testing.T) {
	got, err := nextStep(context.Background(), nil, json.RawMessage(`{"summary":" Tests pass. ","question":"Open the PR?","buttons":["Open it"," ","Not yet"]}`))
	want := NextStep{Summary: "Tests pass.", Question: "Open the PR?", Buttons: []string{"Open it", "Not yet"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("next_step = %+v, %v; want %+v", got, err, want)
	}
	for _, args := range []string{`{}`, `{"summary":" "}`, `{"summary":"x","buttons":["a","b","c"]}`, `{"summary":"x","open":"y"}`} {
		if _, err := nextStep(context.Background(), nil, json.RawMessage(args)); err == nil {
			t.Errorf("next_step(%s) took it", args)
		}
	}
}

func TestAConversationOfTheAppIsToldToProposeTheNextStep(t *testing.T) {
	if got := (&Server{InChat: true}).instructionsFor(context.Background(), ClaudeCode); !strings.Contains(got, "next_step") {
		t.Errorf("a conversation of the app is not told of next_step:\n%s", got)
	}
}
