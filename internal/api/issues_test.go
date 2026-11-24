package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

func TestTheIssuesPageListsAndTakesIssues(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{
			{Source: "https://github.com/acme/api.git", Project: "Acme", Gates: []string{"go test ./..."}, Linear: config.LinearRepo{Team: "ENG"}},
			{Source: "https://github.com/me/kamar.git", Project: "Mine"},
		}
		c.Linear.Label = "Agent"
		return nil
	})
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/api/issues":
			w.Write([]byte(`[{"number":12,"title":"The pager skips a page","body":"Page 2 never shows.","state":"open","html_url":"https://github.com/acme/api/issues/12",
				"user":{"login":"ada"},"assignees":[{"login":"me"}],"labels":[{"name":"bug"}],"updated_at":"2026-11-16T09:00:00Z"},
				{"number":13,"title":"A pull request","state":"open","pull_request":{}}]`))
		case "/repos/me/kamar/issues":
			w.Write([]byte(`[{"number":3,"title":"Dark mode","state":"open","html_url":"u","user":{"login":"me"},"updated_at":"2026-11-15T09:00:00Z"}]`))
		case "/repos/acme/api/issues/12":
			w.Write([]byte(`{"number":12,"title":"The pager skips a page","body":"Page 2 never shows.","state":"open","html_url":"u","user":{"login":"ada"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	var mu sync.Mutex
	var linearCalls []string
	lin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c struct {
			Query     string
			Variables map[string]any
		}
		json.NewDecoder(r.Body).Decode(&c)
		mu.Lock()
		linearCalls = append(linearCalls, c.Query)
		mu.Unlock()
		eng := `{"id":"u1","identifier":"ENG-1","title":"Retry the webhook","description":"It gives up.","url":"https://linear.app/acme/issue/ENG-1",
			"updatedAt":"2026-11-16T10:00:00Z","priority":2,"priorityLabel":"High","team":{"key":"ENG"},"project":null,"state":{"name":"Todo","type":"unstarted"},
			"assignee":{"name":"Me"},"labels":{"nodes":[]}}`
		ops := `{"id":"u2","identifier":"OPS-2","title":"Rotate the keys","url":"u","updatedAt":"2026-11-14T10:00:00Z","team":{"key":"OPS"},
			"state":{"name":"Backlog","type":"backlog"},"labels":{"nodes":[]}}`
		switch {
		case strings.Contains(c.Query, "issues("):
			if !strings.Contains(c.Query, "isMe") {
				t.Errorf("the page asked Linear for more than the user's issues: %s", c.Query)
			}
			w.Write([]byte(`{"data":{"issues":{"nodes":[` + eng + `,` + ops + `]}}}`))
		case strings.Contains(c.Query, "issue(") && c.Variables["id"] == "ENG-1":
			w.Write([]byte(`{"data":{"issue":` + eng + `}}`))
		case strings.Contains(c.Query, "issue(") && c.Variables["id"] == "OPS-2":
			w.Write([]byte(`{"data":{"issue":` + ops + `}}`))
		default:
			w.Write([]byte(`{"data":{"commentCreate":{"success":true}}}`))
		}
	}))
	defer lin.Close()
	k.s.Sources = map[string]Source{
		"issue": &GitHubIssues{Config: k.s.Config, Keyed: func() bool { return true }, Access: func(ctx context.Context, source string) (github.Repo, github.Client, error) {
			r, err := github.Upstream(ctx, source)
			return r, github.Client{Token: "t", API: gh.URL}, err
		}},
		"linear": LinearIssues{Config: k.s.Config, Key: func() (string, error) { return "lin", nil }, URL: lin.URL},
	}

	type page struct {
		Issues []issueView
		GitHub sourceState
		Linear sourceState
		Repos  []string
	}
	list := func(q string) page {
		t.Helper()
		_, body := k.do("GET", "/api/issues"+q, "")
		var p page
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		return p
	}
	refs := func(p page) string {
		var out []string
		for _, i := range p.Issues {
			out = append(out, i.Ref)
		}
		return strings.Join(out, " ")
	}
	all := list("")
	if refs(all) != "ENG-1 acme/api#12 me/kamar#3 OPS-2" || all.GitHub.State != "ok" || all.Linear.State != "ok" {
		t.Fatalf("all the issues: %s %+v %+v", refs(all), all.GitHub, all.Linear)
	}
	if i := all.Issues[0]; i.Repo != "acme/api" || i.PriorityLabel != "High" || i.Kind != "linear" {
		t.Errorf("ENG-1: %+v", i)
	}
	if i := all.Issues[1]; i.Assignee != "me" || i.Repo != "acme/api" || len(i.Labels) != 1 || i.Body != "Page 2 never shows." {
		t.Errorf("acme/api#12: %+v", i)
	}
	if acme := list("?project=Acme"); refs(acme) != "ENG-1 acme/api#12" || len(acme.Repos) != 1 {
		t.Errorf("Acme's issues: %s %v", refs(acme), acme.Repos)
	}

	code, body := k.do("POST", "/api/issues/take", `{"ref":"acme/api#12","machine":"server"}`)
	var got struct{ ID, State string }
	json.Unmarshal([]byte(body), &got)
	task, _ := k.s.Store.Get(got.ID)
	if code != 200 || task.State != store.Backlog || task.Issue != "acme/api#12" || task.Source != "https://github.com/acme/api.git" ||
		!strings.HasSuffix(task.Text, "Page 2 never shows.") || strings.Contains(task.Text, "Fixes") || len(task.Gates) != 1 {
		t.Fatalf("taking a GitHub issue: %d %s %+v", code, body, task)
	}
	if code, body := k.do("POST", "/api/issues/take", `{"ref":"ENG-1","start":true}`); code != 200 || !strings.Contains(body, `"state":"queued"`) {
		t.Errorf("taking a Linear issue its team's repository takes: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/issues/take", `{"ref":"OPS-2"}`); code != 400 || !strings.Contains(body, "which repository") {
		t.Errorf("a Linear issue no repository takes: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/issues/take", `{"ref":"OPS-2","repo":"me/kamar"}`); code != 200 {
		t.Errorf("a Linear issue on the repository the user picked: %d %s", code, body)
	}
	if code, _ := k.do("POST", "/api/issues/take", `{"ref":"rm -rf"}`); code != 400 {
		t.Errorf("something that is no issue: %d", code)
	}
	mu.Lock()
	for _, q := range linearCalls {
		if strings.Contains(q, "commentCreate") || strings.Contains(q, "issueUpdate") {
			t.Errorf("kamar wrote on an issue nobody handed it: %s", q)
		}
	}
	mu.Unlock()
	after := list("")
	for _, i := range after.Issues {
		if i.Ref != "me/kamar#3" && i.Task == nil {
			t.Errorf("%s has no task once taken", i.Ref)
		}
	}
}
