package store

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestALeakRaisesAnAlertOnceUntilThereIsAnother(t *testing.T) {
	s, _ := open(t)
	task, err := s.Add(Task{Source: "/code/api", Text: "Call the API"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	const one = `{"name":"API_KEY","host":"evil.example.net","at":"2026-12-22T08:00:00Z"}`
	report := func(leaks ...string) json.RawMessage {
		return json.RawMessage(`{"Leaks":[` + strings.Join(leaks, ",") + `]}`)
	}
	key := AlertSecretLeak + ":" + task.ID
	if err := s.Progress(task.ID, report()); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.AlertOf(key); a != nil {
		t.Fatalf("no leak raised %+v", a)
	}
	if err := s.Progress(task.ID, report(one)); err != nil {
		t.Fatal(err)
	}
	a, err := s.AlertOf(key)
	if err != nil || a == nil || a.Ref != task.ID || a.Why != "API_KEY to evil.example.net" || a.Times != 1 || a.Source != "/code/api" {
		t.Fatalf("the alert = %+v, %v", a, err)
	}
	s.ClearAlert(key)
	if err := s.Progress(task.ID, report(one)); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.AlertOf(key); a != nil {
		t.Errorf("one the user has seen came back: %+v", a)
	}
	if err := s.Finish(task.ID, Done, report(one, one), ""); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.AlertOf(key); a == nil || a.Times != 2 {
		t.Errorf("after another the alert = %+v", a)
	}
}
