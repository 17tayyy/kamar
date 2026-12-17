package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/guard"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/vault"
)

type toolCall func(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error)

// scheduleTools are the tools of scheduled tasks: those of the server this computer is connected to, or of this
// computer's own kamar with local.
func scheduleTools(local bool) (toolCall, func(), error) {
	if c, ok := connected(local); ok {
		return remoteCall(c), func() {}, nil
	}
	cfg, err := config.Open("")
	if err != nil {
		return nil, nil, err
	}
	k, err := open()
	if err != nil {
		return nil, nil, err
	}
	return localCall(&mcp.Server{Store: k.store, Config: cfg, Version: release, Errors: k.errorTrackers(cfg)}, ""), func() { k.Close() }, nil
}

// errorTrackers reaches the error trackers of kamar.yaml with the secrets of this kamar's repositories, and Linear with
// its key, for the tools that investigate an error and do what the user picks of its decision.
func (k *kamar) errorTrackers(cfg *config.Live) *guard.Runner {
	secrets := &vault.Vault{DB: k.store.DB(), KeyFile: filepath.Join(k.data, "vault.key")}
	return &guard.Runner{Store: k.store, Config: cfg.Get, Linear: commentOnLinear, Secrets: func(source string) map[string]string {
		env, _ := secrets.Env(source)
		return env
	}}
}

type scheduleLine struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Repo     string     `json:"repo"`
	Task     string     `json:"task"`
	WhenText string     `json:"when_text"`
	Zone     string     `json:"zone"`
	Start    string     `json:"start"`
	Machine  string     `json:"machine"`
	Report   bool       `json:"report"`
	On       bool       `json:"on"`
	Next     *time.Time `json:"next"`
	Last     *runLine   `json:"last"`
	Runs     []runLine  `json:"runs"`
}

type runLine struct {
	At      time.Time `json:"at"`
	By      string    `json:"by"`
	Task    string    `json:"task"`
	State   string    `json:"state"`
	PR      string    `json:"pr"`
	Skipped string    `json:"skipped"`
}

func (r runLine) String() string {
	what := r.Skipped
	if r.Task != "" {
		what = "task " + r.Task + ", " + strings.ReplaceAll(r.State, "_", " ")
		if r.PR != "" {
			what += ", " + r.PR
		}
	} else {
		what = "no task: " + what
	}
	by := ""
	if r.By == "hand" {
		by = " (run by hand)"
	}
	return r.At.Local().Format("2006-01-02 15:04") + by + ": " + what
}

func describeSchedule(out io.Writer, sc scheduleLine) {
	state := "on"
	if !sc.On {
		state = "off"
	}
	start := "starts on its own"
	if sc.Start == "ask" {
		start = "asks for your OK"
	}
	where := sc.Machine
	if where == "" {
		where = "the computer of the settings"
	}
	if sc.Report {
		start += ", ends with a report"
	}
	fmt.Fprintf(out, "%s  %s  [%s] %s, %s, in %s; %s; runs on %s\n", sc.ID, sc.Name, state, sc.Repo, sc.WhenText, sc.Zone, start, where)
	if sc.On && sc.Next != nil {
		fmt.Fprintf(out, "  next: %s\n", sc.Next.Local().Format("Mon 2006-01-02 15:04"))
	}
	if sc.Last != nil && len(sc.Runs) == 0 {
		fmt.Fprintf(out, "  last: %s\n", sc.Last)
	}
}

func newSchedulesCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "schedules",
		Short: "List the scheduled tasks: work kamar makes a task of on its own each time it comes due",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			call, done, err := scheduleTools(local)
			if err != nil {
				return err
			}
			defer done()
			raw, err := call(cmd.Context(), "list_schedules", map[string]any{})
			if err != nil {
				return err
			}
			var list []scheduleLine
			if err := json.Unmarshal(raw, &list); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(list) == 0 {
				fmt.Fprintln(out, "no scheduled tasks yet: kamar schedule add makes one")
			}
			for _, sc := range list {
				describeSchedule(out, sc)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "list this computer's scheduled tasks, even when it is connected to a server")
	return cmd
}

// scheduleFlags are what kamar schedule add and edit say of a scheduled task.
type scheduleFlags struct {
	name, repo, task, at, every, machine string
	weekly                               []string
	monthly                              int
	ask, auto, off, report               bool
}

func (f *scheduleFlags) add(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.name, "name", "", "its name")
	cmd.Flags().StringVar(&f.repo, "repo", "", "the repository its tasks work on")
	cmd.Flags().StringVar(&f.task, "task", "", "what each task it makes asks")
	cmd.Flags().StringSliceVar(&f.weekly, "weekly", nil, "each week on these days: "+strings.Join(config.Weekdays, ", "))
	cmd.Flags().IntVar(&f.monthly, "monthly", 0, "each month on this day, from 1 to 31")
	cmd.Flags().StringVar(&f.at, "at", "", "with --weekly or --monthly, the time of day, as 09:00, in the time zone of kamar's settings")
	cmd.Flags().StringVar(&f.every, "every", "", "every so many hours or days, as 6h or 2d")
	cmd.Flags().BoolVar(&f.ask, "ask", false, "leave each task it makes waiting for your OK in the Inbox")
	cmd.Flags().BoolVar(&f.auto, "auto", false, "have each task it makes start on its own, as an automatic task of the backlog does")
	cmd.Flags().StringVar(&f.machine, "machine", "", `where its tasks run: "server", one of your computers, or "any" of them; empty for the one of the settings`)
	cmd.Flags().BoolVar(&f.report, "report", false, "have each task it makes end with its agent's report, without gates nor a pull request; "+
		"the issues of Linear it proposes wait for your OK in the Inbox (--report=false undoes it)")
	cmd.Flags().BoolVar(&f.off, "off", false, "keep it off until you turn it on")
	cmd.MarkFlagsMutuallyExclusive("weekly", "monthly", "every")
	cmd.MarkFlagsMutuallyExclusive("ask", "auto")
}

