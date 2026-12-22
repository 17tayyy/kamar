package queue

import (
	"encoding/json"

	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/store"
)

// limitsFlag is the flag of the store that keeps the limits of the plan the worker of kamar serve runs with.
const limitsFlag = "plan_limits"

// KeepLimits keeps in the store the share of each window of the plan at which kamar serve starts no new task, for the
// kamar mcp of the same computer, a process of its own, to say.
func KeepLimits(s *store.Store, l plan.Limits) error {
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if was, _, err := s.Flag(limitsFlag); err == nil && was == string(data) {
		return nil
	}
	return s.SetFlag(limitsFlag, string(data))
}

// KeptLimits are the limits the last kamar serve on the store ran with, or those it starts with unless told otherwise.
func KeptLimits(s *store.Store) plan.Limits {
	l := plan.Limits{}
	if data, _, err := s.Flag(limitsFlag); err == nil && json.Unmarshal([]byte(data), &l) == nil {
		return l
	}
	return plan.Limits{FiveHour: plan.DefaultPause / 100.0, SevenDay: plan.DefaultPause / 100.0}
}
