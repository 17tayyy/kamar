//go:build !webui

package web

import "io/fs"

func dist() fs.FS { return nil }

func next() fs.FS { return nil }
