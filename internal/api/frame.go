package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// frameView is all that the app draws around its pages, in one answer.
type frameView struct {
	Projects []frameProject `json:"projects"`
	// Waiting is how many things wait for the user on the board, and Pulls how many of them are pull requests.
	Waiting   int             `json:"waiting"`
	Pulls     int             `json:"pulls"`
	Computers []frameComputer `json:"computers"`
	Accounts  []frameAccount  `json:"accounts"`
	Paused    bool            `json:"paused,omitempty"`
}

type frameProject struct {
	Name    string   `json:"name"`
	Repos   []string `json:"repos"`
	Running int      `json:"running"`
}

// frameComputer is kamar's server, with no name, or one of the user's computers. Slots is 0 when kamar does not know.
type frameComputer struct {
	Name    string `json:"name"`
	Online  bool   `json:"online"`
	Slots   int    `json:"slots"`
	Running int    `json:"running"`
}

// frameAccount is a Claude account by its name, the shortest part of its email that tells it from the others, with what
// spends it: Tasks, kamar's, and Chats, its conversations. Usage is missing until kamar reads it.
type frameAccount struct {
	Name  string       `json:"name"`
	Email string       `json:"email,omitempty"`
	Tasks bool         `json:"tasks,omitempty"`
	Chats bool         `json:"chats,omitempty"`
	Usage *accountPlan `json:"usage,omitempty"`
}

func (s *Server) frame(w http.ResponseWriter, r *http.Request) {
	v, err := s.frameOf(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, v)
}

func (s *Server) frameOf(ctx context.Context) (frameView, error) {
	v := frameView{Projects: []frameProject{}, Computers: []frameComputer{}, Accounts: []frameAccount{}}
	running, err := s.Store.Running()
	if err != nil {
		return v, err
	}
	if s.Config != nil {
		at := map[string]int{}
		for _, rp := range s.Config.Get().Repos {
			name := rp.InProject()
			i, ok := at[name]
			if !ok {
				i = len(v.Projects)
				at[name] = i
				v.Projects = append(v.Projects, frameProject{Name: name, Repos: []string{}})
			}
			p := &v.Projects[i]
			p.Repos = append(p.Repos, s.repoName(ctx, rp.Source))
			for _, t := range running {
				if t.Source == rp.Source {
					p.Running++
				}
			}
		}
	}
	keys, err := s.boardKeys(ctx)
	if err != nil {
		return v, err
	}
	v.Waiting = len(keys)
	for _, k := range keys {
		if strings.HasPrefix(k, "pull:") {
			v.Pulls++
		}
	}
	machines, err := s.Store.Machines()
	if err != nil {
		return v, err
	}
	on := func(name string) (n int) {
		for _, t := range running {
			if t.Machine == name {
				n++
			}
		}
		return n
	}
	v.Computers = append(v.Computers, frameComputer{Online: true, Slots: s.Slots, Running: on("")})
	now := s.now()
	for _, m := range machines {
		if n := on(m.Name); m.Worker() || n > 0 {
			v.Computers = append(v.Computers, frameComputer{Name: m.Name, Online: m.Online(now), Slots: m.Slots, Running: n})
		}
	}
	if v.Accounts, err = s.frameAccounts(machines, now); err != nil {
		return v, err
	}
	v.Paused, _, err = s.Store.Paused()
	return v, err
}

func (s *Server) repoName(ctx context.Context, source string) string {
	if s.Tools == nil {
		return source
	}
	return s.Tools.RepoOf(ctx, source)
}

