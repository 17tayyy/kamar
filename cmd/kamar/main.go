// Command kamar runs coding agents on issues and keeps what they learn.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	_ "time/tzdata"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

var release = "dev"

// errQuiet ends a command with a failing exit status once it has said why.
var errQuiet = errors.New("quiet")

func main() {
	if err := newRootCmd().Execute(); err != nil {
		if !errors.Is(err, errQuiet) {
			fmt.Fprintln(os.Stderr, "kamar:", err)
		}
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	home, _ := os.UserHomeDir()
	brain := new(string)
	root := &cobra.Command{
		Use:           "kamar",
		Short:         "Run coding agents on issues",
		Version:       release,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRun: func(*cobra.Command, []string) {
			// A kamar.yaml that cannot be read is for the command that needs it to say.
			if c, err := config.Load(); err == nil {
				github.Use(c.GitHub.GitHub)
			}
		},
	}
	root.SetVersionTemplate("kamar {{.Version}}\n")
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print kamar's version",
		Args:  cobra.NoArgs,
		Run:   func(cmd *cobra.Command, _ []string) { fmt.Fprintln(cmd.OutOrStdout(), "kamar", release) },
	}, newInitCmd(), newDoctorCmd(), newDemoCmd(), newRunCmd(), newAddCmd(), newServeCmd(), newWatchUpdateCmd(), newTasksCmd(), newTaskCmd(), newPublishCmd(), newEditCmd(), newCancelCmd(), newLinearCmd(), newSyncCmd(), newWatchCmd(), newFeedCmd(), newPRsCmd(), newPRCmd(), newReleasesCmd(), newMCPCmd(),
		newProposalsCmd(), newApproveCmd(), newRejectCmd(), newPairCmd(), newDevicesCmd(), newPauseCmd(true), newPauseCmd(false), newWorkerCmd(), newStartCmd(), newUnqueueCmd(), newStartModeCmd(), newSchedulesCmd(), newScheduleCmd(), newGuardsCmd(), newGuardCmd(), newBrainCmd(), newPluginCmd(), newSecretsCmd(), newKeysCmd(),
		newNoteCmd(home, brain), newCheckCmd(brain), newTagsCmd(brain), newTidyCmd(brain), newPrecheckCmd(home, brain), newLinkCmd(home, brain),
		newSkillsCmd(home, brain), newHookCmd(home, brain), newSetupCmd(home))
	return root
}

// dataDir is where kamar keeps its clones, worktrees and runs: KAMAR_DATA, or kamar in the user's data folder.
func dataDir() (string, error) {
	if dir := os.Getenv("KAMAR_DATA"); dir != "" {
		return dir, nil
	}
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return filepath.Join(dir, "kamar"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "kamar"), nil
}
