package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/web"
)

func newServeCmd() *cobra.Command {
	var af agentFlags
	var agents int
	var pause5h, pauseWeek float64
	var watchTime time.Duration
	var listen string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the queued tasks, several at once",
		Long: "Run the tasks queued with kamar add, up to --agents at once, each as kamar run would, and\n" +
			"open the draft pull requests of those that asked for one.\n\n" +
			"Each run reports how much of the Claude plan is used; once the five-hour window or the week\n" +
			"reach --pause-5h or --pause-week percent, no new task starts until that window starts over.\n" +
			"The running ones finish. Ctrl-C stops the running agents, and their tasks are marked failed.\n\n" +
			"kamar's apps reach it at --listen: the desktop app, a phone or a browser, each paired once\n" +
			"with kamar pair and the code it shows.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			out := &lockedWriter{w: cmd.OutOrStdout()}
			f, err := af.factory(k.data, nil)
			if err != nil {
				return err
			}
			say := func(line string) { fmt.Fprintf(out, "%s %s\n", time.Now().Format("15:04:05"), line) }
			in, err := linearIntake(k.store, say)
			if err != nil {
				return err
			}
			every, err := pollEvery(in)
			if err != nil {
				return err
			}
			e := k.exec(f)
			w := &queue.Worker{
				Exec:    e,
				Agents:  agents,
				Pause:   plan.Limits{FiveHour: pause5h / 100, SevenDay: pauseWeek / 100},
				Say:     say,
				OnEvent: func(id string, e agent.Event) { show(out, "["+id+"]")(e) },
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			st, err := k.strange(cfg, af.claude)
			if err != nil {
				return err
			}
			w.Exec.OnFinish = st.Finished
			var ln net.Listener
			if listen != "" {
				if ln, err = net.Listen("tcp", listen); err != nil {
					return fmt.Errorf("--listen %s: %w", listen, err)
				}
			}
			exec := w.Exec
			apps := &api.Server{Store: k.store, Strange: st, Data: k.data, Web: web.Handler(), Sources: sources(cfg, k.data),
				Tools: &mcp.Server{Store: k.store, Config: cfg, Version: release,
					Publish: func(ctx context.Context, t store.Task) (github.Opened, error) { return exec.Publish(ctx, t) }}}
			w.OnEvent = func(id string, e agent.Event) {
				show(out, "["+id+"]")(e)
				apps.Agent(id, e)
			}
			if in != nil {
				w.Intake, w.PollEvery = in, every
				w.Exec.OnFinish = func(ctx context.Context, id string) {
					in.Finished(ctx, id)
					st.Finished(ctx, id)
				}
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			say(fmt.Sprintf("serving the queue with up to %d agents at once, committing as %s <%s>; Ctrl-C stops it",
				max(agents, 1), f.Identity.Name, f.Identity.Email))
			if in != nil {
				say(fmt.Sprintf("taking open issues labeled %q from Linear teams %v every %s", in.Config.Linear.Label, in.Teams(), every))
			}
			watched := make(chan struct{})
			if wt, err := watcher(k, &af, say); err == nil && watchTime > 0 {
				say(fmt.Sprintf("following the pull requests and releases of %d repositories every %s", len(wt.Config.Repos), watchTime))
				go func() {
					defer close(watched)
					watchEvery(ctx, wt, watchTime, w.Pause, k.store, say)
				}()
			} else {
				close(watched)
			}
			served := make(chan error, 1)
			if ln != nil {
				say(fmt.Sprintf("kamar's apps reach it at http://%s; pair one with kamar pair <code>", ln.Addr()))
				go func() { served <- apps.ServeListener(ctx, ln) }()
			} else {
				served <- nil
			}
			digested := make(chan struct{})
			if len(cfg.Digests) > 0 {
				var names []string
				for _, d := range cfg.Digests {
					names = append(names, d.Name)
				}
				say(fmt.Sprintf("writing kamar.yaml's digests when they come due: %s", strings.Join(names, ", ")))
				go func() {
					defer close(digested)
					st.RunDigests(ctx, cfg.Digests, time.Minute, say)
				}()
			} else {
				close(digested)
			}
			err = w.Run(ctx)
			stop()
			<-watched
			<-digested
			if serr := <-served; err == nil {
				err = serr
			}
			return err
		},
	}
	af.bind(cmd)
	cmd.Flags().IntVar(&agents, "agents", 2, "the most agents at once")
	cmd.Flags().Float64Var(&pause5h, "pause-5h", 90, "stop taking tasks at this percent of the plan's five-hour window (0: never)")
	cmd.Flags().Float64Var(&pauseWeek, "pause-week", 90, "stop taking tasks at this percent of the plan's week (0: never)")
	cmd.Flags().StringVar(&listen, "listen", "127.0.0.1:7473", "where kamar's apps reach it: the API and the interface (empty: nowhere)")
	cmd.Flags().DurationVar(&watchTime, "watch", 5*time.Minute, "how often to read the pull requests and releases of kamar.yaml's repositories and brief them (0: never)")
	return cmd
}

// sources are the kinds of things the apps may attach to a message for Strange beyond what kamar keeps itself: the
// branches of kamar.yaml's repositories, and their issues on GitHub and Linear when kamar has the keys to read them.
func sources(cfg config.Config, data string) map[string]api.Source {
	out := map[string]api.Source{"branch": &api.Branches{Repos: cfg.Repos, Data: data}}
	if path, err := github.TokenFile(); err == nil {
		if _, err := github.ReadToken(path); err == nil && len(cfg.Repos) > 0 {
			out["issue"] = &api.GitHubIssues{Repos: cfg.Repos, Access: githubAccess()}
		}
	}
	if path, err := linear.KeyFile(); err == nil {
		if key, err := linear.ReadKey(path); err == nil {
			var teams []string
			for _, r := range cfg.Repos {
				if r.Linear.Team != "" && !slices.Contains(teams, r.Linear.Team) {
					teams = append(teams, r.Linear.Team)
				}
			}
			out["linear"] = api.LinearIssues{Client: linear.Client{Key: key}, Teams: teams}
		}
	}
	return out
}

// lockedWriter keeps the lines of agents that run at once from mixing.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
