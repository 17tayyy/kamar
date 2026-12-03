package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
)

// remoteControl keeps Claude Code's Remote Control running in the folder worker.yaml names, while kamar worker runs,
// so that the Claude app can open sessions on this computer: it starts it, starts it again when it ends, follows
// the setting as it changes, and stops it as Ctrl-C would, when kamar worker stops or updates itself.
type remoteControl struct {
	say func(string)

	mu      sync.Mutex
	cmd     *exec.Cmd
	dir     string
	exited  chan struct{}
	warned  bool
	stopped bool
}

// run follows the setting until ctx ends, then stops Remote Control.
func (rc *remoteControl) run(ctx context.Context) {
	for {
		want := ""
		if wc, err := loadWorker(); err == nil {
			want = expandHome(wc.RemoteControl)
		}
		rc.mu.Lock()
		running, dir, paused := rc.cmd != nil, rc.dir, rc.stopped
		rc.mu.Unlock()
		switch {
		case paused:
		case want == "" && running:
			rc.stop()
			rc.say("Remote Control stopped: it is off in worker.yaml")
		case want != "" && (!running || dir != want):
			rc.stop()
			rc.start(want)
		}
		select {
		case <-ctx.Done():
			rc.stop()
			return
		case <-time.After(20 * time.Second):
		}
	}
}

