// Package account keeps the Claude account Remote Control runs with on a computer, that of the sessions the user opens
// there from the Claude app, apart from the one its tasks run with: each is a folder of Claude Code's configuration and login, as CLAUDE_CONFIG_DIR names it.
package account

import (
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
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/proc"
)

// DefaultFolder is where the account of Remote Control goes when the user connects one without naming a folder.
const DefaultFolder = "~/.claude-chats"

// Identity is whose account a folder is signed in to, as Claude Code says it.
type Identity struct {
	SignedIn bool   `json:"signed_in"`
	Email    string `json:"email,omitempty"`
	Plan     string `json:"plan,omitempty"`
}

// State is how a computer keeps its Remote Control to an account of its own: the Folder it uses, empty when it is that
// of its tasks, whose each account is, Remote Control's in Chats, and Problem, why Remote Control cannot run with its own.
type State struct {
	Folder  string   `json:"folder,omitempty"`
	Chats   Identity `json:"chats"`
	Tasks   Identity `json:"tasks"`
	Problem string   `json:"problem,omitempty"`
}

// Report is what a computer tells kamar's server of its accounts: how they are, with the plan's usage of each when it
// could read it, every account it knows, or how signing in goes.
type Report struct {
	State      *State       `json:"state,omitempty"`
	ChatsUsage *agent.Usage `json:"chats_usage,omitempty"`
	TasksUsage *agent.Usage `json:"tasks_usage,omitempty"`
	Accounts   *Accounts    `json:"accounts,omitempty"`
	Login      *Login       `json:"login,omitempty"`
	// Unread are the accounts with a plan whose usage it asked for now and could not read.
	Unread []Unread `json:"unread,omitempty"`
}

// Unread is what Claude Code's /usage said of the plan of the account in Folder, which kamar could not read.
type Unread struct {
	Folder string `json:"folder"`
	Said   string `json:"said"`
}

// Dir is the folder the user wrote as folder, such as ~/.claude-chats, which may not exist yet.
func Dir(folder string) (string, error) {
	folder = strings.TrimSpace(folder)
	if folder == "~" || strings.HasPrefix(folder, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		folder = filepath.Join(home, strings.TrimPrefix(folder, "~"))
	}
	if !filepath.IsAbs(folder) {
		return "", fmt.Errorf("%q is no whole path: write it from ~ or /", folder)
	}
	return filepath.Clean(folder), nil
}

// tasksDir is the folder of the account kamar itself, and so its tasks, runs with.
func tasksDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Clean(dir)
	}
	dir, _ := Dir("~/.claude")
	return dir
}

// TasksFolder is the folder of the account kamar's tasks run with here, as the user writes it.
func TasksFolder() string { return Fold(tasksDir()) }

// Named is the folder to name in CLAUDE_CONFIG_DIR for a Claude Code to run with the configuration in dir, empty for
// the one kamar runs with: none when it is Claude Code's own, which goes without the variable.
func Named(dir string) string {
	if dir == "" {
		dir = tasksDir()
	}
	if proc.OwnClaudeConfig(dir) {
		return ""
	}
	return dir
}

// Identify asks Claude Code at bin whose account dir is signed in to; dir empty is the one kamar runs with.
func Identify(ctx context.Context, bin, dir string) (Identity, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "auth", "status")
	cmd.Env = proc.ClaudeEnvIn(dir)
	out, err := cmd.Output()
	var said struct {
		LoggedIn bool   `json:"loggedIn"`
		Email    string `json:"email"`
		Plan     string `json:"subscriptionType"`
	}
	// It ends with 1 when nobody is signed in, and says so all the same.
	if jerr := json.Unmarshal(out, &said); jerr != nil {
		if err == nil {
			err = jerr
		}
		return Identity{}, fmt.Errorf("asking Claude Code whose account it is: %w", err)
	}
	return Identity{SignedIn: said.LoggedIn, Email: said.Email, Plan: said.Plan}, nil
}

// usedFile, in kamar's data folder, has the folders the agents of this computer ever ran with, one a line: the session of
// one may be in any of them.
const usedFile = "chat-accounts"

var usedMu sync.Mutex

// remember keeps that an agent runs here with dir, and returns every folder they ever ran with.
func remember(data, dir string) ([]string, error) {
	usedMu.Lock()
	defer usedMu.Unlock()
	path := filepath.Join(data, usedFile)
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	used := strings.FieldsFunc(string(raw), func(r rune) bool { return r == '\n' })
	if slices.Contains(used, dir) {
		return used, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = fmt.Fprintln(f, dir)
	return append(used, dir), errors.Join(err, f.Close())
}

// CarrySession has the session an agent goes on in, empty for a new one, be in the folder it now runs
// with, dir, empty for the one kamar's tasks run with: Claude Code keeps sessions in that folder, so one from before the
// account changed is copied over from the folder that has the latest of it, of all those they ran with here, which it
// keeps in data, kamar's data folder, and those of Claude Code in the home folder.
func CarrySession(data, dir, session string) error {
	if dir == "" {
		dir = tasksDir()
	}
	used, err := remember(data, dir)
	if err != nil {
		return err
	}
	if session == "" || strings.ContainsAny(session, `/\*?[`) {
		return nil
	}
	from := append([]string{dir, tasksDir()}, used...)
	for _, f := range []string{"~/.claude", DefaultFolder} {
		if d, err := Dir(f); err == nil {
			from = append(from, d)
		}
	}
	from = append(from, Discover()...)
	var latest, at string
	var when time.Time
	for _, f := range from {
		found, _ := filepath.Glob(filepath.Join(globEscape(f), "projects", "*", session+".jsonl"))
		for _, path := range found {
			if st, err := os.Stat(path); err == nil && st.ModTime().After(when) {
				latest, at, when = path, f, st.ModTime()
			}
		}
	}
	if latest == "" || at == dir {
		return nil
	}
	rel, err := filepath.Rel(at, latest)
	if err != nil {
		return err
	}
	return copyFile(latest, filepath.Join(dir, rel))
}

func globEscape(path string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}

func copyFile(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(to), ".kamar-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	return os.Rename(out.Name(), to)
}
