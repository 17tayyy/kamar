package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// strange is Strange on this kamar, which settles the user's proposals and keeps the brain, on the same data and config.
func (k *kamar) strange(cfg *config.Live, claude string) (*strange.Strange, error) {
	data, err := filepath.Abs(k.data)
	if err != nil {
		return nil, err
	}
	return &strange.Strange{
		Store:   k.store,
		Config:  cfg,
		Data:    data,
		Runner:  agent.Runner{Binary: claude},
		Publish: k.exec(cfg, factory.Factory{}).Publish,
		// An issue the user approves in the terminal or over MCP is created as one they approve in the apps.
		LinearKey: linearKey,
		GitHub:    githubAccess(),
	}, nil
}

func openStrange(claude string) (*kamar, *strange.Strange, error) {
	cfg, err := config.Open("")
	if err != nil {
		return nil, nil, err
	}
	k, err := open()
	if err != nil {
		return nil, nil, err
	}
	s, err := k.strange(cfg, claude)
	if err != nil {
		k.Close()
		return nil, nil, err
	}
	return k, s, nil
}

// answer reads what the user said to a card of n items: which to keep, nil for none, and whether it made sense.
func answer(line string, n int) ([]int, bool) {
	line = strings.ToLower(strings.TrimSpace(line))
	switch line {
	case "":
		return nil, true
	case "a", "all", "y", "yes":
		var all []int
		for i := 1; i <= n; i++ {
			all = append(all, i)
		}
		return all, true
	case "n", "no", "none":
		return []int{}, true
	}
	var keep []int
	for _, f := range strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == ',' }) {
		i, err := strconv.Atoi(f)
		if err != nil || i < 1 || i > n {
			return nil, false
		}
		if !slices.Contains(keep, i) {
			keep = append(keep, i)
		}
	}
	return keep, len(keep) > 0
}

func card(out io.Writer, p store.Proposal) {
	fmt.Fprintf(out, "\nkamar proposes %s: %s\n", p.ID, p.Why)
	for i, it := range p.Items {
		switch it.Kind {
		case store.ItemTask:
			how := "draft PR"
			if !it.PR {
				how = "no PR"
			}
			if it.Base != "" {
				how += ", from " + it.Base
			}
			fmt.Fprintf(out, "  %d. task on %s (%s)\n", i+1, it.Repo, how)
			for _, line := range strings.Split(it.Task, "\n") {
				fmt.Fprintln(out, strings.TrimRight("       "+line, " "))
			}
		case store.ItemStop:
			fmt.Fprintf(out, "  %d. stop task %s on %s: %s\n", i+1, it.Target, it.Repo, it.Task)
		case store.ItemPublish:
			fmt.Fprintf(out, "  %d. open the pull request of task %s on %s: %s\n", i+1, it.Target, it.Repo, it.Task)
		case store.ItemIssue:
			fmt.Fprintf(out, "  %d. issue in %s: %s\n", i+1, cmp.Or(it.Team, it.Repo, "no team"), it.Title)
			for _, line := range strings.Split(it.Body, "\n") {
				fmt.Fprintln(out, strings.TrimRight("       "+line, " "))
			}
			if it.Note != "" {
				name, description := strange.NoteHead(it)
				fmt.Fprintf(out, "       with the note %s, kept until the issue closes: %s\n", name, description)
			}
		case store.ItemNote:
			name, description := strange.NoteHead(it)
			fmt.Fprintf(out, "  %d. note %s: %s\n", i+1, name, description)
			// The kamar.yaml that says who settles it may be that of the server this computer is connected to.
			if strange.ForReviewer(config.Config{}, p, it) {
				fmt.Fprintln(out, "       for the reviewer of the notes to settle, not for you, unless kamar.yaml has review_notes: false")
			}
		}
	}
}

func outcomes(out io.Writer, p store.Proposal) {
	if p.State == store.Rejected {
		fmt.Fprintf(out, "rejected %s: nothing of it runs\n", p.ID)
		return
	}
	if p.State == store.Superseded && p.ReplacedBy != "" {
		fmt.Fprintf(out, "replaced by %s, which carries its items\n", p.ReplacedBy)
		return
	}
	// One the reviewer of the notes settled is superseded by nothing: its items say what came of each, and why
	// the reviewer dropped one.
	for i, it := range p.Items {
		what := "dropped"
		if it.Kept || it.Outcome != "" {
			what = it.Outcome
		}
		fmt.Fprintf(out, "  %d. %s\n", i+1, what)
	}
}

