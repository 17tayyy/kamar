package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/wong/memory/check"
	"github.com/17tayyy/wong/memory/hook"
	"github.com/17tayyy/wong/memory/product"
	"github.com/17tayyy/wong/memory/repos"
	"github.com/17tayyy/wong/memory/search"
	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory/notemarks"
	"github.com/17tayyy/kamar/internal/store"
)

// brainFlag gives a command of the brain, and the ones under it, the folder it works on.
func brainFlag(cmd *cobra.Command, dir *string) {
	def, _ := brainDir()
	cmd.PersistentFlags().StringVar(dir, "brain", def, "the brain folder (or WONG_BRAIN)")
}

// inFactory says the command runs for an agent of one of kamar's tasks, not for a session of the user's.
func inFactory() bool { return os.Getenv(agent.InFactory) != "" }

// agentSkill names the maintain-brain skill as the agent knows it: Codex takes it from kamar setup, by its plain name,
// not from kamar's plugin.
func agentSkill(agent hook.Agent, skill string) string {
	if agent == hook.Codex {
		_, plain, _ := strings.Cut(skill, ":")
		return cmp.Or(plain, skill)
	}
	return skill
}

func newHookCmd(home string, brain *string) *cobra.Command {
	var agent, repoDir, repoName string
	var detached bool
	var shelves []string
	kinds := []string{"session-start", "session-end", "pre-tool-use", "post-tool-use", "user-prompt-submit", "task-notes"}
	cmd := &cobra.Command{
		Use:   "hook session-start|session-end|pre-tool-use|post-tool-use|user-prompt-submit",
		Short: "Answer the hooks of Claude Code, Codex, Cursor and OpenCode with what the brain holds for them",
		Long: "Answer the hooks of Claude Code, Codex, Cursor and OpenCode with what the brain holds for them.\n\n" +
			"session-start  syncs the brain with kamar's server and tells the agent its memory: the\n" +
			"               project's notes, the global preferences, the notes that leave work for a\n" +
			"               deploy that happened and the ones kamar or its server found outdated;\n" +
			"               to Claude Code, also how the kamar tasks the session follows stand.\n" +
			"pre-tool-use   shows the notes that cite or apply to the file the agent is about to read\n" +
			"               or change, pitfalls first.\n" +
			"post-tool-use  says what a note the agent just wrote lacks for kamar to check and sync it.\n" +
			"session-end    records the skills, commits the brain if it is a git repo and syncs it.\n" +
			"user-prompt-submit\n" +
			"               tells Claude Code what changed in the kamar tasks the session follows since\n" +
			"               it was last told, here or by kamar watch, as kamar watch tells it, and the\n" +
			"               notes of the project whose name, tags, description or files the user's\n" +
			"               message names, each once in the session (prompt_notes in kamar.yaml).\n" +
			"task-notes     is pre-tool-use for the agent of a kamar task, with the notes of its --shelf\n" +
			"               shelves in the task's --brain for the files of its worktree, --repo, whose\n" +
			"               files the notes cite by --repo-name.\n\n" +
			"In the runs of kamar's own tasks every other hook does nothing.\n\n" +
			"kamar's plugin for Claude Code (plugin/ in kamar's repository) installs them.",
		Args:      cobra.ExactArgs(1),
		ValidArgs: kinds,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !slices.Contains(kinds, args[0]) {
				return fmt.Errorf("unknown hook %q", args[0])
			}
			if !slices.Contains([]hook.Agent{hook.Claude, hook.Codex, hook.Cursor, hook.OpenCode}, hook.Agent(agent)) {
				return fmt.Errorf("unknown agent %q: claude, codex, cursor or opencode", agent)
			}
			product.MaintainSkill = agentSkill(hook.Agent(agent), product.MaintainSkill)
			warn := cmd.ErrOrStderr()
			raw, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				fmt.Fprintln(warn, "kamar hook: reading the hook input:", err)
				return nil
			}
			if args[0] != "task-notes" && inFactory() {
				return nil
			}
			if args[0] == "session-end" && hook.Agent(agent) != hook.Claude && !detached {
				if err := detach(raw, "hook", "session-end", "--agent", agent, "--detached", "--brain", *brain); err != nil {
					fmt.Fprintln(warn, "kamar hook:", err)
				}
				return nil
			}
			in, err := hook.ReadInput(raw)
			if err != nil {
				fmt.Fprintln(warn, "kamar hook:", err)
				return nil
			}
			if args[0] == "task-notes" {
				fmt.Fprint(cmd.OutOrStdout(), taskNotes(in, *brain, repoDir, repoName, shelves))
				return nil
			}
			if in.CursorVersion != "" && hook.Agent(agent) == hook.Claude {
				fmt.Fprint(cmd.OutOrStdout(), "{}")
				return nil
			}
			session := cmp.Or(in.SessionID, os.Getenv("CLAUDE_CODE_SESSION_ID"))
			if args[0] == "user-prompt-submit" && hook.Agent(agent) != hook.Claude {
				return nil
			}
			if args[0] == "session-start" && hook.Agent(agent) == hook.Claude {
				if err := givePath(); err != nil {
					fmt.Fprintln(warn, "kamar hook: putting kamar on the PATH of the session:", err)
				}
			}
			env := hook.Env{Agent: hook.Agent(agent), Brain: *brain, Home: home}
			if args[0] == "user-prompt-submit" {
				tasks := make(chan []string, 1)
				go func() { tasks <- sessionTasks(cmd.Context(), session, false) }()
				var notes string
				if env.Repos, _, err = repos.LoadDefault(); err == nil {
					in.SessionID = session
					notes = promptNotes(cmd.Context(), in, env, promptPick())
				}
				lines := <-tasks
				if notes != "" {
					lines = append(lines, notes)
				}
				fmt.Fprint(cmd.OutOrStdout(), promptContext(lines))
				return nil
			}
			if env.Repos, _, err = repos.LoadDefault(); err != nil {
				fmt.Fprintln(warn, "kamar hook:", err)
				return nil
			}
			var tasks chan []string
			if args[0] == "session-start" && hook.Agent(agent) == hook.Claude {
				tasks = make(chan []string, 1)
				go func() { tasks <- sessionTasks(cmd.Context(), session, true) }()
			}
			switch args[0] {
			case "pre-tool-use":
				fmt.Fprint(cmd.OutOrStdout(), fileNotes(cmd.Context(), in, env))
				return nil
			case "post-tool-use":
				fmt.Fprint(cmd.OutOrStdout(), hook.NoteWritten(in, env))
				return nil
			}
			if t := linearTracker(); t != nil {
				env.Tracker = t
			}
			env.Repo = func(ctx context.Context, in hook.Input) string { return sharedShelves(ctx, in, env) }
			srv := serverOf(*brain)
			if srv != nil {
				env.Server = srv
				env.Repo = func(ctx context.Context, in hook.Input) string {
					return sessionRepo(ctx, in, hook.Agent(agent)) + sharedShelves(ctx, in, env)
				}
			} else if db, ok := localStore(); ok {
				env.Reads = localReads{db: db}
			}
			if args[0] == "session-start" {
				text := withoutReminders(env.Agent, hook.SessionStart(cmd.Context(), in, env))
				if tasks != nil {
					if lines := <-tasks; len(lines) > 0 {
						if text != "" {
							text = strings.TrimRight(text, "\n") + "\n\n"
						}
						text += "kamar: the tasks this session follows:\n" + strings.Join(lines, "\n") + "\n"
					}
				}
				fmt.Fprint(cmd.OutOrStdout(), text)
				return nil
			}
			dropSecrets(in.SessionID)
			remotes := &heldRemotes{}
			hold := func() { remotes = holdRemotes(cmd.Context(), *brain, 5*time.Second, true) }
			if srv == nil {
				hold()
			} else {
				srv.beforeWrite = func() {
					started := time.Now()
					hold()
					srv.held = remotes.held()
					// The agent cuts this hook at 20 seconds: this wait for the brain is part of the one to send it.
					srv.wait -= time.Since(started)
				}
				srv.beforePush = func() error { return remotes.restore() }
			}
			defer func() { remotes.release() }()
			err = hook.SessionEnd(cmd.Context(), in, env)
			if err = errors.Join(err, remotes.restore()); err != nil {
				fmt.Fprintln(warn, "kamar hook:", err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&agent, "agent", string(hook.Claude), "the agent that runs the hook: claude, codex, cursor or opencode")
	cmd.Flags().BoolVar(&detached, "detached", false, "")
	cmd.Flags().MarkHidden("detached")
	cmd.Flags().StringVar(&repoDir, "repo", "", "for task-notes, the task's worktree")
	cmd.Flags().StringVar(&repoName, "repo-name", "", "for task-notes, the name the notes cite the repository's files by (default: its folder's)")
	cmd.Flags().StringArrayVar(&shelves, "shelf", nil, "for task-notes, a shelf of the task's repository")
	brainFlag(cmd, brain)
	return cmd
}

// withoutReminders is what a session of the agent starts with, without the paragraphs of the brain's core on its
// reminders: they name the command reminder, which kamar does not have. Cursor's come inside a JSON object.
func withoutReminders(agent hook.Agent, text string) string {
	if agent != hook.Cursor {
		return dropReminders(text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return text
	}
	said, ok := out["additional_context"].(string)
	if !ok {
		return text
	}
	out["additional_context"] = dropReminders(said)
	data, err := json.Marshal(out)
	if err != nil {
		return text
	}
	return string(data)
}

func dropReminders(text string) string {
	paragraphs := strings.Split(text, "\n\n")
	kept := slices.DeleteFunc(slices.Clone(paragraphs), func(p string) bool {
		// A note's line in an index may name the command too: only the core's own paragraphs go.
		own := strings.HasPrefix(p, "What you leave undone in this project ") || strings.HasPrefix(p, product.Name+": reminders ")
		return own && strings.Contains(p, "`"+product.Name+" reminder ")
	})
	if len(kept) == len(paragraphs) {
		return text
	}
	return strings.TrimRight(strings.Join(kept, "\n\n"), "\n") + "\n"
}

// hookServer is kamar's server as the hooks and kamar check reach it, with this computer's connection.
type hookServer struct {
	sync brainSync
	// wait is how long a sync waits for another one of the same brain, such as kamar worker's, to finish.
	wait time.Duration
	// held says that this run holds the brain already.
	held bool
	// beforeWrite, when set, runs once the server answered the utility of the notes, the last thing the end of a
	// session asks before it writes the brain, so that nobody waits for the brain while the server answers.
	beforeWrite func()
	// beforePush, when set, runs before the brain goes up, and before any wait for it.
	beforePush func() error
	// overruled are the notes whose copy here the last pull had give way to what the user said of them.
	overruled []overruled
}

// serverOf is kamar's server for a brain folder, or nil when this computer is not connected to one.
func serverOf(brain string) *hookServer {
	wc, err := loadWorker()
	if err != nil || wc.Server == "" {
		return nil
	}
	c := wc.client()
	return &hookServer{sync: brainSync{client: c, dir: brain, say: func(line string) { fmt.Fprintln(os.Stderr, "kamar:", line) }}, wait: 10 * time.Second}
}

func (h *hookServer) Pull(ctx context.Context) (conflicts []string, aside string, err error) {
	aside, _ = conflictsDir()
	err = h.locked(ctx, func(st *brainState) error {
		did, err := h.sync.pull(ctx, st)
		conflicts, h.overruled = did.conflicts, did.overruled
		return err
	})
	return conflicts, aside, err
}

// Notices tells a session, after the pull, of the notes the user corrected or had forgotten on kamar while they changed
// here: it leaves them as kamar has them, unlike those that changed on both sides.
func (h *hookServer) Notices(context.Context) string {
	if len(h.overruled) == 0 {
		return ""
	}
	aside, _ := conflictsDir()
	var b strings.Builder
	fmt.Fprintf(&b, "kamar: the user corrected these notes of the brain on kamar, or had them forgotten, and this computer had "+
		"changed them before it knew. What the user said holds: leave them as they are now, do not bring back into them what "+
		"this computer's version said, and do not write again one that was forgotten. That version is kept in %s, only for the "+
		"user to look at:\n", aside)
	for _, o := range h.overruled {
		said := "corrected"
		if o.gone {
			said = "forgotten, or not there any more"
		}
		fmt.Fprintf(&b, "- %s (%s)\n", o.path, said)
	}
	b.WriteString("\n")
	return b.String()
}

func (h *hookServer) Push(ctx context.Context) error {
	if h.beforePush != nil {
		if err := h.beforePush(); err != nil {
			return err
		}
	}
	return h.locked(ctx, func(st *brainState) error {
		_, err := h.sync.push(ctx, st)
		return err
	})
}

// locked runs a step of the sync while no other sync of the same brain runs, and saves where it left the state.
func (h *hookServer) locked(ctx context.Context, step func(*brainState) error) error {
	if _, err := os.Stat(h.sync.dir); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if !h.held {
		unlock, err := lockBrain(ctx, h.sync.dir, h.wait)
		if err != nil {
			return err
		}
		defer unlock()
	}
	st, err := loadBrainState(h.sync.dir)
	if err != nil {
		return err
	}
	err = step(&st)
	return errors.Join(err, st.save(h.sync.dir))
}

// NoteReads gives kamar's server the notes a session read, with how each reached it.
func (h *hookServer) NoteReads(ctx context.Context, reads []hook.Read) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return h.sync.client.NoteReads(ctx, reads)
}

// NoteUtility is the utility of the notes of the brain, as kamar's server keeps it.
func (h *hookServer) NoteUtility(ctx context.Context) (search.Utilities, error) {
	if h.beforeWrite != nil {
		defer h.beforeWrite()
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return h.sync.client.NoteUtility(ctx)
}

// localStore is the database of this computer's own kamar, when it has one and no server.
func localStore() (string, bool) {
	data, err := dataDir()
	if err != nil {
		return "", false
	}
	db := filepath.Join(data, "kamar.db")
	_, err = os.Stat(db)
	return db, err == nil
}

// localReads keeps the notes the sessions read in this computer's own kamar, which has no server.
type localReads struct{ db string }

func (l localReads) NoteReads(_ context.Context, reads []hook.Read) error {
	st, err := store.Open(l.db)
	if err != nil {
		return err
	}
	defer st.Close()
	var kept []store.NoteRead
	for _, r := range reads {
		if r.Valid() {
			kept = append(kept, store.NoteRead{At: r.At, Path: r.Path, Via: r.Via, Prompted: r.Prompted})
		}
	}
	return st.AddNoteReads(kept)
}

// NoteUtility is the utility of the notes of the brain, as this computer's own kamar keeps it, by its kamar.yaml.
func (l localReads) NoteUtility(_ context.Context) (search.Utilities, error) {
	st, err := store.Open(l.db)
	if err != nil {
		return search.Utilities{}, err
	}
	defer st.Close()
	var use config.NoteUse
	if c, err := config.Load(); err == nil {
		use = c.NoteUse
	}
	of, err := notemarks.Load(st, use, time.Now())
	if err != nil {
		return search.Utilities{}, err
	}
	return notemarks.Utilities(of, use), nil
}

// Findings are what kamar's server found wrong in a project's notes and in me/ when it last checked the brain, or
// in every note without a project.
func (h *hookServer) Findings(ctx context.Context, project string) ([]check.Finding, []string, error) {
	up, err := h.sync.client.BrainUpkeep(ctx)
	if err != nil {
		return nil, nil, err
	}
	var found []check.Finding
	var waiting []string
	for _, n := range up.Items {
		if project != "" && !strings.HasPrefix(n.Path, "projects/"+project+"/") && !strings.HasPrefix(n.Path, "me/") {
			continue
		}
		if n.Waiting {
			waiting = append(waiting, n.Path)
		}
		for _, f := range n.Findings {
			found = append(found, check.Finding{Note: n.Path, Severity: check.Severity(f.Severity), Ref: f.Ref, Message: f.Message})
		}
	}
	return found, waiting, nil
}

// detach runs kamar again with args and input on its stdin, in a session of its own, and returns without waiting for it.
func detach(input []byte, args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	child := exec.Command(self, args...)
	child.Stdin = r
	child.SysProcAttr = detachedAttr()
	err = child.Start()
	r.Close()
	if err != nil {
		w.Close()
		return err
	}
	_, err = w.Write(input)
	return errors.Join(err, w.Close(), child.Process.Release())
}
