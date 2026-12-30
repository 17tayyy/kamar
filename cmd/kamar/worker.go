package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
	"golang.org/x/term"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/remote"
)

// workerConfig is how this computer reaches kamar's server: its address, this computer's name and token there, how
// many tasks it runs at once, and the Cloudflare Access service token, when Access is in front of the server.
type workerConfig struct {
	Server  string `yaml:"server"`
	Machine string `yaml:"machine"`
	Slots   int    `yaml:"slots"`
	// Memory, such as 10G, is the most memory the agents, setups and gates of all its tasks take together; empty for
	// no limit.
	Memory       string `yaml:"memory,omitempty"`
	Token        string `yaml:"token"`
	AccessID     string `yaml:"access_id,omitempty"`
	AccessSecret string `yaml:"access_secret,omitempty"`
	// RemoteControl is the folder kamar worker keeps Claude Code's Remote Control running in, for the Claude app to
	// open sessions on this computer; empty when it is off.
	RemoteControl string `yaml:"remote_control,omitempty"`
	// ClaudeConfig is the folder of the Claude Code configuration and login that kamar worker's agents and Remote
	// Control use, as CLAUDE_CONFIG_DIR; empty for Claude Code's own.
	ClaudeConfig string `yaml:"claude_config,omitempty"`
	// ChatClaudeConfig is the folder Remote Control uses instead, for the sessions the user opens here from the Claude app
	// to spend another account than the tasks; empty for ClaudeConfig's. kamar's Settings may name another.
	ChatClaudeConfig string `yaml:"chat_claude_config,omitempty"`
}

// useClaudeConfig has every Claude Code this process starts from now on use the configuration and login in folder.
func useClaudeConfig(folder string) (string, error) {
	dir, err := filepath.Abs(expandHome(folder))
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("claude_config in worker.yaml: %s is not a folder", dir)
	}
	return dir, proc.UseClaudeConfig(dir)
}

func workerFile() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "worker.yaml"), nil
}

func loadWorker() (workerConfig, error) {
	var wc workerConfig
	path, err := workerFile()
	if err != nil {
		return wc, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return wc, errors.New("this computer is not connected to a kamar server: run kamar worker connect <its address> first")
	} else if err != nil {
		return wc, err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return wc, fmt.Errorf("%s holds this computer's token, and others can read it: chmod 600 it", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return wc, err
	}
	if err := yaml.Unmarshal(data, &wc); err != nil {
		return wc, fmt.Errorf("%s: %w", path, err)
	}
	return wc, nil
}

// oldWorker reads the worker.yaml there is, if any, for saveWorker, and checks that it can keep what it has before
// connecting spends a pairing or a code.
func oldWorker() ([]byte, error) {
	path, err := workerFile()
	if err != nil {
		return nil, err
	}
	old, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if _, err := mergeWorker(old, workerConfig{}); err != nil {
		return nil, fmt.Errorf("%s: %w; fix it or remove it before connecting", path, err)
	}
	return old, nil
}

// saveWorker writes how this computer reaches kamar's server over old, what worker.yaml had, keeping the rest of it,
// such as memory and remote_control.
func saveWorker(old []byte, wc workerConfig) error {
	path, err := workerFile()
	if err != nil {
		return err
	}
	data, err := mergeWorker(old, wc)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// mergeWorker sets in the worker.yaml old the server, the name, the slots and the credentials of wc, leaving its other
// keys as they were; the Access keys go when wc has none.
func mergeWorker(old []byte, wc workerConfig) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(old, &doc); err != nil {
		return nil, err
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	m := doc.Content[0]
	if m.Kind != yaml.MappingNode {
		return nil, errors.New("it is not a list of settings")
	}
	set := func(key string, value any) error {
		var v yaml.Node
		if err := v.Encode(value); err != nil {
			return err
		}
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				m.Content[i+1] = &v
				return nil
			}
		}
		m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &v)
		return nil
	}
	drop := func(key string) {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				m.Content = slices.Delete(m.Content, i, i+2)
				return
			}
		}
	}
	for _, kv := range []struct {
		key   string
		value any
	}{{"server", wc.Server}, {"machine", wc.Machine}, {"slots", wc.Slots}, {"token", wc.Token}} {
		if err := set(kv.key, kv.value); err != nil {
			return nil, err
		}
	}
	if wc.AccessID == "" {
		drop("access_id")
		drop("access_secret")
	} else {
		if err := set("access_id", wc.AccessID); err != nil {
			return nil, err
		}
		if err := set("access_secret", wc.AccessSecret); err != nil {
			return nil, err
		}
	}
	return yaml.Marshal(&doc)
}

