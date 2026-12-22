package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/upgrade"
)

// nextKamar runs the kamar in place of this one, which has ended, with this one's arguments. A kamar that another
// watches leaves it to its watcher; a version just installed starts watched by the one before it.
func nextKamar(up *upgrade.Updater) func() error {
	watched := upgrade.Watched()
	return func() error {
		if watched() {
			os.Exit(upgrade.RunNext)
		}
		return runKamar(up, os.Args)
	}
}

func runKamar(up *upgrade.Updater, args []string) error {
	if prev := up.Previous(); prev != "" {
		err := execArgs(prev, append([]string{args[0], "watch-update", up.Exe, "--"}, args[1:]...))
		up.Say("kamar starts its new version with nobody watching it: " + err.Error())
	}
	return execArgs(up.Exe, args)
}

func newWatchUpdateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "watch-update <program> -- [arguments]",
		Short: "Run the kamar just installed, and put this one back if it does not serve",
		Long: "kamar serve runs this by itself after it installs a new version: the kamar before watches the new\n" +
			"one start, and puts itself back in place when that one ends or hangs before it serves.",
		Args:   cobra.MinimumNArgs(1),
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := dataDir()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			up := &upgrade.Updater{Data: data, Exe: args[0], Version: release,
				Say: func(line string) { fmt.Fprintf(out, "%s %s\n", time.Now().Format("15:04:05"), line) }}
			told := make(chan os.Signal, 4)
			signal.Notify(told, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
			run := append([]string{os.Args[0]}, args[1:]...)
			code, next := up.Watch(run, told)
			if next {
				return runKamar(up, run)
			}
			if code != 0 {
				os.Exit(code)
			}
			return nil
		},
	}
}
