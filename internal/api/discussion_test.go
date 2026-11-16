package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

func TestStrangeReadsAnIssueWithItsComments(t *testing.T) {
	k := setup(t)
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "https://github.com/acme/api.git"}}
		return nil
	})
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/api/issues/12":
			w.Write([]byte(`{"number":12,"title":"Rate limit the API","body":"Too many requests.","state":"open","html_url":"u","user":{"login":"ada"},"comments":2}`))
		case "/repos/acme/api/issues/12/comments":
			w.Write([]byte(`[{"body":"Per key or per IP?","created_at":"2026-11-10T09:00:00Z","user":{"login":"bob"}},
				{"body":"Per key; per IP where there is none.","created_at":"2026-11-11T09:00:00Z","user":{"login":"ada"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	issues := &GitHubIssues{Config: k.s.Config, Keyed: func() bool { return true }, Access: func(ctx context.Context, source string) (github.Repo, github.Client, error) {
		r, err := github.Upstream(ctx, source)
		return r, github.Client{Token: "t", API: gh.URL}, err
	}}
	a, err := issues.Read(context.Background(), "acme/api#12")
	if err != nil {
		t.Fatal(err)
	}
	want := "Too many requests.\n\nComments, oldest first:\n- bob, 2026-11-10: Per key or per IP?\n- ada, 2026-11-11: Per key; per IP where there is none."
	if !strings.HasSuffix(a.Text, want) {
		t.Errorf("the issue as Strange reads it:\n%s", a.Text)
	}
}

func TestTheLatestCommentsOfALongIssueAreKept(t *testing.T) {
	var cs []comment
	for i := range 40 {
		cs = append(cs, comment{Author: "a", Body: strings.Repeat("x", 400) + string(rune('A'+i%26)), At: time.Date(2026, 11, 1+i%28, 0, 0, 0, 0, time.UTC)})
	}
	text := discussion("head", strings.Repeat("d", 9000), cs)
	if len(text) > 8000 || !strings.Contains(text, "older comments left out") || !strings.HasSuffix(text, "N") {
		t.Errorf("a long issue: %d bytes, ends %q", len(text), text[len(text)-40:])
	}
	if strings.Count(text, "d") > 3600 {
		t.Error("the description was not cut")
	}
}
