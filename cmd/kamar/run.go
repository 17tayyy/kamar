package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

func newRunCmd() *cobra.Command {
	var tf taskFlags
	var af agentFlags
	cmd := &cobra.Command{
		Use:   "run --repo <path-or-url> --task <text>",
		Short: "Run one task now: an agent makes the change on a branch and the gates judge it",
		Long: "Run one task now: an agent makes the change on a branch of its own and the gates judge it.\n\n" +
			"kamar keeps its own clone of the repository, which cannot push, and works in a worktree of\n" +
			"it, so your checkout is never touched. The agent is Claude Code, apart from your own\n" +
			"settings, plugins and MCP servers; what it leaves uncommitted, kamar commits. Each --gate\n" +
			"is a shell command run in the worktree after the agent, as NAME=COMMAND or COMMAND.\n\n" +
			"The task is kept with the others (kamar tasks), and the worktree, the branch and every\n" +
			"event of the run stay under kamar's data folder (KAMAR_DATA, or ~/.local/share/kamar).\n" +
			"The exit status is 0 only when the agent finished, left commits and every gate passed.\n\n" +
			"With --pr, a done task's branch is pushed to the repository's GitHub origin and gets a\n" +
			"draft pull request, with the token in ~/.config/kamar/github-token: a fine-grained token\n" +
			"with access to the repositories kamar works on, Contents and Pull requests set to read and\n" +
			"write, in a file only you can read. Agents never see it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			t, err := tf.task()
			if err != nil {
				return err
			}
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			out := cmd.OutOrStdout()
			f, err := af.factory(k.data, show(out, ""))
			if err != nil {
				return err
			}
			e := k.exec(f)
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if t.WantsPR {
				if _, err := e.Publisher(ctx, t.Source); err != nil {
					return err
				}
			}
			if t, err = k.store.Add(t); err != nil {
				return err
			}
			if err := k.store.Start(t.ID); err != nil {
				return err
			}
			fmt.Fprintf(out, "kamar: task %s; the agent is working, committing as %s <%s>; Ctrl-C stops it\n", t.ID, f.Identity.Name, f.Identity.Email)
			r, err := e.Run(ctx, t, nil)
			report(out, r)
			if t, gerr := k.store.Get(t.ID); gerr == nil && t.PRURL != "" {
				fmt.Fprintf(out, "draft pull request #%d: %s\n", t.PRNumber, t.PRURL)
			}
			if err != nil {
				return err
			}
			if !r.Done() {
				return errQuiet
			}
			return nil
		},
	}
	tf.bind(cmd)
	af.bind(cmd)
	return cmd
}

func newAddCmd() *cobra.Command {
	var tf taskFlags
	cmd := &cobra.Command{
		Use:   "add --repo <path-or-url> --task <text>",
		Short: "Queue a task for kamar serve",
		Long: "Queue a task for kamar serve, which runs it as soon as an agent is free. The flags are\n" +
			"kamar run's: what to do, on which repository, the gates, and --pr for a draft pull request.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			t, err := tf.task()
			if err != nil {
				return err
			}
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			if t.WantsPR {
				if _, err := publishers()(cmd.Context(), t.Source); err != nil {
					return err
				}
			}
			if t, err = k.store.Add(t); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "queued %s\n", t.ID)
			return nil
		},
	}
	tf.bind(cmd)
	return cmd
}
