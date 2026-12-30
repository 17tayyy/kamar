package main

import (
	"fmt"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/upgrade"
)

// succession is how the kamar in place follows a kamar serve that ends, unless that one is told to stop first.
type succession struct {
	up      *upgrade.Updater
	watched func() bool
	stopped atomic.Bool
	signals chan os.Signal
	heard   chan struct{}
	release sync.Once
	mu      sync.Mutex
}

func newSuccession(up *upgrade.Updater) *succession {
	return &succession{up: up, watched: upgrade.Watched()}
}

// stopWhenTold calls stop when kamar is told to stop. It takes the signals until run lets another kamar follow: one that
// comes while kamar serve closes, to give way to a version just installed, must not cut it, but takes that version back
// at once, since whoever told it may not wait for it to close.
func (s *succession) stopWhenTold(stop func()) {
	s.signals, s.heard = make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(s.signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		defer close(s.heard)
		for range s.signals {
			s.stopped.Store(true)
			stop()
			s.up.TakeBack()
		}
	}()
}

// told says whether kamar was told to stop.
func (s *succession) told() bool { return s.stopped.Load() }

// run runs the kamar in place in this one's stead, with this one's arguments, and returns only when it cannot or, with
// no error, when kamar was told to stop. A kamar that another watches leaves it to its watcher.
func (s *succession) run() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watched() && !s.told() {
		os.Exit(upgrade.RunNext)
	}
	return runKamar(s.up, os.Args, func() bool {
		s.release.Do(func() {
			if s.signals != nil {
				signal.Stop(s.signals)
				close(s.signals)
				<-s.heard
			}
		})
		if s.told() {
			s.up.TakeBack()
		}
		return s.told()
	})
}

// runKamar runs the kamar in place with args, watched by the one before when it has not started yet, unless told, which
// lets go of the signals, says that kamar was told to stop. A signal that comes after that ends kamar as any other
// program, with the version before in place.
func runKamar(up *upgrade.Updater, args []string, told func() bool) error {
	up.SetAside()
	if told() {
		return nil
	}
	if prev := up.Previous(); prev != "" {
		err := execArgs(prev, append([]string{args[0], "watch-update", up.Exe, "--"}, args[1:]...))
		up.Say("kamar starts its new version with nobody watching it: " + err.Error())
		up.PutForward()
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
			told := make(chan os.Signal, 4)
			signal.Notify(told, os.Interrupt, syscall.SIGTERM)
			// A kamar that whoever started it had ignore the end of its terminal, as nohup does, goes on ignoring it.
			if !signal.Ignored(syscall.SIGHUP) {
				signal.Notify(told, syscall.SIGHUP)
			}
			data, err := dataDir()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			up := &upgrade.Updater{Data: data, Exe: args[0], Version: release,
				Say: func(line string) { fmt.Fprintf(out, "%s %s\n", time.Now().Format("15:04:05"), line) }}
			// Its environment is that of the kamar serve that installed the first of the versions it watches, not of the
			// last one.
			if err := account.RecallUserFolder(data); err != nil {
				up.Say("telling the new version which Claude Code folder is yours: " + err.Error())
			}
			run := append([]string{os.Args[0]}, args[1:]...)
			code, next := up.Watch(run, told)
			if next {
				return runKamar(up, run, func() bool {
					signal.Stop(told)
					select {
					case <-told:
						up.TakeBack()
						return true
					default:
						return false
					}
				})
			}
			if code != 0 {
				os.Exit(code)
			}
			return nil
		},
	}
}
