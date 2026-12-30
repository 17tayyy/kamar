package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/remote"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

func newTasksCmd() *cobra.Command {
	var limit int
	var running, local bool
	cmd := &cobra.Command{
		Use:   "tasks",
		Short: "List the latest tasks and how they stand",
		Long: `List the latest tasks and how they stand.

On a computer connected to a kamar server with kamar worker connect, it lists that server's tasks; --local lists this
computer's own kamar's instead.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			if c, ok := connected(local); ok {
				if running {
					tasks, err := c.Tasks(cmd.Context(), string(store.Running), 200)
					if err != nil {
						return err
					}
					for _, t := range tasks {
						printRunning(out, t.ID, t.Machine, when(t.Started), t.Task)
					}
					return nil
				}
				tasks, err := c.Tasks(cmd.Context(), "", limit)
				if err != nil {
					return err
				}
				rows := make([]taskRow, 0, len(tasks))
				for _, t := range tasks {
					rows = append(rows, taskRow{t.ID, t.State, when(t.Created), t.Repo, t.Issue, t.Task, prOf(t.PR)})
				}
				return listTasks(out, rows)
			}
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			if running {
				return listRunning(out, k.store)
			}
			tasks, err := k.store.List(limit)
			if err != nil {
				return err
			}
			rows := make([]taskRow, 0, len(tasks))
			for _, t := range tasks {
				pr := ""
				if t.PRNumber > 0 {
					pr = fmt.Sprintf("#%d", t.PRNumber)
				}
				rows = append(rows, taskRow{t.ID, string(t.State), t.Created, repo.Name(t.Source), t.IssueRef(), t.Text, pr})
			}
			return listTasks(out, rows)
		},
	}
	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "how many tasks to list")
	cmd.Flags().BoolVar(&running, "running", false, "list only the running tasks, one a line with where each runs, and nothing when none is")
	cmd.Flags().BoolVar(&local, "local", false, "list this computer's tasks, even when it is connected to a server")
	return cmd
}

// connected is the kamar server this computer is connected to with kamar worker connect, unless local asks for this
// computer's own kamar.
func connected(local bool) (remote.Client, bool) {
	if local {
		return remote.Client{}, false
	}
	wc, err := loadWorker()
	if err != nil {
		return remote.Client{}, false
	}
	return wc.client(), true
}

type taskRow struct {
	id, state string
	created   time.Time
	repo      string
	issue     string
	text      string
	pr        string
}

func listTasks(out io.Writer, rows []taskRow) error {
	if len(rows) == 0 {
		fmt.Fprintln(out, "no tasks yet: kamar add or kamar run makes one")
		return nil
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tSTATE\tAGE\tREPO\tISSUE\tTASK\tPR")
	for _, r := range rows {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.id, r.state, age(r.created), r.repo, r.issue, clip(firstLine(r.text), 50), r.pr)
	}
	return w.Flush()
}

// prOf is a pull request by its number, as #12, from its URL.
func prOf(url string) string {
	if i := strings.LastIndex(url, "/"); i >= 0 {
		if _, err := strconv.Atoi(url[i+1:]); err == nil {
			return "#" + url[i+1:]
		}
	}
	return url
}

func when(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// listRunning prints the running tasks, one a line, for scripts such as make deploy to read: nothing when none runs.
func listRunning(out io.Writer, s *store.Store) error {
	tasks, err := s.Running()
	if err != nil {
		return err
	}
	for _, t := range tasks {
		printRunning(out, t.ID, t.Machine, t.Started, t.Text)
	}
	return nil
}

func printRunning(out io.Writer, id, machine string, started time.Time, text string) {
	where := "kamar's server"
	if machine != "" {
		where = machine
	}
	fmt.Fprintf(out, "%s on %s, since %s: %s\n", id, where, age(started), clip(firstLine(text), 60))
}

func newTaskCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "task <id>",
		Short: "Show a task: what it asked for, how it went and its pull request",
		Long: `Show a task: what it asked for, how it went and its pull request.

On a computer connected to a kamar server with kamar worker connect, it shows a task of that server; --local shows
one of this computer's own kamar instead.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if c, ok := connected(local); ok {
				t, err := c.Task(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				describeRemote(cmd.OutOrStdout(), t)
				return nil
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
			describe(cmd.OutOrStdout(), t)
			return nil
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "show a task of this computer's kamar, even when it is connected to a server")
	cmd.AddCommand(newTaskSecretCmd())
	return cmd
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
			cfg, err := config.Open("")
			if err != nil {
				return err
			}
			pr, err := k.exec(cfg, factory.Factory{}).Publish(cmd.Context(), t)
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
		Short: "Take a queued task out of the queue, stop a running one, or drop one that waits for a person",
		Long: `Take a queued task out of the queue, stop a running one, or drop one that waits for a person. One that has
ended cannot be cancelled, but for one that failed or was not done and has an issue of kamar's own under way,
which is then open again.`,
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

func newEditCmd() *cobra.Command {
	var text, file string
	var local bool
	cmd := &cobra.Command{
		Use:   "edit <id> --task <text>",
		Short: "Change what a task of the backlog asks, keeping its id",
		Long: `Change what a task of the backlog asks: --task, or --task-file, replaces its text whole, and the task keeps
its id. A task that is queued, runs or ended cannot be edited.

On a computer connected to a kamar server with kamar worker connect, it changes that server's task; --local this
computer's own kamar's.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if file != "" {
				data, err := os.ReadFile(file)
				if err != nil {
					return err
				}
				text = string(data)
			}
			text = strings.TrimSpace(text)
			if text == "" {
				return errors.New("say what the task asks with --task or --task-file")
			}
			id := args[0]
			if c, ok := connected(local); ok {
				t, err := c.Task(cmd.Context(), id)
				if err != nil {
					return err
				}
				if err := c.Edit(cmd.Context(), t.ID, text); err != nil {
					return err
				}
				id = t.ID
			} else {
				k, err := open()
				if err != nil {
					return err
				}
				defer k.Close()
				t, err := k.store.Get(id)
				if err != nil {
					return err
				}
				if err := k.store.SetText(t.ID, text); err != nil {
					return err
				}
				id = t.ID
			}
			fmt.Fprintf(cmd.OutOrStdout(), "edited %s\n", id)
			return nil
		},
	}
	cmd.Flags().StringVar(&text, "task", "", "what the task asks now")
	cmd.Flags().StringVar(&file, "task-file", "", "read what the task asks now from this file")
	cmd.MarkFlagsMutuallyExclusive("task", "task-file")
	cmd.Flags().BoolVar(&local, "local", false, "edit a task of this computer's kamar, even when it is connected to a server")
	return cmd
}

// warnOverlaps says which other work touches the files of a task that was just started.
func warnOverlaps(out io.Writer, overlaps []factory.Overlap) {
	if len(overlaps) == 0 {
		return
	}
	fmt.Fprintln(out, "other work touches the files it names or changed already:")
	for _, o := range overlaps {
		fmt.Fprintf(out, "  %s\n", o)
	}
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
			warnOverlaps(cmd.OutOrStdout(), k.overlaps(t.ID, watch.OverlapsAtStart))
			return nil
		},
	}
	cmd.Flags().StringVar(&on, "on", "", "the computer to run it on (default: kamar's server)")
	return cmd
}

// tellBack says that a task is back in the backlog and, with alone, that the factory starts it again on its own.
func tellBack(out io.Writer, id string, after []string, alone bool) {
	if alone {
		fmt.Fprintf(out, "%s is back in the backlog, but %s again: the factory working alone takes manual tasks too (autostart.manual)\n",
			id, startsText(store.Auto, after))
		return
	}
	fmt.Fprintf(out, "%s is back in the backlog, %s\n", id, startsText(store.Manual, after))
}

func newUnqueueCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "unqueue <id>",
		Short: "Put a queued task that has not started back in the backlog, instead of cancelling it",
		Long: `Put a queued task that has not started back in the backlog, first and started by hand. It keeps its id, what
it asks, its computer and the tasks it goes after. One that has started already is stopped with kamar cancel. While
autostart.on and autostart.manual of kamar.yaml are on, the factory starts it again on its own, and the command says so.

On a computer connected to a kamar server with kamar worker connect, it changes that server's task; --local this
computer's own kamar's.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			if c, ok := connected(local); ok {
				t, err := c.Unqueue(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				tellBack(out, t.ID, t.After, t.StartsAlone)
				return nil
			}
			cfg, err := config.Open("")
			if err != nil {
				return err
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
			if err := k.store.BackToBacklog(t.ID); err != nil {
				return err
			}
			t.State, t.Start = store.Backlog, store.Manual
			auto := queue.Autostart{Store: k.store, Settings: func() config.Autostart { return cfg.Get().Autostart }}
			tellBack(out, t.ID, t.After, auto.StartsAlone(t))
			return nil
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "change a task of this computer's kamar, even when it is connected to a server")
	return cmd
}

func newStartModeCmd() *cobra.Command {
	var auto, manual, none, local bool
	var after []string
	var position int
	cmd := &cobra.Command{
		Use:   "start-mode <id>",
		Short: "Say how a task of the backlog starts: by hand or on its own, after which tasks, and its place",
		Long: `Say how a task of the backlog starts. --auto has it start on its own once the factory works alone, which
autostart.on of kamar.yaml turns on, the tasks it goes after are in and its computer has room; --manual leaves it to
you. --after names the tasks it goes after, which replace the ones it had, and --no-after drops them; --position puts
it at that place of the backlog, from 1. With no flag, it says how the task starts.

On a computer connected to a kamar server with kamar worker connect, it changes that server's task; --local this
computer's own kamar's.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if auto && manual {
				return errors.New("say --auto or --manual, not both")
			}
			var mode *string
			if auto || manual {
				m := map[bool]string{true: string(store.Auto), false: string(store.Manual)}[auto]
				mode = &m
			}
			var list *[]string
			if none {
				list = &[]string{}
			} else if cmd.Flags().Changed("after") {
				list = &after
			}
			var place *int
			if cmd.Flags().Changed("position") {
				place = &position
			}
			out := cmd.OutOrStdout()
			if c, ok := connected(local); ok {
				if mode == nil && list == nil && place == nil {
					t, err := c.Task(cmd.Context(), args[0])
					if err != nil {
						return err
					}
					fmt.Fprintf(out, "%s: %s, %s\n", t.ID, strings.ReplaceAll(t.State, "_", " "), startsText(store.Start(t.Start), t.After))
					return nil
				}
				t, err := c.SetStart(cmd.Context(), args[0], mode, list, place)
				if err != nil {
					return err
				}
				fmt.Fprintf(out, "%s: %s\n", t.ID, startsText(store.Start(t.Start), t.After))
				return nil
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
			if mode != nil || list != nil {
				start, deps := t.Start, t.After
				if mode != nil {
					start = store.Start(*mode)
				}
				if list != nil {
					deps = *list
				}
				if err := k.store.SetStart(t.ID, start, deps); err != nil {
					return err
				}
			}
			if place != nil {
				if err := k.store.Move(t.ID, *place-1); err != nil {
					return err
				}
			}
			if t, err = k.store.Get(t.ID); err != nil {
				return err
			}
			fmt.Fprintf(out, "%s: %s, %s\n", t.ID, strings.ReplaceAll(string(t.State), "_", " "), startsText(t.Start, t.After))
			return nil
		},
	}
	cmd.Flags().BoolVar(&auto, "auto", false, "start it on its own")
	cmd.Flags().BoolVar(&manual, "manual", false, "leave it for you to start")
	cmd.Flags().StringSliceVar(&after, "after", nil, "the tasks it goes after, by id, instead of the ones it had")
	cmd.Flags().BoolVar(&none, "no-after", false, "have it go after no task")
	cmd.Flags().IntVar(&position, "position", 1, "its place in the backlog, from 1 for the first, counting the issues of kamar's own that wait there too")
	cmd.Flags().BoolVar(&local, "local", false, "change a task of this computer's kamar, even when it is connected to a server")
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
	if t.IssueRef() != "" {
		fmt.Fprintln(out, "issue: "+t.IssueRef())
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
	if t.State == store.Backlog {
		fmt.Fprintln(out, "starts: "+startsText(t.Start, t.After))
	}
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

// describeRemote tells a task of kamar's server as describe tells one of this computer's.
func describeRemote(out io.Writer, t remote.TaskDetail) {
	fmt.Fprintf(out, "task %s: %s\n", t.ID, strings.ReplaceAll(t.State, "_", " "))
	base := t.Base
	if base == "" {
		base = "its default branch"
	}
	fmt.Fprintf(out, "repo: %s, from %s\n", t.Source, base)
	if t.Issue != "" {
		fmt.Fprintln(out, "issue: "+t.Issue)
	}
	at := "queued " + when(t.Created).Local().Format("Mon 2 Jan 15:04")
	if t.Started != nil {
		at += ", started " + t.Started.Local().Format("15:04")
	}
	if t.Ended != nil {
		at += ", ended " + t.Ended.Local().Format("15:04")
	}
	fmt.Fprintln(out, at)
	fmt.Fprintln(out, "asked: "+strings.ReplaceAll(strings.TrimSpace(t.Asked), "\n", "\n       "))
	if t.Why != "" {
		fmt.Fprintln(out, "error: "+t.Why)
	}
	if t.PR != "" {
		fmt.Fprintf(out, "draft pull request %s: %s\n", prOf(t.PR), t.PR)
	} else if t.Publishing {
		fmt.Fprintf(out, "pull request: %s opens it once it is on\n", t.Machine)
	}
	if len(t.Rounds) == 0 {
		return
	}
	fmt.Fprintln(out)
	if t.Branch != "" {
		fmt.Fprintf(out, "task %s on %s, from %s\n", t.ID, t.Branch, base)
	}
	for i, rd := range t.Rounds {
		fmt.Fprintf(out, "round %d\n", rd.Number)
		if rd.Turns > 0 || rd.AgentSaid != "" {
			how := fmt.Sprintf("%d turns", rd.Turns)
			if rd.AgentStopped != "" {
				how = rd.AgentStopped + " in " + how
			}
			fmt.Fprintln(out, "  agent: "+how)
			asked := rd.AgentAsked != "" || t.Secret != "" && i == len(t.Rounds)-1
			if rd.AgentSaid != "" && (t.Report == "" || rd.AgentStopped != "" || asked) {
				fmt.Fprintln(out, "    says: "+strings.ReplaceAll(rd.AgentSaid, "\n", "\n          "))
			}
		}
		if rd.Committed {
			fmt.Fprintln(out, "  kamar committed what the agent left uncommitted")
		}
		for _, g := range rd.Gates {
			switch {
			case g.Skipped != "":
				fmt.Fprintf(out, "  skip %s: %s\n", g.Name, g.Skipped)
			case g.Passed:
				fmt.Fprintf(out, "  ok   %s\n", g.Name)
			case g.TimedOut:
				fmt.Fprintf(out, "  FAIL %s: took too long\n", g.Name)
			default:
				fmt.Fprintf(out, "  FAIL %s\n", g.Name)
			}
			if !g.Passed && g.Output != "" {
				fmt.Fprintln(out, "       "+strings.ReplaceAll(lastLines(g.Output, 15), "\n", "\n       "))
			}
		}
		if v := rd.Review; v != nil {
			switch {
			case v.Problem != "":
				fmt.Fprintln(out, "  review: no verdict: "+v.Problem)
			case v.Approved:
				fmt.Fprintln(out, "  review: approved. "+v.Summary)
			default:
				fmt.Fprintln(out, "  review: changes asked. "+v.Summary)
			}
			for _, f := range v.Findings {
				where := f.File
				if f.Line > 0 {
					where = fmt.Sprintf("%s:%d", f.File, f.Line)
				}
				fmt.Fprintf(out, "    [%s] %s: %s\n", f.Severity, where, f.Problem)
				if f.Unconfirmed != "" {
					fmt.Fprintf(out, "      found as %s; a second reading of the code did not confirm it: %s\n", f.Was, f.Unconfirmed)
				}
			}
		}
	}
	if t.ReportOnly {
		written(out, factory.Report{Written: t.Report, Issues: t.Issues, Unpublished: t.Unpublished})
	} else if len(t.Commits) > 0 {
		fmt.Fprintln(out, "commits:")
		for _, c := range t.Commits {
			fmt.Fprintln(out, "  "+c)
		}
		fmt.Fprintln(out, "changes: "+t.Changes)
	} else {
		fmt.Fprintln(out, "commits: none")
	}
	secretsLines(out, t.SecretsRead, t.SecretsHosted, t.SecretLeaks)
	if t.Question != "" {
		fmt.Fprintln(out, "asks the user: "+t.Question)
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
	var machine machinePause
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Long: short + ".\n\nWith --machine, only for one of your computers, the others and kamar's server going on. On a computer connected\n" +
			"to a kamar server with kamar worker connect, it goes to that server.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("machine") {
				return machine.run(cmd, pause)
			}
			if machine.stop || machine.lasts != "" || machine.until != "" {
				return errors.New("--now, --for and --until are of the pause of a computer: say which with --machine")
			}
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
	cmd.Flags().StringVar(&machine.name, "machine", "", "only this computer of yours, by the name kamar gives it")
	if pause {
		cmd.Flags().BoolVar(&machine.stop, "now", false, "with --machine, stop the tasks it runs now, to go on where they were once it is resumed; without it they end first")
		cmd.Flags().StringVar(&machine.lasts, "for", "", "with --machine, how long the pause lasts, such as 1h or 90m")
		cmd.Flags().StringVar(&machine.until, "until", "", "with --machine, when the pause ends: tomorrow, at 8:00, or a time such as 18:30")
		cmd.MarkFlagsMutuallyExclusive("for", "until")
		cmd.Flags().BoolVar(&status, "status", false, "only say whether the queue is paused: \"paused since <time>\" or \"not paused\"")
		cmd.MarkFlagsMutuallyExclusive("machine", "status")
	}
	return cmd
}