// boardKeys are the keys of what waits for the user on the board: what inboxReads counts, but for the conversations and
// the tasks that did not work out, which the board shows without asking for anything, and less what the user took off.
// It reads the store and not the status tool, which also gathers what the frame does not draw.
func (s *Server) boardKeys(ctx context.Context) ([]string, error) {
	if s.Config == nil || s.Tools == nil {
		return nil, nil
	}
	var in inboxReads
	line := func(t store.Task) taskRead {
		l := taskRead{ID: t.ID, Repo: s.repoName(ctx, t.Source), State: string(t.State)}
		var asks struct {
			Question string `json:"question"`
			Secret   string `json:"secret"`
		}
		if json.Unmarshal(t.Outline, &asks) == nil {
			l.Question, l.Secret = asks.Question, asks.Secret
		}
		return l
	}
	waiting, err := s.Store.WaitingForUser()
	if err != nil {
		return nil, err
	}
	for _, t := range waiting {
		in.Status.Waiting = append(in.Status.Waiting, line(t))
	}
	asking, err := s.Store.Asking()
	if err != nil {
		return nil, err
	}
	for _, t := range asking {
		in.Status.Asking = append(in.Status.Asking, line(t))
	}
	c := s.Config.Get()
	for _, rp := range c.Repos {
		in.Status.Repos = append(in.Status.Repos, repoRead{Repo: s.repoName(ctx, rp.Source)})
	}
	proposals, err := s.Store.Proposals("", true, 100000)
	if err != nil {
		return nil, err
	}
	for _, p := range proposals {
		if !strange.WaitsForUser(c, p) {
			continue
		}
		read := proposalRead{ID: p.ID}
		for _, it := range p.Items {
			read.Items = append(read.Items, itemRead{Kind: it.Kind})
		}
		in.Status.Proposals = append(in.Status.Proposals, read)
	}
	pulls, err := s.Store.PullsToDecide()
	if err != nil {
		return nil, err
	}
	for _, p := range pulls {
		if !p.Pull.Open() {
			continue
		}
		read := pullRead{Pull: fmt.Sprintf("%s#%d", p.Repo, p.Pull.Number), State: mcp.PullState(p.Pull)}
		for _, f := range p.Files {
			read.Additions += f.Additions
			read.Deletions += f.Deletions
		}
		in.Open = append(in.Open, read)
	}
	in.Suggestions = s.setupsRead(ctx)
	if in.Decisions, err = s.decisionsOf(ctx, pulls); err != nil {
		return nil, err
	}
	marks, err := s.Store.Marks()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(in.keys(), func(k string) bool { return slices.Contains(marks.Gone, k) }), nil
}

// frameAccounts are the Claude accounts the computers are signed in to, each once, those of the tasks first. Before any
// computer told of its accounts, it is the one plan kamar has the usage of.
func (s *Server) frameAccounts(machines []store.Machine, now time.Time) ([]frameAccount, error) {
	out := []frameAccount{}
	for _, name := range append([]string{""}, machineNames(machines)...) {
		a := s.accountsOf(name, "")
		if a == nil {
			continue
		}
		chats := a.Chats
		if chats == "" {
			chats = a.InUse
		}
		for _, k := range a.Known {
			if !k.SignedIn || k.Email == "" {
				continue
			}
			i := slices.IndexFunc(out, func(o frameAccount) bool { return strings.EqualFold(o.Email, k.Email) })
			if i < 0 {
				i = len(out)
				out = append(out, frameAccount{Email: k.Email, Usage: k.Usage})
			}
			out[i].Tasks = out[i].Tasks || k.Folder == a.InUse
			out[i].Chats = out[i].Chats || k.Folder == chats
		}
	}
	if len(out) == 0 {
		u, read, err := s.Store.Usage()
		if err != nil {
			return out, err
		}
		if u.Status == "" {
			return out, nil
		}
		email, err := s.Store.UsageAccount()
		if err != nil {
			return out, err
		}
		out = append(out, frameAccount{Email: email, Tasks: true, Usage: s.planOf(u, read, now)})
	}
	slices.SortStableFunc(out, func(a, b frameAccount) int {
		rank := func(f frameAccount) int {
			switch {
			case f.Tasks:
				return 0
			case f.Chats:
				return 1
			}
			return 2
		}
		return rank(a) - rank(b)
	})
	nameAccounts(out)
	return out, nil
}

func machineNames(ms []store.Machine) []string {
	var names []string
	for _, m := range ms {
		names = append(names, m.Name)
	}
	return names
}

// nameAccounts names each account by what goes before the @ of its email, or by its domain when others share that, and
// by the whole email when they share both.
func nameAccounts(as []frameAccount) {
	user := func(a frameAccount) string { u, _, _ := strings.Cut(a.Email, "@"); return u }
	domain := func(a frameAccount) string {
		_, d, _ := strings.Cut(a.Email, "@")
		d, _, _ = strings.Cut(d, ".")
		return d
	}
	alone := func(i int, name func(frameAccount) string) bool {
		for j, o := range as {
			if j != i && strings.EqualFold(name(o), name(as[i])) {
				return false
			}
		}
		return true
	}
	for i := range as {
		switch {
		case alone(i, user):
			as[i].Name = user(as[i])
		case alone(i, domain):
			as[i].Name = domain(as[i])
		default:
			as[i].Name = as[i].Email
		}
	}
}
