package api

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/17tayyy/kamar/internal/access"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

// behindAccess serves the kit's kamar as Cloudflare Access would, letting in whoever *who says, if anyone.
func (k *kit) behindAccess(who *access.Identity) {
	k.t.Helper()
	k.s.Access = &access.Verifier{}
	h := k.s.Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if *who != (access.Identity{}) {
			r = r.WithContext(access.WithIdentity(r.Context(), *who))
		}
		h.ServeHTTP(w, r)
	}))
	k.t.Cleanup(srv.Close)
	k.url, k.client = srv.URL, srv.Client()
	k.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
}

func TestThePersonAccessSignedInNeedsNoCode(t *testing.T) {
	k := setup(t)
	who := access.Identity{Email: "me@example.com"}
	k.behindAccess(&who)
	code, body := k.do("POST", "/api/pair", `{"name":"MacBook"}`)
	var p struct{ State, Token, Code string }
	json.Unmarshal([]byte(body), &p)
	if code != 200 || p.State != "paired" || p.Token == "" || p.Code != "" {
		t.Fatalf("pairing the person Access signed in: %d %s", code, body)
	}
	k.token = p.Token
	if code, body := k.do("GET", "/api/me", ""); code != 200 || !strings.Contains(body, `"name":"MacBook"`) {
		t.Errorf("the device it paired: %d %s", code, body)
	}

	k.token = ""
	for _, who2 := range []access.Identity{{Service: "desk.access"}, {}} {
		who = who2
		code, body := k.do("POST", "/api/pair", `{"name":"x"}`)
		p.State, p.Code = "", ""
		json.Unmarshal([]byte(body), &p)
		if code != 200 || p.State == "paired" || p.Code == "" {
			t.Errorf("pairing as %+v went without a code: %d %s", who2, code, body)
		}
	}
}

func TestTheComputersServiceTokenIsPastedOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	k := setup(t)
	who := access.Identity{Email: "me@example.com"}
	k.behindAccess(&who)
	k.pair()
	page := k.token
	if _, body := k.do("GET", "/api/me", ""); !strings.Contains(body, `"accessKept":false`) {
		t.Errorf("me before any computer ran: %s", body)
	}
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var got struct {
		Token        string
		AccessID     string `json:"access_id"`
		AccessSecret string `json:"access_secret"`
	}
	json.Unmarshal([]byte(body), &got)
	if got.Token == "" || got.AccessID != "" {
		t.Fatalf("the first computer: %s", body)
	}

	k.token, who = got.Token, access.Identity{Service: "desk.access"}
	for why, give := range map[string][]string{
		"another service token": {`{"id":"other.access","secret":"s3cret"}`},
		"another secret":        {`{"id":"desk.access","secret":"guess"}`, "CF-Access-Client-Secret", "s3cret"},
		"no secret":             {`{"id":"desk.access","secret":" "}`},
	} {
		if code, body := k.do("POST", "/api/worker/access", give[0], give[1:]...); code != 403 {
			t.Errorf("%s: %d %s", why, code, body)
		}
	}
	if code, body := k.do("POST", "/api/worker/access", `{"id":"desk.access","secret":"s3cret"}`, "CF-Access-Client-Secret", "s3cret"); code != 200 {
		t.Fatalf("the computer giving its service token: %d %s", code, body)
	}
	if info, err := os.Stat(filepath.Join(home, "kamar", "access-service.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the kept service token: %v %v", info, err)
	}
	if _, body := k.do("POST", "/api/machines/connect", `{"name":"laptop"}`); strings.Contains(body, "s3cret") {
		t.Errorf("a service token got the secret: %s", body)
	}

	k.token, who = page, access.Identity{Email: "me@example.com"}
	if _, body := k.do("GET", "/api/me", ""); !strings.Contains(body, `"accessKept":true`) {
		t.Errorf("me once a computer ran: %s", body)
	}
	_, body = k.do("POST", "/api/machines/connect", `{"name":"laptop"}`)
	json.Unmarshal([]byte(body), &got)
	if got.AccessID != "desk.access" || got.AccessSecret != "s3cret" {
		t.Errorf("the next computer: %s", body)
	}
}

