package api

import (
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/repos"
	"github.com/17tayyy/kamar/internal/vault"
)

// repoRest is what hardly anyone changes of a repository, which the window folds.
type repoRest struct {
	Public bool `json:"public"`
	// Visibility is what GitHub says of who may read it, once kamar has read it.
	Visibility    string     `json:"visibility,omitempty"`
	Fixes         bool       `json:"fixes"`
	Briefs        string     `json:"briefs"`
	LinearStarted string     `json:"linear_started"`
	LinearReview  string     `json:"linear_review"`
	Ready         bool       `json:"ready"`
	Deps          []string   `json:"deps"`
	Verify        string     `json:"verify"`
	MCP           []mcpNow   `json:"mcp"`
	Release       releaseNow `json:"release"`
	// Proposed is what an agent proposes, once it is ready, or why it could not.
	Proposed *proposedNow `json:"proposed,omitempty"`
}

type releaseNow struct {
	Tags    string `json:"tags"`
	Branch  string `json:"branch"`
	OnMerge bool   `json:"on_merge"`
	// OnMergeUsual is what OnMerge is when kamar.yaml does not say.
	OnMergeUsual bool     `json:"on_merge_usual"`
	Notify       bool     `json:"notify"`
	Sections     []string `json:"sections"`
	Files        []string `json:"files"`
}

// mcpNow is an MCP server with only the names of its headers or variables: a key may be written in one of them.
type mcpNow struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	URL     string   `json:"url,omitempty"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args"`
	Names   []string `json:"names"`
	// Missing are the keys it names that the repository has no value for.
	Missing []string `json:"missing"`
}

type proposedNow struct {
	Setup  string              `json:"setup"`
	Gates  []factory.SetupGate `json:"gates"`
	Verify string              `json:"verify"`
	Notes  string              `json:"notes,omitempty"`
	Error  string              `json:"error,omitempty"`
	// Blocked says it failed for what only the user can fix, which may be dismissed.
	Blocked bool      `json:"blocked,omitempty"`
	At      time.Time `json:"at"`
}

func proposedOf(sg suggestion) *proposedNow {
	return &proposedNow{Setup: sg.Setup, Gates: append([]factory.SetupGate{}, sg.Gates...), Verify: sg.Verify, Notes: sg.Notes, Error: sg.Error,
		Blocked: sg.Blocked, At: sg.At}
}

func restOf(c config.Config, r config.Repo, keys []keyNow, seenAs map[string]string) repoRest {
	name := gitHubName(r)
	unsaid := r
	unsaid.Release.OnMerge = nil
	v := repoRest{Public: r.Public, Visibility: seenAs[name], Fixes: r.LinksFixes(), Briefs: r.Briefs, LinearStarted: r.Linear.Started, LinearReview: r.Linear.Review,
		Ready: r.Ready == nil || *r.Ready, Deps: r.DepFiles(), Verify: r.Verify, MCP: []mcpNow{},
		Release: releaseNow{Tags: r.Release.Tags, Branch: r.Release.Branch, OnMerge: c.ShipsOnMerge(r, name), OnMergeUsual: c.ShipsOnMerge(unsaid, name),
			Notify: r.Release.Notifies(), Sections: append([]string{}, r.Release.Sections...), Files: append([]string{}, r.Release.Files...)}}
	for _, m := range r.MCP {
		now := mcpNow{Name: m.Name, Type: m.Type, URL: m.URL, Command: m.Command, Args: append([]string{}, m.Args...), Missing: []string{},
			Names: slices.AppendSeq([]string{}, maps.Keys(m.Headers))}
		now.Names = slices.AppendSeq(now.Names, maps.Keys(m.Env))
		slices.Sort(now.Names)
		for _, s := range m.Secrets() {
			if !slices.ContainsFunc(keys, func(k keyNow) bool { return k.Name == s && k.Updated != nil }) {
				now.Missing = append(now.Missing, s)
			}
		}
		v.MCP = append(v.MCP, now)
	}
	return v
}

// gitHubName is the repository on GitHub, as owner/name, that one of kamar's is of, or empty.
func gitHubName(r config.Repo) string {
	if gr, ok := github.ParseRemote(r.Source); ok {
		return gr.String()
	}
	return r.GitHub
}

// originOf is gitHubName, also for a folder whose origin kamar has not noted.
func originOf(r config.Repo) string {
	if name := gitHubName(r); name != "" {
		return name
	}
	if gr, ok := github.ParseRemote(repo.Origin(r.Source)); ok {
		return gr.String()
	}
	return ""
}

// restChange is the part of a change of a repository that is of what the window folds.
type restChange struct {
	Project       *string        `json:"project"`
	Public        *bool          `json:"public"`
	Fixes         *bool          `json:"fixes"`
	Briefs        *string        `json:"briefs"`
	LinearStarted *string        `json:"linear_started"`
	LinearReview  *string        `json:"linear_review"`
	Ready         *bool          `json:"ready"`
	Deps          *listChange    `json:"deps"`
	Verify        *string        `json:"verify"`
	MCP           *mcpChange     `json:"mcp"`
	Release       *releaseChange `json:"release"`
}

