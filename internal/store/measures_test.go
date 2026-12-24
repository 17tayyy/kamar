package store

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func measureIn(t *testing.T, s *Store, id string) (Measure, bool) {
	t.Helper()
	all, err := s.Measures([]string{id, "nope"})
	if err != nil {
		t.Fatal(err)
	}
	m, ok := all[id]
	return m, ok
}

func TestEachRoundIsMeasuredByWhyItWasNeeded(t *testing.T) {
	report := `{"Plan":{"agent":{"SessionID":"p","CostUSD":0.5}},"Rounds":[
		{"Agent":{"SessionID":"s","CostUSD":2},"Trial":{"SessionID":"s","CostUSD":2.5},"Gates":[{"OK":false}]},
		{"Agent":{"SessionID":"s","CostUSD":3},"Gates":[{"OK":true}],"Unproven":["1"]},
		{"Agent":{"SessionID":"s","CostUSD":4},"Review":{"Agent":{"SessionID":"r1","CostUSD":0.25},"Confirm":{"SessionID":"r2","CostUSD":0.25},"findings":[{"severity":"major"}]}},
		{"Agent":{"SessionID":"s","CostUSD":5},"Review":{"findings":[{"severity":"minor"}]}},
		{"Agent":{"SessionID":"s","CostUSD":6},"Minors":true},
		{"Agent":{"SessionID":"s","CostUSD":7},"Told":"Kamar: the CI of your pull request failed"},
		{"Agent":{"SessionID":"s","CostUSD":8},"Told":"Kamar: the base of your pull request moved"},
		{"Agent":{"SessionID":"s","CostUSD":9},"Told":"Kamar: what came into the base of your pull request breaks it: test"},
		{"Agent":{"SessionID":"s","CostUSD":10},"Told":"  Make it blue\nand round"},
		{"Agent":{"SessionID":"s","CostUSD":11},"Told":` + quoted(ComputerBack+toldBefore+"Make it red\nplease") + `},
		{"Agent":{"SessionID":"s","CostUSD":12},"Told":` + quoted(MovedOn) + `},
		{"Agent":{"SessionID":"s","CostUSD":13}}],
		"Describe":{"SessionID":"s","CostUSD":13.5},"Learn":{"SessionID":"s","CostUSD":14},"NoteReview":{"SessionID":"n","CostUSD":1}}`
	m, usd := measureOf(report)
	var got []string
	for _, r := range m.Rounds {
		got = append(got, fmt.Sprintf("%s %q %g/%g/%g", r.Why, r.Said, r.USD, r.TrialUSD, r.ReviewUSD))
	}
	want := []string{`task "" 2/0.5/0`, `gates "" 0.5/0/0`, `evidence "" 1/0/0.5`, `review "" 1/0/0`, `minors "" 1/0/0`, `ci "" 1/0/0`, `conflicts "" 1/0/0`, `base "" 1/0/0`,
		`user "Make it blue" 1/0/0`, `cut "Make it red" 1/0/0`, `cut "" 1/0/0`, `unfinished "" 1/0/0`}
	if !slices.Equal(got, want) {
		t.Errorf("the rounds are\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if m.PlanUSD != 0.5 || m.LearnUSD != 2 || usd != 16 {
		t.Errorf("the plan cost %g, learning %g and all of it %g", m.PlanUSD, m.LearnUSD, usd)
	}
	if long, _ := measureOf(`{"Rounds":[{},{"Told":"` + strings.Repeat("ñ", 500) + `"}]}`); len([]rune(long.Rounds[1].Said)) != saidMost {
		t.Errorf("what the user asked is kept with %d characters", len([]rune(long.Rounds[1].Said)))
	}
}

func TestWhatTheUserSaysAsATaskStartsAgainIsKeptWithItsFirstRound(t *testing.T) {
	for told, want := range map[string]string{
		"":                                    "",
		" Use the new key\nand try once more": "Use the new key",
		ComputerBack + toldBefore + "Make it red": "Make it red",
		ComputerBack: "",
		"Kamar: the CI of your pull request failed": "",
	} {
		m, _ := measureOf(`{"Rounds":[{"Told":` + quoted(told) + `}]}`)
		if rd := m.Rounds[0]; rd.Why != WhyTask || rd.Said != want {
			t.Errorf("a first round told %q is for %q, with %q said and not %q", told, rd.Why, rd.Said, want)
		}
	}
}

func TestTheFirstRoundIsApprovedByWhatJudgedIt(t *testing.T) {
	for rounds, want := range map[string]string{
		`{"Gates":[{"OK":true}],"Review":{"findings":[{"severity":"minor"}]}}`:                 FirstApproved,
		`{"Gates":[{"OK":true}],"Review":{"findings":[{"severity":"minor"}]}},{"Minors":true}`: FirstApproved,
		`{"Gates":[{"OK":true}]},{"Told":"Make it blue"}`:                                      FirstApproved,
		`{"Agent":{"CostUSD":1}}`:                                                               FirstUnjudged,
		`{"Agent":{"CostUSD":1}},{"Told":"Make it blue"}`:                                       "",
		`{"Gates":[{"OK":false}]}`:                                                              "",
		`{"Gates":[{"OK":true}],"Review":{"findings":[{"severity":"blocker"}]}}`:                "",
		`{"Gates":[{"OK":true}],"Review":{"Agent":{"IsError":true},"findings":null}}`:           "",
		`{"Gates":[{"OK":true}],"Review":{"Invalid":"no verdict"}}`:                             "",
		`{"Cut":true},{"Gates":[{"OK":true}],"Review":{}}`:                                      "",
		`{"Asked":"Which one?"},{"Told":"The first"}`:                                           "",
		`{"Gates":[{"OK":true}],"Unproven":["1: nothing"]},{"Gates":[{"OK":true}],"Review":{}}`: "",
		`{"Agent":{"IsError":true},"Gates":[{"OK":true}]}`:                                      "",
	} {
		if m, _ := measureOf(`{"Rounds":[` + rounds + `]}`); m.First != want {
			t.Errorf("%s is %q, not %q", rounds, m.First, want)
		}
	}
}

func TestWhatATaskMeasuresIsKeptAsItEndsAndEndsAgainAndGoesWithIt(t *testing.T) {
	s, _ := open(t)
	task, err := s.Add(Task{Source: "a", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	end := func(report string) {
		t.Helper()
		if err := s.Start(task.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.Finish(task.ID, Done, json.RawMessage(report), ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := measureIn(t, s, task.ID); ok {
		t.Error("one that has not ended is measured")
	}
	end(`{"Rounds":[{"Agent":{"CostUSD":1}}]}`)
	if m, _ := measureIn(t, s, task.ID); len(m.Rounds) != 1 {
		t.Errorf("one that ended measures %+v", m)
	}
	if spoken, err := s.SpokenTo([]string{task.ID}); err != nil || spoken[task.ID] {
		t.Errorf("nobody told it anything: %v %v", spoken, err)
	}
	if err := s.GoOnForKamar(task.ID, "Kamar: the CI of your pull request failed"); err != nil {
		t.Fatal(err)
	}
	if spoken, _ := s.SpokenTo([]string{task.ID}); spoken[task.ID] {
		t.Error("what kamar tells it counts as the user's")
	}
	end(`{"Rounds":[{"Agent":{"CostUSD":1}},{"Told":"Kamar: the CI of your pull request failed"}]}`)
	if err := s.Answer(task.ID, "Make it blue"); err != nil {
		t.Fatal(err)
	}
	if spoken, _ := s.SpokenTo([]string{task.ID}); !spoken[task.ID] {
		t.Error("what the user told it does not count")
	}
	end(`{"Rounds":[{"Agent":{"CostUSD":1}},{"Told":"Kamar: the CI of your pull request failed"},{"Told":"Make it blue"}]}`)
	if m, _ := measureIn(t, s, task.ID); len(m.Rounds) != 3 || m.Rounds[1].Why != WhyCI || m.Rounds[2].Said != "Make it blue" {
		t.Errorf("one that went on and ended again measures %+v", m)
	}

	miss := MergeMiss{Repo: "acme/api", Number: 7, Task: task.ID, Code: "size", Detail: "900/400", At: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	if err := s.KeepMergeMiss(miss); err != nil {
		t.Fatal(err)
	}
	later := miss
	later.Code = MissOff
	if err := s.KeepMergeMiss(later); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := s.MergeMissOf("acme/api", 7); !ok || err != nil || got != miss {
		t.Errorf("what it lacked is %+v %v %v", got, ok, err)
	}

	if err := s.Delete(task.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := measureIn(t, s, task.ID); ok {
		t.Error("one removed is still measured")
	}
	if _, ok, _ := s.MergeMissOf("acme/api", 7); ok {
		t.Error("what the pull request of one removed lacked is still kept")
	}
}

func TestTheTasksThatEndedBeforeAreMeasuredOnOpening(t *testing.T) {
	s, path := open(t)
	task, err := s.Add(Task{Source: "a", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(task.ID, Failed, json.RawMessage(spentReport), "it broke"); err != nil {
		t.Fatal(err)
	}
	// As a database from before the measures: with its cost kept and no measure.
	if _, err := s.db.Exec(`DELETE FROM task_measures`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if m, ok := measureIn(t, again, task.ID); !ok || len(m.Rounds) != 2 || m.Rounds[1].USD != 0.5 || m.Rounds[1].ReviewUSD != 0.25 {
		t.Errorf("one that ended before measures %+v %v", m, ok)
	}
}
