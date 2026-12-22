package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/access"
	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/guard"
	"github.com/17tayyy/kamar/internal/intake"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/push"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/repos"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/upgrade"
	"github.com/17tayyy/kamar/internal/vault"
	"github.com/17tayyy/kamar/internal/watch"
	"github.com/17tayyy/kamar/internal/web"
)

func newServeCmd() *cobra.Command {
	var af agentFlags
	var agents int
	var pause5h, pauseWeek float64
	var watchTime time.Duration
	var listen string
	var accessTeam, accessAUD string
	var accessEmails, accessServices []string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the queued tasks, several at once",
		Long: "Run the tasks queued with kamar add, up to --agents at once, each as kamar run would, and\n" +
			"open the draft pull requests of those that asked for one.\n\n" +
			"Each run reports how much of the Claude plan is used; once the five-hour window or the week\n" +
			"reach --pause-5h or --pause-week percent, no new task starts until that window starts over.\n" +
			"Meanwhile kamar asks Claude Code for the plan's usage every 15 minutes, with no task, and the\n" +
			"queue goes on as soon as it is below them again.\n" +
			"The running ones finish. Ctrl-C stops the running agents, and their tasks are marked failed.\n\n" +
			"kamar's apps reach it at --listen: the desktop app, a phone or a browser, each paired once\n" +
			"with kamar pair and the code it shows.\n\n" +
			"Behind a Cloudflare tunnel, --access-team and --access-aud name its Access application, and\n" +
			"kamar answers only the requests Access signed for it, so it stays closed if the tunnel is\n" +
			"ever left open; --access-email narrows it to you, should the Access policy let in more.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) (err error) {
			if (accessTeam == "") != (accessAUD == "") {
				return errors.New("--access-team and --access-aud go together: the Access team's domain and the application's audience tag")
			}
			out := &lockedWriter{w: cmd.OutOrStdout()}
			say := func(line string) { fmt.Fprintf(out, "%s %s\n", time.Now().Format("15:04:05"), line) }
			var cfg *config.Live
			up, err := newUpdater(say, func() config.Update {
				if cfg == nil {
					return config.Update{}
				}
				return cfg.Get().Update
			})
			if err != nil {
				return err
			}
			if err := up.Started(); errors.Is(err, upgrade.ErrRolledBack) {
				return execSelf(up.Exe)
			} else if err != nil {
				say("reading how kamar's last update went: " + err.Error())
			}
			restart := make(chan struct{})
			// interrupted says whether serve was told to stop, as systemd does, which is no failure of a new version.
			interrupted := func() bool { return false }
			// Once serve has stopped, it runs the program in place now: a new version, or the one before after a
			// version on trial failed.
			defer func() {
				select {
				case <-restart:
					err = execSelf(up.Exe)
					return
				default:
				}
				if err != nil && !interrupted() && errors.Is(up.Failed(err), upgrade.ErrRolledBack) {
					err = execSelf(up.Exe)
				}
			}()
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			here := &storeQueue{s: k.store, work: &busy.Work{}}
			up.Queue = here
			f, err := af.factory(k.data, nil)
			if err != nil {
				return err
			}
			f.SweepMCP()
			if cfg, err = config.Open(""); err != nil {
				return err
			}
			// The branches of conversations in a folder go only to the repository on GitHub kamar noted of it.
			if _, err := repos.NoteGitHub(cfg); err != nil {
				say("noting the repositories on GitHub of kamar's folders: " + err.Error())
			}
			// When memory runs out, the kernel kills the agents, gates and conversations before kamar serve.
			proc.SetOOMScore(func() int { return cfg.Get().OOMScoreAdj() })
			f.Language = func() string { return cfg.Get().Strange.Language }
			f.Learn = func() bool { return cfg.Get().Learns() }
			f.LearnNotes = func() int { return cfg.Get().LearnsNotes() }
			f.ReviewNotes = func() bool { return cfg.Get().ReviewsNotes() }
			f.Agents = func() config.Agents { return cfg.Get().AgentRuns() }
			f.Rounds = func() int { return cfg.Get().ReviewRounds() }
			f.Address = func() string { return api.PublicAddress(cfg, k.data) }
			f.Pages = func(id string) []factory.PageLink {
				address := strings.TrimRight(f.Address(), "/")
				ps, err := k.store.Pages("", id)
				if err != nil || address == "" {
					return nil
				}
				links := make([]factory.PageLink, len(ps))
				for i, p := range ps {
					links[i] = factory.PageLink{Title: p.Title, URL: mcp.PageURL(address, p.ID)}
				}
				return links
			}
			e := k.exec(f)
			e.Steer = true
			e.Live = func() (time.Duration, int) {
				l := cfg.Get().Live
				return l.Interval(), l.Limit()
			}
			e.IdentityFor = func(source string) (repo.Identity, bool) {
				c := cfg.Get()
				p := c.ProjectNamed(c.ProjectOf(source))
				if p.Author == "" {
					return repo.Identity{}, false
				}
				id, err := identity(p.Author)
				return id, err == nil
			}
			w := &queue.Worker{
				Exec:    e,
				Agents:  agents,
				Pause:   plan.Limits{FiveHour: pause5h / 100, SevenDay: pauseWeek / 100},
				Say:     say,
				OnEvent: func(id string, e agent.Event) { show(out, "["+id+"]")(e) },
				ReadUsage: func(ctx context.Context) (agent.Usage, agent.Result, error) {
					ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
					defer cancel()
					return f.Runner.ReadUsage(ctx, filepath.Join(k.data, "usage"))
				},
			}
			if up.JustUpdated() {
				w.Restarted = "it updated itself to " + up.Version
			}
			st, err := k.strange(cfg, af.claude)
			if err != nil {
				return err
			}
			if n, err := st.JoinPending(); err != nil {
				say("joining the proposals of each task: " + err.Error())
			} else if n > 0 {
				say(fmt.Sprintf("joined %d proposals into the newer one of their task", n))
			}
			if n, err := st.OnePerNote(); err != nil {
				say("leaving one item waiting for each note: " + err.Error())
			} else if n > 0 {
				say(fmt.Sprintf("superseded %d proposals whose notes newer ones are about", n))
			}
			in := &liveLinear{store: k.store, cfg: cfg, say: say, address: f.Address}
			w.Intake, w.PollEvery = in, 30*time.Second
			w.Exec.OnFinish = func(ctx context.Context, id string) {
				in.Finished(ctx, id)
				st.Learned(ctx, id)
				st.Reported(ctx, id)
			}
			w.Exec.NotesFor = st.NotesFor
			w.Exec.BrainFor = st.BrainFor
			w.Exec.PreferencesFor = st.PreferencesFor
			w.Exec.ShelvesFor = st.ShelvesFor
			w.Exec.DecisionsFor = st.DecisionsFor
			w.Exec.ShelfNotesFor = st.ShelfNotesFor
			w.Exec.SetupFor = setupOf(cfg)
			w.Exec.MCPFor = mcpOf(cfg)
			w.Exec.FixesFor = func(source string) bool {
				for _, rp := range cfg.Get().Repos {
					if rp.Source == source {
						return rp.LinksFixes()
					}
				}
				return true
			}
			w.Exec.PublicFor = func(source string) bool {
				for _, rp := range cfg.Get().Repos {
					if rp.Source == source {
						return rp.Public
					}
				}
				return false
			}
			w.Exec.VerifyFor = func(source string) string {
				for _, rp := range cfg.Get().Repos {
					if rp.Source == source {
						return rp.Verify
					}
				}
				return ""
			}
			secrets := &vault.Vault{DB: k.store.DB(), KeyFile: filepath.Join(k.data, "vault.key")}
			w.Exec.SecretsFor = func(source string) map[string]string {
				env, err := secrets.Env(source)
				if err != nil {
					say("opening the secrets of " + source + ": " + err.Error())
				}
				return env
			}
			w.Exec.OnStart, w.Exec.OnPlanned, w.Exec.IssueFor = in.Started, in.Planned, in.IssueText
			var ln net.Listener
			if listen != "" {
				if ln, err = listenRetrying(cmd.Context(), listen, 30*time.Second, say); err != nil {
					return fmt.Errorf("--listen %s: %w", listen, err)
				}
			}
			exec := w.Exec
			pushKeys, err := push.LoadKeys(filepath.Join(k.data, "push.key"))
			if err != nil {
				say(fmt.Sprintf("kamar cannot send notifications: %v", err))
			}
			apps := &api.Server{Store: k.store, Strange: st, Data: k.data, Web: web.Handler(release), Sources: sources(cfg, k.data),
				Config: cfg, Keys: keys(), PushKeys: pushKeys, Version: release,
				Tools: &mcp.Server{Store: k.store, Config: cfg, Version: release, Data: k.data, Address: f.Address, Decide: st.Decide, Pause: w.Pause,
					Update: up.Status, Started: time.Now(), GitHub: github.Connected,
					Publish: func(ctx context.Context, t store.Task) (github.Opened, error) { return exec.Publish(ctx, t) }}}
			apps.OnFinish, apps.OnStart, apps.NotesFor, apps.BrainFor = w.Exec.OnFinish, w.Exec.OnStart, st.NotesFor, st.BrainFor
			apps.OnPlanned, apps.IssueFor = w.Exec.OnPlanned, w.Exec.IssueFor
			apps.ShelvesFor, apps.DecisionsFor, apps.PreferencesFor = st.ShelvesFor, st.DecisionsFor, st.PreferencesFor
			apps.ShelfNotesFor = st.ShelfNotesFor
			accounts := chatAccounts(af.claude, k.data, func() string { return cfg.Get().Chat.ClaudeConfig },
				func(_ context.Context, r account.Report) error { return apps.KeepAccount("", r) }, say)
			accounts.Extra = func() []string {
				if f := cfg.Get().ClaudeConfig; f != account.MostRoom {
					return []string{f}
				}
				return nil
			}
			apps.Accounts, apps.Vault = accounts, secrets
			account.CountSpent(k.data, say)
			if err := apps.SettlePaid(); err != nil {
				say(err.Error())
			}
			accounts.SettleTasks(apps.TasksFolder())
			w.Usage, w.Blocked, w.Unsure = apps.TasksUsage, func() string { return apps.PlanUnread("") }, accounts.Unsure
			agent.OnSignedOut = accounts.Doubt
			// What makes tasks goes by the account of the computer new ones run on.
			planUsage := func() (agent.Usage, time.Time, error) { return apps.PlanUsage(cfg.Get().Machine) }
			apps.Tools.Usage = planUsage
			chats := &chat.Host{Binary: af.claude, Data: k.data, Account: accounts.Dir, Identity: f.Identity}
			accounts.Moved = chats.Moved
			apps.RunChats(chats)
			here.chats, apps.Work = chats, here.work
			defer chats.CloseAll()
			wt := &watch.Watcher{Store: k.store, Factory: f, Config: cfg, GitHub: githubAccess(), Say: say, Closed: apps.PullClosed, Decisions: st.DecisionNotes,
				Briefed: apps.DecideAlone, Secrets: w.Exec.SecretsFor, Work: here.work}
			w.Stale, apps.Stale = wt.Stale, wt.Stale
			// A round that brought its pull request up to date while it was merged is done before anything hears it ended.
			finished := w.Exec.OnFinish
			settled := func(ctx context.Context, id string) {
				apps.RequeueUnread("")
				if t, err := k.store.Get(id); err == nil && t.State == store.Queued {
					// It waits for the subscription, and has not ended.
					return
				}
				wt.Settle(ctx, id)
				finished(ctx, id)
			}
			w.Exec.OnFinish, apps.OnFinish = settled, settled
			apps.Revert = wt.Revert
			apps.Notes, apps.Review = f.ReleaseNotes, f.ReviewInbox
			guards := &guard.Runner{Store: k.store, Config: cfg.Get, GitHub: guard.GitHub(wt.GitHub), Pause: w.Pause, Usage: planUsage, Say: say,
				Secrets: w.Exec.SecretsFor, Linear: commentOnLinear}
			apps.Tools.Errors = guards
			apps.Tools.Issues = apps.Issues
			apps.Tools.Reach, apps.Tools.Detect = apps.ReachRepo, apps.DetectLater
			apps.Tools.Accounts = apps.ChooseAccounts
			apps.Tools.PullQuestions, apps.Tools.AnswerPull = apps.PullQuestions, apps.AnswerPull
			apps.Tools.DecideAllAlone = apps.DecideAllAlone
			apps.Worktrees, apps.Publisher = f, w.Exec.Publisher
			apps.Detector = f.DetectSetup
			apps.Update = up.Status
			// The agents, setups and gates of the server's tasks take at most the memory kamar.yaml gives them, out of
			// kamar serve's own.
			mem := &memoryLimit{say: say}
			if limit := cfg.Get().Memory; limit != "" {
				mem.set(cmd.Context(), limit)
			}
			apps.Memory = mem.state
			auto := &queue.Autostart{Store: k.store, Settings: func() config.Autostart { return cfg.Get().Autostart }, Pause: w.Pause, Usage: planUsage,
				Agents: max(agents, 1), Say: say, Machine: func() string { return cfg.Get().Machine }}
			apps.Autostart = auto
			apps.Holding = func() bool {
				u, _, err := k.store.Usage()
				if err != nil {
					return false
				}
				until, _ := w.Pause.Wait(u, time.Now())
				return !until.IsZero()
			}
			if accessTeam != "" {
				apps.Access = &access.Verifier{Team: strings.TrimPrefix(strings.TrimSuffix(accessTeam, "/"), "https://"), AUD: accessAUD,
					Emails: accessEmails, Services: accessServices}
				say(fmt.Sprintf("kamar answers only what Cloudflare Access lets through, for the team %s", apps.Access.Team))
			}
			w.OnEvent = func(id string, e agent.Event) {
				show(out, "["+id+"]")(e)
				apps.Agent(id, e)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			interrupted = func() bool { return ctx.Err() != nil }
			go mem.keep(ctx, func() string { return cfg.Get().Memory })
			say(fmt.Sprintf("serving the queue with up to %d agents at once, committing as %s <%s>; Ctrl-C stops it",
				max(agents, 1), f.Identity.Name, f.Identity.Email))
			say(fmt.Sprintf("kamar's settings live in %s: the apps change them, and so can you by hand", cfg.Path()))
			if n, err := (memory.Brain{Store: k.store}).Reindex("kamar", cfg.Get().Brain.IndexBytes()); err != nil {
				say("writing the shelves' indexes from their notes: " + err.Error())
			} else if n > 0 {
				say(fmt.Sprintf("wrote the index of %d shelves from their notes", n))
			}
			if teams := (&intake.Linear{Config: cfg}).Teams(); len(teams) > 0 {
				if in.intake() == nil {
					say(fmt.Sprintf("Linear teams %v take issues, but kamar has no Linear key to read them: save one in the app's Settings", teams))
				} else {
					say(fmt.Sprintf("taking open issues labeled %q from Linear teams %v", cfg.Get().Linear.Label, teams))
				}
			}
			watched := make(chan struct{})
			if watchTime > 0 {
				say(fmt.Sprintf("following the pull requests and releases of kamar's repositories every %s", watchTime))
				wake := make(chan struct{}, 1)
				apps.WakeWatcher = func() {
					select {
					case wake <- struct{}{}:
					default:
					}
				}
				go func() {
					defer close(watched)
					watchEvery(ctx, wt, watchTime, apps.OwnHeld, k.store, say, wake, here.work, apps.DecideAllAlone)
				}()
			} else {
				close(watched)
				// The briefs of kamar sync, or a task that could not take a change, still get their decisions answered.
				go decideEvery(ctx, 5*time.Minute, apps.DecideAllAlone)
			}
			served := make(chan error, 1)
			if ln != nil {
				say(fmt.Sprintf("kamar's apps reach it at http://%s; pair one with kamar pair <code>", ln.Addr()))
				go func() { served <- apps.ServeListener(ctx, ln) }()
			} else {
				served <- nil
			}
			var once sync.Once
			up.Restart = func() {
				once.Do(func() {
					close(restart)
					stop()
					go func() {
						time.Sleep(time.Minute)
						say("kamar serve did not stop within a minute: running " + up.Exe + " anyway")
						say(execSelf(up.Exe).Error())
					}()
				})
			}
			updated := make(chan struct{})
			go func() {
				defer close(updated)
				up.Run(ctx)
			}()
			go up.Confirm(ctx, func(ctx context.Context) error { return answers(ctx, ln) })
			st.LinearKey = linearKey
			st.Held = apps.OwnHeld
			kept := make(chan struct{})
			go func() {
				defer close(kept)
				st.KeepBrain(ctx, 30*time.Minute)
			}()
			reviewed := make(chan struct{})
			go func() {
				defer close(reviewed)
				st.KeepReviewed(ctx, 2*time.Minute, time.Minute)
			}()
			shelved := make(chan struct{})
			go func() {
				defer close(shelved)
				st.KeepLibrary(ctx, time.Minute)
			}()
			// Repositories with no setup and no gates get a proposal from an agent, a minute after kamar starts.
			go func() {
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Minute):
				}
				apps.DetectMissing(ctx)
			}()
			alone := make(chan struct{})
			go func() {
				defer close(alone)
				auto.Run(ctx)
			}()
			scheduled := make(chan struct{})
			go func() {
				defer close(scheduled)
				(&queue.Schedules{Store: k.store, Config: cfg.Get, Say: say}).Run(ctx)
			}()
			accounted := make(chan struct{})
			go func() {
				defer close(accounted)
				problem := ""
				go keepTasksAccount(ctx, accounts, func() *string {
					// kamar.yaml may have changed by hand.
					err := apps.SettlePaid()
					if err != nil && err.Error() != problem {
						say(err.Error())
					}
					problem = fmt.Sprint(err)
					return apps.TasksFolder()
				})
				accounts.Run(ctx)
			}()
			guarded := make(chan struct{})
			go func() {
				defer close(guarded)
				guards.Run(ctx)
			}()
			readied := make(chan struct{})
			go func() {
				defer close(readied)
				keepReady(ctx, f, apps, cfg, k.store, say)
			}()
			err = w.Run(ctx)
			stop()
			<-updated
			<-watched
			// The checks of pull requests on their moved base end with ctx: wait for them before the store closes.
			wt.Wait()
			<-kept
			<-reviewed
			<-shelved
			<-readied
			<-alone
			<-scheduled
			<-guarded
			<-accounted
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
	cmd.Flags().StringVar(&accessTeam, "access-team", "", "the Cloudflare Access team in front of kamar, such as acme.cloudflareaccess.com")
	cmd.Flags().StringVar(&accessAUD, "access-aud", "", "the audience tag of kamar's application in Cloudflare Access")
	cmd.Flags().StringSliceVar(&accessEmails, "access-email", nil, "let in only these people, by the email Access signed for them, even if its policy lets in more")
	cmd.Flags().StringSliceVar(&accessServices, "access-service", nil, "with --access-email, also let in these Access service tokens, by client id, such as your computers'")
	cmd.Flags().DurationVar(&watchTime, "watch", 5*time.Minute, "how often to read the pull requests and releases of kamar's repositories and brief them (0: never)")
	return cmd
}