func newProposalsCmd() *cobra.Command {
	var all, local bool
	var limit int
	cmd := &cobra.Command{
		Use:   "proposals",
		Short: "Show the proposals of kamar's that wait for you",
		Long: `Show the proposals of kamar's that wait for you, and those you approved with an issue that was not
created, or that may be there.

On a computer connected to a kamar server with kamar worker connect, it shows that server's proposals; --local shows
this computer's own kamar's instead.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if c, ok := connected(local); ok {
				ps, err := c.Proposals(cmd.Context(), all)
				if err != nil {
					return err
				}
				if len(ps) > limit {
					ps = ps[:limit]
				}
				showProposals(cmd.OutOrStdout(), ps)
				return nil
			}
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			var ps []store.Proposal
			if all {
				ps, err = k.store.Proposals("", false, 100000)
			} else {
				var cfg config.Config
				if cfg, err = config.Load(); err == nil {
					ps, err = strange.Waiting(k.store, cfg)
				}
			}
			if err != nil {
				return err
			}
			ps = ps[:min(len(ps), limit)]
			showProposals(cmd.OutOrStdout(), ps)
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "also the decided ones, with what came of them, and those of the brain, which wait for the reviewer of the notes")
	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "how many to show")
	cmd.Flags().BoolVar(&local, "local", false, "show this computer's proposals, even when it is connected to a server")
	return cmd
}

func showProposals(out io.Writer, ps []store.Proposal) {
	if len(ps) == 0 {
		fmt.Fprintln(out, "no proposals wait for you")
		return
	}
	for _, p := range ps {
		card(out, p)
		if p.State == store.Pending {
			from := "conversation " + p.Conversation
			if p.Conversation == "" {
				from = "task " + p.Task
			}
			fmt.Fprintf(out, "from %s; kamar approve %s [items], or kamar reject %s\n", from, p.ID, p.ID)
			continue
		}
		fmt.Fprintf(out, "%s %s:\n", p.State, p.Decided.Local().Format("Mon 2 Jan 15:04"))
		outcomes(out, p)
		if p.Back() {
			fmt.Fprintln(out, "it waits for you with issues that were not created, or that may be there: try them again, or leave them as they are, in kamar's app")
		}
	}
}

// kept is the items of p that kamar approve keeps: those args number, or all of them when it names none.
func kept(p store.Proposal, args []string) ([]int, error) {
	line := strings.Join(args, " ")
	if len(args) == 0 {
		line = "all"
	}
	keep, ok := answer(line, len(p.Items))
	if !ok || len(keep) == 0 {
		return nil, fmt.Errorf("proposal %s has items 1 to %d", p.ID, len(p.Items))
	}
	return keep, nil
}

func newApproveCmd() *cobra.Command {
	var start, local bool
	cmd := &cobra.Command{
		Use:   "approve <proposal> [item...]",
		Short: "Approve a proposal of kamar's, whole or only the items given",
		Long: "Approve a proposal of kamar's: all of it, or only the items numbered on its card. Its tasks go to\n" +
			"the backlog, where kamar start starts each, or are queued at once with --start; kamar hears of it in\n" +
			"the conversation it proposed it in.\n\n" +
			"On a computer connected to a kamar server with kamar worker connect, it approves a proposal of that server;\n" +
			"--local approves one of this computer's own kamar instead.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if c, ok := connected(local); ok {
				p, err := c.Proposal(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				keep, err := kept(p, args[1:])
				if err != nil {
					return err
				}
				decided, err := c.Decide(cmd.Context(), p.ID, keep, start)
				if err != nil {
					return err
				}
				outcomes(cmd.OutOrStdout(), decided)
				return nil
			}
			k, s, err := openStrange("")
			if err != nil {
				return err
			}
			defer k.Close()
			p, err := k.store.GetProposal(args[0])
			if err != nil {
				return err
			}
			keep, err := kept(p, args[1:])
			if err != nil {
				return err
			}
			decided, err := s.Decide(cliStopper(cmd.Context()), p.ID, keep, start)
			if err != nil {
				return err
			}
			outcomes(cmd.OutOrStdout(), decided)
			return nil
		},
	}
	cmd.Flags().BoolVar(&start, "start", false, "start its tasks at once instead of leaving them in the backlog")
	cmd.Flags().BoolVar(&local, "local", false, "approve a proposal of this computer's kamar, even when it is connected to a server")
	return cmd
}

func newRejectCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "reject <proposal>",
		Short: "Reject a proposal of kamar's: nothing of it runs",
		Long: `Reject a proposal of kamar's: nothing of it runs.

On a computer connected to a kamar server with kamar worker connect, it rejects a proposal of that server; --local
rejects one of this computer's own kamar instead.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if c, ok := connected(local); ok {
				decided, err := c.Decide(cmd.Context(), args[0], nil, false)
				if err != nil {
					return err
				}
				outcomes(cmd.OutOrStdout(), decided)
				return nil
			}
			k, s, err := openStrange("")
			if err != nil {
				return err
			}
			defer k.Close()
			decided, err := s.Decide(cliStopper(cmd.Context()), args[0], nil, false)
			if err != nil {
				return err
			}
			outcomes(cmd.OutOrStdout(), decided)
			return nil
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "reject a proposal of this computer's kamar, even when it is connected to a server")
	return cmd
}

// cliStopper says that what a command decides stops tasks from kamar's command line on this computer.
func cliStopper(ctx context.Context) context.Context {
	host, _ := os.Hostname()
	return store.WithStopper(ctx, store.Stop{By: store.StopByCLI, Machine: host})
}
