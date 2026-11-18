package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// workerState is what kamar worker running on this computer says of itself, for the desktop app to read: its pid,
// the tasks it runs, and whether it is stopping once they end.
type workerState struct {
	PID      int      `json:"pid"`
	Tasks    []string `json:"tasks"`
	Draining bool     `json:"draining"`
}

// workerReport is what kamar worker state and kamar worker drain print: whether kamar worker runs here, how many tasks
// it runs and whether it is stopping once they end.
type workerReport struct {
	Running  bool `json:"running"`
	Tasks    int  `json:"tasks"`
	Draining bool `json:"draining"`
}

func workerStateFile() (string, error) {
	dir, err := brainStateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "worker.json"), nil
}

func (s workerState) save() error {
	path, err := workerStateFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if s.Tasks == nil {
		s.Tasks = []string{}
	}
	data, _ := json.Marshal(s)
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// forgetWorkerState removes the state of this process, and leaves another's.
func forgetWorkerState() {
	if s, ok := readWorkerState(); ok && s.PID == os.Getpid() {
		if path, err := workerStateFile(); err == nil {
			_ = os.Remove(path)
		}
	}
}

// readWorkerState reads the state of the kamar worker running on this computer, and says whether one runs.
func readWorkerState() (workerState, bool) {
	var s workerState
	path, err := workerStateFile()
	if err != nil {
		return s, false
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &s) != nil || s.PID <= 0 {
		return s, false
	}
	return s, alive(s.PID)
}

func (s workerState) report(running bool) workerReport {
	if !running {
		return workerReport{}
	}
	return workerReport{Running: true, Tasks: len(s.Tasks), Draining: s.Draining}
}

func printWorkerReport(cmd *cobra.Command, r workerReport) error {
	data, _ := json.Marshal(r)
	_, err := fmt.Fprintln(cmd.OutOrStdout(), string(data))
	return err
}

// newWorkerStateCmd says, for the desktop app, whether kamar worker runs here and how many tasks it runs.
func newWorkerStateCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "state",
		Short:  "Say whether kamar worker runs on this computer, and how many tasks it runs",
		Args:   cobra.NoArgs,
		Hidden: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, running := readWorkerState()
			return printWorkerReport(cmd, s.report(running))
		},
	}
}

// newWorkerDrainCmd has kamar worker running here take no new tasks and stop once those it runs end, as the desktop
// app asks before it updates itself, and says how many it waits for.
func newWorkerDrainCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "drain",
		Short:  "Have kamar worker on this computer take no new tasks, and stop once those it runs end",
		Args:   cobra.NoArgs,
		Hidden: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, running := readWorkerState()
			if !running {
				return printWorkerReport(cmd, workerReport{})
			}
			if err := askToDrain(s.PID); err != nil {
				if errors.Is(err, os.ErrProcessDone) {
					return printWorkerReport(cmd, workerReport{})
				}
				return fmt.Errorf("asking kamar worker to stop once its tasks end: %w", err)
			}
			r := s.report(true)
			r.Draining = true
			return printWorkerReport(cmd, r)
		},
	}
}
