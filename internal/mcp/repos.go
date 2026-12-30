package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repos"
)

const gatesArg = "Its gates, each as NAME= COMMAND, or NAME[glob,glob]= COMMAND to run it only when the change touches those " +
	"paths, as list_repos shows them. They replace all its gates: list the ones it keeps too; an empty list leaves it none."

func init() {
	tools = append(tools,
		tool{
			Name:  "list_repos",
			Title: "List kamar's repositories",
			Description: "kamar's repositories and their settings: each with its source as kamar.yaml has it, its project, the branch " +
				"its tasks start from (empty for its default one), its setup, the command that readies a new worktree, and " +
				"its gates, the checks each change must pass, with the paths each runs for (none for every change); the people " +
				"of its project whose pull requests kamar reviews, reviews_of; and the " +
				"setup and gates kamar's agent proposed when it was added, while the user has not decided them.",
			InputSchema: object(nil, map[string]any{
				"repo": str("Only this one. " + repoArg),
			}),
			Annotations: readOnly,
			run:         listRepos,
		},
		tool{
			Name:  "add_repo",
			Title: "Add a repository to kamar",
			Description: "Add a repository to kamar, as Settings › Projects in its app does and with the same checks: a GitHub " +
				"repository, as owner/name or its URL, which kamar's GitHub access must reach, or the folder of a git checkout " +
				"on the computer kamar's server runs on. It goes to a project of its owner's or folder's, and an agent then " +
				"reads it and proposes its setup and gates, which list_repos shows and edit_repo accepts; when the answer says proposing is false, none comes yet. Before calling it, " +
				"show the user the repository you will add and add it only once they agree; never on your own. Removing a " +
				"repository stays in kamar's app; its secrets go in kamar's app or with `kamar secrets set` in a terminal, never in the conversation.",
			InputSchema: object([]string{"repo"}, map[string]any{
				"repo": str("The repository: owner/name or a GitHub URL, such as https://github.com/acme/api, or the full path of a " +
					"checkout's folder on kamar's server, or one starting with ~/."),
			}),
			Annotations: writes,
			run:         addRepo,
		},
		tool{
			Name:  "edit_repo",
			Title: "Change a repository's settings",
			Description: "Change a repository's gates, setup, base branch, project, whether it is marked public or whose pull requests kamar reviews, as Settings › Projects in kamar's app does " +
				"and with the same checks, or accept or dismiss the setup and gates kamar's agent proposed for it. Only what " +
				"you pass changes: the rest of its settings stay as they are. Before calling it, show the user the repository, " +
				"each setting as it is now and as it will be, and change it only once they agree; never on your own. It " +
				"answers with the repository's settings before and after. Its automerge and removing it stay in kamar's app; its " +
				"secrets go in kamar's app or with `kamar secrets set` in a terminal, never in the conversation.",
			InputSchema: object([]string{"repo"}, map[string]any{
				"repo":    str(repoArg + " It must be one of kamar's repositories."),
				"gates":   list(gatesArg),
				"setup":   str("The command that readies a new worktree of it, such as installing its dependencies; empty for none."),
				"base":    str("The branch its tasks start from and their pull requests go to; empty for its default branch."),
				"project": str("The project it belongs to, one of those list_repos shows or a new one."),
				"public": boolean("true marks it public: kamar writes on GitHub in it for anyone to read, " +
					"whatever GitHub says, as it does on a public repository: its tasks' branches named change/..., a neutral " +
					"description in English with nothing of the task nor a link to kamar, and commits without the task. Mark it " +
					"before opening a private repository. false goes back to GitHub saying whether it is public."),
				"reviews_of": list("The GitHub logins of the people whose open pull requests kamar reviews by itself, in every " +
					"repository of its project; the whole list, empty for nobody. Reviewing one runs its code on the user's " +
					"computers, without secrets, so choose only people the user trusts to; a bot cannot be one."),
				"proposal": enum("accept applies the setup and gates kamar's agent proposed, as list_repos shows them; dismiss "+
					"drops them. What else you pass changes on top of an accepted proposal.", "accept", "dismiss"),
			}),
			Annotations: idempotent,
			run:         editRepo,
		},
	)
}

type repoGate struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Paths   []string `json:"paths,omitempty"`
	// Spec is the gate as edit_repo takes it.
	Spec string `json:"spec"`
}

type repoProposal struct {
	State  string              `json:"state"`
	Setup  string              `json:"setup,omitempty"`
	Gates  []factory.SetupGate `json:"gates,omitempty"`
	Verify string              `json:"verify,omitempty"`
	Notes  string              `json:"notes,omitempty"`
	Error  string              `json:"error,omitempty"`
	// Blocked says Claude Code could not read the repository, not installed or not signed in, as Error says with how to
	// fix it; the proposal waits for the user on the board.
	Blocked bool `json:"blocked,omitempty"`
}

