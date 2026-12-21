package account

import "sync"

// StartOver has the next UsePaid look for the keys a kamar before left, as the first one of a kamar does.
func StartOver() {
	paidMu.Lock()
	defer paidMu.Unlock()
	sweepKeys = sync.Once{}
	paid = map[string]Paid{}
	clear(oldKeys)
}
