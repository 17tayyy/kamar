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
// a folder or account.MostRoom, none when they leave them to the computer, and Chats the folder they name for its
// conversations, empty while they go with the account of the tasks; Next the folder its tasks go to from their next step, and InUse the one they run with now, as the computer said at Told. Takes says kamar there can be told to
// move them, and Login is how signing in to another account goes there.
type accountsView struct {
	Tasks   *string        `json:"tasks,omitempty"`
	Chats   string         `json:"chats,omitempty"`
	Next    string         `json:"next,omitempty"`
	InUse   string         `json:"in_use,omitempty"`
	Known   []knownView    `json:"known"`
	Problem string         `json:"problem,omitempty"`
	Takes   bool           `json:"takes"`
	Login   *account.Login `json:"login,omitempty"`
	Told    *time.Time     `json:"told,omitempty"`
}

// knownView is one account a computer knows, with its plan's usage by kamar's latest reading of it, wherever it read it.
type knownView struct {
	Folder   string       `json:"folder"`
	SignedIn bool         `json:"signed_in"`
	Email    string       `json:"email,omitempty"`
	Plan     string       `json:"plan,omitempty"`
	Problem  string       `json:"problem,omitempty"`
	Usage    *accountPlan `json:"usage,omitempty"`
	// Kind is that of an account paid by use, api_key, bedrock or vertex, empty for a sign-in; Region, Project and Profile
	// are how it was set. Spent is what an account paid by use, a sign-in with no plan too, spent on the computer.
	Kind    string         `json:"kind,omitempty"`
	Region  string         `json:"region,omitempty"`
	Project string         `json:"project,omitempty"`
	Profile string         `json:"profile,omitempty"`
	Spent   *account.Spent `json:"spent,omitempty"`
	// Unread says claude -p no longer reads this subscription there.
	Unread bool `json:"unread,omitempty"`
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
	pct := func(f float64) int { return int(f*100 + 0.5) }
	p := s.limits()
	v := &accountPlan{FiveHour: pct(u.FiveHour.Utilization), FiveHourResets: when(u.FiveHour.ResetsAt), Week: pct(u.SevenDay.Utilization),
		WeekResets: when(u.SevenDay.ResetsAt), AsOf: when(read), Stale: now.Sub(read) > time.Hour, FiveHourPause: pct(p.FiveHour), WeekPause: pct(p.SevenDay)}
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
	if machine == "" && s.Config != nil {
		v.Chats = asTold(s.Config.Get().Chat.ClaudeConfig)
	} else if c, err := s.Store.ChatAccountOf(machine); machine != "" && err == nil {
		v.Chats = c.State.Folder
		if c.Folder != nil {
			v.Chats = *c.Folder
		}
	}
	if next := s.tasksFolderFor(machine); next != nil {
		v.Next = *next
	}
	v.Takes = s.movesTasks(machine, device, a)
	paid := s.paidAccounts()
	for _, k := range a.Accounts.Known {
		// Those paid by use go below, as Settings have them now.
		if k.Kind != "" || slices.ContainsFunc(paid, func(p account.Paid) bool { return account.SameDir(p.Folder, k.Folder) }) {
			continue
		}
		kv := knownView{Folder: k.Folder, SignedIn: k.SignedIn, Email: k.Email, Plan: k.Plan, Problem: k.Problem, Unread: k.Unread}
		if k.SignedIn && noPlan(k) {
			kv.Spent = spentIn(a.Accounts.Spent, k.Folder)
		} else if k.Email != "" {
			if u, read, err := s.Store.AccountUsage(k.Email); err == nil && !read.IsZero() {
				kv.Usage = s.planOf(u, read, now)
			}
		}
		v.Known = append(v.Known, kv)
	}
	for _, p := range paid {
		kv := knownView{Folder: asTold(p.Folder), Kind: p.Kind, Region: p.Region, Project: p.Project, Profile: p.Profile, SignedIn: p.Missing() == "",
			Spent: spentIn(a.Accounts.Spent, p.Folder)}
		if lacks := p.Missing(); lacks != "" {
			kv.Problem = "it has not " + lacks
		}
		v.Known = append(v.Known, kv)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.addLogins[machine]; ok && l.Stage != account.Done && time.Since(l.At) < account.LoginLife+time.Minute {
		v.Login = &l
	}
	return v
}

// spentIn is what the account in folder spent, by what its computer says each one did.
func spentIn(all map[string]account.Spent, folder string) *account.Spent {
	for f, spent := range all {
		if account.SameDir(f, folder) {
			return &spent
		}
	}
	return &account.Spent{}
}

// asTold is folder, as kamar.yaml has it, in the words the computer it is on says it in: with ~ for the home folder and no
// slash at the end.
func asTold(folder string) string {
	dir, err := account.Dir(folder)
	if err != nil {
		return folder
	}
	return account.Fold(dir)
}

// movesTasks says whether the computer called machine, kamar's server when empty, can be told to move its tasks to
// another account: its kamar says so as it asks for conversations, or told kamar of its accounts, which only one that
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
		f = asTold(f)
		return &f
	}
	return nil
}

