// Package notice reads the system notifications kamar worker writes on its output for the desktop app to show.
package notice

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"

	"github.com/17tayyy/kamar/app/shell"
)

// Prefix starts the line of a notification on kamar worker's output; the rest of the line is the notification as JSON.
const Prefix = "kamar-notice "

// Notice is a system notification kamar worker hands the app. Path is where in kamar what it is about is: none from a
// worker of before, or when it is not one of kamar's.
type Notice struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Key   string `json:"key"`
	Path  string `json:"path,omitempty"`
}

// Line is n as kamar worker writes it.
func Line(n Notice) string {
	b, _ := json.Marshal(n)
	return Prefix + string(b)
}

// Writer passes what it gets on to W and hands each notification's line to Show.
type Writer struct {
	W    io.Writer
	Show func(Notice)

	mu   sync.Mutex
	rest []byte
}

func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.rest = append(w.rest, p...)
	var shown []Notice
	for {
		i := bytes.IndexByte(w.rest, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimRight(string(w.rest[:i]), "\r")
		w.rest = w.rest[i+1:]
		if raw, ok := strings.CutPrefix(line, Prefix); ok {
			var n Notice
			if json.Unmarshal([]byte(raw), &n) == nil && n.Title != "" {
				if !shell.Own(n.Path) {
					n.Path = ""
				}
				shown = append(shown, n)
			}
		}
	}
	if len(w.rest) > 64<<10 {
		w.rest = nil
	}
	w.mu.Unlock()
	for _, n := range shown {
		w.Show(n)
	}
	return w.W.Write(p)
}
