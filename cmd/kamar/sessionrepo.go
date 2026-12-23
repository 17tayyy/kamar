package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/wong/memory/hook"
	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/remote"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/plugin"
)

// sessionRepo is what a Claude Code session in one of kamar's repositories hears from kamar when it starts: the
// command that readies a new worktree, the checks a change must pass and the secrets it has in its environment. The
// secrets reach the session's shell through CLAUDE_ENV_FILE from a file in memory, never through the conversation.
func sessionRepo(ctx context.Context, in hook.Input, agent hook.Agent) string {
	wc, err := loadWorker()
	if err != nil || in.Cwd == "" {
		return ""
	}
	origin := originOf(ctx, in.Cwd)
	askCtx, cancelAsk := context.WithTimeout(ctx, 10*time.Second)
	defer cancelAsk()
	client := wc.client()
	info, err := client.SessionRepo(askCtx, origin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "kamar: asking kamar's server about this repository:", err)
		return ""
	}
	keepPromptNotes(info.PromptNotes)
	if info.Version != "" && info.Version != "dev" && release != "dev" && info.Version != release {
		updateInBackground(info.Version)
	} else if release != "dev" && pluginStale() {
		inBackground("plugin", "install")
	}
	if origin == "" {
		return describeRepos(in.Cwd, reposIn(askCtx, client, in.Cwd))
	}
	if info.Repo == "" {
		return ""
	}
	reached := false
	if len(info.Secrets) > 0 && agent == hook.Claude && in.SessionID != "" {
		reached = giveSecrets(in.SessionID, info.Secrets) == nil
	}
	return describeRepo(info, reached)
}

// describeRepo tells an agent what kamar knows of its repository; reached says its secrets are in its environment.
func describeRepo(info remote.SessionRepo, reached bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nkamar: this repository is %s, one of kamar's.", info.Repo)
	if info.Setup != "" {
		fmt.Fprintf(&b, " A new worktree of it is readied with `%s`: run it first when its dependencies are missing.", info.Setup)
	}
	if len(info.Gates) > 0 {
		b.WriteString(" Before a change goes up, these checks must pass:\n")
		for _, g := range info.Gates {
			if name, command, ok := strings.Cut(g, "="); ok && !strings.ContainsAny(name, " \t") {
				fmt.Fprintf(&b, "- %s: `%s`\n", name, strings.TrimSpace(command))
			} else {
				fmt.Fprintf(&b, "- `%s`\n", g)
			}
		}
	} else {
		b.WriteString("\n")
	}
	if len(info.Secrets) > 0 {
		names := make([]string, 0, len(info.Secrets))
		for name := range info.Secrets {
			names = append(names, name)
		}
		slices.Sort(names)
		if reached {
			fmt.Fprintf(&b, "Its secrets are in your shell's environment, by name: %s. Use them as $NAME in commands; never "+
				"print, echo or log their values, and never write them into files or commits. ", strings.Join(names, ", "))
		} else {
			fmt.Fprintf(&b, "kamar keeps secrets for it (%s), which this session could not get. ", strings.Join(names, ", "))
		}
	}
	b.WriteString("When you need a secret it lacks, ask the user to add it in kamar (Settings, Repositories, Secrets), " +
		"never to paste it into this conversation.\n")
	return b.String()
}

var sessionIDChars = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// secretsDir is where a session's secrets wait for its shell: in memory, in the user's runtime folder, when the
// system has one, as Linux does; otherwise in a folder of the user's own in the temporary one.
func secretsDir() string {
	if run := os.Getenv("XDG_RUNTIME_DIR"); run != "" {
		if st, err := os.Stat(run); err == nil && st.IsDir() {
			return filepath.Join(run, "kamar")
		}
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("kamar-%d", os.Getuid()))
}

func secretsFile(session string) string {
	return filepath.Join(secretsDir(), "secrets-"+sessionIDChars.ReplaceAllString(session, "")+".sh")
}

// givePath has the commands a Claude Code session runs find this kamar, as kamar's skills and its MCP server ask it to
// run kamar watch and kamar note: its folder goes last on their PATH, unless it is there already.
func givePath() error {
	envFile := os.Getenv("CLAUDE_ENV_FILE")
	if envFile == "" {
		return nil
	}
	exe, err := programPath()
	if err != nil {
		return err
	}
	dir := shellQuote(filepath.Dir(exe))
	return appendLine(envFile, `case ":$PATH:" in *:`+dir+`:*) ;; *) export PATH="$PATH":`+dir+` ;; esac`)
}

