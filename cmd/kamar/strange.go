package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// strange is Strange on this kamar: its tools are this binary's kamar mcp --strange, on the same data and config.
func (k *kamar) strange(cfg *config.Live, claude string) (*strange.Strange, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	data, err := filepath.Abs(k.data)
	if err != nil {
		return nil, err
	}
	env := map[string]string{"KAMAR_DATA": data}
	for _, name := range []string{"XDG_CONFIG_HOME", "TZ"} {
		if v := os.Getenv(name); v != "" {
			env[name] = v
		}
	}
	exec := k.exec(factory.Factory{})
	facts := &mcp.Server{Store: k.store, Config: cfg, Version: release}
	return &strange.Strange{
		Store:  k.store,
		Config: cfg,
		Data:   data,
		Runner: agent.Runner{Binary: claude},
		MCP: func(conversation string) (string, error) {
			b, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"kamar": map[string]any{
				"type": "stdio", "command": exe, "args": []string{"mcp", "--strange", "--conversation", conversation}, "env": env}}})
			return string(b), err
		},
		Facts: func(ctx context.Context, since time.Time, project string) (any, error) {
			if project == "" {
				return facts.Happened(ctx, since, "")
			}
			return (&mcp.Server{Store: k.store, Config: cfg, Version: release, Project: project}).Happened(ctx, since, "")
		},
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

