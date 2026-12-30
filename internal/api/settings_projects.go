package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/settings"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/vault"
)

// projectsView is the projects with what the window changes of each of their repositories, and the names of the keys kamar
// keeps for them, never what a key is.
type projectsView struct {
	Projects []projectNow `json:"projects"`
	// AutoMerge is what a repository keeps to when it says nothing else.
	AutoMerge automergeDefaults `json:"automerge"`
	// Header is where a key goes when it says no other.
	Header string `json:"header"`
	// Deps are the files that have a ready copy made again when a repository says none.
	Deps []string `json:"deps"`
	// Problem is why some keys may be missing.
	Problem string `json:"problem,omitempty"`
}

type projectNow struct {
	Name   string    `json:"name"`
	Author string    `json:"author"`
	Repos  []repoNow `json:"repos"`
	// ReviewsOf are the people, by their GitHub logins, whose pull requests kamar reviews in its repositories.
	ReviewsOf []string `json:"reviews_of"`
}

type repoNow struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	// Missing says kamar did not find it the last time it looked.
	Missing bool `json:"missing,omitempty"`
	// Proposal is where what an agent proposes for its setup and checks stands, while it is not decided: "detecting", while
	// it reads the repository, "ready", which waits for the user, or "failed".
	Proposal  string    `json:"proposal,omitempty"`
	AutoMerge bool      `json:"automerge"`
	Protected []string  `json:"protected"`
	Lines     int       `json:"lines"`
	Gates     []gateNow `json:"gates"`
	// Found are the checks its files suggest that it does not have.
	Found []gateNow `json:"found"`
	Setup string    `json:"setup"`
	Keys  []keyNow  `json:"keys"`
	Base  string    `json:"base"`
	// Branch is its default branch, once kamar has read it.
	Branch        string `json:"branch,omitempty"`
	Issues        string `json:"issues"`
	LinearTeam    string `json:"linear_team"`
	LinearProject string `json:"linear_project"`
	// Computers are those that take its tasks, "server" for kamar's.
	Computers []string `json:"computers"`
	repoRest
}

// gateNow is a check. Spec is how kamar.yaml has it, which says which one a change is of, and Bare that it has no name of
// its own.
type gateNow struct {
	Spec    string    `json:"spec"`
	Name    string    `json:"name"`
	Command string    `json:"command"`
	Paths   []string  `json:"paths"`
	Bare    bool      `json:"bare,omitempty"`
	Last    *gateLast `json:"last,omitempty"`
}

type keyNow struct {
	Name   string   `json:"name"`
	Hosts  []string `json:"hosts"`
	Header string   `json:"header"`
	// ChecksOnly says the agents never get it, only the checks and the setup.
	ChecksOnly bool `json:"checks_only,omitempty"`
	// Updated is when its value last changed, missing while it has none.
	Updated *time.Time `json:"updated,omitempty"`
}

// seenRepo is what kamar reads of a repository with git and from its files.
type seenRepo struct {
	Missing bool     `json:"missing,omitempty"`
	Branch  string   `json:"branch,omitempty"`
	Found   []string `json:"found,omitempty"`
}

// How long what is slow to read of the repositories is taken as it was: it is read again behind the answer.
const (
	repoFresh  = time.Minute
	gatesFresh = 2 * time.Minute
)

func (s *Server) seenRepo(r config.Repo) (seen seenRepo) {
	kept, _, _ := s.lastKept("repo-seen:"+r.Source, repoFresh, func(ctx context.Context) ([]byte, error) {
		// Without its checks, all those its files suggest come: which it has already is known when the window asks.
		r.Gates = nil
		d := describe(ctx, r, s.Data)
		return json.Marshal(seenRepo{Missing: d.Missing, Branch: d.Branch, Found: d.Suggest})
	})
	_ = json.Unmarshal(kept.Value, &seen)
	return seen
}

