package main

import (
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
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// strange is Strange on this kamar, which settles the user's proposals and keeps the brain, on the same data and config.
func (k *kamar) strange(cfg *config.Live, claude string) (*strange.Strange, error) {
	data, err := filepath.Abs(k.data)
	if err != nil {
		return nil, err
	}
	exec := k.exec(factory.Factory{})
	return &strange.Strange{
		Store:   k.store,
		Config:  cfg,
		Data:    data,
		Runner:  agent.Runner{Binary: claude},
		Publish: func(ctx context.Context, t store.Task) (github.Opened, error) { return exec.Publish(ctx, t) },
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
	fmt.Fprintf(out, "\nStrange proposes %s: %s\n", p.ID, p.Why)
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
		}
	}
}

func outcomes(out io.Writer, p store.Proposal) {
	if p.State == store.Rejected {
		fmt.Fprintf(out, "rejected %s: nothing of it runs\n", p.ID)
		return
	}
	if p.State == store.Superseded {
		fmt.Fprintf(out, "replaced by %s, which carries its items\n", p.ReplacedBy)
		return
	}
	for i, it := range p.Items {
		what := "dropped"
		if it.Kept {
			what = it.Outcome
		}
		fmt.Fprintf(out, "  %d. %s\n", i+1, what)
	}
}

func newProposalsCmd() *cobra.Command {
	var all bool
	var limit int
	cmd := &cobra.Command{
		Use:   "proposals",
		Short: "Show the proposals of Strange's that wait for you",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			ps, err := k.store.Proposals("", !all, limit)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(ps) == 0 {
				fmt.Fprintln(out, "no proposals wait for you")
				return nil
			}
			for _, p := range ps {
				card(out, p)
				if p.State == store.Pending {
					fmt.Fprintf(out, "from conversation %s; kamar approve %s [items], or kamar reject %s\n", p.Conversation, p.ID, p.ID)
					continue
				}
				fmt.Fprintf(out, "%s %s:\n", p.State, p.Decided.Local().Format("Mon 2 Jan 15:04"))
				outcomes(out, p)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "also the decided ones, and what came of them")
	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "how many to show")
	return cmd
}

func newApproveCmd() *cobra.Command {
	var start bool
	cmd := &cobra.Command{
		Use:   "approve <proposal> [item...]",
		Short: "Approve a proposal of Strange's, whole or only the items given",
		Long: "Approve a proposal of Strange's: all of it, or only the items numbered on its card. Its tasks go to\n" +
			"the backlog, where kamar start starts each, or are queued at once with --start; Strange hears of it in\n" +
			"the conversation it proposed it in.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, s, err := openStrange("")
			if err != nil {
				return err
			}
			defer k.Close()
			p, err := k.store.GetProposal(args[0])
			if err != nil {
				return err
			}
			keep, ok := answer(strings.Join(args[1:], " "), len(p.Items))
			if len(args) == 1 {
				keep, ok = answer("all", len(p.Items))
			}
			if !ok || len(keep) == 0 {
				return fmt.Errorf("proposal %s has items 1 to %d", p.ID, len(p.Items))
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
	return cmd
}

func newRejectCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "reject <proposal>",
		Short: "Reject a proposal of Strange's: nothing of it runs",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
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
}

// cliStopper says that what a command decides stops tasks from kamar's command line on this computer.
func cliStopper(ctx context.Context) context.Context {
	host, _ := os.Hostname()
	return store.WithStopper(ctx, store.Stop{By: store.StopByCLI, Machine: host})
}
