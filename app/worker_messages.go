package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/17tayyy/kamar/app/keeper"
	"github.com/17tayyy/kamar/app/selfupdate"
)

// workerMsg is what kamar's page asks of kamar worker here: its state, to have this computer run tasks with the
// token the server gave for it, or to stop.
type workerMsg struct {
	Action  string `json:"action"`
	Server  string `json:"server"`
	Token   string `json:"token"`
	Machine string `json:"machine"`
	Slots   int    `json:"slots"`
	// KeepSlots leaves how many tasks at once this computer's worker.yaml says, and Slots is only for one that says none.
	KeepSlots    bool   `json:"keepSlots"`
	AccessID     string `json:"accessId"`
	AccessSecret string `json:"accessSecret"`
	// Force stops kamar worker even when it runs tasks, which end cancelled.
	Force bool `json:"force"`
}

// workerState is what the page shows of it.
type workerState struct {
	Enabled  bool   `json:"enabled"`
	Machine  string `json:"machine"`
	Hostname string `json:"hostname"`
	Running  bool   `json:"running"`
	Problem  string `json:"problem,omitempty"`
	// Tasks is how many tasks stopping it would cancel, when the page asked to stop it and it runs some; -1 when it
	// runs and cannot say.
	Tasks int `json:"tasks,omitempty"`
	// Updating says the app updates itself once kamar worker finishes the UpdateWaits tasks it runs, and stops; -1
	// when kamar worker has not yet taken the ask to.
	Updating    bool `json:"updating,omitempty"`
	UpdateWaits int  `json:"updateWaits,omitempty"`
}

var machineName = regexp.MustCompile(`^[\pL\pN][\pL\pN ._-]{0,39}$`)

// handleWorker does what the page asks and returns the state to show, saving the app's settings as it changes them.
// Asked to stop kamar worker while it runs tasks, it does not unless forced, and says how many.
func handleWorker(raw string, s *settings, w *keeper.Keeper) (workerState, error) {
	var m workerMsg
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return stateOf(s, w), err
	}
	var err error
	busy := 0
	switch m.Action {
	case "status":
	case "enable":
		m.Machine = strings.TrimSpace(m.Machine)
		switch {
		case !selfupdate.FromServer(m.Server, "", s.Server):
			err = errors.New("the computer may only run tasks for the server the app shows")
		case !machineName.MatchString(m.Machine):
			err = errors.New("name the computer with letters, digits, spaces, dots, dashes or underscores, up to 40")
		case !strings.HasPrefix(m.Token, "kamar_"):
			err = errors.New("the server gave no token for this computer")
		default:
			slots := min(max(m.Slots, 1), 16)
			id, secret := strings.TrimSpace(m.AccessID), strings.TrimSpace(m.AccessSecret)
			if err = writeWorkerConfig(s.Server, m.Token, m.Machine, slots, m.KeepSlots, id, secret); err == nil {
				err = installKamar(s.Server, m.Token, id, secret)
			}
			if err == nil {
				s.Worker, s.Machine = true, m.Machine
				err = s.save()
				go w.Renew()
			}
		}
	case "disable":
		if err = w.Stop(m.Force); errors.Is(err, keeper.ErrAlone) {
			s.Worker = false
			if serr := s.save(); serr != nil {
				err = serr
				break
			}
			err = fmt.Errorf("%w: it runs tasks while WSL is on, until you stop it there, with systemctl --user disable --now kamar-worker when it is a service", err)
			break
		}
		if err != nil {
			var b keeper.Busy
			if errors.As(err, &b) {
				busy = b.Tasks
				if b.Unknown {
					busy = -1
				}
			}
			break
		}
		s.Worker = false
		err = s.save()
	default:
		err = errors.New("the app does not know " + m.Action)
	}
	st := stateOf(s, w)
	st.Tasks = busy
	return st, err
}

func stateOf(s *settings, w *keeper.Keeper) workerState {
	host, _ := os.Hostname()
	running, problem, draining, waiting := w.State()
	st := workerState{Enabled: s.Worker, Machine: s.Machine, Hostname: host, Running: running, Problem: problem}
	if draining {
		st.Updating, st.UpdateWaits = true, waiting
	}
	return st
}
