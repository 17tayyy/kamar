package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kamar.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadFile(t *testing.T) {
	c, err := LoadFile(write(t, `
linear:
  label: Agent
repos:
  - source: git@github.com:acme/api.git
    gates: ["test=go test ./...", "go vet ./..."]
    linear:
      team: ENG
      project: API
      started: In Progress
      review: In Review
  - source: /code/web
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Linear.Label != "Agent" || len(c.Repos) != 2 || c.Repos[0].Linear.Team != "ENG" || c.Repos[0].Linear.Review != "In Review" || len(c.Repos[0].Gates) != 2 {
		t.Errorf("config = %+v", c)
	}
	if c, err := LoadFile(filepath.Join(t.TempDir(), "none.yaml")); err != nil || c.Linear.Label != "kamar" || len(c.Repos) != 0 {
		t.Errorf("a missing file: %+v, %v", c, err)
	}
	if c, err := LoadFile(write(t, "")); err != nil || c.Linear.Label != "kamar" {
		t.Errorf("an empty file: %+v, %v", c, err)
	}
	if _, err := LoadFile(write(t, "repos:\n  - source: x\n    gate: [y]\n")); err == nil || !strings.Contains(err.Error(), "gate") {
		t.Errorf("a misspelt field: %v", err)
	}
	if _, err := LoadFile(write(t, "prompt_notes:\n  min_score: 1\n")); err == nil || !strings.Contains(err.Error(), "prompt_notes") {
		t.Errorf("notes for a message from a score any common word reaches: %v", err)
	}
	if c, err := LoadFile(write(t, "prompt_notes:\n  max: 2\n")); err != nil || c.PromptNotes.Most() != 2 || c.PromptNotes.Score() != DefaultPromptScore ||
		c.PromptNotes.Share() != 0.8 {
		t.Errorf("two notes for a message: %+v, %v", c.PromptNotes, err)
	}
	for _, share := range []string{"0.05", "1.5", "-0.2"} {
		if _, err := LoadFile(write(t, "prompt_notes:\n  best_share: "+share+"\n")); err == nil || !strings.Contains(err.Error(), "best_share") {
			t.Errorf("best_share %s: %v", share, err)
		}
	}
	if c, err := LoadFile(write(t, "prompt_notes:\n  best_share: 0.5\n")); err != nil || c.PromptNotes.Share() != 0.5 || c.PromptNotes.Score() != DefaultPromptScore {
		t.Errorf("half the best one's score: %+v, %v", c.PromptNotes, err)
	}
	for share, want := range map[float64]float64{0: 0.8, 0.01: 0.1, 3: 1, 0.6: 0.6} {
		if got := (PromptNotes{BestShare: share}).Share(); got != want {
			t.Errorf("best_share %g is taken as %g, not %g", share, got, want)
		}
	}
	if _, err := LoadFile(write(t, "repos:\n  - gates: [y]\n")); err == nil || !strings.Contains(err.Error(), "no source") {
		t.Errorf("a repo without a source: %v", err)
	}
	t.Setenv("HOME", "/home/ada")
	if c, err := LoadFile(write(t, "repos:\n  - source: ~/code/api\n")); err != nil || c.Repos[0].Source != "/home/ada/code/api" {
		t.Errorf("a source in the home folder: %+v, %v", c.Repos, err)
	}
}

func TestDigestsAndStrange(t *testing.T) {
	c, err := LoadFile(write(t, `
strange:
  model: opus
  language: Spanish
digests:
  - name: morning
    at: "09:00"
    days: [mon, tue, wed, thu, fri]
    ask: Everything since the last one.
  - name: pulse
    every: 4h
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Strange.Model != "opus" || c.Strange.Language != "Spanish" || len(c.Digests) != 2 || len(c.Digests[0].Days) != 5 || c.Digests[1].Every != "4h" {
		t.Errorf("config = %+v", c)
	}
	for yaml, want := range map[string]string{
		"digests:\n  - at: '09:00'\n":                                        "no name",
		"digests:\n  - name: a\n":                                            "either",
		"digests:\n  - name: a\n    at: '09:00'\n    every: 4h\n":            "either",
		"digests:\n  - name: a\n    at: '9am'\n":                             "09:00",
		"digests:\n  - name: a\n    at: '09:00'\n    days: [monday]\n":       "mon, tue",
		"digests:\n  - name: a\n    every: 5m\n":                             "at least 15m",
		"digests:\n  - name: a\n    every: 4h\n    days: [mon]\n":            "goes with",
		"digests:\n  - name: a\n    every: 4h\n  - name: a\n    every: 2h\n": "two digests",
	} {
		if _, err := LoadFile(write(t, yaml)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", yaml, err, want)
		}
	}
}

func TestReadSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "linear-token")
	if _, err := ReadSecret(path, "make one"); err == nil || !strings.Contains(err.Error(), "make one") {
		t.Errorf("a missing secret: %v", err)
	}
	os.WriteFile(path, []byte("lin_api_x\n"), 0o644)
	if _, err := ReadSecret(path, ""); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("a secret others can read: %v", err)
	}
	os.Chmod(path, 0o600)
	if s, err := ReadSecret(path, ""); err != nil || s != "lin_api_x" {
		t.Errorf("ReadSecret = %q, %v", s, err)
	}
}