// tasksFolderFor is the folder the tasks of machine, kamar's server when empty, go to from their next step, as Settings
// name it: with account.MostRoom, the subscription of the computer's with the most room left in its plan, by kamar's
// latest reading of each. One claude -p no longer reads counts only while it reads none, for them to wait, and one
// Claude Code does not say whose it is only while there is no other, unless it was none when it last said. An account
// paid by use takes them only when there is none of those: a sign-in with no plan, the one in use first, or the first
// account Settings have. Nil leaves them to the computer, as when Settings name none or nobody is signed in there.
func (s *Server) tasksFolderFor(machine string) *string {
	a, err := s.Store.MachineAccountsOf(machine)
	if err != nil {
		return nil
	}
	named := s.namedTasks(machine, a)
	if named == nil || *named != account.MostRoom {
		return named
	}
	if a.Told.IsZero() {
		return nil
	}
	known := slices.DeleteFunc(slices.Clone(a.Accounts.Known), func(k account.Known) bool { return k.Kind != "" })
	for i, k := range known {
		if k.Last != nil && k.Last.Plan == "" {
			known[i].Identity = *k.Last
		}
	}
	if slices.ContainsFunc(known, mayHavePlan) {
		// Money is spent only when there is no subscription for sure.
		known = slices.DeleteFunc(known, func(k account.Known) bool { return !mayHavePlan(k) })
	} else if !slices.ContainsFunc(known, func(k account.Known) bool { return k.SignedIn }) {
		for _, p := range s.paidAccounts() {
			if p.Missing() == "" {
				folder := asTold(p.Folder)
				return &folder
			}
		}
	}
	if slices.ContainsFunc(known, readable) {
		// The last usage kamar has of one that is not read says nothing of what it can run.
		known = slices.DeleteFunc(known, func(k account.Known) bool { return k.Unread })
	}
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
		if u, read, err := s.Store.AccountUsage(k.Email); err == nil && !read.IsZero() {
			folders, us = append(folders, k.Folder), append(us, u)
		}
	}
	if i := s.limits().Roomiest(us, s.now()); i >= 0 {
		return &folders[i]
	}
	// Left to the computer, they could go with one just left out, or that nobody is signed in to.
	for _, can := range []func(account.Known) bool{readable, func(k account.Known) bool { return k.Unread },
		func(k account.Known) bool { return k.SignedIn }, func(k account.Known) bool { return k.Problem != "" }} {
		if i := slices.IndexFunc(known, can); i >= 0 {
			return &known[i].Folder
		}
	}
	return nil
}

// mayHavePlan says that k is a subscription, or may be one, as Claude Code does not say whose it is and never said that
// it was none.
func mayHavePlan(k account.Known) bool {
	return k.Plan != "" || k.Planned || k.Unread || !k.SignedIn && k.Problem != "" && (k.Last == nil || k.Last.Plan != "")
}

// readable says that k is a subscription tasks can run with, as far as its computer knows.
func readable(k account.Known) bool {
	return k.Kind == "" && k.SignedIn && k.Email != "" && (k.Plan != "" || k.Planned) && !k.Unread
}

