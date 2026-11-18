//go:build !linux

package factory

// stopProcessesIn is for Linux, where /proc says which processes work in a folder; elsewhere the agent stops what
// it started, as its prompt asks.
func stopProcessesIn(string, bool) []int { return nil }
