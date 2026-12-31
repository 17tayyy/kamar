package store

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// unversioned are the columns Version does not look at, of the tables it does: those a row is made with, those that only
// change along with one it looks at, and kamar's own, which no client shows. A new one goes here only when it is one of
// those.
var unversioned = map[string]string{
	"tasks": "id source base gates wants_pr pr_url pid issue proposal machine worker lease reply cleanup first_started_at worked plan " +
		"issue_read stopped schedule guard report_only chat placed next_machine moving ran_on handed own_gates own_issue files",
	"conversations": "id kind digest title session created_at model effort project pinned archived source base machine branch untrusted changes pr",
	"messages":      "conversation seq role text at tools context model",
	"proposals":     "id conversation why state created_at task replaced_by",
	"pulls":         "repo number files task_id",
	"releases":      "repo name sha at",
	"usage":         "id usage",
	"flags":         "name value",
	"pull_answers":  "repo number id what choice note instead kind by_kamar cites",
	"schedules":     "id name source text timing start_mode machine enabled next_at created_at report",
	"schedule_runs": "seq schedule at by task skipped",
	"guards":        "id name kind repos start_mode cap machine enabled options created_at",
	"guard_runs":    "seq guard at repo key subject detail who url task incident cause issue seen data tasked_at reopened_at",
	"task_replies":  "seq task after by at round",
	"task_messages": "seq task text at sender",
	"ideas":         "id text files project origin session created_at",
	"own_issues":    "ref title text files project source priority labels idea definition after_items machine placed pr_url pr_number done_at created_at",
	"pages":         "id title chat task version created_at",
	"note_words":    "id path origin kind said at state tries next_at why before before_sha lead_sha sha op said_seq seq links replaces ended",
	"note_names":    "path name seq sha tries",
	"day_texts":     "day text",
}

// apart are the tables Version does not look at, written down as they were: whether everything that changes each one
// tells the clients has not been reviewed.
const apart = "schema_migrations sqlite_sequence synced devices pairings subscriptions brain_files brain_history session_turns " +
	"session_messages cached follows release_holds release_checks usage_reads inbox_marks chats chat_events chat_commands live_changes " +
	"note_reads note_marks machine_settings merge_checks guard_counts chat_queue chat_changes machine_places task_leftovers chat_accounts " +
	"page_files page_comments machine_accounts account_usage task_outlines issue_projects task_costs brain_given task_measures merge_misses note_versions note_held " +
	"pull_reviews pull_review_states after_deploy"

func TestEveryTableAndColumnIsInTheVersionOrLeftOutOfIt(t *testing.T) {
	s, _ := open(t)
	names := func(query string, args ...any) []string {
		t.Helper()
		ns, err := many(s.db, query, func(row scanner) (string, error) {
			var n string
			return n, row.Scan(&n)
		}, args...)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(ns)
		return ns
	}
	tables := strings.Fields(apart)
	for _, v := range versioned {
		tables = append(tables, v.table)
		said := slices.Concat(v.latest, v.sums, v.lengths, v.each, strings.Fields(unversioned[v.table]))
		slices.Sort(said)
		if has := names(`SELECT name FROM pragma_table_info(?)`, v.table); !slices.Equal(has, said) {
			t.Errorf("%s has the columns\n%v\nand versioned and unversioned say\n%v", v.table, has, said)
		}
	}
	slices.Sort(tables)
	if has := names(`SELECT name FROM sqlite_master WHERE type = 'table'`); !slices.Equal(has, tables) {
		t.Errorf("the tables are\n%v\nand versioned and apart say\n%v", has, tables)
	}
}

func TestTheVersionChangesWithEachColumnItLooksAt(t *testing.T) {
	s, _ := open(t)
	task, err := s.Add(Task{Source: "/code/api", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range versioned {
		if v.table != "tasks" {
			continue
		}
		for _, c := range slices.Concat(v.latest, v.sums, v.lengths, v.each) {
			before, err := s.Version()
			if err != nil {
				t.Fatal(err)
			}
			value := any("9999-12-31T00:00:00Z")
			if slices.Contains(v.sums, c) {
				value = 7
			}
			if _, err := s.db.Exec(`UPDATE tasks SET `+c+` = ? WHERE id = ?`, value, task.ID); err != nil {
				t.Fatal(err)
			}
			if after, _ := s.Version(); after == before {
				t.Errorf("a new %s of a task does not change the version", c)
			}
		}
	}
}

// What kamar does on its own to a task reaches the clients: nobody but Version tells them of it.
func TestTheVersionChangesWithWhatKamarDoesToATask(t *testing.T) {
	s, _ := open(t)
	add := func(task Task) string {
		t.Helper()
		task.Source = "/code/api"
		got, err := s.Add(task)
		if err != nil {
			t.Fatal(err)
		}
		return got.ID
	}
	first := add(Task{Text: "first", State: Backlog, Start: Auto})
	second := add(Task{Text: "second", State: Backlog, Start: Auto})
	last, err := s.Version()
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		does string
		do   func() error
	}{
		{"moves a task of the backlog", func() error { return s.Move(second, 0) }},
		{"has a task go after another", func() error { return s.SetStart(second, Auto, []string{first}) }},
		{"puts an automatic task back to manual", func() error {
			_, err := s.Demote(second, Demotion{After: first, State: Failed, At: time.Now()})
			return err
		}},
		{"starts a task alone", func() error { return s.Begin(first, "") }},
		{"puts it back in the backlog", func() error { return s.BackToBacklog(first) }},
		{"starts it again", func() error { return s.Begin(first, "") }},
		{"runs it", func() error { return s.Start(first) }},
		{"rewrites it as its planner made it", func() error { return s.SetPlanned(first, "first, with its points") }},
		{"goes on to its next round", func() error { return s.Progress(first, json.RawMessage(`{"Rounds":[{"Number":1}]}`)) }},
	} {
		if err := step.do(); err != nil {
			t.Fatalf("it %s: %v", step.does, err)
		}
		now, err := s.Version()
		if err != nil {
			t.Fatal(err)
		}
		if now == last {
			t.Errorf("the version is the same once kamar %s", step.does)
		}
		last = now
	}
}
