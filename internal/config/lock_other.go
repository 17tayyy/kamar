//go:build !unix

package config

// Lock holds nothing here: these systems have no such lock.
func Lock(string) (func(), error) { return func() {}, nil }
