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

// misnamed says whether a step's name breaks the rule; a new one cannot take the four digits of the steps of before.
func misnamed(m migration, isNew bool) bool {
	if !migrationName.MatchString(m.name) {
		return true
	}
	return isNew && len(strings.SplitN(m.name, "-", 2)[0]) != 12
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
		_, known := published[m.name]
		if misnamed(m, !known) {
			problems = append(problems, fmt.Sprintf("step %s is not named <YYYYMMDDhhmm>-<what>.sql", m.name))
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

// toRecord gives the steps whose fingerprints KAMAR_RECORD_MIGRATIONS may record: only new ones, well named, when every
// published step is as it was.
func toRecord(steps []migration, published map[string]string) ([]migration, error) {
	missing := unpublished(steps, published)
	rest := slices.DeleteFunc(slices.Clone(steps), func(m migration) bool { return slices.Contains(missing, m) })
	if err := checkPublished(rest, published); err != nil {
		return nil, err
	}
	for _, m := range missing {
		if misnamed(m, true) {
			return nil, fmt.Errorf("new step %s is not named <YYYYMMDDhhmm>-<what>.sql: rename it before recording its fingerprint", m.name)
		}
	}
	return missing, nil
}

func TestPublishedMigrationsAreNotEdited(t *testing.T) {
	published, err := readFingerprints(os.DirFS("."))
	if err != nil {
		t.Fatal(err)
	}
	err = checkPublished(migrations, published)
	if err != nil && os.Getenv("KAMAR_RECORD_MIGRATIONS") != "" {
		missing, err := toRecord(migrations, published)
		if err != nil {
			t.Fatal(err)
		}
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

func TestRecordingTakesOnlyWellNamedNewSteps(t *testing.T) {
	before := slices.Clone(migrations[:18])
	published := map[string]string{}
	for _, m := range before {
		published[m.name] = fingerprint(m.sql)
	}
	fresh := migration{name: "202612181200-create-x", sql: "CREATE TABLE x (a TEXT);"}
	if got, err := toRecord(append(slices.Clone(before), fresh), published); err != nil || len(got) != 1 || got[0] != fresh {
		t.Errorf("a well named new step: %v, %v", got, err)
	}
	for _, step := range []migration{{name: "0019-create-x", sql: fresh.sql}, {name: "create-x", sql: fresh.sql}, {name: "202612181200_Create", sql: fresh.sql}} {
		if got, err := toRecord(append(slices.Clone(before), step), published); err == nil || !strings.Contains(err.Error(), "<YYYYMMDDhhmm>") {
			t.Errorf("new step %s: recorded %v, %v", step.name, got, err)
		}
	}
	// A published step edited after its fingerprint was deleted is a new one by the four digits of before.
	edited := slices.Clone(before)
	edited[17].sql += "\nCREATE TABLE y (a TEXT);"
	delete(published, edited[17].name)
	if got, err := toRecord(edited, published); err == nil || !strings.Contains(err.Error(), edited[17].name) {
		t.Errorf("step 18 edited without its fingerprint: recorded %v, %v", got, err)
	}
	published[edited[17].name] = fingerprint(before[17].sql)
	if got, err := toRecord(append(edited, fresh), published); err == nil || !strings.Contains(err.Error(), "changed after it was published") {
		t.Errorf("a new step beside an edited published one: recorded %v, %v", got, err)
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

func TestTheTasksOfBeforeGivenGatesByHandKeepThem(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "kamar.db"))
	must(t, err)
	defer db.Close()
	at := slices.IndexFunc(migrations, func(m migration) bool { return strings.HasSuffix(m.name, "-alter-tasks-own-gates") })
	must(t, applyMigrations(db, migrations[:at]))
	_, err = db.Exec(`UPDATE schema_migrations SET applied_at = '2026-12-10T12:00:00Z' WHERE name = '0053-alter-tasks-placed'`)
	must(t, err)
	const before, since, mine = "2026-12-09T10:00:00Z", "2026-12-11T10:00:00Z", `[{"Name":"mine","Command":"true"}]`
	cases := []struct {
		id, created, gates, column string
		value                      any
		want                       bool
	}{
		{"by hand", since, mine, "text", "", true},
		{"with none", since, "[]", "text", "", false},
		{"placed", since, mine, "placed", 1, false},
		{"of an issue", since, mine, "issue", "ENG-1", false},
		{"of a proposal", since, mine, "proposal", "p1", false},
		{"scheduled", since, mine, "schedule", "s1", false},
		{"of a guard", since, mine, "guard", "g1", false},
		{"of a chat", since, mine, "chat", "c1", false},
		{"before placed", before, mine, "text", "", false},
	}
	for _, c := range cases {
		_, err := db.Exec(`INSERT INTO tasks (id, source, text, state, created_at, gates) VALUES (?, 'acme/api', '', 'backlog', ?, ?)`, c.id, c.created, c.gates)
		must(t, err)
		_, err = db.Exec(`UPDATE tasks SET `+c.column+` = ? WHERE id = ?`, c.value, c.id)
		must(t, err)
	}
	must(t, applyMigrations(db, migrations))
	for _, c := range cases {
		var own bool
		must(t, db.QueryRow(`SELECT own_gates FROM tasks WHERE id = ?`, c.id).Scan(&own))
		if own != c.want {
			t.Errorf("the task %s has gates of its own: %v", c.id, own)
		}
	}
}

func TestMakingTheTableOfTasksAnewForTheirGatesLosesNothing(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "kamar.db"))
	must(t, err)
	defer db.Close()
	at := slices.IndexFunc(migrations, func(m migration) bool { return strings.HasSuffix(m.name, "-alter-tasks-own-gates") })
	must(t, applyMigrations(db, migrations[:at]))
	columnsOf := func() []string {
		names, err := many(db, `SELECT name FROM pragma_table_info('tasks') WHERE name != 'own_gates' ORDER BY cid`, func(row scanner) (string, error) {
			var n string
			return n, row.Scan(&n)
		})
		must(t, err)
		return names
	}
	names := columnsOf()
	values := make([]string, len(names))
	for i, n := range names {
		values[i] = fmt.Sprintf("'%d'", i+1)
		if n == "report" {
			values[i] = `'{"Why":"it stopped","Rounds":[{"Tried":true}]}'`
		}
	}
	_, err = db.Exec(`INSERT INTO tasks (rowid, ` + strings.Join(names, ", ") + `) VALUES (7, ` + strings.Join(values, ", ") + `)`)
	must(t, err)
	// kept is the row of the task with each column's name, its outline, and the indexes and triggers of the table.
	kept := func() []string {
		pairs := make([]string, len(names))
		for i, n := range names {
			pairs[i] = "'" + n + "=' || " + n
		}
		out, err := many(db, `SELECT rowid || ' ' || `+strings.Join(pairs, " || ' ' || ")+` FROM tasks
			UNION ALL SELECT task || ' ' || outline FROM task_outlines
			UNION ALL SELECT sql FROM (SELECT sql FROM sqlite_schema WHERE tbl_name = 'tasks' AND type IN ('index', 'trigger') AND sql != '' ORDER BY name)`,
			func(row scanner) (string, error) {
				var s string
				return s, row.Scan(&s)
			})
		must(t, err)
		return out
	}
	before := kept()
	if len(before) < 8 {
		t.Fatalf("a task, its outline, three indexes and three triggers: %q", before)
	}
	must(t, applyMigrations(db, migrations[:at+1]))
	if got := columnsOf(); !slices.Equal(got, names) {
		t.Errorf("the columns are %v, want %v", got, names)
	}
	if after := kept(); !slices.Equal(after, before) {
		t.Errorf("the table has\n%s\nwant\n%s", strings.Join(after, "\n"), strings.Join(before, "\n"))
	}
}

func TestWhatTheUserSaidBeforeIsKnownToHaveHeldWhenItDid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	at := slices.IndexFunc(migrations, func(m migration) bool { return strings.HasSuffix(m.name, "-create-note-held") })
	must(t, applyMigrations(db, migrations[:at]))
	for i, v := range [][3]string{
		{"a", "a0", "push"}, {"a", "a1", "correct:1"}, {"a", "a0", "undo:1"}, {"a", "a1", "undo:2"}, {"a", "a2", "push"}, // 1 to 5: undone, and back.
		{"b", "b0", "push"}, {"b", "b1", "correct:2"}, {"b", "b2", "correct:3"}, {"b", "b3", "push"}, // 6 to 9: two, one after the other.
		{"c", "c0", "push"}, {"c", "c1", "correct:4"}, {"d", "c1", "move:1"}, {"c", "", "move:1"}, {"d", "c2", "push"}, // 10 to 14: taken elsewhere.
		{"e", "e0", "push"}, {"e", "e1", "correct:5"}, {"e", "e0", "undo:3"}, {"e", "e2", "push"}, // 15 to 18: undone.
		{"f", "f0", "push"}, {"f", "f1", "correct:6"}, {"g", "f1", "rename:1"}, {"f", "", "rename:1"}, {"g", "g1", "correct:7"}, // 19 to 23: one, and another where it went.
		{"h", "h0", "push"}, {"h", "h1", "correct:8"}, {"i", "h1", "move:2"}, {"h", "", "move:2"}, {"j", "j1", "push"}, {"i", "", "remove"}, {"j", "j2", "push"}, // 24 to 30: by two places, the last one a computer's.
		{"k", "k0", "push"}, {"k", "k1", "correct:9"}, {"k", "", "remove"}, {"k", "k1", "push"}, // 31 to 34: gone and back.
		{"l", "l0", "push"}, {"l", "l1", "correct:10"}, {"l", "l2", "push"}, {"l", "l3", "push"}, // 35 to 38: ended at 37, as something else was decided.
		{"m", "l3", "move:3"}, {"l", "", "move:3"}, {"m", "m1", "push"}, // 39 to 41: and taken elsewhere after.
		{"n", "n0", "push"}, {"n", "n1", "correct:11"}, {"n", "n2", "correct:12"}, {"n", "n3", "push"}, {"n", "n4", "push"}, {"n", "n1", "push"}, {"n", "n0", "push"}, // 42 to 48: two, the last one ended so at 45.
	} {
		at := i + 1
		if v[2] == "remove" {
			at-- // A computer that moves a note writes it and removes it at once.
		}
		_, err := db.Exec(`INSERT INTO brain_history (seq, path, sha, content, at, op) VALUES (?, ?, ?, '', ?, ?)`, i+1, v[0], v[1], fmt.Sprintf("%02d", at), v[2])
		must(t, err)
	}
	for i, w := range []struct {
		path, origin, before, op, ended string
		said, replaces                  int
	}{
		{"a", "a", "a0", "correct:1", "", 4, 0},
		{"b", "b", "b0", "correct:2", "then", 7, 0}, {"b", "b", "b1", "correct:3", "", 8, 2},
		{"d", "c", "c0", "correct:4", "", 11, 0},
		{"e", "e", "e0", "correct:5", "then", 16, 0},
		{"g", "f", "f0", "correct:6", "then", 20, 0}, {"g", "g", "f1", "correct:7", "", 23, 6},
		{"j", "h", "h0", "correct:8", "", 25, 0},
		{"k", "k", "k0", "correct:9", "", 32, 0},
		{"l", "l", "l0", "correct:10", "37", 36, 0},
		{"n", "n", "n0", "correct:11", "44", 43, 0}, {"n", "n", "n1", "correct:12", "45", 44, 11},
	} {
		_, err := db.Exec(`INSERT INTO note_words (id, path, origin, kind, at, before, before_sha, op, said_seq, replaces, ended) VALUES (?, ?, ?, 'corrected', '', '', ?, ?, ?, ?, ?)`,
			i+1, w.path, w.origin, w.before, w.op, w.said, w.replaces, w.ended)
		must(t, err)
	}
	must(t, db.Close())

	s, err := Open(path)
	must(t, err)
	defer s.Close()
	held := []int64{0, 1, 0, 1, 1, 0, 2, 3, 3, 0, 4, 4, 0, 4, 0, 5, 0, 0, 0, 6, 6, 0, 7, 0, 8, 8, 0, 8, 0, 8, 0, 9, 9, 9,
		0, 10, 0, 0, 0, 0, 0, 0, 11, 12, 0, 0, 0, 0}
	for i, want := range held {
		v, err := s.BrainVersion(int64(i + 1))
		must(t, err)
		if got, err := s.WordsAt(v.Path, v.Seq); err != nil || got != want {
			t.Errorf("at the version %d, of %s, what held is %d, want %d: %v", v.Seq, v.Path, got, want, err)
		}
	}
}
