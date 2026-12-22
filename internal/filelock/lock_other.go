//go:build !unix

package filelock

// Lock locks nothing where there is no flock.
func Lock(string) (func(), error) { return func() {}, nil }

// Share shares nothing where there is no flock.
func Share(string) (func(), error) { return func() {}, nil }

// Unshared runs do, as nobody has a lock where there is no flock.
func Unshared(_ string, do func()) bool {
	do()
	return true
}
