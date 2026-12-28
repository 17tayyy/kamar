package api

import (
	"net/http"
	"slices"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// Each computer polls kamar's server for the Claude accounts Settings name for it and what to do about signing in to
// them, at /api/worker/chats/poll. The address and the fields keep their names from when kamar's app had
// conversations, for the kamar workers that have not updated yet.

// takesAccount is what a computer's kamar worker says it takes when it goes by the account Settings name for its Remote
// Control, and signs in to one.
const takesAccount = "account"

// wakeWorker has the poll of the paired device answered at once with what is new for its computer.
func (s *Server) wakeWorker(device string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.workerWake[device]; ok {
		close(c)
		delete(s.workerWake, device)
	}
}

// workerWoken closes once wakeWorker has something for the paired device.
func (s *Server) workerWoken(device string) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.workerWake == nil {
		s.workerWake = map[string]chan struct{}{}
	}
	c, ok := s.workerWake[device]
	if !ok {
		c = make(chan struct{})
		s.workerWake[device] = c
	}
	return c
}

// deviceTakes says whether the kamar worker of the paired device said it takes what, such as say.
func (s *Server) deviceTakes(device, what string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.workerTakes[device], what)
}

// closeAgain is how long the kamar worker of before has to close a conversation until it is told again.
const closeAgain = 10 * time.Second

// chatClose tells a kamar worker of before to close a conversation of kamar's app it still runs, which are gone. It names
// no repository, so the worker leaves the conversation's worktree where it is.
type chatClose struct {
	Chat string `json:"chat"`
	Kind string `json:"kind"`
}

// toClose are the conversations the paired device says still run there that it is to close now.
func (s *Server) toClose(device string, running []string) []chatClose {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	was, told := s.closing[device], map[string]time.Time{}
	var out []chatClose
	for _, id := range running {
		if told[id] = was[id]; now.Sub(was[id]) >= closeAgain {
			told[id] = now
			out = append(out, chatClose{Chat: id, Kind: "close"})
		}
	}
	if s.closing == nil {
		s.closing = map[string]map[string]time.Time{}
	}
	if s.closing[device] = told; len(told) == 0 {
		delete(s.closing, device)
	}
	return out
}

// pollWorker tells a computer the folders of the Claude accounts Settings name for its Remote Control and its tasks, what
// to do about signing in, where GitHub is, and which conversations of before to close, waiting up to the seconds it asks
// for something new. When kamar cannot tell a folder it answers with an error: a kamar worker takes an answer without the
// folder of its tasks as word to go back to the account it started with.
func (s *Server) pollWorker(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	var in struct {
		// Running are the conversations of kamar's app that a kamar worker of before still runs.
		Running []string `json:"running"`
		Wait    int      `json:"wait"`
		// Takes says what the computer's kamar worker takes besides what every one does, such as account.
		Takes []string `json:"takes"`
		// AccountFolder is the folder of the account of its Remote Control it last heard Settings name, and TasksFolder
		// that of its tasks.
		AccountFolder *string `json:"account_folder"`
		TasksFolder   *string `json:"tasks_folder"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	if s.workerTakes == nil {
		s.workerTakes = map[string][]string{}
	}
	s.workerTakes[d.ID] = in.Takes
	s.mu.Unlock()
	closes := s.toClose(d.ID, in.Running)
	deadline := time.Now().Add(time.Duration(min(max(in.Wait, 0), 25)) * time.Second)
	for {
		woken := s.workerWoken(d.ID)
		folder, tasks, err := s.foldersFor(d.ID)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		var orders []account.Order
		moved := false
		if slices.Contains(in.Takes, takesAccount) {
			orders, moved = s.takeOrders(d.ID), !sameFolder(folder, in.AccountFolder)
		}
		if slices.Contains(in.Takes, takesTasks) {
			moved = moved || !sameFolder(tasks, in.TasksFolder)
		}
		if len(closes) > 0 || len(orders) > 0 || moved || !time.Now().Before(deadline) {
			reply(w, http.StatusOK, map[string]any{"commands": closes, "account_folder": folder, "account_orders": orders, "tasks_folder": tasks,
				"github_at": config.GitHubNow()})
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-woken:
		case <-time.After(time.Until(deadline)):
		}
	}
}

// foldersFor are the folders Settings name for Remote Control and for the tasks of the paired device's computer, each
// nil when they name none.
func (s *Server) foldersFor(device string) (remote, tasks *string, err error) {
	machine, err := s.machineOf(device)
	if err != nil || machine == "" {
		return nil, nil, err
	}
	a, err := s.Store.ChatAccountOf(machine)
	if err != nil {
		return nil, nil, err
	}
	tasks, err = s.tasksFolder(machine)
	return a.Folder, tasks, err
}
