package mcp

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
)

// get_task says of each round what kamar told its agent and what the user did, as whoever had the task go on says.
func TestATaskSaysWhoToldEachRoundWhat(t *testing.T) {
	s, _ := world(t)
	ci := reason.CIFailed.Text() + " #7 failed on commit abc."
	conflicts := reason.BaseConflicts.Text() + " moved."
	stored := store.SecretStored + "API_KEY. Go on with the task."
	const also = "\n\nThe user also says:\n"
	for _, tc := range []struct {
		name, told  string
		by          func(id, reply string) error
		unrounded   bool
		kamar, user string
	}{
		{name: "the user", told: "Use tabs.", by: s.Store.Answer, user: "Use tabs."},
		{name: "kamar, for the CI", told: ci, by: s.Store.GoOnForKamar, kamar: ci},
		{name: "the secret stored, which goes as the user's", told: stored, by: s.Store.Answer, kamar: stored},
		{name: "moved to another computer, which leaves no reply", told: store.MovedOn, kamar: store.MovedOn},
		{name: "both voices", told: store.DecidedAlone + also + "Make it green.", by: s.Store.Answer, kamar: store.DecidedAlone, user: "Make it green."},
		{name: "a reply of the user's kept without its round", told: "Use tabs.", by: s.Store.Answer, unrounded: true, user: "Use tabs."},
		{name: "a reply of kamar's kept without its round", told: "Kamar: in words of before.", by: s.Store.GoOnForKamar, unrounded: true, kamar: "Kamar: in words of before."},
		{name: "conflicts told before kamar kept replies", told: conflicts, kamar: conflicts},
		{name: "somebody, before kamar kept replies", told: "Use spaces.", user: "Use spaces."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task, err := s.Store.Add(store.Task{Source: src, Text: "Greet twice"})
			if err != nil {
				t.Fatal(err)
			}
			end := func(state store.State, r factory.Report) {
				t.Helper()
				raw, _ := json.Marshal(r)
				if err := s.Store.Start(task.ID); err != nil {
					t.Fatal(err)
				}
				if err := s.Store.Finish(task.ID, state, raw, ""); err != nil {
					t.Fatal(err)
				}
			}
			first := factory.Round{Number: 1}
			if tc.by != nil {
				end(store.Done, factory.Report{Rounds: []factory.Round{first}})
				if err := tc.by(task.ID, tc.told); err != nil {
					t.Fatal(err)
				}
			}
			if tc.unrounded {
				if _, err := s.Store.DB().Exec(`UPDATE task_replies SET round = 0 WHERE task = ?`, task.ID); err != nil {
					t.Fatal(err)
				}
			}
			end(store.Done, factory.Report{Rounds: []factory.Round{first, {Number: 2, Told: tc.told}}})
			var v struct {
				Rounds []struct {
					Kamar string `json:"kamar_said"`
					User  string `json:"user_said"`
				} `json:"rounds"`
			}
			callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q}`, task.ID), &v)
			if len(v.Rounds) != 2 || v.Rounds[1].Kamar != tc.kamar || v.Rounds[1].User != tc.user || v.Rounds[0].Kamar+v.Rounds[0].User != "" {
				t.Errorf("the rounds were told %+v, not %q by kamar and %q by the user", v.Rounds, tc.kamar, tc.user)
			}
		})
	}
}

func TestATaskSaysWhatTheUserAskedThatNoAgentHeard(t *testing.T) {
	s, _ := world(t)
	for name, tc := range map[string]struct {
		unheard []string
		want    string
	}{
		"nothing":         {},
		"the user's":      {[]string{"Use tabs.", "And two lines."}, "Use tabs.\n\nAnd two lines."},
		"kamar's":         {[]string{reason.CIFailed.Text() + " #7 failed on commit abc.\n\n- test (failure)"}, ""},
		"of both":         {[]string{reason.BaseBroke.Text() + ".", "Use tabs."}, "Use tabs."},
		"after it is cut": {[]string{store.ComputerBack + "\n\nUse tabs."}, "Use tabs."},
	} {
		task, err := s.Store.Add(store.Task{Source: src, Text: "Greet twice"})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Store.Start(task.ID); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(factory.Report{Unheard: tc.unheard})
		if err := s.Store.Finish(task.ID, store.Failed, raw, "the worktree is gone"); err != nil {
			t.Fatal(err)
		}
		var v struct {
			Unheard string `json:"unheard"`
		}
		callOK(t, s, "get_task", fmt.Sprintf(`{"id":%q}`, task.ID), &v)
		if v.Unheard != tc.want {
			t.Errorf("%s: no agent heard %q, not %q", name, v.Unheard, tc.want)
		}
	}
}
