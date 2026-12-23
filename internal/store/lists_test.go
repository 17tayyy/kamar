package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// aReport is a report whose texts that no list shows are all "At length.".
const aReport = `{"Why":"it stopped","Description":"At length.","Log":[{"sha":"abc","subject":"At length."}],` +
	`"Decision":{"question":"Go on?","options":[{"label":"Yes","effect":"it goes on","do":"go_on","say":"At length."}],"recommended":1},` +
	`"Rounds":[{"Number":1,"Log":"At length.","Unproven":["At length."],"Proofs":[{"point":"At length.","not_done":"At length."}]},` +
	`{"Number":2,"Left":["At length."],"Review":{"summary":"Good","findings":[{"severity":"minor","problem":"At length."}]}}]}`

// within fails when do does not end soon, as when it waits for what only ends after it.
func within(t *testing.T, what string, do func() error) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- do() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("%s waits for the read", what)
	}
}

func TestALongReadHoldsUpNeitherTheHandingOutOfWorkNorAnotherRead(t *testing.T) {
	s, _ := open(t)
	d := computers(t, s, "desk")
	ended, _ := s.Add(Task{Source: "/src/demo", Text: "one"})
	must(t, s.Start(ended.ID))
	must(t, s.Finish(ended.ID, Done, json.RawMessage(aReport), ""))
	waits, _ := s.Add(Task{Source: "/src/demo", Text: "two", Machine: "desk"})

	reads := 0
	stop := errors.New("enough")
	err := s.EachSince(time.Time{}, func(Task) error {
		// The read is open until this returns.
		reads++
		within(t, "handing out work", func() error {
			got, ok, err := s.ClaimFor("desk", d["desk"])
			if err == nil && (!ok || got.ID != waits.ID) {
				err = errors.New("the desk got no work")
			}
			return err
		})
		within(t, "a list", func() error { _, err := s.List(10); return err })
		within(t, "another long read", func() error { return s.EachSince(time.Time{}, func(Task) error { return nil }) })
		return stop
	})
	if !errors.Is(err, stop) || reads != 1 {
		t.Errorf("the long read made %d reads: %v", reads, err)
	}
	if got, _ := s.Get(waits.ID); got.State != Running {
		t.Errorf("the task handed out is %s", got.State)
	}
}

func TestTheListsOfTasksDoNotReadTheReports(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one", Issue: "ENG-1", Chat: "c1"})
	must(t, s.Start(task.ID))
	must(t, s.Finish(task.ID, Done, json.RawMessage(aReport), ""))
	if _, err := s.db.Exec(`ALTER TABLE tasks RENAME COLUMN report TO gone`); err != nil {
		t.Fatal(err)
	}
	one := func(ts []Task, err error) (Task, error) {
		if err != nil || len(ts) != 1 {
			return Task{}, errors.Join(err, errors.New("the task is not in the list"))
		}
		return ts[0], nil
	}
	for name, list := range map[string]func() (Task, error){
		"List":          func() (Task, error) { return one(s.List(10)) },
		"TasksOfChat":   func() (Task, error) { return one(s.TasksOfChat("c1")) },
		"Happening":     func() (Task, error) { return one(s.Happening(time.Time{}, 10)) },
		"OnBoard":       func() (Task, error) { return one(s.OnBoard(time.Time{})) },
		"FinishedSince": func() (Task, error) { return one(s.FinishedSince(time.Time{})) },
		"Glance":        func() (Task, error) { return s.Glance(task.ID) },
		"ForIssue":      func() (Task, error) { got, _, err := s.ForIssue("ENG-1"); return got, err },
	} {
		got, err := list()
		if err != nil {
			t.Errorf("%s reads the reports: %v", name, err)
		} else if got.ID != task.ID || got.Report != nil || !strings.Contains(string(got.Outline), `"it stopped"`) || strings.Contains(string(got.Outline), "At length") {
			t.Errorf("%s gives %s with the report %q and the outline %q", name, got.ID, got.Report, got.Outline)
		}
	}
	for name, list := range map[string]func() ([]Task, error){
		"Running": s.Running, "Backlog": s.Backlog, "Asking": s.Asking, "QueuedForAny": s.QueuedForAny, "NeedingPersonWithPull": s.NeedingPersonWithPull,
		"DemotedSince": func() ([]Task, error) { return s.DemotedSince(time.Time{}) },
		"QueuedWith":   func() ([]Task, error) { return s.QueuedWith("x") },
	} {
		if _, err := list(); err != nil {
			t.Errorf("%s reads the reports: %v", name, err)
		}
	}
}

// TestTheReportIsTheLastColumn keeps the lists from reading the reports to reach a column after them. A step that adds
// a column to tasks has to make the table anew with report last, as 202612220440-alter-tasks-outline.sql does, with its
// indexes and its triggers.
func TestTheReportIsTheLastColumn(t *testing.T) {
	s, _ := open(t)
	names, err := many(s.read, `SELECT name FROM pragma_table_info('tasks') ORDER BY cid`, func(row scanner) (string, error) {
		var n string
		return n, row.Scan(&n)
	})
	must(t, err)
	if len(names) == 0 || names[len(names)-1] != "report" {
		t.Errorf("SQLite reads the whole report to reach the columns after it: %v", names)
	}
}

