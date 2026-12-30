package strange

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/network"
	"github.com/17tayyy/kamar/internal/store"
)

func init() { network.Waits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond} }

// fakeLinear is a Linear that has the team OPS with the label bug, and keeps the issues it is asked to create, open but
// for those with a state, such as completed.
func fakeLinear(t *testing.T) *[]map[string]any {
	t.Helper()
	var mu sync.Mutex
	var created []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c struct {
			Query     string
			Variables map[string]any
		}
		json.NewDecoder(r.Body).Decode(&c)
		switch {
		case strings.Contains(c.Query, "issueCreate"):
			mu.Lock()
			created = append(created, c.Variables["input"].(map[string]any))
			id := fmt.Sprintf("OPS-%d", len(created))
			mu.Unlock()
			w.Write([]byte(strings.ReplaceAll(`{"data":{"issueCreate":{"success":true,"issue":{"id":"u1","identifier":"OPS-1","title":"t","url":"https://linear.example/OPS-1","team":{"key":"OPS"},"state":{"name":"Backlog"}}}}}`, "OPS-1", id)))
		case strings.Contains(c.Query, "completedAt"):
			mu.Lock()
			defer mu.Unlock()
			var nodes []map[string]any
			for _, n := range c.Variables["numbers"].([]any) {
				if i := int(n.(float64)); i <= len(created) {
					state, closed := "backlog", any(nil)
					if s, ok := created[i-1]["state"].(string); ok {
						state, closed = s, "2026-12-01T10:00:00Z"
					}
					nodes = append(nodes, map[string]any{"identifier": fmt.Sprintf("OPS-%d", i), "completedAt": closed, "state": map[string]string{"name": state, "type": state}})
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"issues": map[string]any{"nodes": nodes}}})
		case strings.Contains(c.Query, "createdAt: {gte"):
			mu.Lock()
			defer mu.Unlock()
			var titles []string
			for _, in := range created {
				titles = append(titles, in["title"].(string))
			}
			w.Write([]byte(`{"data":{"issues":{"nodes":[` + named(titles, c.Variables["title"].(string)) + `]}}}`))
		case strings.Contains(c.Query, "teams("):
			w.Write([]byte(`{"data":{"teams":{"nodes":[{"id":"team-ops","labels":{"nodes":[{"id":"l-bug","name":"bug"}]}}]},"issueLabels":{"nodes":[]}}}`))
		default:
			w.Write([]byte(`{"errors":[{"message":"unexpected query"}]}`))
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv(linear.EndpointEnv, srv.URL)
	return &created
}

func doneReport(t *testing.T, s *Strange, report string) store.Task {
	t.Helper()
	return doneReportOn(t, s, "/code/api", report)
}

func doneReportOn(t *testing.T, s *Strange, source, report string) store.Task {
	t.Helper()
	task, err := s.Store.Add(store.Task{Source: source, Text: "Review production", ReportOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.Finish(task.ID, store.Done, json.RawMessage(report), ""); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestTheIssuesOfAReportWaitForTheUserAndAnApprovedOneIsCreated(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: "/code/api", Base: "main", Linear: config.LinearRepo{Team: "OPS"}}}})
	s.LinearKey = func() (string, error) { return "lin_key", nil }
	created := fakeLinear(t)
	task := doneReport(t, s, `{"ReportOnly":true,"Written":"Found two things.","Issues":[
		{"title":"Expire the cache","body":"It grows without end.","labels":["bug"]},
		{"title":"Rotate the logs","body":"They fill the disk.","team":"ops"}]}`)
	s.Reported(context.Background(), task.ID)
	ps, err := s.Store.Proposals("", true, 10)
	if err != nil || len(ps) != 1 || len(ps[0].Items) != 2 {
		t.Fatalf("proposals = %+v, %v", ps, err)
	}
	if len(*created) != 0 {
		t.Fatalf("an issue was created before the user approved it: %v", *created)
	}
	first := ps[0].Items[0]
	if first.Kind != store.ItemIssue || first.Target != task.ID || first.Team != "OPS" || first.Title != "Expire the cache" || first.Body != "It grows without end." {
		t.Fatalf("item = %+v", first)
	}
	got, err := s.Decide(context.Background(), ps[0].ID, []int{1}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(*created) != 1 {
		t.Fatalf("created %v", *created)
	}
	in := (*created)[0]
	if in["teamId"] != "team-ops" || in["title"] != "Expire the cache" || in["description"] != "It grows without end." || len(in["labelIds"].([]any)) != 1 {
		t.Errorf("created with %v", in)
	}
	if got.Items[0].Outcome != "created OPS-1" || got.Items[0].URL != "https://linear.example/OPS-1" || got.Items[1].Kept || got.Items[1].Outcome != "" {
		t.Errorf("items = %+v", got.Items)
	}
}

