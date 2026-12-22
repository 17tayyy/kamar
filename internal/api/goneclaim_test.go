package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// claimIn has the kit's device claim work in a request that ends with ctx, and returns the answer.
func (k *kit) claimIn(ctx context.Context, body string) string {
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, k.url+"/api/worker/claim", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	w := httptest.NewRecorder()
	k.s.Handler().ServeHTTP(w, req)
	return w.Body.String()
}

// A worker that stops leaves its claim behind: the work the server has goes to the next claim, not to that one.
func TestAClaimWhoseComputerIsGoneTakesNoWork(t *testing.T) {
	k := setup(t)
	k.pair()
	publish, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "to publish", Machine: "desk"})
	merged, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "merged", Machine: "desk"})
	// Each answer hands one task.
	if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":2}`); !strings.Contains(body, publish.ID) {
		t.Fatalf("the desk was not handed the first task: %s", body)
	}
	if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":2,"running":["`+publish.ID+`"]}`); !strings.Contains(body, merged.ID) {
		t.Fatalf("the desk was not handed the second task: %s", body)
	}
	for _, task := range []store.Task{publish, merged} {
		if err := k.s.Store.Finish(task.ID, store.Done, json.RawMessage(`{}`), ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := k.s.Store.AskPublish(publish.ID); err != nil {
		t.Fatal(err)
	}
	k.s.PullClosed(context.Background(), merged.ID)
	queued, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "to run", Machine: "desk"})

	ctx, gone := context.WithCancel(context.Background())
	gone()
	k.claimIn(ctx, `{"machine":"desk","slots":3,"wait":1}`)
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
	if len(next.Publish) != 1 || next.Publish[0].Task.ID != publish.ID {
		t.Errorf("the next claim was not handed the publishing: %s", body)
	}
	if len(next.Clean) != 1 || next.Clean[0].ID != merged.ID {
		t.Errorf("the next claim was not told to clean up: %s", body)
	}
	_, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	var after Claimed
	if err := json.Unmarshal([]byte(body), &after); err != nil {
		t.Fatal(err)
	}
	if len(after.Tasks) != 1 || after.Tasks[0].Task.ID != queued.ID {
		t.Errorf("the claim after it was not handed the task: %s", body)
	}
}

// When kamar stops as it answers a claim, the computer hears of the cleanups the claim took, which are handed only once,
// and is given no work.
func TestAClaimCutAsKamarStopsAnswersWithTheCleanupsItTook(t *testing.T) {
	k := setup(t)
	k.pair()
	merged, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "merged", Machine: "desk"})
	if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, merged.ID) {
		t.Fatalf("the desk was not handed the task: %s", body)
	}
	if err := k.s.Store.Finish(merged.ID, store.Done, json.RawMessage(`{}`), ""); err != nil {
		t.Fatal(err)
	}
	k.s.PullClosed(context.Background(), merged.ID)
	queued, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "to run", Machine: "desk"})

	// The claim of an older kamar reads the clock once it took the cleanups, and before it looks for work.
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	k.s.Version = "v2"
	k.s.Now = func() time.Time { stop(); return time.Now() }
	body := k.claimIn(ctx, `{"machine":"desk","slots":1,"version":"v1","platform":"`+platform+`"}`)
	if ctx.Err() == nil {
		t.Fatal("the claim did not read the clock, so kamar never stopped")
	}
	var cut Claimed
	if err := json.Unmarshal([]byte(body), &cut); err != nil {
		t.Fatalf("the claim was not answered: %q, %v", body, err)
	}
	if len(cut.Clean) != 1 || cut.Clean[0].ID != merged.ID {
		t.Errorf("the desk is not told to clean up: %s", body)
	}
	if got, _ := k.s.Store.Get(queued.ID); len(cut.Tasks) != 0 || got.State != store.Queued {
		t.Errorf("the claim cut took the task, now %s: %s", got.State, body)
	}
}
