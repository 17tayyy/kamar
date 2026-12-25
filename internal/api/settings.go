package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/repos"
	"github.com/17tayyy/kamar/internal/settings"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/upgrade"
)

// Key is a key kamar keeps in its config folder, such as its GitHub token: the file it lives in, and Who, which
// proves a key works by saying whose it is.
type Key struct {
	File func() (string, error)
	Who  func(ctx context.Context, key string) (string, error)
}

type keyView struct {
	State   string `json:"state"`
	Who     string `json:"who,omitempty"`
	Problem string `json:"problem,omitempty"`
}

type repoSetting struct {
	config.Repo
	Shown   string   `json:"shown"`
	Name    string   `json:"name"`
	GitHub  string   `json:"github,omitempty"`
	Local   bool     `json:"local"`
	Missing bool     `json:"missing,omitempty"`
	Branch  string   `json:"branch,omitempty"`
	Suggest []string `json:"suggest,omitempty"`
	// Visibility is "public" or "private" once kamar has read it from GitHub.
	Visibility string `json:"visibility,omitempty"`
	// Suggestion is what an agent proposed for its setup and gates, while it is not decided.
	Suggestion *suggestion `json:"suggestion,omitempty"`
	// Last is how each of its gates went, by name, the last time a task of the repository ran it.
	Last map[string]gateLast `json:"last,omitempty"`
	// ShipsOnMerge says each merge reaches production on its own, as release.on_merge says or by default.
	ShipsOnMerge bool `json:"ships_on_merge"`
}

type gateLast struct {
	OK    bool      `json:"ok"`
	Flaky bool      `json:"flaky,omitempty"`
	At    time.Time `json:"at"`
	Task  string    `json:"task"`
}

// automergeDefaults are the paths and the lines a repository's pull requests merged on their own keep to when its
// settings leave them out.
type automergeDefaults struct {
	Protected []string `json:"protected"`
	Lines     int      `json:"lines"`
}

type projectView struct {
	Name   string   `json:"name"`
	Author string   `json:"author"`
	Repos  []string `json:"repos"`
}

type settingsView struct {
	settings.Values
	File     string             `json:"file"`
	Problem  string             `json:"problem,omitempty"`
	Projects []projectView      `json:"projects"`
	Repos    []repoSetting      `json:"repos"`
	Keys     map[string]keyView `json:"keys"`
	// Update is the version that runs, and how kamar's updates of itself went.
	Update *upgrade.Status `json:"update,omitempty"`
	// AutoMerge is what a repository's automerge keeps to when it says nothing else.
	AutoMerge automergeDefaults `json:"automerge"`
	// Deps are the dependency files a repository's ready worktree runs its setup again for, when it says none.
	Deps []string `json:"deps"`
}

// whoCache keeps whose each key is for a while, so that opening the settings does not ask GitHub and Linear each time.
type whoCache struct {
	mu   sync.Mutex
	seen map[string]whoSeen
}

type whoSeen struct {
	stamp string
	at    time.Time
	who   string
	err   error
}

func (s *Server) settingsNow(ctx context.Context) settingsView {
	c := s.Config.Get()
	v := settingsView{Values: settings.Of(c), File: shown(s.Config.Path()), Repos: make([]repoSetting, len(c.Repos)), Keys: map[string]keyView{},
		AutoMerge: automergeDefaults{Protected: config.DefaultProtected, Lines: config.DefaultAutoMergeLines}, Deps: config.DefaultDeps}
	v.Notify.Ready = s.PushKeys != nil
	v.Projects = []projectView{}
	for _, name := range c.ProjectNames() {
		pv := projectView{Name: name, Author: c.ProjectNamed(name).Author, Repos: []string{}}
		for _, r := range c.ReposOf(name) {
			pv.Repos = append(pv.Repos, repo.Name(r.Source))
		}
		v.Projects = append(v.Projects, pv)
	}
	if err := s.Config.Err(); err != nil {
		v.Problem = err.Error()
	}
	if s.Update != nil {
		u := s.Update()
		v.Update = &u
	}
	seen, _ := s.Store.Visibilities()
	last := s.gatesLast()
	var wg sync.WaitGroup
	for i, r := range c.Repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v.Repos[i] = describe(ctx, r, s.Data)
			v.Repos[i].Visibility = seen[v.Repos[i].GitHub]
			v.Repos[i].Last = last[r.Source]
			v.Repos[i].ShipsOnMerge = c.ShipsOnMerge(r, v.Repos[i].GitHub)
			if sg, ok := s.suggestionOf(r.Source); ok && sg.Pending() {
				v.Repos[i].Suggestion = &sg
			}
		}()
	}
	var mu sync.Mutex
	for name, k := range s.allKeys() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			kv := s.keyNow(ctx, name, k)
			mu.Lock()
			v.Keys[name] = kv
			mu.Unlock()
		}()
	}
	wg.Wait()
	return v
}

