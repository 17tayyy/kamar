package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRemote(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/acme/api.git":     "acme/api",
		"https://github.com/acme/api":         "acme/api",
		"git@github.com:acme/web.git":         "acme/web",
		"ssh://git@github.com/acme/web.git\n": "acme/web",
		"https://gitlab.com/acme/api.git":     "",
		"/home/me/code/api":                   "",
	} {
		r, ok := ParseRemote(url)
		if got := r.String(); ok != (want != "") || ok && got != want {
			t.Errorf("ParseRemote(%q) = %q, %v", url, got, ok)
		}
	}
	if got := (Repo{"acme", "api"}).CloneURL(); got != "https://github.com/acme/api.git" {
		t.Errorf("CloneURL = %s", got)
	}
}

func TestUpstreamOfACheckoutIsItsOrigin(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", "git@github.com:acme/api.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	if r, err := Upstream(context.Background(), dir); err != nil || r.String() != "acme/api" {
		t.Errorf("Upstream = %v, %v", r, err)
	}
	if r, err := Upstream(context.Background(), "https://github.com/acme/web.git"); err != nil || r.String() != "acme/web" {
		t.Errorf("Upstream of a URL = %v, %v", r, err)
	}
	if _, err := Upstream(context.Background(), t.TempDir()); err == nil {
		t.Error("a folder without an origin has an upstream")
	}
}

func TestReadTokenRefusesAFileOthersCanRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "github-token")
	if _, err := ReadToken(path); err == nil || !strings.Contains(err.Error(), "fine-grained") {
		t.Errorf("a missing token: %v", err)
	}
	if err := os.WriteFile(path, []byte("ghp_x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadToken(path); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("a token others can read: %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if token, err := ReadToken(path); err != nil || token != "ghp_x" {
		t.Errorf("ReadToken = %q, %v", token, err)
	}
}

func TestCheckAccessSaysWhatToChange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/api":
			w.Write([]byte(`{"permissions":{"push":true}}`))
		case "/repos/acme/docs":
			w.Write([]byte(`{"permissions":{"push":false}}`))
		case "/repos/acme/plain":
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := Client{Token: "tok", API: srv.URL}
	for name, want := range map[string]string{"api": "", "plain": "", "docs": "Read and write", "secret": "Repository access"} {
		err := c.CheckAccess(context.Background(), Repo{"acme", name})
		if (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("CheckAccess(acme/%s) = %v", name, err)
		}
	}
}

