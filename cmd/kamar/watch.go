package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/upgrade"
	"github.com/17tayyy/kamar/internal/watch"
)

func newSyncCmd() *cobra.Command {
	var af agentFlags
	var briefs int
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Read the pull requests and releases of kamar's repositories now, and brief the pull requests",
		Long: "Read the pull requests and releases of the repositories in kamar.yaml now, everyone's and not\n" +
			"only kamar's, and brief up to --briefs of the pull requests that need it: an agent that only\n" +
			"reads writes what a person needs to know to merge each one. kamar serve does this every few\n" +
			"minutes. A release is a tag that matches the repository's release.tags (\"v*\" by default), or\n" +
			"every merge into its release.branch.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			out := cmd.OutOrStdout()
			w, err := watcher(k, &af, func(line string) { fmt.Fprintln(out, line) })
			if err != nil {
				return err
			}
			if err := w.Sync(cmd.Context()); err != nil {
				return err
			}
			if err := w.SettleBriefs(); err != nil {
				return err
			}
			n, err := w.BriefNext(cmd.Context(), briefs)
			if err != nil {
				return err
			}
			wanting, _ := w.Wanting()
			fmt.Fprintf(out, "briefed %d pull requests; %d still want a brief\n", n, len(wanting))
			return nil
		},
	}
	af.bind(cmd)
	cmd.Flags().IntVar(&briefs, "briefs", 10, "the most pull requests to brief now")
	return cmd
}

// watcher follows the repositories of kamar.yaml with kamar's GitHub token.
func watcher(k *kamar, af *agentFlags, say func(string)) (*watch.Watcher, error) {
	c, err := openConfig(&upgrade.Updater{Data: k.data, Version: release})
	if err != nil {
		return nil, err
	}
	if len(c.Get().Repos) == 0 {
		return nil, fmt.Errorf("kamar has no repositories yet: add them in the app's Settings, or in kamar.yaml as kamar linear --help shows")
	}
	f, err := af.factory(k.data, nil)
	if err != nil {
		return nil, err
	}
	return &watch.Watcher{Store: k.store, Factory: k.exec(c, f).Factory, Config: c, GitHub: githubAccess(), Say: say}, nil
}

// mendedEvery is how often kamar looks for merged pull requests whose days after the merge passed.
const mendedEvery = 6 * time.Hour

