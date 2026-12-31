package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	guards "github.com/17tayyy/kamar/internal/guard"
	"github.com/17tayyy/kamar/internal/store"
)

func TestAGuardThatWentOffReachesTheInboxAndThePhone(t *testing.T) {
	k, ps := summaryKit(t)
	k.s.lookForNews(context.Background())
	code, body := k.do("POST", "/api/guards", `{"name":"Stale pull","kind":"stale_pulls","repos":["api"],"days":4,"start":"auto"}`)
	if code != 200 {
		t.Fatalf("making it: %d %s", code, body)
	}
	var g struct {
		ID    string   `json:"id"`
		Start string   `json:"start"`
		Days  int      `json:"days"`
		Repos []string `json:"repos"`
	}
	json.Unmarshal([]byte(body), &g)
	if g.Start != "notify" || g.Days != 4 || len(g.Repos) != 1 || g.Repos[0] != "api" {
		t.Fatalf("a guard of stale pull requests only tells: %s", body)
	}
	guard, err := k.s.Store.GetGuard(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	run := store.GuardRun{At: time.Now(), Repo: "api", Key: "stale:api#7@x", Outcome: store.GuardTold, Subject: "#7 Moves the exports",
		Detail: "Moves the exports to a queue", Who: "someone", URL: "https://github.com/o/api/pull/7"}
	if _, fresh, err := k.s.Store.FireGuard(guard, run, nil, time.Now().Add(-24*time.Hour)); err != nil || !fresh {
		t.Fatal(fresh, err)
	}
	if code, body = k.do("GET", "/api/status", ""); code != 200 || !strings.Contains(body, `"guard_notices":[{`) || !strings.Contains(body, `"name":"Stale pull"`) {
		t.Fatalf("the inbox does not see it: %d %s", code, body)
	}
	k.s.lookForNews(context.Background())
	got := ps.take()
	if len(got) != 1 || got[0].Title != "PR sin actividad · api" || got[0].Body != "#7 Moves the exports · de someone · Moves the exports to a queue" || got[0].URL != "/tasks?pulls=all&work=o/api/7" {
		t.Fatalf("the phone got %+v", got)
	}
	k.s.lookForNews(context.Background())
	if again := ps.take(); len(again) != 0 {
		t.Fatalf("told twice: %+v", again)
	}
	if code, body = k.do("GET", "/api/guards/"+g.ID, ""); code != 200 || !strings.Contains(body, `"runs":[{`) {
		t.Fatalf("its history: %d %s", code, body)
	}
	if code, body = k.do("POST", "/api/guards/"+g.ID+"/switch", `{"on":false}`); code != 200 || !strings.Contains(body, `"on":false`) {
		t.Fatalf("switching it off: %d %s", code, body)
	}
	if code, _ = k.do("POST", "/api/guards/"+g.ID+"/delete", "{}"); code != 200 {
		t.Fatalf("removing it: %d", code)
	}
	if code, _ = k.do("GET", "/api/guards/"+g.ID, ""); code != 404 {
		t.Fatalf("once removed: %d", code)
	}
}

func TestAGuardOfErrorsNeedsATrackerOfKamarYAML(t *testing.T) {
	k, ps := summaryKit(t)
	k.s.lookForNews(context.Background())
	if code, body := k.do("POST", "/api/guards", `{"name":"New error","kind":"errors","repos":["api"],"source":"prod"}`); code != 400 || !strings.Contains(body, "no error trackers") {
		t.Fatalf("without trackers: %d %s", code, body)
	}
	k.s.Config.Update(func(c *config.Config) error {
		c.Errors = []config.ErrorTracker{{Name: "prod", URL: "https://errors.example", Token: "ERRORS_TOKEN"}}
		return nil
	})
	code, body := k.do("POST", "/api/guards", `{"name":"New error","kind":"errors","repos":["api"],"source":"prod"}`)
	if code != 200 || !strings.Contains(body, `"start":"ask"`) || !strings.Contains(body, `"cap":3`) {
		t.Fatalf("with one: %d %s", code, body)
	}
	var g struct {
		ID string `json:"id"`
	}
	json.Unmarshal([]byte(body), &g)
	guard, _ := k.s.Store.GetGuard(g.ID)
	task := &store.Task{Source: "/code/api", Text: "Look into the error «KeyError» from prod and propose the fix"}
	run := store.GuardRun{At: time.Now(), Repo: "api", Key: "error:prod:1", Subject: "KeyError: 'id'", Who: "prod"}
	made, _, err := k.s.Store.FireGuard(guard, run, task, time.Now().Add(-24*time.Hour))
	if err != nil || made.Task == "" {
		t.Fatal(made, err)
	}
	if code, body = k.do("GET", "/api/status", ""); !strings.Contains(body, `"asking_ok":[{"id":"`+made.Task+`"`) || !strings.Contains(body, `"guard":{"id":"`+g.ID+`","name":"New error"}`) {
		t.Fatalf("its task does not wait for the OK: %d %s", code, body)
	}
	k.s.lookForNews(context.Background())
	got := ps.take()
	if len(got) != 1 || got[0].Title != "Error nuevo en producción · api" || got[0].Body != "KeyError: 'id' · prod · Su trabajo espera tu OK" || got[0].URL != "/tasks/"+made.Task {
		t.Fatalf("the phone got %+v", got)
	}
}

func TestSettingsKeepTheErrorTrackers(t *testing.T) {
	k, _ := summaryKit(t)
	code, body := k.do("POST", "/api/settings", `{"error_trackers":[{"name":"prod","kind":"sentry","url":"https://errors.example/ ","token":"ERRORS_TOKEN","environment":"production"}]}`)
	if code != 200 || !strings.Contains(body, `"error_trackers":[{"name":"prod","url":"https://errors.example","token":"ERRORS_TOKEN","environment":"production"}]`) {
		t.Fatalf("saving one: %d %s", code, body)
	}
	if code, body = k.do("POST", "/api/settings", `{"error_trackers":[{"name":"prod","url":"errors.example","token":"ERRORS_TOKEN"}]}`); code != 400 || !strings.Contains(body, "https://") {
		t.Fatalf("one without its address: %d %s", code, body)
	}
	if code, body = k.do("POST", "/api/settings", `{"error_trackers":[{"name":"prod","url":"https://errors.example","token":"the token itself"}]}`); code != 400 || !strings.Contains(body, "name of the secret") {
		t.Fatalf("a token instead of its secret's name: %d %s", code, body)
	}
	if got := k.s.Config.Get().Errors; len(got) != 1 || got[0].Environment != "production" {
		t.Fatalf("kamar.yaml has %+v", got)
	}
}

func TestTheLatestRunsAreOfOneProjectWhenAsked(t *testing.T) {
	k, _ := summaryKit(t)
	if code, body := k.do("GET", "/api/runs?limit=6", ""); code != 200 || strings.TrimSpace(body) != "[]" {
		t.Fatalf("with none yet: %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/runs?limit=6&project=Nope", ""); code == 200 || !strings.Contains(body, "no project named") {
		t.Fatalf("of a project there is not: %d %s", code, body)
	}
}

// A guard kamar stopped after it failed again and again shows in the status with what to do, and in the guard; trying it
// again clears it, and so does editing the guard.
func TestAStoppedGuardReachesTheInboxAndTryingAgainClearsIt(t *testing.T) {
	k, _ := summaryKit(t)
	k.s.Config.Update(func(c *config.Config) error {
		c.Errors = []config.ErrorTracker{{Name: "prod", URL: "https://errors.example", Token: "ERRORS_TOKEN"}}
		return nil
	})
	code, body := k.do("POST", "/api/guards", `{"name":"New error","kind":"errors","repos":["api"],"source":"prod"}`)
	if code != 200 {
		t.Fatalf("making it: %d %s", code, body)
	}
	var g struct {
		ID string `json:"id"`
	}
	json.Unmarshal([]byte(body), &g)
	key := guards.AlertKey(g.ID)
	at := time.Now().UTC().Truncate(time.Second)
	raise := func() {
		if err := k.s.Store.RaiseAlert(store.Alert{Key: key, Kind: store.AlertGuard, Ref: g.ID, Name: "New error", Fix: guards.FixSecret,
			Why: "the repository has no secret ERRORS_TOKEN with prod's token", Times: 3, Since: at.Add(-time.Hour), At: at}); err != nil {
			t.Fatal(err)
		}
	}
	raise()
	if code, body = k.do("GET", "/api/status", ""); code != 200 || !strings.Contains(body, `"alerts":[{"key":"`+key+`"`) || !strings.Contains(body, `"fix":"secret"`) {
		t.Fatalf("the inbox does not see it: %d %s", code, body)
	}
	if code, body = k.do("GET", "/api/guards/"+g.ID, ""); code != 200 || !strings.Contains(body, `"stopped":{`) {
		t.Fatalf("the guard does not say it stopped: %d %s", code, body)
	}
	if code, body = k.do("POST", "/api/alerts/retry", `{"key":"`+key+`"}`); code != 200 || !strings.Contains(body, `"cleared":true`) {
		t.Fatalf("trying again: %d %s", code, body)
	}
	if code, body = k.do("GET", "/api/status", ""); strings.Contains(body, `"alerts"`) {
		t.Fatalf("still in the status: %s", body)
	}
	if code, body = k.do("POST", "/api/alerts/retry", `{"key":"`+key+`"}`); code == 200 {
		t.Fatalf("trying again what runs: %d %s", code, body)
	}
	k.s.Config.Update(func(c *config.Config) error {
		c.Errors = append(c.Errors, config.ErrorTracker{Name: "stage", URL: "https://stage.example", Token: "ERRORS_TOKEN"})
		return nil
	})
	// Only what may be what it needed has it look again: another tracker or other repositories, or turning it on.
	for _, c := range []struct {
		edit    string
		stopped bool
	}{
		{`{"name":"New error in prod"}`, true}, {`{"start":"auto","cap":2,"machine":"server"}`, true}, {`{"source":"prod","repos":["api"]}`, true},
		{`{"source":"nope"}`, true}, {`{"source":"stage"}`, false}, {`{"on":false}`, false}, {`{"on":true}`, false},
	} {
		raise()
		code, body = k.do("POST", "/api/guards/"+g.ID+"/edit", c.edit)
		if refused := strings.Contains(c.edit, "nope"); (code != 200) != refused {
			t.Fatalf("editing it with %s: %d %s", c.edit, code, body)
		}
		if a, _ := k.s.Store.AlertOf(key); (a != nil) != c.stopped {
			t.Errorf("after %s its alert is %+v", c.edit, a)
		}
	}
}

// The alerts of the checks of pull requests on their moved base reach the Inbox too, with the computer one waits for,
// and trying again clears them.
func TestAnAlertOfACheckOfAPullRequestReachesTheInboxAndTryingAgainClearsIt(t *testing.T) {
	k, _ := summaryKit(t)
	at := time.Now().UTC().Truncate(time.Second)
	for _, a := range []store.Alert{
		{Key: "merge_check:acme/api#7", Kind: store.AlertMergeCheck, Ref: "t1", Name: "acme/api#7", Fix: "retry", Why: "desk could not run it", Times: 3, Since: at, At: at},
		{Key: "no_computer:acme/api#8", Kind: store.AlertNoComputer, Ref: "t2", Name: "acme/api#8", Machine: "old-desk", Fix: "computer", Why: "no such computer", Times: 1, Since: at, At: at},
	} {
		if err := k.s.Store.RaiseAlert(a); err != nil {
			t.Fatal(err)
		}
	}
	code, body := k.do("GET", "/api/status", "")
	for _, want := range []string{`"key":"merge_check:acme/api#7"`, `"kind":"no_computer"`, `"machine":"old-desk"`, `"fix":"computer"`} {
		if code != 200 || !strings.Contains(body, want) {
			t.Errorf("the inbox does not see %s: %d %s", want, code, body)
		}
	}
	if code, body = k.do("POST", "/api/alerts/retry", `{"key":"merge_check:acme/api#7"}`); code != 200 || !strings.Contains(body, `"cleared":true`) {
		t.Fatalf("trying it again: %d %s", code, body)
	}
	if a, _ := k.s.Store.AlertOf("merge_check:acme/api#7"); a != nil {
		t.Errorf("trying it again kept its alert: %+v", a)
	}
}

// The history of an errors guard says which incident grouped which errors and what waits for the cap, and a regression
// reaches the phone as one.
func TestAGuardOfErrorsShowsItsIncidentsAndWhatWaitsForTheCap(t *testing.T) {
	k, ps := summaryKit(t)
	k.s.lookForNews(context.Background())
	k.s.Config.Update(func(c *config.Config) error {
		c.Errors = []config.ErrorTracker{{Name: "prod", URL: "https://errors.example", Token: "ERRORS_TOKEN"}}
		return nil
	})
	code, body := k.do("POST", "/api/guards", `{"name":"New error","kind":"errors","repos":["api"],"source":"prod","cap":1}`)
	if code != 200 {
		t.Fatalf("making it: %d %s", code, body)
	}
	var g struct {
		ID string `json:"id"`
	}
	json.Unmarshal([]byte(body), &g)
	guard, _ := k.s.Store.GetGuard(g.ID)
	since := time.Now().Add(-24 * time.Hour)
	task := &store.Task{Source: "/code/api", Text: "Investigate the errors"}
	head := store.GuardRun{At: time.Now(), Repo: "api", Key: "error:prod:7", Subject: "RateLimitError: embeddings", Who: "prod", Cause: store.CauseNew, Issue: "prod:7"}
	head, _, err := k.s.Store.OpenIncident(guard, head, task, since)
	if err != nil || head.Outcome != store.GuardTask {
		t.Fatal(head, err)
	}
	added := store.GuardRun{At: time.Now(), Repo: "api", Key: "error:prod:8", Subject: "EmbeddingTimeout: batch", Who: "prod", Cause: store.CauseNew, Issue: "prod:8"}
	if added, _, err = k.s.Store.JoinIncident(guard, added, head); err != nil || added.Outcome != store.GuardAdded {
		t.Fatal(added, err)
	}
	back := store.GuardRun{At: time.Now(), Repo: "api", Key: "regression:prod:3@x", Subject: "ValueError: totals", Who: "prod", Cause: store.CauseRegression, Issue: "prod:3"}
	if back, _, err = k.s.Store.OpenIncident(guard, back, task, since); err != nil || back.Outcome != store.GuardWaiting {
		t.Fatal(back, err)
	}
	code, body = k.do("GET", "/api/guards/"+g.ID, "")
	var whole struct {
		Runs []struct {
			Outcome  string `json:"outcome"`
			Task     string `json:"task"`
			Incident string `json:"incident"`
			Cause    string `json:"cause"`
		} `json:"runs"`
		Waiting []struct {
			Subject string `json:"subject"`
			Cause   string `json:"cause"`
		} `json:"waiting"`
	}
	if err := json.Unmarshal([]byte(body), &whole); code != 200 || err != nil || len(whole.Runs) != 3 {
		t.Fatalf("its history: %d %s", code, body)
	}
	if r := whole.Runs[1]; r.Outcome != "added" || r.Incident != "error:prod:7" || r.Task != head.Task {
		t.Errorf("the error that joined the incident: %+v", r)
	}
	if r := whole.Runs[2]; r.Outcome != "task" || r.Incident != "error:prod:7" || r.Cause != "new" {
		t.Errorf("the first error of the incident: %+v", r)
	}
	if len(whole.Waiting) != 1 || whole.Waiting[0].Subject != "ValueError: totals" || whole.Waiting[0].Cause != "regression" {
		t.Errorf("what waits for the cap: %s", body)
	}
	k.s.lookForNews(context.Background())
	titles := map[string]string{}
	for _, n := range ps.take() {
		titles[n.Title] = n.Body
	}
	if titles["Ha vuelto un error · api"] != "ValueError: totals · prod · Espera al tope: kamar lo investiga cuando el tope lo permita" ||
		!strings.HasPrefix(titles["Error nuevo en producción · api"], "RateLimitError: embeddings") {
		t.Fatalf("the phone got %v", titles)
	}
}

// The messages of a task say which kamar itself told the agent, such as another error of the incident it investigates,
// so that the page does not show them as the user's.
func TestATasksMessagesSayWhichKamarToldTheAgent(t *testing.T) {
	k := setup(t)
	k.pair()
	task, err := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Investigate the errors"})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := k.s.Store.SayToTask(task.ID, "Keep the old flag"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := k.s.Store.TellTaskForKamar(task.ID, "kamar: the tracker saw another error of the same incident."); err != nil || !ok {
		t.Fatal(ok, err)
	}
	code, body := k.do("GET", "/api/tasks/"+task.ID+"/messages", "")
	var said []struct {
		Text   string `json:"text"`
		Sender string `json:"sender"`
	}
	if err := json.Unmarshal([]byte(body), &said); code != 200 || err != nil || len(said) != 2 {
		t.Fatalf("its messages: %d %s", code, body)
	}
	if said[0].Text != "Keep the old flag" || said[0].Sender != "" || said[1].Sender != "kamar" {
		t.Errorf("its messages: %s", body)
	}
}