// gatesLast is how each gate of each repository went the last time one of its recent tasks ran it, by source and
// gate name.
func (s *Server) gatesLast() map[string]map[string]gateLast {
	out := map[string]map[string]gateLast{}
	tasks, err := s.Store.List(200)
	if err != nil {
		return out
	}
	for _, t := range tasks {
		if len(t.Outlined()) == 0 {
			continue
		}
		var rep struct {
			Rounds []struct {
				Gates []struct {
					Gate    struct{ Name string }
					OK      bool
					Flaky   bool
					Skipped string
				}
			}
		}
		if json.Unmarshal(t.Outlined(), &rep) != nil {
			continue
		}
		at := t.Finished
		if at.IsZero() {
			at = t.Started
		}
		for i := len(rep.Rounds) - 1; i >= 0; i-- {
			if len(rep.Rounds[i].Gates) == 0 {
				continue
			}
			for _, g := range rep.Rounds[i].Gates {
				if g.Skipped != "" {
					// A gate the change did not touch says nothing of how it goes: an older task may.
					continue
				}
				byName := out[t.Source]
				if byName == nil {
					byName = map[string]gateLast{}
					out[t.Source] = byName
				}
				if _, ok := byName[g.Gate.Name]; !ok {
					byName[g.Gate.Name] = gateLast{OK: g.OK, Flaky: g.Flaky, At: at, Task: t.ID}
				}
			}
			break
		}
	}
	return out
}

// describe says what kamar knows of a repository for its settings: where it is, its default branch and the checks
// its files suggest, read from its checkout or, for one on GitHub, from kamar's clone once kamar has made it.
func describe(ctx context.Context, r config.Repo, data string) repoSetting {
	rs := repoSetting{Repo: r, Shown: shown(r.Source), Name: repo.Name(r.Source)}
	rs.Project = r.InProject()
	if rs.Gates == nil {
		rs.Gates = []string{}
	}
	dir := r.Source
	if gr, ok := github.ParseRemote(r.Source); ok {
		rs.GitHub, rs.Shown = gr.String(), gr.String()
		if dir = repo.CloneDir(data, r.Source); data == "" || !repo.IsCheckout(dir) {
			return rs
		}
	} else if !repo.IsCheckout(r.Source) {
		rs.Missing = filepath.IsAbs(r.Source)
		return rs
	} else {
		rs.Local = true
		if gr, ok := github.ParseRemote(repo.Origin(r.Source)); ok {
			rs.GitHub = gr.String()
		}
	}
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rs.Branch = repo.DefaultBranchOf(c, dir)
	have := gates.Parse(r.Gates)
	for _, g := range repo.Gates(dir) {
		// A gate the user gave paths to is still the one suggested.
		s := gates.Parse([]string{g})[0]
		if !slices.ContainsFunc(have, func(h gates.Gate) bool { return h.Name == s.Name && h.Command == s.Command }) {
			rs.Suggest = append(rs.Suggest, g)
		}
	}
	return rs
}

// shown writes a path in the home folder from ~/.
func shown(path string) string { return repos.Shown(path) }

