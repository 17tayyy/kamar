package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestCreatingAnIssueSaysTheLabelsItGoesWithout(t *testing.T) {
	var asked map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.EscapedPath() {
		case "GET /repos/acme/api/labels/good%20first%20issue", "GET /repos/acme/api/labels/bug":
			w.Write([]byte(`{}`))
		case "POST /repos/acme/api/issues":
			json.NewDecoder(r.Body).Decode(&asked)
			w.WriteHeader(http.StatusCreated)
			// GitHub drops a label the token may not set.
			w.Write([]byte(`{"number":4,"html_url":"https://github.com/acme/api/issues/4","labels":[{"name":"Bug"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	i, missing, err := Client{Token: "t", API: srv.URL}.CreateIssue(context.Background(), Repo{Owner: "acme", Name: "api"}, "Expire the cache", "It grows.",
		[]string{"bug", "good first issue", "nobody made it"})
	if err != nil || i.Number != 4 || i.URL != "https://github.com/acme/api/issues/4" {
		t.Fatalf("CreateIssue = %+v, %v", i, err)
	}
	if got := asked["labels"].([]any); len(got) != 2 || got[1] != "good first issue" {
		t.Errorf("asked for the labels %v", got)
	}
	if strings.Join(missing, ", ") != "good first issue, nobody made it" {
		t.Errorf("it goes without %v", missing)
	}
}
