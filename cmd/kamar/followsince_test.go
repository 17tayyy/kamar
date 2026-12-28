package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// backdate moves when a task ended, or a session followed something, to before the test: kamar keeps both to the second.
func backdate(t *testing.T, st *store.Store, ago time.Duration, query string, args ...any) {
	t.Helper()
	res, err := st.DB().Exec(query, append([]any{time.Now().Add(-ago).UTC().Format(time.RFC3339)}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		t.Fatalf("nothing to move: %s %v", query, args)
	}
}

func addOf(t *testing.T, st *store.Store, text string) string {
	t.Helper()
	task, err := st.Add(store.Task{Source: "/code/api", Issue: "ENG-9", Text: text})
	if err != nil {
		t.Fatal(err)
	}
	return task.ID
}

// oldTasks are a task of the repository api, the project shop and the issue ENG-9 in each state worth a line, an hour
// ago.
func oldTasks(t *testing.T, st *store.Store) {
	t.Helper()
	for _, state := range notable {
		id := addOf(t, st, "Old and "+string(state))
		finish(t, st, id, state, factory.Report{Question: "Which one?"}, "")
		backdate(t, st, time.Hour, `UPDATE tasks SET finished_at = ? WHERE id = ?`, id)
	}
}

// hearing are the three ways a session hears of its tasks, each giving the lines it tells.
var hearing = map[string]func(t *testing.T, session string) []string{
	"watch": func(t *testing.T, session string) []string {
		out, _ := watchAs(t, session)
		return lines(out)
	},
	"feed": func(t *testing.T, session string) []string {
		var told []string
		out, _, _ := feedAs(t, session)
		for _, l := range out {
			if l.Kind == "news" {
				told = append(told, l.Line)
			}
		}
		return told
	},
	"hook": prompt,
}

func TestFollowingTellsOnlyWhatChangesFromThenOn(t *testing.T) {
	for what, args := range map[string]string{"repo": `{"repo":"api"}`, "project": `{"project":"shop"}`, "issue": `{"issue":"ENG-9"}`, "all": `{"all":true}`} {
		for way, hear := range hearing {
			for _, before := range []string{"a session that follows a task", "a session that follows nothing"} {
				if before == "a session that follows nothing" && way != "watch" {
					continue
				}
				t.Run(what+"/"+way+"/"+before, func(t *testing.T) {
					st := hookWorld(t)
					oldTasks(t, st)
					if before == "a session that follows a task" {
						own := addAs(t, "s", "web", "Its own")
						finish(t, st, own, store.Done, approved, "")
						if got := hear(t, "s"); len(got) != 1 || !strings.HasPrefix(got[0], "kamar task "+own+" done") {
							t.Fatalf("its own task: %q", got)
						}
					}
					between, next := addOf(t, st, "Between"), addOf(t, st, "Next")
					tool(t, "s", "follow", args)
					finish(t, st, between, store.Failed, factory.Report{}, "it broke")
					if got := hear(t, "s"); !slices.Equal(got, []string{"kamar task " + between + " failed (api): it broke"}) {
						t.Errorf("the first look tells %q, not only what ended since it follows", got)
					}
					finish(t, st, next, store.Waiting, factory.Report{Question: "Red or blue?"}, "")
					if got := hear(t, "s"); !slices.Equal(got, []string{"kamar task " + next + " asks the user (api): Red or blue?"}) {
						t.Errorf("the next one that waits: %q", got)
					}
					for way, hear := range hearing {
						if got := hear(t, "s"); got != nil {
							t.Errorf("%s tells again %q", way, got)
						}
					}
				})
			}
		}
	}
}

func TestATaskIsFollowedSinceTheFirstThatTakesItIn(t *testing.T) {
	st := watchWorld(t)
	id := addOf(t, st, "Fix the pager")
	tool(t, "s", "follow", `{"repo":"api"}`)
	backdate(t, st, 2*time.Hour, `UPDATE follows SET created_at = ? WHERE kind = 'repo'`)
	finish(t, st, id, store.Failed, factory.Report{}, "it broke")
	backdate(t, st, time.Hour, `UPDATE tasks SET finished_at = ? WHERE id = ?`, id)
	tool(t, "s", "follow", `{"all":true}`)
	if out, _ := watchAs(t, "s"); out != "kamar task "+id+" failed (api): it broke\n" {
		t.Errorf("what ended once its repository was followed, before all were: %q", out)
	}
}

func TestATaskFollowedByItsIDIsToldHoweverLongAgoItEnded(t *testing.T) {
	st := watchWorld(t)
	id := addOf(t, st, "Fix the pager")
	finish(t, st, id, store.Failed, factory.Report{}, "it broke")
	backdate(t, st, time.Hour, `UPDATE tasks SET finished_at = ? WHERE id = ?`, id)
	tool(t, "s", "follow", `{"repo":"api"}`)
	tool(t, "s", "follow", fmt.Sprintf(`{"task":%q}`, id))
	if out, _ := watchAs(t, "s"); out != "kamar task "+id+" failed (api): it broke\n" {
		t.Errorf("a task followed by its id within a repository it follows too: %q", out)
	}
}

func TestAnOldTaskIsToldOnceItIsFollowedByItsIDThoughALookKeptItQuiet(t *testing.T) {
	for what, args := range map[string]string{"repo": `{"repo":"api"}`, "issue": `{"issue":"ENG-9"}`} {
		for way, hear := range hearing {
			t.Run(what+"/"+way, func(t *testing.T) {
				st := hookWorld(t)
				id, goesOn := addOf(t, st, "Fix the pager"), addOf(t, st, "Fix the logger")
				for _, id := range []string{id, goesOn} {
					finish(t, st, id, store.Failed, factory.Report{}, "it broke")
					backdate(t, st, time.Hour, `UPDATE tasks SET finished_at = ? WHERE id = ?`, id)
				}
				tool(t, "s", "follow", args)
				for range 2 {
					if got := hear(t, "s"); got != nil {
						t.Fatalf("what ended before it follows: %q", got)
					}
				}
				tool(t, "s", "follow", fmt.Sprintf(`{"task":%q}`, id))
				if got := hear(t, "s"); !slices.Equal(got, []string{"kamar task " + id + " failed (api): it broke"}) {
					t.Errorf("once followed by its id: %q", got)
				}
				if got := hear(t, "s"); got != nil {
					t.Errorf("told again: %q", got)
				}
				// One told since it was kept quiet is not told again as it is followed by its id.
				if err := st.Answer(goesOn, "Go on"); err != nil {
					t.Fatal(err)
				}
				finish(t, st, goesOn, store.Failed, factory.Report{}, "it broke again")
				if got := hear(t, "s"); !slices.Equal(got, []string{"kamar task " + goesOn + " failed (api): it broke again"}) {
					t.Errorf("an old task that went on and ended again: %q", got)
				}
				tool(t, "s", "follow", fmt.Sprintf(`{"task":%q}`, goesOn))
				if got := hear(t, "s"); got != nil {
					t.Errorf("followed by its id once told: %q", got)
				}
			})
		}
	}
}

func TestATaskOfAnIssueOfKamarIsToldSinceTheIssueIsFollowed(t *testing.T) {
	st := watchWorld(t)
	issue, err := st.AddOwnIssue(store.OwnIssue{Title: "Page the orders", Project: "shop"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	task, err := st.Add(store.Task{Source: "/code/api", OwnIssue: issue.Ref, Text: "Page the orders"})
	if err != nil {
		t.Fatal(err)
	}
	tool(t, "since", "follow", `{"issue":"`+issue.Ref+`"}`)
	backdate(t, st, 2*time.Hour, `UPDATE follows SET created_at = ? WHERE session = 'since'`)
	finish(t, st, task.ID, store.Failed, factory.Report{}, "it broke")
	backdate(t, st, time.Hour, `UPDATE tasks SET finished_at = ? WHERE id = ?`, task.ID)
	tool(t, "late", "follow", `{"issue":"`+issue.Ref+`"}`)
	if out, _ := watchAs(t, "since"); out != "kamar task "+task.ID+" failed (api): it broke\n" {
		t.Errorf("a session that followed the issue by then hears %q", out)
	}
	if out, _ := watchAs(t, "late"); out != "" {
		t.Errorf("a session that followed the issue later hears %q", out)
	}
}

func TestATaskBackInTheQueueBeforeItWasFollowedIsNotTold(t *testing.T) {
	for _, computer := range []string{"off", "paused"} {
		t.Run(computer, func(t *testing.T) {
			st := watchWorld(t)
			d, _, err := st.AddDevice("desk")
			if err != nil {
				t.Fatal(err)
			}
			if err := st.SetMachine(d.ID, "desk", 1); err != nil {
				t.Fatal(err)
			}
			task, err := st.Add(store.Task{Source: "/code/api", Text: "Make two files", Machine: "desk"})
			if err != nil {
				t.Fatal(err)
			}
			if _, ok, err := st.ClaimFor("desk", d.ID); !ok || err != nil {
				t.Fatalf("the desk claimed nothing: %v", err)
			}
			if err := st.Progress(task.ID, json.RawMessage(`{"Worktree":{"Dir":"/w/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`)); err != nil {
				t.Fatal(err)
			}
			if n, err := st.Lapse(-time.Second); n != 1 || err != nil {
				t.Fatalf("Lapse = %d, %v", n, err)
			}
			if computer == "paused" {
				tool(t, "since", "pause_machine", `{"machine":"desk"}`)
			}
			tool(t, "since", "follow", `{"repo":"api"}`)
			backdate(t, st, 2*time.Hour, `UPDATE follows SET created_at = ? WHERE session = 'since'`)
			backdate(t, st, time.Hour, `UPDATE task_replies SET at = ? WHERE task = ?`, task.ID)
			tool(t, "late", "follow", `{"repo":"api"}`)
			out, _ := watchAs(t, "since")
			if !strings.HasPrefix(out, "kamar task "+task.ID+" queued again (api)") || strings.Contains(out, "is paused") != (computer == "paused") {
				t.Errorf("a session that followed the repository by then hears %q", out)
			}
			if out, _ := watchAs(t, "late"); out != "" {
				t.Errorf("a session that followed the repository later hears %q", out)
			}
		})
	}
}

// A server from before it said since when a task is followed: what ended before is silent only for a session told
// nothing yet, and but for what it named.
func TestAServerThatDoesNotSaySinceWhenATaskIsFollowedIsHeardAsBefore(t *testing.T) {
	for _, c := range []struct {
		kind   store.FollowKind
		target string
		told   int
	}{{store.FollowRepo, "api", 0}, {store.FollowIssue, "ENG-9", len(notable)}} {
		t.Run(string(c.kind), func(t *testing.T) {
			st := watchWorld(t)
			oldTasks(t, st)
			next := addOf(t, st, "Next")
			if err := st.Follow("s", c.kind, c.target); err != nil {
				t.Fatal(err)
			}
			k, err := open()
			if err != nil {
				t.Fatal(err)
			}
			defer k.Close()
			var out bytes.Buffer
			call := localCall(mcpServer(t, k), "s")
			w := &taskWatch{session: "s", out: &out, errs: &out, statePath: filepath.Join(t.TempDir(), "w.json"),
				call: func(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error) {
					raw, err := call(ctx, tool, args)
					if err != nil || tool != "list_tasks" {
						return raw, err
					}
					var tasks []map[string]any
					if err := json.Unmarshal(raw, &tasks); err != nil {
						return nil, err
					}
					for _, t := range tasks {
						delete(t, "followed_since")
					}
					return json.Marshal(tasks)
				}}
			if _, _, err := w.check(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := lines(out.String()); len(got) != c.told {
				t.Errorf("the first look tells %d tasks, not %d: %q", len(got), c.told, got)
			}
			out.Reset()
			for _, f := range [][2]string{{"issue", "ENG-9"}, {"repo", "api"}} {
				if err := st.Follow("s", store.FollowKind(f[0]), f[1]); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := w.check(context.Background()); err != nil || out.Len() > 0 {
				t.Errorf("following the issue and the repository after the first look: %q, %v", out.String(), err)
			}
			finish(t, st, next, store.Failed, factory.Report{}, "it broke")
			if _, _, err := w.check(context.Background()); err != nil || out.String() != "kamar task "+next+" failed (api): it broke\n" {
				t.Errorf("the next one that ends: %q, %v", out.String(), err)
			}
		})
	}
}
