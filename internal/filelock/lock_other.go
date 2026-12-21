//go:build !unix

package filelock

// Lock locks nothing where there is no flock.
func Lock(string) (func(), error) { return func() {}, nil }
