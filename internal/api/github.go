package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/address"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

// The user connects GitHub from kamar's settings in a few clicks and no token: kamar registers an app of the user's
// own on GitHub from a manifest, the user installs it on their account and on the organizations they choose, and
// kamar acts as them through it. These routes walk the browser through it.

// flows are the connections to GitHub under way, each started by a paired device, by an unguessable state that
// GitHub carries back.
type flows struct {
	mu   sync.Mutex
	open map[string]flow
}

type flow struct {
	origin  string
	back    string
	started time.Time
}

const flowLife = time.Hour

func (f *flows) start(origin, back string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.open == nil {
		f.open = map[string]flow{}
	}
	for state, fl := range f.open {
		if time.Since(fl.started) > flowLife {
			delete(f.open, state)
		}
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	state := hex.EncodeToString(b)
	f.open[state] = flow{origin: origin, back: back, started: time.Now()}
	return state
}

// back is the page of kamar's the latest connection under way started from, for GitHub's last step, which carries no
// state; the settings of GitHub when none says.
func (f *flows) back() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	to, at := address.GitHub(), time.Time{}
	for _, fl := range f.open {
		if fl.back != "" && fl.started.After(at) && time.Since(fl.started) <= flowLife {
			to, at = fl.back, fl.started
		}
	}
	return to
}

// ownPage says whether an address names a page of kamar's own, and nothing at another site. It may have a query, as the
// window of the settings is in it.
func ownPage(p string) bool {
	u, err := url.Parse(p)
	return err == nil && len(p) <= 1000 && strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.ContainsAny(p, "\\\r\n") &&
		u.Scheme == "" && u.Host == "" && u.Fragment == ""
}

// cameBack is the page a connection started from, told how it went.
func cameBack(page, how string) string {
	if strings.Contains(page, "?") {
		return page + "&github=" + how
	}
	return page + "?github=" + how
}

func (f *flows) get(state string) (flow, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fl, ok := f.open[state]
	if !ok || time.Since(fl.started) > flowLife {
		return flow{}, false
	}
	return fl, true
}

// origin is the address the user reaches kamar at, as the page that asks says it, when that is the address the
// request came to.
func origin(r *http.Request, given string) (string, error) {
	u, err := url.Parse(given)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", errors.New("say kamar's address, as the page shows it")
	}
	if u.Host != r.Host && (!byProxy(r) || u.Host != r.Header.Get("X-Forwarded-Host")) {
		return "", errors.New("kamar is not at " + u.Host)
	}
	return u.Scheme + "://" + u.Host, nil
}

