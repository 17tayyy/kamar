//go:build desktop

package desktop

import (
	_ "embed"
	"strings"
)

//go:embed Kamar.exe
var windowsApp []byte

//go:embed version.txt
var versionFile string

var windowsVersion = strings.TrimSpace(versionFile)
