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
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// chatAccountView is the Claude account the conversations and Remote Control of a computer, or of kamar's server, run
// with: Named is the folder Settings name, none when they leave it to the computer, and Folder the one in use, empty
// while it is that of the tasks. Takes says kamar there can be told to use or sign in to another.
type chatAccountView struct {
	Named    *string `json:"named,omitempty"`
	Folder   string  `json:"folder,omitempty"`
	SignedIn bool    `json:"signed_in"`
	Email    string  `json:"email,omitempty"`
	Plan     string  `json:"plan,omitempty"`
	Problem  string  `json:"problem,omitempty"`
	Takes    bool    `json:"takes"`
	// Login is how signing in goes, while it does and once it failed.
	Login *account.Login `json:"login,omitempty"`
}

// chatAccountOf is the view of the account of the computer called machine, kamar's server when empty.
func (s *Server) chatAccountOf(machine, device string) *chatAccountView {
	a, err := s.Store.ChatAccountOf(machine)
	if err != nil {
		return nil
	}
	v := &chatAccountView{Named: a.Folder, Folder: a.State.Folder, SignedIn: a.State.Chats.SignedIn, Email: a.State.Chats.Email,
		Plan: a.State.Chats.Plan, Problem: a.State.Problem}
	if machine == "" {
		v.Takes = s.Accounts != nil
	} else {
		v.Takes = s.deviceTakes(device, "account")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.logins[machine]; ok && l.Stage != account.Done && time.Since(l.At) < account.LoginLife+time.Minute {
		v.Login = &l
	}
	return v
}

// asLastSaid is what a computer says now of its accounts, was being what it said before. That Claude Code does not say
// whose one is says nothing new of it: it keeps what it said last, and is one claude -p does not read if it was. One whose
// plan's usage was read has a plan while it is the same, whether it is read now or not.
func asLastSaid(now account.Accounts, was store.MachineAccounts) account.Accounts {
	now.Known = slices.Clone(now.Known)
	for i := range now.Known {
		k := &now.Known[i]
		k.Last = nil
		// A kamar of before says only the usage.
		k.Planned = k.Planned || k.Usage != nil
		j := slices.IndexFunc(was.Accounts.Known, func(w account.Known) bool { return w.Folder == k.Folder && w.Kind == "" })
		if k.SignedIn || k.Problem == "" || was.Told.IsZero() {
			k.Planned = k.Planned || j >= 0 && was.Accounts.Known[j].Planned && k.Identity == whose(was.Accounts.Known[j])
			continue
		}
		if j < 0 {
			// A computer leaves out those nobody is signed in to, but for the ones it uses.
			k.Last = &account.Identity{}
			continue
		}
		w := was.Accounts.Known[j]
		k.Unread, k.Planned = k.Unread || w.Unread, w.Planned
		if k.Last = w.Last; w.SignedIn || w.Problem == "" {
			k.Last = &w.Identity
		}
	}
	return now
}

// whose is what Claude Code said last of whose k is.
func whose(k account.Known) account.Identity {
	if k.Last != nil {
		return *k.Last
	}
	return k.Identity
}

// KeepAccount keeps what the computer called machine, kamar's server when empty, says of its accounts.
func (s *Server) KeepAccount(machine string, r account.Report) error {
	now := time.Now()
	if r.State != nil {
		if err := s.Store.SetChatAccount(machine, *r.State, r.ChatsUsage, now); err != nil {
			return err
		}
	}
	if r.Accounts != nil {
		was, err := s.Store.MachineAccountsOf(machine)
		if err != nil {
			return err
		}
		if err := s.Store.SetMachineAccounts(machine, asLastSaid(*r.Accounts, was), now); err != nil {
			return err
		}
		if machine == "" {
			// A task that goes back to the queue, or the next one there, is not to start with an account just left out.
			s.moveTasks()
		}
		err = errors.Join(s.planReadings(machine, r), s.tellPlanUnread(machine))
		s.RequeueUnread(machine)
		s.undoubt(machine)
		if err != nil {
			return err
		}
	}
	// While the plan holds the queue, its own readings say when it goes on, unless the tasks moved to another account.
	if r.TasksUsage != nil && (!s.holding() || s.tasksMoved(machine)) {
		spends, err := s.spendsForTasks(machine)
		if err != nil {
			return err
		}
		if spends {
			if err := s.Store.SetUsageOf(machine, *r.TasksUsage, now); err != nil {
				return err
			}
		}
	}
	if r.Login != nil {
		l := *r.Login
		l.At = now
		if l.Stage == account.Waiting && !strings.HasPrefix(l.URL, "https://") {
			return fmt.Errorf("%q is no page of Claude's", l.URL)
		}
		if l.For == account.AddAccount {
			s.setAddLogin(machine, &l)
			s.Hub.Publish(Event{Type: "changed"})
			return nil
		}
		s.setLogin(machine, &l)
		if l.Stage == account.Done && l.Folder != "" {
			if err := s.nameChatFolder(machine, &l.Folder); err != nil {
				return err
			}
		}
	}
	s.Hub.Publish(Event{Type: "changed"})
	return nil
}

// tasksMoved says whether the tasks of the computer called machine, kamar's server when empty, now spend another account
// than the one whose plan kamar keeps for the tasks.
func (s *Server) tasksMoved(machine string) bool {
	whose, err := s.Store.TasksAccount(machine)
	if err != nil || whose == "" {
		return false
	}
	had, err := s.Store.UsageAccount()
	return err == nil && whose != had
}

// spendsForTasks says whether the account of the tasks on the computer called machine, kamar's server when empty, is the
// one kamar's tasks spend: that of the computer where the last task started, there or as the same account on another,
// which only a computer whose conversations have an account of their own tells. Before any task, any is.
func (s *Server) spendsForTasks(machine string) (bool, error) {
	last, err := s.Store.LastRanOn()
	if err != nil || last == "" || last == store.MachineKey(machine) {
		return err == nil, err
	}
	if last == store.ServerMachine {
		last = ""
	}
	there, err := s.Store.ChatAccountOf(last)
	if err != nil {
		return false, err
	}
	here, err := s.Store.ChatAccountOf(machine)
	if err != nil {
		return false, err
	}
	whose := there.State.Tasks.Email
	return whose != "" && whose == here.State.Tasks.Email, nil
}

func (s *Server) setLogin(machine string, l *account.Login) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.logins == nil {
		s.logins = map[string]account.Login{}
	}
	if l == nil {
		delete(s.logins, machine)
		return
	}
	s.logins[machine] = *l
}

