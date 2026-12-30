package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
)

// workerState is what kamar worker running on this computer says of itself, for the desktop app to read: its pid,
// the tasks it runs, whether it is stopping once they end, and whether it holds the lock of lockWorker.
type workerState struct {
	PID      int      `json:"pid"`
	Tasks    []string `json:"tasks"`
	Draining bool     `json:"draining"`
	Locked   bool     `json:"locked"`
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

func workerLockFile() (string, error) {
	dir, err := brainStateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "worker.lock"), nil
}

// onlyWorker makes this process the kamar worker of this computer until unlock, and fails when another runs here:
// both would claim with the same token, and the server would hand the second the tasks the first runs. locked is false
// where there can be no lock, and why says the reason.
func onlyWorker() (unlock func(), locked bool, why string, err error) {
	// Whoever asks whether kamar worker runs holds the lock for a moment.
	for try := 0; ; try++ {
		unlock, ok, err := lockWorker()
		switch {
		case ok:
			return unlock, true, "", nil
		case err != nil:
			return func() {}, false, err.Error(), nil
		case try < 5:
			time.Sleep(100 * time.Millisecond)
			continue
		}
		s, _ := readWorkerState()
		return nil, false, "", fmt.Errorf("kamar worker runs here already (process %d), and one is enough: two would run the same tasks", s.PID)
	}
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

// dropWorkerState removes the state another kamar worker left, for the one that holds the lock: until it says its own,
// the pid there may be of any program.
func dropWorkerState() {
	if path, err := workerStateFile(); err == nil {
		_ = os.Remove(path)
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
	// Once the computer restarts, the pid of a kamar worker that was killed may be another program's: the lock is not.
	return s, alive(s.PID) && (!s.Locked || workerLocked())
}

// tookOver says this kamar worker goes on in the process of the one before, as after an update: that one left its state.
func tookOver() bool {
	s, _ := readWorkerState()
	return s.PID == os.Getpid()
}

// workerStarting says whether a kamar worker started here and has yet to say its state: it holds the lock already.
func workerStarting() bool {
	_, running := readWorkerState()
	return !running && workerLocked()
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
			if workerStarting() {
				return printWorkerReport(cmd, workerReport{Running: true})
			}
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
			if workerStarting() {
				return errors.New("kamar worker is starting, and cannot be asked to stop yet")
			}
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

// workerLook is how often kamar worker wait looks whether kamar worker still runs.
var workerLook = 2 * time.Second

// newWorkerWaitCmd ends once the kamar worker running here does, for the desktop app: Windows turns WSL off when no
// program it started runs there, and kamar worker with it when a service runs it. One that a service starts in its place
// is another, with another pid; the one that updates itself keeps its own.
func newWorkerWaitCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "wait",
		Short:  "Wait for kamar worker on this computer to end, for as long as the input is open",
		Args:   cobra.NoArgs,
		Hidden: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			closed := make(chan struct{})
			go func() {
				_, _ = io.Copy(io.Discard, cmd.InOrStdin())
				close(closed)
			}()
			for pid, gone := 0, 0; ; {
				s, running := readWorkerState()
				switch {
				case pid != 0 && (!alive(pid) || running && s.PID != pid):
					return nil
				case running:
					pid, gone = s.PID, 0
				case workerLocked():
					gone = 0
				default:
					// As kamar worker updates itself, the new one takes the lock a moment later.
					if gone++; gone == 2 {
						return nil
					}
				}
				select {
				case <-closed:
					return errors.New("whoever waited for kamar worker to end is gone")
				case <-cmd.Context().Done():
					return cmd.Context().Err()
				case <-time.After(workerLook):
				}
			}
		},
	}
}
