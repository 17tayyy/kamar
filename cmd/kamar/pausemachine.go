package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/mcp"
)

// machinePause is what kamar pause and kamar resume take of the pause of one of the user's computers.
type machinePause struct {
	name  string
	stop  bool
	lasts string
	until string
}

// run pauses the computer, or resumes it, on the server this computer is connected to or, on the server, on its own
// store.
func (m machinePause) run(cmd *cobra.Command, pause bool) error {
	// Read here, so that tomorrow is the user's and not the server's.
	until, err := mcp.PauseUntil(time.Now(), m.lasts, m.until)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
	defer cancel()
	var note string
	if c, ok := connected(false); ok {
		if pause {
			note, err = c.PauseMachine(ctx, m.name, m.stop, until)
		} else {
			note, err = c.ResumeMachine(ctx, m.name)
		}
	} else {
		note, err = m.here(ctx, pause, until)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.OutOrStdout(), note)
	return nil
}

func (m machinePause) here(ctx context.Context, pause bool, until time.Time) (string, error) {
	k, err := open()
	if err != nil {
		return "", err
	}
	defer k.Close()
	tool, in := "resume_machine", map[string]any{"machine": m.name}
	if pause {
		tool, in["stop"] = "pause_machine", m.stop
		if !until.IsZero() {
			in["until"] = until.Format(time.RFC3339)
		}
	}
	args, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	out, err := (&mcp.Server{Store: k.store}).Call(ctx, tool, args)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(out)
	if err != nil {
		return "", err
	}
	var said struct {
		Note string `json:"note"`
	}
	return said.Note, json.Unmarshal(data, &said)
}