// fakeGitHub is GitHub as kamar's app meets it: it registers the app, signs the user in, renews their token, and
// lists where the app is installed.
func fakeGitHub(t *testing.T) *httptest.Server {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch {
		case r.Method == "POST" && r.URL.Path == "/app-manifests/c0de/conversions" && auth != "":
			w.WriteHeader(401)
		case r.Method == "POST" && r.URL.Path == "/app-manifests/c0de/conversions":
			w.WriteHeader(201)
			w.Write([]byte(`{"id":1,"slug":"kamar-1a2b3c","name":"Kamar 1a2b3c","client_id":"Iv1.app","client_secret":"cs","pem":"PEM",
				"html_url":"https://github.com/apps/kamar-1a2b3c","owner":{"login":"me"}}`))
		case r.Method == "POST" && r.URL.Path == "/login/oauth/access_token":
			r.ParseForm()
			if r.Form.Get("client_id") != "Iv1.app" || r.Form.Get("client_secret") != "cs" {
				w.Write([]byte(`{"error":"incorrect_client_credentials"}`))
				return
			}
			switch {
			case r.Form.Get("code") == "ok":
				w.Write([]byte(`{"access_token":"ghu_1","expires_in":28800,"refresh_token":"ghr_1","refresh_token_expires_in":15897600}`))
			case r.Form.Get("code") == "evil":
				w.Write([]byte(`{"access_token":"ghu_evil","expires_in":28800,"refresh_token":"ghr_evil"}`))
			case r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") == "ghr_1":
				w.Write([]byte(`{"access_token":"ghu_2","expires_in":28800,"refresh_token":"ghr_2","refresh_token_expires_in":15897600}`))
			default:
				w.Write([]byte(`{"error":"bad_refresh_token"}`))
			}
		case r.URL.Path == "/user" && auth == "Bearer ghu_evil":
			w.Write([]byte(`{"login":"evil"}`))
		case r.URL.Path == "/user" && strings.HasPrefix(auth, "Bearer ghu_"):
			w.Write([]byte(`{"login":"me"}`))
		case r.URL.Path == "/user/installations" && strings.HasPrefix(auth, "Bearer ghu_"):
			w.Write([]byte(`{"total_count":2,"installations":[{"id":7,"account":{"login":"me"}},{"id":8,"account":{"login":"Intake"}}]}`))
		case r.URL.Path == "/user/installations/8/repositories" && strings.HasPrefix(auth, "Bearer ghu_"):
			w.Write([]byte(`{"total_count":1,"repositories":[{"name":"api","owner":{"login":"Intake"},"private":true}]}`))
		case strings.HasPrefix(r.URL.Path, "/user/installations/") && strings.HasPrefix(auth, "Bearer ghu_"):
			w.Write([]byte(`{"total_count":0,"repositories":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gh.Close)
	was := github.Endpoints
	github.Endpoints.API, github.Endpoints.Web = gh.URL, gh.URL
	t.Cleanup(func() { github.Endpoints = was; github.Forget() })
	github.Forget()
	return gh
}

func TestGitHubConnectsWithoutAToken(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	gh := fakeGitHub(t)
	k := setup(t)
	k.s.GitHubAPI = gh.URL
	k.s.Config.Update(func(c *config.Config) error { c.Repos = nil; return nil })
	nobody := access.Identity{}
	k.behindAccess(&nobody)
	k.pair()
	if _, body := k.do("GET", "/api/github", ""); !strings.Contains(body, `"connected":false`) {
		t.Errorf("before connecting: %s", body)
	}
	if code, _ := k.do("POST", "/api/github/connect", `{"origin":"https://evil.example"}`); code != 400 {
		t.Errorf("connecting for another address: %d", code)
	}
	start := func() string {
		t.Helper()
		_, body := k.do("POST", "/api/github/connect", `{"origin":"`+k.url+`"}`)
		var got struct{ URL string }
		json.Unmarshal([]byte(body), &got)
		if !strings.HasPrefix(got.URL, k.url+"/api/github/start?state=") {
			t.Fatalf("connecting: %s", body)
		}
		return got.URL
	}
	page := start()
	state := strings.TrimPrefix(page, k.url+"/api/github/start?state=")

	k.token = ""
	code, body := k.do("GET", strings.TrimPrefix(page, k.url), "")
	form := html.UnescapeString(body)
	if code != 200 || !strings.Contains(form, `action="`+gh.URL+`/settings/apps/new?state=`+state+`"`) ||
		!strings.Contains(form, `"redirect_url":"`+k.url+`/api/github/created"`) || !strings.Contains(form, `"callback_urls":["`+k.url+`/api/github/callback"]`) ||
		!strings.Contains(form, `"request_oauth_on_install":true`) || !strings.Contains(form, `"contents":"write"`) {
		t.Fatalf("the page on the way to GitHub: %d %s", code, form)
	}
	if code, _ := k.do("GET", "/api/github/start?state=guess", ""); code != 410 {
		t.Errorf("a made-up state: %d", code)
	}
	if code, _ := k.do("GET", "/api/github/created?code=c0de&state=guess", ""); code != 410 {
		t.Errorf("registering with a made-up state: %d", code)
	}
	req, _ := http.NewRequest("GET", k.url+"/api/github/created?code=c0de&state="+state, nil)
	res, err := k.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 303 || res.Header.Get("Location") != gh.URL+"/apps/kamar-1a2b3c/installations/new" {
		t.Fatalf("once GitHub registered the app: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if info, err := os.Stat(filepath.Join(home, ".config", "kamar", "github-app.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the app's keys: %v %v", info, err)
	}

	if code, body := k.do("GET", "/api/github/callback?code=evil", ""); code != 502 || !strings.Contains(body, "evil") {
		t.Errorf("signed in to GitHub as someone else: %d %s", code, body)
	}
	if _, ok := github.ReadUser(); ok {
		t.Fatal("kamar kept a token of someone else's")
	}
	req, _ = http.NewRequest("GET", k.url+"/api/github/callback?code=ok&installation_id=8&setup_action=install", nil)
	if res, err = k.client.Do(req); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 303 || res.Header.Get("Location") != "/settings/keys?github=connected" {
		t.Fatalf("once the user installed it: %d %s", res.StatusCode, res.Header.Get("Location"))
	}

	k.pair()
	if _, body := k.do("GET", "/api/github", ""); !strings.Contains(body, `"connected":true`) || !strings.Contains(body, `"login":"me"`) ||
		!strings.Contains(body, `"accounts":["me","Intake"]`) {
		t.Errorf("once connected: %s", body)
	}
	if next := start(); next == page {
		t.Error("two connections shared a state")
	} else if code, _ := k.do("GET", strings.TrimPrefix(next, k.url), ""); code != 303 {
		t.Errorf("adding an organization once the app is registered: %d", code)
	}
	if _, body := k.do("GET", "/api/settings/found", ""); !strings.Contains(body, `"shown":"Intake/api"`) {
		t.Errorf("the repositories the app reaches: %s", body)
	}

	task, _ := k.s.Store.Add(store.Task{Source: "https://github.com/Intake/api.git", Text: "x", Machine: "desk"})
	page2 := k.token
	_, body = k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var desk struct{ Token string }
	json.Unmarshal([]byte(body), &desk)
	k.token = desk.Token
	if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, `"github":"ghu_1"`) {
		t.Errorf("the computer's task: %s", body)
	}
	if _, body := k.do("GET", "/api/worker/tasks/"+task.ID+"/github", ""); !strings.Contains(body, `"token":"ghu_1"`) {
		t.Errorf("a fresh token for the task: %s", body)
	}

	u, _ := github.ReadUser()
	u.Expires = time.Now().Add(10 * time.Minute)
	github.SaveUser(u)
	if _, body := k.do("GET", "/api/worker/tasks/"+task.ID+"/github", ""); !strings.Contains(body, `"token":"ghu_2"`) {
		t.Errorf("a token near its end was not renewed: %s", body)
	}
	if u, _ := github.ReadUser(); u.Refresh != "ghr_2" || time.Until(u.Expires) < 7*time.Hour {
		t.Errorf("the renewed token kept: %+v", u)
	}

	k.token = page2
	k.do("POST", "/api/github/disconnect", `{}`)
	if _, body := k.do("GET", "/api/github", ""); !strings.Contains(body, `"connected":false`) || !strings.Contains(body, `"app":true`) {
		t.Errorf("once disconnected: %s", body)
	}
}

func TestKamarServesItselfToTheComputers(t *testing.T) {
	k := setup(t)
	k.s.Version = "v9"
	k.pair()
	req, _ := http.NewRequest("GET", k.url+"/api/worker/kamar", nil)
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	res, err := k.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	self, _ := os.Executable()
	want, _ := os.ReadFile(self)
	if res.StatusCode != 200 || len(data) != len(want) || res.Header.Get("X-Kamar-Version") != "v9" || len(res.Header.Get("X-Kamar-Sha256")) != 64 {
		t.Errorf("kamar's program: %d, %d bytes of %d, %v", res.StatusCode, len(data), len(want), res.Header)
	}
}

func TestKamarWritesInTheAppsLanguage(t *testing.T) {
	k := setup(t)
	k.pair()
	k.do("GET", "/api/me", "", "Accept-Language", "es-ES,es;q=0.9,en;q=0.8")
	if got := k.s.Config.Get().Strange.Language; got != "español" {
		t.Errorf("the apps speak Spanish, and kamar writes in %q", got)
	}
	k.s.Config.Update(func(c *config.Config) error { c.Strange.Language = "English"; return nil })
	k.do("GET", "/api/me", "", "Accept-Language", "es-ES")
	if got := k.s.Config.Get().Strange.Language; got != "English" {
		t.Errorf("the language the user picked became %q", got)
	}
}

func TestAReleaseGetsNotesOfItsOwn(t *testing.T) {
	k := setup(t)
	k.pair()
	st := k.s.Store
	at := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	st.SavePull(store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 7, Title: "fix(widget): sign the identity", Author: "ada", Body: "It checks the signature."}})
	st.SetBrief("acme/api", 7, "abc", json.RawMessage(`{"summary":"The widget only trusts signed data.","why":"An audit.","changes":[{"area":"widget","what":"checks the signature"}],"risks":[{"level":"high","what":"old widgets stop"}]}`))
	st.SavePull(store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 8, Title: "feat(reports): CSV", Author: "bo"}})
	st.SaveRelease(store.Release{Repo: "acme/api", Name: "v1.0.0", At: at.Add(-48 * time.Hour)})
	st.SaveRelease(store.Release{Repo: "acme/api", Name: "release/v1.1.0", At: at, Pulls: []int{7, 8}})
	asked := make(chan factory.ReleaseInput, 1)
	k.s.Notes = func(_ context.Context, in factory.ReleaseInput) (factory.ReleaseNotes, error) {
		asked <- in
		return factory.ReleaseNotes{Headline: "Safer widget, and CSV reports", Summary: "s", Groups: []factory.ReleaseGroup{{Title: "Security", Items: []string{"#7"}}}}, nil
	}
	path := "/api/releases/acme/api/" + url.PathEscape("release/v1.1.0")
	code, body := k.do("GET", path, "")
	if code != 200 || !strings.Contains(body, `"previous":"v1.0.0"`) || !strings.Contains(body, `"summary":"The widget only trusts signed data."`) ||
		strings.Contains(body, `"notes"`) {
		t.Fatalf("the release before its notes: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/releases/notes", `{"repo":"acme/api","name":"release/v1.1.0"}`); code != 200 || !strings.Contains(body, `"writing":true`) {
		t.Fatalf("asking for the notes: %d %s", code, body)
	}
	in := <-asked
	if len(in.Pulls) != 2 || in.Previous != "v1.0.0" || in.Pulls[0].Why != "An audit." || in.Pulls[0].Areas[0] != "widget: checks the signature" ||
		in.Pulls[0].Risks[0] != "high: old widgets stop" || in.Pulls[1].Title != "feat(reports): CSV" {
		t.Errorf("what the notes were written from: %+v", in)
	}
	var page struct {
		Notes   *factory.ReleaseNotes
		Writing bool
	}
	for i := 0; i < 100; i++ {
		_, body = k.do("GET", path, "")
		page.Notes = nil
		json.Unmarshal([]byte(body), &page)
		if page.Notes != nil && !page.Writing {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if page.Notes == nil || page.Notes.Headline != "Safer widget, and CSV reports" {
		t.Errorf("the release once its notes are written: %s", body)
	}
	if _, body := k.do("POST", "/api/releases/notes", `{"repo":"acme/api","name":"release/v1.1.0"}`); !strings.Contains(body, `"writing":false`) {
		t.Errorf("notes written already were written again: %s", body)
	}
	if code, _ := k.do("GET", "/api/releases/acme/api/v9", ""); code != 404 {
		t.Errorf("a release that is not: %d", code)
	}
}

func TestAComputerTranscribesWhatTheUserSays(t *testing.T) {
	k := setup(t)
	k.pair()
	page := k.token
	post := func(token, path, body string) (int, string) {
		req, _ := http.NewRequest("POST", k.url+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "audio/webm")
		req.AddCookie(&http.Cookie{Name: cookie, Value: token})
		res, err := k.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(data)
	}
	if code, body := post(page, "/api/transcribe", "audio"); code != 503 || !strings.Contains(body, `"code":"voice_off"`) {
		t.Fatalf("with no computer that transcribes: %d %s", code, body)
	}
	_, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var desk struct{ Token string }
	json.Unmarshal([]byte(body), &desk)

	k2 := *k
	k2.token = desk.Token
	k2.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	heard := make(chan string, 1)
	go func() {
		for i := 0; i < 50; i++ {
			_, body := k2.do("POST", "/api/worker/voice/claim", `{"machine":"desk","wait":2}`)
			var j struct {
				ID    string
				Audio []byte
			}
			json.Unmarshal([]byte(body), &j)
			if j.ID == "" {
				continue
			}
			heard <- string(j.Audio)
			k2.do("POST", "/api/worker/voice/"+j.ID, `{"text":"hola Strange"}`)
			return
		}
	}()
	for i := 0; i < 100; i++ {
		if _, me := k.do("GET", "/api/me", ""); strings.Contains(me, `"ready":true`) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, body := post(page, "/api/transcribe", "audio bytes"); code != 200 || !strings.Contains(body, `"text":"hola Strange"`) {
		t.Fatalf("through the computer: %d %s", code, body)
	}
	if got := <-heard; got != "audio bytes" {
		t.Errorf("the computer got %q", got)
	}
	if _, body := k.do("GET", "/api/machines", ""); !strings.Contains(body, `"voice":true`) {
		t.Errorf("the computers list does not say desk transcribes: %s", body)
	}
	k.do("POST", "/api/machines/voice", `{"name":"desk","on":false}`)
	if _, me := k.do("GET", "/api/me", ""); strings.Contains(me, `"ready":true`) {
		t.Errorf("voice still ready once taken off the only computer: %s", me)
	}
	if code, _ := post(page, "/api/transcribe", "audio"); code != 503 {
		t.Errorf("a recording once voice is off that computer: %d", code)
	}
}

func TestDeepgramWritesDownWhatIsSaidAsItIsSaid(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Config.Update(func(c *config.Config) error { c.Strange.Language = "español"; return nil })
	got := make(chan string, 10)
	var asked url.Values
	dg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token dg-key" {
			http.Error(w, "no", 401)
			return
		}
		asked = r.URL.Query()
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		heard := 0
		for {
			kind, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			if kind == websocket.MessageBinary {
				heard += len(data)
				got <- string(data)
				c.Write(r.Context(), websocket.MessageText, []byte(fmt.Sprintf(`{"type":"Results","is_final":false,"channel":{"alternatives":[{"transcript":"hola %d"}]}}`, heard)))
				continue
			}
			if strings.Contains(string(data), "Finalize") {
				c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"Results","is_final":true,"channel":{"alternatives":[{"transcript":"Hola, Strange."}]}}`))
			}
			if strings.Contains(string(data), "CloseStream") {
				c.Close(websocket.StatusNormalClosure, "")
				return
			}
		}
	}))
	defer dg.Close()
	k.s.DeepgramKey = func() (string, error) { return "dg-key", nil }
	k.s.DeepgramAPI = dg.URL
	events, stop := k.s.Hub.Subscribe()
	defer stop()

	if _, me := k.do("GET", "/api/me", ""); !strings.Contains(me, `"ready":true`) {
		t.Errorf("with a Deepgram key and no computer, voice is not ready: %s", me)
	}
	_, body := k.do("POST", "/api/voice/live", `{"type":"audio/webm"}`)
	var started struct{ Session string }
	json.Unmarshal([]byte(body), &started)
	if started.Session == "" {
		t.Fatalf("starting with Deepgram: %s", body)
	}
	if asked.Get("model") != "nova-3" || asked.Get("language") != "es" || asked.Get("interim_results") != "true" || asked.Get("mip_opt_out") != "true" {
		t.Errorf("Deepgram was asked %v", asked)
	}
	req, _ := http.NewRequest("POST", k.url+"/api/voice/live/"+started.Session+"/audio", strings.NewReader("abc"))
	req.Header.Set("Content-Type", "audio/webm")
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	res, err := k.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if piece := <-got; piece != "abc" {
		t.Errorf("Deepgram got %q", piece)
	}
	deadline := time.After(5 * time.Second)
	for partial := ""; partial != "hola 3"; {
		select {
		case e := <-events:
			if e.Type == "voice" {
				partial = e.Data.(map[string]string)["text"]
			}
		case <-deadline:
			t.Fatal("nothing was written down while the user talked")
		}
	}
	if code, body := k.do("POST", "/api/voice/live/"+started.Session+"/end", `{}`); code != 200 || !strings.Contains(body, `"text":"Hola, Strange."`) {
		t.Errorf("what was said in the end: %d %s", code, body)
	}
}