func TestARejectedIssueOfAReportIsNotCreated(t *testing.T) {
	s, _ := setup(t)
	s.LinearKey = func() (string, error) { return "lin_key", nil }
	created := fakeLinear(t)
	task := doneReport(t, s, `{"ReportOnly":true,"Written":"One thing.","Issues":[{"title":"Expire the cache","team":"OPS"}]}`)
	s.Reported(context.Background(), task.ID)
	ps, _ := s.Store.Proposals("", true, 10)
	if len(ps) != 1 {
		t.Fatalf("proposals = %+v", ps)
	}
	got, err := s.Decide(context.Background(), ps[0].ID, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != store.Rejected || len(*created) != 0 {
		t.Errorf("state %s, created %v", got.State, *created)
	}
	if kept, _ := s.Store.GetProposal(ps[0].ID); kept.State != store.Rejected || kept.Decided.IsZero() {
		t.Errorf("the rejection was not kept: %+v", kept)
	}
}

func TestOnlyADoneTaskOfReportProposesIssues(t *testing.T) {
	s, _ := setup(t)
	report := `{"Written":"x","Issues":[{"title":"Expire the cache","team":"OPS"}]}`
	plain, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Change it"})
	s.Store.Start(plain.ID)
	s.Store.Finish(plain.ID, store.Done, json.RawMessage(report), "")
	s.Reported(context.Background(), plain.ID)
	failed, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Review", ReportOnly: true})
	s.Store.Start(failed.ID)
	s.Store.Finish(failed.ID, store.NeedsHuman, json.RawMessage(report), "")
	s.Reported(context.Background(), failed.ID)
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("proposals = %+v", ps)
	}
}

func TestAReportThatRanAgainReplacesItsIssuesWaiting(t *testing.T) {
	s, _ := setup(t)
	task := doneReport(t, s, `{"Written":"x","Issues":[{"title":"Old","team":"OPS"}]}`)
	s.Reported(context.Background(), task.ID)
	s.Store.Start(task.ID)
	s.Store.Finish(task.ID, store.Done, json.RawMessage(`{"Written":"y","Issues":[{"title":"New","team":"OPS"}]}`), "")
	s.Reported(context.Background(), task.ID)
	ps, _ := s.Store.Proposals("", true, 10)
	if len(ps) != 1 || ps[0].Items[0].Title != "New" {
		t.Errorf("waiting = %+v", ps)
	}
}

func TestAReportThatRanAgainWithoutIssuesDropsThoseWaiting(t *testing.T) {
	s, _ := setup(t)
	task := doneReport(t, s, `{"Written":"x","Issues":[{"title":"Old","team":"OPS"}]}`)
	s.Reported(context.Background(), task.ID)
	s.Store.Start(task.ID)
	s.Store.Finish(task.ID, store.Done, json.RawMessage(`{"Written":"Nothing to do now."}`), "")
	s.Reported(context.Background(), task.ID)
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("the issues of the old report still wait: %+v", ps)
	}
}

const apiOnGitHub = "https://github.com/acme/api.git"

