package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/filelock"
)

// kamar reaches GitHub through an app of the user's own: it registers it for them in one step, from a manifest, they
// install it on their account and on the organizations they choose, and kamar then acts as them with a token that
// lasts hours and that it renews itself. The user creates no token by hand.

// Use makes g the GitHub kamar works with, for everything that reaches GitHub from now on.
func Use(g config.GitHub) {
	if config.UseGitHub(g) {
		Forget()
	}
}

// App is the app kamar registered for the user on GitHub.
type App struct {
	ID           int64  `json:"id"`
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	PEM          string `json:"pem"`
	HTMLURL      string `json:"html_url"`
	Owner        string `json:"owner"`
	// GitHub is the web address of the GitHub it is registered on, which is the only one that knows it.
	GitHub string `json:"github,omitempty"`
}

// here says whether the app is on the GitHub kamar works with now. One kept before kamar worked with any other says
// where it is only in its page.
func (a App) here() bool {
	at := a.GitHub
	if at == "" {
		if u, err := url.Parse(a.HTMLURL); err == nil && u.Host != "" {
			at = u.Scheme + "://" + u.Host
		}
	}
	return config.GitHub{Web: at}.Filled().Web == config.GitHubNow().Web
}

// InstallURL is where the user installs the app on their account or an organization, or changes which repositories
// it reaches.
func (a App) InstallURL() string {
	return config.GitHubNow().Web + "/apps/" + url.PathEscape(a.Slug) + "/installations/new"
}

// UserToken is how kamar acts as the user through the app: a token that lasts eight hours, and another that renews
// it, for six months, each time it is used.
type UserToken struct {
	Access         string    `json:"access_token"`
	Expires        time.Time `json:"expires,omitzero"`
	Refresh        string    `json:"refresh_token,omitempty"`
	RefreshExpires time.Time `json:"refresh_expires,omitzero"`
	Login          string    `json:"login"`
}

// ErrNotConnected is how AppToken says the user has not connected GitHub through the app, or must connect it again.
var ErrNotConnected = errors.New("github: connect GitHub in kamar's settings")

// Manifest is the app kamar asks GitHub to register for the user, for the kamar that the user reaches at origin. It
// is public only so that the user may install it on their organizations too: installing it elsewhere gives that
// kamar nothing of the user's.
func Manifest(origin, name string) map[string]any {
	origin = strings.TrimSuffix(origin, "/")
	return map[string]any{
		"name":                     name,
		"url":                      origin,
		"description":              "Lets its owner's kamar read pull requests and issues, push branches, and open pull requests and issues, as them.",
		"hook_attributes":          map[string]any{"url": origin + "/api/github/hook", "active": false},
		"redirect_url":             origin + "/api/github/created",
		"callback_urls":            []string{origin + "/api/github/callback"},
		"public":                   true,
		"request_oauth_on_install": true,
		"default_permissions": map[string]string{
			"contents":      "write",
			"pull_requests": "write",
			// To create the issues of a report the user approved.
			"issues":   "write",
			"metadata": "read",
			// To follow a pull request's CI and fix it when it fails.
			"checks":   "read",
			"statuses": "read",
		},
	}
}

func appFile() (string, error)  { return configFile("github-app.json") }
func userFile() (string, error) { return configFile("github-user.json") }

func configFile(name string) (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// ReadApp is the app kamar registered for the user on the GitHub it works with, if it did.
func ReadApp() (App, bool) {
	var a App
	if readJSON(appFile, &a) != nil || a.ClientID == "" || a.Slug == "" || !a.here() {
		return App{}, false
	}
	return a, true
}

// ReadUser is how kamar acts as the user through its app, if they connected GitHub.
func ReadUser() (UserToken, bool) {
	var u UserToken
	if _, ok := ReadApp(); !ok || readJSON(userFile, &u) != nil || u.Access == "" {
		return UserToken{}, false
	}
	return u, true
}

// SaveApp keeps the app kamar registered on the GitHub it works with, readable only by the user, in place of the one
// it had, whose token goes with it.
func SaveApp(a App) error {
	if err := Disconnect(); err != nil {
		return err
	}
	a.GitHub = config.GitHubNow().Web
	return writeJSON(appFile, a)
}

// SaveUser keeps how kamar acts as the user, readable only by them.
func SaveUser(u UserToken) error { return writeJSON(userFile, u) }

// Disconnect forgets how kamar acts as the user; the app stays, to connect again in one step.
func Disconnect() error {
	path, err := userFile()
	if err != nil {
		return err
	}
	installed.forget()
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func readJSON(file func() (string, error), into any) error {
	path, err := file()
	if err != nil {
		return err
	}
	raw, err := config.ReadSecret(path, "connect GitHub in kamar's settings")
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), into)
}

