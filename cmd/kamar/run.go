package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
)

func newRunCmd() *cobra.Command {
	var (
		source, base, text, textFile, model, effort, claude, author string
		gateFlags                                                   []string
		maxTurns                                                    int
		openPR                                                      bool
		agentTime, gateTime                                         time.Duration
	)
	cmd := &cobra.Command{
		Use:   "run --repo <path-or-url> --task <text>",
		Short: "Run one task on a repository: an agent makes the change on a branch and the gates judge it",
		Long: "Run one task on a repository: an agent makes the change on a branch of its own and the\n" +
			"gates judge it.\n\n" +
			"kamar keeps its own clone of the repository, which cannot push, and works in a worktree of\n" +
			"it, so your checkout is never touched. The agent is Claude Code, apart from your own\n" +
			"settings, plugins and MCP servers; what it leaves uncommitted, kamar commits. Each --gate\n" +
			"is a shell command run in the worktree after the agent, as NAME=COMMAND or COMMAND.\n\n" +
			"The worktree, the branch and every event of the run stay under kamar's data folder\n" +
			"(KAMAR_DATA, or ~/.local/share/kamar). The exit status is 0 only when the agent finished,\n" +
			"left commits and every gate passed.\n\n" +
			"With --pr, a done task's branch is pushed to the repository's GitHub origin and gets a\n" +
			"draft pull request, with the token in ~/.config/kamar/github-token: a fine-grained token\n" +
			"with access to the repositories kamar works on, Contents and Pull requests set to read and\n" +
			"write, in a file only you can read. Agents never see it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if textFile != "" {
				data, err := os.ReadFile(textFile)
				if err != nil {
					return err
				}
				text = string(data)
			}
			if strings.TrimSpace(text) == "" {
				return errors.New("say what to do with --task or --task-file")
			}
			data, err := dataDir()
			if err != nil {
				return err
			}
			id, err := identity(author)
			if err != nil {
				return err
			}
			var pub *github.Publisher
			if openPR {
				if pub, err = publisher(cmd, source); err != nil {
					return err
				}
			}
			out := cmd.OutOrStdout()
			f := factory.Factory{
				Identity: id,
				Data:     data,
				Runner:   agent.Runner{Binary: claude, OnEvent: show(out)},
				Model:    model, Effort: effort,
				Limits: factory.Limits{MaxTurns: maxTurns, Agent: agentTime, Gate: gateTime},
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			fmt.Fprintf(out, "kamar: the agent is working, committing as %s <%s>; Ctrl-C stops it\n", id.Name, id.Email)
			task := factory.Task{Source: source, Base: base, Text: text, Gates: parseGates(gateFlags)}
			r, err := f.Implement(ctx, task)
			report(out, r)
			if err != nil {
				return err
			}
			if !r.Done() {
				return errQuiet
			}
			if pub != nil {
				pr, err := f.Publish(ctx, r, task, pub)
				if err != nil {
					return err
				}
				fmt.Fprintf(out, "draft pull request #%d: %s\n", pr.Number, pr.URL)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&source, "repo", "", "the repository: a path or a URL git can clone")
	cmd.Flags().StringVar(&text, "task", "", "what to do")
	cmd.Flags().StringVar(&textFile, "task-file", "", "read what to do from this file")
	cmd.Flags().StringVar(&base, "base", "", "the branch to start from (default: the repository's default branch)")
	cmd.Flags().StringArrayVar(&gateFlags, "gate", nil, "a check to run after the agent, NAME=COMMAND or COMMAND (repeatable)")
	cmd.Flags().IntVar(&maxTurns, "max-turns", 0, "the most turns the agent may take (default 60)")
	cmd.Flags().DurationVar(&agentTime, "timeout", 0, "the most time the agent may take (default 30m)")
	cmd.Flags().DurationVar(&gateTime, "gate-timeout", 0, "the most time each gate may take (default 15m)")
	cmd.Flags().StringVar(&model, "model", "", "the model the agent uses (default: Claude Code's)")
	cmd.Flags().StringVar(&effort, "effort", "", "the agent's effort level (default: Claude Code's)")
	cmd.Flags().BoolVar(&openPR, "pr", false, "push a done task's branch and open a draft pull request on GitHub")
	cmd.Flags().StringVar(&author, "author", "", `who the commits are by, as "Name <email>" (default: your git identity)`)
	cmd.Flags().StringVar(&claude, "claude", "", "the claude binary to run")
	_ = cmd.Flags().MarkHidden("claude")
	_ = cmd.MarkFlagRequired("repo")
	cmd.MarkFlagsMutuallyExclusive("task", "task-file")
	return cmd
}

// publisher is how a done task reaches GitHub: the repository its source stands for, and kamar's token, both checked
// before any agent runs.
func publisher(cmd *cobra.Command, source string) (*github.Publisher, error) {
	path, err := github.TokenFile()
	if err != nil {
		return nil, err
	}
	token, err := github.ReadToken(path)
	if err != nil {
		return nil, err
	}
	r, err := github.Upstream(cmd.Context(), source)
	if err != nil {
		return nil, err
	}
	c := github.Client{Token: token}
	if err := c.CheckAccess(cmd.Context(), r); err != nil {
		return nil, err
	}
	return &github.Publisher{Repo: r, Client: c}, nil
}

// identity is who the commits are by: the one given as "Name <email>", or the user's own in git's global settings.
func identity(given string) (repo.Identity, error) {
	if given != "" {
		name, email, ok := strings.Cut(strings.TrimSuffix(strings.TrimSpace(given), ">"), "<")
		if !ok || strings.TrimSpace(name) == "" || !strings.Contains(email, "@") {
			return repo.Identity{}, fmt.Errorf("--author %q: write it as \"Name <email>\"", given)
		}
		return repo.Identity{Name: strings.TrimSpace(name), Email: strings.TrimSpace(email)}, nil
	}
	var id repo.Identity
	for key, to := range map[string]*string{"user.name": &id.Name, "user.email": &id.Email} {
		out, err := exec.Command("git", "config", "--global", "--get", key).Output()
		if err != nil {
			return id, fmt.Errorf("git has no %s: set it, or pass --author \"Name <email>\"", key)
		}
		*to = strings.TrimSpace(string(out))
	}
	return id, nil
}

func parseGates(flags []string) []gates.Gate {
	gs := make([]gates.Gate, 0, len(flags))
	for _, f := range flags {
		name, command, ok := strings.Cut(f, "=")
		if !ok || strings.ContainsAny(name, " \t'\"") {
			name, command = strings.Fields(f + " gate")[0], f
		}
		gs = append(gs, gates.Gate{Name: name, Command: command})
	}
	return gs
}

// show prints what the agent does as it does it: each tool it uses and the first line of what it says.
func show(out io.Writer) func(agent.Event) {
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
		for _, c := range m.Message.Content {
			switch c.Type {
			case "tool_use":
				fmt.Fprintf(out, "  > %s %s\n", c.Name, clip(brief(c.Input), 90))
			case "text":
				if line := firstLine(c.Text); line != "" {
					fmt.Fprintf(out, "  . %s\n", clip(line, 100))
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

func report(out io.Writer, r factory.Report) {
	fmt.Fprintln(out)
	if r.Worktree.Branch != "" {
		fmt.Fprintf(out, "task %s on %s, from %s\n", r.ID, r.Worktree.Branch, r.Worktree.Base)
	}
	if a := r.Agent; a.SessionID != "" {
		fmt.Fprintf(out, "agent: %s in %d turns, %s, about $%.2f", a.Subtype, a.Turns, a.Duration.Round(time.Second), a.CostUSD)
		if u := a.Usage; !u.SevenDay.ResetsAt.IsZero() {
			fmt.Fprintf(out, "; plan at %.0f%% of 5 h and %.0f%% of the week", 100*u.FiveHour.Utilization, 100*u.SevenDay.Utilization)
		}
		fmt.Fprintln(out)
		if a.Denials > 0 {
			fmt.Fprintf(out, "  %d tool uses were denied\n", a.Denials)
		}
		if text := strings.TrimSpace(a.Text); text != "" {
			fmt.Fprintln(out, "  says: "+strings.ReplaceAll(text, "\n", "\n        "))
		}
	}
	if len(r.Commits) > 0 {
		fmt.Fprintln(out, "commits:")
		for _, c := range r.Commits {
			fmt.Fprintln(out, "  "+c)
		}
		if r.CommittedBy {
			fmt.Fprintln(out, "  (the last one is kamar's, with what the agent left uncommitted)")
		}
		fmt.Fprintln(out, "changes: "+r.DiffStat)
	} else if r.Agent.SessionID != "" {
		fmt.Fprintln(out, "commits: none")
	}
	if len(r.Gates) > 0 {
		fmt.Fprintln(out, "gates:")
		for _, g := range r.Gates {
			switch {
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
	}
	if r.Worktree.Dir != "" {
		fmt.Fprintln(out, "worktree: "+r.Worktree.Dir)
	}
	if r.Log != "" {
		fmt.Fprintln(out, "events: "+r.Log)
	}
	if r.Agent.SessionID != "" {
		if r.Done() {
			fmt.Fprintln(out, "done")
		} else {
			fmt.Fprintln(out, "not done")
		}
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
