package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/memory/check"
)

func newCheckCmd(brain *string) *cobra.Command {
	var project string
	var local bool
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Check every note against the files, commits, issues and notes it cites",
		Long: "Check every note against the files, commits, issues and notes it cites.\n\n" +
			"stale   the note is wrong: a file it cites was deleted, an issue it calls open is\n" +
			"        closed, a note it links to does not exist, or a deploy it leaves work for\n" +
			"        (pending: release or main) happened.\n" +
			"review  the note may be outdated: a file or commit cannot be found, a commit is on\n" +
			"        no remote branch, an issue closed after the note was last updated, a tag is a\n" +
			"        spelling of another, its modified or verified date is later than the file, or a\n" +
			"        task of kamar's said lately that the note confused it.\n\n" +
			"Files and commits are looked up in this machine's repos of each project (kamar link).\n" +
			"Linear issues are checked with a personal API key in LINEAR_API_KEY, or the one in kamar's\n" +
			"Linear key file.\n\n" +
			"kamar's server checks the brain on its own too, every 30 minutes, against its clones and\n" +
			"Linear: on a computer connected to it, what it found and this check did not comes after.\n" +
			"--local leaves it out.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts, err := checkOptions(cmd.Context(), *brain, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			opts.Project = project
			rep, err := check.Run(cmd.Context(), opts)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if err := printReport(out, rep); err != nil || local {
				return err
			}
			srv := serverOf(*brain)
			if srv == nil {
				return nil
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
			defer cancel()
			found, waiting, err := srv.Findings(ctx, project)
			if err != nil {
				fmt.Fprintln(out, "kamar's server:", err)
				return nil
			}
			found = slices.DeleteFunc(found, func(f check.Finding) bool {
				return slices.ContainsFunc(rep.Findings, func(o check.Finding) bool { return o.Note == f.Note && o.Ref == f.Ref })
			})
			if len(found) > 0 {
				fmt.Fprintln(out, "\nkamar's server also found, checking against its clones and Linear:")
				w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
				for i, f := range found {
					if i == 0 || f.Note != found[i-1].Note {
						fmt.Fprintln(w, f.Note)
					}
					fmt.Fprintf(w, "  %s\t%s\t%s\n", f.Severity, f.Ref, f.Message)
				}
				if err := w.Flush(); err != nil {
					return err
				}
			}
			for _, n := range waiting {
				fmt.Fprintf(out, "a fix of %s, drafted by kamar, waits for the user's approval in kamar\n", n)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "check only this project")
	cmd.Flags().BoolVar(&local, "local", false, "leave out what kamar's server found")
	brainFlag(cmd, brain)
	return cmd
}

func notes(n int) string {
	if n == 1 {
		return "1 note"
	}
	return fmt.Sprintf("%d notes", n)
}

func printReport(out io.Writer, rep check.Report) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	stale, review := map[string]bool{}, map[string]bool{}
	for i, f := range rep.Findings {
		if i == 0 || f.Note != rep.Findings[i-1].Note {
			if i > 0 {
				fmt.Fprintln(w)
			}
			fmt.Fprintln(w, f.Note)
		}
		fmt.Fprintf(w, "  %s\t%s\t%s\n", f.Severity, f.Ref, f.Message)
		if f.Severity == check.Stale {
			stale[f.Note] = true
		} else {
			review[f.Note] = true
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	toReview := 0
	for n := range review {
		if !stale[n] {
			toReview++
		}
	}
	if len(rep.Findings) > 0 {
		fmt.Fprintln(out)
	}
	fmt.Fprintf(out, "checked %s: %d stale, %d to review, %d with no findings\n",
		notes(rep.Notes), len(stale), toReview, rep.Notes-len(stale)-toReview)
	for _, s := range rep.Skipped {
		fmt.Fprintln(out, "skipped:", s)
	}
	return nil
}
