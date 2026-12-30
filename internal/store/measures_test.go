package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/reason"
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
	decided := reason.DecisionsAgainst.Text() + "decisions it made that go against decisions of the project.\n\nIt decided: a"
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
		{"Agent":{"SessionID":"s","CostUSD":13}},
		{"Agent":{"SessionID":"s","CostUSD":13},"Told":` + quoted(decided) + `},
		{"Agent":{"SessionID":"s","CostUSD":13},"Told":` + quoted(decided+userAlso+"Make it green\nplease") + `}],
		"Describe":{"SessionID":"s","CostUSD":13.5},"Learn":{"SessionID":"s","CostUSD":14},"NoteReview":{"SessionID":"n","CostUSD":1}}`
	m, usd := measureOf(report)
	var got []string
	for _, r := range m.Rounds {
		got = append(got, fmt.Sprintf("%s %q %g/%g/%g", r.Why, r.Said, r.USD, r.TrialUSD, r.ReviewUSD))
	}
	want := []string{`task "" 2/0.5/0`, `gates "" 0.5/0/0`, `evidence "" 1/0/0.5`, `review "" 1/0/0`, `minors "" 1/0/0`, `ci "" 1/0/0`, `conflicts "" 1/0/0`, `base "" 1/0/0`,
		`user "Make it blue" 1/0/0`, `cut "Make it red" 1/0/0`, `cut "" 1/0/0`, `unfinished "" 1/0/0`,
		`decisions "" 0/0/0`, `decisions "Make it green" 0/0/0`}
	if !slices.Equal(got, want) {
		t.Errorf("the rounds are\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if m.PlanUSD != 0.5 || m.LearnUSD != 1 || m.NotesUSD != 1 || usd != 16 {
		t.Errorf("the plan cost %g, learning %g, the notes %g and all of it %g", m.PlanUSD, m.LearnUSD, m.NotesUSD, usd)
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
		ComputerBack:                            "",
		PausedBack + toldBefore + "Make it red": "Make it red",
		PausedBack:                              "",
		"Kamar: the CI of your pull request failed": "",
	} {
		m, _ := measureOf(`{"Rounds":[{"Told":` + quoted(told) + `}]}`)
		if rd := m.Rounds[0]; rd.Why != WhyTask || rd.Said != want {
			t.Errorf("a first round told %q is for %q, with %q said and not %q", told, rd.Why, rd.Said, want)
		}
	}
}

func TestWhatKamarPutsInWordsIsKeptByWhatTheUserAsked(t *testing.T) {
	const (
		change = WantsChanged + "\nIt decided: The greeting is in uppercase.\nChange it to: lowercase"
		keep   = WantsKept + "\nIt decided: The greeting is in uppercase.\nkamar asked to change it to: lowercase"
		last   = "\nLeave the rest of the change as it is."
		page   = PageCommentOpens + `"p1" version="2"`
		again  = "The user chose: Another round all the same\n\nDo another round on this.\n\n- lint, exit 1"
		goOn   = "The user chose: Go on where it was\n\n" + CutGoOn
	)
	alone := reason.DecisionsAgainst.Text() + "decisions it made.\n\nIt decided: a"
	for told, want := range map[string]string{
		change + last: "Change it to: lowercase",
		change + "\nWhy: We never shout.\nNot even here.\nIt lives in: greet.sh" + last: "We never shout.",
		change + last + userAlso + change + "\nWhy: Of the other one." + last:           "Change it to: lowercase",
		keep + last: "It decided: The greeting is in uppercase.",
		keep + "\nWhy: Shouting is fine here." + last: "Shouting is fine here.",
		page + ">\nThe user commented on version 2 of the page \"Plan: a\", on all of it:\nRound it\nand up" + PageCommentCloses + "\nPublish its next version.": "Round it",
		page + " spot=\"#total\">\nThe user commented on version 2 of the page \"Plan\", at #total:\nToo small" + PageCommentCloses + "\nPublish it.":            "Too small",
		"Comments on the changes:\n\n- greet.sh:3\n  > echo HELLO\n  Say it lower\n  please\n\n- a.sh:1\n  > b\n  c":                                             "Say it lower",
		"Comentarios sobre los cambios:\n\nMejor sin mayúsculas":                                                                                                 "Mejor sin mayúsculas",
		"From what the reviewer found, fix these:\n- greet.sh:3: It shouts\n- a.sh:1: b":                                                                         "greet.sh:3: It shouts",
		"Fix these:\n- the button":                                                      "Fix these:",
		ComputerBack + toldBefore + keep + "\nWhy: It is fine." + last:                  "It is fine.",
		"The user chose: hasta luego":                                                   "hasta luego",
		"The user chose: hasta luego\n\nThe user adds: Keep it lower case.\nAll of it.": "Keep it lower case.",
		again: "Another round all the same",
		again + "\n\nThe user adds: The lint is wrong here":                                                            "The lint is wrong here",
		goOn + toldBefore + "The user chose: hasta luego\n\nThe user adds: Lower case.\n\nThe user adds: And test it.": "And test it.",
		goOn: "Go on where it was",
		goOn + toldBefore + "The second one.\nNot the first.":                           "The second one.",
		goOn + toldBefore + "The user chose: hasta luego":                               "hasta luego",
		goOn + toldBefore + "The user chose: hasta luego\n\nThe user adds: Lower case.": "Lower case.",
		goOn + toldBefore + keep + "\nWhy: It is fine." + last:                          "It is fine.",
		goOn + toldBefore + goOn + toldBefore + "The second one.":                       "The second one.",
		goOn + toldBefore + SecretStored + " Go on.":                                    "Go on where it was",
	} {
		m, _ := measureOf(`{"Rounds":[{},{"Told":` + quoted(told) + `},{"Told":` + quoted(alone+userAlso+told) + `}]}`)
		if got := m.Rounds[1].Said; got != want {
			t.Errorf("of %q it keeps %q, not %q", told, got, want)
		}
		if rd := m.Rounds[2]; rd.Why != WhyDecisions || rd.Said != want {
			t.Errorf("of %q, after what kamar decided alone, it keeps %q for %q, not %q", told, rd.Said, rd.Why, want)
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
	if spoken, err := s.SpokenTo([]string{task.ID}); err != nil || len(spoken) != 0 {
		t.Errorf("nobody told it anything: %v %v", spoken, err)
	}
	if err := s.GoOnForKamar(task.ID, "Kamar: the CI of your pull request failed"); err != nil {
		t.Fatal(err)
	}
	if spoken, _ := s.SpokenTo([]string{task.ID}); len(spoken) != 0 {
		t.Error("what kamar tells it counts as the user's")
	}
	end(`{"Rounds":[{"Agent":{"CostUSD":1}},{"Told":"Kamar: the CI of your pull request failed"}]}`)
	if err := s.Answer(task.ID, "Make it blue"); err != nil {
		t.Fatal(err)
	}
	if spoken, _ := s.SpokenTo([]string{task.ID}); !slices.Equal(spoken[task.ID], []Spoken{{Task: task.ID, After: Done, Round: 3}}) {
		t.Errorf("what the user told it counts as %+v", spoken)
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
	ref := PullRef{Repo: "acme/api", Number: 7}
	if got, err := s.MergeMisses([]PullRef{ref, {Repo: "acme/api", Number: 8}}); err != nil || len(got) != 1 || got[ref] != miss {
		t.Errorf("what both lacked is %+v %v", got, err)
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

func TestWhatKamarDecidedAloneBeforeIsNoLongerTheUsers(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "kamar.db"))
	must(t, err)
	defer db.Close()
	at := slices.IndexFunc(migrations, func(m migration) bool { return strings.HasSuffix(m.name, "-create-task-measures") })
	must(t, applyMigrations(db, migrations[:at]))
	decided := reason.DecisionsAgainst.Text() + "decisions it made that go against decisions of the project."
	for id, c := range map[string]struct {
		report string
		round  int
	}{
		"kamar":   {`{"Rounds":[{},{"Told":` + quoted(decided) + `}]}`, 2},
		"both":    {`{"Rounds":[{},{"Told":` + quoted(decided+userAlso+"Make it blue") + `}]}`, 2},
		"user":    {`{"Rounds":[{"Told":` + quoted(decided) + `},{"Told":"Make it blue"}]}`, 2},
		"unheard": {`{"Rounds":[{}]}`, 2},
		"unknown": {`{"Rounds":[{"Told":` + quoted(decided) + `}]}`, 0},
		"broken":  {`{"Rounds"`, 1},
	} {
		_, err := db.Exec(`INSERT INTO tasks (id, source, text, state, created_at, report) VALUES (?, 'a', 'x', 'done', ?, ?)`, id, stamp(time.Now()), c.report)
		must(t, err)
		_, err = db.Exec(`INSERT INTO task_replies (task, after, by, at, round) VALUES (?, 'done', 'user', ?, ?)`, id, stamp(time.Now()), c.round)
		must(t, err)
	}
	for _, text := range []string{decided, "Make it blue"} {
		_, err := db.Exec(`INSERT INTO task_messages (task, text, at) VALUES ('kamar', ?, ?)`, text, stamp(time.Now()))
		must(t, err)
	}
	must(t, applyMigrations(db, migrations))
	var replies, messages string
	must(t, db.QueryRow(`SELECT group_concat(task) FROM (SELECT task FROM task_replies WHERE by = 'kamar' ORDER BY task)`).Scan(&replies))
	must(t, db.QueryRow(`SELECT group_concat(text) FROM task_messages WHERE sender = 'kamar'`).Scan(&messages))
	if replies != "kamar" || messages != decided {
		t.Errorf("kamar's are now the replies of %q and the messages %q", replies, messages)
	}
}

func TestWhatEachAgentDidIsMeasured(t *testing.T) {
	m, _ := measureOf(`{"Plan":{"verdict":"ready","text":"Do it"},"Rounds":[
		{"Review":{"findings":[{"severity":"major"}]}},
		{"Tried":true,"Verified":"Verified: not run, there is no app","Review":{"findings":[{"severity":"minor"}]}},
		{"Trial":{},"Verified":"Verified: opened it and it greets","Review":{"findings":[{"severity":"minor","unconfirmed":"it does hold"}]}},
		{"Review":{"Invalid":"no JSON"}},
		{"Review":{"Tampered":true}},
		{}],"Describe":{},"Learn":{},"Learned":[{"name":"a"},{"name":"b"}],"NoteReview":{}}`)
	var got []string
	for _, rd := range m.Rounds {
		got = append(got, rd.Trial+"/"+rd.Review)
	}
	if want := "/sent_back not_run/minors tried/approved /no_verdict /no_verdict /"; strings.Join(got, " ") != want {
		t.Errorf("the rounds are %q, not %q", got, want)
	}
	if m.Plan != PlanReady || !m.Described || !m.Reviewed || m.Learned == nil || *m.Learned != 2 {
		t.Errorf("the measure is %+v", m)
	}
	for report, want := range map[string]string{
		`{}`: "",
		`{"Plan":{"verdict":"ready","text":"Do it","waited":true}}`:    PlanWaited,
		`{"Plan":{"verdict":"ask","questions":["Which?"]}}`:            PlanWaited,
		`{"Plan":{"verdict":"ready","text":"Do it","invalid":"long"}}`: PlanInvalid,
		`{"Plan":{"verdict":"ready"}}`:                                 PlanInvalid,
	} {
		if m, _ := measureOf(report); m.Plan != want || m.Learned != nil || m.Described || m.Reviewed {
			t.Errorf("%s measures %+v, not %q", report, m, want)
		}
	}
}

func TestTheMeasuresFromBeforeAreMadeAgainOnceWithWhatEachAgentDid(t *testing.T) {
	s, path := open(t)
	task, err := s.Add(Task{Source: "a", Text: "x"})
	must(t, err)
	must(t, s.Start(task.ID))
	must(t, s.Finish(task.ID, Done, json.RawMessage(`{"Rounds":[{"Tried":true,"Verified":"Verified: opened it"}],"Learn":{}}`), ""))
	// As the last version left it: the step not taken, and a measure that does not say what each agent did.
	_, err = s.db.Exec(`UPDATE task_measures SET measure = '{"rounds":[{"why":"task"}]}'`)
	must(t, err)
	_, err = s.db.Exec(`DELETE FROM schema_migrations WHERE name = '202612271800-update-task-measures'`)
	must(t, err)
	must(t, s.Close())
	again, err := Open(path)
	must(t, err)
	if m, _ := measureIn(t, again, task.ID); m.Learned == nil || m.Rounds[0].Trial != TrialTried {
		t.Errorf("one from before measures %+v", m)
	}
	// Only once: what is there by then stays.
	_, err = again.db.Exec(`UPDATE task_measures SET measure = '{"first":"approved"}'`)
	must(t, err)
	must(t, again.Close())
	last, err := Open(path)
	must(t, err)
	defer last.Close()
	if m, _ := measureIn(t, last, task.ID); m.First != FirstApproved {
		t.Errorf("it was measured again: %+v", m)
	}
}

func TestHowLongEachStepTookIsMeasuredOnlyWhenAllOfItIsKept(t *testing.T) {
	const m = 60_000_000_000
	round := func(agent, gate, trial, review int) string {
		return fmt.Sprintf(`{"Agent":{"SessionID":"s","Duration":%d},"Gates":[{"OK":true,"Duration":%d},{"OK":true,"Skipped":"not its paths"}],"Trial":{"SessionID":"s","Duration":%d},"Review":{"Agent":{"SessionID":"r","Duration":%d},"Confirm":{"SessionID":"c","Duration":%d}}}`,
			agent*m, gate*m, trial*m, review*m, m)
	}
	for name, c := range map[string]struct {
		report string
		want   *Took
	}{
		"one round": {`{"Rounds":[` + round(20, 5, 8, 9) + `]}`, &Took{Build: 1200, Check: 300, Try: 480, Review: 600}},
		"several, with a plan and a setup": {fmt.Sprintf(`{"Plan":{"agent":{"SessionID":"p","Duration":%d}},"Setup":{"OK":true,"Duration":%d},"Rounds":[%s,%s,{"Agent":{"Duration":%d},"Gates":[{"OK":false,"Duration":%d}]}]}`,
			2*m, m, round(20, 5, 8, 9), round(4, 5, 2, 3), m, m), &Took{Prepare: 180, Build: 1500, Check: 660, Try: 600, Review: 840}},
		// What each round waited is only in its hours, which are not looked at.
		"waiting":                        {fmt.Sprintf(`{"Rounds":[{"Started":"2026-12-22T08:00:00Z","Worked":"2026-12-22T11:00:00Z","Ended":"2026-12-22T19:00:00Z","Agent":{"SessionID":"s","Duration":%d}}]}`, 6*m), &Took{Build: 360}},
		"a gate that never got its turn": {fmt.Sprintf(`{"Rounds":[{"Agent":{"Duration":%d},"Gates":[{"OK":false,"ExitCode":-1}]}]}`, m), &Took{Build: 60}},
		"an agent without it":            {`{"Rounds":[` + round(20, 5, 8, 9) + `,{"Agent":{"SessionID":"s","CostUSD":2}}]}`, nil},
		"a gate without it":              {fmt.Sprintf(`{"Rounds":[{"Agent":{"Duration":%d},"Gates":[{"OK":true}]}]}`, m), nil},
		"a reviewer without it":          {fmt.Sprintf(`{"Rounds":[{"Agent":{"Duration":%d},"Review":{"Agent":{"Turns":3}}}]}`, m), nil},
		"nothing built":                  {fmt.Sprintf(`{"Plan":{"agent":{"Duration":%d}}}`, m), nil},
		"no report":                      {``, nil},
	} {
		if got, _ := measureOf(c.report); !reflect.DeepEqual(got.Took, c.want) {
			t.Errorf("%s took %+v, not %+v", name, got.Took, c.want)
		}
	}
}

func TestTheMeasuresFromBeforeAreMadeAgainWithHowLongEachStepTook(t *testing.T) {
	s, path := open(t)
	task, err := s.Add(Task{Source: "a", Text: "x"})
	must(t, err)
	must(t, s.Start(task.ID))
	must(t, s.Finish(task.ID, Done, json.RawMessage(`{"Rounds":[{"Agent":{"Duration":60000000000}}]}`), ""))
	// As the last version left it: the step not taken, and a measure that does not say how long it took.
	_, err = s.db.Exec(`UPDATE task_measures SET measure = '{"rounds":[{"why":"task"}]}'`)
	must(t, err)
	_, err = s.db.Exec(`DELETE FROM schema_migrations WHERE name = '202612291400-update-task-measures-took'`)
	must(t, err)
	must(t, s.Close())
	again, err := Open(path)
	must(t, err)
	defer again.Close()
	if m, _ := measureIn(t, again, task.ID); m.Took == nil || m.Took.Build != 60 {
		t.Errorf("one from before measures %+v", m)
	}
}