// connectGitHub starts connecting GitHub: registering kamar's app the first time, installing it on another account
// later. It returns the page of kamar's to open in the browser, which goes on to GitHub.
func (s *Server) connectGitHub(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Origin string `json:"origin"`
		// Back is the page it was asked from, which GitHub's last step comes back to.
		Back string `json:"back"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	o, err := origin(r, in.Origin)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Back != "" && !ownPage(in.Back) {
		fail(w, http.StatusBadRequest, errors.New("say the page to come back to as a path of kamar's"))
		return
	}
	reply(w, http.StatusOK, map[string]any{"url": o + "/api/github/start?state=" + s.github.start(o, in.Back)})
}

// startGitHub sends the browser on to GitHub: to register kamar's app, with the form GitHub asks to be posted, or to
// install the app once it is registered.
func (s *Server) startGitHub(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	fl, ok := s.github.get(state)
	if !ok {
		githubPage(w, r, http.StatusGone, said(r, "This link expired: connect GitHub again from kamar's settings.",
			"Este enlace ha caducado: vuelve a conectar GitHub desde los ajustes de Kamar."), "", "", "")
		return
	}
	if app, ok := github.ReadApp(); ok {
		http.Redirect(w, r, app.InstallURL(), http.StatusSeeOther)
		return
	}
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	manifest, _ := json.Marshal(github.Manifest(fl.origin, "Kamar "+hex.EncodeToString(b)))
	action := config.GitHubNow().Web + "/settings/apps/new?state=" + url.QueryEscape(state)
	githubPage(w, r, http.StatusOK, said(r, "GitHub asks you to confirm the app kamar works through, which is yours alone.",
		"GitHub te pedirá confirmar la app con la que trabaja Kamar, que es solo tuya."), action, string(manifest), "")
}

// createdGitHub finishes registering kamar's app with the code GitHub gave, and sends the browser on to install it.
func (s *Server) createdGitHub(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if _, ok := s.github.get(q.Get("state")); !ok {
		githubPage(w, r, http.StatusGone, said(r, "This link expired: connect GitHub again from kamar's settings.",
			"Este enlace ha caducado: vuelve a conectar GitHub desde los ajustes de Kamar."), "", "", "")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	app, err := github.Convert(ctx, q.Get("code"))
	if err == nil {
		err = github.SaveApp(app)
	}
	if err != nil {
		githubPage(w, r, http.StatusBadGateway, err.Error(), "", "", cameBack(s.github.back(), "failed"))
		return
	}
	http.Redirect(w, r, app.InstallURL(), http.StatusSeeOther)
}

// callbackGitHub is where GitHub sends the browser once the user installed the app and let it act as them: kamar
// trades the code for a token that acts as them, which must be the app's owner, and shows its settings again.
func (s *Server) callbackGitHub(w http.ResponseWriter, r *http.Request) {
	app, ok := github.ReadApp()
	if !ok {
		githubPage(w, r, http.StatusNotFound, said(r, "kamar has no app on GitHub yet: connect GitHub from kamar's settings.",
			"Kamar aún no tiene app en GitHub: conecta GitHub desde los ajustes de Kamar."), "", "", "")
		return
	}
	if code := r.URL.Query().Get("code"); code != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		u, err := app.Exchange(ctx, code)
		if err == nil {
			err = github.SaveUser(u)
		}
		if err != nil {
			githubPage(w, r, http.StatusBadGateway, err.Error(), "", "", cameBack(s.github.back(), "failed"))
			return
		}
	}
	github.Forget()
	s.stale(gitHubAccounts)
	s.Hub.Publish(Event{Type: "changed"})
	http.Redirect(w, r, cameBack(s.github.back(), "connected"), http.StatusSeeOther)
}

// gitHubState is what the settings show of GitHub: whether kamar's app is registered and connected, as whom, and on
// which accounts it is installed.
func (s *Server) gitHubState(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"app": false, "connected": false}
	app, ok := github.ReadApp()
	if ok {
		out["app"], out["name"], out["page"] = true, app.Name, app.HTMLURL
	}
	if u, ok := github.ReadUser(); ok {
		out["connected"], out["login"] = true, u.Login
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		token, err := github.AppToken(ctx)
		accounts := []string{}
		if err == nil {
			accounts, err = github.Accounts(ctx, token)
		}
		if err != nil {
			out["problem"] = err.Error()
		}
		out["accounts"] = accounts
	}
	reply(w, http.StatusOK, out)
}

func (s *Server) disconnectGitHub(w http.ResponseWriter, r *http.Request) {
	if err := github.Disconnect(); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	_ = s.Store.ForgetCached(gitHubAccounts)
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"connected": false})
}

// said is what to tell the user, in Spanish when their browser asks for it.
func said(r *http.Request, en, es string) string {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "es") {
		return es
	}
	return en
}

var githubPageTemplate = template.Must(template.New("github").Parse(`<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Kamar · GitHub</title>
<style>
:root{color-scheme:light dark;--bg:#faf9f7;--fg:#1f1e1c;--muted:#6f6c66;--btn:#1f1e1c;--btnfg:#faf9f7}
@media (prefers-color-scheme:dark){:root{--bg:#141413;--fg:#ecebe8;--muted:#9a978f;--btn:#ecebe8;--btnfg:#141413}}
body{margin:0;min-height:100vh;display:grid;place-items:center;background:var(--bg);color:var(--fg);font:15px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif}
main{max-width:420px;padding:24px 16px;text-align:center}
p,a{color:var(--muted)}
button{margin-top:8px;border:0;border-radius:8px;padding:9px 16px;background:var(--btn);color:var(--btnfg);font:inherit;cursor:pointer}
</style></head>
<body><main>
<h1 style="font-size:18px;font-weight:600">GitHub</h1>
<p>{{.Message}}</p>
{{if .Action}}<form method="post" action="{{.Action}}"><input type="hidden" name="manifest" value="{{.Manifest}}"><button type="submit">{{.Go}}</button></form>
<script nonce="{{.Nonce}}">document.forms[0].submit()</script>{{end}}
{{if .Back}}<p><a href="{{.Back}}">{{.Home}}</a></p>{{end}}
</main></body></html>`))

// githubPage is a page of kamar's on the way to or from GitHub: what to tell the user, and, when it goes on to GitHub,
// the form it posts there. back, when set, is the page of kamar's to go back to.
func githubPage(w http.ResponseWriter, r *http.Request, status int, message, action, manifest, back string) {
	if status >= 500 {
		log.Printf("connecting GitHub: %s", message)
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	nonce := hex.EncodeToString(b)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-"+nonce+"'; form-action "+config.GitHubNow().Web)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	_ = githubPageTemplate.Execute(w, map[string]string{"Message": message, "Action": action, "Manifest": manifest, "Nonce": nonce,
		"Back": back, "Home": said(r, "Back to kamar", "Volver a Kamar"), "Go": said(r, "Continue on GitHub", "Seguir en GitHub")})
}