func (f *scheduleFlags) args(cmd *cobra.Command) map[string]any {
	in := map[string]any{}
	set := func(flag, key string, v any) {
		if cmd.Flags().Changed(flag) {
			in[key] = v
		}
	}
	set("name", "name", f.name)
	set("repo", "repo", f.repo)
	set("task", "task", f.task)
	set("at", "at", f.at)
	set("machine", "machine", f.machine)
	set("report", "report", f.report)
	switch {
	case cmd.Flags().Changed("weekly"):
		in["when"], in["days"] = config.WhenWeek, f.weekly
	case cmd.Flags().Changed("monthly"):
		in["when"], in["day"] = config.WhenMonth, f.monthly
	case cmd.Flags().Changed("every"):
		in["when"], in["every"] = config.WhenEvery, f.every
	}
	switch {
	case f.ask:
		in["start"] = "ask"
	case f.auto:
		in["start"] = "auto"
	}
	if f.off {
		in["on"] = false
	}
	return in
}

func newScheduleCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "schedule",
		Short: "Make, change, run or remove a scheduled task",
		Long: `A scheduled task has kamar make a task on its own each time it comes due: each week on some days at a time,
each month on a day at a time, or every so many hours or days, in the time zone of kamar's settings. Its task goes
first in the backlog, and starts as an automatic task does or waits for your OK in the Inbox. While the task it made
last has not ended it makes none, and after kamar's server was off it runs once.

On a computer connected to a kamar server with kamar worker connect, these change that server's scheduled tasks;
--local this computer's own kamar's.`,
	}
	cmd.PersistentFlags().BoolVar(&local, "local", false, "change this computer's scheduled tasks, even when it is connected to a server")
	run := func(tool string, args func(cmd *cobra.Command, args []string) (map[string]any, error), show func(io.Writer, json.RawMessage) error) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, a []string) error {
			in, err := args(cmd, a)
			if err != nil {
				return err
			}
			call, done, err := scheduleTools(local)
			if err != nil {
				return err
			}
			defer done()
			raw, err := call(cmd.Context(), tool, in)
			if err != nil {
				return err
			}
			return show(cmd.OutOrStdout(), raw)
		}
	}
	one := func(out io.Writer, raw json.RawMessage) error {
		var sc scheduleLine
		if err := json.Unmarshal(raw, &sc); err != nil {
			return err
		}
		describeSchedule(out, sc)
		for _, r := range sc.Runs {
			fmt.Fprintf(out, "  %s\n", r)
		}
		return nil
	}
	byID := func(cmd *cobra.Command, a []string) (map[string]any, error) { return map[string]any{"id": a[0]}, nil }

	var adding, editing scheduleFlags
	add := &cobra.Command{
		Use:   "add",
		Short: "Make a scheduled task",
		Example: `  kamar schedule add --name "Weekly review" --repo owner/name --task "Review what reached production" --weekly mon --at 09:00
  kamar schedule add --name "Upgrades" --repo owner/name --task "Upgrade the dependencies" --monthly 1 --at 09:00 --ask`,
		Args: cobra.NoArgs,
		RunE: run("add_schedule", func(cmd *cobra.Command, _ []string) (map[string]any, error) {
			in := adding.args(cmd)
			if in["when"] == nil {
				return nil, errors.New("say when with --weekly, --monthly or --every")
			}
			return in, nil
		}, one),
	}
	adding.add(add)
	edit := &cobra.Command{
		Use:   "edit <id or name>",
		Short: "Change a scheduled task: only what its flags say",
		Args:  cobra.ExactArgs(1),
		RunE: run("edit_schedule", func(cmd *cobra.Command, a []string) (map[string]any, error) {
			in := editing.args(cmd)
			in["id"] = a[0]
			return in, nil
		}, one),
	}
	editing.add(edit)
	switcher := func(on bool) *cobra.Command {
		use, short := "on <id or name>", "Turn a scheduled task on, from its next time"
		if !on {
			use, short = "off <id or name>", "Turn a scheduled task off"
		}
		return &cobra.Command{Use: use, Short: short, Args: cobra.ExactArgs(1),
			RunE: run("switch_schedule", func(cmd *cobra.Command, a []string) (map[string]any, error) {
				return map[string]any{"id": a[0], "on": on}, nil
			}, one)}
	}
	cmd.AddCommand(add, edit, switcher(true), switcher(false),
		&cobra.Command{Use: "show <id or name>", Short: "Show a scheduled task and each time it ran", Args: cobra.ExactArgs(1),
			RunE: run("get_schedule", byID, one)},
		&cobra.Command{Use: "run <id or name>", Short: "Run a scheduled task now, without changing its next time", Args: cobra.ExactArgs(1),
			RunE: run("run_schedule", byID, func(out io.Writer, raw json.RawMessage) error {
				var v struct {
					Run runLine `json:"run"`
				}
				if err := json.Unmarshal(raw, &v); err != nil {
					return err
				}
				fmt.Fprintln(out, v.Run)
				return nil
			})},
		&cobra.Command{Use: "rm <id or name>", Short: "Remove a scheduled task and its history; the tasks it made stay", Args: cobra.ExactArgs(1),
			RunE: run("delete_schedule", byID, func(out io.Writer, raw json.RawMessage) error {
				fmt.Fprintln(out, "removed")
				return nil
			})},
	)
	return cmd
}
