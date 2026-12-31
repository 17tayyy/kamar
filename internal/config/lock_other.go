//go:build !unix

package config

import "errors"

// Lock holds nothing here: these systems have no such lock.
func Lock(string) (func(), error) { return func() {}, nil }

// Share holds nothing here either.
func Share(string) (func(), error) { return func() {}, nil }

// TryLock fails here, as nothing says who holds the file.
func TryLock(string) (func(), error) { return nil, errors.ErrUnsupported }