func (wc workerConfig) client() remote.Client {
	return remote.Client{Server: wc.Server, Token: wc.Token, AccessID: wc.AccessID, AccessSecret: wc.AccessSecret}
}

// keepBrain syncs this computer's copy of the brain with kamar's server every couple of minutes, while kamar worker
// runs, when the computer has one, so that what Claude Code writes here reaches kamar and what changes there comes
// down.
func keepBrain(ctx context.Context, wc workerConfig, say func(string)) {
	dir, err := brainDir()
	if err != nil {
		return
	}
	if _, err := os.Stat(filepath.Join(dir, "me")); err != nil {
		return
	}
	b := brainSync{client: wc.client(), dir: dir, say: func(line string) { say("brain: " + line) }}
	for {
		if unlock, err := lockBrain(ctx, dir, 10*time.Second); err == nil {
			if st, err := loadBrainState(dir); err == nil {
				sctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
				_, perr := b.pull(sctx, &st)
				if perr == nil {
					_, perr = b.push(sctx, &st)
				}
				cancel()
				if err := st.save(dir); err == nil && perr != nil && ctx.Err() == nil {
					say("brain: " + perr.Error())
				}
			}
			unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Minute):
		}
	}
}

func newWorkerCmd() *cobra.Command {
	var af agentFlags
	var slots int
	cmd := &cobra.Command{
		Use:   "worker",
		Short: "Run on this computer the tasks kamar's server has for it",
		Long: "Run on this computer the tasks kamar's server has for it, up to --slots at once, with this computer's\n" +
			"Claude, clones and GitHub token. The server keeps everything else; its apps show how the tasks go, logs\n" +
			"included. Connect the computer first with kamar worker connect. Ctrl-C stops it and cancels the tasks it\n" +
			"runs; SIGTERM, as a shutdown, a restart or its service manager sends, stops it and leaves them cut, to go\n" +
			"on here once it is back; SIGUSR1, as kamar worker drain sends, has it take no new tasks and stop once\n" +
			"those it runs end. What it says it also keeps in worker.log, in kamar's state folder; kamar doctor says\n" +
			"where.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) (err error) {
			wc, err := loadWorker()
			if err != nil {
				return err
			}
			unlock, locked, unlockable, err := onlyWorker()
			if err != nil {
				return err
			}
			defer unlock()
			out := &lockedWriter{w: cmd.OutOrStdout()}
			log, lerr := openWorkerLog()
			if lerr != nil {
				log = nil
			}
			defer log.Close()
			say := func(line string) {
				fmt.Fprintf(out, "%s %s\n", time.Now().Format("15:04:05"), line)
				log.Say(line)
			}
			if lerr != nil {
				say("it keeps no log of its own: " + lerr.Error())
			}
			log.Say(fmt.Sprintf("kamar worker %s starts, pid %d", release, os.Getpid()))
			if !locked && runtime.GOOS != "windows" {
				say("another kamar worker could start here at the same time: " + unlockable)
			}
			if err := rememberProgram(); err != nil {
				say("saying where kamar is, for its plugin for Claude Code: " + err.Error())
			}
			if said := endedBadly(); said != "" {
				say(said)
			}
			updated := tookOver()
			if locked {
				dropWorkerState()
			}
			why := ""
			defer func() {
				if err != nil {
					why = ": " + err.Error()
				}
				log.Say(fmt.Sprintf("kamar worker stops, pid %d%s", os.Getpid(), why))
			}()
			data, err := dataDir()
			if err != nil {
				return err
			}
			kept := filepath.Join(data, "chat-folder.json")
			if err := account.KeepUserFolder(updated, kept, wc.ClaudeConfig); err != nil {
				return err
			}
			var claudeConfig string
			if wc.ClaudeConfig != "" {
				if claudeConfig, err = useClaudeConfig(wc.ClaudeConfig); err != nil {
					return err
				}
			}
			f, err := af.factory(data, nil)
			if err != nil {
				return err
			}
			f.SweepMCP()
			if slots <= 0 {
				slots = max(wc.Slots, 1)
			}
			f.Env = append(f.Env, factory.PytestWorkers(runtime.NumCPU(), slots))
			go sweepReviews(cmd.Context(), f, say)
			if claudeConfig != "" {
				say("Claude Code runs here with the configuration and login in " + claudeConfig)
			}
			accounts := claudeAccounts(af.claude, data, func() string { return wc.ChatClaudeConfig }, wc.client().TellAccount, say)
			accounts.Kept = kept
			accounts.Extra = func() []string { return []string{wc.ClaudeConfig, wc.ChatClaudeConfig} }
			// The tasks go by the account kamar's Settings named for them the last time, until they say it again.
			accounts.UseTasks()
			if folder := accounts.Folder(); folder != "" {
				say("Remote Control runs here with the Claude account in " + folder)
			}
			rc := &remoteControl{say: say, account: accounts.Dir, heard: accounts.Heard()}
			// When memory runs out, the kernel kills the agents and gates before kamar worker.
			proc.SetOOMScore(func() int { return config.DefaultOOMScore })
			if wc.Memory != "" {
				if _, err := proc.ParseSize(wc.Memory); err != nil {
					return fmt.Errorf("memory in worker.yaml: %w", err)
				}
			}
			mem := &memoryLimit{say: say}
			if wc.Memory != "" {
				mem.set(cmd.Context(), wc.Memory)
			}
			room := &diskRoom{data: data, say: say}
			f.NoRoom = room.none
			update := selfUpdate(wc.client(), rc.pause, rc.resume)
			w := &remote.Worker{
				Client: wc.client(), Machine: wc.Machine, Slots: slots, Say: say,
				Version: release, Platform: runtime.GOOS + "/" + runtime.GOARCH,
				Exec:     queue.Exec{Factory: f, Publisher: publishers(), Steer: true},
				Identity: authorIdentity,
				Drain:    drainSignal(),
				Memory:   wc.Memory, MemoryState: mem.state,
				Limit: func(memory string) { mem.set(cmd.Context(), memory) },
				Disk:  room.now,
				Running: func(ids []string, draining bool) {
					if err := (workerState{PID: os.Getpid(), Tasks: ids, Draining: draining, Locked: locked}).save(); err != nil {
						say("keeping this worker's state for the desktop app: " + err.Error())
					}
				},
			}
			w.Running(nil, false)
			defer forgetWorkerState()
			ctx, stop := remote.Stopping(cmd.Context())
			defer stop()
			say(fmt.Sprintf("running here, as %q, the tasks kamar's server at %s has for this computer, up to %d at once; Ctrl-C stops it and cancels them",
				wc.Machine, wc.Server, slots))
			go func() {
				sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				defer cancel()
				_ = wc.client().ShareAccess(sctx)
			}()
			w.Update = update
			go keepBrain(ctx, wc, say)
			go showNotices(ctx, wc.client(), say)
			go mem.keep(ctx, nil)
			go room.keep(ctx)
			listener := &remote.Listener{Client: wc.client(), Say: say, Account: accounts}
			accounts.Moved = rc.moved
			go accounts.Run(ctx)
			listened := make(chan struct{})
			go func() {
				defer close(listened)
				listener.Run(ctx)
			}()
			controlled := make(chan struct{})
			go func() {
				defer close(controlled)
				rc.run(ctx)
			}()
			err = w.Run(ctx)
			switch {
			case errors.Is(context.Cause(ctx), remote.StoppedByHand):
				why = ", by hand"
			case ctx.Err() != nil:
				why = ", as the computer or its service manager asked"
			}
			stop()
			<-controlled
			<-listened
			return err
		},
	}
	af.bind(cmd)
	cmd.Flags().IntVar(&slots, "slots", 0, "the most tasks at once (default: as connected)")
	cmd.AddCommand(newWorkerConnectCmd(), newWorkerJoinCmd(), newWorkerUpdateCmd(), newWorkerRemoteControlCmd(),
		newWorkerStateCmd(), newWorkerDrainCmd(), newWorkerWaitCmd())
	return cmd
}

