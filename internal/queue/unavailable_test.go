package queue

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// A task Claude Code cannot run, as it is not installed or not signed in, is not done nor failed: it needs the user,
// with why in kamar's own words, as the inbox shows it.
func TestATaskClaudeCodeCannotRunWaitsForTheUser(t *testing.T) {
	for _, c := range []struct {
		name string
		f    func(t *testing.T) (*store.Store, factory.Factory)
		want error
	}{
		{"not installed", func(t *testing.T) (*store.Store, factory.Factory) {
			s, f := setup(t, "")
			f.Runner.Binary = filepath.Join(t.TempDir(), "claude")
			return s, f
		}, agent.ErrNotInstalled},
		{"not signed in", func(t *testing.T) (*store.Store, factory.Factory) {
			return setup(t, `echo '{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login","session_id":"s","num_turns":1}'; exit 0`)
		}, agent.ErrSignedOut},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, f := c.f(t)
			e := Exec{Store: s, Factory: f}
			task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt"})
			if err := s.Start(task.ID); err != nil {
				t.Fatal(err)
			}
			r, err := e.Run(context.Background(), task, nil)
			if err != nil {
				t.Fatal(err)
			}
			if r.Done() || !r.NeedsHuman || r.Why != c.want.Error() {
				t.Errorf("report: done %v, needs a human %v, why %q", r.Done(), r.NeedsHuman, r.Why)
			}
			got, _ := s.Get(task.ID)
			if got.State != store.NeedsHuman || got.Error != c.want.Error() {
				t.Errorf("task: %s, %q", got.State, got.Error)
			}
		})
	}
}