func (s *Server) lastGates() (last map[string]map[string]gateLast) {
	kept, _, _ := s.lastKept("gates-last", gatesFresh, func(context.Context) ([]byte, error) { return json.Marshal(s.gatesLast()) })
	_ = json.Unmarshal(kept.Value, &last)
	return last
}

func (s *Server) projectsSection(seen settingsSeen) projectsView {
	v := projectsView{Projects: []projectNow{}, Header: secretproxy.DefaultHeader,
		AutoMerge: automergeDefaults{Protected: config.DefaultProtected, Lines: config.DefaultAutoMergeLines}, Deps: config.DefaultDeps}
	last := s.lastGates()
	seenAs, _ := s.Store.Visibilities()
	places, err := s.Store.Places(time.Now())
	if err != nil {
		v.Problem = err.Error()
	}
	for _, name := range seen.config.ProjectNames() {
		is := seen.config.ProjectNamed(name)
		p := projectNow{Name: name, Author: is.Author, Repos: []repoNow{}, ReviewsOf: append([]string{}, is.ReviewsOf...)}
		for _, r := range seen.config.ReposOf(name) {
			rn, err := s.repoNow(seen.config, r, last[r.Source], places, seenAs)
			if err != nil {
				v.Problem = err.Error()
			}
			p.Repos = append(p.Repos, rn)
		}
		v.Projects = append(v.Projects, p)
	}
	return v
}

func (s *Server) repoNow(c config.Config, r config.Repo, last map[string]gateLast, places []store.Place, seenAs map[string]string) (repoNow, error) {
	is := s.seenRepo(r)
	v := repoNow{Source: r.Source, Name: repo.Name(r.Source), Missing: is.Missing, AutoMerge: r.AutoMerge == config.AutoMergeSafe,
		Protected: protectedOf(r), Lines: r.AutoMergeLines, Gates: []gateNow{}, Found: []gateNow{}, Setup: r.Setup, Base: r.Base, Branch: is.Branch,
		Issues: r.Issues, LinearTeam: r.Linear.Team, LinearProject: r.Linear.Project, Computers: []string{}}
	if gr, ok := github.ParseRemote(r.Source); ok {
		v.Name = gr.String()
	}
	if v.Lines == 0 {
		v.Lines = config.DefaultAutoMergeLines
	}
	sg, ok := s.suggestionOf(r.Source)
	if ok && sg.Pending() {
		v.Proposal = sg.State
	}
	have := gates.Parse(r.Gates)
	for i, g := range have {
		now := gateOf(r.Gates[i], g)
		if l, ok := last[g.Name]; ok {
			now.Last = &l
		}
		v.Gates = append(v.Gates, now)
	}
	for _, spec := range is.Found {
		g := gates.Parse([]string{spec})[0]
		if !slices.ContainsFunc(have, func(h gates.Gate) bool { return h.Name == g.Name && h.Command == g.Command }) {
			v.Found = append(v.Found, gateOf(spec, g))
		}
	}
	for _, p := range places {
		if p.Repos == nil || slices.Contains(p.Repos, r.Source) {
			v.Computers = append(v.Computers, p.Name)
		}
	}
	var err error
	v.Keys, err = s.keysOf(r)
	v.repoRest = restOf(c, r, v.Keys, seenAs)
	if v.Proposal == "ready" || v.Proposal == "failed" {
		v.Proposed = proposedOf(sg)
	}
	return v, err
}

func gateOf(spec string, g gates.Gate) gateNow {
	paths := g.Paths
	if paths == nil {
		paths = []string{}
	}
	return gateNow{Spec: spec, Name: g.Name, Command: strings.TrimSpace(g.Command), Paths: paths, Bare: g.Command == spec}
}

