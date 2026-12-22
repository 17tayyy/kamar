package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/vault"
)

// keeper is where the secrets and keys a command gives go: the server this computer is connected to, or this
// computer's own kamar, through the same code as its apps.
type keeper interface {
	SetSecret(ctx context.Context, repo, name, value string, remove bool) error
	SetSecretHosts(ctx context.Context, repo, name, value string, hosts []string, header string) error
	Secrets(ctx context.Context, repo string) ([]vault.Secret, error)
	HasHosts(ctx context.Context, repo string) (bool, error)
	SaveKey(ctx context.Context, name, key string, remove bool) error
	GiveTaskSecret(ctx context.Context, id, name, value string) error
}

// openKeeper is the connected server, unless local asks for this computer's kamar; done closes what it opened.
func openKeeper(local bool) (k keeper, done func(), err error) {
	if c, ok := connected(local); ok {
		return c, func() {}, nil
	}
	here, err := open()
	if err != nil {
		return nil, nil, err
	}
	cfg, err := config.Open("")
	if err != nil {
		here.Close()
		return nil, nil, err
	}
	s := &api.Server{Store: here.store, Data: here.data, Config: cfg, Keys: keys(),
		Tools: &mcp.Server{Store: here.store, Config: cfg, Data: here.data},
		Vault: &vault.Vault{DB: here.store.DB(), KeyFile: filepath.Join(here.data, "vault.key")}}
	return localKeeper{s}, func() { here.Close() }, nil
}

type localKeeper struct{ s *api.Server }

func (l localKeeper) SetSecret(_ context.Context, repo, name, value string, remove bool) error {
	_, _, err := l.s.SetSecret(repo, name, value, remove)
	return err
}

func (l localKeeper) SetSecretHosts(_ context.Context, repo, name, value string, hosts []string, header string) error {
	_, err := l.s.SetSecretHosts(repo, name, value, hosts, header)
	return err
}

func (l localKeeper) Secrets(_ context.Context, repo string) ([]vault.Secret, error) {
	list, _, err := l.s.Secrets(repo)
	return list, err
}

// HasHosts asks kamar.yaml, not the vault: the environment of a task may not say which data folder kamar has.
func (l localKeeper) HasHosts(_ context.Context, repo string) (bool, error) {
	return l.s.HasHosts(repo), nil
}

func (l localKeeper) SaveKey(ctx context.Context, name, key string, remove bool) error {
	_, err := l.s.SaveKey(ctx, name, key, remove)
	return err
}

func (l localKeeper) GiveTaskSecret(_ context.Context, id, name, value string) error {
	_, _, err := l.s.GiveTaskSecret(id, name, value)
	return err
}

// readValue reads a secret's value from a hidden prompt on a terminal, or else from stdin whole, never from the
// command line, so that it stays out of the shell's history.
func readValue(cmd *cobra.Command, what string) (string, error) {
	in := cmd.InOrStdin()
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprintf(cmd.ErrOrStderr(), "%s (hidden): ", what)
		data, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(cmd.ErrOrStderr())
		if err != nil {
			return "", err
		}
		return checkValue(string(data))
	}
	data, err := io.ReadAll(io.LimitReader(in, 1<<20))
	if err != nil {
		return "", err
	}
	return checkValue(string(data))
}

func checkValue(v string) (string, error) {
	v = strings.TrimRight(v, "\r\n")
	if strings.TrimSpace(v) == "" {
		return "", errors.New("no value: type it at the prompt or pipe it in on stdin")
	}
	return v, nil
}

const valueHelp = "The value is read from a hidden prompt, or from stdin when it is piped in, and never from the command line,\n" +
	"so that it stays out of the shell's history; kamar never prints it."

const localHelp = "On a computer connected to a kamar server with kamar worker connect, it goes to that server; --local to this\n" +
	"computer's own kamar."

const hostsHelp = "With hosts, the tasks get a marker instead of the value: kamar puts the value in only on requests to those\n" +
	"hosts, in the secret's header, and cuts and tells you of a request that takes the marker elsewhere. A host is a\n" +
	"name, such as api.example.com, by HTTPS on port 443 unless it says another; http:// before it allows plain HTTP."

const headerHelp = "the header the secret goes in on requests to its hosts, such as x-api-key (default \"" + secretproxy.DefaultHeader + "\")"

func newSecretSetCmd() *cobra.Command {
	var local bool
	var hosts []string
	var header string
	cmd := &cobra.Command{
		Use:   "set <repo> <NAME>",
		Short: "Keep a secret of a repository, for its tasks and sessions",
		Long:  "Keep a secret of a repository, which its tasks and sessions get in their environment as $NAME.\n\n" + valueHelp + "\n\n" + hostsHelp + "\n\n" + localHelp,
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if header != "" && len(hosts) == 0 {
				return errors.New("--header goes with --host: say the hosts the secret goes to")
			}
			value, err := readValue(cmd, args[1])
			if err != nil {
				return err
			}
			k, done, err := openKeeper(local)
			if err != nil {
				return err
			}
			defer done()
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			if err := mayChange(ctx, k, args[0]); err != nil {
				return err
			}
			if len(hosts) > 0 {
				err = k.SetSecretHosts(ctx, args[0], args[1], value, hosts, header)
			} else {
				err = k.SetSecret(ctx, args[0], args[1], value, false)
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "kept %s for %s\n", strings.TrimSpace(args[1]), args[0])
			return nil
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "keep it in this computer's kamar, even when it is connected to a server")
	cmd.Flags().StringSliceVar(&hosts, "host", nil, "a host the secret goes to, for tasks to get a marker instead of it; repeat it for more")
	cmd.Flags().StringVar(&header, "header", "", headerHelp)
	return cmd
}

