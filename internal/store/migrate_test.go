package store

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func writeIn(t *testing.T, dir, name, text string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644))
}

// addStep adds a step and records its fingerprint as the test of the store would, and commits both.
func addStep(t *testing.T, repo, name, text string) {
	t.Helper()
	writeIn(t, repo, "migrations/"+name+".sql", text)
	must(t, writeFingerprint(repo, migration{name: name, sql: text}))
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "add "+name)
}

func appliedNames(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM schema_migrations ORDER BY name`)
	must(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		must(t, rows.Scan(&name))
		out = append(out, name)
	}
	return out
}

func hasTable(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var n int
	must(t, db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n))
	return n == 1
}

func TestTwoBranchesThatAddAMigrationEachMergeAndBothApply(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	for _, m := range migrations {
		writeIn(t, repo, "migrations/"+m.name+".sql", m.sql)
		must(t, writeFingerprint(repo, m))
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "the steps of main")

	// Each branch names its step after the time it was written, without looking at the other's: later than any step of
	// main's, whenever this runs.
	const widgets, gadgets = "209912181030-create-widgets", "209912180915-create-gadgets"
	gitIn(t, repo, "checkout", "-q", "-b", "widgets", "main")
	addStep(t, repo, widgets, "\nCREATE TABLE widgets (id TEXT PRIMARY KEY);\nINSERT INTO widgets VALUES ('w1');\n")
	gitIn(t, repo, "checkout", "-q", "-b", "gadgets", "main")
	addStep(t, repo, gadgets, "\nCREATE TABLE gadgets (id TEXT PRIMARY KEY);\n")

	inWidgets := strings.Fields(gitIn(t, repo, "diff", "--name-only", "main...widgets"))
	inGadgets := strings.Fields(gitIn(t, repo, "diff", "--name-only", "main...gadgets"))
	for _, f := range inWidgets {
		if slices.Contains(inGadgets, f) {
			t.Errorf("both branches touch %s", f)
		}
	}
	if len(inWidgets) != 2 || len(inGadgets) != 2 {
		t.Errorf("each branch should add its step and its fingerprint: %v, %v", inWidgets, inGadgets)
	}

	// A database that ran main and the widgets branch, before gadgets was merged.
	gitIn(t, repo, "checkout", "-q", "widgets")
	ranWidgets, err := loadMigrations(os.DirFS(repo))
	must(t, err)
	before, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "before.db"))
	must(t, err)
	defer before.Close()
	must(t, applyMigrations(before, ranWidgets))
	if !hasTable(t, before, "widgets") || hasTable(t, before, "gadgets") {
		t.Fatalf("the widgets branch: %v", appliedNames(t, before))
	}
	if _, err := before.Exec(`INSERT INTO widgets VALUES ('w2')`); err != nil {
		t.Fatal(err)
	}

	gitIn(t, repo, "checkout", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--no-ff", "--no-edit", "widgets")
	gitIn(t, repo, "merge", "-q", "--no-ff", "--no-edit", "gadgets")
	if status := gitIn(t, repo, "status", "--porcelain"); status != "" {
		t.Fatalf("the merge left changes: %s", status)
	}
	merged, err := loadMigrations(os.DirFS(repo))
	must(t, err)
	published, err := readFingerprints(os.DirFS(repo))
	must(t, err)
	if err := checkPublished(merged, published); err != nil {
		t.Fatalf("the steps of the merge against their fingerprints: %v", err)
	}
	if got := merged[len(merged)-2:]; got[0].name != gadgets || got[1].name != widgets {
		t.Fatalf("the last steps of the merge: %v", got)
	}

	must(t, applyMigrations(before, merged))
	if !hasTable(t, before, "gadgets") {
		t.Errorf("the database that had run widgets did not get gadgets: %v", appliedNames(t, before))
	}
	var widgetsKept int
	must(t, before.QueryRow(`SELECT count(*) FROM widgets`).Scan(&widgetsKept))
	if widgetsKept != 2 {
		t.Errorf("widgets ran again or lost its rows: %d rows, want 2", widgetsKept)
	}

	fresh, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "fresh.db"))
	must(t, err)
	defer fresh.Close()
	must(t, applyMigrations(fresh, merged))
	for _, db := range []*sql.DB{before, fresh} {
		got := appliedNames(t, db)
		if len(got) != len(merged) || !slices.Contains(got, widgets) || !slices.Contains(got, gadgets) {
			t.Errorf("applied %d steps, want the %d of the merge: %v", len(got), len(merged), got[max(0, len(got)-3):])
		}
	}
	if strings.Join(schema(t, before), "\n") != strings.Join(schema(t, fresh), "\n") {
		t.Errorf("the schema of the database that had run widgets differs from a new one's")
	}
}

// migrateAsBefore is how the store applied its steps before schema_migrations: in order, counting them in
// PRAGMA user_version.
func migrateAsBefore(t *testing.T, db *sql.DB, steps []migration) {
	t.Helper()
	for i, m := range steps {
		tx, err := db.Begin()
		must(t, err)
		if _, err := tx.Exec(m.sql); err != nil {
			t.Fatalf("step %d: %v", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			t.Fatal(err)
		}
		must(t, tx.Commit())
	}
}

func TestADatabaseOfTheVersionBeforeKeepsItsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	migrateAsBefore(t, db, migrations[:56])
	now := stamp(time.Now())
	if _, err := db.Exec(`INSERT INTO tasks (id, source, text, state, created_at) VALUES ('old1', 'acme/api', 'keep me', 'done', ?)`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO chats (id, title, repo, permission, state, created_at, updated_at) VALUES ('c1', 'a chat', '', 'auto', 'idle', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	must(t, db.Close())

	s, err := Open(path)
	must(t, err)
	got, err := s.Get("old1")
	if err != nil || got.Text != "keep me" || got.State != Done {
		t.Errorf("the task of before: %+v, %v", got, err)
	}
	var title string
	if err := s.db.QueryRow(`SELECT title FROM chats WHERE id = 'c1'`).Scan(&title); err != nil || title != "a chat" {
		t.Errorf("the chat of before: %q, %v", title, err)
	}
	applied := appliedNames(t, s.db)
	if len(applied) != len(migrations) {
		t.Errorf("applied %d steps, want %d", len(applied), len(migrations))
	}
	for _, m := range migrations[:56] {
		if !slices.Contains(applied, m.name) {
			t.Errorf("step %s of before is not taken as applied", m.name)
		}
	}
	fresh, _ := open(t)
	if strings.Join(schema(t, s.db), "\n") != strings.Join(schema(t, fresh.db), "\n") {
		t.Errorf("the schema of the database of before differs from a new one's")
	}

	// A step added after this change applies on it, and opening it again runs nothing.
	next := append(slices.Clone(migrations), migration{name: "202612181200-create-widgets", sql: "CREATE TABLE widgets (id TEXT PRIMARY KEY);"})
	must(t, applyMigrations(s.db, next))
	must(t, applyMigrations(s.db, next))
	if !hasTable(t, s.db, "widgets") || len(appliedNames(t, s.db)) != len(next) {
		t.Errorf("a new step on the database of before: %v", appliedNames(t, s.db)[len(migrations)-1:])
	}
	must(t, s.Close())
	s, err = Open(path)
	must(t, err)
	defer s.Close()
	if got, err := s.Get("old1"); err != nil || got.Text != "keep me" {
		t.Errorf("the task of before after opening it again: %+v, %v", got, err)
	}
}

func TestADatabaseFromANewerKamarIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, len(migrations)+1)); err != nil {
		t.Fatal(err)
	}
	must(t, db.Close())
	if s, err := Open(path); err == nil || !strings.Contains(err.Error(), "newer") {
		if s != nil {
			s.Close()
		}
		t.Fatalf("Open = %v", err)
	}
}
