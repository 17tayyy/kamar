package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/store"
)

// slowLinear creates each issue once the test lets it: asked hears of each as it is asked for. It finds none by its title.
func slowLinear(t *testing.T, k *kit) (asked chan string, let chan struct{}) {
	t.Helper()
	asked, let = make(chan string, 10), make(chan struct{}, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c struct {
			Query     string
			Variables struct{ Input struct{ Title string } }
		}
		json.NewDecoder(r.Body).Decode(&c)
		if strings.Contains(c.Query, "teams(") {
			w.Write([]byte(`{"data":{"teams":{"nodes":[{"id":"team-ops","labels":{"nodes":[]}}]},"issueLabels":{"nodes":[]}}}`))
			return
		}
		if strings.Contains(c.Query, "createdAt: {gte") {
			w.Write([]byte(`{"data":{"issues":{"nodes":[]}}}`))
			return
		}
		asked <- c.Variables.Input.Title
		select {
		case <-let:
		case <-r.Context().Done():
			return
		}
		w.Write([]byte(`{"data":{"issueCreate":{"success":true,"issue":{"id":"u1","identifier":"OPS-1","title":"t","url":"https://linear.example/OPS-1","team":{"key":"OPS"},"state":{"name":"Backlog"}}}}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv(linear.EndpointEnv, srv.URL)
	k.s.Strange.LinearKey = func() (string, error) { return "key", nil }
	return asked, let
}

func (k *kit) hears(asked chan string, title string) {
	k.t.Helper()
	select {
	case got := <-asked:
		if got != title {
			k.t.Fatalf("Linear was asked for %q, not %q", got, title)
		}
	case <-time.After(10 * time.Second):
		k.t.Fatalf("Linear was never asked for %q", title)
	}
}

func (k *kit) made(id string) string {
	k.t.Helper()
	p, err := k.s.Store.GetProposal(id)
	if err != nil {
		k.t.Fatal(err)
	}
	var out []string
	for _, it := range p.Items {
		out = append(out, it.Made.State)
	}
	return strings.Join(out, " ")
}

// The app counts one thing less while it waits for the answer, and the server too once the proposal is decided: the
// answer comes with the issues still to create.
func TestDecidingIssuesSoonAnswersBeforeTheyAreCreated(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Work = &busy.Work{}
	asked, let := slowLinear(t, k)
	issue := func(title string) store.Item {
		return store.Item{Kind: store.ItemIssue, Title: title, Team: "OPS", Body: "x"}
	}
	p, err := k.s.Store.Propose(store.Proposal{Why: "w", Items: []store.Item{issue("One"), issue("Two")}})
	if err != nil {
		t.Fatal(err)
	}
	waits := func() (frame, board int) {
		t.Helper()
		var f struct{ Waiting int }
		var b struct{ Waiting []struct{ Kind string } }
		for path, v := range map[string]any{"/api/frame": &f, "/api/board": &b} {
			code, body := k.do("GET", path, "")
			if err := json.Unmarshal([]byte(body), v); code != http.StatusOK || err != nil {
				t.Fatalf("%s = %d %s", path, code, body)
			}
		}
		return f.Waiting, len(b.Waiting)
	}
	if frame, board := waits(); frame != 1 || board != 1 {
		t.Fatalf("before it is decided the bar has %d and the board %d", frame, board)
	}

	code, body := k.do("POST", "/api/proposals/"+p.ID+"/decide", `{"keep":[1,2],"soon":true}`)
	if code != http.StatusOK || !strings.Contains(body, `"approved"`) {
		t.Fatalf("deciding it = %d %s", code, body)
	}
	k.hears(asked, "One")
	if frame, board := waits(); frame != 0 || board != 0 || k.made(p.ID) != "creating waits" {
		t.Errorf("halfway the bar has %d, the board %d and the issues are %q", frame, board, k.made(p.ID))
	}
	if k.s.Work.Now()[busy.Publish] != 1 {
		t.Errorf("kamar could restart with the issues halfway: %v", k.s.Work.Now())
	}
	if code, body := k.do("POST", "/api/proposals/"+p.ID+"/decide", `{"keep":[1,2],"soon":true}`); code != http.StatusConflict {
		t.Errorf("deciding it twice = %d %s", code, body)
	}
	let <- struct{}{}
	k.hears(asked, "Two")
	let <- struct{}{}
	k.s.turns.Wait()
	if got := k.made(p.ID); got != "created created" || len(asked) != 0 || len(k.s.Work.Now()) != 0 {
		t.Errorf("in the end the issues are %q, %d more were asked for, and it does %v", got, len(asked), k.s.Work.Now())
	}

	// The same with those that were not created, and with a kamar that stops halfway, which ends the one it has.
	for i := range p.Items {
		k.s.Store.ChangeItem(p.ID, i, func(it *store.Item) bool { it.Made = &store.IssueMade{State: store.IssueFailed}; return true })
	}
	if code, body := k.do("POST", "/api/proposals/"+p.ID+"/retry", `{"soon":true}`); code != http.StatusOK || !strings.Contains(body, store.IssueWaits) {
		t.Fatalf("trying again = %d %s", code, body)
	}
	k.hears(asked, "One")
	k.stop()
	let <- struct{}{}
	k.s.turns.Wait()
	if got := k.made(p.ID); got != "created waits" {
		t.Errorf("once kamar stops halfway the issues are %q", got)
	}
}
