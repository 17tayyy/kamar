package main

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"

	"github.com/17tayyy/kamar/app/selfupdate"
)

// workerMsg is what kamar's page asks of kamar worker here: its state, to have this computer run tasks with the
// token the server gave for it, or to stop.
type workerMsg struct {
	Action       string `json:"action"`
	Server       string `json:"server"`
	Token        string `json:"token"`
	Machine      string `json:"machine"`
	Slots        int    `json:"slots"`
	AccessID     string `json:"accessId"`
	AccessSecret string `json:"accessSecret"`
}

// workerState is what the page shows of it.
type workerState struct {
	Enabled  bool   `json:"enabled"`
	Machine  string `json:"machine"`
	Hostname string `json:"hostname"`
	Running  bool   `json:"running"`
	Problem  string `json:"problem,omitempty"`
}

var machineName = regexp.MustCompile(`^[\pL\pN][\pL\pN ._-]{0,39}$`)

// handleWorker does what the page asks and returns the state to show, saving the app's settings as it changes them.
func handleWorker(raw string, s *settings, w *worker) (workerState, error) {
	var m workerMsg
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return stateOf(s, w), err
	}
	var err error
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
			if err = writeWorkerConfig(s.Server, m.Token, m.Machine, slots, id, secret); err == nil {
				err = installKamar(s.Server, m.Token, id, secret)
			}
			if err == nil {
				s.Worker, s.Machine = true, m.Machine
				err = s.save()
				go w.start()
			}
		}
	case "disable":
		s.Worker = false
		err = s.save()
		go w.stop()
	default:
		err = errors.New("the app does not know " + m.Action)
	}
	return stateOf(s, w), err
}

func stateOf(s *settings, w *worker) workerState {
	host, _ := os.Hostname()
	running, problem := w.state()
	return workerState{Enabled: s.Worker, Machine: s.Machine, Hostname: host, Running: running, Problem: problem}
}
