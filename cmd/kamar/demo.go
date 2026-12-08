package main

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/demo"
)

func newDemoCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "demo",
		Short: "Run an example task through the whole pipeline, with no network and none of your plan",
		Long: "Run an example task through kamar's whole pipeline: a planner turns an issue into a task, an\n" +
			"agent works it in rounds judged by a gate, it tries its change, a reviewer reads it, and the\n" +
			"task ends in a pull request. Every agent is a claude that answers from a script, so the demo\n" +
			"needs neither Claude Code nor GitHub, reaches no network and spends none of your plan: the\n" +
			"repository is an example one made for it, and the pull request a file next to it.\n\n" +
			"Everything stays in --dir, or a new temporary folder, to look at afterwards.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var err error
			if dir == "" {
				if dir, err = os.MkdirTemp("", "kamar-demo-"); err != nil {
					return err
				}
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "kamar demo, in %s. A scripted claude plays every agent: no network, none of your plan.\n\n", dir)
			fmt.Fprintln(out, "The issue:\n  "+strings.ReplaceAll(demo.Issue, "\n", "\n  "))
			fmt.Fprintln(out, "\nThe planner, the agent and the reviewer work on it:")
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			res, err := demo.Run(ctx, dir, show(out, ""))
			if p := res.Report.Plan; p != nil && p.Text != "" {
				fmt.Fprintln(out, "\nThe task the planner made of it:\n  "+strings.ReplaceAll(p.Text, "\n", "\n  "))
			}
			report(out, res.Report)
			if last := res.Report.Last(); last.Tried {
				fmt.Fprintln(out, "tried it end to end: "+last.Verified)
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "\ndraft pull request #%d: %s\n", res.PR.Number, res.PR.URL)
			fmt.Fprintf(out, "the branch %s is in the example repository, %s\n", res.Report.Worktree.Branch, res.Repo)
			fmt.Fprintln(out, "\nOn your own repositories: kamar doctor checks this computer, and kamar init adds one to kamar.yaml.")
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "an empty folder for the demo to work in (default: a new temporary one)")
	return cmd
}