func newWorkerConnectCmd() *cobra.Command {
	var name, accessID string
	var slots int
	cmd := &cobra.Command{
		Use:   "connect <server address>",
		Short: "Connect this computer to kamar's server, to run the tasks meant for it",
		Long: "Connect this computer to kamar's server, such as https://kamar.example.com: it asks to be paired,\n" +
			"and you approve it on the server with kamar pair and the code it shows. With Cloudflare Access in front\n" +
			"of the server, give --access-id the id of a service token Access lets in; kamar asks for its secret, or\n" +
			"reads it from KAMAR_ACCESS_SECRET. What it gets is kept, readable only by you, in kamar's config folder.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			server, err := serverAddress(args[0])
			if err != nil {
				return err
			}
			if name == "" {
				if name, err = os.Hostname(); err != nil {
					return err
				}
			}
			old, err := oldWorker()
			if err != nil {
				return err
			}
			wc := workerConfig{Server: server, Machine: name, Slots: max(slots, 1), AccessID: accessID}
			if accessID != "" {
				if wc.AccessSecret = os.Getenv("KAMAR_ACCESS_SECRET"); wc.AccessSecret == "" {
					if !term.IsTerminal(int(os.Stdin.Fd())) {
						return errors.New("give the Access service token's secret in KAMAR_ACCESS_SECRET")
					}
					fmt.Fprint(cmd.OutOrStdout(), "the Access service token's secret: ")
					secret, err := term.ReadPassword(int(os.Stdin.Fd()))
					fmt.Fprintln(cmd.OutOrStdout())
					if err != nil {
						return err
					}
					wc.AccessSecret = strings.TrimSpace(string(secret))
				}
			}
			c := wc.client()
			ctx, cancel := context.WithTimeout(cmd.Context(), 11*time.Minute)
			defer cancel()
			id, code, err := c.StartPairing(ctx, name+" (worker)")
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "on kamar's server, approve this computer with:\n\n    kamar pair %s\n\nwaiting…\n", code)
			for {
				token, waiting, err := c.ClaimPairing(ctx, id)
				if err != nil {
					return err
				}
				if !waiting {
					wc.Token = token
					break
				}
				select {
				case <-ctx.Done():
					return errors.New("nobody approved it in time: run kamar worker connect again")
				case <-time.After(2 * time.Second):
				}
			}
			if err := saveWorker(old, wc); err != nil {
				return err
			}
			if err := rememberProgram(); err != nil {
				fmt.Fprintln(cmd.OutOrStdout(), "saying where kamar is, for its plugin for Claude Code:", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "connected as %q; kamar worker runs the tasks meant for it\n", name)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "what kamar calls this computer (default: its hostname)")
	cmd.Flags().IntVar(&slots, "slots", 3, "the most tasks at once")
	cmd.Flags().StringVar(&accessID, "access-id", "", "the id of a Cloudflare Access service token, when Access is in front of the server")
	return cmd
}

