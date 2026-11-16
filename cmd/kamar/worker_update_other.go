//go:build !unix

package main

import (
	"context"

	"github.com/17tayyy/kamar/internal/remote"
)

func selfUpdate(remote.Client) func(ctx context.Context, version string) error { return nil }
