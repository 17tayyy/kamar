//go:build !webui

package web

import "io/fs"

func dist() fs.FS { return nil }
