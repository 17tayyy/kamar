package main

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/secretproxy"
)

// show prints what an agent does as it does it: each tool it uses and the first line of what it says, after prefix.
func show(out io.Writer, prefix string) func(agent.Event) {
	var mu sync.Mutex
	return func(e agent.Event) {
		if e.Type != "assistant" {
			return
		}
		var m struct {
			Message struct {
				Content []struct {
					Type  string         `json:"type"`
					Text  string         `json:"text"`
					Name  string         `json:"name"`
					Input map[string]any `json:"input"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(e.Raw, &m) != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, c := range m.Message.Content {
			switch c.Type {
			case "tool_use":
				fmt.Fprintf(out, "%s  > %s %s\n", prefix, c.Name, clip(brief(c.Input), 90))
			case "text":
				if line := firstLine(c.Text); line != "" {
					fmt.Fprintf(out, "%s  . %s\n", prefix, clip(line, 100))
				}
			}
		}
	}
}

func brief(input map[string]any) string {
	for _, k := range []string{"command", "file_path", "pattern", "path", "url", "description"} {
		if v, ok := input[k].(string); ok {
			if k == "file_path" {
				return filepath.Base(v)
			}
			return firstLine(v)
		}
	}
	return ""
}

// report tells how a task went. What the agent said goes in its round, but for a report, which goes once, at the end.
func report(out io.Writer, r factory.Report) {
	spent := factory.Spent(&r)
	fmt.Fprintln(out)
	if r.Worktree.Branch != "" {
		fmt.Fprintf(out, "task %s on %s, from %s\n", r.ID, r.Worktree.Branch, r.Worktree.Base)
	}
	for i := range r.Rounds {
		rd := &r.Rounds[i]
		fmt.Fprintf(out, "round %d\n", rd.Number)
		if a := &rd.Agent; a.SessionID != "" {
			fmt.Fprintf(out, "  agent: %s in %d turns, %s, about $%.2f\n", a.Subtype, a.Turns, a.Duration.Round(time.Second), spent[a])
			if a.Denials > 0 {
				fmt.Fprintf(out, "    %d tool uses were denied\n", a.Denials)
			}
			asked := rd.Asked != "" || r.Secret != "" && i == len(r.Rounds)-1
			if text := strings.TrimSpace(a.Text); text != "" && (r.Written == "" || a.IsError || asked) {
				fmt.Fprintln(out, "    says: "+strings.ReplaceAll(text, "\n", "\n          "))
			}
		}
		if rd.CommittedBy {
			fmt.Fprintln(out, "  kamar committed what the agent left uncommitted")
		}
		for _, g := range rd.Gates {
			switch {
			case g.Skipped != "":
				fmt.Fprintf(out, "  skip %s: %s\n", g.Gate.Name, g.Skipped)
			case g.OK:
				fmt.Fprintf(out, "  ok   %s (%s)\n", g.Gate.Name, g.Duration.Round(100*time.Millisecond))
			case g.TimedOut:
				fmt.Fprintf(out, "  FAIL %s: took too long\n", g.Gate.Name)
			default:
				fmt.Fprintf(out, "  FAIL %s: exit %d\n", g.Gate.Name, g.ExitCode)
			}
			if !g.OK && g.Output != "" {
				fmt.Fprintln(out, "       "+strings.ReplaceAll(lastLines(g.Output, 15), "\n", "\n       "))
			}
		}
		if v := rd.Review; v != nil {
			if a := &v.Agent; a.SessionID != "" {
				fmt.Fprintf(out, "  reviewer: %d turns, %s, about $%.2f\n", a.Turns, a.Duration.Round(time.Second), spent[a])
			}
			switch {
			case v.Tampered:
				fmt.Fprintln(out, "  review: the reviewer changed files, and kamar undid them")
			case v.Problem() != "":
				fmt.Fprintln(out, "  review: no verdict: "+v.Problem())
			case v.Approved():
				fmt.Fprintln(out, "  review: approved. "+v.Summary)
			default:
				fmt.Fprintln(out, "  review: changes asked. "+v.Summary)
			}
			if v.Since != "" {
				fmt.Fprintf(out, "    it read only what changed since %.7s, which was approved before\n", v.Since)
				if r.TrialStands(i) {
					fmt.Fprintf(out, "    nothing that may run changed since: the trial of round %d stands\n", rd.Kept)
				}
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
	if r.ReportOnly {
		written(out, r)
	} else if len(r.Commits) > 0 {
		fmt.Fprintln(out, "commits:")
		for _, c := range r.Commits {
			fmt.Fprintln(out, "  "+c)
		}
		fmt.Fprintln(out, "changes: "+r.DiffStat)
	} else if len(r.Rounds) > 0 {
		fmt.Fprintln(out, "commits: none")
	}
	secretsLines(out, r.ReadSecrets, r.HostedSecrets, r.Leaks)
	if u := r.Usage(); !u.SevenDay.ResetsAt.IsZero() {
		fmt.Fprintf(out, "plan at %.0f%% of 5 h and %.0f%% of the week\n", 100*u.FiveHour.Utilization, 100*u.SevenDay.Utilization)
	}
	if r.Worktree.Dir != "" {
		fmt.Fprintln(out, "worktree: "+r.Worktree.Dir)
	}
	if l := r.Last().Log; l != "" {
		fmt.Fprintln(out, "events: "+filepath.Dir(l))
	}
	switch v := r.Last().Review; {
	case r.Done() && v != nil && v.Problem() != "":
		fmt.Fprintln(out, "not done: "+v.Problem())
	case r.Done():
		fmt.Fprintln(out, "done")
	case r.NeedsHuman && r.Why != "":
		// Before any round too, as when Claude Code could not run to plan the task.
		fmt.Fprintln(out, "needs a human: "+r.Why)
	case len(r.Rounds) == 0:
	case r.Question != "":
		fmt.Fprintln(out, "asks the user: "+r.Question)
	case r.NeedsHuman:
		fmt.Fprintln(out, "needs a human: "+r.Why)
	default:
		fmt.Fprintln(out, "not done: "+r.Why)
	}
}

// written tells the report a task ended with, the issues it proposes and what its agent changed all the same.
func written(out io.Writer, r factory.Report) {
	if r.Written != "" {
		fmt.Fprintf(out, "report:\n\n%s\n\n", r.Written)
	}
	if len(r.Issues) > 0 {
		fmt.Fprintf(out, "issues it proposes:\n%s\n", factory.ListIssues(r.Issues))
	}
	if len(r.Unpublished) > 0 {
		fmt.Fprintln(out, "changed all the same, which kamar does not publish: "+strings.Join(r.Unpublished, ", "))
	}
}

// secretsLines tells which secrets the agent of a task could read, which it only had a marker of, and the requests cut.
func secretsLines(out io.Writer, read, hosted []string, leaks []secretproxy.Leak) {
	if len(read) > 0 {
		fmt.Fprintln(out, "secrets the agent could read: "+strings.Join(read, ", "))
	}
	if len(hosted) > 0 {
		fmt.Fprintln(out, "secrets it only had a marker of: "+strings.Join(hosted, ", "))
	}
	for _, l := range leaks {
		fmt.Fprintf(out, "kamar cut %s on its way to %s\n", l.Name, l.Host)
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func lastLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
