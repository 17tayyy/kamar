//go:build !linux && !darwin && !windows

package disk

import "errors"

func of(string) (Space, error) { return Space{}, errors.ErrUnsupported }

// Same says whether two folders are on the same disk.
func Same(string, string) (bool, error) { return false, errors.ErrUnsupported }
