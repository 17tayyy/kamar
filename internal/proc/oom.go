package proc

import "sync/atomic"

var oomScore atomic.Pointer[func() int]

// SetOOMScore has every process Start starts from now on, and all it starts, run with the oom_score_adj score gives
// when it starts, from 1 to 1000, so that when memory runs out the kernel kills them before the kamar that started
// them; 0, or no score, leaves them as they are. Only Linux has it.
func SetOOMScore(score func() int) { oomScore.Store(&score) }

func oomScoreNow() int {
	f := oomScore.Load()
	if f == nil || *f == nil {
		return 0
	}
	return min(max((*f)(), 0), 1000)
}
