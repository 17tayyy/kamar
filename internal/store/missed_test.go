package store

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestProposalsThatLackedAnIssueBeforeTheUpdateDoNotComeBackByThemselves(t *testing.T) {
	at := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+at)
	must(t, err)
	n := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "202701021200-alter-proposals-missed" })
	must(t, applyMigrations(db, migrations[:n]))
	now := stamp(time.Now())
	if _, err := db.Exec(`INSERT INTO proposals (id, conversation, why, items, state, created_at, decided_at) VALUES ('old1', '', 'w', ?, 'approved', ?, ?)`,
		`[{"kind":"issue","title":"One","kept":true,"made":{"state":"failed"}},{"kind":"issue","title":"Two","kept":true,"made":{"state":"unsure"}}]`, now, now); err != nil {
		t.Fatal(err)
	}
	must(t, db.Close())

	s, err := Open(at)
	must(t, err)
	defer s.Close()
	p, err := s.GetProposal("old1")
	must(t, err)
	missing, err := s.MissingIssues()
	must(t, err)
	if p.Back() || len(missing) != 0 || len(p.Items) != 2 {
		t.Fatalf("after the update %+v waits again: %+v", p, missing)
	}
	// The user tries one of them again, and it fails.
	for _, state := range []string{IssueWaits, IssueCreating, IssueFailed} {
		if p, _, err = s.ChangeItem("old1", 0, func(it *Item) bool { it.Made = &IssueMade{State: state}; return true }); err != nil {
			t.Fatal(err)
		}
		if p.Back() != (state == IssueFailed) {
			t.Errorf("with the issue %s it waits: %v", state, p.Back())
		}
	}
	if missing, err = s.MissingIssues(); err != nil || len(missing) != 1 {
		t.Errorf("once it fails again what is missing is %+v, %v", missing, err)
	}
}
