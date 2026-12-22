package store

import (
	"encoding/json"
	"time"
)

// AfterMerge is what came into the base of a task's pull request in the days after it merged to mend it: the fixes that
// changed lines it wrote, and its reverts. Unmeasured says there is no telling, as when its base is no longer there.
type AfterMerge struct {
	Pull    string        `json:"pull"`
	Days    int           `json:"days"`
	Fixes   []LaterCommit `json:"fixes,omitempty"`
	Reverts []LaterCommit `json:"reverts,omitempty"`

	Unmeasured bool `json:"unmeasured,omitempty"`
}

// LaterCommit is a commit that came after a pull request merged.
type LaterCommit struct {
	SHA     string    `json:"sha"`
	Subject string    `json:"subject"`
	At      time.Time `json:"at"`
}

const afterMerge = "aftermerge:"

// SetAfterMerge keeps what came after the pull request of a task merged, one entry for each number of days measured.
func (s *Store) SetAfterMerge(task string, a []AfterMerge) error {
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return s.SetFlag(afterMerge+task, string(b))
}

// AfterMerges are what SetAfterMerge kept, by task.
func (s *Store) AfterMerges() (map[string][]AfterMerge, error) {
	raw, err := s.FlagsWith(afterMerge)
	if err != nil {
		return nil, err
	}
	out := map[string][]AfterMerge{}
	for task, v := range raw {
		var a []AfterMerge
		if json.Unmarshal([]byte(v), &a) == nil {
			out[task] = a
		}
	}
	return out, nil
}
