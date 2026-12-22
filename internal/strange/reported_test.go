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

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/store"
)

// fakeLinear is a Linear that has the team OPS with the label bug, and keeps the issues it is asked to create.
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
	task, err := s.Store.Add(store.Task{Source: "/code/api", Text: "Review production", ReportOnly: true})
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