// sources are the kinds of things the apps may attach to a message for Strange beyond what kamar keeps itself: the
// branches of kamar's repositories, and their issues on GitHub and Linear once kamar has the keys to read them.
func sources(cfg *config.Live, data string) map[string]api.Source {
	return map[string]api.Source{
		"branch": &api.Branches{Config: cfg, Data: data},
		"issue":  &api.GitHubIssues{Config: cfg, Access: githubAccess(), Keyed: github.Connected},
		"linear": api.LinearIssues{Config: cfg, Key: linearKey},
	}
}

// commentOnLinear comments body on the issue of Linear issue, with kamar's Linear key.
func commentOnLinear(ctx context.Context, issue, body string) error {
	key, err := linearKey()
	if err != nil {
		return fmt.Errorf("kamar has no Linear key: %w", err)
	}
	return linear.Client{Key: key}.Comment(ctx, issue, body)
}

func linearKey() (string, error) {
	path, err := linear.KeyFile()
	if err != nil {
		return "", err
	}
	return linear.ReadKey(path)
}

// keys are the keys the apps may save in kamar's config folder, each checked against its service first.
func keys() map[string]api.Key {
	return map[string]api.Key{
		"github": {File: github.TokenFile, Who: func(ctx context.Context, key string) (string, error) {
			return github.Client{Token: key}.User(ctx)
		}},
		"linear": {File: linear.KeyFile, Who: func(ctx context.Context, key string) (string, error) {
			return linear.Client{Key: key}.Viewer(ctx)
		}},
	}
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

// keepReady has kamar's server keep a worktree ready for each of its repositories with a setup, as often as its settings
// say, while no task runs on it and it starts tasks of its own, as the factory's KeepReady does.
func keepReady(ctx context.Context, f factory.Factory, apps *api.Server, cfg *config.Live, st *store.Store, say func(string)) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(cfg.Get().ReadyInterval()):
		}
		if held, _, _, err := st.ServerHeld(); err == nil && held {
			continue
		}
		if !factory.Busy() {
			repos, err := apps.ReadyRepos(ctx, store.ServerMachine, false)
			if err != nil {
				say("keeping worktrees ready: " + err.Error())
				continue
			}
			f.KeepReady(ctx, repos, say)
		}
	}
}