// serverAddress reads the server's address: https, or http only on this machine or the local network.
func serverAddress(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", fmt.Errorf("%q: write the server's address, such as https://kamar.example.com", raw)
	}
	return u.Scheme + "://" + u.Host, nil
}

// newWorkerJoinCmd connects this computer with the code of the command kamar's app gives in Settings, Computers,
// which runs it: no pairing to approve, and the Access service token comes with the command.
func newWorkerJoinCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "join <server address> <code>",
		Short: "Connect this computer to kamar's server with the command kamar's app gives, and bring kamar's plugin",
		Long: "Connect this computer to kamar's server with the code of the command kamar's app gives, bring kamar's plugin\n" +
			"for Claude Code and leave kamar worker running as a service: of your systemd on Linux and WSL, of launchd on\n" +
			"macOS. Where there is none, it says the command that starts it.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			server, err := serverAddress(args[0])
			if err != nil {
				return err
			}
			old, err := oldWorker()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			wc := workerConfig{Server: server, Slots: 1, AccessID: os.Getenv("KAMAR_ACCESS_ID"), AccessSecret: os.Getenv("KAMAR_ACCESS_SECRET")}
			// Interrupted, it still leaves the service it stopped running.
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
			defer stop()
			back := stopServiceWorker(ctx)
			failed := func(err error) error {
				if lost := back(); lost != nil {
					return fmt.Errorf("%w; and the service that runs kamar worker, stopped to join, does not start again: %v", err, lost)
				}
				return err
			}
			joining, cancel := context.WithTimeout(ctx, time.Minute)
			defer cancel()
			got, err := wc.client().Join(joining, args[1])
			if err != nil {
				return failed(err)
			}
			wc.Machine, wc.Token = got.Machine, got.Token
			if err := saveWorker(old, wc); err != nil {
				return failed(err)
			}
			fmt.Fprintf(out, "kamar: this computer is %q on kamar at %s\n", wc.Machine, server)
			err = installPlugin(ctx, out, "")
			if ctx.Err() != nil {
				exe := shellWord(programOrName())
				fmt.Fprintf(out, "kamar: what is left is kamar's plugin for Claude Code, with\n  %s plugin install\n"+
					"kamar: and kamar worker, unless a service of before starts it again within a minute, with\n  %s worker\n", exe, exe)
				return failed(errors.New("interrupted, with this computer already joined"))
			}
			if err != nil {
				fmt.Fprintln(out, "kamar:", err)
			}
			stop()
			if exe, err := os.Executable(); err == nil {
				dir := filepath.Dir(exe)
				if !slices.Contains(filepath.SplitList(os.Getenv("PATH")), dir) {
					fmt.Fprintf(out, "kamar: %s is not in your PATH; to run kamar yourself, add it, such as with\n  echo 'export PATH=\"%s:$PATH\"' >> ~/.zprofile\n", dir, dir)
				}
			}
			startWorker(cmd.Context(), out)
			return nil
		},
	}
}

// newWorkerUpdateCmd brings kamar on this computer to the server's version, and its plugin with it, when kamar
// worker does not run here to do it: a session's start asks for it, in the background, when the versions differ.
func newWorkerUpdateCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "update <version>",
		Short:  "Bring kamar on this computer to the server's version, and its plugin for Claude Code",
		Args:   cobra.ExactArgs(1),
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			wc, err := loadWorker()
			if err != nil {
				return err
			}
			unlock, ok := updateLock()
			if !ok {
				return nil
			}
			defer unlock()
			ctx, cancel := context.WithTimeout(cmd.Context(), updateLimit)
			defer cancel()
			exe, err := replaceSelf(ctx, wc.client(), args[0])
			if err != nil {
				return err
			}
			return exec.CommandContext(ctx, exe, "plugin", "install").Run()
		},
	}
}

// updateLock keeps two updates of kamar on this computer from running at once, as when two sessions start together.
func updateLock() (func(), bool) {
	path := filepath.Join(os.TempDir(), fmt.Sprintf("kamar-update-%d.lock", os.Getuid()))
	if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) > lockStale {
		_ = os.Remove(path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, false
	}
	f.Close()
	return func() { _ = os.Remove(path) }, true
}
