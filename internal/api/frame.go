package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// frameView is all that the app draws around its pages, in one answer.
type frameView struct {
	Projects []frameProject `json:"projects"`
	// Waiting is how many works wait for the user on the board.
	Waiting int `json:"waiting"`
	// Stopped is how many guards kamar stopped because they kept failing, of any project.
	Stopped   int             `json:"stopped,omitempty"`
	Computers []frameComputer `json:"computers"`
	Accounts  []frameAccount  `json:"accounts"`
	Paused    bool            `json:"paused,omitempty"`
	// Alerts are what kamar stopped trying, or cut, but for the guards, which their own page tells.
	Alerts []store.Alert `json:"alerts,omitempty"`
	// Workday is when the day turns, for the app to call today the same day as kamar.
	Workday frameWorkday `json:"workday"`
}

// frameWorkday is the hour a day of work starts at, as workdayOf has it, and the time zone it is of, empty when kamar
// cannot name it.
type frameWorkday struct {
	Starts int    `json:"starts"`
	Zone   string `json:"zone,omitempty"`
}

type frameProject struct {
	Name    string   `json:"name"`
	Repos   []string `json:"repos"`
	Running int      `json:"running"`
	// Logo is the id of the image it is told by, missing for its initial.
	Logo string `json:"logo,omitempty"`
	// Linear says its ideas and issues go in its team of Linear, and not in kamar.
	Linear bool `json:"linear,omitempty"`
}

// frameComputer is kamar's server, with no name, or one of the user's computers. Slots is 0 when kamar does not know, and
// Running is how many are taken; Paused says the user paused it, and NoRoom that its disk has no room for new work.
type frameComputer struct {
	Name    string `json:"name"`
	Online  bool   `json:"online"`
	Paused  bool   `json:"paused,omitempty"`
	NoRoom  bool   `json:"no_room,omitempty"`
	Slots   int    `json:"slots"`
	Running int    `json:"running"`
}

// frameAccount is a Claude account by its name, the shortest part of its email that tells it from the others, with what
// spends it: Tasks, kamar's, and Chats, the sessions the user opens from the Claude app. Usage is missing until kamar reads it.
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
	v := frameView{Projects: []frameProject{}, Computers: []frameComputer{}, Accounts: []frameAccount{}, Workday: frameWorkday{Starts: workdayHour, Zone: zoneName(s.zone())}}
	running, err := s.Store.Running()
	if err != nil {
		return v, err
	}
	if s.Config != nil {
		at, c := map[string]int{}, s.Config.Get()
		for _, rp := range c.Repos {
			name := rp.InProject()
			i, ok := at[name]
			if !ok {
				i = len(v.Projects)
				at[name] = i
				v.Projects = append(v.Projects, frameProject{Name: name, Repos: []string{}, Logo: s.logoOf(c, name)})
			}
			p := &v.Projects[i]
			p.Repos = append(p.Repos, s.repoName(ctx, rp.Source))
			p.Linear = p.Linear || rp.LinearTeam() != ""
			for _, t := range running {
				if t.Source == rp.Source {
					p.Running++
				}
			}
		}
	}
	waits, open, err := s.boardWaits(ctx)
	if err != nil {
		return v, err
	}
	goIn, err := s.goInAlone(ctx)
	if err != nil {
		return v, err
	}
	v.Waiting = len(waits)
	for _, work := range waits {
		// One that goes in on its own waits for nobody, unless something else of its work does.
		if len(work) == 1 && work[0].kind == waitPull && goIn[open[work[0].at].Pull] {
			v.Waiting--
		}
	}
	machines, err := s.Store.Machines()
	if err != nil {
		return v, err
	}
	now := s.now()
	// What takes a slot is what the queue counts: a computer's checks too, and not only its tasks.
	places, err := s.Store.Places(now)
	if err != nil {
		return v, err
	}
	taken := func(name string) (n int) {
		key := store.MachineKey(name)
		if i := slices.IndexFunc(places, func(p store.Place) bool { return p.Name == key }); i >= 0 {
			return places[i].Running
		}
		for _, t := range running {
			if t.Machine == name {
				n++
			}
		}
		return n
	}
	rooms, err := s.Store.NoRooms()
	if err != nil {
		return v, err
	}
	noRoom := func(name string) bool { _, none := rooms[store.MachineKey(name)]; return none }
	v.Computers = append(v.Computers, frameComputer{Online: true, NoRoom: noRoom(""), Slots: s.Slots, Running: taken("")})
	for _, m := range machines {
		if n := taken(m.Name); m.Worker() || n > 0 {
			_, paused, err := s.Store.MachinePaused(m.Name, now)
			if err != nil {
				return v, err
			}
			v.Computers = append(v.Computers, frameComputer{Name: m.Name, Online: m.Online(now), Paused: paused, NoRoom: noRoom(m.Name), Slots: m.Slots, Running: n})
		}
	}
	if v.Accounts, err = s.frameAccounts(machines, now); err != nil {
		return v, err
	}
	if v.Stopped, err = s.stoppedGuards(); err != nil {
		return v, err
	}
	alerts, err := s.Store.Alerts()
	if err != nil {
		return v, err
	}
	v.Alerts = slices.DeleteFunc(alerts, func(a store.Alert) bool { return a.Kind == store.AlertGuard })
	v.Paused, _, err = s.Store.Paused()
	return v, err
}

func (s *Server) repoName(ctx context.Context, source string) string {
	if s.Tools == nil {
		return source
	}
	return s.Tools.RepoOf(ctx, source)
}

// boardWaits is what waits for the user on the board: what waitingCount counts, but for the tasks that did not work
// out, which the board shows without asking for anything; and by work, each once. open are the pull
// requests it speaks of.
func (s *Server) boardWaits(ctx context.Context) (waits [][]wait, open []pullRead, err error) {
	if s.Config == nil || s.Tools == nil {
		return nil, nil, nil
	}
	in, err := s.inboxNow(ctx, s.now())
	if err != nil {
		return nil, nil, err
	}
	left := slices.DeleteFunc(in.waits(), func(w wait) bool { return w.kind == waitTask })
	return in.byWork(left), in.Open, nil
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
