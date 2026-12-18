package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// fingerprintsDir has a <step>.sha256 for each published step of migrations/, so that two branches that add a step each
// add a file each and touch none in common.
const fingerprintsDir = "testdata/migrations"

const recordMigrations = "KAMAR_RECORD_MIGRATIONS=1 go test ./internal/store -run TestPublishedMigrationsAreNotEdited"

// A new step is named after the time it was written; the four digits are those of the steps of before.
var migrationName = regexp.MustCompile(`^([0-9]{4}|[0-9]{12})-[a-z0-9]+(-[a-z0-9]+)*$`)

func fingerprint(step string) string {
	sum := sha256.Sum256([]byte(step))
	return hex.EncodeToString(sum[:])
}

// readFingerprints reads the fingerprint of each published step, by its name.
func readFingerprints(fsys fs.FS) (map[string]string, error) {
	entries, err := fs.ReadDir(fsys, fingerprintsDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".sha256")
		if e.IsDir() || !ok {
			continue
		}
		text, err := fs.ReadFile(fsys, path.Join(fingerprintsDir, e.Name()))
		if err != nil {
			return nil, err
		}
		out[name] = strings.TrimSpace(string(text))
	}
	return out, nil
}

func writeFingerprint(dir string, m migration) error {
	if err := os.MkdirAll(filepath.Join(dir, fingerprintsDir), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, fingerprintsDir, m.name+".sha256"), []byte(fingerprint(m.sql)+"\n"), 0o644)
}

// unpublished are the steps without a fingerprint.
func unpublished(steps []migration, published map[string]string) []migration {
	var out []migration
	for _, m := range steps {
		if _, ok := published[m.name]; !ok {
			out = append(out, m)
		}
	}
	return out
}

// checkPublished says what is wrong with steps against the fingerprints of the published ones.
func checkPublished(steps []migration, published map[string]string) error {
	byName := map[string]string{}
	for _, m := range steps {
		byName[m.name] = m.sql
	}
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(published)) {
		step, ok := byName[name]
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("step %s is published but no longer in migrations/", name))
		case fingerprint(step) != published[name]:
			problems = append(problems, fmt.Sprintf("step %s changed after it was published", name))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s.\nDatabases that already ran a step never run it again, so editing it leaves them without the change. "+
			"Put the step back as it was and add what you need as a new step, a new file migrations/<YYYYMMDDhhmm>-<what>.sql, "+
			"then record its fingerprint with:\n\t%s\n"+
			"A step that only your branch has, not yet in main, can still change: delete its %s/<step>.sha256 and record it again.",
			strings.Join(problems, "; "), recordMigrations, fingerprintsDir)
	}
	for _, m := range steps {
		if !migrationName.MatchString(m.name) {
			problems = append(problems, fmt.Sprintf("step %s is not named <YYYYMMDDhhmm>-<what>.sql", m.name))
		}
	}
	for _, m := range unpublished(steps, published) {
		if len(strings.SplitN(m.name, "-", 2)[0]) != 12 {
			problems = append(problems, fmt.Sprintf("new step %s is not named <YYYYMMDDhhmm>-<what>.sql", m.name))
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	if missing := unpublished(steps, published); len(missing) > 0 {
		var names []string
		for _, m := range missing {
			names = append(names, m.name)
		}
		return fmt.Errorf("steps %s have no fingerprint in %s; record them with:\n\t%s", strings.Join(names, ", "), fingerprintsDir, recordMigrations)
	}
	return nil
}

func TestPublishedMigrationsAreNotEdited(t *testing.T) {
	published, err := readFingerprints(os.DirFS("."))
	if err != nil {
		t.Fatal(err)
	}
	err = checkPublished(migrations, published)
	missing := unpublished(migrations, published)
	if err != nil && os.Getenv("KAMAR_RECORD_MIGRATIONS") != "" && len(missing) > 0 &&
		checkPublished(slices.DeleteFunc(slices.Clone(migrations), func(m migration) bool { return slices.Contains(missing, m) }), published) == nil {
		// Recording only adds the new steps' fingerprints: a published one never changes here.
		for _, m := range missing {
			if err := writeFingerprint(".", m); err != nil {
				t.Fatal(err)
			}
			t.Logf("recorded the fingerprint of step %s", m.name)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheStepsOfBeforeKeepTheirOrder(t *testing.T) {
	if len(migrations) < 56 {
		t.Fatalf("%d steps, want at least the 56 of before", len(migrations))
	}
	for i, m := range migrations[:56] {
		if want := fmt.Sprintf("%04d-", i+1); !strings.HasPrefix(m.name, want) {
			t.Errorf("step %d is %s, want it to start with %s", i+1, m.name, want)
		}
	}
}

func stepNamed(t *testing.T, name string) migration {
	t.Helper()
	i := slices.IndexFunc(migrations, func(m migration) bool { return m.name == name })
	if i < 0 {
		t.Fatalf("no step %s", name)
	}
	return migrations[i]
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
	edited := slices.Clone(migrations[:18])
	if !strings.Contains(edited[17].sql, added) {
		t.Fatalf("step 18 does not have f06ea8c's task_messages: %s", edited[17].sql)
	}
	before := slices.Clone(edited)
	before[17].sql = strings.Replace(edited[17].sql, added, "", 1)
	published := map[string]string{}
	for _, m := range before {
		published[m.name] = fingerprint(m.sql)
	}
	err := checkPublished(edited, published)
	if err == nil || !strings.Contains(err.Error(), "step 0018-create-task-messages changed") || !strings.Contains(err.Error(), "new step") {
		t.Fatalf("editing step 18 after it was published: %v", err)
	}
	if err := checkPublished(edited[:17], published); err == nil || !strings.Contains(err.Error(), "no longer in migrations/") {
		t.Fatalf("deleting step 18 after it was published: %v", err)
	}
	added2 := append(slices.Clone(before), migration{name: "202612181200-x", sql: "CREATE TABLE x (a TEXT);"})
	if err := checkPublished(added2, published); err == nil || !strings.Contains(err.Error(), "KAMAR_RECORD_MIGRATIONS") {
		t.Fatalf("a new step without a fingerprint: %v", err)
	}
	misnamed := append(slices.Clone(before), migration{name: "0019-x", sql: "CREATE TABLE x (a TEXT);"})
	if err := checkPublished(misnamed, published); err == nil || !strings.Contains(err.Error(), "<YYYYMMDDhhmm>") {
		t.Fatalf("a new step numbered as those of before: %v", err)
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
