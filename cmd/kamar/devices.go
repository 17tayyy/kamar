package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
)

func newPairCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "pair <code>",
		Short: "Pair a device with kamar: the desktop app, a phone or a browser, by the code it shows",
		Long: "Pair a device with kamar by the code it shows, so that it reaches kamar serve: it gets a token of its own,\n" +
			"which kamar devices rm takes back. It says which device asks and waits for your yes. It runs only at a\n" +
			"terminal of yours, not under an agent, so that no agent pairs itself.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if os.Getenv("CLAUDECODE") != "" || !(isatty.IsTerminal(os.Stdin.Fd()) || isatty.IsCygwinTerminal(os.Stdin.Fd())) {
				return errors.New("kamar pair runs only at a terminal of yours, not under an agent or Claude Code: run it in a terminal")
			}
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			p, err := k.store.WaitingPairing(args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "pair %q, which shows %s? [y/N] ", p.Name, p.Code)
			answer, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" && a != "s" && a != "si" && a != "sí" {
				fmt.Fprintln(cmd.OutOrStdout(), "not paired")
				return nil
			}
			d, err := k.store.ApprovePairing(p.Code)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "paired %s as device %s; kamar devices rm %s unpairs it\n", d.Name, d.ID, d.ID)
			return nil
		},
	}
}

func newDevicesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "devices",
		Short: "List the devices paired with kamar",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			ds, err := k.store.Devices()
			if err != nil {
				return err
			}
			if len(ds) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no devices paired: open the desktop app, or kamar serve's address in a browser, and pair it with kamar pair <code>")
				return nil
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tNAME\tPAIRED\tSEEN")
			for _, d := range ds {
				seen := "never"
				if !d.Seen.IsZero() {
					if seen = age(d.Seen); seen != "now" {
						seen += " ago"
					}
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", d.ID, d.Name, d.Created.Local().Format("2006-01-02 15:04"), seen)
			}
			return w.Flush()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "rm <id>",
		Short: "Unpair a device: its token stops working",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			if err := k.store.RemoveDevice(args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "unpaired %s\n", args[0])
			return nil
		},
	})
	return cmd
}