// keysOf are the keys of a repository by name, also those kamar.yaml says the hosts of that have no value yet.
func (s *Server) keysOf(r config.Repo) (keys []keyNow, err error) {
	keys = []keyNow{}
	if s.Vault != nil {
		var kept []vault.Secret
		kept, err = s.Vault.List(r.Source)
		for _, k := range kept {
			keys = append(keys, keyNow{Name: k.Name, Hosts: []string{}, ChecksOnly: proc.ClaudeAccountVar(k.Name), Updated: &k.Updated})
		}
	}
	for _, u := range r.Secrets {
		i := slices.IndexFunc(keys, func(k keyNow) bool { return k.Name == u.Name })
		if i < 0 {
			i = len(keys)
			keys = append(keys, keyNow{Name: u.Name, ChecksOnly: proc.ClaudeAccountVar(u.Name)})
		}
		keys[i].Hosts, keys[i].Header = u.Hosts, u.Header
	}
	slices.SortFunc(keys, func(a, b keyNow) int { return strings.Compare(a.Name, b.Name) })
	return keys, err
}

// protectedOf are the paths that keep a pull request of the repository from being merged on its own.
func protectedOf(r config.Repo) []string {
	if len(r.AutoMergeProtected) > 0 {
		return slices.Clone(r.AutoMergeProtected)
	}
	return slices.Clone(config.DefaultProtected)
}

// notTaken is why kamar does not take a change of a project: its text is for whoever reads English, and code, with what
// it speaks of in data, for the app to say it in its own language.
type notTaken struct {
	code string
	data map[string]any
	text string
}

func (n *notTaken) Error() string { return n.text }

func no(code, text string, data map[string]any) error {
	return &notTaken{code: code, text: text, data: data}
}

// refuseChange answers why a change was not saved, with its code when it has one.
func refuseChange(w http.ResponseWriter, err error) {
	var not *notTaken
	var broken *config.BrokenError
	switch {
	case errors.As(err, &not):
		reply(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "code": not.code, "data": not.data})
	case errors.As(err, &broken):
		reply(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "code": settings.RefusedFile, "data": map[string]any{"problem": broken.Err.Error()}})
	default:
		fail(w, http.StatusBadRequest, err)
	}
}

// repoChange is a change of a repository: only what comes changes. An item of a list is told by what it is and not by its
// place, for two changes from two places to be both kept.
type repoChange struct {
	Source        string      `json:"source"`
	AutoMerge     *bool       `json:"automerge"`
	Lines         *int        `json:"lines"`
	Protect       string      `json:"protect"`
	Unprotect     string      `json:"unprotect"`
	Gate          *gateChange `json:"gate"`
	Setup         *string     `json:"setup"`
	Base          *string     `json:"base"`
	Issues        *string     `json:"issues"`
	LinearTeam    *string     `json:"linear_team"`
	LinearProject *string     `json:"linear_project"`
	restChange
}

// gateChange is a change of the check that was written as Was, or a new one when it is empty; of a check there is, only
// what comes changes.
type gateChange struct {
	Was     string    `json:"was"`
	Remove  bool      `json:"remove"`
	Name    *string   `json:"name"`
	Command *string   `json:"command"`
	Paths   *[]string `json:"paths"`
}

func (s *Server) saveRepoPart(w http.ResponseWriter, r *http.Request) {
	var in repoChange
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Config.Update(in.apply); err != nil {
		refuseChange(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"source": in.Source})
}