type releaseChange struct {
	Tags     *string     `json:"tags"`
	Branch   *string     `json:"branch"`
	OnMerge  *bool       `json:"on_merge"`
	Notify   *bool       `json:"notify"`
	Sections *listChange `json:"sections"`
	Files    *listChange `json:"files"`
}

// listChange adds to a list and takes out of it what it names, for two changes at once to be both kept.
type listChange struct {
	Add  []string `json:"add"`
	Drop []string `json:"drop"`
}

func (l listChange) over(list []string) []string {
	drop := nonEmpty(l.Drop)
	out := slices.DeleteFunc(slices.Clone(list), func(x string) bool { return slices.Contains(drop, x) })
	for _, x := range nonEmpty(l.Add) {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return nonEmpty(out)
}

// unlessUsual is what kamar.yaml says of a switch: nothing when it is as it comes.
func unlessUsual(on, usual bool) *bool {
	if on == usual {
		return nil
	}
	return &on
}

func (in restChange) apply(c config.Config, r *config.Repo) error {
	if in.Project != nil {
		p := strings.TrimSpace(*in.Project)
		if p == "" {
			return no("project_empty", "a project needs a name", nil)
		}
		if p != r.InProject() {
			r.Project = p
		}
	}
	if in.Public != nil {
		r.Public = *in.Public
	}
	if in.Fixes != nil {
		r.Fixes = unlessUsual(*in.Fixes, true)
	}
	if in.Ready != nil {
		r.Ready = unlessUsual(*in.Ready, true)
	}
	for _, f := range []struct {
		in *string
		to *string
	}{{in.Briefs, &r.Briefs}, {in.LinearStarted, &r.Linear.Started}, {in.LinearReview, &r.Linear.Review}, {in.Verify, &r.Verify}} {
		if f.in != nil {
			*f.to = strings.TrimSpace(*f.in)
		}
	}
	if in.Deps != nil {
		r.Deps = in.Deps.over(r.DepFiles())
		// With none left, those kamar comes with are looked at again.
		if slices.Equal(r.Deps, config.DefaultDeps) {
			r.Deps = nil
		}
	}
	if in.Release != nil {
		in.Release.apply(c, r)
	}
	if in.MCP != nil {
		return in.MCP.apply(r)
	}
	return nil
}

func (in releaseChange) apply(c config.Config, r *config.Repo) {
	to := &r.Release
	if in.Tags != nil {
		to.Tags = strings.TrimSpace(*in.Tags)
	}
	if in.Branch != nil {
		to.Branch = strings.TrimSpace(*in.Branch)
	}
	if in.OnMerge != nil {
		to.OnMerge = nil
		to.OnMerge = unlessUsual(*in.OnMerge, c.ShipsOnMerge(*r, gitHubName(*r)))
	}
	if in.Notify != nil {
		to.Notify = unlessUsual(*in.Notify, true)
	}
	if in.Sections != nil {
		to.Sections = in.Sections.over(to.Sections)
	}
	if in.Files != nil {
		to.Files = in.Files.over(to.Files)
	}
}

// mcpChange is a change of the MCP server named Was, or a new one when it is empty. Set are the headers or variables
// written whole again and Unset those taken out: the others keep their value, which the app never had.
type mcpChange struct {
	Was     string            `json:"was"`
	Remove  bool              `json:"remove"`
	Name    *string           `json:"name"`
	Type    string            `json:"type"`
	URL     *string           `json:"url"`
	Command *string           `json:"command"`
	Args    *[]string         `json:"args"`
	Set     map[string]string `json:"set"`
	Unset   []string          `json:"unset"`
}

var (
	mcpName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	mcpKey   = regexp.MustCompile(`\$\{([^}]*)\}`)
	pairName = map[string]*regexp.Regexp{
		config.MCPHTTP:  regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$"),
		config.MCPStdio: regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`),
	}
)

func (in mcpChange) apply(r *config.Repo) error {
	at := -1
	m := config.MCPServer{Type: in.Type}
	if in.Was != "" {
		at = slices.IndexFunc(r.MCP, func(m config.MCPServer) bool { return m.Name == in.Was })
		switch {
		case at < 0 && in.Remove:
			return nil
		case at < 0:
			return no("mcp_gone", "that MCP server is no longer there", nil)
		case in.Remove:
			r.MCP = slices.Delete(slices.Clone(r.MCP), at, at+1)
			if len(r.MCP) == 0 {
				r.MCP = nil
			}
			return nil
		}
		m = r.MCP[at]
	}
	if in.Name != nil {
		m.Name = strings.TrimSpace(*in.Name)
	}
	if in.URL != nil {
		m.URL = strings.TrimSpace(*in.URL)
	}
	if in.Command != nil {
		m.Command = strings.TrimSpace(*in.Command)
	}
	if in.Args != nil {
		m.Args = nonEmpty(*in.Args)
	}
	pairs := &m.Headers
	if m.Type == config.MCPStdio {
		pairs = &m.Env
	}
	*pairs = in.pairs(m.Type, *pairs)
	if err := mcpTaken(m, in.Set); err != nil {
		return err
	}
	if slices.ContainsFunc(r.MCP, func(o config.MCPServer) bool { return o.Name == m.Name && o.Name != in.Was }) {
		return no("mcp_there", "there is an MCP server with that name already", map[string]any{"name": m.Name})
	}
	r.MCP = slices.Clone(r.MCP)
	if at < 0 {
		r.MCP = append(r.MCP, m)
	} else {
		r.MCP[at] = m
	}
	return nil
}

func (in mcpChange) pairs(kind string, had map[string]string) map[string]string {
	out := map[string]string{}
	maps.Copy(out, had)
	drop := func(name string) {
		// The name of a header is the same in capitals or not, and that of a variable is not.
		maps.DeleteFunc(out, func(k, _ string) bool { return k == name || kind == config.MCPHTTP && strings.EqualFold(k, name) })
	}
	for _, name := range in.Unset {
		drop(strings.TrimSpace(name))
	}
	for name, value := range in.Set {
		name = strings.TrimSpace(name)
		drop(name)
		out[name] = strings.TrimSpace(value)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// mcpTaken says why a server cannot be kept, with a code for the app. What it says never has a value of a header or a
// variable.
func mcpTaken(m config.MCPServer, set map[string]string) error {
	if !mcpName.MatchString(m.Name) {
		return no("mcp_name", "a server needs a name of letters, digits, - and _", nil)
	}
	switch m.Type {
	case config.MCPHTTP:
		if u, err := url.Parse(m.URL); err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
			return no("mcp_url", "an http server needs its address, starting with https://", nil)
		}
	case config.MCPStdio:
		if m.Command == "" {
			return no("mcp_command", "a server needs the command that starts it", nil)
		}
	default:
		return no("mcp_type", "a server is http or stdio", nil)
	}
	for name, value := range set {
		if !pairName[m.Type].MatchString(strings.TrimSpace(name)) || strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\r\n") {
			return no("mcp_pair", "a header or a variable needs its name and its value, in one line", nil)
		}
		for _, ref := range mcpKey.FindAllStringSubmatch(value, -1) {
			if !vault.Name.MatchString(ref[1]) {
				return no("mcp_key", "a key is named as ${ERRORS_TOKEN}", nil)
			}
		}
	}
	return nil
}

// addReposNow adds the repositories the user chose or wrote, and answers with each as the window has them, for it to open
// them at once. One kamar has already is said when there is nothing else to add.
func (s *Server) addReposNow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Sources []string `json:"sources"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	have := s.Config.Get().Repos
	var sources []string
	there := ""
	for _, raw := range nonEmpty(in.Sources) {
		src, err := repos.Source(raw)
		if err != nil {
			refuseChange(w, no("source", err.Error(), map[string]any{"source": raw}))
			return
		}
		// By its address or in a folder, one on GitHub is the same repository.
		name := originOf(config.Repo{Source: src})
		if slices.ContainsFunc(have, func(rp config.Repo) bool {
			return rp.Source == src || name != "" && strings.EqualFold(originOf(rp), name)
		}) {
			if there = name; there == "" {
				there = repos.Shown(src)
			}
			continue
		}
		have = append(have, config.Repo{Source: src})
		sources = append(sources, src)
	}
	switch {
	case len(sources) == 0 && there != "":
		refuseChange(w, no("repo_there", "kamar has "+there+" already", map[string]any{"name": there}))
		return
	case len(sources) == 0:
		refuseChange(w, no("source_empty", "say which repository: a folder on this machine or a GitHub URL", nil))
		return
	}
	login := ""
	if slices.ContainsFunc(sources, func(src string) bool { _, ok := github.ParseRemote(src); return ok }) {
		login = s.githubLogin(r.Context())
	}
	added, err := repos.Add(s.Config, sources, login)
	if err != nil {
		refuseChange(w, err)
		return
	}
	type addedRepo struct {
		Project string  `json:"project"`
		Repo    repoNow `json:"repo"`
	}
	out := []addedRepo{}
	c := s.Config.Get()
	places, _ := s.Store.Places(time.Now())
	seenAs, _ := s.Store.Visibilities()
	for _, rp := range added {
		// A new repository gets a proposal of how to ready its copies and check its changes, for the user to accept.
		s.detectLater(rp)
		now, _ := s.repoNow(c, rp, nil, places, seenAs)
		out = append(out, addedRepo{Project: rp.InProject(), Repo: now})
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"added": out})
}

// removeRepoNow takes a repository out as removeRepo does, and answers only which: the settings of before, which that one
// answers with, have the headers and the variables of the MCP servers of the others.
func (s *Server) removeRepoNow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string `json:"source"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if status, err := s.takeOut(in.Source); status == http.StatusInternalServerError {
		fail(w, status, err)
	} else if err != nil {
		refuseChange(w, err)
	} else {
		reply(w, http.StatusOK, map[string]any{"source": in.Source})
	}
}
