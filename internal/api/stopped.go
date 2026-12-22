package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// What the user can do about what kamar stopped, as the alerts say it: the codes the app turns into words.
const (
	fixSetup  = "setup"
	fixClaude = "claude"
)

func setupAlert(machine, source string) string {
	return store.AlertSetup + ":" + store.MachineKey(machine) + ":" + source
}

func usageAlert(machine, folder string) string {
	return store.AlertPlanUsage + ":" + store.MachineKey(machine) + ":" + folder
}

// machineShown is what an alert calls a computer, empty for kamar's server.
func machineShown(machine string) string {
	if machine == store.ServerMachine {
		return ""
	}
	return machine
}

// alertsOn are the alerts of a kind up on the computer called machine, kamar's server when empty.
func (s *Server) alertsOn(machine, kind string) ([]store.Alert, error) {
	all, err := s.Store.Alerts()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(a store.Alert) bool { return a.Kind != kind || a.Machine != machineShown(machine) }), nil
}

// setupsStopped are the repositories whose setup is tried no more on the computer called machine, with their alerts.
func (s *Server) setupsStopped(machine string) (map[string]string, error) {
	up, err := s.alertsOn(machine, store.AlertSetup)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, a := range up {
		out[a.Source] = a.Key
	}
	return out, nil
}

// KeepSetup takes what the computer called machine, or kamar's server as store.ServerMachine, says of the setup of a
// worktree it keeps ready: one it stopped trying raises its alert, and one that goes well clears it.
func (s *Server) KeepSetup(ctx context.Context, machine string, r factory.SetupReport) error {
	key := setupAlert(machine, r.Source)
	if r.OK {
		_, err := s.Store.ClearAlert(key)
		return err
	}
	name := repoName(ctx, r.Source)
	return s.Store.RaiseAlert(store.Alert{Key: key, Kind: store.AlertSetup, Name: name, Repo: name, Source: r.Source,
		Machine: machineShown(machine), Fix: fixSetup, Why: clip(r.Why, 1000), Times: r.Times, Since: r.Since, At: s.now()})
}

// workSetup takes what a computer says of the setup of a worktree it keeps ready.
func (s *Server) workSetup(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	var in factory.SetupReport
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if _, ok := s.repoNamed(in.Source); !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("%q is not one of kamar's repositories", in.Source))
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
	if err := s.KeepSetup(r.Context(), machine, in); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{})
}

// UsageUnread counts that Claude Code's /usage said, of the plan of the account in folder on the computer called machine,
// kamar's server when empty, what kamar cannot read, and says whether its alert is up: it is no longer asked for.
func (s *Server) UsageUnread(machine, folder, said string) (bool, error) {
	key := usageAlert(machine, folder)
	if a, err := s.Store.AlertOf(key); err != nil || a != nil {
		return a != nil, err
	}
	now := s.now()
	times, since, due := s.usageStreak().Fail(key, now)
	if !due {
		return false, nil
	}
	s.usageStreak().Clear(key)
	return true, s.Store.RaiseAlert(store.Alert{Key: key, Kind: store.AlertPlanUsage, Name: folder, Machine: machineShown(machine),
		Fix: fixClaude, Why: clip(said, 1000), Times: times, Since: since, At: now})
}

// UsageStopped are the folders of the accounts of the computer called machine, kamar's server when empty, whose plan's
// usage is not asked for until the user tries it again.
func (s *Server) UsageStopped(machine string) ([]string, error) {
	up, err := s.alertsOn(machine, store.AlertPlanUsage)
	out := []string{}
	for _, a := range up {
		out = append(out, a.Name)
	}
	return out, err
}

// UsageBlind says whether kamar can no longer read the plan's usage of the account of the server's tasks.
func (s *Server) UsageBlind() bool {
	a, err := s.Store.AlertOf(usageAlert("", account.TasksFolder()))
	return err == nil && a != nil
}

// ReadUsage asks Claude Code with r where the plan of the server's tasks stands, from dir. Once its /usage raises its
// alert, as kamar cannot read it, no run is spent on finding it out another way.
func (s *Server) ReadUsage(ctx context.Context, r agent.Runner, dir string) (agent.Usage, agent.Result, error) {
	r.Unread = func(said string) bool {
		stopped, err := s.UsageUnread("", account.TasksFolder(), said)
		return err == nil && !stopped
	}
	return r.ReadUsage(ctx, dir)
}

// planReadings raises the alert of each account whose plan's usage the computer called machine cannot read time and
// again, and clears that of each it read, or no longer has; one it could not tell whose it is, as when it was busy, keeps
// its own.
func (s *Server) planReadings(machine string, r account.Report) error {
	for _, u := range r.Unread {
		if _, err := s.UsageUnread(machine, u.Folder, u.Said); err != nil {
			return err
		}
	}
	gone := func(folder string) bool {
		i := slices.IndexFunc(r.Accounts.Known, func(k account.Known) bool { return k.Folder == folder })
		if i < 0 {
			return true
		}
		k := r.Accounts.Known[i]
		// One claude -p no longer reads has the alert of that instead.
		return k.Usage != nil || k.Unread || !k.SignedIn && k.Problem == ""
	}
	for _, k := range r.Accounts.Known {
		if k.Usage != nil {
			s.usageStreak().Clear(usageAlert(machine, k.Folder))
		}
	}
	stopped, err := s.UsageStopped(machine)
	if err != nil {
		return err
	}
	for _, folder := range stopped {
		if gone(folder) {
			if _, err := s.Store.ClearAlert(usageAlert(machine, folder)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Server) usageStreak() *store.Streak {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.UsageStreak == nil {
		s.UsageStreak = store.DefaultStreak()
	}
	return s.UsageStreak
}
