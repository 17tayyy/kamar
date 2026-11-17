package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/memory/hook"
	"github.com/17tayyy/kamar/internal/remote"
)

// sessionRepo is what a Claude Code session in one of kamar's repositories hears from kamar when it starts: the
// command that readies a new worktree, the checks a change must pass and the secrets it has in its environment. The
// secrets reach the session's shell through CLAUDE_ENV_FILE from a file in memory, never through the conversation.
func sessionRepo(ctx context.Context, in hook.Input, agent hook.Agent) string {
	wc, err := loadWorker()
	if err != nil || in.Cwd == "" {
		return ""
	}
	gitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	origin, _ := exec.CommandContext(gitCtx, "git", "-C", in.Cwd, "remote", "get-url", "origin").Output()
	askCtx, cancelAsk := context.WithTimeout(ctx, 8*time.Second)
	defer cancelAsk()
	info, err := wc.client().SessionRepo(askCtx, strings.TrimSpace(string(origin)))
	if err != nil {
		fmt.Fprintln(os.Stderr, "kamar: asking kamar's server about this repository:", err)
		return ""
	}
	if info.Version != "" && info.Version != "dev" && release != "dev" && info.Version != release {
		updateInBackground(info.Version)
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
	f, err := os.OpenFile(envFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "[ -r %[1]s ] && . %[1]s\n", shellQuote(path))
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
func updateInBackground(version string) {
	self, err := os.Executable()
	if err != nil {
		return
	}
	child := exec.Command(self, "worker", "update", version)
	child.SysProcAttr = detachedAttr()
	if child.Start() == nil {
		_ = child.Process.Release()
	}
}
