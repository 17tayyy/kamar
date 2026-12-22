package store

import (
	"slices"
	"strings"
	"testing"
)

// unversioned are the columns Version does not look at, of the tables it does, and apart the tables it does not: a new
// one goes here only when no client has to load again as it changes, or when something else tells them.
var unversioned = map[string]string{
	"tasks": "id source base text gates wants_pr state report pr_url error pid issue proposal machine worker lease reply cleanup publish " +
		"first_started_at worked plan issue_read stopped start_mode after_tasks position demoted schedule guard report_only investigates chat " +
		"placed next_machine moving ran_on",
	"conversations": "id kind digest title session created_at model effort project pinned archived source base machine branch untrusted changes pr",
	"messages":      "conversation seq role text at tools context model",
	"proposals":     "id conversation why state created_at task replaced_by",
	"pulls":         "repo number pull files task_id brief brief_asked",
	"releases":      "repo name sha at pulls notes",
	"usage":         "id usage",
	"flags":         "name value",
	"pull_answers":  "repo number id what choice note proposal task draft dropped instead kind by_kamar cites",
	"schedules":     "id name source text timing start_mode machine enabled next_at created_at report",
	"schedule_runs": "seq schedule at by task skipped",
	"guards":        "id name kind repos start_mode cap machine enabled options created_at",
	"guard_runs":    "seq guard at repo key outcome subject detail who url task incident cause issue seen data tasked_at",
	"task_replies":  "seq task after by at round",
}

const apart = "schema_migrations sqlite_sequence synced devices pairings subscriptions brain_files brain_history task_messages session_turns " +
	"session_messages cached follows release_holds release_checks usage_reads inbox_marks chats chat_events chat_commands live_changes " +
	"note_reads note_marks machine_settings merge_checks guard_counts chat_queue chat_changes machine_places task_leftovers chat_accounts " +
	"pages page_files page_comments machine_accounts account_usage"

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
		said := slices.Concat(v.latest, v.sums, v.lengths, strings.Fields(unversioned[v.table]))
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
		for _, c := range slices.Concat(v.latest, v.sums, v.lengths) {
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
