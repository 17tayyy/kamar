package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIssues(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/api/issues":
			if r.URL.Query().Get("state") != "open" {
				t.Errorf("listed %s", r.URL)
			}
			w.Write([]byte(`[{"number":4,"title":"Pager skips","body":"b","state":"open","html_url":"https://github.com/acme/api/issues/4","comments":2,"user":{"login":"ann"},"labels":[{"name":"bug"}],"updated_at":"2026-11-14T10:00:00Z"},
				{"number":5,"title":"A pull request","state":"open","user":{"login":"bob"},"pull_request":{}}]`))
		case "/repos/acme/api/issues/4":
			w.Write([]byte(`{"number":4,"title":"Pager skips","body":"b","state":"open","user":{"login":"ann"},"labels":[]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := Client{Token: "t", API: srv.URL}
	r := Repo{Owner: "acme", Name: "api"}
	issues, err := c.Issues(context.Background(), r, 50)
	if err != nil || len(issues) != 1 || issues[0].Number != 4 || issues[0].Author != "ann" || issues[0].Labels[0] != "bug" || issues[0].Comments != 2 {
		t.Fatalf("Issues = %+v, %v", issues, err)
	}
	if i, err := c.Issue(context.Background(), r, 4); err != nil || i.Title != "Pager skips" {
		t.Errorf("Issue = %+v, %v", i, err)
	}
	if _, err := c.Issue(context.Background(), r, 9); err == nil {
		t.Error("a missing issue was read")
	}
}
