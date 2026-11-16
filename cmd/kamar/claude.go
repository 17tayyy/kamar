package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/remote"
)

// kamar claude opens Claude Code on this computer as Strange: with Strange's instructions and memory from kamar's
// server, kamar's tools for Strange through this binary, and, before each message of the user's, what happened since,
// as Strange hears it in the app. What it proposes waits as a card in kamar's app.

func newClaudeCmd() *cobra.Command {
	var project, claude string
	var remoteControl bool
	cmd := &cobra.Command{
		Use:   "claude",
		Short: "Talk with Strange in Claude Code, in this terminal",
		Long: "Open Claude Code in this terminal as Strange, kamar's orchestrator: the same instructions, memory and tools\n" +
			"as in kamar's app, and what it proposes waits for you there as a card. It reaches kamar's server as kamar\n" +
			"worker does, with this computer's connection.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			wc, err := loadWorker()
			if err != nil {
				return err
			}
			if claude == "" {
				if claude, err = exec.LookPath("claude"); err != nil {
					return errors.New("Claude Code is not on this computer's PATH: install it, from https://claude.com/claude-code, and run kamar claude again")
				}
			}
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			state, err := brainStateDir()
			if err != nil {
				return err
			}
			dir := filepath.Join(state, "strange")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
			defer cancel()
			t, err := wc.client().StartTerminal(ctx, project)
			if err != nil {
				return err
			}
			args, err := claudeArgs(exe, t, remoteControl)
			if err != nil {
				return err
			}
			if err := os.Chdir(dir); err != nil {
				return err
			}
			return runInPlace(claude, args)
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "talk about one of kamar's projects only")
	cmd.Flags().BoolVar(&remoteControl, "remote", false, "let you go on from claude.ai/code or the Claude app, with Claude Code's Remote Control")
	cmd.Flags().StringVar(&claude, "claude", "", "the claude binary to run")
	_ = cmd.Flags().MarkHidden("claude")
	cmd.AddCommand(newClaudeBridgeCmd(), newClaudeNewsCmd())
	return cmd
}

// claudeArgs are Claude Code's arguments for a session with Strange: no tools but kamar's, all of them allowed, no
// settings, MCP servers or memory of the user's own, and a hook that tells Strange what happened before each message.
// With remoteControl, the session can be followed and driven from claude.ai/code and the Claude app too.
func claudeArgs(exe string, t remote.Terminal, remoteControl bool) ([]string, error) {
	servers, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"kamar": map[string]any{
		"type": "stdio", "command": exe, "args": []string{"claude", "bridge", t.Conversation}}}})
	if err != nil {
		return nil, err
	}
	settings, err := json.Marshal(map[string]any{
		"autoMemoryEnabled": false,
		"hooks": map[string]any{"UserPromptSubmit": []any{map[string]any{"hooks": []any{map[string]any{
			"type": "command", "command": shellQuote(exe) + " claude news " + shellQuote(t.Conversation), "timeout": 15}}}}},
	})
	if err != nil {
		return nil, err
	}
	args := []string{"--setting-sources", "project", "--strict-mcp-config", "--mcp-config", string(servers),
		"--settings", string(settings), "--tools", "", "--allowedTools", "mcp__kamar", "--system-prompt", t.System,
		"--name", "Strange"}
	if remoteControl {
		args = append(args, "--remote-control", "Strange")
	}
	if t.Model != "" {
		args = append(args, "--model", t.Model)
	}
	if t.Effort != "" {
		args = append(args, "--effort", t.Effort)
	}
	return args, nil
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// newClaudeBridgeCmd serves Strange's tools to Claude Code on standard input and output, as kamar mcp does, by
// handing each message to kamar's server.
func newClaudeBridgeCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "bridge <conversation>",
		Short:  "Serve Strange's tools from kamar's server to Claude Code over MCP",
		Args:   cobra.ExactArgs(1),
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			wc, err := loadWorker()
			if err != nil {
				return err
			}
			c := wc.client()
			c.HTTP = &http.Client{Timeout: 3 * time.Minute}
			return bridge(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), func(ctx context.Context, m []byte) ([]byte, error) {
				return c.TerminalMCP(ctx, args[0], m)
			})
		},
	}
}

// bridge hands each line of in to ask, several at once, and writes each answer as a line to out; when ask fails, a
// request gets an error for an answer, so that Claude Code does not wait for one.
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

// newClaudeNewsCmd is Claude Code's hook before each message of the user's: it tells Strange what happened since the
// last one. It never stops the message: when kamar cannot be reached, Strange hears nothing.
func newClaudeNewsCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "news <conversation>",
		Short:  "Tell Strange in Claude Code what happened since the user's last message",
		Args:   cobra.ExactArgs(1),
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, _ = io.Copy(io.Discard, cmd.InOrStdin())
			text, err := terminalNews(cmd.Context(), args[0])
			if err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), "kamar:", err)
				return nil
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"hookSpecificOutput": map[string]any{
				"hookEventName": "UserPromptSubmit", "additionalContext": text}})
		},
	}
}

func terminalNews(ctx context.Context, conversation string) (string, error) {
	wc, err := loadWorker()
	if err != nil {
		return "", err
	}
	state, err := brainStateDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(state, "terminal", filepath.Base(conversation))
	since := 0
	if data, err := os.ReadFile(path); err == nil {
		since, _ = strconv.Atoi(strings.TrimSpace(string(data)))
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	text, last, err := wc.client().TerminalNews(ctx, conversation, since)
	if err != nil {
		return "", err
	}
	if last != since {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, []byte(strconv.Itoa(last)), 0o600); err != nil {
			return "", err
		}
	}
	return text, nil
}
