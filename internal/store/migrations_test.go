package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const fingerprintsFile = "testdata/migrations.sha256"

func fingerprint(step string) string {
	sum := sha256.Sum256([]byte(step))
	return hex.EncodeToString(sum[:])
}

// readFingerprints reads one "<step> <sha256>" line per published step, steps counted from 1.
func readFingerprints(text string) ([]string, error) {
	var out []string
	for i, line := range strings.Split(strings.TrimSpace(text), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		n, sum, ok := strings.Cut(line, " ")
		if step, err := strconv.Atoi(n); !ok || err != nil || step != len(out)+1 {
			return nil, fmt.Errorf("%s:%d: want %q", fingerprintsFile, i+1, fmt.Sprintf("%d <sha256>", len(out)+1))
		}
		out = append(out, strings.TrimSpace(sum))
	}
	return out, nil
}

func writeFingerprints(steps []string) string {
	var b strings.Builder
	for i, step := range steps {
		fmt.Fprintf(&b, "%d %s\n", i+1, fingerprint(step))
	}
	return b.String()
}

// checkPublished says what is wrong with steps against the fingerprints of the published ones.
func checkPublished(steps, published []string) error {
	var problems []string
	for i, sum := range published {
		switch {
		case i >= len(steps):
			problems = append(problems, fmt.Sprintf("step %d is published but no longer in migrations", i+1))
		case fingerprint(steps[i]) != sum:
			problems = append(problems, fmt.Sprintf("step %d changed after it was published", i+1))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s.\nDatabases that already ran a step never run it again, so editing it leaves them without the change. "+
			"Put the step back as it was and add what you need as a new step at the end of migrations, "+
			"then record its fingerprint with:\n\tKAMAR_RECORD_MIGRATIONS=1 go test ./internal/store -run TestPublishedMigrationsAreNotEdited",
			strings.Join(problems, "; "))
	}
	if len(steps) > len(published) {
		return fmt.Errorf("steps %d to %d have no fingerprint in %s; record them with:\n\tKAMAR_RECORD_MIGRATIONS=1 go test ./internal/store -run TestPublishedMigrationsAreNotEdited",
			len(published)+1, len(steps), fingerprintsFile)
	}
	return nil
}

func TestPublishedMigrationsAreNotEdited(t *testing.T) {
	text, err := os.ReadFile(fingerprintsFile)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	published, err := readFingerprints(string(text))
	if err != nil {
		t.Fatal(err)
	}
	err = checkPublished(migrations, published)
	if err != nil && os.Getenv("KAMAR_RECORD_MIGRATIONS") != "" && len(migrations) > len(published) &&
		checkPublished(migrations[:len(published)], published) == nil {
		// Recording only adds the new steps' fingerprints: a published one never changes here.
		if err := os.MkdirAll(filepath.Dir(fingerprintsFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fingerprintsFile, []byte(writeFingerprints(migrations)), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("recorded the fingerprints of steps %d to %d", len(published)+1, len(migrations))
		return
	}
	if err != nil {
		t.Fatal(err)
	}
}

// The step 8e451db published, which f06ea8c edited to add task_messages: the edit must not pass.
func TestEditingAPublishedMigrationFails(t *testing.T) {
	const added = `CREATE TABLE task_messages (
	seq       INTEGER PRIMARY KEY AUTOINCREMENT,
	task      TEXT NOT NULL,
	text      TEXT NOT NULL,
	at        TEXT NOT NULL,
	delivered TEXT NOT NULL DEFAULT ''
);
CREATE INDEX task_messages_task ON task_messages(task, seq);
`
	edited := migrations[:18]
	if !strings.Contains(edited[17], added) {
		t.Fatalf("step 18 does not have f06ea8c's task_messages: %s", edited[17])
	}
	before := append([]string(nil), edited...)
	before[17] = strings.Replace(edited[17], added, "", 1)
	published, err := readFingerprints(writeFingerprints(before))
	if err != nil {
		t.Fatal(err)
	}
	err = checkPublished(edited, published)
	if err == nil || !strings.Contains(err.Error(), "step 18 changed") || !strings.Contains(err.Error(), "new step at the end") {
		t.Fatalf("editing step 18 after it was published: %v", err)
	}
	if err := checkPublished(append(before, "CREATE TABLE x (a TEXT);"), published); err == nil || !strings.Contains(err.Error(), "KAMAR_RECORD_MIGRATIONS") {
		t.Fatalf("a new step without a fingerprint: %v", err)
	}
}

func schema(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT type, name, coalesce(sql, '') FROM sqlite_master WHERE name NOT LIKE 'sqlite_%' ORDER BY type, name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kind, name, text string
		if err := rows.Scan(&kind, &name, &text); err != nil {
			t.Fatal(err)
		}
		out = append(out, kind+" "+name+": "+strings.Join(strings.Fields(text), " "))
	}
	return out
}

// The server ran step 18 as 8e451db published it, before f06ea8c added task_messages to it, and then every step to 26.
func TestTheServersDatabaseGetsTaskMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateTo(db, 26); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE task_messages`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO tasks (id, source, text, state, created_at, started_at) VALUES ('old1', 'a', 'x', 'running', ?, ?)`,
		stamp(time.Now()), stamp(time.Now())); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	fresh, _ := open(t)
	got, want := schema(t, s.db), schema(t, fresh.db)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the server's database after migrating:\n%s\n\na new one:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if _, err := s.SayToTask("old1", "use the new table"); err != nil {
		t.Fatalf("SayToTask: %v", err)
	}
	if said, err := s.MessageCounts(); err != nil || said["old1"] != 1 {
		t.Errorf("MessageCounts = %v, %v", said, err)
	}
	if _, err := s.Replies(); err != nil {
		t.Errorf("Replies: %v", err)
	}
	if _, _, err := s.Merges(); err != nil {
		t.Errorf("Merges: %v", err)
	}
	if got, err := s.TakeMessages("old1"); err != nil || len(got) != 1 {
		t.Errorf("TakeMessages = %v, %v", got, err)
	}
}
