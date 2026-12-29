package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheUserAnswersATaskThatAsks(t *testing.T) {
	k := setup(t)
	k.pair()
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Add a flag"})
	k.s.Store.Start(task.ID)
	report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1","Text":"Looked."},` +
		`"Asked":"A or B?"}],"Question":"A or B?"}`
	if err := k.s.Store.Finish(task.ID, store.Waiting, json.RawMessage(report), ""); err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("GET", "/api/status", ""); code != http.StatusOK ||
		!strings.Contains(body, `"waiting_for_user":[{"id":"`+task.ID) || !strings.Contains(body, `"question":"A or B?"`) {
		t.Errorf("status = %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/tasks/"+task.ID, ""); !strings.Contains(body, `"can_go_on":true`) || !strings.Contains(body, `"agent_asked":"A or B?"`) {
		t.Errorf("the task = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/tasks/"+task.ID+"/answer", `{"answer":"  "}`); code != http.StatusBadRequest {
		t.Errorf("an empty answer = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/tasks/"+task.ID+"/answer", `{"answer":"B, please."}`); code != http.StatusOK || !strings.Contains(body, `"state":"queued"`) {
		t.Fatalf("answering = %d %s", code, body)
	}
	if got, _ := k.s.Store.Get(task.ID); got.State != store.Queued || got.Reply != "B, please." {
		t.Errorf("the answered task = %+v", got)
	}
	if code, body := k.do("POST", "/api/tasks/"+task.ID+"/answer", `{"answer":"B"}`); code != http.StatusBadRequest || !strings.Contains(body, "is queued") {
		t.Errorf("answering a queued task = %d %s", code, body)
	}

	never, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "y", State: store.Backlog})
	k.s.Store.Cancel(never.ID, store.Stop{By: store.StopByUser})
	if code, body := k.do("POST", "/api/tasks/"+never.ID+"/answer", `{"answer":"go"}`); code != http.StatusBadRequest || !strings.Contains(body, "never got to work") {
		t.Errorf("going on with a task that never ran = %d %s", code, body)
	}
	done, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "z"})
	k.s.Store.Start(done.ID)
	k.s.Store.Finish(done.ID, store.Done, json.RawMessage(report), "")
	if code, body := k.do("POST", "/api/tasks/"+done.ID+"/answer", `{"answer":"more"}`); code != http.StatusOK || !strings.Contains(body, `"state":"queued"`) {
		t.Errorf("a done task does not go on with the user's review = %d %s", code, body)
	}

	merged, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "w", WantsPR: true})
	k.s.Store.Start(merged.ID)
	k.s.Store.Finish(merged.ID, store.Done, json.RawMessage(report), "")
	k.s.Store.SetPR(merged.ID, 7, "https://github.com/acme/api/pull/7")
	when := time.Now()
	k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: merged.ID, Pull: github.Pull{Number: 7, State: "closed", Merged: &when, Updated: when, Created: when}})
	if code, body := k.do("POST", "/api/tasks/"+merged.ID+"/answer", `{"answer":"more"}`); code != http.StatusBadRequest || !strings.Contains(body, "merged") {
		t.Errorf("going on with a task whose pull request is merged = %d %s", code, body)
	}
}

func TestATaskThatAsksIsNewsWithItsQuestion(t *testing.T) {
	now := time.Now()
	task := store.Task{ID: "t1", Source: "/code/api", Text: "Add a flag", State: store.Waiting, Finished: now,
		Report: json.RawMessage(`{"Question":"A or B?"}`)}
	h, ok := taskNews(task, now)
	if !ok || h.Kind != hWaiting || h.Subject != "A or B?" || !h.urgent() {
		t.Fatalf("news = %+v, %v", h, ok)
	}
	if n := h.notice("es"); n.Title != "Un trabajo te pregunta · api" || n.Body != "A or B?" {
		t.Errorf("notice = %+v", n)
	}
	task.State, task.Finished = store.NeedsHuman, now.Add(time.Minute)
	if again, _ := taskNews(task, now.Add(5*time.Minute)); again.Key == h.Key {
		t.Error("the same task ending again would not be told")
	}
}

