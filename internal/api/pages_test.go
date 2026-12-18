package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

func TestAPageIsServedApartFromKamarAndItsCommentsReachItsTask(t *testing.T) {
	k := setup(t)
	task, err := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Draw the plan"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := k.s.Store.Claim(); err != nil {
		t.Fatal(err)
	}
	p, err := k.s.Store.PublishPage("", "Plan", "", task.ID, map[string][]byte{"index.html": []byte("<script>fetch('/api/me')</script>"),
		"css/site.css": []byte("p{}")})
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := k.do("GET", "/api/pages/"+p.ID, ""); code != http.StatusUnauthorized {
		t.Errorf("a page to no one signed in = %d", code)
	}
	k.pair()
	code, body := k.do("GET", "/api/pages/"+p.ID, "")
	var whole struct {
		Versions []struct {
			Version int
			Frame   string
		}
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &whole) != nil || len(whole.Versions) != 1 {
		t.Fatalf("the page = %d %s", code, body)
	}
	frame := whole.Versions[0].Frame
	if !strings.HasPrefix(frame, "/p/"+p.ID+"/1/") || strings.HasPrefix(frame, "/api/") {
		t.Fatalf("the page is served at %s", frame)
	}

	for _, file := range []string{"", "index.html", "css/site.css"} {
		req, _ := http.NewRequest("GET", k.url+frame+file, nil)
		res, err := k.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		csp := res.Header.Get("Content-Security-Policy")
		if res.StatusCode != http.StatusOK || !strings.HasPrefix(csp, "sandbox ") || strings.Contains(csp, "allow-same-origin") ||
			!strings.Contains(csp, "connect-src 'none'") || res.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%q = %d %v", file, res.StatusCode, res.Header)
		}
	}
	if _, body := k.do("GET", frame, ""); !strings.HasPrefix(body, "<script>fetch('/api/me')</script>") || !strings.HasSuffix(body, pickSpot) {
		t.Errorf("the page lacks the script that points at a spot: %s", body)
	}
	if _, body := k.do("GET", frame+"css/site.css", ""); body != "p{}" {
		t.Errorf("a stylesheet was changed: %q", body)
	}
	seal := strings.Split(frame, "/")[4]
	expired := fmt.Sprintf("/p/%s/1/%s/", p.ID, k.s.pageSeal(p.ID, 1, time.Now().Add(-time.Minute)))
	for _, bad := range []string{"/p/" + p.ID + "/1/" + strings.Repeat("0", 32) + "/", "/p/" + p.ID + "/2/" + seal + "/",
		frame + "../../../api/me", frame + "nope.html", expired} {
		if code, _ := k.do("GET", bad, ""); code == http.StatusOK {
			t.Errorf("%s was served", bad)
		}
	}

	// The page has an origin of its own: what it sends kamar's API says Origin null and carries no cookie, since
	// kamar's is SameSite=Strict, so the API takes it for no one, and refuses any change it asks for.
	if code, _ := k.do("POST", "/api/pages/"+p.ID+"/comments", `{"text":"from the page"}`, "Origin", "null"); code != http.StatusForbidden {
		t.Errorf("a comment the page itself sends = %d", code)
	}

	code, body = k.do("POST", "/api/pages/"+p.ID+"/comments", `{"version":1,"spot":"#total","text":"Round it"}`)
	if code != http.StatusCreated || !strings.Contains(body, `"not_told":""`) {
		t.Fatalf("the comment = %d %s", code, body)
	}
	ms, err := k.s.Store.TaskMessages(task.ID)
	if err != nil || len(ms) != 1 || !strings.Contains(ms[0].Text, `version="1"`) || !strings.Contains(ms[0].Text, `spot="#total"`) ||
		!strings.Contains(ms[0].Text, "Round it") {
		t.Errorf("what the task heard = %+v, %v", ms, err)
	}
	if cs, _ := k.s.Store.PageComments(p.ID); len(cs) != 1 || cs[0].Spot != "#total" {
		t.Errorf("the comments kept = %+v", cs)
	}
}

func TestAPagesAddressStillServesItWhenKamarStartsAgain(t *testing.T) {
	data := t.TempDir()
	until := time.Now().Add(time.Hour)
	seal := (&Server{Data: data}).pageSeal("p1", 1, until)
	if !(&Server{Data: data}).sealed("p1", 1, seal) {
		t.Error("kamar started again with the same data refuses the address it gave before")
	}
	if (&Server{Data: t.TempDir()}).sealed("p1", 1, seal) || (&Server{}).sealed("p1", 1, seal) {
		t.Error("an address serves the page on a kamar that did not give it")
	}
	if info, err := os.Stat(filepath.Join(data, "pages.key")); err != nil || info.Mode().Perm() != 0o600 || info.Size() != 32 {
		t.Errorf("the key of the pages' addresses is kept as %v, %v", info, err)
	}
	// A file that is no key is left as it is, and the pages are served with this run's own key.
	odd := t.TempDir()
	if err := os.WriteFile(filepath.Join(odd, "pages.key"), []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{Data: odd}
	if !s.sealed("p1", 1, s.pageSeal("p1", 1, until)) {
		t.Error("with no key kept, the run's own key does not serve the page")
	}
	if kept, _ := os.ReadFile(filepath.Join(odd, "pages.key")); string(kept) != "not a key" {
		t.Errorf("the odd file became %q", kept)
	}
}
