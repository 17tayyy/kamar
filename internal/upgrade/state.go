package upgrade

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// State is what kamar keeps of its updates in update.json, in its data folder, apart from its database, so that a
// kamar that cannot open the database still reads it.
type State struct {
	// Trying is the version just installed, until it has served for a while.
	Trying *Attempt `json:"trying,omitempty"`
	// Installed is the last version kamar installed on its own and saw serve, From the one before it.
	Installed   string    `json:"installed,omitempty"`
	From        string    `json:"from,omitempty"`
	InstalledAt time.Time `json:"installed_at,omitzero"`
	// Failed are the versions that did not start, and why: kamar never installs them again.
	Failed map[string]string `json:"failed,omitempty"`
	// Problem is what went wrong last, if anything did since the last good update.
	Problem   string    `json:"problem,omitempty"`
	ProblemAt time.Time `json:"problem_at,omitzero"`
	// Held is why kamar's server starts nothing of its own, which it left so for the restart into a new version, until
	// that serves.
	Held string `json:"held,omitempty"`
	// Paused is why a kamar before this one paused the whole queue to update itself, while it stays paused for that.
	Paused string `json:"paused,omitempty"`
}

// Attempt is a version kamar installed and runs on trial.
type Attempt struct {
	Version  string    `json:"version"`
	Commit   string    `json:"commit"`
	Previous string    `json:"previous"`
	At       time.Time `json:"at"`
	// Starts is how many times it has started.
	Starts  int  `json:"starts"`
	Serving bool `json:"serving,omitempty"`
	// Served says it answered once while on trial; Failures is how many starts in a row it failed since it last did.
	Served   bool `json:"served,omitempty"`
	Failures int  `json:"failures,omitempty"`
	// Aside says that it waits as Exe.next for its watcher to put it in place, where the version before is meanwhile.
	Aside bool `json:"aside,omitempty"`
}

func statePath(data string) string { return filepath.Join(data, "update.json") }

func loadState(data string) (State, error) {
	var s State
	b, err := os.ReadFile(statePath(data))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

func saveState(data string, s State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := statePath(data) + ".new"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, statePath(data))
}
