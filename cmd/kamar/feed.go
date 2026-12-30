package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/mcp"
)

func newFeedCmd() *cobra.Command {
	var local, counts bool
	cmd := &cobra.Command{
		Use:   "feed",
		Short: "Stream what kamar's mod for Claude Code shows: the news of this session's tasks and what waits and runs",
		Long: `Stream, as one JSON object a line, what kamar's mod for the Claude Code app shows a session: a "news" line each
time a task the session queued or follows is done, waits for the user, stops short or is cancelled, the same changes
kamar watch prints and with its words in "line", and in "more" how many news of the same look come after it; and a
"counts" line with how many of kamar's tasks wait for the user and how many run, at the start and each time either
changes.

It runs until it is stopped, new tasks joining as the session queues or follows them. The session is the one
CLAUDE_CODE_SESSION_ID names. It shares with kamar watch and the hooks of kamar's plugin what the session was told,
so nothing is told twice, and leaves the same sign that a watch runs, so that kamar mcp does not remind the session
to start one.

With --counts it writes only the counts and tells the session nothing, leaving its tasks to kamar watch and the
hooks of kamar's plugin.

On a computer connected with kamar worker connect it reads that server's tasks, as kamar mcp does.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			w := &taskWatch{session: mcp.CleanSession(os.Getenv("CLAUDE_CODE_SESSION_ID")), stay: true, errs: cmd.ErrOrStderr()}
			if w.session == "" {
				return errors.New("this is not a Claude Code session, which CLAUDE_CODE_SESSION_ID would name")
			}
			var err error
			if w.statePath, err = watchStatePath(w.scope()); err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
			defer stop()
			if checked, ok := ctx.Value(watchChecked{}).(func(over bool)); ok {
				w.checked = checked
			}
			f := &feed{enc: json.NewEncoder(cmd.OutOrStdout())}
			changes, done, err := w.connect(ctx, local)
			if err != nil {
				return err
			}
			defer done()
			if counts {
				for {
					f.count(ctx, w)
					w.heard(false)
					select {
					case <-ctx.Done():
						return nil
					case <-changes:
					}
				}
			}
			defer keepWatchAlive(w.session)()
			w.tell = f.news
			w.afterLook = func(ctx context.Context) { f.count(ctx, w) }
			return w.run(ctx, changes)
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "read this computer's kamar, even when it is connected to a server")
	cmd.Flags().BoolVar(&counts, "counts", false, "write only the counts, and leave the session's tasks to kamar watch")
	return cmd
}

// feedLine is one line of kamar feed: a change of one of the session's tasks, or how many tasks wait and run.
type feedLine struct {
	Kind    string   `json:"kind"`
	Line    string   `json:"line,omitempty"`
	Task    *watched `json:"task,omitempty"`
	More    int      `json:"more,omitempty"`
	Waiting *int     `json:"waiting,omitempty"`
	Running *int     `json:"running,omitempty"`
}

// feed writes kamar feed's lines, and remembers the counts it last wrote so that it writes them again only once they
// change.
type feed struct {
	mu      sync.Mutex
	enc     *json.Encoder
	counted bool
	waiting int
	running int
}

func (f *feed) write(l feedLine) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.enc.Encode(l)
}

func (f *feed) news(t watched, more int) {
	f.write(feedLine{Kind: "news", Line: newsLine(t), Task: &t, More: more})
}

// count reads how many tasks wait for the user and how many run, and writes them when they changed. A count it cannot
// read is said on the watch's errors and left for the next look.
func (f *feed) count(ctx context.Context, w *taskWatch) {
	n := map[string]int{}
	for _, state := range []string{"waiting", "running"} {
		raw, err := w.call(ctx, "list_tasks", map[string]any{"state": state, "limit": 200})
		if err != nil {
			fmt.Fprintln(w.errs, "kamar feed: cannot count the tasks: "+err.Error())
			return
		}
		var tasks []json.RawMessage
		if err := json.Unmarshal(raw, &tasks); err != nil {
			fmt.Fprintln(w.errs, "kamar feed: cannot count the tasks: "+err.Error())
			return
		}
		n[state] = len(tasks)
	}
	if f.counted && n["waiting"] == f.waiting && n["running"] == f.running {
		return
	}
	f.counted, f.waiting, f.running = true, n["waiting"], n["running"]
	waiting, running := f.waiting, f.running
	f.write(feedLine{Kind: "counts", Waiting: &waiting, Running: &running})
}
