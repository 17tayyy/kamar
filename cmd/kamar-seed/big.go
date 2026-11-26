package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// seedBig adds a done task whose change is large, about 5000 lines in 40 files with a lockfile, a snapshot, a
// minified bundle, a file past the lines a diff folds at and lines too long for a phone, to try the Changes tab on.
// It ended two months ago, out of the weeks the page of trust measures.
func seedBig(s *store.Store, got *Seeded, data, source string, now time.Time) error {
	test := gates.Gate{Name: "test", Command: "sh test.sh"}
	t, err := s.Add(store.Task{Source: source, Text: "Split the greeting into modules\n\nOne module per language, with its tests.", Gates: []gates.Gate{test}, WantsPR: true})
	if err != nil {
		return err
	}
	if err := s.Start(t.ID); err != nil {
		return err
	}
	ended := now.Add(-60 * 24 * time.Hour)
	changes := bigChanges()
	r := factory.Report{ID: t.ID, Worktree: repo.Worktree{Dir: filepath.Join(data, "worktrees", t.ID), Branch: "kamar/" + t.ID, Base: "main"},
		Rounds: []factory.Round{{Number: 1, Agent: paid(agent.Result{Subtype: "success", Text: "Split greet.sh into one module per language.", Turns: 9, SessionID: "seed-big"}, 3.1),
			Gates:  []gates.Outcome{{Gate: test, OK: true, Output: "ok: 40 checks", Duration: 4 * time.Second}},
			Review: &factory.Review{Summary: "Every language has its module and its test.", Agent: paid(agent.Result{Subtype: "success", Turns: 6}, 0.52)}}},
		Commits: []string{"refactor: one module per language"},
		Log:     []repo.Made{{SHA: "b16b00b", Subject: "refactor: one module per language", Author: "Kamar Verify", Date: ended}},
		Changes: changes,
	}
	stamp(&r, ended)
	report, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := s.Finish(t.ID, store.Done, report, ""); err != nil {
		return err
	}
	at := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	if _, err := s.DB().Exec(`UPDATE tasks SET created_at = ?, first_started_at = ?, started_at = ?, finished_at = ? WHERE id = ?`,
		at(ended.Add(-time.Hour)), at(ended.Add(-50*time.Minute)), at(ended.Add(-50*time.Minute)), at(ended), t.ID); err != nil {
		return err
	}
	got.Tasks["big"] = t.ID
	return nil
}

var bigLanguages = []string{"es", "ca", "gl", "eu", "pt", "fr", "it", "de", "nl", "sv", "da", "no", "fi", "pl", "cs", "sk", "hu", "ro", "hr", "sl",
	"et", "lv", "lt", "el", "tr", "ga", "cy", "is", "mt", "sq", "mk", "bg"}

// bigChanges is the large change's files, the same at every seed.
func bigChanges() []repo.Change {
	var out []repo.Change
	add := func(path, status string, body []string, removed []string) {
		var b strings.Builder
		fmt.Fprintf(&b, "@@ -%d,%d +1,%d @@\n", min(len(removed), 1), len(removed), len(body))
		for _, l := range removed {
			b.WriteString("-" + l + "\n")
		}
		for _, l := range body {
			b.WriteString("+" + l + "\n")
		}
		out = append(out, repo.Change{Path: path, Status: status, Additions: len(body), Deletions: len(removed), Patch: b.String()})
	}

	lock := []string{"lockfileVersion: '9.0'", "", "packages:"}
	for i := 0; len(lock) < 900; i++ {
		lock = append(lock, fmt.Sprintf("  greeting-%03d@1.%d.0:", i, i%7), fmt.Sprintf("    resolution: {integrity: sha512-%x}", uint64(i)*0x9e3779b97f4a7c15),
			"    engines: {node: '>=18'}", "")
	}
	add("pnpm-lock.yaml", "added", lock, nil)

	var snap []string
	for i := 0; len(snap) < 300; i++ {
		snap = append(snap, fmt.Sprintf("exports[`greets in %s 1`] = `", bigLanguages[i%len(bigLanguages)]), fmt.Sprintf("\"hello number %d\"", i), "`;", "")
	}
	add("web/__snapshots__/greet.test.ts.snap", "added", snap, nil)

	var bundle strings.Builder
	for i := 0; bundle.Len() < 6000; i++ {
		fmt.Fprintf(&bundle, "function g%d(n){return\"hola \"+n+%d}", i, i)
	}
	add("web/dist/greet.min.js", "added", []string{bundle.String()}, nil)

	// A table of every greeting, longer than the lines a diff folds at.
	table := []string{"# Every greeting, by language and hour.", "", "greeting() {", "  case \"$1:$2\" in"}
	for i := 0; len(table) < 900; i++ {
		lang := bigLanguages[i%len(bigLanguages)]
		table = append(table, fmt.Sprintf("    %s:%02d) echo \"hello from the %s table at hour %d\" ;;", lang, i%24, lang, i%24))
	}
	table = append(table, "  esac", "}")
	add("lib/table.sh", "added", table, nil)

	for i, lang := range bigLanguages {
		var body []string
		body = append(body, "#!/bin/sh", fmt.Sprintf("# The greeting in %s, said by greet.sh --%s.", lang, lang), "")
		for j := 0; j < 18; j++ {
			body = append(body, fmt.Sprintf("greet_%s_%d() {", lang, j), fmt.Sprintf("  name=\"${1:-world}\"  # %d", j),
				fmt.Sprintf("  echo \"hello $name, number %d, in %s\"", j, lang), "}", "")
		}
		if i%4 == 0 {
			body = append(body, "# "+strings.Repeat(fmt.Sprintf("a long comment in %s that a phone cannot show in one line ", lang), 4))
		}
		path := fmt.Sprintf("lib/lang/%s.sh", lang)
		if i%3 == 0 {
			add(path, "modified", body, []string{"#!/bin/sh", fmt.Sprintf("echo hello in %s", lang)})
		} else {
			add(path, "added", body, nil)
		}
	}

	var tests []string
	for _, lang := range bigLanguages {
		tests = append(tests, fmt.Sprintf("test \"$(sh greet.sh --%s)\" = \"hello world, number 0, in %s\" || fail %s", lang, lang, lang))
	}
	add("test.sh", "modified", tests, []string{"test \"$(sh greet.sh)\" = hello || fail"})

	var readme []string
	for _, lang := range bigLanguages {
		readme = append(readme, fmt.Sprintf("- `sh greet.sh --%s` says the greeting in %s.", lang, lang))
	}
	add("README.md", "modified", readme, []string{"Run `sh greet.sh`."})

	var greet []string
	greet = append(greet, "#!/bin/sh", ". \"$(dirname \"$0\")/lib/table.sh\"")
	for _, lang := range bigLanguages {
		greet = append(greet, fmt.Sprintf(". \"$(dirname \"$0\")/lib/lang/%s.sh\"", lang))
	}
	greet = append(greet, "lang=\"${1#--}\"", "greet_\"${lang:-es}\"_0 \"$2\"")
	add(".gitattributes", "added", []string{"pnpm-lock.yaml linguist-generated", "*.snap linguist-generated", "web/dist/** linguist-generated"}, nil)
	add("greet.sh", "modified", greet, []string{"echo hola", "echo", "echo hola otra vez"})
	return out
}
