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
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
	"golang.org/x/term"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/remote"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/voice"
)

// workerConfig is how this computer reaches kamar's server: its address, this computer's name and token there, how
// many tasks it runs at once, and the Cloudflare Access service token, when Access is in front of the server.
type workerConfig struct {
	Server       string `yaml:"server"`
	Machine      string `yaml:"machine"`
	Slots        int    `yaml:"slots"`
	Token        string `yaml:"token"`
	AccessID     string `yaml:"access_id,omitempty"`
	AccessSecret string `yaml:"access_secret,omitempty"`
	// Voice says whether this computer transcribes what the user says for kamar; by default it does when it has an
	// NVIDIA GPU and uv to run the transcriber with.
	Voice *bool `yaml:"voice,omitempty"`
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
				_, _, perr := b.pull(sctx, &st)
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

// transcriber is kamar whisper on this computer, started only when a recording comes, or nil when this computer
// does not transcribe.
func (wc workerConfig) transcriber(say func(string)) *voice.Local {
	if wc.Voice != nil && !*wc.Voice {
		return nil
	}
	if wc.Voice == nil && !hasGPU() {
		return nil
	}
	if _, err := exec.LookPath("uv"); err != nil {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	l := &voice.Local{Command: []string{exe, "whisper", "--port", "8178"}, Idle: 10 * time.Minute, Say: say}
	if dir, err := os.UserCacheDir(); err == nil {
		_ = os.MkdirAll(filepath.Join(dir, "kamar"), 0o700)
		if f, err := os.OpenFile(filepath.Join(dir, "kamar", "whisper.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			l.Log = f
		}
	}
	return l
}

// hasGPU says whether this computer has an NVIDIA GPU the transcriber can use, as WSL on a Windows PC with one does.
func hasGPU() bool {
	for _, bin := range []string{"nvidia-smi", "/usr/lib/wsl/lib/nvidia-smi"} {
		if exec.Command(bin, "-L").Run() == nil {
			return true
		}
	}
	return false
}

func newWorkerCmd() *cobra.Command {
	var af agentFlags
	var slots int
	cmd := &cobra.Command{
		Use:   "worker",
		Short: "Run on this computer the tasks kamar's server has for it",
		Long: "Run on this computer the tasks kamar's server has for it, up to --slots at once, with this computer's\n" +
			"Claude, clones and GitHub token. The server keeps everything else; its apps show how the tasks go, logs\n" +
			"included. Connect the computer first with kamar worker connect. Ctrl-C stops it, and the tasks it runs\n" +
			"end stopped.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			wc, err := loadWorker()
			if err != nil {
				return err
			}
			data, err := dataDir()
			if err != nil {
				return err
			}
			f, err := af.factory(data, nil)
			if err != nil {
				return err
			}
			if slots <= 0 {
				slots = max(wc.Slots, 1)
			}
			out := &lockedWriter{w: cmd.OutOrStdout()}
			say := func(line string) { fmt.Fprintf(out, "%s %s\n", time.Now().Format("15:04:05"), line) }
			w := &remote.Worker{
				Client: wc.client(), Machine: wc.Machine, Slots: slots, Say: say,
				Version: release, Platform: runtime.GOOS + "/" + runtime.GOARCH, Update: selfUpdate(wc.client()),
				Exec: queue.Exec{Factory: f, Publisher: publishers(), Steer: true},
				Identity: func(author string) (repo.Identity, bool) {
					id, err := identity(author)
					return id, err == nil
				},
			}
			if listener := wc.transcriber(say); listener != nil {
				w.Transcribe = listener.Transcribe
				defer listener.Stop()
				say("transcribing what you say to Strange here too, with the GPU; the transcriber runs only while it is used")
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			say(fmt.Sprintf("running here, as %q, the tasks kamar's server at %s has for this computer, up to %d at once; Ctrl-C stops it",
				wc.Machine, wc.Server, slots))
			go func() {
				sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				defer cancel()
				_ = wc.client().ShareAccess(sctx)
			}()
			go keepBrain(ctx, wc, say)
			return w.Run(ctx)
		},
	}
	af.bind(cmd)
	cmd.Flags().IntVar(&slots, "slots", 0, "the most tasks at once (default: as connected)")
	cmd.AddCommand(newWorkerConnectCmd())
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
			path, err := workerFile()
			if err != nil {
				return err
			}
			data, err := yaml.Marshal(wc)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				return err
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