func TestLive(t *testing.T) {
	t.Setenv("HOME", "/home/ada")
	path := filepath.Join(t.TempDir(), "kamar", "kamar.yaml")
	l, err := Open(path)
	if err != nil || len(l.Get().Repos) != 0 || l.Get().Linear.Label != "kamar" {
		t.Fatalf("a missing file: %+v, %v", l.Get(), err)
	}
	err = l.Update(func(c *Config) error {
		c.Repos = append(c.Repos, Repo{Source: "~/code/api", Gates: []string{"go test ./..."}})
		c.Strange.Model = "opus"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "source: ~/code/api") || strings.Contains(string(data), "label") || !strings.Contains(string(data), "model: opus") {
		t.Errorf("kamar.yaml =\n%s", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("kamar.yaml is %v", info.Mode().Perm())
	}
	if c := l.Get(); len(c.Repos) != 1 || c.Repos[0].Source != "/home/ada/code/api" {
		t.Errorf("after the update: %+v", c.Repos)
	}

	got := l.Get()
	got.Repos[0].Gates[0] = "changed"
	if l.Get().Repos[0].Gates[0] != "go test ./..." {
		t.Error("changing what Get gave changed the config")
	}

	os.WriteFile(path, []byte("repos:\n  - source: /code/web\n  - source: /code/api\n"), 0o600)
	if c := l.Get(); len(c.Repos) != 2 || c.Repos[0].Source != "/code/web" {
		t.Errorf("a change by hand: %+v", c.Repos)
	}
	os.WriteFile(path, []byte("repos:\n  - source: /code/web\n    gate: [x]\n"), 0o600)
	if c := l.Get(); len(c.Repos) != 2 || l.Err() == nil {
		t.Errorf("a broken file: %+v, %v", c.Repos, l.Err())
	}
	if err := l.Update(func(c *Config) error { return nil }); err == nil || !strings.Contains(err.Error(), "by hand") {
		t.Errorf("an update over a broken file: %v", err)
	}
	os.WriteFile(path, []byte("repos:\n  - source: /code/web\n"), 0o600)
	err = l.Update(func(c *Config) error {
		c.Repos = append(c.Repos, Repo{Source: "/code/web"})
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "twice") || len(l.Get().Repos) != 1 {
		t.Errorf("a repo added twice: %v, %+v", err, l.Get().Repos)
	}
	if err := l.Update(func(c *Config) error { c.Linear.Every = "5s"; return nil }); err == nil {
		t.Error("linear.every of 5s was taken")
	}

	f := Fixed(Config{Repos: []Repo{{Source: "~/x"}}})
	if f.Path() != "" || f.Get().Repos[0].Source != "/home/ada/x" || f.Get().Linear.Label != "kamar" {
		t.Errorf("Fixed: %+v", f.Get())
	}
}

func TestWriteSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar", "linear-token")
	if err := WriteSecret(path, "lin_api_x y"); err == nil {
		t.Error("a key with a space was taken")
	}
	if err := WriteSecret(path, "  lin_api_x\n"); err != nil {
		t.Fatal(err)
	}
	if s, err := ReadSecret(path, ""); err != nil || s != "lin_api_x" {
		t.Errorf("ReadSecret = %q, %v", s, err)
	}
}

func TestAutoMergeOfARepository(t *testing.T) {
	c, err := LoadFile(write(t, `
repos:
  - source: /code/api
    automerge: safe
    automerge_protected: ["db/**"]
    automerge_lines: 100
  - source: /code/web
    automerge: off
  - source: /code/docs
`))
	if err != nil {
		t.Fatal(err)
	}
	api, web, docs := c.Repos[0], c.Repos[1], c.Repos[2]
	if !api.MergesSafe() || len(api.Protected()) != 1 || api.Protected()[0] != "db/**" || api.MaxLines() != 100 {
		t.Errorf("api = %+v", api)
	}
	if web.AutoMerge != AutoMergeOff || web.MergesSafe() || docs.MergesSafe() {
		t.Errorf("web = %+v, docs = %+v", web, docs)
	}
	if docs.MaxLines() != 400 || len(docs.Protected()) != len(DefaultProtected) {
		t.Errorf("the defaults = %d lines, %v", docs.MaxLines(), docs.Protected())
	}
	if _, err := LoadFile(write(t, "repos:\n  - source: x\n    automerge: always\n")); err == nil || !strings.Contains(err.Error(), "automerge") {
		t.Errorf("automerge: always = %v", err)
	}
}

// The paths every repository protects by default are those of any repository's CI and deploy, not those of one
// repository, such as where kamar keeps its own secrets: a repository that has such paths names them itself.
func TestTheDefaultProtectedPathsFitAnyRepository(t *testing.T) {
	for _, p := range DefaultProtected {
		if strings.HasPrefix(p, "internal/") {
			t.Errorf("%s is a path of one repository, not of any", p)
		}
	}
	for _, p := range []string{".github/**", "scripts/deploy*"} {
		if !slices.Contains(DefaultProtected, p) {
			t.Errorf("the defaults do not protect %s: %v", p, DefaultProtected)
		}
	}
}

func TestAGateSaysThePathsItChecks(t *testing.T) {
	c, err := LoadFile(write(t, `
repos:
  - source: /code/api
    gates: ["back[backend/**]=make test", "lint=make lint"]
`))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Repos[0].Gates, []string{"back[backend/**]=make test", "lint=make lint"}) {
		t.Errorf("gates = %v", c.Repos[0].Gates)
	}
	if _, err := LoadFile(write(t, "repos:\n  - source: x\n    gates: [\"back[src/[a]=make\"]\n")); err == nil || !strings.Contains(err.Error(), "src/[a") {
		t.Errorf("a gate with a broken glob = %v", err)
	}
}

func TestUpdate(t *testing.T) {
	c, err := LoadFile(write(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	if repo, branch := c.Update.From(); c.Update.On || repo != "17tayyy/kamar" || branch != "main" ||
		c.Update.Interval() != 5*time.Minute || c.Update.Patience() != 30*time.Minute {
		t.Errorf("by default: %+v, %s, %s", c.Update, repo, branch)
	}
	c, err = LoadFile(write(t, "update:\n  on: true\n  repo: acme/kamar\n  branch: stable\n  every: 10m\n  wait: 0s\n"))
	if err != nil {
		t.Fatal(err)
	}
	if repo, branch := c.Update.From(); !c.Update.On || repo != "acme/kamar" || branch != "stable" ||
		c.Update.Interval() != 10*time.Minute || c.Update.Patience() != 0 {
		t.Errorf("set: %+v", c.Update)
	}
	if c, err = LoadFile(write(t, "update:\n  on: true\n  channel: releases\n")); err != nil || c.Update.Channel != UpdateReleases {
		t.Errorf("the releases: %+v, %v", c.Update, err)
	}
	for yaml, want := range map[string]string{
		"update:\n  channel: releases\n  branch: next\n": "update.branch",
		"update:\n  repo: kamar\n":                       "update.repo",
		"update:\n  channel: beta\n":                     "update.channel",
		"update:\n  every: 10s\n":                        "update.every",
		"update:\n  wait: soon\n":                        "update.wait",
		"update:\n  api: ftp://example.com\n":            "update.api",
	} {
		if _, err := LoadFile(write(t, yaml)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", yaml, err)
		}
	}
}

func TestShipsOnMerge(t *testing.T) {
	c, err := LoadFile(write(t, `
repos:
  - source: https://github.com/17tayyy/kamar.git
  - source: https://github.com/acme/api.git
  - source: https://github.com/acme/web.git
    release: {on_merge: true}
  - source: https://github.com/acme/own.git
    release: {on_merge: false}
update: {repo: acme/own}
`))
	if err != nil {
		t.Fatal(err)
	}
	kamar, api, web, own := c.Repos[0], c.Repos[1], c.Repos[2], c.Repos[3]
	if !c.ShipsOnMerge(web, "acme/web") {
		t.Error("a repository with on_merge: true does not ship on merge")
	}
	if c.ShipsOnMerge(api, "acme/api") {
		t.Error("a repository that says nothing ships on merge")
	}
	if c.ShipsOnMerge(own, "acme/own") {
		t.Error("on_merge: false does not win over being the repository kamar updates from")
	}
	if c.ShipsOnMerge(kamar, "17tayyy/kamar") {
		t.Error("kamar's own repository ships on merge though kamar updates from another")
	}
	c.Update = Update{}
	if !c.ShipsOnMerge(kamar, "17tayyy/kamar") || !c.ShipsOnMerge(kamar, "17tayyy/Kamar") {
		t.Error("the repository kamar updates itself from does not ship on merge by default")
	}
	if c.ShipsOnMerge(kamar, "") {
		t.Error("a repository with no name ships on merge")
	}
}

func TestConversationsAndTheOOMScoreHaveDefaultsForAnyone(t *testing.T) {
	var c Config
	if c.Chat.Slots() != 2 || c.Chat.Mode() != "auto" || c.Chat.Quiet() != 30*time.Minute || c.OOMScoreAdj() != 500 {
		t.Errorf("defaults: %d %s %s %d", c.Chat.Slots(), c.Chat.Mode(), c.Chat.Quiet(), c.OOMScoreAdj())
	}
	none, high := 0, 2000
	c = Config{Chat: Chat{ServerSlots: -1, Permission: "plan", Idle: "2h"}, OOMScore: &none}
	if c.Chat.Slots() != 0 || c.Chat.Mode() != "plan" || c.Chat.Quiet() != 2*time.Hour || c.OOMScoreAdj() != 0 {
		t.Errorf("set: %d %s %s %d", c.Chat.Slots(), c.Chat.Mode(), c.Chat.Quiet(), c.OOMScoreAdj())
	}
	c = Config{Chat: Chat{ServerSlots: 4, Permission: "whatever", Idle: "5s"}, OOMScore: &high}
	if c.Chat.Slots() != 4 || c.Chat.Mode() != "auto" || c.Chat.Quiet() != 30*time.Minute || c.OOMScoreAdj() != 1000 {
		t.Errorf("out of range: %d %s %s %d", c.Chat.Slots(), c.Chat.Mode(), c.Chat.Quiet(), c.OOMScoreAdj())
	}
}

func TestAttachmentsAndDictationHaveDefaultsForAnyone(t *testing.T) {
	var c Chat
	if c.AttachLimit() != 20<<20 || !c.Dictates() {
		t.Errorf("defaults: %d %v", c.AttachLimit(), c.Dictates())
	}
	off := false
	c = Chat{AttachMB: 5, Dictation: &off}
	if c.AttachLimit() != 5<<20 || c.Dictates() {
		t.Errorf("set: %d %v", c.AttachLimit(), c.Dictates())
	}
	if c = (Chat{AttachMB: 500}); c.AttachLimit() != MaxChatAttachMB<<20 {
		t.Errorf("too much: %d", c.AttachLimit())
	}
}

func TestADiffFoldsPastSixHundredLinesUnlessSaidOtherwise(t *testing.T) {
	for in, want := range map[int]int{0: 600, 200: 200, -1: 0} {
		if got := (Diff{FoldLines: in}).Folds(); got != want {
			t.Errorf("fold_lines %d folds at %d, want %d", in, got, want)
		}
	}
	c, err := LoadFile(write(t, "diff:\n  fold_lines: 250\n  generated: [\"gen/**\"]\n"))
	if err != nil || c.Diff.Folds() != 250 || !slices.Equal(c.Diff.Closed(), []string{"gen/**"}) {
		t.Errorf("kamar.yaml's diff = %+v, %v", c.Diff, err)
	}
	if !slices.Contains((Diff{}).Closed(), "**/pnpm-lock.yaml") {
		t.Errorf("by default the lockfiles are not closed: %v", (Diff{}).Closed())
	}
}

func TestAutostart(t *testing.T) {
	c, err := LoadFile(write(t, "repos:\n  - source: /code/api\n"))
	if err != nil || c.Autostart != (Autostart{}) {
		t.Fatalf("by default nothing starts on its own: %+v, %v", c.Autostart, err)
	}
	c, err = LoadFile(write(t, "autostart:\n  on: true\n  manual: true\n  linear: true\n  fallback: server\n"))
	if err != nil || c.Autostart != (Autostart{On: true, Manual: true, Linear: true, Fallback: FallbackServer}) {
		t.Fatalf("autostart = %+v, %v", c.Autostart, err)
	}
	if _, err := LoadFile(write(t, "autostart:\n  fallback: \"no/such\"\n")); err == nil || !strings.Contains(err.Error(), "autostart.fallback") {
		t.Fatalf("a fallback that is no computer: %v", err)
	}
}

func TestARepositorySaysItsMCPServers(t *testing.T) {
	c, err := LoadFile(write(t, `
repos:
  - source: /code/api
    mcp_servers:
      - name: errors
        type: http
        url: https://errors.example.com/mcp
        headers:
          Authorization: Bearer ${ERRORS_TOKEN}
          X-Org: ${ORG}-${ERRORS_TOKEN}
      - name: docs
        type: stdio
        command: docs-mcp
        args: ["--read-only"]
        env:
          DOCS_KEY: ${DOCS_KEY}
  - source: /code/web
`))
	if err != nil {
		t.Fatal(err)
	}
	api := c.Repos[0]
	if len(api.MCP) != 2 || len(c.Repos[1].MCP) != 0 {
		t.Fatalf("mcp_servers = %+v", api.MCP)
	}
	if got := api.MCP[0].Secrets(); !slices.Equal(got, []string{"ERRORS_TOKEN", "ORG"}) {
		t.Errorf("the secrets of errors = %v", got)
	}
	s, err := api.MCP[0].Resolved(map[string]string{"ERRORS_TOKEN": "tok", "ORG": "acme"})
	if err != nil || s["url"] != "https://errors.example.com/mcp" || s["headers"].(map[string]string)["X-Org"] != "acme-tok" {
		t.Errorf("errors resolved = %v, %v", s, err)
	}
	var miss *MissingSecret
	if _, err := api.MCP[1].Resolved(map[string]string{"ERRORS_TOKEN": "tok"}); !errors.As(err, &miss) || miss.Name != "DOCS_KEY" || miss.Server != "docs" {
		t.Errorf("docs without its secret = %v", err)
	}
	for bad, why := range map[string]string{
		"{name: errors, type: sse, url: 'https://x'}":                            "type",
		"{name: errors, type: http}":                                             "url",
		"{name: errors, type: stdio}":                                            "command",
		"{name: 'my errors', type: http, url: 'https://x'}":                      "name",
		"{name: errors, type: http, url: 'https://x', headers: {A: '${lower}'}}": "${lower}",
		"{name: errors, type: http, url: 'https://x', command: x}":               "not a command",
		"{name: errors, type: stdio, command: x, headers: {A: b}}":               "not a url",
		"{name: e, type: stdio, command: x}, {name: e, type: stdio, command: y}": "two MCP servers",
	} {
		if _, err := LoadFile(write(t, "repos:\n  - source: x\n    mcp_servers: ["+bad+"]\n")); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s = %v, want it to say %q", bad, err, why)
		}
	}
}

func TestWhereTheIssuesOfARepositoryComeFrom(t *testing.T) {
	c, err := LoadFile(write(t, "github:\n  label: for agents\nrepos:\n  - source: /a\n  - source: /b\n    linear: {team: ENG}\n"+
		"  - source: /c\n    issues: github\n    linear: {team: ENG}\n  - source: /d\n    issues: linear\n"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range c.Repos {
		got = append(got, r.IssuesFrom()+":"+r.LinearTeam())
	}
	if strings.Join(got, " ") != "github: linear:ENG github: linear:" || c.GitHub.Label != "for agents" || c.Linear.Label != DefaultLabel {
		t.Errorf("from %v, with the labels %q and %q", got, c.GitHub.Label, c.Linear.Label)
	}
	for _, bad := range []string{"repos:\n  - source: /a\n    issues: jira\n", "github:\n  every: 5s\n"} {
		if _, err := LoadFile(write(t, bad)); err == nil {
			t.Errorf("kamar took %q", bad)
		}
	}
}

func TestTheRepositoryKamarUpdatesFromShipsOnMergeUnlessItTakesItsReleases(t *testing.T) {
	for channel, want := range map[string]bool{"": true, UpdateMain: true, UpdateReleases: false} {
		c := Config{Update: Update{On: true, Channel: channel}}
		if got := c.ShipsOnMerge(Repo{}, DefaultUpdateRepo); got != want {
			t.Errorf("update.channel %q: ships on merge %v, want %v", channel, got, want)
		}
	}
}
