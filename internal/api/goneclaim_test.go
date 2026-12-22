package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

// A worker that stops leaves its claim behind: the work the server has goes to the next claim, not to that one.
func TestAClaimWhoseComputerIsGoneTakesNoWork(t *testing.T) {
	k := setup(t)
	k.pair()
	publish, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "to publish", Machine: "desk"})
	if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, publish.ID) {
		t.Fatalf("the desk was not handed the task: %s", body)
	}
	if err := k.s.Store.Finish(publish.ID, store.Done, json.RawMessage(`{}`), ""); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.AskPublish(publish.ID); err != nil {
		t.Fatal(err)
	}
	queued, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "to run", Machine: "desk"})

	ctx, gone := context.WithCancel(context.Background())
	gone()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, k.url+"/api/worker/claim",
		strings.NewReader(`{"machine":"desk","slots":3,"wait":1}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	k.s.Handler().ServeHTTP(httptest.NewRecorder(), req)
	if seen, err := k.s.Store.Machines(); err != nil || len(seen) != 1 || seen[0].Slots != 3 {
		t.Fatalf("the claim did not reach the server: %+v, %v", seen, err)
	}

	if got, _ := k.s.Store.Get(queued.ID); got.State != store.Queued {
		t.Errorf("the task was handed to a claim whose computer is gone: %s", got.State)
	}
	_, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	var next Claimed
	if err := json.Unmarshal([]byte(body), &next); err != nil {
		t.Fatal(err)
	}
	if len(next.Publish) != 1 || next.Publish[0].Task.ID != publish.ID || len(next.Tasks) != 1 || next.Tasks[0].Task.ID != queued.ID {
		t.Errorf("the next claim was not handed the publishing and the task: %s", body)
	}
}
