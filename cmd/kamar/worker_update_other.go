//go:build !unix

package main

import (
	"context"
	"errors"

	"github.com/17tayyy/kamar/internal/remote"
)

func selfUpdate(remote.Client, func(), func()) func(ctx context.Context, version string) error {
	return nil
}

func replaceSelf(context.Context, remote.Client, string) (string, error) {
	return "", errors.New("kamar updates itself only on Linux and macOS")
}