func newStrangeCmd() *cobra.Command {
	var message, claude string
	cmd := &cobra.Command{
		Use:   "strange [conversation]",
		Short: "Talk with Strange, kamar's orchestrator",
		Long: `Talk with Strange in a new conversation, or go on with one by its id: kamar strange ls lists them.

Strange reads everything kamar knows: the tasks and how they went, the pull requests of your repositories with
their briefs, and what reached production and why. It does no work itself; it proposes it: tasks for kamar's
agents, or stopping or publishing tasks. Nothing runs until you approve, on the card kamar shows after Strange's
reply or later with kamar approve, and approved tasks run once kamar serve takes them.

Each message runs Claude Code on your plan. End a line with \ to go on writing on the next. /exit or Ctrl-D
ends the conversation; it stays to go on with.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, s, err := openStrange(claude)
			if err != nil {
				return err
			}
			defer k.Close()
			out, in := cmd.OutOrStdout(), bufio.NewReader(cmd.InOrStdin())
			var c store.Conversation
			if len(args) == 1 {
				c, err = k.store.GetConversation(args[0])
			} else {
				c, err = s.Start("", "")
			}
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			if message != "" {
				err := say(ctx, s, c.ID, message, out, in, terminal(cmd.InOrStdin()))
				fmt.Fprintf(out, "\ngo on with: kamar strange %s\n", c.ID)
				return err
			}
			if len(args) == 1 {
				if err := replay(k.store, c, out); err != nil {
					return err
				}
				pending, err := k.store.Proposals(c.ID, true, 20)
				if err != nil {
					return err
				}
				for i := len(pending) - 1; i >= 0; i-- {
					decide(ctx, s, pending[i], out, in, true)
				}
			} else {
				fmt.Fprintf(out, "conversation %s with Strange; /exit or Ctrl-D ends it\n", c.ID)
			}
			for {
				fmt.Fprint(out, "\nyou> ")
				text, err := readMessage(in)
				if text == "/exit" || (text == "" && err != nil) {
					break
				}
				if text == "" {
					continue
				}
				fmt.Fprintln(out)
				if err := say(ctx, s, c.ID, text, out, in, true); err != nil {
					fmt.Fprintln(out, "kamar:", err)
					if ctx.Err() != nil {
						break
					}
				}
			}
			fmt.Fprintf(out, "\ngo on with: kamar strange %s\n", c.ID)
			return nil
		},
	}
	cmd.Flags().StringVarP(&message, "message", "m", "", "say this, print Strange's answer and end")
	cmd.Flags().StringVar(&claude, "claude", "", "the claude binary to run")
	_ = cmd.Flags().MarkHidden("claude")
	cmd.AddCommand(newStrangeListCmd())
	return cmd
}

// readMessage reads a line, and the lines after it while each ends in a backslash.
func readMessage(in *bufio.Reader) (string, error) {
	var lines []string
	for {
		line, err := in.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		more := strings.HasSuffix(line, `\`)
		lines = append(lines, strings.TrimSuffix(line, `\`))
		if !more || err != nil {
			return strings.TrimSpace(strings.Join(lines, "\n")), err
		}
	}
}

// say tells Strange a message, prints its answer as it comes, and then the cards of what it proposed, asking what to
// do with each when ask is set.
func say(ctx context.Context, s *strange.Strange, conversation, text string, out io.Writer, in *bufio.Reader, ask bool) error {
	turn, err := s.Say(ctx, conversation, text, printer(out))
	for _, p := range turn.Proposals {
		decide(ctx, s, p, out, in, ask)
	}
	return err
}

// printer prints what Strange says as it says it, and each tool it uses in a line of its own.
func printer(out io.Writer) func(agent.Event) {
	return func(e agent.Event) {
		for _, p := range strange.Parts(e) {
			switch {
			case p.Tool == "propose":
				fmt.Fprintln(out, "  · propose")
			case p.Tool != "":
				fmt.Fprintln(out, "  · "+strings.TrimSpace(p.Tool+" "+arguments(p.Input)))
			default:
				fmt.Fprintln(out, p.Text)
			}
		}
	}
}

func arguments(input map[string]any) string {
	keys := make([]string, 0, len(input))
	for k := range input {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, input[k]))
	}
	return clip(strings.Join(parts, " "), 80)
}

// replay prints the last messages of a conversation.
func replay(st *store.Store, c store.Conversation, out io.Writer) error {
	msgs, err := st.Messages(c.ID, 10)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "conversation %s: %s\n", c.ID, c.Title)
	for _, m := range msgs {
		switch m.Role {
		case store.User:
			fmt.Fprintf(out, "\nyou> %s\n", m.Text)
		case store.Strange:
			fmt.Fprintf(out, "\n%s\n", m.Text)
		default:
			fmt.Fprintf(out, "\n(kamar) %s\n", m.Text)
		}
	}
	return nil
}

// decide shows a proposal's card and, when ask is set, asks what to do with it and does it; otherwise, or when the
// answer is to decide later, says how.
func decide(ctx context.Context, s *strange.Strange, p store.Proposal, out io.Writer, in *bufio.Reader, ask bool) {
	card(out, p)
	later := fmt.Sprintf("it waits: kamar approve %s [items], or kamar reject %s", p.ID, p.ID)
	if !ask {
		fmt.Fprintln(out, later)
		return
	}
	for {
		fmt.Fprint(out, "Approve? a = all, the numbers to keep (1 3), n = none, Enter = later: ")
		line, err := in.ReadString('\n')
		keep, valid := answer(line, len(p.Items))
		switch {
		case valid && keep == nil && strings.TrimSpace(line) == "":
			fmt.Fprintln(out, later)
			return
		case valid:
			decided, derr := s.Decide(ctx, p.ID, keep, false)
			if derr != nil {
				fmt.Fprintln(out, "kamar:", derr)
				return
			}
			outcomes(out, decided)
			return
		case err != nil:
			fmt.Fprintln(out, later)
			return
		}
		fmt.Fprintf(out, "items go from 1 to %d\n", len(p.Items))
	}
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
	for i, it := range p.Items {
		what := "dropped"
		if it.Kept {
			what = it.Outcome
		}
		fmt.Fprintf(out, "  %d. %s\n", i+1, what)
	}
}

// terminal reports whether r is a person at a terminal, who can answer a card.
func terminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && (isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd()))
}

func newStrangeListCmd() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List Strange's conversations and digests, the latest first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			convs, err := k.store.Conversations(limit)
			if err != nil {
				return err
			}
			if len(convs) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no conversations yet: kamar strange starts one")
				return nil
			}
			pending, err := k.store.Proposals("", true, 500)
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tKIND\tACTIVE\tTITLE\tWAITING")
			for _, c := range convs {
				waiting := ""
				if n := countIn(pending, c.ID); n > 0 {
					waiting = fmt.Sprintf("%d proposals", n)
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", c.ID, c.Kind, age(c.Updated), clip(c.Title, 60), waiting)
			}
			return w.Flush()
		},
	}
	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "how many to list")
	return cmd
}

func countIn(ps []store.Proposal, conversation string) int {
	n := 0
	for _, p := range ps {
		if p.Conversation == conversation {
			n++
		}
	}
	return n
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
			decided, err := s.Decide(cmd.Context(), p.ID, keep, start)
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
			decided, err := s.Decide(cmd.Context(), args[0], nil, false)
			if err != nil {
				return err
			}
			outcomes(cmd.OutOrStdout(), decided)
			return nil
		},
	}
}

func newDigestCmd() *cobra.Command {
	var since, claude string
	cmd := &cobra.Command{
		Use:   "digest [what to tell]",
		Short: "Have Strange tell what happened: everything, or what you ask",
		Long: `Have Strange write a digest of what kamar recorded: everything since the last digest, or a day back
before any, or what you ask in your own words, such as "what reached production this week and why". It is a
conversation of its own: go on asking with kamar strange and its id.

kamar serve also writes the digests listed in kamar.yaml on their own, at a time of day or every so often:

  digests:
    - name: morning
      at: "09:00"
      days: [mon, tue, wed, thu, fri]
      ask: Everything since the last one, what needs me first.
    - name: production
      every: 24h
      ask: What reached production, and why.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			k, s, err := openStrange(claude)
			if err != nil {
				return err
			}
			defer k.Close()
			now := time.Now()
			last, err := k.store.LastDigest("")
			if err != nil {
				return err
			}
			from := strange.Window(config.Digest{}, last, now)
			if since != "" {
				if from, err = mcp.Since(since, now); err != nil {
					return errors.New(strings.Replace(err.Error(), "since", "--since", 1))
				}
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			out := cmd.OutOrStdout()
			turn, err := s.Digest(ctx, "", strings.Join(args, " "), from, printer(out))
			for _, p := range turn.Proposals {
				decide(ctx, s, p, out, bufio.NewReader(cmd.InOrStdin()), terminal(cmd.InOrStdin()))
			}
			if turn.Conversation.ID != "" {
				fmt.Fprintf(out, "\ngo on with: kamar strange %s\n", turn.Conversation.ID)
			}
			return err
		},
	}
	cmd.Flags().StringVar(&since, "since", "", "tell from this time, or this long ago, such as 24h or 7d (default: the last digest)")
	cmd.Flags().StringVar(&claude, "claude", "", "the claude binary to run")
	_ = cmd.Flags().MarkHidden("claude")
	return cmd
}
