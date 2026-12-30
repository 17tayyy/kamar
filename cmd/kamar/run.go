package main

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

func newRunCmd() *cobra.Command {
	var tf taskFlags
	var af agentFlags
	cmd := &cobra.Command{
		Use:   "run --repo <path-or-url> --task <text>",
		Short: "Run one task now: an agent makes the change on a branch and the gates judge it, or writes a report",
		Long: "Run one task now: an agent makes the change on a branch of its own and the gates judge it.\n\n" +
			"kamar keeps its own clone of the repository, which cannot push, and works in a worktree of\n" +
			"it, so your checkout is never touched. The agent is Claude Code with its default tools and\n" +
			"your own settings, skills, plugins and hooks among them, but not your MCP servers;\n" +
			"agents.harness in kamar.yaml denies it tools, leaves your settings out or gives it those\n" +
			"MCP servers you name. What it leaves uncommitted, kamar commits. Each --gate is a shell\n" +
			"command run in the worktree after the agent, as NAME=COMMAND or COMMAND.\n\n" +
			"The task is kept with the others (kamar tasks), and the worktree, the branch and every\n" +
			"event of the run stay under kamar's data folder (KAMAR_DATA, or ~/.local/share/kamar).\n" +
			"On a repository kamar.yaml has, it runs as kamar serve would: with its setup, MCP servers,\n" +
			"secrets and way to try a change, and in the language kamar writes in for you.\n" +
			"The exit status is 0 only when the agent finished, left commits and every gate passed.\n\n" +
			"With --report, the task ends with its agent's report and not with a change: the agent only reads the\n" +
			"repository, no gate runs, the reviewer judges the report, and kamar prints it with the issues it\n" +
			"proposes, which it does not create. The exit status is then 0 only when the agent finished, wrote its\n" +
			"report and the reviewer, unless --no-review leaves it out, approved it. It goes with neither --pr nor\n" +
			"--gate.\n\n" +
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
			// Only the gates it is given judge it, none when it is given none.
			t.OwnGates = !t.ReportOnly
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
			cfg, err := config.Open("")
			if err != nil {
				return err
			}
			k.say = func(line string) { fmt.Fprintln(out, "kamar: "+line) }
			e := k.exec(cfg, f)
			// Nobody here keeps what the agent learns, and the commits are by --author or the git identity, as it says.
			e.Factory.Learn, e.IdentityFor = nil, nil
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
			as := fmt.Sprintf(", committing as %s <%s>", f.Identity.Name, f.Identity.Email)
			if t.ReportOnly {
				as = ""
			}
			fmt.Fprintf(out, "kamar: task %s; the agent is working%s; Ctrl-C stops it\n", t.ID, as)
			warnOverlaps(out, k.overlaps(t.ID, watch.OverlapsAtStart))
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
	var backlog bool
	var start string
	var after []string
	cmd := &cobra.Command{
		Use:   "add --repo <path-or-url> --task <text>",
		Short: "Queue a task for kamar serve",
		Long: "Queue a task for kamar serve, which runs it as soon as an agent is free. The flags are\n" +
			"kamar run's: what to do, on which repository, the gates, and --pr for a draft pull request.\n" +
			"With --gate, the task keeps those gates; without it, each of its rounds passes the gates its\n" +
			"repository has in kamar.yaml as the round starts.\n\n" +
			"With --report, it ends with its agent's report and not with a change, with no gates nor a pull request:\n" +
			"kamar task <id> prints the report. What asks for an answer, such as to review or compare something, goes\n" +
			"so, with the questions it has to answer in its text.\n\n" +
			"--backlog leaves it in the backlog instead, for the user to start. --start auto, or --after with the\n" +
			"tasks it goes after, leave it there too: an automatic task starts on its own once the factory works\n" +
			"alone, which autostart.on of kamar.yaml turns on, the tasks it goes after are in and there is room.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			t, err := tf.task()
			if err != nil {
				return err
			}
			if t.Start, err = store.ParseStart(start); err != nil {
				return err
			}
			t.After = after
			if backlog || t.Start == store.Auto || len(after) > 0 {
				t.State = store.Backlog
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
			ends := ""
			if t.ReportOnly {
				ends = ", ends with a report"
			}
			if t.State == store.Backlog {
				fmt.Fprintf(cmd.OutOrStdout(), "added %s to the backlog, %s%s\n", t.ID, startsText(t.Start, t.After), ends)
				if t.Start == store.Auto {
					// Nobody is there to read it when it starts.
					warnOverlaps(cmd.OutOrStdout(), k.overlaps(t.ID, watch.OverlapsInTurn))
				}
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "queued %s%s\n", t.ID, ends)
			warnOverlaps(cmd.OutOrStdout(), k.overlaps(t.ID, watch.OverlapsAtStart))
			return nil
		},
	}
	tf.bind(cmd)
	cmd.Flags().BoolVar(&backlog, "backlog", false, "leave it in the backlog, for the user to start")
	cmd.Flags().StringVar(&start, "start", "manual", "how it starts from the backlog: manual, or auto on its own")
	cmd.Flags().StringSliceVar(&after, "after", nil, "the tasks it goes after, by id: it starts once each is in")
	return cmd
}

// startsText says how a task of the backlog starts.
func startsText(start store.Start, after []string) string {
	how := "started by hand"
	switch start {
	case store.Auto:
		how = "starting on its own"
	case store.Ask:
		how = "waiting for your OK on the board"
	}
	if len(after) > 0 {
		how += " after " + strings.Join(after, ", ")
	}
	return how
}
