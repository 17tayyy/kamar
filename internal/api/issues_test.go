package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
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
		eng := `{"id":"u1","identifier":"ENG-1","title":"Retry the webhook","description":"It gives up in hooks/retry.go.","url":"https://linear.app/acme/issue/ENG-1",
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
	if strings.Contains(body, "overlaps") {
		t.Errorf("an issue left in the backlog says other work on its files: %s", body)
	}
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 7, Title: "Retry less", State: "open"},
		Files: []github.File{{Path: "hooks/retry.go"}}}); err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("POST", "/api/issues/take", `{"ref":"ENG-1","start":true}`); code != 200 || !strings.Contains(body, `"state":"queued"`) {
		t.Errorf("taking a Linear issue its team's repository takes: %d %s", code, body)
	} else if !strings.Contains(body, `"overlaps":[{"pull":7,"title":"Retry less","files":["hooks/retry.go"]}]`) {
		t.Errorf("starting an issue does not say the other work on its files: %s", body)
	}
	if c, ok, err := k.s.Store.Cached(linearKey(k.s.Config.Get())); err != nil || !ok || !c.At.IsZero() {
		t.Errorf("the Linear issues kamar keeps are not to be read again once one is taken: %v %v %v", ok, err, c.At)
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

// TestTheLinearIssuesAreTheUsersQueue checks, against a Linear that applies the filters it is asked for as Linear does,
// that with teams in kamar.yaml the page lists the open issues of those teams assigned to the user or to nobody, and
// not those of someone else; and with no team, those assigned to the user; each with who created it.
func TestTheLinearIssuesAreTheUsersQueue(t *testing.T) {
	k := setup(t)
	k.pair()
	issue := func(id, team, assignee, creator string) map[string]any {
		i := map[string]any{"id": id, "identifier": id, "title": "Issue " + id, "description": "About " + id, "url": "u", "updatedAt": "2026-12-01T10:00:00Z",
			"team": map[string]any{"key": team}, "state": map[string]any{"name": "Todo", "type": "unstarted"}, "labels": map[string]any{"nodes": []any{}},
			"creator": map[string]any{"name": creator}}
		if assignee != "" {
			i["assignee"] = map[string]any{"name": assignee}
		}
		return i
	}
	held := []map[string]any{
		issue("ENG-1", "ENG", "Me", "Ann"),   // the user's
		issue("ENG-2", "ENG", "", "Bob"),     // nobody's, with a long body
		issue("ENG-3", "ENG", "Carol", "Me"), // someone else's
		issue("OPS-1", "OPS", "Me", "Dan"),   // the user's, in a team kamar.yaml does not tie
		issue("OPS-2", "OPS", "", "Eve"),     // nobody's, in that team
	}
	long := strings.Repeat("The webhook gives up after the third retry. ", 400)
	held[1]["description"] = long
	lin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c struct {
			Query     string
			Variables map[string]any
		}
		json.NewDecoder(r.Body).Decode(&c)
		teams, filtered := c.Variables["teams"].([]any)
		nodes := []map[string]any{}
		for _, i := range held {
			if filtered && !slices.Contains(teams, any(i["team"].(map[string]any)["key"])) {
				continue
			}
			a, _ := i["assignee"].(map[string]any)
			if a != nil && a["name"] == "Me" || a == nil && strings.Contains(c.Query, "assignee: {null: true}") {
				nodes = append(nodes, i)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"issues": map[string]any{"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": false}}}})
	}))
	defer lin.Close()
	k.s.Sources = map[string]Source{"linear": LinearIssues{Config: k.s.Config, Key: func() (string, error) { return "lin", nil }, URL: lin.URL}}
	list := func(q string) map[string]issueView {
		t.Helper()
		_, body := k.do("GET", "/api/issues"+q, "")
		var p struct{ Issues []issueView }
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		got := map[string]issueView{}
		for _, i := range p.Issues {
			got[i.Ref] = i
		}
		return got
	}

	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "https://github.com/acme/api.git", Linear: config.LinearRepo{Team: "ENG"}}}
		return nil
	})
	got := list("")
	if len(got) != 2 || got["ENG-1"].Creator != "Ann" || got["ENG-2"].Creator != "Bob" || got["ENG-2"].Assignee != "" {
		t.Errorf("with the team ENG: %+v", got)
	}
	if n := len([]rune(got["ENG-2"].Body)); n != issueBodyMost {
		t.Errorf("a long body in the list is %d characters long", n)
	}
	if got = list("?whole=eng-2"); got["ENG-2"].Body != long || got["ENG-1"].Body != "About ENG-1" {
		t.Errorf("ENG-2 asked whole: %d characters", len(got["ENG-2"].Body))
	}

	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "https://github.com/acme/api.git"}}
		return nil
	})
	got = list("")
	if len(got) != 2 || got["ENG-1"].Creator != "Ann" || got["OPS-1"].Creator != "Dan" {
		t.Errorf("with no team: %+v", got)
	}
}

func TestTheIssuesOfEachRepositoryComeFromWhereItSays(t *testing.T) {
	k := setup(t)
	k.pair()
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		one := `{"number":7,"title":"Fix the pager","body":"Page 3 is missing.","state":"open","html_url":"u","user":{"login":"ada"},"updated_at":"2026-12-01T09:00:00Z"}`
		switch r.URL.Path {
		case "/repos/acme/api/issues", "/repos/acme/web/issues":
			w.Write([]byte(`[` + one + `]`))
		case "/repos/acme/api/issues/7":
			w.Write([]byte(one))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	lin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"issues":{"nodes":[{"id":"u1","identifier":"ENG-1","title":"Retry the webhook","url":"u","updatedAt":"2026-12-02T10:00:00Z",
			"team":{"key":"ENG"},"state":{"name":"Todo","type":"unstarted"},"labels":{"nodes":[]}}]}}}`))
	}))
	defer lin.Close()
	onGitHub := &GitHubIssues{Config: k.s.Config, Access: func(ctx context.Context, source string) (github.Repo, github.Client, error) {
		r, err := github.Upstream(ctx, source)
		return r, github.Client{Token: "t", API: gh.URL}, err
	}}
	inLinear := LinearIssues{Config: k.s.Config, Key: func() (string, error) { return "lin", nil }, URL: lin.URL}
	list := func() string {
		t.Helper()
		_, body := k.do("GET", "/api/issues", "")
		var p struct{ Issues []issueView }
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		var refs []string
		for _, i := range p.Issues {
			refs = append(refs, i.Ref)
		}
		return strings.Join(refs, " ")
	}
	const api = "https://github.com/acme/api.git"
	set := func(repos ...config.Repo) {
		t.Helper()
		if err := k.s.Config.Update(func(c *config.Config) error { c.Repos = repos; return nil }); err != nil {
			t.Fatal(err)
		}
	}

	// With no Linear at all, the issues of GitHub are listed and a task is made of one.
	k.s.Sources = map[string]Source{"issue": onGitHub}
	set(config.Repo{Source: api, Base: "main"})
	if got := list(); got != "acme/api#7" {
		t.Errorf("without Linear: %s", got)
	}
	if code, body := k.do("POST", "/api/issues/take", `{"ref":"acme/api#7"}`); code != http.StatusOK {
		t.Fatalf("taking it: %d %s", code, body)
	}
	if task, ok, _ := k.s.Store.ForIssue("acme/api#7"); !ok || task.State != store.Backlog || !task.WantsPR || task.Text != "Fix the pager\n\nPage 3 is missing." {
		t.Errorf("its task: %+v", task)
	}

	// With Linear, a repository that says nothing lists both, as before it could say, and one that says, only its own.
	k.s.Sources["linear"] = inLinear
	eng := config.LinearRepo{Team: "ENG"}
	for _, c := range []struct{ issues, want string }{{"", "ENG-1 acme/api#7"}, {config.IssuesLinear, "ENG-1"}, {config.IssuesGitHub, "acme/api#7"}} {
		set(config.Repo{Source: api, Issues: c.issues, Linear: eng})
		if got := list(); got != c.want {
			t.Errorf("with issues %q: %s, not %s", c.issues, got, c.want)
		}
	}

	// Neither does the picker offer issues of Linear once every repository says GitHub.
	for _, c := range []struct {
		other config.Repo
		want  int
	}{{config.Repo{Source: "/code/web", Issues: config.IssuesGitHub}, 0}, {config.Repo{Source: "/code/web"}, 1}} {
		set(config.Repo{Source: api, Issues: config.IssuesGitHub}, c.other)
		if got, err := inLinear.List(context.Background(), ""); err != nil || len(got) != c.want {
			t.Errorf("with the other repository at %q the picker offers %v, %v", c.other.Issues, got, err)
		}
	}
	set(config.Repo{Source: api, Issues: config.IssuesGitHub, Linear: eng})

	// Settings changes it only when the app sends it, and refuses what it does not know.
	k.do("POST", "/api/settings/repos/update", `{"source":"`+api+`","linear":{"team":"ENG"}}`)
	if r := k.s.Config.Get().Repos[0]; r.Issues != config.IssuesGitHub {
		t.Errorf("an app that does not know the setting left it at %q", r.Issues)
	}
	if code, body := k.do("POST", "/api/settings/repos/update", `{"source":"`+api+`","issues":"linear","linear":{"team":"ENG"}}`); code != http.StatusOK || k.s.Config.Get().Repos[0].Issues != config.IssuesLinear {
		t.Errorf("choosing Linear: %d %s", code, body)
	}
	if code, _ := k.do("POST", "/api/settings/repos/update", `{"source":"`+api+`","issues":"jira"}`); code != http.StatusBadRequest {
		t.Errorf("choosing an issue tracker kamar does not know: %d", code)
	}
}