// setupOf is the setup command of a repository as kamar's settings say now, which readies its new worktrees.
func setupOf(cfg *config.Live) func(source string) string {
	return func(source string) string {
		for _, rp := range cfg.Get().Repos {
			if rp.Source == source {
				return rp.Setup
			}
		}
		return ""
	}
}

// mcpOf is the MCP servers of a repository as kamar's settings say now, which the agents of its tasks may use.
func mcpOf(cfg *config.Live) func(source string) []config.MCPServer {
	return func(source string) []config.MCPServer {
		for _, rp := range cfg.Get().Repos {
			if rp.Source == source {
				return rp.MCP
			}
		}
		return nil
	}
}

// newUpdater is how kamar serve keeps itself on the newest build of kamar, as settings say.
func newUpdater(say func(string), settings func() config.Update) (*upgrade.Updater, error) {
	data, err := dataDir()
	if err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return &upgrade.Updater{Data: data, Exe: exe, Version: release, Settings: settings, Client: updateClient, Say: say}, nil
}

// updateClient reaches GitHub with the token for the repository the builds come from; an address that stands for
// GitHub's API, as in a test, gets no token.
func updateClient(_ context.Context, s config.Update, r github.Repo) (github.Client, error) {
	if api := strings.TrimSuffix(s.API, "/"); api != "" && api != "https://api.github.com" {
		return github.Client{API: api}, nil
	}
	token, err := github.TokenFor(r.Owner)
	if err != nil {
		return github.Client{}, fmt.Errorf("kamar needs a GitHub token that reaches %s, with Contents set to read (and Actions, for builds kept as artifacts), to download its builds: %w", r, err)
	}
	return github.Client{Token: token}, nil
}

