package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/plugin"
)

func newPluginCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plugin",
		Short: "kamar's plugin for Claude Code",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "install",
		Short: "Install kamar's plugin for Claude Code on this computer, or bring it up to date",
		Long: "Install kamar's plugin for Claude Code on this computer, or bring it up to date: kamar's tools and\n" +
			"kamar's skills in every session, and the brain as Claude Code's memory. It writes the plugin this kamar carries in\n" +
			"kamar's data folder and has Claude Code take it, when Claude Code's command is here.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return installPlugin(cmd.Context(), cmd.OutOrStdout(), "")
		},
	})
	return cmd
}

// pluginHome is where kamar keeps its plugin for Claude Code on a computer: a marketplace of one plugin, as Claude
// Code takes them from a folder.
func pluginHome() (string, error) {
	data, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(data, "claude-plugin"), nil
}

// writePlugin writes the plugin this kamar carries into dir, with a version of its own for each kamar, so that
// Claude Code takes it again when kamar updates.
func writePlugin(dir string) error {
	root := filepath.Join(dir, "kamar")
	if err := os.RemoveAll(root); err != nil {
		return err
	}
	err := fs.WalkDir(plugin.Files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(root, path)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := plugin.Files.ReadFile(path)
		if err != nil {
			return err
		}
		if path == ".claude-plugin/plugin.json" && release != "dev" {
			var meta map[string]any
			if err := json.Unmarshal(data, &meta); err != nil {
				return err
			}
			version, _ := meta["version"].(string)
			meta["version"] = strings.SplitN(version, "-", 2)[0] + "-" + release
			if data, err = json.MarshalIndent(meta, "", "  "); err != nil {
				return err
			}
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		return err
	}
	market := map[string]any{
		"name":  "kamar",
		"owner": map[string]string{"name": "kamar"},
		"plugins": []map[string]string{{"name": "kamar", "source": "./kamar",
			"description": "kamar in Claude Code: hand work to kamar's agents and follow it, and have wong's brain as Claude Code's memory."}},
	}
	data, err := json.MarshalIndent(market, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ".claude-plugin", "marketplace.json"), data, 0o644)
}

// claudeCommand is Claude Code's command on this computer, if it has one.
func claudeCommand() string {
	if path, err := exec.LookPath("claude"); err == nil {
		return path
	}
	if home, err := os.UserHomeDir(); err == nil {
		if path := filepath.Join(home, ".local", "bin", "claude"); fileExists(path) {
			return path
		}
	}
	return ""
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// installPlugin writes kamar's plugin and has Claude Code take it: it adds kamar's marketplace unless one by that
// name is there already, as in a clone of kamar's repository, and installs or updates the plugin. It goes to the Claude
// Code configuration in configDir, or to the one kamar runs with when empty.
func installPlugin(ctx context.Context, out io.Writer, configDir string) error {
	dir, err := pluginHome()
	if err != nil {
		return err
	}
	if err := writePlugin(dir); err != nil {
		return err
	}
	if err := rememberProgram(); err != nil {
		return fmt.Errorf("saying where kamar is, for its plugin: %w", err)
	}
	claude := claudeCommand()
	if claude == "" {
		fmt.Fprintf(out, "kamar's plugin is in %s. Claude Code's command is not on this computer: in Claude Code, add it with\n"+
			"  /plugin marketplace add %s\n  /plugin install kamar@kamar\n", dir, dir)
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, claude, args...)
		if configDir != "" {
			cmd.Env = proc.WithClaudeConfig(os.Environ(), configDir)
		}
		// What it leaves running may keep its output open, and is not waited for: how it ended itself is what counts.
		cmd.WaitDelay = time.Second
		b, err := cmd.CombinedOutput()
		if errors.Is(err, exec.ErrWaitDelay) {
			err = nil
		}
		// Cut, it says nothing.
		if err != nil && ctx.Err() != nil {
			return ctx.Err().Error(), ctx.Err()
		}
		return strings.TrimSpace(string(b)), err
	}
	var markets []struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if list, err := run("plugin", "marketplace", "list", "--json"); err == nil {
		_ = json.Unmarshal([]byte(list), &markets)
	}
	known := false
	for _, m := range markets {
		if m.Name == "kamar" {
			known = true
			if m.Path != "" && m.Path != dir {
				fmt.Fprintf(out, "Claude Code takes kamar's plugin from %s already; kamar leaves it there.\n", m.Path)
			}
		}
	}
	if !known {
		if msg, err := run("plugin", "marketplace", "add", dir); err != nil {
			return fmt.Errorf("adding kamar's plugin to Claude Code: %s", msg)
		}
	} else if msg, err := run("plugin", "marketplace", "update", "kamar"); err != nil {
		fmt.Fprintln(out, "updating kamar's marketplace:", msg)
	}
	if msg, err := run("plugin", "install", "kamar@kamar", "--scope", "user"); err != nil && !strings.Contains(msg, "already") {
		return fmt.Errorf("installing kamar's plugin: %s", msg)
	}
	if msg, err := run("plugin", "update", "kamar@kamar", "--scope", "user"); err != nil && !strings.Contains(msg, "up to date") {
		fmt.Fprintln(out, "updating kamar's plugin:", msg)
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	fmt.Fprintln(out, "kamar's plugin is in Claude Code: new sessions have kamar's tools, its skills and the brain.")
	return nil
}