// readKeyFile reads a key from its file, with a stamp that changes when the file does; a view says why it could not.
func readKeyFile(k Key) (key, stamp string, not *keyView) {
	path, err := k.File()
	if err != nil {
		return "", "", &keyView{State: "broken", Problem: err.Error()}
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", "", &keyView{State: "missing"}
	case err != nil:
		return "", "", &keyView{State: "broken", Problem: err.Error()}
	case info.Mode().Perm()&0o077 != 0:
		return "", "", &keyView{State: "open", Problem: fmt.Sprintf("%s can be read by others: chmod 600 %s", shown(path), shown(path))}
	}
	if key, err = config.ReadSecret(path, ""); err != nil {
		return "", "", &keyView{State: "broken", Problem: err.Error()}
	}
	return key, info.ModTime().String() + fmt.Sprint(info.Size()), nil
}

func (s *Server) keyNow(ctx context.Context, name string, k Key) keyView {
	key, stamp, not := readKeyFile(k)
	if not != nil {
		return *not
	}
	s.whos.mu.Lock()
	seen, ok := s.whos.seen[name]
	s.whos.mu.Unlock()
	if !ok || seen.stamp != stamp || time.Since(seen.at) > 10*time.Minute {
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		who, err := k.Who(c, key)
		cancel()
		seen = whoSeen{stamp: stamp, at: time.Now(), who: who, err: err}
		if ctx.Err() == nil {
			s.whos.mu.Lock()
			if s.whos.seen == nil {
				s.whos.seen = map[string]whoSeen{}
			}
			s.whos.seen[name] = seen
			s.whos.mu.Unlock()
		}
	}
	if seen.err != nil {
		return keyView{State: "broken", Problem: seen.err.Error()}
	}
	return keyView{State: "saved", Who: seen.who}
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, s.settingsNow(r.Context()))
}

// changeSettings applies a change to the config, tells every app, and answers with the settings as they are now.
func (s *Server) changeSettings(w http.ResponseWriter, r *http.Request, change func(*config.Config) error) {
	if err := s.Config.Update(change); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.settingsNow(r.Context()))
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in settings.Change
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.keeper(r).Save(in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.settingsNow(r.Context()))
}

// keeper saves kamar's own settings as set_setting does, for the device that asks.
func (s *Server) keeper(r *http.Request) settings.Keeper {
	return s.Tools.Settings(mcp.WithMachine(r.Context(), writer(r)))
}

// settingOptions are kamar's own settings, what each changes in each language of the apps, and its default.
func (s *Server) settingOptions(w http.ResponseWriter, r *http.Request) {
	type option struct {
		settings.Option
		Default any `json:"default"`
	}
	out := make([]option, 0, len(settings.Options))
	for _, o := range settings.Options {
		d, err := settings.Default(o.Key)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		out = append(out, option{Option: o, Default: d})
	}
	reply(w, http.StatusOK, out)
}

type foundView struct {
	Source  string     `json:"source"`
	Shown   string     `json:"shown"`
	Name    string     `json:"name"`
	Kind    string     `json:"kind"`
	GitHub  string     `json:"github,omitempty"`
	Private bool       `json:"private,omitempty"`
	About   string     `json:"about,omitempty"`
	Last    *time.Time `json:"last,omitempty"`
	Added   bool       `json:"added"`
}