func TestTheOutlineFollowsTheReport(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "/src/demo", Text: "one"})
	outline := func(step, want string) {
		t.Helper()
		got, err := s.Glance(task.ID)
		must(t, err)
		var o struct {
			Why    string
			Rounds []struct{}
		}
		if want == "" {
			if len(got.Outline) != 0 {
				t.Errorf("%s: the outline is %s", step, got.Outline)
			}
			return
		}
		if err := json.Unmarshal(got.Outline, &o); err != nil || o.Why != want {
			t.Errorf("%s: the outline is %q, %v", step, got.Outline, err)
		}
	}
	outline("added", "")
	must(t, s.Start(task.ID))
	must(t, s.Progress(task.ID, json.RawMessage(`{"Why":"so far"}`)))
	outline("while it runs", "so far")
	must(t, s.Finish(task.ID, NeedsHuman, json.RawMessage(aReport), ""))
	outline("ended", "it stopped")
	must(t, s.SetPRText(task.ID, "At length."))
	outline("published", "it stopped")
	if ok, err := s.Settle(task.ID, NeedsHuman, json.RawMessage(`{"Why":"merged"}`)); err != nil || !ok {
		t.Fatal(ok, err)
	}
	outline("settled", "merged")
	for _, broken := range []string{`{"Why":`, `[]`, `"x"`, ``} {
		if _, err := s.db.Exec(`UPDATE tasks SET report = ? WHERE id = ?`, broken, task.ID); err != nil {
			t.Fatal(err)
		}
		outline("with the report "+broken, "")
	}
	if _, err := s.db.Exec(`UPDATE tasks SET report = ? WHERE id = ?`, aReport, task.ID); err != nil {
		t.Fatal(err)
	}
	outline("whole again", "it stopped")
	must(t, s.Delete(task.ID))
	var left int
	must(t, s.read.QueryRow(`SELECT count(*) FROM task_outlines`).Scan(&left))
	if left != 0 {
		t.Errorf("a task removed leaves %d outlines", left)
	}
}

func TestTheTasksOfBeforeTheOutlinesKeepTheirReportsAndOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.db")
	db, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "202612220440-alter-tasks-outline" })
	must(t, migrateTo(db, at))
	// Two of the same second, whose order is that of their rows.
	for _, id := range []string{"b", "gone", "a"} {
		if _, err := db.Exec(`INSERT INTO tasks (id, source, text, state, created_at, report, machine, moved_at, edited) VALUES (?, '/src/demo', 'x', 'done', '2026-12-01T10:00:00Z', ?, 'desk', 'm', 'e')`,
			id, aReport); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`DELETE FROM tasks WHERE id = 'gone'`)
	must(t, err)
	must(t, db.Close())

	s, err := Open(path)
	must(t, err)
	defer s.Close()
	ts, err := s.List(10)
	must(t, err)
	if len(ts) != 2 || ts[0].ID != "a" || ts[1].ID != "b" || ts[0].Machine != "desk" || !strings.Contains(string(ts[0].Outline), "it stopped") {
		t.Errorf("the tasks of before: %+v", ts)
	}
	if got, err := s.Get("b"); err != nil || string(got.Report) != aReport {
		t.Errorf("the report of before is %q, %v", got.Report, err)
	}
	var row int
	var moved, edited string
	must(t, s.read.QueryRow(`SELECT rowid, moved_at, edited FROM tasks WHERE id = 'a'`).Scan(&row, &moved, &edited))
	if row != 3 || moved != "m" || edited != "e" {
		t.Errorf("the row of before is %d with %q and %q", row, moved, edited)
	}
}

func TestTheOutlineAndTheLiveChangesKeepTheLines(t *testing.T) {
	const report = `{"Changes":[{"path":"a.go","additions":5,"deletions":1,"patch":"At length."},{"path":"b.go","additions":2}]}`
	const live = `{"files":[{"path":"a.go","additions":30,"deletions":4,"patch":"At length."},{"path":"b.go","additions":1}]}`
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "202612221916-alter-live-changes-lines" })
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "kamar.db"))
	must(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	must(t, applyMigrations(db, migrations[:at]))
	_, err = db.Exec(`INSERT INTO tasks (id, source, text, state, created_at, report) VALUES ('before', '/src/demo', 'x', 'running', '2026-12-01T00:00:00Z', ?)`, report)
	must(t, err)
	_, err = db.Exec(`INSERT INTO live_changes (task, data, at) VALUES ('before', ?, '2026-12-01T00:00:00Z'), ('broken', '{', '')`, live)
	must(t, err)
	must(t, applyMigrations(db, migrations))
	s := &Store{db: db, read: db}
	after, err := s.Add(Task{Source: "/src/demo", Text: "y"})
	must(t, err)
	must(t, s.Start(after.ID))
	must(t, s.Progress(after.ID, json.RawMessage(report)))
	must(t, s.LiveChanges(after.ID, json.RawMessage(live)))
	lines, err := s.LiveLines()
	must(t, err)
	for _, id := range []string{"before", after.ID} {
		task, err := s.Glance(id)
		must(t, err)
		var o struct{ Changes []Lines }
		if err := json.Unmarshal(task.Outline, &o); err != nil || !slices.Equal(o.Changes, []Lines{{7, 1}}) || strings.Contains(string(task.Outline), "At length") {
			t.Errorf("the outline of %s is %s, %v", id, task.Outline, err)
		}
		if lines[id] != (Lines{31, 4}) {
			t.Errorf("the live lines of %s are %+v", id, lines[id])
		}
	}
	// What its run says next takes the place of what it said.
	must(t, s.LiveChanges(after.ID, json.RawMessage(`{"files":[]}`)))
	if lines, err = s.LiveLines(); err != nil || lines[after.ID] != (Lines{}) {
		t.Errorf("with nothing changed they are %+v, %v", lines[after.ID], err)
	}
}