// nameChatFolder has the conversations of a computer, or of kamar's server, use the account in folder; nil leaves the
// computer to its worker.yaml. A conversation open now goes over to it, in its session, once its turn ends.
func (s *Server) nameChatFolder(machine string, folder *string) error {
	if machine == "" {
		name := ""
		if folder != nil {
			name = *folder
		}
		if s.Config == nil {
			return errors.New("kamar has no settings here")
		}
		if err := s.Config.Update(func(c *config.Config) error { c.Chat.ClaudeConfig = name; return nil }); err != nil {
			return err
		}
		if s.Accounts != nil {
			s.Accounts.Wake()
		}
		return nil
	}
	if err := s.Store.SetChatFolder(machine, folder); err != nil {
		return err
	}
	if m, ok := s.machineNamed(machine); ok {
		s.wakeWorker(m.Device)
	}
	return nil
}

// accountMachine is the computer a request about the account of the conversations names, with its paired device; the
// empty name is kamar's server.
func (s *Server) accountMachine(name string) (store.Machine, error) {
	if name == "" {
		if s.Accounts == nil {
			return store.Machine{}, errors.New("kamar's server runs no conversations")
		}
		return store.Machine{}, nil
	}
	m, ok := s.machineNamed(name)
	if !ok {
		return m, fmt.Errorf("no computer is called %q", name)
	}
	return m, nil
}

