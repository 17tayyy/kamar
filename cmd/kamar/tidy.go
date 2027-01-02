package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/wong/memory/brain"
	"github.com/17tayyy/wong/memory/graph"
	"github.com/17tayyy/wong/memory/repos"
	"github.com/17tayyy/wong/memory/tidy"
	"github.com/spf13/cobra"

	"github.com/17tayyy/kamar/internal/memory"
)

func newTidyCmd(brainDir *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tidy",
		Short: "List preferences that repeat each other, notes in the wrong folder, notes that grow by additions and notes to archive",
		Long: "List preferences that repeat each other, notes that seem to be in the wrong folder,\n" +
			"notes that grow by dated additions instead of being rewritten with what holds now, and\n" +
			"notes another one supersedes or nobody wrote or verified in 120 days, which the archive\n" +
			"could take.\n\n" +
			"It only reports: merging, moving, rewriting and archiving notes is for the user to\n" +
			"decide, then kamar note move, kamar note remove, an edit and kamar note archive do it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			notes, err := tidy.Load(*brainDir)
			if err != nil {
				return err
			}
			names, err := projectNames(*brainDir)
			if err != nil {
				return err
			}
			describe := map[string]string{}
			for _, n := range notes {
				describe[n.Path] = n.Description
			}
			out := cmd.OutOrStdout()
			dupes := tidy.Duplicates(notes)
			fmt.Fprintf(out, "Preferences that may say the same thing (%d groups):\n", len(dupes))
			for i, group := range dupes {
				for j, path := range group {
					prefix := "    "
					if j == 0 {
						prefix = fmt.Sprintf("%2d) ", i+1)
					}
					fmt.Fprintf(out, "%s%s — %s\n", prefix, path, shorten(describe[path], 90))
				}
			}
			moves := tidy.Misplaced(notes, names)
			fmt.Fprintf(out, "\nNotes that may be in the wrong folder (%d):\n", len(moves))
			for _, m := range moves {
				fmt.Fprintf(out, "    %s -> %s (names it %d times, its own folder %d)\n", m.Note, m.To, m.Score, m.Others)
			}
			growing := tidy.Growing(notes)
			fmt.Fprintf(out, "\nNotes that grow by dated additions, to rewrite with what holds now (%d):\n", len(growing))
			for _, g := range growing {
				fmt.Fprintf(out, "    %s (%d of %d paragraphs open with a date, %s to %s, %d KB)\n", g.Note, g.Dated, g.Parts, g.First, g.Last, (g.Size+512)/1024)
			}
			if g, err := graph.Load(*brainDir); err == nil {
				superseded := g.Superseded()
				for old, by := range superseded {
					// A project's decision takes the place of one it shares with others for itself alone: they still read it.
					shelf, _ := memory.ShelfOf(old)
					by = slices.DeleteFunc(by, func(p string) bool {
						its, _ := memory.ShelfOf(p)
						return its != shelf && its != "me" && shelf != "me"
					})
					if superseded[old] = by; len(by) == 0 {
						delete(superseded, old)
					}
				}
				fmt.Fprintf(out, "\nNotes another one supersedes, which the archive could take (%d):\n", len(superseded))
				for _, old := range slices.Sorted(maps.Keys(superseded)) {
					fmt.Fprintf(out, "    %s (superseded by %s)\n", old, strings.Join(superseded[old], ", "))
				}
			}
			idle := tidy.Idle(notes, time.Now().AddDate(0, 0, -120))
			fmt.Fprintf(out, "\nNotes untouched for 120 days, which the archive could take (%d):\n", len(idle))
			for _, n := range idle {
				fmt.Fprintf(out, "    %s — %s (last %s)\n", n.Path, shorten(n.Description, 80), n.AsOf.Format(time.DateOnly))
			}
			return nil
		},
	}
	brainFlag(cmd, brainDir)
	return cmd
}

// projectNames maps each project of the brain to its id and the directory names of its repos.
func projectNames(brainDir string) (map[string][]string, error) {
	folders, err := brain.Folders(brainDir)
	if err != nil {
		return nil, err
	}
	reg, _, err := repos.LoadDefault()
	if err != nil {
		return nil, err
	}
	names := map[string][]string{}
	for _, folder := range folders {
		id, ok := strings.CutPrefix(folder, "projects/")
		if !ok {
			continue
		}
		names[id] = []string{id}
		if dotted := strings.ReplaceAll(id, "-", "."); dotted != id {
			names[id] = append(names[id], dotted)
		}
		for _, dir := range reg[id] {
			if base := strings.ToLower(filepath.Base(dir)); !slices.Contains(names[id], base) {
				names[id] = append(names[id], base)
			}
		}
	}
	return names, nil
}

func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