type repoSettings struct {
	Repo    string     `json:"repo"`
	Source  string     `json:"source"`
	Project string     `json:"project"`
	Base    string     `json:"base"`
	Setup   string     `json:"setup"`
	Gates   []repoGate `json:"gates"`
	// Public says kamar.yaml marks it public, so that kamar writes on GitHub in it for anyone to read.
	Public bool `json:"public"`
	// ReviewsOf are the people whose pull requests kamar reviews in every repository of its project.
	ReviewsOf []string `json:"reviews_of"`
	// Proposal is what kamar's agent proposed for its setup and gates, while it is not decided.
	Proposal *repoProposal `json:"proposal,omitempty"`
}

func (s *Server) settingsOf(ctx context.Context, rp config.Repo) repoSettings {
	v := repoSettings{Repo: s.repoOf(ctx, rp.Source), Source: rp.Source, Project: rp.InProject(), Base: rp.Base, Setup: rp.Setup, Gates: []repoGate{},
		Public: rp.Public, ReviewsOf: append([]string{}, s.Config.Get().ProjectNamed(rp.InProject()).ReviewsOf...)}
	for i, g := range gates.Parse(rp.Gates) {
		v.Gates = append(v.Gates, repoGate{Name: g.Name, Command: strings.TrimSpace(g.Command), Paths: g.Paths, Spec: rp.Gates[i]})
	}
	if sg, ok := repos.SuggestionOf(s.Store, rp.Source); ok && sg.Pending() {
		v.Proposal = &repoProposal{State: sg.State, Setup: sg.Setup, Gates: sg.Gates, Verify: sg.Verify, Notes: sg.Notes, Error: sg.Error, Blocked: sg.Blocked}
	}
	return v
}

func listRepos(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo string `json:"repo"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	list := s.repos()
	if a.Repo != "" {
		rp, err := s.configured(ctx, a.Repo)
		if err != nil {
			return nil, err
		}
		list = []config.Repo{rp}
	}
	out := []repoSettings{}
	for _, rp := range list {
		out = append(out, s.settingsOf(ctx, rp))
	}
	return map[string]any{"repos": out}, nil
}

// ownerName is a repository on GitHub as owner/name alone, which add_repo takes for its URL.
var ownerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

func addRepo(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo string `json:"repo"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	in := a.Repo
	if ownerName.MatchString(in) {
		in = config.GitHubNow().Web + "/" + in
	}
	src, err := repos.Source(in)
	if err != nil {
		return nil, err
	}
	for _, rp := range s.Config.Get().Repos {
		if rp.Source == src {
			return nil, fmt.Errorf("%s is one of kamar's repositories already: list_repos shows it", s.repoOf(ctx, src))
		}
	}
	login := ""
	if gr, ok := github.ParseRemote(src); ok && s.Reach != nil {
		if login, err = s.Reach(ctx, gr); err != nil {
			return nil, err
		}
	}
	added, err := repos.Add(s.Config, []string{src}, login)
	if err != nil {
		return nil, err
	}
	if len(added) == 0 {
		return nil, fmt.Errorf("%s is one of kamar's repositories already: list_repos shows it", s.repoOf(ctx, src))
	}
	rp := added[0]
	if s.Detect == nil {
		return map[string]any{"added": s.settingsOf(ctx, rp), "proposing": false,
			"note": "This kamar mcp serves this computer's kamar by itself and runs no agent to propose the repository's setup and " +
				"gates: kamar serve proposes them once it next starts. Set them now with edit_repo if the user wants."}, nil
	}
	s.Detect(rp)
	return map[string]any{"added": s.settingsOf(ctx, rp), "proposing": true}, nil
}

func editRepo(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo     string    `json:"repo"`
		Gates    *[]string `json:"gates"`
		Setup    *string   `json:"setup"`
		Base     *string   `json:"base"`
		Project  *string   `json:"project"`
		Public   *bool     `json:"public"`
		Reviews  *[]string `json:"reviews_of"`
		Proposal string    `json:"proposal"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	rp, err := s.configured(ctx, a.Repo)
	if err != nil {
		return nil, err
	}
	edit := repos.Edit{Source: rp.Source, Gates: a.Gates, Setup: a.Setup, Base: a.Base, Project: a.Project, Public: a.Public, ReviewsOf: a.Reviews}
	if a.Proposal == "" && edit == (repos.Edit{Source: rp.Source}) {
		return nil, errors.New("say what to change: gates, setup, base, project, public, reviews_of or proposal")
	}
	before := s.settingsOf(ctx, rp)
	if a.Proposal != "" {
		if _, err := repos.Decide(s.Config, s.Store, repos.Decision{Source: rp.Source, Action: a.Proposal}); err != nil {
			return nil, err
		}
	}
	if err := s.Config.Update(edit.Apply); err != nil {
		return nil, err
	}
	c := s.Config.Get()
	i, err := repos.Index(&c, rp.Source)
	if err != nil {
		return nil, err
	}
	return map[string]any{"before": before, "after": s.settingsOf(ctx, c.Repos[i])}, nil
}