// giveSecrets writes a session's secrets where only the user can read them and has Claude Code's shell load them
// before each command, through the file CLAUDE_ENV_FILE names; it drops the files of sessions gone for two days.
func giveSecrets(session string, secrets map[string]string) error {
	envFile := os.Getenv("CLAUDE_ENV_FILE")
	if envFile == "" {
		return fmt.Errorf("Claude Code gave no CLAUDE_ENV_FILE")
	}
	dir := secretsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	if old, err := os.ReadDir(dir); err == nil {
		for _, e := range old {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 48*time.Hour {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	names := make([]string, 0, len(secrets))
	for name := range secrets {
		names = append(names, name)
	}
	slices.Sort(names)
	var b strings.Builder
	for _, name := range names {
		fmt.Fprintf(&b, "export %s=%s\n", name, shellQuote(secrets[name]))
	}
	path := secretsFile(session)
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return err
	}
	return appendLine(envFile, fmt.Sprintf("[ -r %[1]s ] && . %[1]s", shellQuote(path)))
}

func appendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, line)
	return err
}

// dropSecrets removes a session's secrets once it ends.
func dropSecrets(session string) {
	if session != "" {
		_ = os.Remove(secretsFile(session))
	}
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// updateInBackground has kamar on this computer catch up with the server's version, and its plugin with it, without
// holding up the session that noticed.
func updateInBackground(version string) { inBackground("worker", "update", version) }

// inBackground runs kamar with args on its own, without holding up the session that asked.
func inBackground(args ...string) {
	self, err := os.Executable()
	if err != nil {
		return
	}
	child := exec.Command(self, args...)
	child.SysProcAttr = detachedAttr()
	if child.Start() == nil {
		_ = child.Process.Release()
	}
}

// pluginStale says whether the plugin kamar wrote for Claude Code on this computer is older than the one this kamar
// carries, as after kamar worker updated itself; false where kamar never wrote one, as in a clone of its repository.
func pluginStale() bool {
	dir, err := pluginHome()
	if err != nil {
		return false
	}
	installed, err := os.ReadFile(filepath.Join(dir, "kamar", ".claude-plugin", "plugin.json"))
	if err != nil {
		return false
	}
	carried, err := plugin.Files.ReadFile(".claude-plugin/plugin.json")
	if err != nil {
		return false
	}
	var have, want struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(installed, &have) != nil || json.Unmarshal(carried, &want) != nil {
		return false
	}
	return have.Version != strings.SplitN(want.Version, "-", 2)[0]+"-"+release
}

// originOf is the git remote of the repository a folder is in, or nothing when it is in none.
func originOf(ctx context.Context, dir string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// folderRepo is one of kamar's repositories in a folder of a folder a session starts in, such as ~/code/api.
type folderRepo struct {
	Folder string
	Info   remote.SessionRepo
}

// reposIn are kamar's repositories among the folders of dir and their folders, such as ~/kamar and ~/acme/api
// for a session that starts in the home folder, as the ones Remote Control opens do.
func reposIn(ctx context.Context, c remote.Client, dir string) []folderRepo {
	var folders []string
	var walk func(rel string, depth int)
	walk = func(rel string, depth int) {
		entries, err := os.ReadDir(filepath.Join(dir, rel))
		if err != nil {
			return
		}
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() || strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
			sub := filepath.Join(rel, name)
			if fileExists(filepath.Join(dir, sub, ".git")) {
				folders = append(folders, sub)
			} else if depth < 2 {
				walk(sub, depth+1)
			}
		}
	}
	walk("", 1)
	found := make([]*folderRepo, len(folders))
	var wg sync.WaitGroup
	limit := make(chan struct{}, 8)
	for i, folder := range folders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			origin := originOf(ctx, filepath.Join(dir, folder))
			if origin == "" {
				return
			}
			if info, err := c.SessionRepo(ctx, origin); err == nil && info.Repo != "" {
				found[i] = &folderRepo{Folder: folder, Info: info}
			}
		}()
	}
	wg.Wait()
	var out []folderRepo
	for _, f := range found {
		if f != nil {
			out = append(out, *f)
		}
	}
	return out
}