// setChatAccount keeps the folder of the Claude account the conversations of a computer run with, as Settings say:
// empty for the one of its tasks, null for what its worker.yaml says.
func (s *Server) setChatAccount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string  `json:"name"`
		Folder *string `json:"folder"`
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
	if in.Folder != nil {
		folder := strings.TrimSpace(*in.Folder)
		if folder != "" {
			if _, err := account.Dir(folder); err != nil {
				fail(w, http.StatusBadRequest, err)
				return
			}
		}
		in.Folder = &folder
	}
	if err := s.nameChatFolder(in.Name, in.Folder); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.chatAccountOf(in.Name, m.Device))
}

// loginChatAccount signs a computer, or kamar's server, in to the Claude account of its conversations: start has
// Claude Code there give the address of Claude's page, code gives it the code of that page, and cancel stops it.
func (s *Server) loginChatAccount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Do   string `json:"do"`
		Code string `json:"code"`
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
		fail(w, http.StatusConflict, fmt.Errorf("%s is off: turn it on to connect its account", in.Name))
		return
	}
	if in.Name != "" && !s.deviceTakes(m.Device, "account") {
		fail(w, http.StatusConflict, fmt.Errorf("%s has to update kamar first", in.Name))
		return
	}
	o := account.Order{Do: in.Do}
	switch in.Do {
	case "start":
		a, err := s.Store.ChatAccountOf(in.Name)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		o.Folder = a.State.Folder
		if a.Folder != nil {
			o.Folder = *a.Folder
		}
		if in.Name == "" {
			o.Folder = s.Config.Get().Chat.ClaudeConfig
		}
		s.setLogin(in.Name, &account.Login{Stage: account.Opening, Folder: o.Folder, At: time.Now()})
	case "code":
		if o.Code = strings.TrimSpace(in.Code); o.Code == "" || strings.ContainsAny(o.Code, "\r\n") || len(o.Code) > 4096 {
			fail(w, http.StatusBadRequest, errors.New("give the code Claude's page shows"))
			return
		}
		s.mu.Lock()
		l, ok := s.logins[in.Name]
		s.mu.Unlock()
		if !ok || l.Stage != account.Waiting {
			fail(w, http.StatusConflict, errors.New("Claude Code is not waiting for a code: start again"))
			return
		}
		o.Folder = l.Folder
		l.Stage, l.URL, l.At = account.Checking, "", time.Now()
		s.setLogin(in.Name, &l)
	case "cancel":
		s.setLogin(in.Name, nil)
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
	reply(w, http.StatusOK, s.chatAccountOf(in.Name, m.Device))
}

// takeOrders hands the paired device what it is to do about signing in, once.
func (s *Server) takeOrders(device string) []account.Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.orders[device]
	delete(s.orders, device)
	return out
}

// chatFolderFor is the folder Settings name for the conversations of the paired device, nil when they name none.
func (s *Server) chatFolderFor(device string) (*string, error) {
	machine, err := s.machineOf(device)
	if err != nil || machine == "" {
		return nil, err
	}
	a, err := s.Store.ChatAccountOf(machine)
	return a.Folder, err
}

// machineOf is what the computer of the paired device is called, empty before it asks for work.
func (s *Server) machineOf(device string) (string, error) {
	ms, err := s.Store.Machines()
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(ms, func(m store.Machine) bool { return m.Device == device })
	if i < 0 {
		return "", nil
	}
	return ms[i].Name, nil
}

// workAccount takes what a computer says of its accounts.
func (s *Server) workAccount(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	var in account.Report
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	machine, err := s.machineOf(d.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if machine == "" {
		fail(w, http.StatusConflict, errors.New("this computer asked for no work yet"))
		return
	}
	if err := s.KeepAccount(machine, in); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	stopped, err := s.UsageStopped(machine)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"usage_stopped": stopped})
}

func sameFolder(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
