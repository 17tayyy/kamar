package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

func TestTheChangesOfARunningTaskAreWhatItsWorktreeChangesNow(t *testing.T) {
	k := setup(t)
	k.pair()
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var desk struct{ Token string }
	json.Unmarshal([]byte(body), &desk)
	person := k.token
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Add a flag", Machine: "desk"})
	k.token = desk.Token
	_, claimed := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	if !strings.Contains(claimed, task.ID) || !strings.Contains(claimed, `"live_every":5000000000`) || !strings.Contains(claimed, `"live_limit":2097152`) {
		t.Fatalf("the computer got %s", claimed)
	}
	report := `{"Worktree":{"Dir":"/w/x"},"Changes":[{"path":"old.go","status":"modified"}],"Rounds":[{"Number":1,"Cut":true}]}`
	if code, body := k.do("POST", "/api/worker/tasks/"+task.ID+"/report", `{"report":`+report+`}`); code != http.StatusOK {
		t.Fatalf("sending the report so far = %d %s", code, body)
	}

	k.token = person
	if code, body := k.do("GET", "/api/tasks/"+task.ID+"/changes", ""); code != http.StatusOK || !strings.Contains(body, `"old.go"`) ||
		strings.Contains(body, `"live"`) || !strings.Contains(body, `"every":5`) {
		t.Errorf("the changes before the computer sent any = %d %s", code, body)
	}

	live := `{"files":[{"path":"new.go","status":"added","additions":1,"deletions":0,"patch":"@@ -0,0 +1 @@\n+package x","touched":"2026-01-02T03:04:05Z"}],` +
		`"commits":[{"sha":"abc","subject":"Start","author":"Ada","date":"2026-01-02T03:00:00Z"}],"at":"2026-01-02T03:04:06Z"}`
	k.token = desk.Token
	if code, body := k.do("POST", "/api/worker/tasks/"+task.ID+"/live", `{"changes":`+live+`}`); code != http.StatusOK {
		t.Fatalf("sending the live changes = %d %s", code, body)
	}
	k.token = person
	code, body := k.do("GET", "/api/tasks/"+task.ID+"/changes", "")
	if code != http.StatusOK || !strings.Contains(body, `"live":true`) || !strings.Contains(body, `"new.go"`) || strings.Contains(body, `"old.go"`) ||
		!strings.Contains(body, `"at":"2026-01-02T03:04:06Z"`) || !strings.Contains(body, `"touched":"2026-01-02T03:04:05Z"`) || !strings.Contains(body, `"subject":"Start"`) {
		t.Errorf("the changes of the running task = %d %s", code, body)
	}

	var first struct{ Seen, Now time.Time }
	json.Unmarshal([]byte(body), &first)
	if first.Seen.IsZero() || first.Now.Before(first.Seen) {
		t.Errorf("when the computer last looked = %s, now %s", first.Seen, first.Now)
	}
	k.s.Store.DB().Exec(`UPDATE live_changes SET at = '2026-01-01T00:00:00Z'`)
	k.token = desk.Token
	if code, body := k.do("POST", "/api/worker/tasks/"+task.ID+"/live", `{"changes":null}`); code != http.StatusOK {
		t.Fatalf("saying the changes are the same = %d %s", code, body)
	}
	k.token = person
	_, body = k.do("GET", "/api/tasks/"+task.ID+"/changes", "")
	var again struct{ Seen time.Time }
	json.Unmarshal([]byte(body), &again)
	if !again.Seen.After(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) || !strings.Contains(body, `"new.go"`) {
		t.Errorf("after the computer looked again = %s", body)
	}

	if err := k.s.Store.Finish(task.ID, store.Done, json.RawMessage(`{"Changes":[{"path":"final.go","status":"added"}]}`), ""); err != nil {
		t.Fatal(err)
	}
	code, body = k.do("GET", "/api/tasks/"+task.ID+"/changes", "")
	if code != http.StatusOK || !strings.Contains(body, `"final.go"`) || strings.Contains(body, `"live"`) || !strings.Contains(body, `"every":0`) {
		t.Errorf("the changes once the round ended = %d %s", code, body)
	}
	if data, _, _ := k.s.Store.LiveChangesOf(task.ID); data != nil {
		t.Errorf("the live changes outlived the run: %s", data)
	}
	k.token = desk.Token
	if code, _ := k.do("POST", "/api/worker/tasks/"+task.ID+"/live", `{"changes":`+live+`}`); code != http.StatusConflict {
		t.Errorf("live changes of a task that does not run = %d", code)
	}
}

func TestHowTheChangesOfARunningTaskFollowItIsASetting(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("GET", "/api/settings", ""); code != http.StatusOK || !strings.Contains(body, `"live_changes":{"on":true,"every":5,"max_mb":2}`) {
		t.Errorf("the settings = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"live_changes":{"on":true,"every":1,"max_mb":2}}`); code != http.StatusBadRequest {
		t.Errorf("reading the worktree every second = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"live_changes":{"on":false,"every":10,"max_mb":4}}`); code != http.StatusOK ||
		!strings.Contains(body, `"live_changes":{"on":false,"every":10,"max_mb":4}`) {
		t.Errorf("changing them = %d %s", code, body)
	}
	if l := k.s.Config.Get().Live; !l.Off || l.Interval() != 0 || l.Every != "10s" || l.Limit() != 4<<20 {
		t.Errorf("kamar.yaml has %+v", l)
	}
	if code, body := k.do("POST", "/api/settings", `{"live_changes":{"on":true,"every":5,"max_mb":2}}`); code != http.StatusOK {
		t.Errorf("back to the defaults = %d %s", code, body)
	}
	if l := k.s.Config.Get().Live; l.Off || l.Every != "" || l.MaxMB != 0 {
		t.Errorf("the defaults are written in kamar.yaml: %+v", l)
	}
}
