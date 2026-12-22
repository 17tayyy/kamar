package main

import "time"

// The deadlines of an update of kamar on this computer. Each has to be longer than the one before: the worker waits
// for another update for longer than one may take, and a lock counts as left behind only once nobody can hold it or
// wait for it anymore.
const (
	// updateLimit is the longest kamar worker update takes.
	updateLimit = 10 * time.Minute
	// lockWait is how long the worker waits for another update of kamar on this computer before trying again later.
	lockWait = 11 * time.Minute
	// lockStale is how old the lock of an update is when the update that took it must have died.
	lockStale = 15 * time.Minute
)
