package main

import (
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/intake"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func newLinearCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "linear",
		Short: "See what kamar would take from Linear, without taking anything",
		Long: "See what kamar would take from Linear, without taking anything: whose key it uses, the\n" +
			"label and teams it looks at, and each labeled open issue with the repository it would go to\n" +
			"and the task it has.\n\n" +
			"kamar serve takes those issues as tasks with a pull request, tells each issue when it takes\n" +
			"it and when its task ends, and moves it to the states kamar.yaml names. kamar.yaml, in\n" +
			"kamar's config folder, says which repositories take the issues of which team:\n\n" +
			"  linear:\n" +
			"    label: kamar           # the label that hands an issue to kamar\n" +
			"    every: 2m              # how often kamar serve looks\n" +
			"  repos:\n" +
			"    - source: git@github.com:acme/api.git\n" +
			"      gates: [\"test=go test ./...\"]\n" +
			"      linear:\n" +
			"        team: ENG          # issues of this team\n" +
			"        project: API       # and of this project, when set\n" +
			"        started: In Progress\n" +
			"        review: In Review\n\n" +
			"The Linear API key goes in linear-token in the same folder, readable only by you.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			in, err := linearIntake(k.store, nil)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if in == nil {
				fmt.Fprintln(out, "no repository in kamar.yaml takes Linear issues: kamar linear --help says how")
				return nil
			}
			who, err := in.Client.Viewer(cmd.Context())
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "Linear as %s, taking open issues labeled %q from %v\n", who, in.Config.Linear.Label, in.Teams())
			cs, err := in.Candidates(cmd.Context())
			if err != nil {
				return err
			}
			if len(cs) == 0 {
				fmt.Fprintln(out, "no issue carries the label")
				return nil
			}
			w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "ISSUE\tSTATE\tREPO\tTASK\tTITLE")
			for _, c := range cs {
				to, task := "none takes it", "kamar serve takes it"
				if c.Repo != nil {
					to = repo.Name(c.Repo.Source)
				} else {
					task = "-"
				}
				if c.Task != nil {
					task = c.Task.ID + " " + string(c.Task.State)
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", c.Issue.Identifier, c.Issue.State, to, task, clip(c.Issue.Title, 50))
			}
			return w.Flush()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "take <issue>",
		Short: "Queue the task of a Linear issue now, whether or not it carries the label or had a task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			k, err := open()
			if err != nil {
				return err
			}
			defer k.Close()
			in, err := linearIntake(k.store, nil)
			if err != nil {
				return err
			}
			if in == nil {
				return fmt.Errorf("no repository in kamar.yaml takes Linear issues: kamar linear --help says how")
			}
			t, err := in.TakeByID(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "queued %s for %s\n", t.ID, t.Issue)
			return nil
		},
	})
	return cmd
}

// linearIntake is how kamar takes issues from Linear, or nil when no repository in kamar.yaml takes any.
func linearIntake(s *store.Store, say func(string)) (*intake.Linear, error) {
	c, err := config.Load()
	if err != nil {
		return nil, err
	}
	in := &intake.Linear{Store: s, Config: c, Say: say}
	if len(in.Teams()) == 0 {
		return nil, nil
	}
	path, err := linear.KeyFile()
	if err != nil {
		return nil, err
	}
	key, err := linear.ReadKey(path)
	if err != nil {
		return nil, err
	}
	in.Client = linear.Client{Key: key}
	return in, nil
}

// pollEvery is how often kamar serve looks at Linear: kamar.yaml's every, or two minutes.
func pollEvery(in *intake.Linear) (time.Duration, error) {
	if in == nil || in.Config.Linear.Every == "" {
		return 2 * time.Minute, nil
	}
	d, err := time.ParseDuration(in.Config.Linear.Every)
	if err != nil || d < 30*time.Second {
		return 0, fmt.Errorf("kamar.yaml: linear.every %q: give a duration of at least 30s, such as 2m", in.Config.Linear.Every)
	}
	return d, nil
}