// watchEvery follows the pull requests every so often until ctx ends, and at once when woken, as when the user asks for
// a brief, briefing at most a few at a time and none while planHeld says why the plan keeps kamar's own agents from
// starting. decide, at the start of each pass, answers the decisions of briefs that wait, as those kamar sync wrote.
func watchEvery(ctx context.Context, w *watch.Watcher, every time.Duration, planHeld func() string, s *store.Store, say func(string), wake <-chan struct{}, work *busy.Work, decide func(context.Context)) {
	doing := func(kind string, do func() error) error {
		defer work.Start(kind)()
		return do()
	}
	var unconnected saidOnce
	var counted time.Time
	for {
		decide(ctx)
		if err := unconnected.filter(w.Sync(ctx), say); err != nil && ctx.Err() == nil {
			say("watching: " + err.Error())
		}
		if err := doing(busy.Merge, func() error { return w.Follow(ctx) }); err != nil && ctx.Err() == nil {
			say(err.Error())
		}
		if err := w.StopReviews(ctx); err != nil && ctx.Err() == nil {
			say("reviewing pull requests: " + err.Error())
		}
		if time.Since(counted) >= mendedEvery {
			more, err := w.AfterMerge(ctx)
			if err != nil && ctx.Err() == nil {
				say(err.Error())
			}
			if !more {
				counted = time.Now()
			}
		}
		// While an update of kamar holds the server, the briefs and notes wait for the new kamar.
		held, _, _, _ := s.ServerHeld()
		if !held && planHeld() == "" {
			if err := doing(busy.Summary, func() error { _, err := w.BriefNext(ctx, 5); return err }); err != nil && ctx.Err() == nil {
				say("briefing: " + err.Error())
			}
		}
		// After the briefs, for each review to have that of its pull request.
		if err := w.ReviewNext(ctx); err != nil && ctx.Err() == nil {
			say("reviewing pull requests: " + err.Error())
		}
		if !held && planHeld() == "" {
			if err := doing(busy.Notes, func() error { _, err := w.NotesNext(ctx, 2); return err }); err != nil && ctx.Err() == nil {
				say("writing release notes: " + err.Error())
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		case <-wake:
		}
	}
}

// decideEvery calls decide every interval until ctx ends, for a kamar serve that does not follow pull requests itself.
func decideEvery(ctx context.Context, every time.Duration, decide func(context.Context)) {
	for {
		decide(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

func newPRsCmd() *cobra.Command {
	var all bool
	var limit int
	cmd := &cobra.Command{
		Use:   "prs",
		Short: "List the open pull requests waiting for a merge, each with what it does and why",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			pulls, err := k.store.Pulls("", !all, limit)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(pulls) == 0 {
				fmt.Fprintln(out, "no open pull requests: kamar sync reads them")
				return nil
			}
			overlaps := watch.Overlaps(pulls)
			for _, p := range pulls {
				listPull(out, p, overlaps[fmt.Sprintf("%s#%d", p.Repo, p.Pull.Number)])
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "list merged and closed pull requests too")
	cmd.Flags().IntVarP(&limit, "limit", "n", 30, "how many to list")
	return cmd
}

func listPull(out io.Writer, p store.Pull, overlap []int) {
	state := ""
	switch {
	case p.Pull.Merged != nil:
		state = " merged"
	case !p.Pull.Open():
		state = " closed"
	case p.Pull.Draft:
		state = " draft"
	}
	fmt.Fprintf(out, "%s#%d%s  %s  %s  %s\n", p.Repo, p.Pull.Number, state, p.Pull.Author, age(p.Pull.Updated), p.Pull.Title)
	b, ok := pullBrief(p)
	switch {
	case !ok:
		fmt.Fprintln(out, "    no brief yet")
	case !b.Good():
		fmt.Fprintln(out, "    the brief failed: "+b.Error)
	default:
		fmt.Fprintln(out, "    "+b.Summary)
		if b.Why != "" {
			fmt.Fprintln(out, "    why: "+b.Why)
		}
		fresh := 0
		for _, r := range b.Risks {
			if r.Level == "high" {
				fmt.Fprintln(out, "    high risk: "+r.What)
			}
			if r.New {
				fresh++
			}
		}
		if fresh > 0 || len(b.Resolved) > 0 {
			risks := "risks"
			if fresh == 1 {
				risks = "risk"
			}
			fmt.Fprintf(out, "    since the brief of %s: %d new %s, %d resolved\n", short(b.Before), fresh, risks, len(b.Resolved))
		}
		if b.Beyond != "" {
			fmt.Fprintln(out, "    beyond what it was asked: "+b.Beyond)
		}
		if b.Mixed != "" {
			fmt.Fprintln(out, "    mixes: "+b.Mixed)
		}
		switch {
		case unsettled(p, b):
			fmt.Fprintln(out, "    (kamar's reviewer no longer approves it: its brief is to be written again)")
		case p.Stale():
			fmt.Fprintln(out, "    (the brief read an older commit)")
		}
	}
	if len(overlap) > 0 {
		fmt.Fprintf(out, "    touches the same files as %s\n", numbers(overlap))
	}
}

func newPRCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "pr <owner/name#number>",
		Short: "Show a pull request's brief: what it does, why, and, unless kamar's reviewer approved it, its risks and what to look at",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			name, number, err := parsePull(k.store, args[0])
			if err != nil {
				return err
			}
			p, err := k.store.GetPull(name, number)
			if err != nil {
				return err
			}
			open, _ := k.store.Pulls(name, true, 500)
			showPull(cmd.OutOrStdout(), p, watch.Overlaps(append(open, p))[fmt.Sprintf("%s#%d", name, number)], watch.WaitsTurn(k.store, p))
			return nil
		},
	}
}

// parsePull reads "owner/name#7", or "#7" or "7" when kamar follows a single repository.
func parsePull(s *store.Store, arg string) (string, int, error) {
	name, num, ok := strings.Cut(arg, "#")
	if !ok {
		name, num = "", arg
	}
	number, err := strconv.Atoi(num)
	if err != nil {
		return "", 0, fmt.Errorf("%q: write it as owner/name#number", arg)
	}
	if name != "" {
		return name, number, nil
	}
	pulls, err := s.Pulls("", false, 1000)
	if err != nil {
		return "", 0, err
	}
	repos := map[string]bool{}
	for _, p := range pulls {
		repos[p.Repo] = true
	}
	if len(repos) != 1 {
		return "", 0, fmt.Errorf("%q: say which repository, as owner/name#%d", arg, number)
	}
	for r := range repos {
		name = r
	}
	return name, number, nil
}

func showPull(out io.Writer, p store.Pull, overlap []int, turn *watch.Waiting) {
	state := p.Pull.State
	switch {
	case p.Pull.Merged != nil:
		state = "merged " + p.Pull.Merged.Local().Format("Mon 2 Jan 15:04")
	case p.Pull.Draft:
		state = "open, a draft"
	}
	fmt.Fprintf(out, "%s#%d %q by %s, %s, from %s into %s\n%s\n", p.Repo, p.Pull.Number, p.Pull.Title, p.Pull.Author, state, p.Pull.Head, p.Pull.Base, p.Pull.URL)
	if p.TaskID != "" {
		fmt.Fprintf(out, "made by kamar: kamar task %s\n", p.TaskID)
	}
	adds, dels := 0, 0
	for _, f := range p.Files {
		adds, dels = adds+f.Additions, dels+f.Deletions
	}
	fmt.Fprintf(out, "%d files, +%d -%d\n", len(p.Files), adds, dels)
	if len(overlap) > 0 {
		fmt.Fprintf(out, "touches the same files as %s\n", numbers(overlap))
	}
	if turn != nil {
		how := "conflicts with"
		if turn.Breaks {
			how = "is broken by"
		}
		off := ""
		if turn.Computer != "" {
			off = fmt.Sprintf(": %s, where its task goes on, is off", turn.Computer)
		}
		fmt.Fprintf(out, "%s %s, and waits for its turn to catch up, behind #%d%s\n", how, turn.Base, turn.Behind, off)
	}
	b, ok := pullBrief(p)
	if !ok {
		fmt.Fprintln(out, "\nno brief yet: kamar sync writes it")
		return
	}
	if !b.Good() {
		fmt.Fprintln(out, "\nthe brief failed: "+b.Error)
		return
	}
	if b.Error != "" {
		fmt.Fprintf(out, "\nthe brief of the latest commit failed: %s; this one read %s\n", b.Error, short(b.SHA))
	}
	fmt.Fprintln(out, "\n"+b.Summary)
	if b.Why != "" {
		fmt.Fprintln(out, "\nwhy: "+b.Why)
	}
	if b.Before != "" {
		fmt.Fprintf(out, "\nsince the brief of %s: %s\n", short(b.Before), b.Since)
	}
	section(out, "changes", len(b.Changes), func(i int) string {
		c := b.Changes[i]
		line := c.Area + ": " + c.What
		if len(c.Files) > 0 {
			line += " (" + strings.Join(c.Files, ", ") + ")"
		}
		return line
	})
	section(out, "decided without being asked", len(b.Decisions), func(i int) string {
		d := b.Decisions[i]
		line := d.What
		if d.Kind != "" {
			line = "[" + d.Kind + "] " + line
		}
		if d.Instead != "" {
			line += " (or: " + d.Instead + ")"
		}
		return line
	})
	section(out, "risks", len(b.Risks), func(i int) string { return riskLine(b.Risks[i]) })
	if b.Before != "" {
		section(out, "resolved since the brief of "+short(b.Before), len(b.Resolved), func(i int) string {
			r := b.Resolved[i]
			line := riskLine(r.BriefRisk)
			if r.How != "" {
				line += "\n    " + r.How
			}
			return line
		})
	}
	section(out, "look closely at", len(b.Check), func(i int) string { return b.Check[i] })
	if b.Beyond != "" {
		fmt.Fprintln(out, "\nbeyond what it was asked: "+b.Beyond)
	}
	if b.Mixed != "" {
		fmt.Fprintln(out, "\nmixes: "+b.Mixed)
	}
	note := "the current commit"
	switch {
	case unsettled(p, b):
		note = "the current commit, which kamar's reviewer no longer approves: it is to be written again, with its risks"
	case p.Stale():
		note = "an older commit than its head"
	}
	fmt.Fprintf(out, "\n(brief of %s, %s)\n", short(b.SHA), note)
}

// unsettled says the brief is to be written again though it read the head, as its reviewer no longer approves it.
func unsettled(p store.Pull, b factory.Brief) bool {
	return p.Stale() && p.BriefSHA == "" && b.SHA == p.Pull.HeadSHA
}

func riskLine(r factory.BriefRisk) string {
	line := "[" + r.Level + "] "
	if r.New {
		line = "[" + r.Level + ", new] "
	}
	if r.Area != "" {
		line += r.Area + ": "
	}
	return line + r.What
}

func section(out io.Writer, title string, n int, item func(int) string) {
	if n == 0 {
		return
	}
	fmt.Fprintln(out, "\n"+title+":")
	for i := range n {
		fmt.Fprintln(out, "  - "+item(i))
	}
}

func newReleasesCmd() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "releases",
		Short: "List what reached production in each release, and why",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			rels, err := k.store.Releases("", limit)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(rels) == 0 {
				fmt.Fprintln(out, "no releases yet: kamar sync reads them")
				return nil
			}
			for _, r := range rels {
				fmt.Fprintf(out, "%s %s, %s\n", r.Repo, r.Name, r.At.Local().Format("Mon 2 Jan 15:04"))
				if len(r.Pulls) == 0 {
					fmt.Fprintln(out, "  no pull request kamar follows")
				}
				for _, n := range r.Pulls {
					p, err := k.store.GetPull(r.Repo, n)
					if err != nil {
						fmt.Fprintf(out, "  #%d\n", n)
						continue
					}
					fmt.Fprintf(out, "  #%d %s (%s)\n", n, p.Pull.Title, p.Pull.Author)
					if b, ok := pullBrief(p); ok && b.Error == "" {
						fmt.Fprintln(out, "     "+b.Summary)
						if b.Why != "" {
							fmt.Fprintln(out, "     why: "+b.Why)
						}
					}
				}
			}
			return nil
		},
	}
	cmd.Flags().IntVarP(&limit, "limit", "n", 10, "how many releases to list")
	return cmd
}

func pullBrief(p store.Pull) (factory.Brief, bool) {
	var b factory.Brief
	if len(p.Brief) == 0 || json.Unmarshal(p.Brief, &b) != nil {
		return b, false
	}
	return b, true
}

func numbers(ns []int) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = "#" + strconv.Itoa(n)
	}
	return strings.Join(s, ", ")
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// saidOnce keeps the watch from saying every few minutes that GitHub is not connected, which the settings show: it
// says it once, and once more only after GitHub was reached in between.
type saidOnce struct{ said bool }

// filter says once that GitHub is not connected when err says so, and gives back the rest of err.
func (o *saidOnce) filter(err error, say func(string)) error {
	var errs []error
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		errs = j.Unwrap()
	} else if err != nil {
		errs = []error{err}
	}
	var rest []error
	unconnected := false
	for _, e := range errs {
		if errors.Is(e, github.ErrNotConnected) {
			unconnected = true
		} else {
			rest = append(rest, e)
		}
	}
	if unconnected && !o.said {
		say("watching: GitHub is not connected, so kamar does not follow pull requests: connect it in kamar's settings")
	}
	o.said = unconnected
	return errors.Join(rest...)
}
