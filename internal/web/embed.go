//go:build webui

package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist all:next
var files embed.FS

func dist() fs.FS { return built("dist") }

func next() fs.FS { return built("next") }

func built(folder string) fs.FS {
	sub, err := fs.Sub(files, folder)
	if err != nil {
		return nil
	}
	return sub
}
