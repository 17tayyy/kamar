package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

func (k *kit) frame() frameView {
	k.t.Helper()
	code, body := k.do("GET", "/api/frame", "")
	var v frameView
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("frame = %d %s", code, body)
	}
	return v
}

// ended has a task start and stop in a state, with a report.
func ended(t *testing.T, st *store.Store, text string, state store.State, report string) store.Task {
	t.Helper()
	task, err := st.Add(store.Task{Source: "/code/api", Text: text})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.Finish(task.ID, state, json.RawMessage(report), ""); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestTheFrameCountsWhatWaitsOnTheBoard(t *testing.T) {
	k := setup(t)
	k.pair()
	st := k.s.Store
	asks := ended(t, st, "Pick a name", store.Waiting, `{"Question":"A or B?"}`)
	ended(t, st, "Did not work out", store.NeedsHuman, `{}`)
	st.Add(store.Task{Source: "/code/api", Text: "Weekly review", Start: store.Ask, State: store.Backlog})
	name := k.s.Tools.RepoOf(context.Background(), "/code/api")
	st.SavePull(store.Pull{Repo: name, Pull: github.Pull{Number: 7, Title: "Fix the login", State: "open"}})
	st.SavePull(store.Pull{Repo: "o/gone", Pull: github.Pull{Number: 8, Title: "Of a repository taken out", State: "open"}})
	note := store.Item{Kind: store.ItemNote, Shelf: "global", Path: "a.md", Note: "---\nname: a\n---\nA"}
	for _, items := range [][]store.Item{{note}, {{Kind: store.ItemTask, Source: "/code/api", Task: "Do it"}, note}} {
		if _, err := st.Propose(store.Proposal{Why: "w", Items: items}); err != nil {
			t.Fatal(err)
		}
	}
	talk, err := st.AddChat(store.ClaudeChat{Title: "Talk"})
	if err != nil {
		t.Fatal(err)
	}
	asked := json.RawMessage(`{"kind":"permission","request":"q-1","permission":{}}`)
	if _, err := st.AddChatEvent(talk.ID, string(chat.Permission), asked, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE chats SET state = ? WHERE id = ?`, store.ChatWaiting, talk.ID); err != nil {
		t.Fatal(err)
	}

	v := k.frame()
	if v.Waiting != 4 || v.Pulls != 1 {
		t.Errorf("waiting = %d with %d pull requests, want the question, the OK, the proposal of work and the pull request", v.Waiting, v.Pulls)
	}
	// The daily summary counts the same, and the conversation and the task that did not work out.
	if n := k.s.waitingCount(context.Background()); n != v.Waiting+2 {
		t.Errorf("the summary counts %d and the frame %d", n, v.Waiting)
	}
	// The board shows the very things the frame counts.
	keys := func() (keys []string) {
		code, body := k.do("GET", "/api/board", "")
		var b boardView
		if err := json.Unmarshal([]byte(body), &b); code != http.StatusOK || err != nil {
			t.Fatalf("board = %d %s", code, body)
		}
		for _, w := range b.Waiting {
			keys = append(keys, w.Key)
		}
		return keys
	}
	if got, key := keys(), "ask:"+asks.ID+":A or B?"; len(got) != v.Waiting || !slices.Contains(got, key) {
		t.Errorf("the board has %v, want the %d of the frame, %s among them", got, v.Waiting, key)
	}
	if code, body := k.do("POST", "/api/inbox/marks", `{"gone":["ask:`+asks.ID+`:A or B?"]}`); code != http.StatusOK {
		t.Fatalf("marking: %d %s", code, body)
	}
	if v := k.frame(); v.Waiting != 3 || len(keys()) != 3 {
		t.Errorf("with the question taken off, waiting = %d and the board has %v", v.Waiting, keys())
	}
}

func TestTheFrameHasTheProjectsAndTheComputersWithWhatRuns(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Slots = 2
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "/code/api", Project: "shop"}, {Source: "/code/blog"}, {Source: "/code/web", Project: "shop"}}
		return nil
	})
	for i, source := range []string{"/code/api", "/code/web", "/code/blog"} {
		task, _ := k.s.Store.Add(store.Task{Source: source, Text: "x"})
		if i < 2 {
			k.s.Store.Start(task.ID)
		}
	}
	desk := k.worker("desk", 3)
	desk.pollAccounts()
	task, _ := k.s.Store.Add(store.Task{Source: "/code/blog", Text: "x", Machine: "desk"})
	k.s.Store.Start(task.ID)
	// A conversation takes a slot of its computer, and one that is over does not.
	for _, runs := range []bool{true, false} {
		c, err := k.s.Store.AddChat(store.ClaudeChat{Permission: "auto", Machine: "desk", Device: desk.device.ID})
		if err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.SetChatRunning(c.ID, runs); err != nil {
			t.Fatal(err)
		}
	}
	v := k.frame()
	if len(v.Projects) != 2 || v.Projects[0].Name != "shop" || v.Projects[0].Running != 2 || len(v.Projects[0].Repos) != 2 ||
		v.Projects[1].Name != "blog" || v.Projects[1].Running != 1 {
		t.Errorf("projects = %+v", v.Projects)
	}
	if len(v.Computers) != 2 || v.Computers[0] != (frameComputer{Online: true, Slots: 2, Running: 2}) || v.Computers[1] != (frameComputer{Name: "desk", Online: true, Slots: 3, Running: 2}) {
		t.Errorf("computers = %+v", v.Computers)
	}
	if _, err := k.s.Store.PauseMachine("desk", store.MachinePause{}); err != nil {
		t.Fatal(err)
	}
	if v := k.frame(); v.Computers[0].Paused || !v.Computers[1].Paused {
		t.Errorf("with desk paused, computers = %+v", v.Computers)
	}
}

func TestTheFrameHasEachClaudeAccountOnce(t *testing.T) {
	k := setup(t)
	k.pair()
	if v := k.frame(); v.Accounts == nil || len(v.Accounts) != 0 {
		t.Errorf("with no usage read, accounts = %+v", v.Accounts)
	}
	k.s.Store.SetUsage(*used(0.5, 48*time.Hour))
	if v := k.frame(); len(v.Accounts) != 1 || !v.Accounts[0].Tasks || v.Accounts[0].Usage.Week != 50 {
		t.Errorf("before any computer tells of its accounts = %+v", v.Accounts)
	}
	desk, lap := k.worker("desk", 1), k.worker("laptop", 1)
	desk.pollAccounts()
	lap.pollAccounts()
	mine, work := signedIn("~/.claude", "me@example.com", used(0.62, 48*time.Hour)), signedIn("~/.claude-work", "me@work.example", used(0.31, 20*time.Hour))
	desk.tell("~/.claude-work", mine, work)
	lap.tell("~/.claude-work", work)
	v := k.frame()
	if len(v.Accounts) != 2 {
		t.Fatalf("accounts = %+v", v.Accounts)
	}
	a, b := v.Accounts[0], v.Accounts[1]
	if a.Name != "work" || !a.Tasks || a.Usage.Week != 31 || a.Usage.FiveHour != 10 || a.Usage.WeekResets == nil || a.Usage.FiveHourResets == nil {
		t.Errorf("the account of the tasks = %+v %+v", a, a.Usage)
	}
	if b.Name != "example" || b.Tasks || b.Chats || b.Usage.Week != 62 {
		t.Errorf("the other = %+v %+v", b, b.Usage)
	}
}

func TestTheFrameReadsNoReportAndAnswersInTime(t *testing.T) {
	k := setup(t)
	k.pair()
	long := `{"Question":"A or B?","rounds":[{"log":"` + strings.Repeat("x", 200_000) + `"}]}`
	db := k.s.Store.DB()
	if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 500)
		INSERT INTO tasks (id, source, text, state, created_at, report) SELECT 'many' || i, '/code/api', 'Task ' || i,
		CASE WHEN i % 100 = 0 THEN 'waiting' ELSE 'done' END, '2026-12-01T10:00:00Z', ? FROM n`, long); err != nil {
		t.Fatal(err)
	}
	k.frame()
	best := time.Hour
	for range 5 {
		start := time.Now()
		if v := k.frame(); v.Waiting != 5 {
			t.Fatalf("waiting = %d", v.Waiting)
		}
		best = min(best, time.Since(start))
	}
	t.Logf("with 500 tasks of 200 kB of report each, the frame takes %s", best)
	if best > 100*time.Millisecond {
		t.Errorf("the frame takes %s, over 100 ms", best)
	}
	if _, err := db.Exec(`ALTER TABLE tasks RENAME COLUMN report TO gone`); err != nil {
		t.Fatal(err)
	}
	if v := k.frame(); v.Waiting != 5 {
		t.Errorf("without the reports to read, waiting = %d", v.Waiting)
	}
}
