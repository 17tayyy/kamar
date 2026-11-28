package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func newTasksCmd() *cobra.Command {
	var limit int
	var running bool
	cmd := &cobra.Command{
		Use:   "tasks",
		Short: "List the latest tasks and how they stand",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			if running {
				return listRunning(cmd.OutOrStdout(), k.store)
			}
			tasks, err := k.store.List(limit)
			if err != nil {
				return err
			}
			if len(tasks) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no tasks yet: kamar add or kamar run makes one")
				return nil
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tSTATE\tAGE\tREPO\tISSUE\tTASK\tPR")
			for _, t := range tasks {
				pr := ""
				if t.PRNumber > 0 {
					pr = fmt.Sprintf("#%d", t.PRNumber)
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.State, age(t.Created), repo.Name(t.Source), t.Issue, clip(firstLine(t.Text), 50), pr)
			}
			return w.Flush()
		},
	}
	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "how many tasks to list")
	cmd.Flags().BoolVar(&running, "running", false, "list only the running tasks, one a line with where each runs, and nothing when none is")
	return cmd
}

// listRunning prints the running tasks, one a line, for scripts such as make deploy to read: nothing when none runs.
func listRunning(out io.Writer, s *store.Store) error {
	tasks, err := s.Running()
	if err != nil {
		return err
	}
	for _, t := range tasks {
		where := "kamar's server"
		if t.Machine != "" {
			where = t.Machine
		}
		fmt.Fprintf(out, "%s on %s, since %s: %s\n", t.ID, where, age(t.Started), clip(firstLine(t.Text), 60))
	}
	return nil
}

func newTaskCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "task <id>",
		Short: "Show a task: what it asked for, how it went and its pull request",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			t, err := k.store.Get(args[0])
			if err != nil {
				return err
			}
			describe(cmd.OutOrStdout(), t)
			return nil
		},
	}
}

func newPublishCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "publish <id>",
		Short: "Push a done task's branch and open its draft pull request, without running its agent again",
		Long: `Push a done task's branch and open its draft pull request, without running its agent again.

On a computer connected to a kamar server with kamar worker connect, it asks that server, whose tasks they are;
--local publishes a task of this computer's own kamar instead. A task another computer ran is published by that
computer, where its branch is, once it is on.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			if !local {
				if wc, err := loadWorker(); err == nil {
					c := wc.client()
					c.HTTP = &http.Client{Timeout: 3 * time.Minute}
					p, err := c.Publish(cmd.Context(), args[0])
					switch {
					case err != nil:
						return err
					case p.URL != "":
						fmt.Fprintf(out, "draft pull request #%d: %s\n", p.PR, p.URL)
					default:
						fmt.Fprintf(out, "%s: %s\n", p.ID, p.Note)
					}
					return nil
				}
			}
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			t, err := k.store.Get(args[0])
			if err != nil {
				return err
			}
			pr, err := k.exec(factory.Factory{}).Publish(cmd.Context(), t)
			var away store.Elsewhere
			if errors.As(err, &away) {
				fmt.Fprintf(out, "%s: its branch is on %s, which pushes it and opens the pull request once it is on; kamar task %s says when it is open\n",
					t.ID, away.Machine, t.ID)
				return nil
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "draft pull request #%d: %s\n", pr.Number, pr.URL)
			return nil
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "publish a task of this computer's kamar, even when it is connected to a server")
	return cmd
}

func newCancelCmd() *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   "cancel <id>",
		Short: "Take a queued task out of the queue, or stop a running one",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			t, err := k.store.Get(args[0])
			if err != nil {
				return err
			}
			if len([]rune(reason)) > store.MaxStopReason {
				return fmt.Errorf("the reason is too long: keep it under %d characters", store.MaxStopReason)
			}
			host, _ := os.Hostname()
			stopping, err := k.store.Cancel(t.ID, store.Stop{By: store.StopByCLI, Machine: host, Reason: reason})
			if err != nil {
				return err
			}
			if stopping {
				fmt.Fprintf(cmd.OutOrStdout(), "stopping %s: the kamar that runs it stops its agent within seconds\n", t.ID)
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "cancelled %s\n", t.ID)
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why it is stopped, kept with the task")
	return cmd
}

func newStartCmd() *cobra.Command {
	var on string
	cmd := &cobra.Command{
		Use:   "start <id>",
		Short: "Start a task of the backlog: queue it to run",
		Long: "Start a task of the backlog: it is queued to run on kamar's server, or on the computer --on names, which\n" +
			"runs it while it is on.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			t, err := k.store.Get(args[0])
			if err != nil {
				return err
			}
			if err := k.store.Begin(t.ID, on); err != nil {
				return err
			}
			where := "kamar's server"
			if on != "" {
				where = on
			}
			fmt.Fprintf(cmd.OutOrStdout(), "started %s: queued to run on %s\n", t.ID, where)
			return nil
		},
	}
	cmd.Flags().StringVar(&on, "on", "", "the computer to run it on (default: kamar's server)")
	return cmd
}

func describe(out io.Writer, t store.Task) {
	state := strings.ReplaceAll(string(t.State), "_", " ")
	if t.State == store.Running && !t.StopAsked.IsZero() {
		state = "stopping"
	}
	fmt.Fprintf(out, "task %s: %s\n", t.ID, state)
	base := t.Base
	if base == "" {
		base = "its default branch"
	}
	fmt.Fprintf(out, "repo: %s, from %s\n", t.Source, base)
	if t.Issue != "" {
		fmt.Fprintln(out, "issue: "+t.Issue)
	}
	when := "queued " + t.Created.Local().Format("Mon 2 Jan 15:04")
	if !t.Started.IsZero() {
		when += ", started " + t.Started.Local().Format("15:04")
	}
	if !t.Finished.IsZero() {
		when += ", ended " + t.Finished.Local().Format("15:04")
	}
	fmt.Fprintln(out, when)
	fmt.Fprintln(out, "asked: "+strings.ReplaceAll(strings.TrimSpace(t.Text), "\n", "\n       "))
	if t.Error != "" {
		fmt.Fprintln(out, "error: "+t.Error)
	}
	if t.PRURL != "" {
		fmt.Fprintf(out, "draft pull request #%d: %s\n", t.PRNumber, t.PRURL)
	} else if t.Publishing {
		fmt.Fprintf(out, "pull request: %s opens it once it is on\n", t.Machine)
	}
	if len(t.Report) > 0 {
		var r factory.Report
		if err := json.Unmarshal(t.Report, &r); err == nil {
			report(out, r)
		}
	}
}

func age(t time.Time) string {
	switch d := time.Since(t); {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// newPauseCmd is kamar pause, which stops queued tasks from starting, or kamar resume, which lets them start again.
func newPauseCmd(pause bool) *cobra.Command {
	use, short := "resume", "Let queued tasks start again"
	if pause {
		use, short = "pause", "Stop queued tasks from starting; the running ones go on"
	}
	var status bool
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			if status {
				paused, since, err := k.store.Paused()
				if err != nil {
					return err
				}
				if paused {
					why, _ := k.store.PausedWhy()
					if why != "" {
						why = ": " + why
					}
					fmt.Fprintf(cmd.OutOrStdout(), "paused since %s%s\n", since.Local().Format(time.RFC3339), why)
				} else {
					fmt.Fprintln(cmd.OutOrStdout(), "not paused")
				}
				return nil
			}
			if err := k.store.SetPaused(pause); err != nil {
				return err
			}
			if pause {
				fmt.Fprintln(cmd.OutOrStdout(), "the queue is paused: kamar resume starts it again")
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "the queue goes on")
			}
			return nil
		},
	}
	if pause {
		cmd.Flags().BoolVar(&status, "status", false, "only say whether the queue is paused: \"paused since <time>\" or \"not paused\"")
	}
	return cmd
}