func newSecretHostsCmd() *cobra.Command {
	var local, anywhere bool
	var header string
	cmd := &cobra.Command{
		Use:   "hosts <repo> <NAME> [host]...",
		Short: "Say which hosts a secret goes to, for tasks not to get its value",
		Long:  "Say which hosts a secret kamar keeps goes to, and in which header, in place of those it had.\n\n" + hostsHelp + "\n\n" + localHelp,
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			hosts := args[2:]
			if anywhere == (len(hosts) > 0) {
				return errors.New("give the hosts it goes to, or --anywhere for tasks to get its value again")
			}
			k, done, err := openKeeper(local)
			if err != nil {
				return err
			}
			defer done()
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			if err := mayChange(ctx, k, args[0]); err != nil {
				return err
			}
			if err := k.SetSecretHosts(ctx, args[0], args[1], "", hosts, header); err != nil {
				return err
			}
			if anywhere {
				fmt.Fprintf(cmd.OutOrStdout(), "%s has no hosts: the tasks of %s get its value\n", args[1], args[0])
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "%s goes only to %s: the tasks of %s get a marker\n", args[1], strings.Join(hosts, ", "), args[0])
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "change this computer's kamar's, even when it is connected to a server")
	cmd.Flags().BoolVar(&anywhere, "anywhere", false, "take its hosts away: the tasks get its value, as without hosts")
	cmd.Flags().StringVar(&header, "header", "", headerHelp)
	return cmd
}

func newSecretListCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "list <repo>",
		Short: "Name the secrets kamar keeps for a repository, without their values",
		Long:  "Name the secrets kamar keeps for a repository, without their values.\n\n" + localHelp,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, done, err := openKeeper(local)
			if err != nil {
				return err
			}
			defer done()
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			list, err := k.Secrets(ctx, args[0])
			if err != nil {
				return err
			}
			if len(list) == 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "kamar keeps no secrets for %s\n", args[0])
			}
			for _, s := range list {
				line := s.Name
				if len(s.Hosts) > 0 {
					header := s.Header
					if header == "" {
						header = secretproxy.DefaultHeader
					}
					line += " (only to " + strings.Join(s.Hosts, ", ") + ", in " + header + ")"
				}
				fmt.Fprintln(cmd.OutOrStdout(), line)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "list this computer's kamar's, even when it is connected to a server")
	return cmd
}

func newSecretRemoveCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "remove <repo> <NAME>",
		Short: "Forget a secret of a repository",
		Long:  "Forget a secret of a repository.\n\n" + localHelp,
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, done, err := openKeeper(local)
			if err != nil {
				return err
			}
			defer done()
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			if err := mayChange(ctx, k, args[0]); err != nil {
				return err
			}
			if err := k.SetSecret(ctx, args[0], args[1], "", true); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "removed %s from %s\n", strings.TrimSpace(args[1]), args[0])
			return nil
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "remove it from this computer's kamar, even when it is connected to a server")
	return cmd
}

func newKeysCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "keys",
		Short: "The keys kamar uses itself, such as its GitHub token and its Linear key",
	}
	for _, remove := range []bool{false, true} {
		var local bool
		sub := &cobra.Command{
			Use:   "set <name>",
			Short: "Keep one of kamar's keys, such as github or linear, once kamar checks it works",
			Long: "Keep one of kamar's keys, such as github, github:<owner> or linear, once kamar checks it works. kamar\n" +
				"never shows it again.\n\n" + valueHelp + "\n\n" + localHelp,
			Args: cobra.ExactArgs(1),
		}
		if remove {
			sub.Use, sub.Short, sub.Long = "remove <name>", "Remove one of kamar's keys", "Remove one of kamar's keys.\n\n"+localHelp
		}
		sub.RunE = func(cmd *cobra.Command, args []string) error {
			var value string
			if !remove {
				var err error
				if value, err = readValue(cmd, args[0]); err != nil {
					return err
				}
			}
			k, done, err := openKeeper(local)
			if err != nil {
				return err
			}
			defer done()
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			if err := k.SaveKey(ctx, args[0], value, remove); err != nil {
				return err
			}
			if remove {
				fmt.Fprintf(cmd.OutOrStdout(), "removed the %s key\n", args[0])
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "the %s key works and kamar keeps it\n", args[0])
			}
			return nil
		}
		sub.Flags().BoolVar(&local, "local", false, "change this computer's kamar's key, even when it is connected to a server")
		cmd.AddCommand(sub)
	}
	return cmd
}

func newTaskSecretCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "secret <id> <NAME>",
		Short: "Give a task the secret it waits for, and have it go on",
		Long: "Give a task the secret it waits for: kamar keeps it for the task's repository and the task goes on with it\n" +
			"in its environment as $NAME.\n\n" + valueHelp + "\n\n" + localHelp,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			value, err := readValue(cmd, args[1])
			if err != nil {
				return err
			}
			k, done, err := openKeeper(local)
			if err != nil {
				return err
			}
			defer done()
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			if err := k.GiveTaskSecret(ctx, args[0], args[1], value); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "kept %s; %s goes on\n", strings.TrimSpace(args[1]), args[0])
			return nil
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "give it to a task of this computer's kamar, even when it is connected to a server")
	return cmd
}
