package api

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/push"
	"github.com/17tayyy/kamar/internal/repos"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// summaryKit is a kamar in Madrid with a phone that takes notifications in Spanish.
func summaryKit(t *testing.T) (*kit, *pushService) {
	t.Helper()
	k := setup(t)
	k.pair()
	keys, err := push.LoadKeys(filepath.Join(t.TempDir(), "push.key"))
	if err != nil {
		t.Fatal(err)
	}
	ps := newPushService(t)
	k.s.PushKeys, k.s.PushClient = keys, ps.srv.Client()
	sub := `{"endpoint":"` + ps.srv.URL + `/d1","keys":{"p256dh":"` + devicePub + `","auth":"` + deviceAuth + `"},"lang":"es-ES"}`
	if code, body := k.do("POST", "/api/push/subscribe", sub); code != 201 {
		t.Fatalf("subscribing: %d %s", code, body)
	}
	k.s.Config.Update(func(c *config.Config) error {
		c.Strange.Zone = "Europe/Madrid"
		return nil
	})
	return k, ps
}

var madrid, _ = time.LoadLocation("Europe/Madrid")

func inMadrid(day, hour, minute int) time.Time {
	return time.Date(2026, 11, day, hour, minute, 0, 0, madrid)
}

// mergedAlone keeps that kamar merged a task's pull request by itself at a time, as the watcher does.
func mergedAlone(t *testing.T, st *store.Store, task, pull string, when time.Time) {
	t.Helper()
	if _, err := st.DB().Exec(`INSERT INTO flags (name, value, updated_at) VALUES (?, ?, ?)`,
		watch.MergedAlone+task, pull, when.UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
}

func TestDailySummary(t *testing.T) {
	k, ps := summaryKit(t)
	ctx := context.Background()
	st := k.s.Store
	cache, _ := st.Add(store.Task{Source: "/code/api", Text: "Add a cache\n\nMore words."})
	st.SavePull(store.Pull{Repo: "o/api", TaskID: "t1", Pull: github.Pull{Number: 7, Title: "Fix the login", State: "closed"}})
	mergedAlone(t, st, "t0", "o/api#5", inMadrid(24, 12, 0))
	mergedAlone(t, st, "t1", "o/api#7", inMadrid(25, 15, 0))
	mergedAlone(t, st, cache.ID, "o/api#8", inMadrid(26, 7, 0))
	finish(t, st, "Pick a name", store.NeedsHuman, false)

	if k.s.summarize(ctx, inMadrid(26, 8, 59)) || len(ps.take()) != 0 {
		t.Fatal("a summary went before its time")
	}
	if !k.s.summarize(ctx, inMadrid(26, 9, 0).Add(30*time.Second)) {
		t.Fatal("no summary at its time")
	}
	got := ps.take()
	if len(got) != 1 || got[0].Title != "Entraron solos 2 cambios" || got[0].URL != "/?view=alone" ||
		got[0].Body != "api#7 · Fix the login\napi#8 · Add a cache\nTe espera 1 cosa en la Bandeja" {
		t.Fatalf("the summary reached the phone as %+v", got)
	}
	t.Logf("the phone got: %+v", got[0])
	if k.s.summarize(ctx, inMadrid(26, 9, 5)) || k.s.summarize(ctx, inMadrid(26, 23, 0)) || len(ps.take()) != 0 {
		t.Fatal("two summaries in a day")
	}

	mergedAlone(t, st, "t2", "o/api#9", inMadrid(26, 12, 0))
	if !k.s.summarize(ctx, inMadrid(27, 9, 1)) {
		t.Fatal("no summary the next day")
	}
	got = ps.take()
	if len(got) != 1 || got[0].Title != "Entró solo 1 cambio" || !strings.HasPrefix(got[0].Body, "api#9\n") || strings.Contains(got[0].Body, "#7") || strings.Contains(got[0].Body, "#8") {
		t.Fatalf("the next summary reached the phone as %+v", got)
	}
	t.Logf("the next day, the phone got: %+v", got[0])
}

func TestSummaryWithNothingToTell(t *testing.T) {
	k, ps := summaryKit(t)
	ctx := context.Background()
	mergedAlone(t, k.s.Store, "t0", "o/api#5", inMadrid(24, 12, 0))
	if k.s.summarize(ctx, inMadrid(26, 9, 0)) {
		t.Fatal("a summary with nothing to tell")
	}
	if got := ps.take(); len(got) != 0 {
		t.Fatalf("the phone got %+v", got)
	}
	mergedAlone(t, k.s.Store, "t1", "o/api#6", inMadrid(26, 10, 0))
	if k.s.summarize(ctx, inMadrid(26, 11, 0)) {
		t.Fatal("a second summary the same day")
	}
}

func TestSummaryTurnedOff(t *testing.T) {
	k, ps := summaryKit(t)
	ctx := context.Background()
	mergedAlone(t, k.s.Store, "t1", "o/api#7", inMadrid(26, 8, 0))
	if code, body := k.do("POST", "/api/settings", `{"notify":{"off":[],"summary":"25:00"}}`); code != 400 {
		t.Errorf("a time that is not one: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"notify":{"off":[],"summary":"off"}}`); code != 200 || !strings.Contains(body, `"summary":"off"`) {
		t.Fatalf("turning the summary off: %d %s", code, body)
	}
	if k.s.summarize(ctx, inMadrid(26, 9, 0)) || k.s.summarize(ctx, inMadrid(26, 20, 0)) || len(ps.take()) != 0 {
		t.Fatal("a summary went though the user turned it off")
	}
	if code, body := k.do("POST", "/api/settings", `{"notify":{"off":[],"summary":"21:30"}}`); code != 200 || !strings.Contains(body, `"summary":"21:30"`) {
		t.Fatalf("moving the summary: %d %s", code, body)
	}
	if k.s.summarize(ctx, inMadrid(26, 21, 29)) {
		t.Fatal("a summary before the hour the user picked")
	}
	if !k.s.summarize(ctx, inMadrid(26, 21, 30)) || len(ps.take()) != 1 {
		t.Fatal("no summary at the hour the user picked")
	}
}

func TestSummaryNotice(t *testing.T) {
	h := happening{Kind: hSummary, Key: "summary", URL: "/?view=alone", Count: 10, Waits: 3}
	for i := range 10 {
		h.Lines = append(h.Lines, "api#"+strconv.Itoa(i+1))
	}
	en := h.notice("en-GB")
	if en.Title != "10 changes merged on their own" || en.Kind != "" ||
		en.Body != "api#1\napi#2\napi#3\napi#4\napi#5\napi#6\napi#7\nand 3 more\n3 things wait for you in the Inbox" {
		t.Errorf("in English: %+v", en)
	}
	if es := (happening{Kind: hSummary, Waits: 2}).notice("es"); es.Title != "Te esperan 2 cosas en la Bandeja" || es.Body != "" {
		t.Errorf("with only things waiting: %+v", es)
	}
}

func TestReleaseWaits(t *testing.T) {
	k := setup(t)
	st := k.s.Store
	shipped, merged := inMadrid(20, 10, 0), inMadrid(21, 10, 0)
	st.SaveRelease(store.Release{Repo: "o/api", Name: "v1.0.0", At: inMadrid(20, 12, 0), Pulls: []int{5}})
	st.SavePull(store.Pull{Repo: "o/api", Pull: github.Pull{Number: 5, State: "closed", Merged: &shipped}})
	if k.s.releaseWaits("o/api") != 0 {
		t.Fatal("a release waits with nothing merged after the latest one")
	}
	st.SavePull(store.Pull{Repo: "o/api", Pull: github.Pull{Number: 6, State: "closed", Merged: &merged}})
	if k.s.releaseWaits("o/api") != 1 || k.s.releaseWaits("o/web") != 0 {
		t.Fatal("the next release of o/api does not wait, or one of a repository without releases does")
	}
}

func TestSummaryCountsAsTheInbox(t *testing.T) {
	k, ps := summaryKit(t)
	ctx := context.Background()
	st := k.s.Store
	finish(t, st, "Pick a name", store.NeedsHuman, false)
	p, err := st.Propose(store.Proposal{Why: "More tests", Items: []store.Item{{Kind: store.ItemTask, Task: "Test it"}}})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	repos.SetSuggestion(st, "/code/api", suggestion{State: "ready", Setup: "make", At: at})
	asks, err := st.Add(store.Task{Source: "/code/api", Text: "Weekly review", State: store.Backlog, Start: store.Ask, Schedule: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if n := k.s.waitingCount(ctx); n != 4 {
		t.Fatalf("%d wait, not the task that needs the user, the proposal, the setup and the task that waits for the OK", n)
	}
	if code, body := k.do("POST", "/api/inbox/marks", `{"gone":["proposal:`+p.ID+`","setup:/code/api:2026-11-25T10:00:00Z","scheduled:`+asks.ID+`"]}`); code != 200 {
		t.Fatalf("taking them off the inbox: %d %s", code, body)
	}
	if n := k.s.waitingCount(ctx); n != 1 {
		t.Fatalf("%d wait once the user took the proposal and the setup off the inbox", n)
	}
	_, body := k.do("GET", "/api/tasks?state=needs_human", "")
	var tasks []struct {
		ID    string `json:"id"`
		Ended string `json:"ended"`
	}
	json.Unmarshal([]byte(body), &tasks)
	if len(tasks) != 1 {
		t.Fatalf("tasks: %s", body)
	}
	k.do("POST", "/api/inbox/marks", `{"gone":["task:`+tasks[0].ID+`:`+tasks[0].Ended+`"]}`)
	if n := k.s.waitingCount(ctx); n != 0 {
		t.Fatalf("%d wait once the user took everything off the inbox", n)
	}
	if k.s.summarize(ctx, inMadrid(26, 9, 0)) || len(ps.take()) != 0 {
		t.Fatal("a summary for what the user took off the inbox")
	}
}

func TestSummaryOnceADay(t *testing.T) {
	k, ps := summaryKit(t)
	ctx := context.Background()
	mergedAlone(t, k.s.Store, "t1", "o/api#7", inMadrid(26, 8, 0))
	if !k.s.summarize(ctx, inMadrid(26, 9, 0)) || len(ps.take()) != 1 {
		t.Fatal("no summary at 09:00")
	}
	mergedAlone(t, k.s.Store, "t2", "o/api#8", inMadrid(26, 12, 0))
	if code, body := k.do("POST", "/api/settings", `{"notify":{"off":[],"summary":"21:30"}}`); code != 200 {
		t.Fatalf("moving the summary: %d %s", code, body)
	}
	if k.s.summarize(ctx, inMadrid(26, 21, 30)) || len(ps.take()) != 0 {
		t.Fatal("a second summary the day the user moved its time later")
	}
	if !k.s.summarize(ctx, inMadrid(27, 21, 30)) {
		t.Fatal("no summary the next day at the new time")
	}
	if got := ps.take(); len(got) != 1 || !strings.HasPrefix(got[0].Body, "api#8") {
		t.Fatalf("the next day the phone got %+v", got)
	}
}
