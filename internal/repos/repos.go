// Package repos adds kamar's repositories and changes their settings, with the same checks for Settings in kamar's
// app and for the tools a Claude Code session reaches kamar with.
package repos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// Shown writes a path in the home folder from ~/.
func Shown(path string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
			return "~/" + filepath.ToSlash(rest)
		}
	}
	return path
}

// Source reads a repository the user typed or picked: a GitHub URL, or a checkout on this machine.
func Source(in string) (string, error) {
	in = strings.TrimSpace(in)
	if in == "" {
		return "", errors.New("say which repository: a folder on this machine or a GitHub URL")
	}
	if gr, ok := github.ParseRemote(in); ok {
		return gr.CloneURL(), nil
	}
	if strings.Contains(in, "://") || strings.HasPrefix(in, "git@") {
		return "", fmt.Errorf("%s is not a GitHub repository: add the folder of its checkout instead", in)
	}
	if rest, ok := strings.CutPrefix(in, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		in = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(in) {
		return "", fmt.Errorf("%s: write the folder's full path, or start it with ~/", in)
	}
	in = filepath.Clean(in)
	if !repo.IsCheckout(in) {
		return "", fmt.Errorf("%s is not a git checkout", Shown(in))
	}
	return in, nil
}

// ProjectFor is the project a new repository goes to: for one on GitHub, its own when it is the user's and its
// owner's otherwise, as an organization's; for a checkout, the folder it is in under the home folder. A project of
// that name with other capitals keeps its own.
func ProjectFor(c *config.Config, src, login string) string {
	name := defaultProject(src)
	if gr, ok := github.ParseRemote(src); ok && login != "" && !strings.EqualFold(gr.Owner, login) {
		name = gr.Owner
	}
	for _, rp := range c.Repos {
		if p := rp.InProject(); strings.EqualFold(p, name) {
			return p
		}
	}
	return name
}

// defaultProject names the project of a new repository after the folder it lives in under the home folder, such as
// Acme for ~/Acme/api, or after the repository itself, such as kamar for ~/kamar.
func defaultProject(src string) string {
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(src) {
		if rel, err := filepath.Rel(home, src); err == nil && !strings.HasPrefix(rel, "..") {
			if parts := strings.Split(filepath.ToSlash(rel), "/"); len(parts) > 1 {
				return parts[0]
			}
		}
	}
	return repo.Name(src)
}

// Add adds the sources, read with Source, that kamar does not have yet, each to the project ProjectFor gives it with
// login, the user's on GitHub, and, for a folder, with the repository on GitHub its origin is of, and says which it
// added.
func Add(live *config.Live, sources []string, login string) ([]config.Repo, error) {
	var added []config.Repo
	err := live.Update(func(c *config.Config) error {
		added = nil
		for _, src := range sources {
			if !slices.ContainsFunc(c.Repos, func(rp config.Repo) bool { return rp.Source == src }) {
				rp := config.Repo{Source: src, Project: ProjectFor(c, src, login), GitHub: gitHubOfFolder(src)}
				c.Repos = append(c.Repos, rp)
				added = append(added, rp)
			}
		}
		return nil
	})
	return added, err
}

// gitHubOfFolder is the repository on GitHub, as owner/name, that the folder source is of by its origin, or nothing
// for a source that is no folder or a folder with no origin on GitHub.
func gitHubOfFolder(source string) string {
	if _, ok := github.ParseRemote(source); ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if r, err := github.Upstream(ctx, source); err == nil {
		return r.String()
	}
	return ""
}

// NoteGitHub notes, for each of kamar's repositories that is a folder and has none noted, the repository on GitHub its
// origin is of, as Add does for those it adds, and says which it noted.
func NoteGitHub(live *config.Live) ([]string, error) {
	found := map[string]string{}
	for _, rp := range live.Get().Repos {
		if rp.GitHub == "" {
			if gh := gitHubOfFolder(rp.Source); gh != "" {
				found[rp.Source] = gh
			}
		}
	}
	if len(found) == 0 {
		return nil, nil
	}
	var noted []string
	err := live.Update(func(c *config.Config) error {
		noted = nil
		for i, rp := range c.Repos {
			if gh := found[rp.Source]; gh != "" && rp.GitHub == "" {
				c.Repos[i].GitHub = gh
				noted = append(noted, rp.Source)
			}
		}
		return nil
	})
	return noted, err
}

// Reach checks that token reaches a repository on GitHub and may push to it, as kamar's tasks need to, saying what
// to give kamar when it does not. api is where GitHub's API is, when not where
// kamar.yaml says.
func Reach(ctx context.Context, r github.Repo, token, api string) error {
	if token == "" {
		return fmt.Errorf("kamar is not connected to GitHub, so it cannot reach %s: connect GitHub in Settings of kamar's app first", r)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := (github.Client{Token: token, API: api}).CheckAccess(ctx, r); err != nil {
		return fmt.Errorf("kamar's GitHub access does not let it work on %s (%v): give kamar's token or GitHub app access to it, "+
			"in Settings of kamar's app, and add it again", r, err)
	}
	return nil
}

// Index is where one of kamar's repositories, by its source, is in c.Repos.
func Index(c *config.Config, source string) (int, error) {
	i := slices.IndexFunc(c.Repos, func(rp config.Repo) bool { return rp.Source == source })
	if i < 0 {
		return -1, fmt.Errorf("%s is not one of kamar's repositories", Shown(source))
	}
	return i, nil
}

// Edit is a change of a repository's gates, setup, base branch or project: what it carries replaces what kamar.yaml
// has, and what it leaves out, nil, stays.
type Edit struct {
	Source  string
	Gates   *[]string
	Setup   *string
	Base    *string
	Project *string
	// Public, when set, marks the repository public for what kamar writes on GitHub, or unmarks it.
	Public *bool
	// ReviewsOf, when set, are the people whose pull requests kamar reviews, in every repository of its project.
	ReviewsOf *[]string
}

// Apply makes the change in c, for Config.Update. An empty project keeps the one the repository is in.
func (e Edit) Apply(c *config.Config) error {
	i, err := Index(c, e.Source)
	if err != nil {
		return err
	}
	rp := &c.Repos[i]
	if e.Project != nil {
		if p := strings.TrimSpace(*e.Project); p != "" {
			was := rp.InProject()
			rp.Project = p
			c.DropEmpty(was)
		}
	}
	if e.Base != nil {
		rp.Base = strings.TrimSpace(*e.Base)
	}
	if e.Gates != nil {
		rp.Gates = Gates(*e.Gates)
	}
	if e.Setup != nil {
		rp.Setup = strings.TrimSpace(*e.Setup)
	}
	if e.Public != nil {
		rp.Public = *e.Public
	}
	if e.ReviewsOf != nil {
		people, err := config.Reviewed(*e.ReviewsOf)
		if err != nil {
			return err
		}
		p := c.ProjectNamed(rp.InProject())
		p.Name, p.ReviewsOf = rp.InProject(), people
		c.SetProject(p)
	}
	return nil
}

// Gates are the gates given, trimmed, without the empty ones; nil when none is left.
func Gates(in []string) []string {
	var out []string
	for _, g := range in {
		if g = strings.TrimSpace(g); g != "" {
			out = append(out, g)
		}
	}
	return out
}

// Suggestion is what an agent proposed for a repository's setup and gates, and where it stands.
type Suggestion struct {
	State  string              `json:"state"` // detecting, ready, failed, dismissed or applied
	Setup  string              `json:"setup,omitempty"`
	Gates  []factory.SetupGate `json:"gates,omitempty"`
	Verify string              `json:"verify,omitempty"`
	Notes  string              `json:"notes,omitempty"`
	Error  string              `json:"error,omitempty"`
	// Blocked says it failed because Claude Code is not installed or not signed in, which Error says how to fix:
	// it waits for the user, who fixes it and asks again.
	Blocked bool      `json:"blocked,omitempty"`
	At      time.Time `json:"at"`
}

// Waits says it waits for the user in the inbox: ready to decide, or stopped by what only they can fix.
func (sg Suggestion) Waits() bool {
	return sg.State == "ready" || sg.State == "failed" && sg.Blocked
}

// Pending says the user has still to hear of it: it is being read, ready to decide, or it failed.
func (sg Suggestion) Pending() bool {
	return sg.State == "ready" || sg.State == "detecting" || sg.State == "failed"
}

func suggestKey(source string) string { return "suggest:" + source }

// SuggestionOf is the proposal kept for a repository, by its source.
func SuggestionOf(st *store.Store, source string) (Suggestion, bool) {
	raw, _, err := st.Flag(suggestKey(source))
	var sg Suggestion
	if err != nil || raw == "" || json.Unmarshal([]byte(raw), &sg) != nil {
		return sg, false
	}
	return sg, true
}

// SetSuggestion keeps the proposal for a repository.
func SetSuggestion(st *store.Store, source string, sg Suggestion) error {
	raw, err := json.Marshal(sg)
	if err != nil {
		return err
	}
	return st.SetFlag(suggestKey(source), string(raw))
}

// ErrNoSuggestion is the error of deciding a proposal that is not ready for the user.
var ErrNoSuggestion = errors.New("there is no proposal for that repository")

// Decision is how the user decided a proposal: Action is accept or dismiss; on accepting, Setup, Gates and Verify,
// when they come, are the user's changes to what the agent proposed.
type Decision struct {
	Source string
	Action string
	Setup  *string
	Gates  []string
	Verify *string
}

// Decide applies what the agent proposed, as the user left it, or dismisses it, and says how the proposal stands.
func Decide(live *config.Live, st *store.Store, d Decision) (Suggestion, error) {
	sg, ok := SuggestionOf(st, d.Source)
	// One Claude Code could not read waits for the user too, who may dismiss it.
	if !ok || !(sg.State == "ready" || sg.Blocked && sg.State == "failed" && d.Action == "dismiss") {
		return sg, ErrNoSuggestion
	}
	switch d.Action {
	case "dismiss":
		sg.State = "dismissed"
	case "accept":
		setup, verify := sg.Setup, sg.Verify
		if d.Setup != nil {
			setup = strings.TrimSpace(*d.Setup)
		}
		if d.Verify != nil {
			verify = strings.TrimSpace(*d.Verify)
		}
		gates := d.Gates
		if gates == nil {
			for _, g := range sg.Gates {
				gates = append(gates, g.Spec())
			}
		}
		if err := live.Update(func(c *config.Config) error {
			i := slices.IndexFunc(c.Repos, func(rp config.Repo) bool { return rp.Source == d.Source })
			if i < 0 {
				return errors.New("kamar no longer follows that repository")
			}
			c.Repos[i].Setup, c.Repos[i].Verify = setup, verify
			c.Repos[i].Gates = Gates(gates)
			return nil
		}); err != nil {
			return sg, err
		}
		sg.State = "applied"
	default:
		return sg, errors.New("accept or dismiss")
	}
	return sg, SetSuggestion(st, d.Source, sg)
}
