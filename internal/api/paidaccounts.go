package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/vault"
)

// takesPaid is what a computer's kamar worker says it takes when it can run with an account paid by use.
const takesPaid = "paid"

// paidScope is where the vault keeps the secrets of the account paid by use in folder, apart from any repository's.
func paidScope(folder string) string { return "claude-account:" + folder }

// paidAccounts are the accounts paid by use kamar.yaml names, with their secrets.
func (s *Server) paidAccounts() []account.Paid {
	if s.Config == nil {
		return nil
	}
	return OpenPaid(s.Config.Get().ClaudeAccounts, s.Vault)
}

// OpenPaid are ps with the secrets v keeps of each; without any when v is nil.
func OpenPaid(ps []account.Paid, v *vault.Vault) []account.Paid {
	ps = slices.Clone(ps)
	for i := range ps {
		if v == nil {
			continue
		}
		env, err := v.Env(paidScope(ps[i].Folder))
		if err != nil {
			log.Printf("opening the secrets of the Claude account in %s: %v", ps[i].Folder, err)
			continue
		}
		ps[i].Secrets = env
	}
	return ps
}

// paidNamed is the account paid by use in folder, nil when it is none.
func (s *Server) paidNamed(folder string) *account.Paid {
	ps := s.paidAccounts()
	if i := slices.IndexFunc(ps, func(p account.Paid) bool { return account.SameDir(p.Folder, folder) }); i >= 0 {
		return &ps[i]
	}
	return nil
}

// paidFor are the accounts paid by use the computer called machine runs its tasks or its conversations with, the only
// ones whose secrets it gets. A folder in the server's home is in the computer's own there.
func (s *Server) paidFor(machine string) []account.Paid {
	ps := signIns(s.paidIn(s.foldersOf(machine)))
	for i := range ps {
		ps[i].Folder = asTold(ps[i].Folder)
	}
	return ps
}

// foldersOf are the folders Settings have the tasks and the conversations of machine, kamar's server when empty, run with.
func (s *Server) foldersOf(machine string) []string {
	var folders []string
	if next := s.tasksFolderFor(machine); next != nil {
		folders = append(folders, *next)
	}
	if machine == "" {
		if s.Config != nil {
			folders = append(folders, s.Config.Get().Chat.ClaudeConfig)
		}
	} else if a, err := s.Store.ChatAccountOf(machine); err == nil && a.Folder != nil {
		folders = append(folders, *a.Folder)
	}
	return folders
}

// paidIn are the accounts paid by use in folders.
func (s *Server) paidIn(folders []string) []account.Paid {
	folders = slices.DeleteFunc(folders, func(f string) bool { return f == "" })
	out := []account.Paid{}
	if len(folders) == 0 {
		return out
	}
	for _, p := range s.paidAccounts() {
		if slices.ContainsFunc(folders, func(f string) bool { return account.SameDir(f, p.Folder) }) {
			out = append(out, p)
		}
	}
	return out
}

// signIns are those of ps with all they sign in with.
func signIns(ps []account.Paid) []account.Paid {
	return slices.DeleteFunc(ps, func(p account.Paid) bool { return p.Missing() != "" })
}