func (rc *remoteControl) start(dir string) {
	claude := claudeCommand()
	if claude == "" {
		rc.mu.Lock()
		warned := rc.warned
		rc.warned = true
		rc.mu.Unlock()
		if !warned {
			rc.say("Remote Control is on in worker.yaml, but Claude Code is not on this computer")
		}
		return
	}
	stopLeftover()
	if err := trustFolder(dir); err != nil {
		rc.say("marking " + dir + " as trusted in Claude Code: " + err.Error())
	}
	cmd := exec.Command(claude, "remote-control", "--spawn", "same-dir", "--no-create-session-in-dir")
	cmd.Dir = dir
	cmd.SysProcAttr = groupAttr()
	// Its screen redraws every second: only what goes wrong is kept, in kamar's state folder.
	if state, err := brainStateDir(); err == nil {
		if f, err := os.OpenFile(filepath.Join(state, "remote-control.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
			cmd.Stderr = f
			defer f.Close()
		}
	}
	if err := cmd.Start(); err != nil {
		rc.say("Remote Control did not start: " + err.Error())
		return
	}
	if path, err := remoteControlPIDFile(); err == nil {
		_ = os.WriteFile(path, []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
	}
	exited := make(chan struct{})
	rc.mu.Lock()
	rc.cmd, rc.dir, rc.exited = cmd, dir, exited
	rc.mu.Unlock()
	rc.say("Remote Control runs in " + dir + ": the Claude app can open sessions on this computer")
	go func() {
		err := cmd.Wait()
		close(exited)
		rc.mu.Lock()
		if rc.cmd == cmd {
			rc.cmd = nil
			if err != nil {
				rc.say("Remote Control ended (" + err.Error() + "); it starts again shortly")
			}
		}
		rc.mu.Unlock()
	}()
}

// stop ends Remote Control as Ctrl-C does, so that it says goodbye to Anthropic's servers, and harder if it lingers.
func (rc *remoteControl) stop() {
	rc.mu.Lock()
	cmd, exited := rc.cmd, rc.exited
	rc.cmd = nil
	rc.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	interruptGroup(cmd.Process.Pid)
	select {
	case <-exited:
	case <-time.After(15 * time.Second):
		killGroup(cmd.Process.Pid)
		<-exited
	}
	if path, err := remoteControlPIDFile(); err == nil {
		_ = os.Remove(path)
	}
}

func remoteControlPIDFile() (string, error) {
	state, err := brainStateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(state, "remote-control.pid"), nil
}

// stopLeftover ends a Remote Control an earlier kamar worker started and left running, as when it was killed: two
// would serve the same folder, and Claude Code lets only one.
func stopLeftover() {
	path, err := remoteControlPIDFile()
	if err != nil {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || !alive(pid) {
		_ = os.Remove(path)
		return
	}
	if cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil && !strings.Contains(string(cmdline), "remote-control") {
		_ = os.Remove(path)
		return
	}
	interruptGroup(pid)
	for range 30 {
		if !alive(pid) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if alive(pid) {
		killGroup(pid)
	}
	_ = os.Remove(path)
}

// pause stops Remote Control and keeps it stopped, as before kamar worker replaces itself with a new version, which
// starts it again; resume undoes it when the update fails.
func (rc *remoteControl) pause() {
	rc.mu.Lock()
	rc.stopped = true
	rc.mu.Unlock()
	rc.stop()
}

func (rc *remoteControl) resume() {
	rc.mu.Lock()
	rc.stopped = false
	rc.mu.Unlock()
}

func expandHome(path string) string {
	path = strings.TrimSpace(path)
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}

// newWorkerRemoteControlCmd turns Remote Control on or off for kamar worker on this computer.
func newWorkerRemoteControlCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remote-control on [folder] | off",
		Short: "Have kamar worker keep Claude Code's Remote Control running here, for the Claude app to open sessions on this computer",
		Long: "Have kamar worker keep Claude Code's Remote Control running on this computer while it runs, in a folder,\n" +
			"your home folder when none is given, so that the Claude app and claude.ai/code can open sessions here:\n" +
			"they start in that folder and reach every repository under it. Turning it on marks the folder as one\n" +
			"Claude Code trusts, as its trust dialog would. kamar worker picks the change up within a minute.",
		Args:      cobra.RangeArgs(1, 2),
		ValidArgs: []string{"on", "off"},
		RunE: func(cmd *cobra.Command, args []string) error {
			wc, err := loadWorker()
			if err != nil {
				return err
			}
			switch args[0] {
			case "on":
				dir := "~"
				if len(args) == 2 {
					dir = args[1]
				}
				abs, err := filepath.Abs(expandHome(dir))
				if err != nil {
					return err
				}
				if st, err := os.Stat(abs); err != nil || !st.IsDir() {
					return fmt.Errorf("%s is not a folder", abs)
				}
				if wc.ClaudeConfig != "" {
					if _, err := useClaudeConfig(wc.ClaudeConfig); err != nil {
						return err
					}
				}
				if err := trustFolder(abs); err != nil {
					return fmt.Errorf("marking %s as trusted in Claude Code: %w", abs, err)
				}
				wc.RemoteControl = abs
			case "off":
				if len(args) == 2 {
					return errors.New("off takes no folder")
				}
				wc.RemoteControl = ""
			default:
				return fmt.Errorf("on or off, not %q", args[0])
			}
			path, err := workerFile()
			if err != nil {
				return err
			}
			data, err := yaml.Marshal(wc)
			if err != nil {
				return err
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				return err
			}
			if wc.RemoteControl == "" {
				fmt.Fprintln(cmd.OutOrStdout(), "Remote Control is off: kamar worker stops it within a minute.")
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Remote Control is on in %s: kamar worker starts it within a minute, and keeps it running while it runs.\n", wc.RemoteControl)
			if claudeCommand() == "" {
				fmt.Fprintln(cmd.OutOrStdout(), "Claude Code's command is not on this computer, and Remote Control needs it: install it with\n  curl -fsSL https://claude.ai/install.sh | bash")
			}
			said, err := keepWorkerRunning()
			if err != nil {
				return fmt.Errorf("having kamar worker run at login: %w", err)
			}
			if said != "" {
				fmt.Fprintln(cmd.OutOrStdout(), said)
			}
			return nil
		},
	}
}

// trustFolder marks a folder as one Claude Code trusts in its .claude.json, as accepting its trust dialog would.
func trustFolder(dir string) error {
	path, err := claudeJSON()
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	conf := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &conf); err != nil {
			return err
		}
	}
	projects, _ := conf["projects"].(map[string]any)
	if projects == nil {
		projects = map[string]any{}
		conf["projects"] = projects
	}
	project, _ := projects[dir].(map[string]any)
	if project == nil {
		project = map[string]any{}
		projects[dir] = project
	}
	if project["hasTrustDialogAccepted"] == true {
		return nil
	}
	project["hasTrustDialogAccepted"] = true
	data, err := json.MarshalIndent(conf, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".kamar.tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// claudeJSON is the file Claude Code keeps its trusted folders in: in CLAUDE_CONFIG_DIR when set, else ~/.claude.json.
func claudeJSON() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, ".claude.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude.json"), nil
}
