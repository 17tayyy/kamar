package queue

import (
	"context"
	"path/filepath"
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