func writeJSON(file func() (string, error), v any) error {
	path, err := file()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Convert finishes registering the app with the code GitHub gave for it, which only lasts an hour.
func Convert(ctx context.Context, code string) (App, error) {
	var out struct {
		ID           int64                  `json:"id"`
		Slug         string                 `json:"slug"`
		Name         string                 `json:"name"`
		ClientID     string                 `json:"client_id"`
		ClientSecret string                 `json:"client_secret"`
		PEM          string                 `json:"pem"`
		HTMLURL      string                 `json:"html_url"`
		Owner        struct{ Login string } `json:"owner"`
	}
	c := Client{}
	status, body, err := c.call(ctx, http.MethodPost, "/app-manifests/"+url.PathEscape(code)+"/conversions", nil, &out)
	switch {
	case err != nil:
		return App{}, err
	case status != http.StatusCreated && status != http.StatusOK:
		return App{}, fmt.Errorf("github: registering kamar's app: %d %s", status, strings.TrimSpace(body))
	case out.ClientID == "" || out.ClientSecret == "" || out.Slug == "":
		return App{}, errors.New("github: registering kamar's app: GitHub did not give its keys")
	}
	return App{ID: out.ID, Slug: out.Slug, Name: out.Name, ClientID: out.ClientID, ClientSecret: out.ClientSecret, PEM: out.PEM,
		HTMLURL: out.HTMLURL, Owner: out.Owner.Login}, nil
}

// Exchange trades the code GitHub gave once the user authorized the app for a token that acts as them, and checks
// that it acts as the one who owns the app.
func (a App) Exchange(ctx context.Context, code string) (UserToken, error) {
	u, err := a.oauth(ctx, url.Values{"code": {code}})
	if err != nil {
		return u, err
	}
	login, err := Client{Token: u.Access}.User(ctx)
	if err != nil {
		return u, err
	}
	if a.Owner != "" && !strings.EqualFold(login, a.Owner) {
		return u, fmt.Errorf("github: you signed in as %s, but kamar's app is %s's: sign in to GitHub as %s", login, a.Owner, a.Owner)
	}
	u.Login = login
	return u, nil
}

func (a App) oauth(ctx context.Context, form url.Values) (UserToken, error) {
	form.Set("client_id", a.ClientID)
	form.Set("client_secret", a.ClientSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, config.GitHubNow().Web+"/login/oauth/access_token",
		strings.NewReader(form.Encode()))
	if err != nil {
		return UserToken{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	status, data, _, err := send(&http.Client{Timeout: 30 * time.Second}, req, "POST /login/oauth/access_token", networkFailed)
	if err != nil {
		return UserToken{}, err
	}
	var out struct {
		Access         string `json:"access_token"`
		ExpiresIn      int64  `json:"expires_in"`
		Refresh        string `json:"refresh_token"`
		RefreshExpires int64  `json:"refresh_token_expires_in"`
		Error          string `json:"error"`
		Description    string `json:"error_description"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return UserToken{}, fmt.Errorf("github: signing in: %d %s", status, strings.TrimSpace(string(data)))
	}
	switch {
	case out.Error == "bad_refresh_token":
		return UserToken{}, ErrNotConnected
	case out.Error != "":
		return UserToken{}, fmt.Errorf("github: signing in: %s", strings.TrimSpace(out.Error+" "+out.Description))
	case out.Access == "":
		return UserToken{}, errors.New("github: signing in: GitHub gave no token")
	}
	now := time.Now()
	u := UserToken{Access: out.Access, Refresh: out.Refresh}
	if out.ExpiresIn > 0 {
		u.Expires = now.Add(time.Duration(out.ExpiresIn) * time.Second)
	}
	if out.RefreshExpires > 0 {
		u.RefreshExpires = now.Add(time.Duration(out.RefreshExpires) * time.Second)
	}
	return u, nil
}

// renewBefore is how long before it expires kamar renews the token that acts as the user. Renewing ends the old
// token at once, so what reaches GitHub asks for the token each time rather than keeping it.
const renewBefore = 30 * time.Minute

var renewing sync.Mutex

// AppToken is a token that acts as the user through kamar's app, renewed when it nears its end, or ErrNotConnected.
func AppToken(ctx context.Context) (string, error) {
	a, ok := ReadApp()
	if !ok {
		return "", ErrNotConnected
	}
	u, ok := ReadUser()
	if !ok {
		return "", ErrNotConnected
	}
	if fresh(u) {
		return u.Access, nil
	}
	renewing.Lock()
	defer renewing.Unlock()
	unlock, err := lockFile()
	if err != nil {
		return "", err
	}
	defer unlock()
	if u, ok = ReadUser(); !ok {
		return "", ErrNotConnected
	}
	if fresh(u) {
		return u.Access, nil
	}
	if u.Refresh == "" {
		return "", ErrNotConnected
	}
	nu, err := a.oauth(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {u.Refresh}})
	if errors.Is(err, ErrNotConnected) {
		_ = Disconnect()
		return "", err
	}
	if err != nil {
		return "", err
	}
	nu.Login = u.Login
	if err := SaveUser(nu); err != nil {
		return "", err
	}
	return nu.Access, nil
}

func fresh(u UserToken) bool { return u.Expires.IsZero() || time.Until(u.Expires) > renewBefore }

// lockFile keeps two kamars on one machine, such as the server and a command, from renewing the token at once, which
// would end the token one of them just got.
func lockFile() (func(), error) {
	path, err := configFile("github-user.lock")
	if err != nil {
		return nil, err
	}
	return filelock.Lock(path)
}

// Installation is an account the app is installed on, as the user sees it.
type Installation struct {
	ID      int64
	Account string
}

// Installations are the accounts the user installed kamar's app on, which the token reaches.
func (c Client) Installations(ctx context.Context) ([]Installation, error) {
	var out []Installation
	for page := 1; ; page++ {
		var batch struct {
			Total         int `json:"total_count"`
			Installations []struct {
				ID      int64                  `json:"id"`
				Account struct{ Login string } `json:"account"`
			} `json:"installations"`
		}
		status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/user/installations?per_page=100&page=%d", page), nil, &batch)
		switch {
		case err != nil:
			return nil, err
		case status != http.StatusOK:
			return nil, fmt.Errorf("github: listing where kamar's app is installed: %d %s", status, strings.TrimSpace(body))
		}
		for _, i := range batch.Installations {
			out = append(out, Installation{ID: i.ID, Account: i.Account.Login})
		}
		if len(batch.Installations) < 100 {
			return out, nil
		}
	}
}

// InstalledRepos lists the repositories of an installation the token reaches, leaving out the archived ones.
func (c Client) InstalledRepos(ctx context.Context, installation int64, limit int) ([]Listed, error) {
	var out []Listed
	for page := 1; len(out) < limit; page++ {
		var batch struct {
			Repositories []struct {
				Name     string                 `json:"name"`
				Owner    struct{ Login string } `json:"owner"`
				Private  bool                   `json:"private"`
				Archived bool                   `json:"archived"`
				Pushed   time.Time              `json:"pushed_at"`
				About    string                 `json:"description"`
			} `json:"repositories"`
		}
		status, body, err := c.call(ctx, http.MethodGet, fmt.Sprintf("/user/installations/%d/repositories?per_page=100&page=%d", installation, page), nil, &batch)
		switch {
		case err != nil:
			return nil, err
		case status != http.StatusOK:
			return nil, fmt.Errorf("github: listing the repositories kamar's app reaches: %d %s", status, strings.TrimSpace(body))
		}
		for _, r := range batch.Repositories {
			if !r.Archived && len(out) < limit {
				out = append(out, Listed{Repo: Repo{Owner: r.Owner.Login, Name: r.Name}, Private: r.Private, Pushed: r.Pushed, About: r.About})
			}
		}
		if len(batch.Repositories) < 100 {
			break
		}
	}
	return out, nil
}

// installed remembers, for a while, the accounts the app is installed on, to know which owners the app reaches.
var installed = installedCache{wait: 10 * time.Second}

type installedCache struct {
	// wait is how long it waits for GitHub to say, as all that need a token wait behind who asks.
	wait     time.Duration
	mu       sync.Mutex
	accounts []string
	at       time.Time
	// failed is why GitHub did not say, and since when, so that not everyone who asks waits for it again.
	failed   error
	failedAt time.Time
}

// failedKept is how long kamar takes GitHub for unable to say where its app is installed before it asks again.
const failedKept = time.Minute

func (c *installedCache) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.accounts, c.at, c.failed = nil, time.Time{}, nil
}

func (c *installedCache) list(ctx context.Context, token string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.accounts != nil && time.Since(c.at) < 5*time.Minute {
		return c.accounts, nil
	}
	if c.failed != nil && time.Since(c.failedAt) < failedKept {
		return nil, c.failed
	}
	asking, cancel := context.WithTimeout(ctx, c.wait)
	defer cancel()
	list, err := Client{Token: token}.Installations(asking)
	if err != nil {
		// Who left says nothing of GitHub; who ran out of time does.
		if !errors.Is(ctx.Err(), context.Canceled) {
			c.failed, c.failedAt = err, time.Now()
		}
		return nil, err
	}
	c.accounts, c.at, c.failed = []string{}, time.Now(), nil
	for _, i := range list {
		c.accounts = append(c.accounts, i.Account)
	}
	return c.accounts, nil
}

// reaches says whether the app is installed on owner's account, as far as kamar knows; when it cannot tell, it says
// yes, and the call that follows says why not.
func (c *installedCache) reaches(ctx context.Context, token, owner string) bool {
	accounts, err := c.list(ctx, token)
	if err != nil {
		return true
	}
	for _, a := range accounts {
		if strings.EqualFold(a, owner) {
			return true
		}
	}
	return false
}

// Accounts are the accounts kamar's app is installed on, which the token reaches, as kamar saw them last within a
// few minutes.
func Accounts(ctx context.Context, token string) ([]string, error) { return installed.list(ctx, token) }

// Reaches says whether kamar's app is installed on owner's account, as far as kamar knows.
func Reaches(ctx context.Context, token, owner string) bool {
	return installed.reaches(ctx, token, owner)
}

// Forget has kamar look again at where its app is installed, as when the user just installed it somewhere.
func Forget() { installed.forget() }