// found lists what the user may add as repositories: the git checkouts in the home folder of the machine kamar runs
// on, and the repositories on GitHub its token reaches that are not checked out there, such as on a server.
func (s *Server) found(w http.ResponseWriter, r *http.Request) {
	home, err := os.UserHomeDir()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	added, onGitHub := map[string]bool{}, map[string]bool{}
	for _, rp := range s.Config.Get().Repos {
		added[rp.Source] = true
		if gr, ok := github.ParseRemote(rp.Source); ok {
			onGitHub[gr.String()] = true
		} else if gr, ok := github.ParseRemote(repo.Origin(rp.Source)); ok {
			onGitHub[gr.String()] = true
		}
	}
	out := []foundView{}
	checkedOut := map[string]bool{}
	for _, f := range repo.Find(ctx, home, 3) {
		v := foundView{Source: f.Path, Shown: shown(f.Path), Name: filepath.Base(f.Path), Kind: "folder", Added: added[f.Path]}
		if gr, ok := github.ParseRemote(f.Origin); ok {
			v.GitHub = gr.String()
			checkedOut[v.GitHub] = true
		}
		if !f.Last.IsZero() {
			last := f.Last
			v.Last = &last
		}
		out = append(out, v)
	}
	gh := map[string]string{"state": "none"}
	listedOnce := map[string]bool{}
	for _, token := range s.githubTokens() {
		listed, err := github.Client{Token: token, API: s.GitHubAPI}.Repos(ctx, 300)
		if err != nil {
			if gh["state"] != "ok" {
				gh = map[string]string{"state": "error", "problem": err.Error()}
			}
		} else {
			gh = map[string]string{"state": "ok"}
		}
		for _, l := range listed {
			name := l.Repo.String()
			if checkedOut[name] || listedOnce[name] {
				continue
			}
			listedOnce[name] = true
			pushed := l.Pushed
			out = append(out, foundView{Source: l.Repo.CloneURL(), Shown: name, Name: l.Repo.Name, Kind: "github", GitHub: name,
				Private: l.Private, About: l.About, Last: &pushed, Added: onGitHub[name]})
		}
	}
	if token, err := github.AppToken(ctx); err == nil {
		list, err := github.Client{Token: token, API: s.GitHubAPI}.Installations(ctx)
		if err != nil && gh["state"] != "ok" {
			gh = map[string]string{"state": "error", "problem": err.Error()}
		}
		for _, i := range list {
			listed, err := github.Client{Token: token, API: s.GitHubAPI}.InstalledRepos(ctx, i.ID, 300)
			if err != nil {
				if gh["state"] != "ok" {
					gh = map[string]string{"state": "error", "problem": err.Error()}
				}
				continue
			}
			gh = map[string]string{"state": "ok"}
			for _, l := range listed {
				name := l.Repo.String()
				if checkedOut[name] || listedOnce[name] {
					continue
				}
				listedOnce[name] = true
				pushed := l.Pushed
				out = append(out, foundView{Source: l.Repo.CloneURL(), Shown: name, Name: l.Repo.Name, Kind: "github", GitHub: name,
					Private: l.Private, About: l.About, Last: &pushed, Added: onGitHub[name]})
			}
		}
	}
	reply(w, http.StatusOK, map[string]any{"root": shown(home), "repos": out, "github": gh})
}

// allKeys are the keys kamar keeps: its own, and a GitHub token for each owner it keeps one for, named github:<owner>,
// as for an organization the user's own token does not reach.
func (s *Server) allKeys() map[string]Key {
	out := map[string]Key{}
	for name, k := range s.Keys {
		out[name] = k
	}
	if _, ok := s.Keys["github"]; ok {
		for _, owner := range github.Owners() {
			if k, ok := s.ownerKey(owner); ok {
				out["github:"+owner] = k
			}
		}
	}
	return out
}

// ownerKey is the key of the GitHub token for one owner's repositories, checked as kamar's own token is.
func (s *Server) ownerKey(owner string) (Key, bool) {
	gh, ok := s.Keys["github"]
	if !ok {
		return Key{}, false
	}
	if _, err := github.TokenFileFor(owner); err != nil {
		return Key{}, false
	}
	return Key{File: func() (string, error) { return github.TokenFileFor(owner) }, Who: gh.Who}, true
}

// githubToken is the GitHub token saved for kamar, or empty when there is none.
func (s *Server) githubToken() string {
	return s.readKey("github")
}

