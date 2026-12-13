package main

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/17tayyy/kamar/internal/notifier"
	"github.com/17tayyy/kamar/internal/remote"
)

// showNotices shows on this computer, once each, the system notifications kamar's server sends while it runs, with the
// notifier in KAMAR_NOTIFIER, else the one of Settings, else the system's own.
func showNotices(ctx context.Context, c remote.Client, say func(string)) {
	local := os.Getenv("KAMAR_NOTIFIER")
	seen := map[string]bool{}
	for ctx.Err() == nil {
		_ = c.EventsData(ctx, func(kind string, data json.RawMessage) {
			if kind != "desktop" {
				return
			}
			var n struct{ Title, Body, Key, Command string }
			if json.Unmarshal(data, &n) != nil || n.Title == "" || seen[n.Key] {
				return
			}
			if len(seen) > 500 {
				clear(seen)
			}
			seen[n.Key] = true
			command := n.Command
			if local != "" {
				command = local
			}
			if err := notifier.Show(ctx, command, n.Title, n.Body); err != nil {
				say("showing a notification: " + err.Error())
			}
		})
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}