// paidSum is which accounts paid by use a computer was given, for it to say so and get them again once they change.
func paidSum(ps []account.Paid) string {
	if len(ps) == 0 {
		return ""
	}
	data, _ := json.Marshal(ps)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SettlePaid has the Claude Code of kamar's server know the accounts paid by use its tasks and its conversations run
// with, as Settings and the vault have them, and the one its tasks have not left yet; no other, whose key would lie in
// a file here for nothing. The error says too which of them has not all it signs in with.
func (s *Server) SettlePaid() error { return account.UsePaid(s.paidHere()) }

// paidHere are the accounts paid by use kamar's server runs with, or is about to leave.
func (s *Server) paidHere() []account.Paid { return s.paidIn(append(s.foldersOf(""), account.Tasks())) }

// RunPaid has the agents of a process other than kamar serve, as those of kamar run, go with the account claude_config
// names in kamar.yaml when it is paid by use; with any other they go as Claude Code is signed in here.
func (s *Server) RunPaid() error {
	p := s.paidNamed(s.Config.Get().ClaudeConfig)
	if p == nil {
		return nil
	}
	if lacks := p.Missing(); lacks != "" {
		return fmt.Errorf("the Claude account in %s: it has not %s", p.Folder, lacks)
	}
	account.LeaveKeys()
	if err := account.UsePaid(signIns(s.paidHere())); err != nil {
		return err
	}
	dir, err := account.Dir(p.Folder)
	if err == nil {
		_, err = account.UseForTasks(dir)
	}
	return err
}

// PlanUsage is the plan's usage the tasks of the computer called machine, kamar's server when empty, wait for: none
// when they go with an account paid by use, whatever the plan of the subscription they had before.
func (s *Server) PlanUsage(machine string) (agent.Usage, time.Time, error) {
	if s.paysByUse(machine) {
		return agent.Usage{}, s.now(), nil
	}
	return s.Store.Usage()
}

// tasksOn is the folder the tasks of machine, kamar's server when empty, run with from their next step.
func (s *Server) tasksOn(machine string) string {
	if next := s.tasksFolderFor(machine); next != nil {
		return *next
	}
	a, err := s.Store.MachineAccountsOf(machine)
	if err != nil {
		return ""
	}
	return a.Accounts.Tasks
}

func (s *Server) paysByUse(machine string) bool {
	a, err := s.Store.MachineAccountsOf(machine)
	return err == nil && s.byUse(a, s.tasksOn(machine))
}

// byUse says that what runs with the account in folder on the computer that said a is paid by use, as a sign-in with no
// plan is: one of kamar.yaml without its key runs nothing, and its tasks may go on with the subscription they had.
func (s *Server) byUse(a store.MachineAccounts, folder string) bool {
	if folder == "" {
		return false
	}
	if p := s.paidNamed(folder); p != nil {
		return p.Missing() == ""
	}
	return slices.ContainsFunc(a.Accounts.Known, func(k account.Known) bool { return account.SameDir(k.Folder, folder) && noPlan(k) })
}

// noPlan says that k is a sign-in to an account with no plan, by what Claude Code said last of it: it names none, and
// /usage gave none's usage.
func noPlan(k account.Known) bool {
	id := whose(k)
	return k.Kind == "" && id.SignedIn && id.Plan == "" && !k.Planned && !k.Unread
}

// PlanUnread says why no task can run on machine, kamar's server when empty, when claude -p no longer reads the
// subscription they go with there; empty otherwise.
func (s *Server) PlanUnread(machine string) string {
	a, err := s.Store.MachineAccountsOf(machine)
	if err != nil {
		return ""
	}
	folder := s.tasksOn(machine)
	if slices.ContainsFunc(a.Accounts.Known, func(k account.Known) bool { return account.SameDir(k.Folder, folder) && k.Unread }) {
		return account.PlanUnread
	}
	return ""
}

// leftUnread says that the tasks of machine, kamar's server when empty, go with an account that runs them while claude -p
// no longer reads a subscription there, which they may have been going with.
func (s *Server) leftUnread(machine string) bool {
	a, err := s.Store.MachineAccountsOf(machine)
	if err != nil || !slices.ContainsFunc(a.Accounts.Known, func(k account.Known) bool { return k.Unread }) {
		return false
	}
	folder := s.tasksOn(machine)
	return s.paysByUse(machine) || slices.ContainsFunc(a.Accounts.Known, func(k account.Known) bool {
		return account.SameDir(k.Folder, folder) && k.SignedIn && !k.Unread
	})
}

// doubtFor is how long kamar waits at most for a computer to read its accounts again.
const doubtFor = time.Minute

// doubt has machine get no new task until it says of its accounts again, as one that just said Claude Code is not signed
// in there reads them at once.
func (s *Server) doubt(machine string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doubts == nil {
		s.doubts = map[string]time.Time{}
	}
	s.doubts[machine] = s.now()
}

// doubted says whether machine is in doubt, and whether this process heard of it at all.
func (s *Server) doubted(machine string) (doubted, knows bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.doubts[machine]
	return ok && s.now().Sub(at) < doubtFor, ok
}

func (s *Server) undoubt(machine string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doubts == nil {
		s.doubts = map[string]time.Time{}
	}
	s.doubts[machine] = time.Time{}
}

// RequeueUnread has the tasks of machine, kamar's server when empty, that just ended as Claude Code said that nobody is
// signed in wait in the queue with the others, when what it meant is that claude -p no longer reads the subscription:
// the user has nothing to do in each of them. What each was to go on with and no agent heard, it goes on with, in the
// same words: how they start says what kamar had it fix. With another account there that runs them, they go on with
// that one.
func (s *Server) RequeueUnread(machine string) {
	s.requeuing.Lock()
	defer s.requeuing.Unlock()
	held := s.PlanUnread(machine) != ""
	if !held && !s.leftUnread(machine) {
		return
	}
	// One that ended before the reading before this one has its own story.
	ended, err := s.Store.FinishedSince(time.Now().Add(-account.ReadEvery))
	if err != nil {
		log.Printf("reading the tasks that wait for the Claude subscription: %v", err)
		return
	}
	for _, t := range ended {
		if !signedOut(t) || store.MachineKey(t.Machine) != store.MachineKey(machine) {
			continue
		}
		// With nothing to hold it, one that ends so again would never stop.
		if !held && s.now().Sub(s.requeued[t.ID]) < account.ReadEvery {
			continue
		}
		var r factory.Report
		whole, err := s.Store.Get(t.ID)
		if err == nil {
			err = json.Unmarshal(whole.Report, &r)
		}
		if err != nil {
			log.Printf("leaving task %s to the user: reading its report: %v", t.ID, err)
			continue
		}
		reply, report := store.SubscriptionBack, json.RawMessage(nil)
		if before, unheard := r.BeforeUnheard(); unheard != "" {
			reply = unheard
			if report, err = json.Marshal(before); err != nil {
				log.Printf("leaving task %s to the user: %v", t.ID, err)
				continue
			}
		}
		if err := s.Store.GoOnFrom(t.ID, reply, report); err != nil {
			log.Printf("leaving task %s to wait for the Claude subscription: %v", t.ID, err)
			continue
		}
		if !held {
			maps.DeleteFunc(s.requeued, func(_ string, at time.Time) bool { return s.now().Sub(at) >= account.ReadEvery })
			if s.requeued == nil {
				s.requeued = map[string]time.Time{}
			}
			s.requeued[t.ID] = s.now()
		}
	}
}

// signedOut says a task waits for the user as Claude Code said that nobody is signed in.
func signedOut(t store.Task) bool {
	return t.State == store.NeedsHuman && reason.Is(t.Error, reason.SignedOut)
}

// Unsettled says a task just ended as Claude Code said that nobody is signed in, and the computer that ran it has not
// said of its accounts since: it may go on by itself, as RequeueUnread has it. kamar serve knows it from the computers,
// and any other process, as kamar watch and kamar mcp, from what kamar serve keeps in the store.
func (s *Server) Unsettled(t store.Task) bool {
	if !signedOut(t) || s.now().Sub(t.Finished) >= doubtFor {
		return false
	}
	if t.Machine == "" && s.Accounts != nil {
		return s.Accounts.Unsure()
	}
	if doubted, knows := s.doubted(t.Machine); knows {
		return doubted
	}
	a, err := s.Store.MachineAccountsOf(t.Machine)
	if err != nil || a.Told.IsZero() {
		return false
	}
	// The store keeps whole seconds, and what the computer said in the one the task ended in may be from before.
	return !a.Told.After(t.Finished) || s.PlanUnread(t.Machine) != "" || s.leftUnread(t.Machine)
}

// OnceEnded is hears for OnFinish: it hears of a task that ended, but not of one that waits in the queue for claude -p to
// read the subscription, which kamar knows once the computer that ran it reads its accounts again. That takes seconds,
// and it waits for it a minute at most, or until stopping says kamar serve ends.
func (s *Server) OnceEnded(stopping func() bool, hears func(ctx context.Context, id string)) func(ctx context.Context, id string) {
	return func(ctx context.Context, id string) {
		t, err := s.Store.Get(id)
		if err == nil && signedOut(t) {
			for s.Unsettled(t) && ctx.Err() == nil && !stopping() {
				time.Sleep(100 * time.Millisecond)
			}
			s.RequeueUnread(t.Machine)
			// Once the user or kamar did something with it, that end is behind.
			if now, err := s.Store.Get(id); err == nil && (now.State != t.State || !now.Finished.Equal(t.Finished)) {
				return
			}
			if !stopping() && s.now().Sub(t.Finished) < doubtFor {
				// kamar watch and kamar mcp hear it now too, and not a minute later.
				if err := s.Store.AccountsAnswer(t.Machine, t.Finished); err != nil {
					log.Printf("task %s waits for the user: %v", id, err)
				}
			}
		}
		if err == nil && t.State == store.Queued {
			return
		}
		hears(ctx, id)
	}
}

// tellPlanUnread raises the alert that claude -p no longer reads the subscription of machine's tasks, or clears it.
func (s *Server) tellPlanUnread(machine string) error {
	key := store.AlertPlanUnread + ":" + machine
	why := s.PlanUnread(machine)
	if why == "" {
		_, err := s.Store.ClearAlert(key)
		return err
	}
	if was, err := s.Store.AlertOf(key); err != nil || was != nil {
		return err
	}
	now := s.now()
	return s.Store.RaiseAlert(store.Alert{Key: key, Kind: store.AlertPlanUnread, Name: machine, Machine: machine, Fix: "account", Why: why,
		Times: 1, Since: now, At: now})
}

// setPaidAccount keeps an account paid by use, an API key, Bedrock or Vertex, with its secrets in the vault, or forgets
// it. Nothing runs with it until the user chooses it for a computer, or it has no subscription and goes with
// account.MostRoom.
func (s *Server) setPaidAccount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		account.Paid
		Delete bool `json:"delete"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	in.Folder = strings.TrimSpace(in.Folder)
	var err error
	if in.Delete {
		err = s.forgetPaid(in.Folder)
	} else {
		err = s.keepPaid(in.Paid)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.paidChanged()
	reply(w, http.StatusOK, map[string]any{"folder": in.Folder})
}

func (s *Server) keepPaid(p account.Paid) error {
	if s.Config == nil || s.Vault == nil {
		return errors.New("this kamar keeps no secrets")
	}
	p.Region, p.Project, p.Profile = strings.TrimSpace(p.Region), strings.TrimSpace(p.Project), strings.TrimSpace(p.Profile)
	if err := p.Check(); err != nil {
		return err
	}
	if err := s.subscribedIn(p.Folder); err != nil {
		return err
	}
	given, off := map[string]string{}, []string{}
	for name, value := range p.Secrets {
		if !slices.Contains(account.SecretNames(p.Kind), name) {
			return fmt.Errorf("an account of kind %s has no secret %q", p.Kind, name)
		}
		if value = strings.TrimSpace(value); value != "" {
			given[name] = value
		} else {
			off = append(off, name)
		}
	}
	if p.Profile != "" && len(given) > 0 {
		return errors.New("give the account a key or an AWS profile, not both")
	}
	had := s.paidNamed(p.Folder)
	// Without new secrets, one already kept goes on with its own, but for those given empty, which it leaves, and for all
	// once it signs in with a profile.
	p.Secrets = given
	if had != nil && had.Kind == p.Kind && len(given) == 0 && p.Profile == "" {
		p.Secrets = maps.Clone(had.Secrets)
		for _, name := range off {
			delete(p.Secrets, name)
		}
	}
	if lacks := p.Missing(); lacks != "" {
		return fmt.Errorf("the account needs %s", lacks)
	}
	if had != nil {
		p.Folder = had.Folder
	}
	scope := paidScope(p.Folder)
	for _, name := range allSecretNames() {
		if value := p.Secrets[name]; value != "" {
			if err := s.Vault.Set(scope, name, value); err != nil {
				return err
			}
		} else if err := s.Vault.Delete(scope, name); err != nil {
			return err
		}
	}
	p.Secrets = nil
	return s.Config.Update(func(c *config.Config) error {
		ps := slices.Clone(c.ClaudeAccounts)
		if i := slices.IndexFunc(ps, func(q account.Paid) bool { return q.Folder == p.Folder }); i >= 0 {
			ps[i] = p
		} else {
			ps = append(ps, p)
		}
		c.ClaudeAccounts = ps
		return nil
	})
}

func allSecretNames() []string {
	var names []string
	for _, kind := range account.Kinds {
		names = append(names, account.SecretNames(kind)...)
	}
	return names
}

// subscribedIn is an error when a computer has a subscription signed in to in folder, which a key there would go over.
func (s *Server) subscribedIn(folder string) error {
	machines := []string{""}
	ms, err := s.Store.Machines()
	if err != nil {
		return err
	}
	for _, m := range ms {
		machines = append(machines, m.Name)
	}
	for _, m := range machines {
		a, err := s.Store.MachineAccountsOf(m)
		if err != nil {
			return err
		}
		for _, k := range a.Accounts.Known {
			if k.Kind == "" && k.SignedIn && account.SameDir(k.Folder, folder) {
				return fmt.Errorf("%s already holds the subscription of %s: give the account another folder", folder, k.Email)
			}
		}
	}
	return nil
}

func (s *Server) forgetPaid(folder string) error {
	p := s.paidNamed(folder)
	if p == nil {
		return fmt.Errorf("%s is no account with an API key, Bedrock or Vertex", folder)
	}
	if used, err := s.runsWith(p.Folder); err != nil {
		return err
	} else if used != "" {
		return fmt.Errorf("%s runs with it: choose another account there first", used)
	}
	for _, name := range allSecretNames() {
		if err := s.Vault.Delete(paidScope(p.Folder), name); err != nil {
			return err
		}
	}
	return s.Config.Update(func(c *config.Config) error {
		c.ClaudeAccounts = slices.DeleteFunc(slices.Clone(c.ClaudeAccounts), func(q account.Paid) bool { return q.Folder == p.Folder })
		return nil
	})
}

// runsWith is a computer whose tasks or conversations Settings have run with the account in folder, empty for none.
func (s *Server) runsWith(folder string) (string, error) {
	if f := s.tasksFolderFor(""); f != nil && account.SameDir(*f, folder) || account.SameDir(s.Config.Get().Chat.ClaudeConfig, folder) {
		return "kamar's server", nil
	}
	ms, err := s.Store.Machines()
	if err != nil {
		return "", err
	}
	for _, m := range ms {
		if f := s.tasksFolderFor(m.Name); f != nil && account.SameDir(*f, folder) {
			return m.Name, nil
		}
		if a, err := s.Store.ChatAccountOf(m.Name); err == nil && a.Folder != nil && account.SameDir(*a.Folder, folder) {
			return m.Name, nil
		}
	}
	return "", nil
}

// paidChanged has kamar's server and every computer go by the accounts as they are now.
func (s *Server) paidChanged() {
	if err := s.SettlePaid(); err != nil {
		log.Print(err)
	}
	if s.Accounts != nil {
		s.Accounts.SettleTasks(s.tasksFolderFor(""))
		s.Accounts.Wake()
	}
	if ms, err := s.Store.Machines(); err == nil {
		for _, m := range ms {
			s.wakeWorker(m.Device)
		}
	}
	s.Hub.Publish(Event{Type: "changed"})
}
