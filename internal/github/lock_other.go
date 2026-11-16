//go:build !unix

package github

func lock(string) (func(), error) { return func() {}, nil }
