package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// takesTasks is what a computer's kamar worker says it takes when it can move its tasks to another of its Claude
// accounts, and sign in to another, as kamar's Settings say.
const takesTasks = "tasks"

// accountsView are the Claude accounts of a computer, or of kamar's server: Tasks is what Settings name for its tasks,
// a folder or account.MostRoom, none when they leave them to the computer, and Chats the folder they name for the
// Remote Control of a computer, empty while it goes with the account of the tasks; Next the folder its tasks go to from
// their next step, and InUse the one they run with now, as the computer said at Told. Takes says kamar there can be told to
// move them, Login is how signing in to another account goes there, and SignedInAt when the last one ended well.
type accountsView struct {
	Tasks      *string        `json:"tasks,omitempty"`
	Chats      string         `json:"chats,omitempty"`
	Next       string         `json:"next,omitempty"`
	InUse      string         `json:"in_use,omitempty"`
	Known      []knownView    `json:"known"`
	Problem    string         `json:"problem,omitempty"`
	Takes      bool           `json:"takes"`
	Login      *account.Login `json:"login,omitempty"`
	SignedInAt *time.Time     `json:"signed_in_at,omitempty"`
	Told       *time.Time     `json:"told,omitempty"`
}

// knownView is one account a computer knows, with its plan's usage by kamar's latest reading of it, wherever it read it.
type knownView struct {
	Folder   string       `json:"folder"`
	SignedIn bool         `json:"signed_in"`
	Email    string       `json:"email,omitempty"`
	Plan     string       `json:"plan,omitempty"`
	Problem  string       `json:"problem,omitempty"`
	Usage    *accountPlan `json:"usage,omitempty"`
}

// accountPlan is where the plan of an account stands, as the apps show the plan of the tasks.
type accountPlan struct {
	FiveHour            int        `json:"five_hour_used_percent"`
	FiveHourResets      *time.Time `json:"five_hour_resets,omitempty"`
	Week                int        `json:"week_used_percent"`
	WeekResets          *time.Time `json:"week_resets,omitempty"`
	AsOf                *time.Time `json:"as_of"`
	FiveHourStartedOver bool       `json:"five_hour_started_over,omitempty"`
	WeekStartedOver     bool       `json:"week_started_over,omitempty"`
	Stale               bool       `json:"stale,omitempty"`
	FiveHourPause       int        `json:"five_hour_pause_percent,omitempty"`
	WeekPause           int        `json:"week_pause_percent,omitempty"`
	HeldUntil           *time.Time `json:"held_until,omitempty"`
	HeldWhy             string     `json:"held_why,omitempty"`
}

func (s *Server) planOf(u agent.Usage, read, now time.Time) *accountPlan {
	when := func(t time.Time) *time.Time {
		if t.IsZero() {
			return nil
		}
		return &t
	}
	p := s.limits()
	v := &accountPlan{FiveHour: percentOf(u.FiveHour.Utilization), FiveHourResets: when(u.FiveHour.ResetsAt), Week: percentOf(u.SevenDay.Utilization),
		WeekResets: when(u.SevenDay.ResetsAt), AsOf: when(read), Stale: now.Sub(read) > time.Hour, FiveHourPause: percentOf(p.FiveHour), WeekPause: percentOf(p.SevenDay)}
	if !u.FiveHour.ResetsAt.IsZero() && !now.Before(u.FiveHour.ResetsAt) {
		v.FiveHour, v.FiveHourResets, v.FiveHourStartedOver = 0, nil, true
	}
	if !u.SevenDay.ResetsAt.IsZero() && !now.Before(u.SevenDay.ResetsAt) {
		v.Week, v.WeekResets, v.WeekStartedOver = 0, nil, true
	}
	if until, why := p.Wait(u, now); !until.IsZero() {
		v.HeldUntil, v.HeldWhy = when(until), why
	}
	return v
}

func percentOf(share float64) int { return int(share*100 + 0.5) }

