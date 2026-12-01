package linear

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type call struct {
	Query     string
	Variables map[string]any
}

// fakeLinear answers each query with the reply whose key the query contains, and keeps the calls it got.
func fakeLinear(t *testing.T, replies map[string]string) (Client, *[]call) {
	t.Helper()
	var mu sync.Mutex
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "lin_api_key" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"errors":[{"message":"Authentication required"}]}`))
			return
		}
		var c call
		json.NewDecoder(r.Body).Decode(&c)
		mu.Lock()
		calls = append(calls, c)
		mu.Unlock()
		for key, reply := range replies {
			if strings.Contains(c.Query, key) {
				w.Write([]byte(reply))
				return
			}
		}
		w.Write([]byte(`{"errors":[{"message":"unexpected query"}]}`))
	}))
	t.Cleanup(srv.Close)
	return Client{Key: "lin_api_key", URL: srv.URL}, &calls
}

func TestLabeled(t *testing.T) {
	c, calls := fakeLinear(t, map[string]string{"issues(": `{"data":{"issues":{"nodes":[
		{"id":"u1","identifier":"ENG-1","title":"Fix the pager","description":"It skips a page.","url":"https://linear.app/acme/issue/ENG-1","team":{"key":"ENG"},"project":{"name":"API"},"state":{"name":"Todo","type":"unstarted"},
		 "updatedAt":"2026-11-16T10:00:00Z","priority":2,"priorityLabel":"High","assignee":{"name":"Ada"},"labels":{"nodes":[{"name":"Agent"}]}},
		{"id":"u2","identifier":"ENG-2","title":"No words","description":null,"url":"u","team":{"key":"ENG"},"project":null,"state":{"name":"Backlog"}}]}}}`})
	issues, err := c.Labeled(context.Background(), "Agent", []string{"ENG"})
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 2 || !reflect.DeepEqual(issues[0], Issue{ID: "u1", Identifier: "ENG-1", Title: "Fix the pager", Description: "It skips a page.",
		URL: "https://linear.app/acme/issue/ENG-1", Team: "ENG", Project: "API", State: "Todo", StateType: "unstarted",
		Updated: time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC), Priority: 2, PriorityLabel: "High", Assignee: "Ada", Labels: []string{"Agent"}}) ||
		!issues[0].HasLabel("agent") || issues[1].Project != "" || issues[1].Description != "" || issues[1].Assignee != "" {
		t.Errorf("issues = %+v", issues)
	}
	q := (*calls)[0]
	if q.Variables["label"] != "Agent" || !strings.Contains(q.Query, `labels: {some: {name: {eqIgnoreCase: $label}}}`) ||
		!strings.Contains(q.Query, `nin: ["completed", "canceled", "duplicate"]`) {
		t.Errorf("the query was %+v", q)
	}
}

func TestIssue(t *testing.T) {
	c, calls := fakeLinear(t, map[string]string{"issue(": `{"data":{"issue":{"id":"u1","identifier":"ENG-1","title":"Fix the pager","description":null,"url":"u","team":{"key":"ENG"},"project":null,"state":{"name":"Done"}}}}`})
	i, err := c.Issue(context.Background(), "ENG-1")
	if err != nil || i.Identifier != "ENG-1" || i.Team != "ENG" || i.State != "Done" || (*calls)[0].Variables["id"] != "ENG-1" {
		t.Errorf("Issue = %+v, %v", i, err)
	}
}

func TestCommentAndMove(t *testing.T) {
	c, calls := fakeLinear(t, map[string]string{
		"commentCreate":  `{"data":{"commentCreate":{"success":true}}}`,
		"workflowStates": `{"data":{"workflowStates":{"nodes":[{"id":"s-review","name":"In Review"}]}}}`,
		"issueUpdate":    `{"data":{"issueUpdate":{"success":true}}}`,
	})
	if err := c.Comment(context.Background(), "ENG-1", "kamar took this"); err != nil {
		t.Fatal(err)
	}
	if err := c.Move(context.Background(), "ENG-1", "ENG", "in review"); err != nil {
		t.Fatal(err)
	}
	got := *calls
	if len(got) != 3 || got[0].Variables["body"] != "kamar took this" || got[0].Variables["issue"] != "ENG-1" ||
		got[1].Variables["team"] != "ENG" || got[1].Variables["name"] != "in review" || got[2].Variables["state"] != "s-review" {
		t.Errorf("calls = %+v", got)
	}
}

func TestErrorsSayWhatLinearSaid(t *testing.T) {
	c, _ := fakeLinear(t, map[string]string{"workflowStates": `{"data":{"workflowStates":{"nodes":[]}}}`})
	if err := c.Move(context.Background(), "ENG-1", "ENG", "Shipped"); err == nil || !strings.Contains(err.Error(), `no state named "Shipped"`) {
		t.Errorf("a missing state: %v", err)
	}
	c.Key = "wrong"
	if _, err := c.Viewer(context.Background()); err == nil || !strings.Contains(err.Error(), "Authentication required") {
		t.Errorf("a wrong key: %v", err)
	}
}

func TestOpenIssues(t *testing.T) {
	c, calls := fakeLinear(t, map[string]string{"issues(": `{"data":{"issues":{"nodes":[
		{"id":"u1","identifier":"ENG-1","title":"Fix the pager","description":"d","url":"u","team":{"key":"ENG"},"project":null,"state":{"name":"Todo"}}]}}}`})
	issues, err := c.Open(context.Background(), []string{"ENG"}, "pager", 20)
	if err != nil || len(issues) != 1 || issues[0].Identifier != "ENG-1" {
		t.Fatalf("Open = %+v, %v", issues, err)
	}
	q := (*calls)[0]
	if !strings.Contains(q.Query, "team: {key: {in: $teams}}") || !strings.Contains(q.Query, "title: {containsIgnoreCase: $term}") || q.Variables["term"] != "pager" {
		t.Errorf("the query was %+v", q)
	}
	if _, err := c.Open(context.Background(), nil, "", 20); err != nil {
		t.Fatal(err)
	}
	if q := (*calls)[1]; !strings.Contains(q.Query, "assignee: {isMe: {eq: true}}") || strings.Contains(q.Query, "$term") || strings.Contains(q.Query, "$teams") {
		t.Errorf("without teams the query was %+v", q)
	}
}

func TestCommentsComeOldestFirst(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"issue":{"comments":{"nodes":[
			{"body":"third","createdAt":"2026-11-12T09:00:00Z","user":{"name":"Ada"}},
			{"body":"first","createdAt":"2026-11-10T09:00:00Z","user":null},
			{"body":"second","createdAt":"2026-11-11T09:00:00Z","user":{"name":"Bob"}}]}}}}`))
	}))
	defer srv.Close()
	cs, err := Client{Key: "k", URL: srv.URL}.Comments(context.Background(), "ENG-1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 2 || cs[0].Body != "second" || cs[0].Author != "Bob" || cs[1].Body != "third" {
		t.Errorf("comments = %+v", cs)
	}
}

func TestALocalLinearStandsForLinearsAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"viewer":{"name":"Local"}}}`))
	}))
	defer srv.Close()
	t.Setenv(EndpointEnv, srv.URL)
	if who, err := (Client{Key: "k"}).Viewer(context.Background()); err != nil || who != "Local" {
		t.Errorf("Viewer = %q, %v", who, err)
	}
}

func TestCreate(t *testing.T) {
	c, calls := fakeLinear(t, map[string]string{
		"teams(":      `{"data":{"teams":{"nodes":[{"id":"team-1","labels":{"nodes":[{"id":"l-bug","name":"Bug"}]}}]},"issueLabels":{"nodes":[{"id":"l-prod","name":"prod"}]}}}`,
		"issueCreate": `{"data":{"issueCreate":{"success":true,"issue":{"id":"u9","identifier":"OPS-9","title":"Expire the cache","url":"https://linear.app/acme/issue/OPS-9","team":{"key":"OPS"},"state":{"name":"Backlog"}}}}}`,
	})
	i, missing, err := c.Create(context.Background(), "OPS", "Expire the cache", "It grows.", []string{"bug", "Prod", "nope"})
	if err != nil {
		t.Fatal(err)
	}
	if i.Identifier != "OPS-9" || i.URL != "https://linear.app/acme/issue/OPS-9" || !reflect.DeepEqual(missing, []string{"nope"}) {
		t.Fatalf("issue %+v, missing %v", i, missing)
	}
	in := (*calls)[1].Variables["input"].(map[string]any)
	if in["teamId"] != "team-1" || in["title"] != "Expire the cache" || in["description"] != "It grows." ||
		!reflect.DeepEqual(in["labelIds"], []any{"l-bug", "l-prod"}) {
		t.Errorf("created with %v", in)
	}
}

func TestCreateInATeamLinearDoesNotHave(t *testing.T) {
	c, calls := fakeLinear(t, map[string]string{"teams(": `{"data":{"teams":{"nodes":[]},"issueLabels":{"nodes":[]}}}`})
	if _, _, err := c.Create(context.Background(), "NOPE", "x", "", nil); err == nil || !strings.Contains(err.Error(), "no team NOPE") {
		t.Fatalf("err = %v", err)
	}
	if len(*calls) != 1 {
		t.Errorf("it went on to create it: %+v", *calls)
	}
}
