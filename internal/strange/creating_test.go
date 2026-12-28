package strange

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/store"
)

// linearThat has a Linear answer each issue it is asked to create as on says of its title, with the titles it created.
func linearThat(t *testing.T, on func(title string, w http.ResponseWriter) (created bool)) func() []string {
	t.Helper()
	var mu sync.Mutex
	var titles []string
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
		title := c.Variables.Input.Title
		if !on(title, w) {
			return
		}
		mu.Lock()
		titles = append(titles, title)
		mu.Unlock()
		w.Write([]byte(`{"data":{"issueCreate":{"success":true,"issue":{"id":"u1","identifier":"OPS-1","title":"t","url":"https://linear.example/OPS-1","team":{"key":"OPS"},"state":{"name":"Backlog"}}}}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv(linear.EndpointEnv, srv.URL)
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), titles...)
	}
}

func proposed(t *testing.T, s *Strange, titles ...string) store.Proposal {
	t.Helper()
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: "/code/api", Base: "main", Linear: config.LinearRepo{Team: "OPS"}}}})
	s.LinearKey = func() (string, error) { return "lin_key", nil }
	var issues []string
	for _, title := range titles {
		issues = append(issues, `{"title":"`+title+`","body":"x"}`)
	}
	task := doneReport(t, s, `{"ReportOnly":true,"Written":"x","Issues":[`+strings.Join(issues, ",")+`]}`)
	s.Reported(context.Background(), task.ID)
	ps, err := s.Store.Proposals("", true, 10)
	if err != nil || len(ps) != 1 {
		t.Fatalf("proposals = %+v, %v", ps, err)
	}
	return ps[0]
}

func statesOf(p store.Proposal) string {
	var out []string
	for _, it := range p.Items {
		if it.Made == nil {
			out = append(out, "-")
			continue
		}
		out = append(out, it.Made.State)
	}
	return strings.Join(out, " ")
}

func TestIssuesGoOnBeingCreatedAfterTheRequestIsCut(t *testing.T) {
	s, _ := setup(t)
	ctx, cut := context.WithCancel(context.Background())
	var p store.Proposal
	kept := ""
	created := linearThat(t, func(title string, _ http.ResponseWriter) bool {
		if title == "Two" {
			cut()
			now, _ := s.Store.GetProposal(p.ID)
			kept = statesOf(now)
		}
		return true
	})
	p = proposed(t, s, "One", "Two", "Three", "Four")
	if _, err := s.Decide(ctx, p.ID, []int{1, 2, 3}, false); err != nil {
		t.Fatal(err)
	}
	if kept != "created creating waits -" {
		t.Errorf("while the second was created, the proposal had %q", kept)
	}
	now, _ := s.Store.GetProposal(p.ID)
	if got := strings.Join(created(), " "); got != "One Two Three" || statesOf(now) != "created created created -" {
		t.Errorf("created %q, kept %q", got, statesOf(now))
	}
}

func TestOnlyTheIssuesThatWereNotCreatedAreTriedAgain(t *testing.T) {
	s, _ := setup(t)
	down := true
	created := linearThat(t, func(title string, w http.ResponseWriter) bool {
		switch {
		case down && title == "Refused":
			w.Write([]byte(`{"errors":[{"message":"no room"}]}`))
			return false
		case down && title == "Lost":
			// It takes the request and cuts the answer.
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return false
		}
		return true
	})
	p := proposed(t, s, "Fine", "Refused", "Lost")
	got, err := s.Decide(context.Background(), p.ID, []int{1, 2, 3}, false)
	if err != nil {
		t.Fatal(err)
	}
	if statesOf(got) != "created failed unsure" || got.Items[1].Made.Why != store.IssueRefused || !strings.Contains(got.Items[1].Made.Detail, "no room") {
		t.Fatalf("states %q, %+v", statesOf(got), got.Items[1].Made)
	}
	down = false
	again := func(items ...int) (store.Proposal, error) {
		p, err := s.WaitAgain(p.ID, items)
		if err != nil {
			return p, err
		}
		return s.CreateIssues(context.Background(), p)
	}
	if got, err = again(); err != nil || statesOf(got) != "created created unsure" {
		t.Fatalf("after trying again: %q, %v", statesOf(got), err)
	}
	if got, err = again(); err != nil || strings.Join(created(), " ") != "Fine Refused" {
		t.Errorf("a second press created %v, %v", created(), err)
	}
	if got, err = again(3); err != nil || statesOf(got) != "created created created" {
		t.Errorf("the one the user asked for by hand: %q, %v", statesOf(got), err)
	}
	if all := strings.Join(created(), " "); all != "Fine Refused Lost" {
		t.Errorf("created %q", all)
	}
}

func TestPressingTwiceCreatesEachIssueOnce(t *testing.T) {
	s, _ := setup(t)
	created := linearThat(t, func(string, http.ResponseWriter) bool { return true })
	p := proposed(t, s, "One", "Two")
	var all sync.WaitGroup
	var mu sync.Mutex
	took := 0
	for range 4 {
		all.Go(func() {
			if _, err := s.Decide(context.Background(), p.ID, []int{1, 2}, false); err == nil {
				mu.Lock()
				took++
				mu.Unlock()
			}
		})
	}
	all.Wait()
	if took != 1 || len(created()) != 2 {
		t.Errorf("%d decisions were taken and created %v", took, created())
	}
}

func TestAKamarThatRestartsGoesOnWithTheIssuesItHadNotAskedFor(t *testing.T) {
	s, _ := setup(t)
	created := linearThat(t, func(string, http.ResponseWriter) bool { return true })
	p := proposed(t, s, "Asked for", "Not yet")
	if _, err := s.Store.Approve(p.ID, []int{0, 1}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Store.ChangeItem(p.ID, 0, func(it *store.Item) bool { it.Made.State = store.IssueCreating; return true }); err != nil {
		t.Fatal(err)
	}
	if err := s.ResumeIssues(context.Background()); err != nil {
		t.Fatal(err)
	}
	now, _ := s.Store.GetProposal(p.ID)
	if statesOf(now) != "unsure created" || strings.Join(created(), " ") != "Not yet" {
		t.Errorf("states %q, created %v", statesOf(now), created())
	}
}

func TestAProposalOfANewRoundSaysWhichTookItsPlace(t *testing.T) {
	s, _ := setup(t)
	old := proposed(t, s, "One")
	if err := s.Store.Finish(old.Items[0].Target, store.Done, json.RawMessage(`{"ReportOnly":true,"Written":"x","Issues":[{"title":"Two"}]}`), ""); err != nil {
		t.Fatal(err)
	}
	s.Reported(context.Background(), old.Items[0].Target)
	ps, _ := s.Store.Proposals("", true, 10)
	was, _ := s.Store.GetProposal(old.ID)
	if len(ps) != 1 || was.State != store.Superseded || was.ReplacedBy != ps[0].ID {
		t.Errorf("the one before is %s, replaced by %q; waiting: %+v", was.State, was.ReplacedBy, ps)
	}
}