func TestOpenPR(t *testing.T) {
	var got PR
	exists := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/api/pulls" && !exists:
			json.NewDecoder(r.Body).Decode(&got)
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"number":7,"html_url":"https://github.com/acme/api/pull/7","title":"Add x","draft":true,` +
				`"head":{"ref":"kamar/1","sha":"abc","repo":{"full_name":"acme/api"}},"base":{"ref":"main","sha":"def"}}`))
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusUnprocessableEntity)
			w.Write([]byte(`{"message":"Validation Failed","errors":[{"message":"A pull request already exists for acme:kamar/1."}]}`))
		case r.Method == http.MethodGet && r.URL.Query().Get("head") == "acme:kamar/1":
			w.Write([]byte(`[{"number":7,"html_url":"https://github.com/acme/api/pull/7","head":{"ref":"kamar/1"},"base":{"ref":"main"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := Client{Token: "tok", API: srv.URL}
	pr, err := c.OpenPR(context.Background(), Repo{"acme", "api"}, PR{Title: "Add x", Head: "kamar/1", Base: "main", Body: "b", Draft: true})
	if err != nil || pr.Number != 7 || pr.URL != "https://github.com/acme/api/pull/7" {
		t.Fatalf("OpenPR = %+v, %v", pr, err)
	}
	if got.Title != "Add x" || got.Head != "kamar/1" || got.Base != "main" || !got.Draft {
		t.Errorf("GitHub got %+v", got)
	}
	exists = true
	if pr, err := c.OpenPR(context.Background(), Repo{"acme", "api"}, PR{Head: "kamar/1", Base: "main"}); err != nil || pr.Number != 7 {
		t.Errorf("a branch that has a pull request already: %+v, %v", pr, err)
	}
	if _, err := (Client{Token: "wrong", API: srv.URL}).OpenPR(context.Background(), Repo{"acme", "api"}, PR{}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("a wrong token: %v", err)
	}
}

func TestOpenPRFindsThePullRequestItsCutRequestOpened(t *testing.T) {
	created := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/api/pulls":
			created = true
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
		case r.Method == http.MethodGet && r.URL.Query().Get("head") == "acme:kamar/1" && created:
			w.Write([]byte(`[{"number":9,"html_url":"https://github.com/acme/api/pull/9"}]`))
		case r.Method == http.MethodGet:
			w.Write([]byte(`[]`))
		}
	}))
	t.Cleanup(srv.Close)
	c := Client{Token: "tok", API: srv.URL}
	pr, err := c.OpenPR(context.Background(), Repo{"acme", "api"}, PR{Title: "Add x", Head: "kamar/1", Base: "main"})
	if err != nil || pr.Number != 9 || pr.URL != "https://github.com/acme/api/pull/9" {
		t.Fatalf("OpenPR = %+v, %v", pr, err)
	}
	created = false
	if _, err := c.OpenPR(context.Background(), Repo{"acme", "api"}, PR{Head: "kamar/2", Base: "main"}); err == nil {
		t.Error("a cut request that opened nothing gave no error")
	}
}

func TestBranchHead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/acme/api/git/ref/heads/kamar/1" {
			w.Write([]byte(`{"ref":"refs/heads/kamar/1","object":{"sha":"abc","type":"commit"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	p := Publisher{Repo: Repo{"acme", "api"}, Client: Client{Token: "tok", API: srv.URL}}
	if ok, err := p.Pushed(context.Background(), "kamar/1", "abc"); !ok || err != nil {
		t.Errorf("Pushed(kamar/1, abc) = %v, %v", ok, err)
	}
	if ok, err := p.Pushed(context.Background(), "kamar/1", "def"); ok || err != nil {
		t.Errorf("Pushed(kamar/1, def) = %v, %v", ok, err)
	}
	if ok, err := p.Pushed(context.Background(), "kamar/2", "abc"); ok || err != nil {
		t.Errorf("Pushed(kamar/2, abc) = %v, %v", ok, err)
	}
}

func TestReposListsWhatTheTokenReaches(t *testing.T) {
	var pages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/repos" || r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		pages = append(pages, r.URL.Query().Get("page"))
		if r.URL.Query().Get("page") == "1" {
			var batch []string
			for i := range 100 {
				batch = append(batch, fmt.Sprintf(`{"name":"r%d","owner":{"login":"acme"},"private":%v,"archived":%v,"pushed_at":"2026-11-%02dT10:00:00Z"}`,
					i, i%2 == 0, i == 1, 1+i%28))
			}
			w.Write([]byte("[" + strings.Join(batch, ",") + "]"))
			return
		}
		w.Write([]byte(`[{"name":"last","owner":{"login":"me"},"description":"The last one","pushed_at":"2026-10-01T10:00:00Z"}]`))
	}))
	defer srv.Close()
	got, err := Client{Token: "tok", API: srv.URL}.Repos(context.Background(), 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 100 || got[0].Repo.String() != "acme/r0" || !got[0].Private || got[1].Repo.Name != "r2" || got[99].About != "The last one" {
		t.Errorf("repos = %d, first %+v, last %+v", len(got), got[0], got[len(got)-1])
	}
	if strings.Join(pages, ",") != "1,2" {
		t.Errorf("pages = %v", pages)
	}
	if _, err := (Client{Token: "bad", API: srv.URL}).Repos(context.Background(), 10); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Errorf("a bad token: %v", err)
	}
}
