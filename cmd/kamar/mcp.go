package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"github.com/17tayyy/kamar/internal/agent"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/upgrade"
)

func newMCPCmd() *cobra.Command {
	var local bool
	var task string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve kamar to any coding agent over MCP, on standard input and output",
		Long: `Serve kamar to any coding agent, such as Claude Code, over the Model Context Protocol, on standard input and
output: its tasks, the pull requests and releases it follows with their briefs, and work to queue, answer, stop or
publish. A session is the one CLAUDE_CODE_SESSION_ID names in Claude Code, the one the agent names in session, or
else one of the connection's own.

On a computer connected to a kamar server with kamar worker connect, it serves that server's tasks, pull requests
and releases, so that any session of a coding agent of yours can hand work to kamar and follow it; --local serves this
computer's own kamar instead. kamar's plugin for Claude Code brings it; without the plugin, add it with:

  claude mcp add --scope user kamar -- kamar mcp`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			inChat := os.Getenv(agent.InChat) != ""
			if !local {
				if wc, err := loadWorker(); err == nil {
					c := wc.client()
					c.HTTP = &http.Client{Timeout: 3 * time.Minute}
					session := mcp.CleanSession(os.Getenv("CLAUDE_CODE_SESSION_ID"))
					c.Session = cmp.Or(session, mcp.ConnectionSession())
					c.Chat = inChat
					c.ForTask = task
					var client atomic.Value
					client.Store("")
					return bridge(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), func(ctx context.Context, line []byte) ([]byte, error) {
						if name, ok := mcp.ClientOf(line); ok {
							client.Store(name)
						}
						line = mcp.WithCaptures(line)
						if inChat {
							line = mcp.WithFile(line)
						}
						answer, err := c.MCP(ctx, line)
						if err != nil || session == "" || inChat || client.Load() != "" && client.Load() != mcp.ClaudeCode {
							return answer, err
						}
						return mcp.RemindWatch(line, answer, func() bool { return watchRunning(session, time.Now()) }), nil
					})
				}
			}
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			cfg, err := openConfig(&upgrade.Updater{Data: k.data, Version: release})
			if err != nil {
				return err
			}
			cfg.OnChange(func(c config.Config) { github.Use(c.GitHub.GitHub) })
			apps, err := k.local(cfg)
			if err != nil {
				return err
			}
			defer apps.Settle()
			s := apps.Tools
			s.Session, s.InChat, s.Task = os.Getenv("CLAUDE_CODE_SESSION_ID"), inChat, task
			s.Watching = func(session string) bool { return watchRunning(session, time.Now()) }
			return s.Serve(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "serve this computer's kamar, even when it is connected to a server")
	cmd.Flags().StringVar(&task, "task", "", "serve the agent of this task, with the tools of its own pages alone")
	return cmd
}

// bridge hands each line of in to ask, several at once, and writes each answer as a line to out; when ask fails, a
// request gets an error for an answer, so that the agent does not wait for one.
func bridge(ctx context.Context, in io.Reader, out io.Writer, ask func(context.Context, []byte) ([]byte, error)) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	var mu sync.Mutex
	var wg sync.WaitGroup
	write := func(line []byte) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = out.Write(append(line, '\n'))
	}
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			answer, err := ask(ctx, line)
			if err != nil {
				var m struct {
					ID json.RawMessage `json:"id"`
				}
				if json.Unmarshal(line, &m) != nil || len(m.ID) == 0 {
					return
				}
				answer, _ = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID,
					"error": map[string]any{"code": -32603, "message": "kamar's server: " + err.Error()}})
			}
			if len(answer) > 0 {
				write(answer)
			}
		}()
	}
	wg.Wait()
	return scanner.Err()
}