func (in repoChange) apply(c *config.Config) error {
	i := slices.IndexFunc(c.Repos, func(r config.Repo) bool { return r.Source == in.Source })
	if i < 0 {
		return no("repo_gone", "kamar has no such repository", nil)
	}
	r := &c.Repos[i]
	was := r.InProject()
	if in.AutoMerge != nil {
		r.AutoMerge = ""
		if *in.AutoMerge {
			r.AutoMerge = config.AutoMergeSafe
		}
	}
	if in.Lines != nil {
		if *in.Lines < 1 {
			return no("lines", "the most lines have to be 1 at least", nil)
		}
		r.AutoMergeLines = *in.Lines
		if *in.Lines == config.DefaultAutoMergeLines {
			r.AutoMergeLines = 0
		}
	}
	if err := in.protect(r); err != nil {
		return err
	}
	if in.Gate != nil {
		if err := in.Gate.apply(r); err != nil {
			return err
		}
	}
	for _, f := range []struct {
		in *string
		to *string
	}{{in.Setup, &r.Setup}, {in.Base, &r.Base}, {in.Issues, &r.Issues}, {in.LinearTeam, &r.Linear.Team}, {in.LinearProject, &r.Linear.Project}} {
		if f.in != nil {
			*f.to = strings.TrimSpace(*f.in)
		}
	}
	if err := in.restChange.apply(*c, r); err != nil {
		return err
	}
	c.DropEmpty(was)
	return nil
}

