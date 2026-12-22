package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
	"golang.org/x/term"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
)

func newInitCmd() *cobra.Command {
	var yes, withAgent bool
	var claude string
	cmd := &cobra.Command{
		Use:   "init [path]",
		Short: "Add a repository to kamar.yaml, with the gates its files call for",
		Long: "Add a repository to kamar.yaml: kamar reads its files (go.mod, package.json, pyproject.toml,\n" +
			"Cargo.toml, a Makefile), at its root and in each folder right under it, and proposes the\n" +
			"command that readies a new worktree and the gates that judge each change. It shows the entry\n" +
			"and asks before saving it; a repository kamar.yaml has already gets its setup and gates\n" +
			"replaced, and keeps the rest.\n\n" +
			"With --agent, a Claude Code agent that only reads proposes them instead, from the\n" +
			"repository's CI, scripts and docs: slower, and it spends some of your plan.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) == 1 {
				path = args[0]
			}
			root, err := repoRoot(cmd.Context(), path)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			var setup factory.RepoSetup
			if withAgent {
				k, err := open()
				if err != nil {
					return err
				}
				defer k.Close()
				cfg, err := config.Open("")
				if err != nil {
					return err
				}
				if err := k.runPaid(cfg, cmd.ErrOrStderr()); err != nil {
					return err
				}
				fmt.Fprintln(out, "An agent reads "+root+"; it takes a few minutes.")
				f := factory.Factory{Data: k.data, Runner: agent.Runner{Binary: claude}}
				if setup, err = f.DetectSetup(cmd.Context(), root, ""); err != nil {
					return fmt.Errorf("the agent could not propose its gates: %w", err)
				}
			} else {
				setup = factory.DetectFiles(root)
			}
			cfg, err := config.Open("")
			if err != nil {
				return err
			}
			entry, existed := initEntry(cfg.Get(), root, setup)
			shown, err := showEntry(entry)
			if err != nil {
				return err
			}
			verb := "gets"
			if existed {
				verb = "already has " + root + ": its setup and gates become"
			}
			fmt.Fprintf(out, "%s %s this entry:\n\n%s\n", cfg.Path(), verb, shown)
			if setup.Notes != "" {
				fmt.Fprintln(out, setup.Notes)
			}
			if len(setup.Gates) == 0 {
				fmt.Fprintln(out, "Without gates, only the reviewer judges each change: add them under gates, as NAME=COMMAND.")
			}
			if !yes {
				fmt.Fprint(out, "\nSave it? [y/N] ")
				in := cmd.InOrStdin()
				save := confirmed(in)
				if f, ok := in.(*os.File); !ok || !term.IsTerminal(int(f.Fd())) {
					// What was typed did not show: the answer goes on a line of its own.
					fmt.Fprintln(out)
				}
				if !save {
					fmt.Fprintln(out, "Not saved.")
					return nil
				}
			}
			if err := cfg.Update(func(c *config.Config) error {
				for i := range c.Repos {
					if sameSource(c.Repos[i].Source, root) {
						c.Repos[i] = entry
						return nil
					}
				}
				c.Repos = append(c.Repos, entry)
				return nil
			}); err != nil {
				return err
			}
			fmt.Fprintf(out, "Saved in %s. Try a task on it with kamar run --repo %s --task \"...\", or leave kamar serve running.\n", cfg.Path(), root)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "save the entry without asking")
	cmd.Flags().BoolVar(&withAgent, "agent", false, "have a Claude Code agent read the repository and propose them, which spends some of your plan")
	cmd.Flags().StringVar(&claude, "claude", "", "the claude binary to run")
	_ = cmd.Flags().MarkHidden("claude")
	return cmd
}

// repoRoot is the root of the git checkout path is in.
func repoRoot(ctx context.Context, path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	out, err := exec.CommandContext(ctx, "git", "-C", abs, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("%s is not in a git repository: kamar works on git repositories (git init makes one)", abs)
	}
	return filepath.Clean(strings.TrimSpace(string(out))), nil
}

// initEntry is the entry of kamar.yaml for the repository at root with setup: the one it has with them replaced, when
// it has one, which existed says.
func initEntry(c config.Config, root string, setup factory.RepoSetup) (entry config.Repo, existed bool) {
	entry = config.Repo{Source: root}
	for _, r := range c.Repos {
		if sameSource(r.Source, root) {
			entry, existed = r, true
			break
		}
	}
	entry.Setup, entry.Gates = setup.Setup, nil
	for _, g := range setup.Gates {
		entry.Gates = append(entry.Gates, strings.Replace(g.Spec(), "= ", "=", 1))
	}
	if setup.Verify != "" {
		entry.Verify = setup.Verify
	}
	return entry, existed
}

// sameSource says whether a source of kamar.yaml is the checkout at root.
func sameSource(source, root string) bool {
	if rest, ok := strings.CutPrefix(source, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			source = filepath.Join(home, rest)
		}
	}
	return filepath.Clean(source) == root
}

// showEntry is the entry as kamar.yaml writes it, with the home folder as ~.
func showEntry(r config.Repo) (string, error) {
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(r.Source, home+string(filepath.Separator)); ok {
			r.Source = "~/" + filepath.ToSlash(rest)
		}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(struct {
		Repos []config.Repo `yaml:"repos"`
	}{[]config.Repo{r}}); err != nil {
		return "", err
	}
	return buf.String(), enc.Close()
}

// confirmed says whether the next line of in says yes.
func confirmed(in io.Reader) bool {
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}
