package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/store"
)

type guardLine struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Repos   []string `json:"repos"`
	Start   string   `json:"start"`
	Cap     int      `json:"cap"`
	Machine string   `json:"machine"`
	On      bool     `json:"on"`
	Source  string   `json:"source"`
	Days    int      `json:"days"`
	Plan    int      `json:"plan_percent"`
	Problem string   `json:"problem"`
	Stopped *struct {
		Times int       `json:"times"`
		Since time.Time `json:"since"`
	} `json:"stopped"`
	Last    *guardRunLine  `json:"last"`
	Runs    []guardRunLine `json:"runs"`
	Waiting []guardRunLine `json:"waiting"`
}

type guardRunLine struct {
	At      time.Time `json:"at"`
	Repo    string    `json:"repo"`
	Outcome string    `json:"outcome"`
	Subject string    `json:"subject"`
	Detail  string    `json:"detail"`
	Who     string    `json:"who"`
	Task    string    `json:"task"`
	State   string    `json:"state"`
	Cause   string    `json:"cause"`
}

func (r guardRunLine) String() string {
	what := map[string]string{store.GuardFlaky: "flaky, green when run again", store.GuardBilling: "GitHub did not start it for billing",
		store.GuardTold: "told you", store.GuardCapped: "no task, past its cap", store.GuardWaiting: "waits for the cap"}[r.Outcome]
	if r.Task != "" {
		what = "task " + r.Task + ", " + strings.ReplaceAll(r.State, "_", " ")
		if r.Outcome == store.GuardAdded {
			what = "added to " + what
		}
	}
	if r.Cause == store.CauseRegression || r.Cause == store.CauseBurst {
		what = map[string]string{store.CauseRegression: "came back", store.CauseBurst: "bursts"}[r.Cause] + "; " + what
	}
	about := strings.TrimSpace(strings.Join([]string{r.Subject, r.Detail}, " · "))
	about = strings.Trim(about, " ·")
	return fmt.Sprintf("%s %s: %s — %s", r.At.Local().Format("2006-01-02 15:04"), r.Repo, about, what)
}

var guardKindText = map[string]string{store.GuardCI: "the CI of main goes red", store.GuardErrors: "a new error", store.GuardStale: "a pull request of someone else's sits idle"}

func describeGuard(out io.Writer, g guardLine) {
	state := "on"
	if !g.On {
		state = "off"
	}
	repos := "every repository"
	if len(g.Repos) > 0 {
		repos = strings.Join(g.Repos, ", ")
	}
	does := map[string]string{"auto": "makes a task that starts on its own", "ask": "makes a task that asks for your OK", "notify": "only tells you"}[g.Start]
	when := guardKindText[g.Kind]
	switch g.Kind {
	case store.GuardErrors:
		when += " in " + g.Source
	case store.GuardStale:
		when += fmt.Sprintf(" for %d days", g.Days)
	}
	fmt.Fprintf(out, "%s  %s  [%s] when %s, on %s: %s", g.ID, g.Name, state, when, repos, does)
	if g.Start != "notify" {
		fmt.Fprintf(out, ", %d a day in each repository at most", g.Cap)
		if g.Plan > 0 {
			fmt.Fprintf(out, ", never past %d%% of the plan", g.Plan)
		}
	}
	fmt.Fprintln(out)
	if g.Problem != "" {
		fmt.Fprintf(out, "  cannot look: %s\n", g.Problem)
	}
	if g.Stopped != nil {
		fmt.Fprintf(out, "  stopped: it failed %d times in a row since %s; once you fix it, edit it or turn it off and on to try again\n",
			g.Stopped.Times, g.Stopped.Since.Local().Format("Jan 2 15:04"))
	}
	if g.Last != nil && len(g.Runs) == 0 {
		fmt.Fprintf(out, "  last: %s\n", g.Last)
	}
}

func newGuardsCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "guards",
		Short: "List the guards: what kamar does on its own when the CI of main goes red, a new error comes, or a pull request sits idle",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			call, done, err := scheduleTools(local)
			if err != nil {
				return err
			}
			defer done()
			raw, err := call(cmd.Context(), "list_guards", map[string]any{})
			if err != nil {
				return err
			}
			var list []guardLine
			if err := json.Unmarshal(raw, &list); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(list) == 0 {
				fmt.Fprintln(out, "no guards yet: kamar guard add makes one")
			}
			for _, g := range list {
				describeGuard(out, g)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "list this computer's guards, even when it is connected to a server")
	return cmd
}

// guardFlags are what kamar guard add and edit say of a guard.
type guardFlags struct {
	name, kind, machine, source string
	repos                       []string
	cap, days                   int
	auto, ask, notify, off      bool
}

func (f *guardFlags) add(cmd *cobra.Command, adding bool) {
	cmd.Flags().StringVar(&f.name, "name", "", "its name")
	if adding {
		cmd.Flags().StringVar(&f.kind, "kind", "", "what sets it off: "+strings.Join(store.GuardKinds, ", "))
	}
	cmd.Flags().StringSliceVar(&f.repos, "repo", nil, "a repository it looks at, as owner/name; repeat it for more, none for all")
	cmd.Flags().IntVar(&f.cap, "cap", 0, "the most tasks it makes a day in each repository")
	cmd.Flags().StringVar(&f.source, "source", "", "with errors, the error tracker of kamar.yaml it reads")
	cmd.Flags().IntVar(&f.days, "days", 0, "with stale_pulls, the days without activity before it tells")
	cmd.Flags().BoolVar(&f.auto, "auto", false, "make tasks that start on its own")
	cmd.Flags().BoolVar(&f.ask, "ask", false, "make tasks that wait for your OK in the Inbox")
	cmd.Flags().BoolVar(&f.notify, "notify", false, "only tell you, in the Inbox and by push")
	cmd.Flags().StringVar(&f.machine, "machine", "", `where its tasks run: "server", one of your computers, or "any" of them; empty for the one of the settings`)
	cmd.Flags().BoolVar(&f.off, "off", false, "keep it off until you turn it on")
	cmd.MarkFlagsMutuallyExclusive("auto", "ask", "notify")
}

func (f *guardFlags) args(cmd *cobra.Command) map[string]any {
	in := map[string]any{}
	set := func(flag, key string, v any) {
		if cmd.Flags().Changed(flag) {
			in[key] = v
		}
	}
	set("name", "name", f.name)
	set("kind", "kind", f.kind)
	set("repo", "repos", f.repos)
	set("cap", "cap", f.cap)
	set("source", "source", f.source)
	set("days", "days", f.days)
	set("machine", "machine", f.machine)
	switch {
	case f.auto:
		in["start"] = "auto"
	case f.ask:
		in["start"] = "ask"
	case f.notify:
		in["start"] = "notify"
	}
	if f.off {
		in["on"] = false
	}
	return in
}

func newGuardCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "guard",
		Short: "Make, change or remove a guard",
		Long: `A guard has kamar act on its own when something happens in your repositories:

  ci           the CI of main goes red: kamar runs the failed jobs again once; green again, it keeps it as flaky,
               with the test the log names; still red, it makes the task to fix it, with the log and the commit
               that broke it. When GitHub did not start the CI for billing, it only tells.
  errors       a new error in an error tracker of kamar.yaml: a task that investigates it without changing
               anything and ends with its report and a decision on what kamar does with the error, waiting
               for your OK unless you say otherwise. kamar guard investigate does the same with any issue.
  stale_pulls  an open pull request of someone else's sits idle for some days: it tells you in the Inbox with
               kamar's brief of it.

Each goes off once for the same thing, makes as many tasks a day in each repository as its cap at most, and makes
none while the plan is over kamar's threshold.

On a computer connected to a kamar server with kamar worker connect, these change that server's guards; --local
this computer's own kamar's.`,
	}
	cmd.PersistentFlags().BoolVar(&local, "local", false, "change this computer's guards, even when it is connected to a server")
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
		var g guardLine
		if err := json.Unmarshal(raw, &g); err != nil {
			return err
		}
		describeGuard(out, g)
		for _, r := range g.Runs {
			fmt.Fprintf(out, "  %s\n", r)
		}
		if len(g.Waiting) > 0 {
			fmt.Fprintf(out, "  waiting for the cap, in this order:\n")
			for _, r := range g.Waiting {
				fmt.Fprintf(out, "    %s\n", r)
			}
		}
		return nil
	}
	byID := func(cmd *cobra.Command, a []string) (map[string]any, error) { return map[string]any{"id": a[0]}, nil }

	var adding, editing guardFlags
	add := &cobra.Command{
		Use:   "add",
		Short: "Make a guard",
		Example: `  kamar guard add --name "Red main" --kind ci
  kamar guard add --name "New error" --kind errors --source prod --repo owner/name --cap 3
  kamar guard add --name "Stale pull" --kind stale_pulls --days 2`,
		Args: cobra.NoArgs,
		RunE: run("add_guard", func(cmd *cobra.Command, _ []string) (map[string]any, error) { return adding.args(cmd), nil }, one),
	}
	adding.add(add, true)
	_ = add.MarkFlagRequired("kind")
	edit := &cobra.Command{
		Use:   "edit <id or name>",
		Short: "Change a guard: only what its flags say",
		Args:  cobra.ExactArgs(1),
		RunE: run("edit_guard", func(cmd *cobra.Command, a []string) (map[string]any, error) {
			in := editing.args(cmd)
			in["id"] = a[0]
			return in, nil
		}, one),
	}
	editing.add(edit, false)
	switcher := func(on bool) *cobra.Command {
		use, short := "on <id or name>", "Turn a guard on"
		if !on {
			use, short = "off <id or name>", "Turn a guard off"
		}
		return &cobra.Command{Use: use, Short: short, Args: cobra.ExactArgs(1),
			RunE: run("switch_guard", func(cmd *cobra.Command, a []string) (map[string]any, error) {
				return map[string]any{"id": a[0], "on": on}, nil
			}, one)}
	}
	var into, machine string
	var backlog bool
	investigate := &cobra.Command{
		Use:   "investigate <tracker> <issue>",
		Short: "Have kamar investigate an issue of an error tracker, as an errors guard does with a new one",
		Long: `Makes the task an errors guard makes for a new error, for any issue of an error tracker of kamar.yaml, past
ones too: it reads the issue whole, investigates it without changing anything, and ends with its report and a
decision on what kamar does with the error. The repository is the one the errors guards of that tracker make their
tasks in, unless --repo says.`,
		Example: `  kamar guard investigate prod 17
  kamar guard investigate prod 17 --repo owner/name --backlog`,
		Args: cobra.ExactArgs(2),
		RunE: run("investigate_error", func(cmd *cobra.Command, a []string) (map[string]any, error) {
			in := map[string]any{"tracker": a[0], "issue": a[1], "repo": into, "start": !backlog}
			if cmd.Flags().Changed("machine") {
				in["machine"] = machine
			}
			return in, nil
		}, func(out io.Writer, raw json.RawMessage) error {
			var t struct {
				ID, State, Repo string
				IssueURL        string `json:"issue_url"`
			}
			if err := json.Unmarshal(raw, &t); err != nil {
				return err
			}
			fmt.Fprintf(out, "task %s, %s, on %s: investigates %s\n", t.ID, t.State, t.Repo, t.IssueURL)
			return nil
		}),
	}
	investigate.Flags().StringVar(&into, "repo", "", "the repository whose code it investigates, as owner/name")
	investigate.Flags().BoolVar(&backlog, "backlog", false, "leave it in the backlog instead of starting it")
	investigate.Flags().StringVar(&machine, "machine", "", "where it runs: server, the name of one of your computers, or any")
	cmd.AddCommand(add, edit, switcher(true), switcher(false), investigate,
		&cobra.Command{Use: "show <id or name>", Short: "Show a guard and each time it went off", Args: cobra.ExactArgs(1),
			RunE: run("get_guard", byID, one)},
		&cobra.Command{Use: "rm <id or name>", Short: "Remove a guard and its history; the tasks it made stay", Args: cobra.ExactArgs(1),
			RunE: run("delete_guard", byID, func(out io.Writer, raw json.RawMessage) error {
				fmt.Fprintln(out, "removed")
				return nil
			})},
	)
	return cmd
}