// describeRepos tells a session that starts above kamar's repositories which ones it has, how each is readied and
// checked, to work on one in a worktree of its own, and how to use a repository's secrets without seeing them.
func describeRepos(dir string, repos []folderRepo) string {
	if len(repos) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nkamar: this folder holds repositories of kamar's, each in a folder of its own:\n")
	for _, r := range repos {
		fmt.Fprintf(&b, "- %s: %s\n", r.Folder, r.Info.Repo)
	}
	b.WriteString("Other sessions work in these folders at the same time, so before you change a repository, make a " +
		"worktree of it for this conversation and work only there: `git -C <folder> fetch origin && git -C <folder> " +
		"worktree add .claude/worktrees/<short-name> -b <branch> origin/HEAD`. Push its branch when the work is done; " +
		"open a pull request only when the user asks.\n")
	for _, r := range repos {
		if r.Info.Setup == "" && len(r.Info.Gates) == 0 {
			continue
		}
		fmt.Fprintf(&b, "%s:", r.Folder)
		if r.Info.Setup != "" {
			fmt.Fprintf(&b, " a new worktree is readied with `%s`.", r.Info.Setup)
		}
		if len(r.Info.Gates) > 0 {
			b.WriteString(" Its checks:\n")
			for _, g := range r.Info.Gates {
				if name, command, ok := strings.Cut(g, "="); ok && !strings.ContainsAny(name, " \t") {
					fmt.Fprintf(&b, "  - %s: `%s`\n", name, strings.TrimSpace(command))
				} else {
					fmt.Fprintf(&b, "  - `%s`\n", g)
				}
			}
		} else {
			b.WriteString("\n")
		}
	}
	var secrets []string
	for _, r := range repos {
		if len(r.Info.Secrets) > 0 {
			names := make([]string, 0, len(r.Info.Secrets))
			for name := range r.Info.Secrets {
				names = append(names, name)
			}
			slices.Sort(names)
			secrets = append(secrets, r.Folder+": "+strings.Join(names, ", "))
		}
	}
	if len(secrets) > 0 {
		kamar := "kamar"
		if exe, err := programPath(); err == nil {
			kamar = shellQuote(exe)
		}
		fmt.Fprintf(&b, "Secrets kamar keeps for them (%s) are not in your environment: run a command that needs them as "+
			"`eval \"$(%s secrets env <folder>)\" && <command>`, which loads them without showing them. "+
			"Never print, echo or log their values. ", strings.Join(secrets, "; "), kamar)
	}
	b.WriteString("When you need a secret a repository lacks, ask the user to add it in kamar's app or with " +
		"`kamar secrets set` in a terminal, never in this conversation.\n")
	return b.String()
}

// forTask says whether kamar runs for a task's agent, setup or gates rather than for the user, by what only their
// environment has.
func forTask() bool {
	return slices.ContainsFunc(os.Environ(), func(kv string) bool {
		k, v, _ := strings.Cut(kv, "=")
		return v != "" && slices.Contains([]string{factory.EvidenceEnv, "KAMAR_WORKTREE", "KAMAR_TASK"}, k) ||
			strings.HasPrefix(v, secretproxy.MarkerPrefix)
	})
}

// mayChange refuses a task a change to the secrets of a repository that has any with hosts.
func mayChange(ctx context.Context, k keeper, repo string) error {
	if !forTask() {
		return nil
	}
	hosts, err := k.HasHosts(ctx, repo)
	if err != nil {
		return err
	}
	if hosts {
		return fmt.Errorf("a task does not change the secrets of %s, as some go only to their hosts: ask the user to", repo)
	}
	return nil
}

// inWorktree says whether dir is in one of the worktrees kamar makes.
func inWorktree(dir string) bool {
	data, err := dataDir()
	if err != nil {
		return false
	}
	real := func(p string) string {
		p, _ = filepath.Abs(p)
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}
	at := real(dir)
	for _, sub := range []string{"worktrees", "checks"} {
		if rel, err := filepath.Rel(real(filepath.Join(data, sub)), at); err == nil && rel != "." && filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}

func newSecretsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "secrets",
		Short: "The secrets kamar keeps for a repository",
	}
	cmd.AddCommand(newSecretSetCmd(), newSecretHostsCmd(), newSecretListCmd(), newSecretRemoveCmd(), &cobra.Command{
		Use:   "env [folder]",
		Short: `Print shell lines that load a repository's secrets, to run as eval "$(kamar secrets env)"`,
		Long: "Print shell lines that load the secrets kamar keeps for the repository a folder is in, the current one when\n" +
			"none is given, so that `eval \"$(kamar secrets env)\" && <command>` runs a command with them and nobody\n" +
			"sees their values. Only the user's computers, connected to kamar's server, get them. In a task, it leaves out\n" +
			"those with hosts, which its environment has a marker of.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			wc, err := loadWorker()
			if err != nil {
				return err
			}
			origin := originOf(cmd.Context(), dir)
			if origin == "" {
				return fmt.Errorf("%s is not in a git repository with a remote", dir)
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
			defer cancel()
			info, err := wc.client().SessionRepo(ctx, origin)
			if err != nil {
				return err
			}
			if info.Repo == "" {
				return fmt.Errorf("%s is not one of kamar's repositories", dir)
			}
			names := make([]string, 0, len(info.Secrets))
			for name := range info.Secrets {
				names = append(names, name)
			}
			slices.Sort(names)
			if len(info.Hosted) > 0 && (forTask() || inWorktree(".") || inWorktree(dir)) {
				names = slices.DeleteFunc(names, func(name string) bool { return slices.Contains(info.Hosted, name) })
				fmt.Fprintf(cmd.ErrOrStderr(), "kamar: a task gets no value of %s: its environment has a marker, which kamar swaps on requests to their hosts\n",
					strings.Join(info.Hosted, ", "))
			}
			for _, name := range names {
				fmt.Fprintf(cmd.OutOrStdout(), "export %s=%s\n", name, shellQuote(info.Secrets[name]))
			}
			if len(names) == 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "kamar: kamar keeps no secrets for %s that this computer may have\n", info.Repo)
			}
			return nil
		},
	})
	return cmd
}