func TestTheComputerThatAskedGetsTheAnswer(t *testing.T) {
	k := setup(t)
	k.pair()
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "x", Machine: "desk"})
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var got struct{ Token string }
	json.Unmarshal([]byte(body), &got)
	k.token = got.Token
	if _, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, task.ID) {
		t.Fatalf("the computer got %s", body)
	}
	report := `{"Worktree":{"Dir":"/w/x"},"Rounds":[{"Agent":{"SessionID":"s1"},"Asked":"A or B?"}],"Question":"A or B?"}`
	if code, body := k.do("POST", "/api/worker/tasks/"+task.ID+"/finish", `{"state":"waiting","report":`+report+`}`); code != http.StatusOK {
		t.Fatalf("finishing as waiting = %d %s", code, body)
	}
	if err := k.s.Store.Answer(task.ID, "B"); err != nil {
		t.Fatal(err)
	}
	_, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	if !strings.Contains(body, `"Reply":"B"`) || !strings.Contains(body, `"Question":"A or B?"`) {
		t.Errorf("the computer got %s", body)
	}
}

func TestTheBrainsUpkeepAndItsSettings(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("GET", "/api/brain/upkeep", ""); code != http.StatusOK || !strings.Contains(body, `"items":[]`) {
		t.Errorf("upkeep = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/brain/fix", `{"path":"me/none.md"}`); code != http.StatusNotFound {
		t.Errorf("fixing a note with nothing wrong = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"brain":{"on":false,"fixes_per_day":2}}`); code != http.StatusOK || !strings.Contains(body, `"brain":{"on":false,"index_kb":6,"most_read":50}`) {
		t.Errorf("turning it off = %d %s", code, body)
	}
	if c := k.s.Config.Get().Brain; c != (config.BrainUpkeep{Off: true}) {
		t.Errorf("the setting = %+v", c)
	}
	if code, body := k.do("POST", "/api/brain/check", `{}`); code != http.StatusOK || !strings.Contains(body, `"off":true`) {
		t.Errorf("checking now = %d %s", code, body)
	}
}

func TestTheSizeOfTheShelvesIndexesIsASetting(t *testing.T) {
	k := setup(t)
	k.pair()
	b := memory.Brain{Store: k.s.Store}
	if _, err := b.Create("me", []byte("---\nname: use-uv\ndescription: Run Python with uv\nkind: preference\nscope: global\n---\nBody.\n"), "app"); err != nil {
		t.Fatal(err)
	}
	index := func() string {
		f, _ := k.s.Store.BrainFile("me/MEMORY.md")
		return string(f.Content)
	}
	if !strings.Contains(index(), "up to 6144 bytes") {
		t.Errorf("the index by default:\n%s", index())
	}
	if code, body := k.do("POST", "/api/settings", `{"brain":{"on":true,"fixes_per_day":5,"index_kb":1}}`); code != http.StatusBadRequest {
		t.Errorf("an index of 1 KB = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"brain":{"on":true,"fixes_per_day":5,"index_kb":3}}`); code != http.StatusOK || !strings.Contains(body, `"index_kb":3`) {
		t.Errorf("an index of 3 KB = %d %s", code, body)
	}
	if c := k.s.Config.Get().Brain; c.IndexKB != 3 || !strings.Contains(index(), "up to 3072 bytes") {
		t.Errorf("the setting = %+v, and the index:\n%s", c, index())
	}
	if code, body := k.do("POST", "/api/settings", `{"brain":{"on":true,"fixes_per_day":5}}`); code != http.StatusOK || !strings.Contains(body, `"index_kb":3`) {
		t.Errorf("a change that does not say the size = %d %s", code, body)
	}
	k.do("POST", "/api/settings", `{"brain":{"on":true,"fixes_per_day":5,"index_kb":6}}`)
	if c := k.s.Config.Get().Brain; c.IndexKB != 0 || !strings.Contains(index(), "up to 6144 bytes") {
		t.Errorf("back to the default = %+v, and the index:\n%s", c, index())
	}
	if code, body := k.do("POST", "/api/settings", `{"brain":{"on":true,"fixes_per_day":5,"most_read":101}}`); code != http.StatusBadRequest {
		t.Errorf("101 notes read most = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"brain":{"on":true,"fixes_per_day":5,"most_read":8}}`); code != http.StatusOK || !strings.Contains(body, `"most_read":8`) {
		t.Errorf("8 notes read most = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"brain":{"on":true,"fixes_per_day":5}}`); code != http.StatusOK || k.s.Config.Get().Brain.MostReadNotes() != 8 {
		t.Errorf("a change that does not say how many read most = %d %s", code, body)
	}
	k.do("POST", "/api/settings", `{"brain":{"on":true,"fixes_per_day":5,"most_read":50}}`)
	if c := k.s.Config.Get().Brain; c.MostRead != 0 {
		t.Errorf("back to the default = %+v", c)
	}
}

func TestATaskCutOnAComputerGoesOnOnlyWithWhatItHad(t *testing.T) {
	k := setup(t)
	k.pair()
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var desk struct{ Token string }
	json.Unmarshal([]byte(body), &desk)
	person := k.token
	cut := func(id, report string) store.Task {
		t.Helper()
		k.token = desk.Token
		if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, id) {
			t.Fatalf("the computer got %s", body)
		}
		if code, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1,"running":["`+id+`"]}`); code != http.StatusOK {
			t.Fatalf("the computer saying it runs it = %d %s", code, body)
		}
		if report != "" {
			if code, body := k.do("POST", "/api/worker/tasks/"+id+"/report", `{"report":`+report+`}`); code != http.StatusOK {
				t.Fatalf("sending the report so far = %d %s", code, body)
			}
		}
		k.token = person
		if code, body := k.do("GET", "/api/tasks/"+id, ""); code != http.StatusOK || strings.Contains(body, `"cut":true`) {
			t.Errorf("the running task = %d %s", code, body)
		}
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
			if n, _ := k.s.Store.Lapse(0); n > 0 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		got, _ := k.s.Store.Get(id)
		return got
	}
	// A task cut goes back to the queue on its own the first time, to go on in the session its agent left or, when it
	// never got that far, to start anew, and waits for a person when it is cut again in the same round.
	lapse := func(text, report string) string {
		t.Helper()
		task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: text, Machine: "desk"})
		got, back := cut(task.ID, report), ""
		if report != "" {
			back = store.ComputerBack
		}
		if got.State != store.Queued || got.Reply != back {
			t.Fatalf("the task cut once did not go back to the queue: %s %q", got.State, got.Reply)
		}
		k.token = desk.Token
		if report != "" {
			// The computer that still runs the cut run is told to stop it, and is not given the task again meanwhile.
			var c Claimed
			_, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1,"running":["`+task.ID+`"]}`)
			if err := json.Unmarshal([]byte(body), &c); err != nil || len(c.Tasks) != 0 || !slices.Contains(c.Stop, task.ID) {
				t.Errorf("the computer that still ran the cut run got %s", body)
			}
		}
		if code, body := k.do("POST", "/api/worker/tasks/"+task.ID+"/finish", `{"state":"cancelled","report":{}}`); code != http.StatusOK {
			t.Errorf("the late end of the cut run = %d %s", code, body)
		}
		k.token = person
		if again, _ := k.s.Store.Get(task.ID); again.State != store.Queued {
			t.Fatalf("the late end of the cut run left the queued task %s", again.State)
		}
		got = cut(task.ID, report)
		if got.State != store.NeedsHuman || !strings.HasPrefix(got.Error, "the computer running it, desk, stopped answering at ") {
			t.Fatalf("the task did not lapse: %s %q", got.State, got.Error)
		}
		return task.ID
	}

	early := lapse("Cut while cloning", "")
	if code, body := k.do("POST", "/api/tasks/"+early+"/answer", `{"answer":"go on"}`); code != http.StatusBadRequest ||
		!strings.Contains(body, "never got to work") || !strings.Contains(body, "before it had a worktree") || !strings.Contains(body, "a new task is the way") {
		t.Errorf("going on with a task cut before it had a worktree = %d %s", code, body)
	}

	started := lapse("Cut while its agent worked", `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"},"Cut":true}]}`)
	gone := lapse("Cut, and its worktree went", `{"Worktree":{"Dir":"/w/y"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s2"},"Cut":true}],`+
		`"Lost":"its worktree, /w/y, is gone from the computer that ran it"}`)
	if code, body := k.do("GET", "/api/tasks/"+started, ""); !strings.Contains(body, `"can_go_on":true`) || !strings.Contains(body, `"cut":true`) {
		t.Errorf("the cut task = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/tasks/"+started+"/answer", `{"answer":"go on"}`); code != http.StatusOK || !strings.Contains(body, "desk") {
		t.Errorf("going on with a task cut with its worktree and session = %d %s", code, body)
	}

	if code, body := k.do("POST", "/api/tasks/"+gone+"/answer", `{"answer":"go on"}`); code != http.StatusBadRequest ||
		!strings.Contains(body, "is gone from the computer that ran it, so a new task is the way") {
		t.Errorf("going on with a task whose worktree is gone = %d %s", code, body)
	}

	k.token = desk.Token
	if code, _ := k.do("POST", "/api/worker/tasks/"+gone+"/report", `{"report":{}}`); code != http.StatusConflict {
		t.Errorf("a report so far of a task that does not run = %d", code)
	}
}

func TestTheUserPicksAnOptionOfTheDecisionATaskWaitsOn(t *testing.T) {
	k := setup(t)
	k.pair()
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Add a flag"})
	k.s.Store.Start(task.ID)
	report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1","Text":"Looked."},` +
		`"Asked":"A or B?"}],"Question":"A or B?","Decision":{"question":"A or B?","options":[{"label":"A","effect":"a"},` +
		`{"label":"B","effect":"b"}],"recommended":2}}`
	if err := k.s.Store.Finish(task.ID, store.Waiting, json.RawMessage(report), ""); err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("GET", "/api/tasks/"+task.ID, ""); code != http.StatusOK ||
		!strings.Contains(body, `"decision":{"question":"A or B?","options":[{"option":1,"label":"A","effect":"a"},{"option":2,"label":"B","effect":"b"}],"recommended":2}`) {
		t.Errorf("the task = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/tasks/"+task.ID+"/answer", `{"option":2,"note":"And a test."}`); code != http.StatusOK || !strings.Contains(body, `"state":"queued"`) {
		t.Fatalf("picking = %d %s", code, body)
	}
	if got, _ := k.s.Store.Get(task.ID); got.Reply != "The user chose: B\n\nThe user adds: And a test." {
		t.Errorf("the agent hears %q", got.Reply)
	}
}

func TestATaskThatAsksWithADecisionIsNewsWithItsQuestionAndTheRecommended(t *testing.T) {
	now := time.Now()
	task := store.Task{ID: "t1", Source: "/code/api", Text: "Add a flag", State: store.Waiting, Finished: now,
		Report: json.RawMessage(`{"Question":"A or B?\n\n1. A\n2. B (recommended)","Decision":{"question":"A or B?",` +
			`"options":[{"label":"A","effect":"a"},{"label":"B","effect":"b"}],"recommended":2}}`)}
	h, ok := taskNews(task, now)
	if !ok || h.Kind != hWaiting {
		t.Fatalf("news = %+v, %v", h, ok)
	}
	if n := h.notice("es"); n.Title != "Un trabajo te pregunta · api" || n.Body != "A or B?\nRecomendada: B" {
		t.Errorf("notice = %+v", n)
	}
	if n := h.notice("en"); n.Title != "A piece of work asks you · api" || n.Body != "A or B?\nRecommended: B" {
		t.Errorf("notice = %+v", n)
	}
}

// What kamar recommends in a question of its own is said in the language of each device, whichever kamar writes in.
func TestWhatKamarRecommendsIsSaidInTheLanguageOfTheDevice(t *testing.T) {
	k := setup(t)
	for name, tc := range map[string]struct {
		ask    func(es bool) *factory.Decision
		en, es string
	}{
		"another round": {func(es bool) *factory.Decision { return factory.ReviewerStop(2, "- fix it", es) }, "Another round", "Otra ronda"},
		"look":          {func(es bool) *factory.Decision { return factory.RepeatStop("a.go:1 it breaks", "- fix it", true, es) }, "Look at it yourself", "Mirarlo tú"},
		"publish": {func(es bool) *factory.Decision {
			d := factory.ReviewerStop(2, "- fix it", es)
			d.Recommended = 2
			return d
		}, "Open the PR as it is", "Abrir el PR como está"},
	} {
		for _, written := range []bool{false, true} {
			report, err := json.Marshal(factory.Report{NeedsHuman: true, Why: "the reviewer still finds problems after 2 rounds", Decision: tc.ask(written)})
			if err != nil {
				t.Fatal(err)
			}
			task := store.Task{ID: "t1", Source: "/code/api", Text: "Add a flag", State: store.NeedsHuman, Report: report}
			h, ok := k.s.stopNews(task, happening{Key: "t1", Subject: "Add a flag"})
			if !ok || h.Kind != hNeedsHuman {
				t.Fatalf("%s: news = %+v, %v", name, h, ok)
			}
			if body := h.notice("en").Body; !strings.HasSuffix(body, "\nRecommended: "+tc.en) {
				t.Errorf("%s, asked in Spanish %v, says in English:\n%s", name, written, body)
			}
			if body := h.notice("es").Body; !strings.HasSuffix(body, "\nRecomendada: "+tc.es) {
				t.Errorf("%s, asked in Spanish %v, says in Spanish:\n%s", name, written, body)
			}
		}
	}
}

func TestCancellingATaskInItsDecisionFromTheAppKeepsTheDevice(t *testing.T) {
	k := setup(t)
	k.pair()
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Add a flag"})
	k.s.Store.Start(task.ID)
	d, _ := json.Marshal(factory.ReviewerStop(2, "A reviewer found these problems:\n- [major] a.go:1: x\n", false))
	report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"NeedsHuman":true,"Why":"the reviewer still finds problems after 2 rounds","Decision":` + string(d) + `}`
	if err := k.s.Store.Finish(task.ID, store.NeedsHuman, json.RawMessage(report), ""); err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("POST", "/api/tasks/"+task.ID+"/answer", `{"option":4}`); code != http.StatusOK || !strings.Contains(body, `"cancelled"`) {
		t.Fatalf("cancelling in the decision = %d %s", code, body)
	}
	if got, _ := k.s.Store.Get(task.ID); got.Stopped == nil || got.Stopped.By != store.StopByUser || got.Stopped.Name != "test" || got.Stopped.Reason != "" {
		t.Errorf("the task keeps %+v", got.Stopped)
	}
}

// The app's cancel button cancels a task that waits for a person or for the user's answer, as the option to cancel it
// in its decision does, and a task that has ended still cannot be cancelled.
func TestCancellingATaskThatWaitsForAPersonFromTheApp(t *testing.T) {
	k := setup(t)
	k.pair()
	for _, state := range []store.State{store.NeedsHuman, store.Waiting} {
		task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Add a flag"})
		k.s.Store.Start(task.ID)
		d, _ := json.Marshal(factory.ReviewerStop(4, "A reviewer found these problems:\n- [major] a.go:1: x\n", false))
		report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"NeedsHuman":true,"Why":"the reviewer still finds problems after 4 rounds","Decision":` + string(d) + `}`
		if err := k.s.Store.Finish(task.ID, state, json.RawMessage(report), ""); err != nil {
			t.Fatal(err)
		}
		if code, body := k.do("POST", "/api/tasks/"+task.ID+"/cancel", `{"reason":"not worth another round"}`); code != http.StatusOK || !strings.Contains(body, `"cancelled"`) {
			t.Fatalf("cancelling a task %s = %d %s", state, code, body)
		}
		got, _ := k.s.Store.Get(task.ID)
		if got.State != store.Cancelled || got.Stopped == nil || got.Stopped.By != store.StopByUser || got.Stopped.Name != "test" ||
			got.Stopped.Reason != "not worth another round" || got.Stopped.At.IsZero() || !strings.Contains(string(got.Report), `"Branch":"kamar/x"`) {
			t.Errorf("a task %s cancelled = %+v, stopped by %+v", state, got, got.Stopped)
		}
	}
	done, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Add a flag"})
	k.s.Store.Start(done.ID)
	k.s.Store.Finish(done.ID, store.Done, nil, "")
	if code, body := k.do("POST", "/api/tasks/"+done.ID+"/cancel", `{}`); code == http.StatusOK || !strings.Contains(body, "it has ended") {
		t.Errorf("cancelling a done task = %d %s", code, body)
	}
	if got, _ := k.s.Store.Get(done.ID); got.State != store.Done {
		t.Errorf("a done task asked to cancel is %s", got.State)
	}
}