// Once the user fixes Claude Code, a task it stopped goes on: from nothing, as it ran no agent, in its own worktree,
// with what the user said; or, when an earlier round left a session, in that session.
func TestATaskClaudeCodeStoppedGoesOnOnceFixed(t *testing.T) {
	const signedOut = `echo '{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login","session_id":"gone","num_turns":1}'; exit 0`
	for _, c := range []struct {
		name string
		// broken is what claude does while it is not fixed, after the rounds before, which work.
		broken string
		before int
		// older is how a kamar of before said why it stopped, when the task is one it left.
		older string
	}{
		{"not installed", "", 0, ""},
		{"not signed in", signedOut, 0, ""},
		{"signed out after a round", signedOut, 1, ""},
		{"not installed, said in other words", "", 0, "Claude Code is not installed: install it and try again"},
		{"not signed in, said in other words", signedOut, 0, "Claude Code is not signed in: sign in and try again"},
	} {
		t.Run(c.name, func(t *testing.T) {
			state := t.TempDir()
			// The agent asks first when a round comes before, so that the task stops with a session and goes on.
			s, f := setup(t, `printf '%s\n' "$*" >> "`+state+`/args"
if [ -f "`+state+`/broken" ]; then :; `+c.broken+`
fi
if [ ! -f "`+state+`/asked" ] && [ -f "`+state+`/ask" ]; then touch "`+state+`/asked"
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"Looked.\nQUESTION FOR THE USER\nA or B?","session_id":"first"}'; exit 0; fi
echo hi > done.txt`)
			fixed := f.Runner.Binary
			if c.before > 0 {
				touch(t, state+"/ask")
			}
			e := Exec{Store: s, Factory: f}
			task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt"})
			s.Start(task.ID)
			run := func(task store.Task) store.Task {
				t.Helper()
				if _, err := e.Run(context.Background(), task, nil); err != nil {
					t.Fatal(err)
				}
				got, _ := s.Get(task.ID)
				return got
			}
			claim := func() store.Task {
				t.Helper()
				again, ok, err := s.Claim()
				if err != nil || !ok {
					t.Fatalf("Claim = %v, %v", ok, err)
				}
				return again
			}
			if c.before > 0 {
				if got := run(task); got.State != store.Waiting {
					t.Fatalf("the round before: %s", got.State)
				}
				if err := s.Answer(task.ID, "B"); err != nil {
					t.Fatal(err)
				}
				task = claim()
			}
			if c.broken == "" {
				e.Factory.Runner.Binary = filepath.Join(t.TempDir(), "claude")
			} else {
				touch(t, state+"/broken")
			}
			if got := run(task); got.State != store.NeedsHuman || !agent.Said(got.Error) {
				t.Fatalf("stopped by Claude Code: %s, %q", got.State, got.Error)
			}
			if c.older != "" {
				// As a kamar that said how to fix it in other words left it.
				got, _ := s.Get(task.ID)
				var r factory.Report
				if err := json.Unmarshal(got.Report, &r); err != nil {
					t.Fatal(err)
				}
				r.Why = c.older
				data, _ := json.Marshal(r)
				if ok, err := s.Leave(task.ID, store.NeedsHuman, data, c.older); !ok || err != nil {
					t.Fatalf("Leave = %v, %v", ok, err)
				}
			}

			e.Factory.Runner.Binary = fixed
			os.Remove(state + "/broken")
			if err := s.Answer(task.ID, "Claude Code works now"); err != nil {
				t.Fatal(err)
			}
			got := run(claim())
			var r factory.Report
			if err := json.Unmarshal(got.Report, &r); err != nil {
				t.Fatal(err)
			}
			if got.State != store.Done || got.Error != "" || len(r.Rounds) != c.before+1 || r.Last().Told != "Claude Code works now" {
				t.Fatalf("after fixing Claude Code: %s %q, rounds %+v", got.State, got.Error, r.Rounds)
			}
			args, _ := os.ReadFile(state + "/args")
			resumed := strings.Contains(string(args), "--resume first")
			if c.before > 0 != resumed || strings.Contains(string(args), "--resume gone") {
				t.Errorf("the agent went on in the wrong session:\n%s", args)
			}
		})
	}
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// When Claude Code signs out after the task's agent did its round, at the review, the round is kept, with what it
// changed, and once the user signs in the agent goes on in that round's session.
func TestATaskSignedOutAtTheReviewKeepsItsRound(t *testing.T) {
	state := t.TempDir()
	s, f := setup(t, `printf '%s\n' "$*" >> "`+state+`/args"
case " $* " in *" --json-schema "*) if [ -f "`+state+`/broken" ]; then
echo '{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login","session_id":"gone","num_turns":1}'; exit 0; fi
echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"r","structured_output":{"summary":"Looks right.","findings":[]}}'; exit 0 ;;
*) echo hi >> done.txt ;; esac`)
	touch(t, state+"/broken")
	f.Review = true
	e := Exec{Store: s, Factory: f}
	task, _ := s.Add(store.Task{Source: source(t), Text: "Add done.txt"})
	s.Start(task.ID)
	if _, err := e.Run(context.Background(), task, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(task.ID)
	var r factory.Report
	json.Unmarshal(got.Report, &r)
	if got.State != store.NeedsHuman || got.Error != agent.ErrSignedOut.Error() || len(r.Rounds) != 1 || len(r.Rounds[0].Changes) == 0 || r.Rounds[0].Agent.SessionID != "s" ||
		r.Rounds[0].Review != nil {
		t.Fatalf("signed out at the review: %s %q, rounds %+v", got.State, got.Error, r.Rounds)
	}

	os.Remove(state + "/broken")
	if err := s.Answer(task.ID, "I signed in"); err != nil {
		t.Fatal(err)
	}
	again, ok, err := s.Claim()
	if err != nil || !ok {
		t.Fatalf("Claim = %v, %v", ok, err)
	}
	if _, err := e.Run(context.Background(), again, nil); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(task.ID)
	r = factory.Report{}
	json.Unmarshal(got.Report, &r)
	if got.State != store.Done || len(r.Rounds) != 2 || r.Rounds[0].Number != 1 || len(r.Rounds[0].Changes) == 0 || r.Rounds[1].Number != 2 || r.Rounds[1].Told != "I signed in" {
		t.Fatalf("after signing in: %s %q, rounds %+v", got.State, got.Error, r.Rounds)
	}
	if args, _ := os.ReadFile(state + "/args"); !strings.Contains(string(args), "--resume s") || strings.Contains(string(args), "--resume gone") {
		t.Errorf("the agent did not go on in its round's session:\n%s", args)
	}
}