// githubTokens are the GitHub tokens kamar keeps, its own first.
func (s *Server) githubTokens() []string {
	var out []string
	for _, name := range append([]string{"github"}, ownerKeyNames(s.allKeys())...) {
		if t := s.readKey(name); t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func ownerKeyNames(keys map[string]Key) []string {
	var out []string
	for name := range keys {
		if strings.HasPrefix(name, "github:") {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (s *Server) readKey(name string) string {
	k, ok := s.allKeys()[name]
	if !ok || k.File == nil {
		return ""
	}
	path, err := k.File()
	if err != nil {
		return ""
	}
	token, err := github.ReadToken(path)
	if err != nil {
		return ""
	}
	return token
}

func (s *Server) addRepos(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Sources []string `json:"sources"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var sources []string
	for _, raw := range in.Sources {
		src, err := repos.Source(raw)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		sources = append(sources, src)
	}
	login := ""
	if slices.ContainsFunc(sources, func(src string) bool { _, ok := github.ParseRemote(src); return ok }) {
		login = s.githubLogin(r.Context())
	}
	added, err := repos.Add(s.Config, sources, login)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.settingsNow(r.Context()))
	// A new repository gets a proposal of how to ready its worktrees and check its changes, for the user to accept.
	for _, rp := range added {
		s.detectLater(rp)
	}
}

// githubLogin is the login of the account of kamar's own GitHub token, or empty when it has none or GitHub does not
// say.
func (s *Server) githubLogin(ctx context.Context) string {
	token := s.githubToken()
	if token == "" {
		return ""
	}
	login, _ := github.Client{Token: token, API: s.GitHubAPI}.User(ctx)
	return login
}

// ReachRepo checks that kamar's GitHub access reaches a repository the user is adding, with the token its tasks would
// use, and says the login of the user's own account on GitHub, for the project the repository goes to.
func (s *Server) ReachRepo(ctx context.Context, r github.Repo) (string, error) {
	if err := repos.Reach(ctx, r, s.tokenFor(ctx, r.CloneURL()), s.GitHubAPI); err != nil {
		return "", err
	}
	return s.githubLogin(ctx), nil
}

func (s *Server) updateRepo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		config.Repo
		// The automerge settings change only when they come, as from an app older than them.
		AutoMerge          *string   `json:"automerge"`
		AutoMergeProtected *[]string `json:"automerge_protected"`
		AutoMergeLines     *int      `json:"automerge_lines"`
		// Marking it public and where its issues come from change only when they come, as from an app older than them.
		Public *bool   `json:"public"`
		Issues *string `json:"issues"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.changeSettings(w, r, func(c *config.Config) error {
		// The repository's settings that come always replace what kamar.yaml has, empty or not.
		if err := (repos.Edit{Source: in.Source, Gates: &in.Gates, Setup: &in.Setup, Base: &in.Base, Project: &in.Project, Public: in.Public}).Apply(c); err != nil {
			return err
		}
		i, _ := repos.Index(c, in.Source)
		trim := strings.TrimSpace
		c.Repos[i].Briefs = trim(in.Briefs)
		// Keeping a worktree ready and its dependency files change only when they come, as from an app older than them.
		if in.Ready != nil {
			c.Repos[i].Ready = nil
			if !*in.Ready {
				c.Repos[i].Ready = in.Ready
			}
		}
		// Linking the issue with "Fixes" changes only when it comes, as from an app older than it.
		if in.Fixes != nil {
			c.Repos[i].Fixes = nil
			if !*in.Fixes {
				c.Repos[i].Fixes = in.Fixes
			}
		}
		if in.Deps != nil {
			c.Repos[i].Deps = nonEmpty(in.Deps)
			if slices.Equal(c.Repos[i].Deps, config.DefaultDeps) {
				c.Repos[i].Deps = nil
			}
		}
		c.Repos[i].Verify = strings.TrimSpace(in.Verify)
		// The MCP servers change only when they come, as from an app older than them.
		if in.MCP != nil {
			c.Repos[i].MCP = mcpServers(in.MCP)
		}
		if in.Issues != nil {
			c.Repos[i].Issues = trim(*in.Issues)
		}
		c.Repos[i].Linear = config.LinearRepo{Team: trim(in.Linear.Team), Project: trim(in.Linear.Project),
			Started: trim(in.Linear.Started), Review: trim(in.Linear.Review)}
		rel := config.Release{Tags: trim(in.Release.Tags), Branch: trim(in.Release.Branch), Sections: c.Repos[i].Release.Sections, Files: c.Repos[i].Release.Files,
			OnMerge: in.Release.OnMerge, Notify: c.Repos[i].Release.Notify}
		// Telling about the next release changes only when it comes, as from an app older than it.
		if in.Release.Notify != nil {
			rel.Notify = nil
			if !*in.Release.Notify {
				rel.Notify = in.Release.Notify
			}
		}
		if in.Release.Sections != nil {
			rel.Sections = nonEmpty(in.Release.Sections)
		}
		if in.Release.Files != nil {
			rel.Files = nonEmpty(in.Release.Files)
		}
		c.Repos[i].Release = rel
		if in.AutoMerge != nil {
			c.Repos[i].AutoMerge = ""
			if mode := trim(*in.AutoMerge); mode != "" && mode != config.AutoMergeOff {
				c.Repos[i].AutoMerge = mode
			}
		}
		if in.AutoMergeProtected != nil {
			c.Repos[i].AutoMergeProtected = nonEmpty(*in.AutoMergeProtected)
			if slices.Equal(c.Repos[i].AutoMergeProtected, config.DefaultProtected) {
				c.Repos[i].AutoMergeProtected = nil
			}
		}
		if in.AutoMergeLines != nil {
			c.Repos[i].AutoMergeLines = *in.AutoMergeLines
			if *in.AutoMergeLines == config.DefaultAutoMergeLines {
				c.Repos[i].AutoMergeLines = 0
			}
		}
		return nil
	})
}

// mcpServers are the MCP servers given, trimmed, nil when there are none.
func mcpServers(in []config.MCPServer) []config.MCPServer {
	var out []config.MCPServer
	trimmed := func(m map[string]string) map[string]string {
		var t map[string]string
		for k, v := range m {
			if k = strings.TrimSpace(k); k != "" {
				if t == nil {
					t = map[string]string{}
				}
				t[k] = strings.TrimSpace(v)
			}
		}
		return t
	}
	for _, m := range in {
		out = append(out, config.MCPServer{Name: strings.TrimSpace(m.Name), Type: strings.TrimSpace(m.Type), URL: strings.TrimSpace(m.URL),
			Command: strings.TrimSpace(m.Command), Args: nonEmpty(m.Args), Headers: trimmed(m.Headers), Env: trimmed(m.Env)})
	}
	return out
}

// nonEmpty is the lines given, trimmed, without the empty ones.
func nonEmpty(lines []string) []string {
	var out []string
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// saveProject renames a project, moving its repositories, digests and conversations, or sets who its commits are by.
func (s *Server) saveProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string  `json:"name"`
		Rename string  `json:"rename"`
		Author *string `json:"author"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	rename := strings.TrimSpace(in.Rename)
	if !slices.Contains(s.Config.Get().ProjectNames(), in.Name) {
		fail(w, http.StatusNotFound, fmt.Errorf("kamar has no project named %q", in.Name))
		return
	}
	if rename != "" && rename != in.Name && slices.Contains(s.Config.Get().ProjectNames(), rename) {
		fail(w, http.StatusBadRequest, fmt.Errorf("there is a project named %q already: move its repositories one by one", rename))
		return
	}
	err := s.Config.Update(func(c *config.Config) error {
		name := in.Name
		if rename != "" && rename != name {
			for i, rp := range c.Repos {
				if rp.InProject() == name {
					c.Repos[i].Project = rename
				}
			}
			for i := range c.Projects {
				if c.Projects[i].Name == name {
					c.Projects[i].Name = rename
				}
			}
			for i := range c.Digests {
				if c.Digests[i].Project == name {
					c.Digests[i].Project = rename
				}
			}
			name = rename
		}
		if in.Author != nil {
			author := strings.TrimSpace(*in.Author)
			i := slices.IndexFunc(c.Projects, func(p config.Project) bool { return p.Name == name })
			switch {
			case i < 0 && author != "":
				c.Projects = append(c.Projects, config.Project{Name: name, Author: author})
			case i >= 0 && author == "":
				c.Projects = slices.Delete(c.Projects, i, i+1)
			case i >= 0:
				c.Projects[i].Author = author
			}
		}
		return nil
	})
	if err == nil && rename != "" && rename != in.Name {
		err = s.Store.RenameProject(in.Name, rename)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.settingsNow(r.Context()))
}

func (s *Server) removeRepo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string `json:"source"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	// The hosts of its secrets go with it from kamar.yaml, and without them the values would reach its tasks still alive,
	// or those of the repository added again: they are forgotten first, and come back only when it could not be removed.
	back, err := s.forgetHosted(in.Source)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.changeSettings(w, r, func(c *config.Config) error {
		i := slices.IndexFunc(c.Repos, func(rp config.Repo) bool { return rp.Source == in.Source })
		if i < 0 {
			return fmt.Errorf("%s is not one of kamar's repositories", shown(in.Source))
		}
		c.Repos = slices.Delete(c.Repos, i, i+1)
		return nil
	})
	if slices.ContainsFunc(s.Config.Get().Repos, func(rp config.Repo) bool { return rp.Source == in.Source }) {
		back()
	}
}

// saveKey keeps a key once it proves to work, or forgets it. kamar never gives a key back.
func (s *Server) saveKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string `json:"name"`
		Key    string `json:"key"`
		Remove bool   `json:"remove"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if status, err := s.SaveKey(r.Context(), in.Name, in.Key, in.Remove); err != nil {
		fail(w, status, err)
		return
	}
	reply(w, http.StatusOK, s.settingsNow(r.Context()))
}

// SaveKey keeps one of kamar's keys, only once it works, or removes it; it says the HTTP status of what went wrong.
func (s *Server) SaveKey(ctx context.Context, name, key string, remove bool) (int, error) {
	k, ok := s.allKeys()[name]
	if owner, isOwner := strings.CutPrefix(name, "github:"); !ok && isOwner {
		k, ok = s.ownerKey(owner)
	}
	if !ok {
		return http.StatusNotFound, fmt.Errorf("kamar keeps no key named %q", name)
	}
	path, err := k.File()
	if err != nil {
		return http.StatusInternalServerError, err
	}
	if remove {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return http.StatusInternalServerError, err
		}
	} else {
		key = strings.TrimSpace(key)
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		who, err := k.Who(ctx, key)
		cancel()
		if err != nil {
			return http.StatusBadRequest, fmt.Errorf("the key did not work: %v", err)
		}
		if err := config.WriteSecret(path, key); err != nil {
			return http.StatusBadRequest, err
		}
		s.keepWhose(name, k, who)
	}
	// What kamar kept from Linear or GitHub was read with the old key.
	_ = s.Store.ForgetCached("issues")
	s.Hub.Publish(Event{Type: "changed"})
	return http.StatusOK, nil
}

// pause pauses the queue or resumes it: while paused, no queued task starts, and the running ones go on.
func (s *Server) pause(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paused bool `json:"paused"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Store.SetPaused(in.Paused); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]bool{"paused": in.Paused})
}

type deviceView struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Paired time.Time `json:"paired"`
	Seen   time.Time `json:"seen"`
	This   bool      `json:"this"`
	// Notified says whether the device takes notifications.
	Notified bool `json:"notified"`
}

func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	out, err := s.devicesFor(r)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, out)
}

// devicesFor are the paired devices, as the one that asks sees them.
func (s *Server) devicesFor(r *http.Request) ([]deviceView, error) {
	me := r.Context().Value(deviceKey{}).(store.Device)
	ds, err := s.Store.Devices()
	if err != nil {
		return nil, err
	}
	subs, err := s.Store.Subscriptions("")
	if err != nil {
		return nil, err
	}
	notified := map[string]bool{}
	for _, sub := range subs {
		notified[sub.Device] = true
	}
	out := make([]deviceView, 0, len(ds))
	for _, d := range ds {
		out = append(out, deviceView{ID: d.ID, Name: d.Name, Paired: d.Created, Seen: d.Seen, This: d.ID == me.ID, Notified: notified[d.ID]})
	}
	return out, nil
}

func (s *Server) removeDevice(w http.ResponseWriter, r *http.Request) {
	me := r.Context().Value(deviceKey{}).(store.Device)
	id := r.PathValue("id")
	if id == me.ID {
		fail(w, http.StatusBadRequest, errors.New("this is the device you are on: unpair it instead"))
		return
	}
	if err := s.Store.RemoveDevice(id); err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"removed": id})
}