// limits is the share of each window of the plan at which kamar starts no new task.
func (s *Server) limits() plan.Limits {
	if s.Tools != nil {
		return s.Tools.Limits()
	}
	return plan.Limits{}
}

// accountsOf is the view of the accounts of the computer called machine, kamar's server when empty.
func (s *Server) accountsOf(machine, device string) *accountsView {
	a, err := s.Store.MachineAccountsOf(machine)
	if err != nil {
		return nil
	}
	now := s.now()
	v := &accountsView{Tasks: s.namedTasks(machine, a), InUse: a.Accounts.Tasks, Known: []knownView{}, Problem: a.Accounts.Problem}
	if !a.Told.IsZero() {
		v.Told = &a.Told
	}
	if c, err := s.Store.ChatAccountOf(machine); machine != "" && err == nil {
		v.Chats = c.State.Folder
		if c.Folder != nil {
			v.Chats = *c.Folder
		}
	}
	if next := s.tasksFolderFor(machine); next != nil {
		v.Next = *next
	}
	v.Takes = s.movesTasks(machine, device, a)
	for _, k := range a.Accounts.Known {
		kv := knownView{Folder: k.Folder, SignedIn: k.SignedIn, Email: k.Email, Plan: k.Plan, Problem: k.Problem}
		if k.Email != "" {
			if u, read, err := s.Store.AccountUsage(k.Email); err == nil && !read.IsZero() {
				kv.Usage = s.planOf(u, read, now)
			}
		}
		v.Known = append(v.Known, kv)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.addLogins[machine]; ok && l.Stage == account.Done {
		v.SignedInAt = &l.At
	} else if ok && time.Since(l.At) < account.LoginLife+time.Minute {
		v.Login = &l
	}
	return v
}

// movesTasks says whether the computer called machine, kamar's server when empty, can be told to move its tasks to
// another account: its kamar says so as it asks for its accounts, or told kamar of its accounts, which only one that
// can does.
func (s *Server) movesTasks(machine, device string, a store.MachineAccounts) bool {
	if machine == "" {
		return s.Accounts != nil || s.Config != nil
	}
	return s.deviceTakes(device, takesTasks) || !a.Told.IsZero()
}

// accountsMachine is the computer called name, with its paired device, or kamar's server when name is empty.
func (s *Server) accountsMachine(name string) (store.Machine, error) {
	if name == "" {
		return store.Machine{}, nil
	}
	return s.accountMachine(name)
}

// namedTasks is what Settings name for the tasks of machine, kamar's server when empty: a folder, account.MostRoom, or
// nil for none.
func (s *Server) namedTasks(machine string, a store.MachineAccounts) *string {
	if machine != "" {
		return a.Tasks
	}
	if s.Config == nil {
		return nil
	}
	if f := s.Config.Get().ClaudeConfig; f != "" {
		return &f
	}
	return nil
}

// tasksFolderFor is the folder the tasks of machine, kamar's server when empty, go to from their next step, as Settings
// name it: with account.MostRoom, the account of the computer's with the most room left in its plan, by kamar's latest
// reading of each. Nil leaves them to the computer, as when Settings name none or no account has a reading yet.
func (s *Server) tasksFolderFor(machine string) *string {
	folder, err := s.tasksFolder(machine)
	if err != nil {
		return nil
	}
	return folder
}

// tasksFolder is tasksFolderFor for who has to tell that Settings name no folder from that kamar could not read it.
func (s *Server) tasksFolder(machine string) (*string, error) {
	a, err := s.Store.MachineAccountsOf(machine)
	if err != nil {
		return nil, err
	}
	named := s.namedTasks(machine, a)
	if named == nil || *named != account.MostRoom {
		return named, nil
	}
	known := slices.Clone(a.Accounts.Known)
	// The one in use goes first, so that it stays while another is no roomier.
	slices.SortStableFunc(known, func(x, y account.Known) int {
		switch {
		case x.Folder == a.Accounts.Tasks:
			return -1
		case y.Folder == a.Accounts.Tasks:
			return 1
		}
		return 0
	})
	var folders []string
	var us []agent.Usage
	for _, k := range known {
		if !k.SignedIn || k.Email == "" {
			continue
		}
		u, read, err := s.Store.AccountUsage(k.Email)
		if err != nil {
			return nil, err
		}
		if !read.IsZero() {
			folders, us = append(folders, k.Folder), append(us, u)
		}
	}
	if i := s.limits().Roomiest(us, s.now()); i >= 0 {
		return &folders[i], nil
	}
	return nil, nil
}

// holdingFor says whether the computer called machine, kamar's server when empty, starts no new task for now: the queue
// is paused, or the plan of the account its tasks go to is at the limit kamar stops at. While kamar does not know that
// account or its plan, it goes by the plan of the tasks as a whole.
func (s *Server) holdingFor(machine, device string) bool {
	if p, _, err := s.Store.Paused(); err == nil && p {
		return true
	}
	return s.planHeld(machine, device) != ""
}

// planHeld says why the plan keeps the computer called machine, which the paired device is, from starting a task now, or
// "", as holdingFor goes by it.
func (s *Server) planHeld(machine, device string) string {
	if u, _, ok := s.tasksUsage(machine, device); ok {
		_, why := s.limits().Wait(u, s.now())
		return why
	}
	if s.Holding != nil && s.Holding() {
		return "the plan of the tasks is at the limit kamar stops at"
	}
	return ""
}

// PlanHeldAt says why the plan keeps the computer called machine, kamar's server when empty, from starting a task now, or
// "": that of the account its own tasks go to, whatever that of the others is.
func (s *Server) PlanHeldAt(machine string) string {
	if machine == "" {
		return s.OwnHeld()
	}
	m, _ := s.machineNamed(machine)
	return s.planHeld(machine, m.Device)
}

// TasksUsage is the plan's usage the tasks of kamar's server go by, and when it was read: that of the account they go
// to from their next step when kamar knows it, or of the one they run with now. While kamar has read neither, it is the
// store's usage of the tasks, unless that is of another account, as when the last task ran on a computer with its own.
func (s *Server) TasksUsage() (agent.Usage, time.Time, error) {
	if u, read, ok := s.tasksUsage("", ""); ok {
		return u, read, nil
	}
	whose, err := s.Store.TasksAccount("")
	if err != nil {
		return agent.Usage{}, time.Time{}, err
	}
	if whose != "" {
		if u, read, err := s.Store.AccountUsage(whose); err != nil || !read.IsZero() {
			return u, read, err
		}
		if of, err := s.Store.UsageAccount(); err != nil || of != "" && of != whose {
			return agent.Usage{}, time.Time{}, err
		}
	}
	return s.Store.Usage()
}

// OwnHeld says why the plan keeps the agents kamar's server runs of its own, such as the reviewer of the notes, the
// librarian and those that write briefs and release notes, from starting now, or "". They run with the account of the
// server's tasks, so they go by its plan, whatever account the tasks of the user's computers spend. That is the account
// its Settings name for the next step, so it moves the tasks there first: an agent that starts now runs with the account
// whose plan this looked at, not with the one before, which may be the full one.
func (s *Server) OwnHeld() string {
	s.SettleOwnTasks()
	u, _, err := s.TasksUsage()
	if err != nil {
		return ""
	}
	_, why := s.limits().Wait(u, s.now())
	return why
}

// KeepUserFolder is account.KeepUserFolder for kamar's server, before its first SettleOwnTasks. It keeps the folder in the
// server's data too, for the next update, and one just updated goes by what the server before kept there.
func (s *Server) KeepUserFolder(updated bool) error {
	if updated {
		if err := account.RecallUserFolder(s.Data); err != nil {
			return err
		}
	}
	a, err := s.Store.MachineAccountsOf("")
	if err != nil {
		return err
	}
	var folders []string
	if named := s.namedTasks("", a); named != nil && *named == account.MostRoom {
		// Which one that was is what the server said of itself the last time it ran.
		folders = append(folders, a.Accounts.Tasks)
	} else if named != nil {
		folders = append(folders, *named)
	}
	if err := account.KeepUserFolder(updated, "", folders...); err != nil {
		return err
	}
	return account.SaveUserFolder(s.Data)
}

// SettleOwnTasks has the tasks of kamar's server run, from their next step, with the account its Settings name, or with
// the one kamar serve started with when they name none. While kamar cannot tell which, they stay with the one they have.
func (s *Server) SettleOwnTasks() {
	if s.Accounts == nil {
		return
	}
	if folder, err := s.tasksFolder(""); err == nil {
		s.Accounts.SettleTasks(folder)
	}
}

// tasksUsage is the plan's usage of the account the tasks of machine go to from their next step, and when it was read,
// when kamar knows whose it is and has read it.
func (s *Server) tasksUsage(machine, device string) (agent.Usage, time.Time, bool) {
	a, err := s.Store.MachineAccountsOf(machine)
	if err != nil {
		return agent.Usage{}, time.Time{}, false
	}
	folder := a.Accounts.Tasks
	if next := s.tasksFolderFor(machine); next != nil && (machine == "" || s.deviceTakes(device, takesTasks)) {
		folder = *next
	}
	whose := ""
	for _, k := range a.Accounts.Known {
		if k.Folder == folder && k.SignedIn {
			whose = k.Email
		}
	}
	if whose == "" {
		return agent.Usage{}, time.Time{}, false
	}
	u, read, err := s.Store.AccountUsage(whose)
	return u, read, err == nil && !read.IsZero()
}

// SetAccounts has the tasks and the Remote Control of the computer called machine, kamar's server when empty, run with
// the accounts in tasks and chats, each when not nil: a folder of an account the computer knows, account.MostRoom for
// the tasks to go to the one with the most room, or empty to leave them to the computer, or Remote Control to
// the account of the tasks. Its tasks move from their next step on, and its Remote Control starts again. Kamar's server
// has only tasks.
func (s *Server) SetAccounts(machine string, tasks, chats *string) (*accountsView, error) {
	m, err := s.accountsMachine(machine)
	if err != nil {
		return nil, err
	}
	if machine == "" && chats != nil {
		return nil, errNoRemoteControl
	}
	a, err := s.Store.MachineAccountsOf(machine)
	if err != nil {
		return nil, err
	}
	known := func(folder string) error {
		if slices.ContainsFunc(a.Accounts.Known, func(k account.Known) bool { return k.Folder == folder && k.SignedIn }) {
			return nil
		}
		who := machine
		if who == "" {
			who = "kamar's server"
		}
		return fmt.Errorf("%s is no Claude account %s has signed in: sign in to it there first", folder, who)
	}
	if tasks != nil {
		folder := strings.TrimSpace(*tasks)
		if !s.movesTasks(machine, m.Device, a) {
			return nil, fmt.Errorf("%s has to update kamar first", machine)
		}
		if folder != "" && folder != account.MostRoom {
			if err := known(folder); err != nil {
				return nil, err
			}
		}
		if err := s.nameTasksFolder(machine, folder); err != nil {
			return nil, err
		}
	}
	if chats != nil {
		folder := strings.TrimSpace(*chats)
		if folder != "" {
			if err := known(folder); err != nil {
				return nil, err
			}
		}
		if err := s.nameChatFolder(machine, &folder); err != nil {
			return nil, err
		}
	}
	if machine == "" {
		s.SettleOwnTasks()
	} else {
		s.wakeWorker(m.Device)
	}
	s.Hub.Publish(Event{Type: "changed"})
	return s.accountsOf(machine, m.Device), nil
}

// ChooseAccounts is SetAccounts as the MCP tool set_account takes it: with neither tasks nor chats it only says the
// accounts of the computer.
func (s *Server) ChooseAccounts(machine string, tasks, chats *string) (any, error) {
	if tasks == nil && chats == nil {
		m, err := s.accountsMachine(machine)
		if err != nil {
			return nil, err
		}
		return s.accountsOf(machine, m.Device), nil
	}
	v, err := s.SetAccounts(machine, tasks, chats)
	if err != nil {
		return nil, err
	}
	return v, nil
}

// nameTasksFolder keeps the folder Settings name for the tasks of machine, kamar's server when empty: empty names none.
func (s *Server) nameTasksFolder(machine, folder string) error {
	if machine == "" {
		if s.Config == nil {
			return errors.New("kamar has no settings here")
		}
		return s.Config.Update(func(c *config.Config) error { c.ClaudeConfig = folder; return nil })
	}
	if folder == "" {
		return s.Store.SetTasksFolder(machine, nil)
	}
	return s.Store.SetTasksFolder(machine, &folder)
}

// setAccounts has a computer's tasks, or its Remote Control, run with another of its accounts, as Settings say.
func (s *Server) setAccounts(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string  `json:"name"`
		Tasks *string `json:"tasks"`
		Chats *string `json:"chats"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	v, err := s.SetAccounts(in.Name, in.Tasks, in.Chats)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, http.StatusOK, v)
}

// loginAccount signs a computer, or kamar's server, in to another Claude account, kept in folder, which nothing uses
// until the user chooses it: start has Claude Code there give the address of Claude's page, code gives it the code of
// that page, and cancel stops it.
func (s *Server) loginAccount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string `json:"name"`
		Do     string `json:"do"`
		Code   string `json:"code"`
		Folder string `json:"folder"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	m, err := s.accountMachine(in.Name)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	if in.Name != "" && !m.Online(time.Now()) {
		fail(w, http.StatusConflict, fmt.Errorf("%s is off: turn it on to sign in to another account there", in.Name))
		return
	}
	if in.Name != "" && !s.deviceTakes(m.Device, takesTasks) {
		fail(w, http.StatusConflict, fmt.Errorf("%s has to update kamar first", in.Name))
		return
	}
	o := account.Order{Do: in.Do, For: account.AddAccount}
	switch in.Do {
	case "start":
		if o.Folder = strings.TrimSpace(in.Folder); o.Folder != "" {
			if _, err := account.Dir(o.Folder); err != nil {
				fail(w, http.StatusBadRequest, err)
				return
			}
		}
		s.setAddLogin(in.Name, &account.Login{Stage: account.Opening, For: account.AddAccount, Folder: o.Folder, At: time.Now()})
	case "code":
		if o.Code = strings.TrimSpace(in.Code); o.Code == "" || strings.ContainsAny(o.Code, "\r\n") || len(o.Code) > 4096 {
			fail(w, http.StatusBadRequest, errors.New("give the code Claude's page shows"))
			return
		}
		s.mu.Lock()
		l, ok := s.addLogins[in.Name]
		s.mu.Unlock()
		if !ok || l.Stage != account.Waiting {
			fail(w, http.StatusConflict, errors.New("Claude Code is not waiting for a code: start again"))
			return
		}
		o.Folder = l.Folder
		l.Stage, l.URL, l.At = account.Checking, "", time.Now()
		s.setAddLogin(in.Name, &l)
	case "cancel":
		s.setAddLogin(in.Name, nil)
	default:
		fail(w, http.StatusBadRequest, fmt.Errorf("do is start, code or cancel, not %q", in.Do))
		return
	}
	if in.Name == "" {
		ctx := s.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		s.Accounts.Do(ctx, o)
	} else {
		s.mu.Lock()
		if s.orders == nil {
			s.orders = map[string][]account.Order{}
		}
		s.orders[m.Device] = append(s.orders[m.Device], o)
		s.mu.Unlock()
		s.wakeWorker(m.Device)
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.accountsOf(in.Name, m.Device))
}

func (s *Server) setAddLogin(machine string, l *account.Login) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.addLogins == nil {
		s.addLogins = map[string]account.Login{}
	}
	if l == nil {
		delete(s.addLogins, machine)
		return
	}
	s.addLogins[machine] = *l
}
