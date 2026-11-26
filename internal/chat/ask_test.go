package chat

import (
	"encoding/json"
	"testing"
)

func TestTheQuestionsOfClaudeSayTheOptionItRecommends(t *testing.T) {
	qs := Questions(json.RawMessage(`{"questions":[
		{"question":"Which way?","header":"Way","options":[{"label":"Left (Recommended)","description":"Short"},{"label":"Right"}]},
		{"question":"  ","options":[{"label":"x"}]},
		{"question":"¿Cuál?","multiSelect":true,"options":[{"label":"Una"},{"label":"Otra (recomendada)"}]},
		{"question":"Any?","options":[{"label":"Yes"},{"label":"No"}]}]}`))
	if len(qs) != 3 {
		t.Fatalf("questions = %+v", qs)
	}
	if o, ok := qs[0].Recommended(); !ok || o.Name != "Left" || o.Label != "Left (Recommended)" || o.Description != "Short" {
		t.Errorf("the first recommends %+v", o)
	}
	if o, ok := qs[1].Recommended(); !ok || o.Name != "Otra" || !qs[1].Multi {
		t.Errorf("the second recommends %+v", o)
	}
	if _, ok := qs[2].Recommended(); ok || qs[2].Options[0].Name != "Yes" {
		t.Errorf("the third recommends one: %+v", qs[2])
	}
	if len(Questions(json.RawMessage(`{"command":"ls"}`))) != 0 {
		t.Error("a command has questions")
	}
}
