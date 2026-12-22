package account

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/proc"
)

// Known is one Claude account a computer has signed in, or one its settings name: the Folder it is kept in, as the
// user writes it, such as ~/.claude-work, whose it is, the plan's usage of it when it could be read, and Problem, why
// it could not say whose it is.
type Known struct {
	Folder string `json:"folder"`
	Identity
	Usage   *agent.Usage `json:"usage,omitempty"`
	Problem string       `json:"problem,omitempty"`
	// Kind is that of an account paid by use, empty for a subscription.
	Kind string `json:"kind,omitempty"`
	// Unread says claude -p no longer reads this subscription there, so that no task can run with it.
	Unread bool `json:"unread,omitempty"`
	// Planned says that /usage gave the plan's usage of this account in this folder: it has a plan, also when Claude Code
	// does not name it.
	Planned bool `json:"planned,omitempty"`
	// Last is what Claude Code said last of whose it is, which kamar's server keeps while it does not say, with Problem;
	// nil when it never did.
	Last *Identity `json:"last,omitempty"`
}

// MostRoom is what kamar's Settings name for the tasks of a computer when they run with whichever of its accounts has
// the most room left in its plan.
const MostRoom = "auto"

// Accounts are the Claude accounts of a computer: Tasks is the folder its tasks run with now, and Problem why they do
// not run with the one kamar's Settings name, when they do not. Spent is what kamar's runs cost there on each account, by
// its folder, also on those the computer runs nothing with now, and TakesPaid that its kamar can run with one paid by use.
type Accounts struct {
	Tasks     string           `json:"tasks"`
	Known     []Known          `json:"known"`
	Problem   string           `json:"problem,omitempty"`
	Spent     map[string]Spent `json:"spent,omitempty"`
	TakesPaid bool             `json:"takes_paid,omitempty"`
}

// Fold is how the user writes dir: from ~ when it is in the home folder.
func Fold(dir string) string { return proc.Fold(dir) }

// Discover are the folders of Claude Code's configuration in the home folder, ~/.claude and every ~/.claude… that holds
// one, and those of extra, each once, ~/.claude first.
func Discover(extra ...string) []string {
	var dirs []string
	if d, err := Dir("~/.claude"); err == nil {
		dirs = append(dirs, d)
	}
	if home, err := os.UserHomeDir(); err == nil {
		found, _ := filepath.Glob(filepath.Join(globEscape(home), ".claude?*"))
		slices.Sort(found)
		for _, d := range found {
			if st, err := os.Stat(d); err != nil || !st.IsDir() {
				continue
			}
			if holds(d) {
				dirs = append(dirs, d)
			}
		}
	}
	for _, f := range extra {
		if d, err := Dir(f); err == nil && f != "" {
			dirs = append(dirs, d)
		}
	}
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		if !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// holds says whether dir has Claude Code's configuration or login.
func holds(dir string) bool {
	for _, f := range []string{".claude.json", ".credentials.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return true
		}
	}
	return false
}

// FreeFolder is the first of ~/.claude-2, ~/.claude-3… that is not there yet, to sign in to
// another account in.
func FreeFolder() string {
	for n := 2; ; n++ {
		folder := fmt.Sprintf("~/.claude-%d", n)
		d, err := Dir(folder)
		if err != nil {
			return folder
		}
		if _, err := os.Stat(d); errors.Is(err, os.ErrNotExist) {
			return folder
		}
	}
}

var (
	tasksMu sync.Mutex
	moved   = make(chan struct{})
)

// Tasks is the folder of the account the tasks of this process run with now.
func Tasks() string { return tasksDir() }

// UseForTasks has every Claude Code kamar starts for its tasks from now on run with the configuration and login in dir,
// and says whether that is another folder than before. What runs goes on with the one it started with.
func UseForTasks(dir string) (bool, error) {
	dir = filepath.Clean(dir)
	tasksMu.Lock()
	defer tasksMu.Unlock()
	if dir == tasksDir() {
		return false, nil
	}
	var err error
	if proc.OwnClaudeConfig(dir) {
		err = os.Unsetenv("CLAUDE_CONFIG_DIR")
	} else {
		err = os.Setenv("CLAUDE_CONFIG_DIR", dir)
	}
	if err != nil {
		return false, err
	}
	close(moved)
	moved = make(chan struct{})
	return true, nil
}

// TasksMoved closes once the tasks run with another account than when it was called.
func TasksMoved() <-chan struct{} {
	tasksMu.Lock()
	defer tasksMu.Unlock()
	return moved
}
