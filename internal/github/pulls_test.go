package github

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPullsAndFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/acme/api/pulls" && r.URL.Query().Get("page") == "1":
			w.Write([]byte(`[
				{"number":3,"title":"Fix the pager","body":"Fixes ENG-1","user":{"login":"ada"},"state":"open","draft":true,
				 "head":{"ref":"kamar/ab12","sha":"h3"},"base":{"ref":"main","sha":"b3"},"html_url":"https://github.com/acme/api/pull/3",
				 "merge_commit_sha":null,"created_at":"2026-11-13T10:00:00Z","updated_at":"2026-11-13T12:00:00Z","merged_at":null},
				{"number":2,"title":"Retry webhooks","body":null,"user":{"login":"bob"},"state":"closed","draft":false,
				 "head":{"ref":"retry","sha":"h2"},"base":{"ref":"main"},"html_url":"u2","merge_commit_sha":"m2",
				 "created_at":"2026-11-12T10:00:00Z","updated_at":"2026-11-13T09:00:00Z","merged_at":"2026-11-13T09:00:00Z"},
				{"number":1,"title":"Old","user":{"login":"bob"},"state":"closed","head":{},"base":{},"updated_at":"2026-10-01T00:00:00Z"}]`))
		case r.URL.Path == "/repos/acme/api/pulls/3/files":
			var files []string
			for i := range 100 {
				files = append(files, fmt.Sprintf(`{"filename":"f%d.go","status":"modified","additions":1,"deletions":0}`, i))
			}
			if r.URL.Query().Get("page") == "2" {
				files = []string{`{"filename":"pager.go","status":"added","additions":30,"deletions":0}`}
			}
			w.Write([]byte("[" + strings.Join(files, ",") + "]"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := Client{Token: "tok", API: srv.URL}
	r := Repo{"acme", "api"}
	pulls, err := c.Pulls(context.Background(), r, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulls) != 2 || pulls[0].Number != 3 || !pulls[0].Open() || !pulls[0].Draft || pulls[0].Author != "ada" || pulls[0].HeadSHA != "h3" || pulls[0].BaseSHA != "b3" || pulls[0].Merged != nil {
		t.Fatalf("pulls = %+v", pulls)
	}
	if p := pulls[1]; p.Open() || p.Merged == nil || p.MergeCommit != "m2" || p.Body != "" {
		t.Errorf("a merged pull request: %+v", p)
	}
	if one, _ := c.Pulls(context.Background(), r, time.Time{}, 1); len(one) != 1 {
		t.Errorf("a limit of 1 gave %d", len(one))
	}
	files, err := c.Files(context.Background(), r, 3)
	if err != nil || len(files) != 101 || files[100] != (File{Path: "pager.go", Status: "added", Additions: 30}) {
		t.Errorf("Files = %d files, %v", len(files), err)
	}
}

func TestAPullsChangesAndCommits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/api/pulls/3/files":
			w.Write([]byte(`[{"filename":"b.go","previous_filename":"a.go","status":"renamed","additions":1,"deletions":1,"patch":"@@ -1 +1 @@\n-a\n+b"},{"filename":"logo.png","status":"added"}]`))
		case "/repos/acme/api/pulls/3/commits":
			w.Write([]byte(`[{"sha":"abc","author":{"login":"kamar"},"commit":{"message":"fix: b\n\nwhy","author":{"name":"K","date":"2026-11-17T10:00:00Z"}}},{"sha":"def","author":null,"commit":{"message":"more","author":{"name":"Someone","date":"2026-11-17T11:00:00Z"}}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := Client{Token: "t", API: srv.URL}
	r := Repo{Owner: "acme", Name: "api"}
	files, err := c.Patches(context.Background(), r, 3)
	if err != nil || len(files) != 2 || files[0].Previous != "a.go" || files[0].Patch == "" || files[1].Patch != "" {
		t.Fatalf("Patches = %+v, %v", files, err)
	}
	commits, err := c.PullCommits(context.Background(), r, 3)
	if err != nil || len(commits) != 2 || commits[0].Author != "kamar" || commits[1].Author != "Someone" || commits[0].Message != "fix: b\n\nwhy" {
		t.Fatalf("PullCommits = %+v, %v", commits, err)
	}
}

func TestPullsLargerThanAMebibyte(t *testing.T) {
	body := strings.Repeat("A long description. ", 600)
	var page []string
	for i := range 100 {
		page = append(page, fmt.Sprintf(`{"number":%d,"title":"t","body":%q,"state":"open","head":{},"base":{},"updated_at":"2026-11-17T10:00:00Z"}`, 100-i, body))
	}
	data := "[" + strings.Join(page, ",") + "]"
	if len(data) <= 1<<20 {
		t.Fatalf("the page is only %d bytes", len(data))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			w.Write([]byte(data))
			return
		}
		w.Write([]byte("[]"))
	}))
	t.Cleanup(srv.Close)
	pulls, err := Client{API: srv.URL}.Pulls(context.Background(), Repo{"acme", "api"}, time.Time{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulls) != 100 || pulls[99].Body != body {
		t.Fatalf("read %d pull requests", len(pulls))
	}
}

func TestAResponseLargerThanTheLimit(t *testing.T) {
	was := maxBody
	maxBody = 1000
	t.Cleanup(func() { maxBody = was })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("[" + strings.Repeat(`{"number":1},`, 200) + `{"number":1}]`))
	}))
	t.Cleanup(srv.Close)
	_, err := Client{API: srv.URL}.Pulls(context.Background(), Repo{"acme", "api"}, time.Time{}, 100)
	if err == nil || !strings.Contains(err.Error(), "the response to GET /repos/acme/api/pulls?") || !strings.Contains(err.Error(), "is larger than 1000 bytes") {
		t.Fatalf("err = %v", err)
	}
}
