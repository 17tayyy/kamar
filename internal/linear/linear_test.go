package linear

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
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

// queueLinear is a Linear that answers the issues query as Linear would for the issues it holds: it applies the team,
// the key's owner and the unassigned filters the query carries, and gives them in pages after the cursor.
func queueLinear(t *testing.T, held []map[string]any) (Client, *[]call) {
	t.Helper()
	var mu sync.Mutex
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c call
		json.NewDecoder(r.Body).Decode(&c)
		mu.Lock()
		calls = append(calls, c)
		mu.Unlock()
		teams, _ := c.Variables["teams"].([]any)
		var match []map[string]any
		for _, i := range held {
			if teams != nil && !slices.Contains(teams, any(i["team"].(map[string]any)["key"])) {
				continue
			}
			a, _ := i["assignee"].(map[string]any)
			mine := a != nil && a["name"] == "Me"
			nobody := a == nil
			if !(mine || nobody && strings.Contains(c.Query, "assignee: {null: true}")) {
				continue
			}
			match = append(match, i)
		}
		from := 0
		if after, ok := c.Variables["after"].(string); ok {
			from, _ = strconv.Atoi(after)
		}
		to := min(from+int(c.Variables["first"].(float64)), len(match))
		page := map[string]any{"nodes": match[from:to], "pageInfo": map[string]any{"hasNextPage": to < len(match), "endCursor": strconv.Itoa(to)}}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"issues": page}})
	}))
	t.Cleanup(srv.Close)
	return Client{Key: "lin_api_key", URL: srv.URL}, &calls
}

func TestTheQueueOfTheTeamsIsTheOwnersAndTheUnassignedOnes(t *testing.T) {
	var held []map[string]any
	add := func(team string, n int, assignee string) {
		for range n {
			i := map[string]any{"id": "u" + strconv.Itoa(len(held)), "identifier": team + "-" + strconv.Itoa(len(held)), "title": "t", "url": "u",
				"team": map[string]any{"key": team}, "state": map[string]any{"name": "Todo", "type": "unstarted"},
				"updatedAt": time.Date(2026, 12, 1, 0, 0, len(held), 0, time.UTC), "creator": map[string]any{"name": "Ann"}}
			if assignee != "" {
				i["assignee"] = map[string]any{"name": assignee}
			}
			held = append(held, i)
		}
	}
	add("INT", 130, "")
	add("INT", 7, "Me")
	add("INT", 4, "Bob")
	add("OPS", 3, "Me")
	add("OPS", 5, "")
	c, calls := queueLinear(t, held)

	issues, err := c.Queue(context.Background(), []string{"INT"})
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, i := range issues {
		count[i.Team+":"+i.Assignee]++
		if i.Creator != "Ann" {
			t.Errorf("%s has no creator: %+v", i.Identifier, i)
		}
	}
	if len(issues) != 137 || count["INT:"] != 130 || count["INT:Me"] != 7 || len(*calls) != 2 {
		t.Errorf("INT's queue: %d issues %v in %d calls", len(issues), count, len(*calls))
	}
	if !slices.IsSortedFunc(issues, func(a, b Issue) int { return b.Updated.Compare(a.Updated) }) {
		t.Error("the queue is not the most recently updated first")
	}
	q := (*calls)[0].Query
	if !strings.Contains(q, "team: {key: {in: $teams}}") || !strings.Contains(q, "or: [{assignee: {isMe: {eq: true}}}, {assignee: {null: true}}]") ||
		!strings.Contains(q, `nin: ["completed", "canceled", "duplicate"]`) {
		t.Errorf("the query was %s", q)
	}

	*calls = nil
	mine, err := c.Queue(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 10 || strings.Contains((*calls)[0].Query, "null") || strings.Contains((*calls)[0].Query, "$teams") {
		t.Errorf("without teams: %d issues, the query %s", len(mine), (*calls)[0].Query)
	}
	for _, i := range mine {
		if i.Assignee != "Me" {
			t.Errorf("without teams %s is %q's", i.Identifier, i.Assignee)
		}
	}
}