// listenRetrying listens at addr, and while another program still holds it, as a kamar that is stopping does, tries
// again every second for up to patience.
func listenRetrying(ctx context.Context, addr string, patience time.Duration, say func(string)) (net.Listener, error) {
	return listenRetryingBy(ctx, addr, patience, say, time.Now, func(ctx context.Context, d time.Duration) {
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	})
}

// listenRetryingBy is listenRetrying with the clock it reads and the wait between tries given.
func listenRetryingBy(ctx context.Context, addr string, patience time.Duration, say func(string),
	now func() time.Time, wait func(context.Context, time.Duration)) (net.Listener, error) {
	deadline := now().Add(patience)
	for said := false; ; {
		ln, err := net.Listen("tcp", addr)
		if err == nil || !errors.Is(err, syscall.EADDRINUSE) || now().After(deadline) || ctx.Err() != nil {
			return ln, err
		}
		if !said {
			say(fmt.Sprintf("%s is in use: kamar tries again every second for up to %s", addr, patience))
			said = true
		}
		wait(ctx, time.Second)
	}
}

// answers says whether kamar answers at ln, with anything; with no ln, it does.
func answers(ctx context.Context, ln net.Listener) error {
	if ln == nil {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+ln.Addr().String()+"/api/me", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// storeQueue is kamar's queue, for its updates: what runs on kamar's server itself are its own tasks and
// conversations, and what work counts.
type storeQueue struct {
	s     *store.Store
	work  *busy.Work
	chats *chat.Host
}

func (q *storeQueue) Here() (map[string]int, error) {
	here := q.work.Now()
	if here == nil {
		here = map[string]int{}
	}
	n, err := q.s.RunningHere()
	if err != nil {
		return nil, err
	}
	if n > 0 {
		here[upgrade.Tasks] = n
	}
	if q.chats != nil {
		if n := q.chats.Busy(); n > 0 {
			here[upgrade.Chats] = n
		}
	}
	return here, nil
}

func (q *storeQueue) Held() (bool, time.Time, string, error) { return q.s.ServerHeld() }
func (q *storeQueue) Hold(why string) error                  { return q.s.HoldServer(why) }
func (q *storeQueue) Release() error                         { return q.s.HoldServer("") }

func (q *storeQueue) Paused() (bool, string, error) {
	paused, _, err := q.s.Paused()
	if err != nil || !paused {
		return paused, "", err
	}
	why, err := q.s.PausedWhy()
	return paused, why, err
}

func (q *storeQueue) Resume() error { return q.s.PauseFor(false, "") }