func (in repoChange) protect(r *config.Repo) error {
	// Several are written with commas, as those of a check: kept as one, it would be a path that no file has.
	add, drop := nonEmpty(strings.Split(in.Protect, ",")), strings.TrimSpace(in.Unprotect)
	if len(add) == 0 && drop == "" {
		return nil
	}
	if bad := (gates.Gate{Paths: add}).BadPath(); bad != "" {
		return no("path", fmt.Sprintf("%q is not a path or a glob such as backend/**", bad), map[string]any{"path": bad})
	}
	paths := protectedOf(*r)
	for _, p := range add {
		if !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	if drop != "" {
		paths = slices.DeleteFunc(paths, func(p string) bool { return p == drop })
		if len(paths) == 0 {
			return no("last_path", "one path has to stay at least", nil)
		}
	}
	r.AutoMergeProtected = paths
	if slices.Equal(paths, config.DefaultProtected) {
		r.AutoMergeProtected = nil
	}
	return nil
}

func (g gateChange) apply(r *config.Repo) error {
	at := -1
	var now gates.Gate
	if g.Was != "" {
		at = gateAt(r.Gates, g.Was)
		if at < 0 && g.Remove {
			return nil
		}
		if at < 0 {
			return no("gate_gone", "that check is no longer there", nil)
		}
		if g.Remove {
			r.Gates = slices.Delete(slices.Clone(r.Gates), at, at+1)
			return nil
		}
		now = gates.Parse(r.Gates[at : at+1])[0]
		if now.Command == r.Gates[at] {
			// Its name is the first word of its command, and not one of its own.
			now.Name = ""
		}
	}
	if g.Name != nil {
		now.Name = strings.TrimSpace(*g.Name)
	}
	if g.Command != nil {
		now.Command = strings.TrimSpace(*g.Command)
	}
	if g.Paths != nil {
		now.Paths = nonEmpty(*g.Paths)
	}
	spec, err := gateSpec(now)
	if err != nil {
		return err
	}
	list := slices.Clone(r.Gates)
	switch {
	case slices.Contains(list, spec):
		// It is there already, as when two devices add the same one.
		if at >= 0 && list[at] != spec {
			return no("gate_there", "there is a check like that already", nil)
		}
	case at < 0:
		list = append(list, spec)
	default:
		list[at] = spec
	}
	r.Gates = list
	return nil
}

// gateAt is which of the checks was written as was: the same one, or the only one with its name or with its command, when
// the rest of it changed meanwhile somewhere else.
func gateAt(specs []string, was string) int {
	if i := slices.Index(specs, was); i >= 0 {
		return i
	}
	of, all := gates.Parse([]string{was})[0], gates.Parse(specs)
	only := func(same func(gates.Gate) bool) int {
		i := slices.IndexFunc(all, same)
		if i < 0 || slices.ContainsFunc(all[i+1:], same) {
			return -1
		}
		return i
	}
	if i := only(func(g gates.Gate) bool { return g.Name == of.Name }); i >= 0 {
		return i
	}
	return only(func(g gates.Gate) bool { return g.Command == of.Command })
}

var plainWord = regexp.MustCompile(`^[\w.-]+$`)

// gateSpec writes a check as kamar.yaml has it, one that reads back as the same.
func gateSpec(g gates.Gate) (string, error) {
	if g.Command == "" {
		return "", no("gate_empty", "a check needs its command", nil)
	}
	if bad := g.BadPath(); bad != "" {
		return "", no("path", fmt.Sprintf("%q is not a path or a glob such as backend/**", bad), map[string]any{"path": bad})
	}
	if g.Name == "" {
		if bare := gates.Parse([]string{g.Command})[0]; len(g.Paths) == 0 && bare.Command == g.Command {
			return g.Command, nil
		}
		if g.Name = strings.Fields(g.Command)[0]; !plainWord.MatchString(g.Name) {
			g.Name = "gate"
		}
	}
	spec := g.Name + "=" + g.Command
	if len(g.Paths) > 0 {
		spec = g.Name + "[" + strings.Join(g.Paths, ",") + "]=" + g.Command
	}
	if !gates.Parse([]string{spec})[0].Same(g) {
		return "", no("gate_name", fmt.Sprintf("%q is not a name for a check: one word, with no quotes, brackets nor =", g.Name), map[string]any{"name": g.Name})
	}
	return spec, nil
}

// saveProjectPart renames a project or sets who its commits are by, as saveProject does, without waiting for the rest of
// the settings.
func (s *Server) saveProjectPart(w http.ResponseWriter, r *http.Request) {
	var in projectChange
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.changeProject(in); err != nil {
		refuseChange(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"name": in.name()})
}

// projectChange renames a project, moving its repositories, digests and conversations, or sets who its commits are by or
// the people whose pull requests kamar reviews, whole.
type projectChange struct {
	Name      string    `json:"name"`
	Rename    string    `json:"rename"`
	Author    *string   `json:"author"`
	ReviewsOf *[]string `json:"reviews_of"`
}

func (in projectChange) name() string {
	if to := strings.TrimSpace(in.Rename); to != "" {
		return to
	}
	return in.Name
}

func (s *Server) changeProject(in projectChange) error {
	name := in.name()
	err := s.Config.Update(func(c *config.Config) error {
		names := c.ProjectNames()
		if !slices.Contains(names, in.Name) {
			return no("project_gone", fmt.Sprintf("kamar has no project named %q", in.Name), map[string]any{"name": in.Name})
		}
		if name != in.Name {
			if slices.Contains(names, name) {
				return no("project_there", fmt.Sprintf("there is a project named %q already: move its repositories one by one", name), map[string]any{"name": name})
			}
			// No repository is in a project of that name: what kamar.yaml says of one is of another that was there before.
			c.DropEmpty(name)
			for i, rp := range c.Repos {
				if rp.InProject() == in.Name {
					c.Repos[i].Project = name
				}
			}
			for i := range c.Projects {
				if c.Projects[i].Name == in.Name {
					c.Projects[i].Name = name
				}
			}
			for i := range c.Digests {
				if c.Digests[i].Project == in.Name {
					c.Digests[i].Project = name
				}
			}
		}
		p := c.ProjectNamed(name)
		if in.Author != nil {
			author := strings.TrimSpace(*in.Author)
			if author != "" && !config.IsAuthor(author) {
				return no("author", fmt.Sprintf("author %q: write it as \"Name <email>\"", author), nil)
			}
			p.Author = author
		}
		if in.ReviewsOf != nil {
			logins, err := config.Reviewed(*in.ReviewsOf)
			if err != nil {
				return no("reviews_of", err.Error(), nil)
			}
			p.ReviewsOf = logins
		}
		c.SetProject(p)
		return nil
	})
	if err == nil && name != in.Name {
		err = s.Store.RenameProject(in.Name, name)
	}
	if err != nil {
		return err
	}
	s.Hub.Publish(Event{Type: "changed"})
	return nil
}

// keyChange is a change of a key of a repository: only what comes changes, its value too. New says there is none with its
// name yet. What it answers never says the value.
type keyChange struct {
	Source string    `json:"source"`
	Name   string    `json:"name"`
	New    bool      `json:"new"`
	Remove bool      `json:"remove"`
	Value  string    `json:"value"`
	Hosts  *[]string `json:"hosts"`
	Header *string   `json:"header"`
}

func (s *Server) saveKeyPart(w http.ResponseWriter, r *http.Request) {
	var in keyChange
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.changeKey(in); err != nil {
		refuseChange(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"name": strings.TrimSpace(in.Name)})
}

func (s *Server) changeKey(in keyChange) error {
	if s.Vault == nil {
		return no("no_vault", "this kamar keeps no secrets", nil)
	}
	name, value := strings.TrimSpace(in.Name), strings.TrimSpace(in.Value)
	at := slices.IndexFunc(s.Config.Get().Repos, func(r config.Repo) bool { return r.Source == in.Source })
	if at < 0 {
		return no("repo_gone", "kamar has no such repository", nil)
	}
	if in.Remove {
		_, _, err := s.SetSecret(in.Source, name, "", true)
		return err
	}
	if !vault.Name.MatchString(name) {
		return no("key_name", fmt.Sprintf("%q is not a name for a secret: capitals, digits and underscores, as an environment variable", name), nil)
	}
	keys, err := s.keysOf(s.Config.Get().Repos[at])
	if err != nil {
		return err
	}
	have := slices.IndexFunc(keys, func(k keyNow) bool { return k.Name == name })
	switch {
	case in.New && have >= 0 && keys[have].Updated != nil:
		return no("key_there", fmt.Sprintf("the repository has a secret %s already", name), map[string]any{"name": name})
	case value == "" && (in.New || in.Hosts == nil && in.Header == nil):
		return no("key_empty", "the secret is empty", nil)
	case value == "" && have < 0:
		return no("key_gone", fmt.Sprintf("the repository has no secret %s", name), map[string]any{"name": name})
	}
	// The hosts go first, so that no run gets a new value as it is meanwhile.
	if in.Hosts != nil || in.Header != nil {
		if err := s.Config.Update(func(c *config.Config) error { return in.sends(c, name) }); err != nil {
			return err
		}
	}
	if value == "" {
		return nil
	}
	return s.Vault.Set(in.Source, name, value)
}

// sends changes where a key goes over what kamar.yaml says then, for its hosts and its header to change apart.
func (in keyChange) sends(c *config.Config, name string) error {
	i := slices.IndexFunc(c.Repos, func(r config.Repo) bool { return r.Source == in.Source })
	if i < 0 {
		return no("repo_gone", "kamar has no such repository", nil)
	}
	uses := slices.Clone(c.Repos[i].Secrets)
	at := slices.IndexFunc(uses, func(u secretproxy.Use) bool { return u.Name == name })
	use := secretproxy.Use{Name: name}
	if at >= 0 {
		use = uses[at]
	}
	if in.Hosts != nil {
		use.Hosts = nonEmpty(*in.Hosts)
	}
	if in.Header != nil {
		use.Header = strings.TrimSpace(*in.Header)
	}
	for _, h := range use.Hosts {
		if _, err := secretproxy.ParseHost(h); err != nil {
			return no("host", err.Error(), map[string]any{"host": h})
		}
	}
	if len(use.Hosts) > 0 {
		if err := use.Check(); err != nil {
			return no("header", err.Error(), map[string]any{"header": use.Header})
		}
	}
	switch {
	case len(use.Hosts) == 0 && at >= 0:
		uses = slices.Delete(uses, at, at+1)
	case len(use.Hosts) == 0:
	case at >= 0:
		uses[at] = use
	default:
		uses = append(uses, use)
	}
	c.Repos[i].Secrets = uses
	return nil
}
