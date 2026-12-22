package factory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// setupFailed is how the setup of a worktree being made ready keeps failing on this computer, whatever the commit. It is
// kept on disk, as kamar starts again more often than a base moves: Times in a row since Since, the last one At, on
// Commit, with Why. Told says kamar's server raised its alert.
type setupFailed struct {
	Source  string    `json:"source"`
	Base    string    `json:"base,omitempty"`
	Setup   string    `json:"setup"`
	Secrets string    `json:"secrets,omitempty"`
	Commit  string    `json:"commit"`
	Why     string    `json:"why"`
	Times   int       `json:"times"`
	Since   time.Time `json:"since"`
	At      time.Time `json:"at"`
	Told    bool      `json:"told,omitempty"`
}

// failedWait is how long a setup that failed waits to be tried again on the same commit: what failed may be a network.
const failedWait = 30 * time.Minute

const failedExt = ".failed"

func failedFile(data string, rr ReadyRepo) string {
	return strings.TrimSuffix(readyFile(data, rr.Source, rr.Base), ".json") + failedExt
}

// setupFailedOf is how the setup of rr failed here, zero when it did not or it was with another command or secrets.
func (f Factory) setupFailedOf(rr ReadyRepo) setupFailed {
	var sf setupFailed
	data, err := os.ReadFile(failedFile(f.Data, rr))
	if err != nil || json.Unmarshal(data, &sf) != nil || sf.Setup != rr.Setup || sf.Secrets != secretsDigest(rr.Secrets, rr.Hosted) {
		return setupFailed{}
	}
	return sf
}

func (sf setupFailed) save(file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(sf)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".tmp", file)
}

// due says whether it failed so many times in a row that kamar stops trying it. With its alert up already, as after
// the user changed the command, once more is enough.
func (sf setupFailed) due(stopped bool) bool {
	most := store.DefaultStreak()
	return sf.Times > 0 && (stopped || sf.Times >= most.Times && sf.At.Sub(sf.Since) >= most.For)
}

// SetupReport is what a computer tells kamar's server of the setup of the worktrees it keeps ready for Source: that it
// goes well, or that it failed Times in a row since Since, the last one with Why, and is tried no more.
type SetupReport struct {
	Source string    `json:"source"`
	OK     bool      `json:"ok"`
	Why    string    `json:"why,omitempty"`
	Times  int       `json:"times,omitempty"`
	Since  time.Time `json:"since,omitzero"`
}

// tellSetup tells kamar's server of a setup that stops being tried, and of one with an alert up that went well here
// since, went saying that kamar looked with no error now.
func (f Factory) tellSetup(ctx context.Context, rr ReadyRepo, went bool, tell func(context.Context, SetupReport) error) error {
	sf := f.setupFailedOf(rr)
	_, none := os.Stat(failedFile(f.Data, rr))
	switch {
	case errors.Is(none, os.ErrNotExist) && rr.Stopped && went:
		return tell(ctx, SetupReport{Source: rr.Source, OK: true})
	case !sf.Told && sf.due(rr.Stopped):
		if err := tell(ctx, SetupReport{Source: rr.Source, Why: sf.Why, Times: sf.Times, Since: sf.Since}); err != nil {
			return err
		}
		sf.Told = true
		return sf.save(failedFile(f.Data, rr))
	}
	return nil
}
