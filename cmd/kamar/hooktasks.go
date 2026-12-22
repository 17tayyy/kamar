package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

// hookTaskWait is how long a hook waits for kamar to say how the session's tasks stand: past it, the hook tells
// nothing rather than keep the user waiting.
const hookTaskWait = 2 * time.Second

// sessionTasks are the lines a hook tells a Claude Code session of the tasks it queued or follows: on each message of
// the user, a line for each change that asks something of it since it was last told, as kamar watch prints them;
// at its start, also a line for each task that has not ended. It is empty when there is nothing new, the session
// follows nothing or kamar does not answer within hookTaskWait.
func sessionTasks(ctx context.Context, session string, start bool) []string {
	session = mcp.CleanSession(session)
	if session == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, hookTaskWait)
	defer cancel()
	w := &taskWatch{session: session, out: io.Discard, errs: io.Discard}
	var err error
	if w.statePath, err = watchStatePath(w.scope()); err != nil {
		return nil
	}
	if wc, err := loadWorker(); err == nil {
		c := wc.client()
		c.Session = session
		w.call = remoteCall(c)
	} else {
		data, err := dataDir()
		if err != nil {
			return nil
		}
		if _, err := os.Stat(filepath.Join(data, "kamar.db")); err != nil {
			return nil
		}
		cfg, err := config.Open("")
		if err != nil {
			return nil
		}
		k, err := open()
		if err != nil {
			return nil
		}
		defer k.Close()
		apps, err := k.local(cfg)
		if err != nil {
			return nil
		}
		w.call = localCall(apps.Tools, session)
	}
	news, tasks, _, _, err := w.look(ctx)
	if err != nil {
		return nil
	}
	var lines []string
	told := map[string]bool{}
	for _, t := range news {
		lines = append(lines, newsLine(t))
		told[t.ID] = true
	}
	if !start {
		return lines
	}
	for _, t := range tasks {
		if !told[t.ID] {
			if l := statusLine(t, w.seen[t.ID] == t.State+"@"+t.Ended); l != "" {
				lines = append(lines, l)
			}
		}
	}
	return lines
}

// statusLine is one line for a task that has not ended, or that ended and the session was not told yet, with how it
// stands; nothing for one that ended and was told.
func statusLine(t watched, told bool) string {
	var how string
	switch st := store.State(t.State); {
	case st == store.Backlog:
		how = "waits in the backlog"
	case st == store.Queued:
		how = "is queued"
	case st == store.Running:
		how = "is running"
	case t.State == "stopping":
		how = "is stopping"
	case st == store.Waiting && t.Secret != "":
		how = "waits for the secret " + t.Secret
	case st == store.Waiting:
		how = "waits for the user's answer"
	case t.Unsettled:
		how = "stopped as nobody is signed in to Claude Code, and may go on by itself"
	case told:
		return ""
	case st == store.Done && t.WantsPR && t.PR == "":
		how = "is done, its pull request still opening"
	default:
		how = "ended " + t.State
	}
	where := ""
	if t.Repo != "" {
		where = " (" + t.Repo + ")"
	}
	return "kamar task " + t.ID + " " + how + where + ": " + oneLine(t.Task, 120)
}

// promptContext is the answer to Claude Code's UserPromptSubmit hook that adds lines to the session's context, or
// nothing when there are none.
func promptContext(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	out, _ := json.Marshal(map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName": "UserPromptSubmit", "additionalContext": strings.Join(lines, "\n")}})
	return string(out)
}
