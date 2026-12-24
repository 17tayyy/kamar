package settings

import (
	"encoding/json"

	"github.com/17tayyy/kamar/internal/config"
)

// Keeper saves kamar's own settings, for the apps and the agents alike, and does what a change of them brings with it.
type Keeper struct {
	Live    *config.Live
	Machine Machines
	// Decide, when set, answers the decisions of pull requests that waited for the user once they are kamar's to answer.
	Decide func()
	// Reindex, when set, writes the indexes of the brain's shelves again once their size, in bytes, is another.
	Reindex func(size int)
}

// Save keeps a change of several settings.
func (k Keeper) Save(in Change) error {
	return k.then(func() error { return Save(k.Live, in, k.Machine) })
}

// Set gives one setting its new value, and says what it was and is.
func (k Keeper) Set(key string, value json.RawMessage) (before, after any, err error) {
	err = k.then(func() (err error) {
		before, after, err = Set(k.Live, key, value, k.Machine)
		return err
	})
	return before, after, err
}

func (k Keeper) then(save func() error) error {
	was := k.Live.Get()
	if err := save(); err != nil {
		return err
	}
	now := k.Live.Get()
	if k.Decide != nil && was.PullDecisions.Decide() != config.DecideRecommended && now.PullDecisions.Decide() == config.DecideRecommended {
		k.Decide()
	}
	if size := now.Brain.IndexBytes(); k.Reindex != nil && size != was.Brain.IndexBytes() {
		k.Reindex(size)
	}
	return nil
}
