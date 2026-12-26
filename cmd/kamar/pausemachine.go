package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/config"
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
	ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
	defer cancel()
	var note string
	var err error
	if c, ok := connected(false); !ok {
		note, err = m.here(ctx, pause)
	} else if !pause {
		note, err = c.ResumeMachine(ctx, m.name)
	} else {
		// Read here, by the clock of the user's computer and not the server's.
		var until time.Time
		if until, err = mcp.PauseUntil(time.Now(), m.lasts, m.until); err == nil {
			note, err = c.PauseMachine(ctx, m.name, m.stop, until)
		}
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.OutOrStdout(), note)
	return nil
}

// here pauses the computer, or resumes it, on the store of this one, the server, whose clock may not be in the user's time
// zone: the tool reads when the pause ends in theirs.
func (m machinePause) here(ctx context.Context, pause bool) (string, error) {
	k, err := open()
	if err != nil {
		return "", err
	}
	defer k.Close()
	cfg, err := config.Open("")
	if err != nil {
		return "", err
	}
	tool, in := "resume_machine", map[string]any{"machine": m.name}
	if pause {
		tool, in["stop"], in["for"], in["until"] = "pause_machine", m.stop, m.lasts, m.until
	}
	args, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	out, err := (&mcp.Server{Store: k.store, Config: cfg}).Call(ctx, tool, args)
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