// fakeGitHub is a GitHub whose repository acme/api has the label bug, and keeps the issues it is asked to create; it
// refuses to create any when readOnly.
func fakeGitHub(t *testing.T, s *Strange, readOnly bool) *[]map[string]any {
	t.Helper()
	var mu sync.Mutex
	var created []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/api/labels/bug":
			w.Write([]byte(`{"name":"bug"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/api/issues" && readOnly:
			w.WriteHeader(http.StatusForbidden)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/api/issues":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			mu.Lock()
			created = append(created, in)
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"number":12,"title":"t","state":"open","html_url":"https://github.com/acme/api/issues/12","labels":[{"name":"bug"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	s.GitHub = func(ctx context.Context, source string) (github.Repo, github.Client, error) {
		r, err := github.Upstream(ctx, source)
		return r, github.Client{Token: "t", API: srv.URL}, err
	}
	return &created
}

func TestTheIssuesOfAReportGoToGitHubInARepositoryWithoutLinear(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiOnGitHub, Base: "main"}}})
	created := fakeGitHub(t, s, false)
	task := doneReportOn(t, s, apiOnGitHub, `{"ReportOnly":true,"Written":"Found two things.","Issues":[
		{"title":"Expire the cache","body":"It grows without end.","labels":["bug","cache"]},
		{"title":"Rotate the logs","body":"They fill the disk."}]}`)
	s.Reported(context.Background(), task.ID)
	ps, err := s.Store.Proposals("", true, 10)
	if err != nil || len(ps) != 1 || len(ps[0].Items) != 2 {
		t.Fatalf("proposals = %+v, %v", ps, err)
	}
	if len(*created) != 0 {
		t.Fatalf("an issue was created before the user approved it: %v", *created)
	}
	if first := ps[0].Items[0]; first.Repo != "acme/api" || first.Team != "" || !strings.Contains(ps[0].Why, "Issues of GitHub (acme/api)") {
		t.Fatalf("%q proposes %+v", ps[0].Why, first)
	}
	got, err := s.Decide(context.Background(), ps[0].ID, []int{1}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(*created) != 1 {
		t.Fatalf("created %v", *created)
	}
	in := (*created)[0]
	if in["title"] != "Expire the cache" || in["body"] != "It grows without end." || len(in["labels"].([]any)) != 1 || in["labels"].([]any)[0] != "bug" {
		t.Errorf("created with %v", in)
	}
	it := got.Items[0]
	if !strings.HasPrefix(it.Outcome, "created acme/api#12, without the labels") || !strings.HasSuffix(it.Outcome, ": cache") ||
		it.URL != "https://github.com/acme/api/issues/12" || got.Items[1].Kept {
		t.Errorf("items = %+v", got.Items)
	}
}

func TestTheProposalSaysWhenAnyoneWillReadTheIssues(t *testing.T) {
	const toGitHub, toBoth = `{"Issues":[{"title":"Expire the cache"}]}`, `{"Issues":[{"title":"Expire the cache","team":"ops"},{"title":"Rotate the logs"}]}`
	const toLinear = `{"Issues":[{"title":"Expire the cache","team":"ops"}]}`
	for name, c := range map[string]struct {
		visibility string
		marked     bool
		report     string
		language   string
		want       string
	}{
		"public on GitHub":      {visibility: `{"private":false}`, report: toGitHub, want: "acme/api is public: anyone will be able to read"},
		"public, in Spanish":    {visibility: `{"private":false}`, report: toGitHub, language: "español", want: "acme/api es público: cualquiera podrá leer"},
		"marked public":         {visibility: `{"private":true}`, marked: true, report: toGitHub, want: "acme/api is public"},
		"GitHub cannot tell":    {report: toGitHub, want: "acme/api is public"},
		"some to Linear":        {visibility: `{"private":false}`, report: toBoth, want: "acme/api is public"},
		"private":               {visibility: `{"private":true}`, report: toGitHub},
		"public, all to a team": {visibility: `{"private":false}`, report: toLinear},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := setup(t)
			s.Config = config.Fixed(config.Config{Strange: config.Strange{Language: c.language}, Repos: []config.Repo{{Source: apiOnGitHub, Public: c.marked}}})
			s.LinearKey = func() (string, error) { return "lin_key", nil }
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/repos/acme/api" || c.visibility == "" {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				w.Write([]byte(c.visibility))
			}))
			defer srv.Close()
			s.GitHub = func(ctx context.Context, source string) (github.Repo, github.Client, error) {
				r, err := github.Upstream(ctx, source)
				return r, github.Client{Token: "t", API: srv.URL}, err
			}
			s.Reported(context.Background(), doneReportOn(t, s, apiOnGitHub, c.report).ID)
			ps, _ := s.Store.Proposals("", true, 10)
			if len(ps) != 1 {
				t.Fatalf("proposals = %+v", ps)
			}
			if c.want != "" && !strings.Contains(ps[0].Why, c.want) || c.want == "" && strings.Contains(ps[0].Why, "public") {
				t.Errorf("the proposal says %q", ps[0].Why)
			}
		})
	}
}

func TestWhereTheIssuesOfAReportGo(t *testing.T) {
	const issue, ofOps = `{"Issues":[{"title":"Expire the cache"}]}`, `{"Issues":[{"title":"Expire the cache","team":"ops"}]}`
	eng := config.LinearRepo{Team: "ENG"}
	for name, c := range map[string]struct {
		repo           config.Repo
		report         string
		noLinear       bool
		onGitHub, team string
	}{
		"its team in Linear":                 {repo: config.Repo{Linear: eng}, report: issue, team: "ENG"},
		"GitHub, chosen over its team":       {repo: config.Repo{Issues: config.IssuesGitHub, Linear: eng}, report: issue, onGitHub: "acme/api"},
		"GitHub, chosen over the team named": {repo: config.Repo{Issues: config.IssuesGitHub}, report: ofOps, onGitHub: "acme/api"},
		"the team it names":                  {report: ofOps, team: "OPS"},
		"GitHub, with no Linear at all":      {report: ofOps, noLinear: true, onGitHub: "acme/api"},
		"Linear, chosen without a team":      {repo: config.Repo{Issues: config.IssuesLinear}, report: issue},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := setup(t)
			c.repo.Source = apiOnGitHub
			s.Config = config.Fixed(config.Config{Repos: []config.Repo{c.repo}})
			if !c.noLinear {
				s.LinearKey = func() (string, error) { return "lin_key", nil }
			}
			s.Reported(context.Background(), doneReportOn(t, s, apiOnGitHub, c.report).ID)
			ps, _ := s.Store.Proposals("", true, 10)
			if len(ps) != 1 || ps[0].Items[0].Repo != c.onGitHub || ps[0].Items[0].Team != c.team {
				t.Errorf("proposals = %+v", ps)
			}
		})
	}
}

func TestAnIssueGitHubRefusesSaysWhatTheTokenLacks(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiOnGitHub}}})
	fakeGitHub(t, s, true)
	s.Reported(context.Background(), doneReportOn(t, s, apiOnGitHub, `{"Issues":[{"title":"Expire the cache"}]}`).ID)
	ps, _ := s.Store.Proposals("", true, 10)
	got, err := s.Decide(context.Background(), ps[0].ID, []int{1}, false)
	if err != nil || !strings.HasPrefix(got.Items[0].Outcome, "not created: ") || !strings.Contains(got.Items[0].Outcome, "Issues, read and write") {
		t.Errorf("items = %+v, %v", got.Items, err)
	}
}