// holdingFor says whether the computer called machine, kamar's server when empty, starts no new task for now: the queue
// is paused, or the plan of the account its tasks go to is at the limit kamar stops at. While kamar does not know that
// account or its plan, it goes by the plan of the tasks as a whole.
func (s *Server) holdingFor(machine, device string) bool {
	if p, _, err := s.Store.Paused(); err == nil && p {
		return true
	}
	if doubted, _ := s.doubted(machine); doubted || s.PlanUnread(machine) != "" {
		return true
	}
	if u, _, ok := s.tasksUsage(machine, device); ok {
		until, _ := s.limits().Wait(u, s.now())
		return !until.IsZero()
	}
	return s.Holding != nil && s.Holding()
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

// moveTasks has the tasks of kamar's server run from their next step with the account its Settings name, as they are now:
// another process may have changed them.
func (s *Server) moveTasks() {
	if s.Accounts == nil {
		return
	}
	// With the keys of those paid by use first, as another process may have added one: kamar serve says what is wrong
	// with them.
	_ = s.SettlePaid()
	s.Accounts.SettleTasks(s.tasksFolderFor(""))
}

// TasksHeld says why no task of kamar's server can start now, as PlanUnread has it, or "": one that starts then runs with
// the account this looked at, not with the one the tasks had before.
func (s *Server) TasksHeld() string {
	s.moveTasks()
	return s.PlanUnread("")
}

// OwnHeld says why the plan keeps the agents kamar's server runs of its own, such as the reviewer of the notes, the
// librarian and those that write briefs and release notes, from starting now, or "": none does either while claude -p
// does not read the subscription, and no plan holds an account paid by use. They run with the account of the
// server's tasks, so they go by its plan, whatever account the tasks of the user's computers spend. That is the account
// its Settings name for the next step, so it moves the tasks there first: an agent that starts now runs with the account
// whose plan this looked at, not with the one before, which may be the full one.
func (s *Server) OwnHeld() string {
	if why := s.TasksHeld(); why != "" {
		return why
	}
	u, _, err := s.TasksUsage()
	if err != nil {
		return ""
	}
	_, why := s.limits().Wait(u, s.now())
	return why
}

// TasksFolder is the folder the tasks of kamar's server go to from their next step, as its Settings name it; nil for
// the one kamar serve started with.
func (s *Server) TasksFolder() *string { return s.tasksFolderFor("") }

// tasksUsage is the plan's usage of the account the tasks of machine go to from their next step, and when it was read,
// when kamar knows whose it is and has read it. One paid by use has none, whatever the plan of a subscription with its email.
func (s *Server) tasksUsage(machine, device string) (agent.Usage, time.Time, bool) {
	a, err := s.Store.MachineAccountsOf(machine)
	if err != nil {
		return agent.Usage{}, time.Time{}, false
	}
	folder := a.Accounts.Tasks
	if next := s.tasksFolderFor(machine); next != nil && (machine == "" || s.deviceTakes(device, takesTasks)) {
		folder = *next
	}
	if s.byUse(a, folder) {
		return agent.Usage{}, s.now(), true
	}
	whose := ""
	for _, k := range a.Accounts.Known {
		if account.SameDir(k.Folder, folder) && k.SignedIn {
			whose = k.Email
		}
	}
	if whose == "" {
		return agent.Usage{}, time.Time{}, false
	}
	u, read, err := s.Store.AccountUsage(whose)
	return u, read, err == nil && !read.IsZero()
}

// SetAccounts has the tasks and the conversations of the computer called machine, kamar's server when empty, run with
// the accounts in tasks and chats, each when not nil: a folder of an account the computer knows, account.MostRoom for
// the tasks to go to the one with the most room, or empty to leave them to the computer, or the conversations to the
// account of the tasks. Its tasks move from their next step on, and its conversations once their turn ends.
func (s *Server) SetAccounts(machine string, tasks, chats *string) (*accountsView, error) {
	m, err := s.accountsMachine(machine)
	if err != nil {
		return nil, err
	}
	a, err := s.Store.MachineAccountsOf(machine)
	if err != nil {
		return nil, err
	}
	// known is folder as Settings keep it, when it is of an account the computer can run with.
	known := func(folder string) (string, error) {
		if p := s.paidNamed(folder); p != nil {
			if lacks := p.Missing(); lacks != "" {
				return "", fmt.Errorf("the Claude account in %s has not %s: give it in Settings", folder, lacks)
			}
			if machine != "" && !s.deviceTakes(m.Device, takesPaid) && !a.Accounts.TakesPaid {
				return "", fmt.Errorf("%s has to update kamar first", machine)
			}
			return asTold(p.Folder), nil
		}
		if slices.ContainsFunc(a.Accounts.Known, func(k account.Known) bool { return k.Folder == folder && k.SignedIn }) {
			return folder, nil
		}
		who := machine
		if who == "" {
			who = "kamar's server"
		}
		return "", fmt.Errorf("%s is no Claude account %s has signed in: sign in to it there first", folder, who)
	}
	if tasks != nil {
		folder := strings.TrimSpace(*tasks)
		if !s.movesTasks(machine, m.Device, a) {
			return nil, fmt.Errorf("%s has to update kamar first", machine)
		}
		if folder != "" && folder != account.MostRoom {
			if folder, err = known(folder); err != nil {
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
			if folder, err = known(folder); err != nil {
				return nil, err
			}
		}
		if err := s.nameChatFolder(machine, &folder); err != nil {
			return nil, err
		}
	}
	switch {
	case machine != "":
		s.wakeWorker(m.Device)
	case s.Accounts != nil:
		// kamar mcp has none: it runs nothing with the accounts, and kamar serve goes by what it chose within seconds.
		if err := account.UsePaid(signIns(s.paidHere())); err != nil {
			return nil, err
		}
		s.Accounts.SettleTasks(s.tasksFolderFor(""))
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

// setAccounts has a computer's tasks, or its conversations, run with another of its accounts, as Settings say.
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
