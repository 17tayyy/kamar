package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/remote"
	"github.com/17tayyy/kamar/internal/ui"
)

func newApproveCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "approve <code>",
		Short: "Let a machine or an app that shows a code into the brain, or turn it away",
		Long: "Let a machine or an app that shows a code into the brain, or turn it away.\n\n" +
			"A new machine shows a code when kamar setup <server-url> asks to connect it, and an\n" +
			"MCP client such as claude.ai shows one on the server's page when it asks to use the\n" +
			"brain. Run kamar approve with that code on a machine already connected: it says what\n" +
			"asks and from where, and lets it in only once you confirm.\n\n" +
			"It runs in a terminal and never under a coding agent: letting something into the\n" +
			"brain is the user's call.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			code := args[0]
			if ui.UnderAgent() {
				return fmt.Errorf("letting something into the brain is the user's call: ask them to run kamar approve %s in a terminal of their own", code)
			}
			in, ok := cmd.InOrStdin().(*os.File)
			if !ok || !isTerminal(in) {
				return errors.New("run kamar approve in a terminal, to see what asks before you let it in")
			}
			client, err := requireRemote(30 * time.Second)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			a, err := client.Approval(ctx, code)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			u := ui.New(out, in)
			defer u.Close()
			reader := bufio.NewReader(in)
			confirm := func(question string) (bool, error) {
				if u.CanAsk() {
					return u.Confirm(question, false)
				}
				fmt.Fprintf(out, "%s [y/N] ", question)
				answer, _ := reader.ReadString('\n')
				a := strings.ToLower(strings.TrimSpace(answer))
				return a == "y" || a == "yes", nil
			}
			say := func(title string, lines ...string) {
				if u.Fancy() {
					u.Note(title, lines...)
					return
				}
				fmt.Fprintln(out, title)
				for _, l := range lines {
					fmt.Fprintln(out, "  "+l)
				}
			}
			asked := fmt.Sprintf("from %s, %s", a.From, since(a.Asked))
			if a.App {
				lines := []string{"It answers to " + a.Host + ", " + asked + ".", "Once in, it reads your notes and preferences, and writes and changes notes."}
				if a.Closed {
					lines = append(lines, "The brain is end-to-end encrypted and closed to the AIs that run in the cloud:",
						"it reads nothing until you run kamar keys cloud-ai on.")
				}
				say(a.Client+" asks to use the brain, as "+a.Name, lines...)
			} else {
				say("A machine asks to connect as "+a.Name, "It asks "+asked+".", "Approve it only if you started kamar setup on it just now.")
			}
			yes, err := confirm("Let it in?")
			if err != nil {
				return err
			}
			if !yes {
				if _, err := client.Decide(ctx, code, remote.Decision{}); err != nil {
					return err
				}
				done(u, out, "Turned away: "+a.Name+" stops waiting.")
				return nil
			}
			d := remote.Decision{Approve: true, Name: name}
			got, err := client.Decide(ctx, code, d)
			if errors.Is(err, remote.ErrNameTaken) {
				taken := cmpName(name, a.Name)
				replace, cerr := confirm(taken + " has a token of the brain already. Replace it? Whatever uses it stops syncing until it connects again.")
				if cerr != nil {
					return cerr
				}
				if !replace {
					return fmt.Errorf("not approved: give it another name with --name, then run kamar approve %s again", code)
				}
				d.Replace = true
				got, err = client.Decide(ctx, code, d)
			}
			if err != nil {
				return err
			}
			switch {
			case a.App:
				done(u, out, a.Client+" is in as "+got.Name+": its page sends you back to it.")
			case got.Sealed:
				done(u, out, got.Name+" is in. The brain is end-to-end encrypted, so it still needs the key: approve it with kamar keys approve once it asks.")
			default:
				done(u, out, got.Name+" is in: it carries on by itself.")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "the name to give it instead of the one it asked for")
	return cmd
}

func done(u *ui.UI, out io.Writer, msg string) {
	if u.Fancy() {
		u.Step(msg)
		return
	}
	fmt.Fprintln(out, msg)
}

func cmpName(given, asked string) string {
	if given != "" {
		return remote.MachineName(given)
	}
	return asked
}

func since(t time.Time) string {
	switch d := time.Since(t); {
	case d < time.Minute:
		return "just now"
	case d < 2*time.Minute:
		return "a minute ago"
	default:
		return fmt.Sprintf("%d minutes ago", int(d.Minutes()))
	}
}
