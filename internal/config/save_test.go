package config

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A kamar.yaml written by hand, with comments, blank lines, its own order and flow lists.
const handWritten = `# kamar's settings. Its apps change them in Settings; what you write here by hand counts too.

# What kamar works on.
repos:
  # The API, which ships every Friday.
  - source: ~/code/api   # cloned by hand
    gates: ["test=go test ./...", "go vet ./..."]
    automerge: off
    linear:
      team: ENG

  # The web.
  - source: git@github.com:acme/web.git
    base: develop

strange:
  model: opus   # the best one
  zone: "Europe/Madrid"

# Updates.
update:
  wait: 10m
  max_hold: 20m

brain:
  off: false   # it keeps the notes
`

func TestSavingChangesOnlyTheLinesThatChange(t *testing.T) {
	t.Setenv("HOME", "/home/user")
	path := filepath.Join(t.TempDir(), "kamar.yaml")
	if err := os.WriteFile(path, []byte(handWritten), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	steps := []func(*Config){
		func(c *Config) { c.Strange.Language = "Spanish" },
		func(c *Config) { c.Strange.Zone = "America/Bogota" },
		func(c *Config) {
			c.Repos[0].AutoMerge = AutoMergeSafe
			c.Repos[0].Gates = append(c.Repos[0].Gates, "lint=make lint")
		},
		func(c *Config) { c.Update.Wait = "30m" },
	}
	for _, step := range steps {
		if err := l.Update(func(c *Config) error { step(c); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	want := strings.NewReplacer(
		"  zone: \"Europe/Madrid\"\n", "  language: Spanish\n  zone: \"America/Bogota\"\n",
		"gates: [\"test=go test ./...\", \"go vet ./...\"]", "gates: [\"test=go test ./...\", \"go vet ./...\", \"lint=make lint\"]",
		"automerge: off", "automerge: safe",
		"wait: 10m", "wait: 30m",
	).Replace(handWritten)
	data, _ := os.ReadFile(path)
	if string(data) != want {
		t.Errorf("kamar.yaml =\n%s\nwant\n%s", data, want)
	}
	c := l.Get()
	if c.Strange.Language != "Spanish" || c.Strange.Zone != "America/Bogota" || !c.Repos[0].MergesSafe() || len(c.Repos[0].Gates) != 3 || c.Update.Wait != "30m" {
		t.Errorf("after the changes: %+v", c)
	}
}

func TestSavingAddsAndTakesOutWhereTheyGo(t *testing.T) {
	t.Setenv("HOME", "/home/user")
	path := filepath.Join(t.TempDir(), "kamar.yaml")
	if err := os.WriteFile(path, []byte(handWritten), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	err = l.Update(func(c *Config) error {
		c.Repos = append(c.Repos[1:], Repo{Source: "/home/user/code/docs", Gates: []string{"make check"}})
		c.Update.MaxHold = ""
		c.Strange.Model = ""
		c.Rounds = 3
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `# kamar's settings. Its apps change them in Settings; what you write here by hand counts too.

# What kamar works on.
repos:
  # The web.
  - source: git@github.com:acme/web.git
    base: develop
  - source: ~/code/docs
    gates:
      - make check

strange:
  zone: "Europe/Madrid"

# Updates.
update:
  wait: 10m
rounds: 3

brain:
  off: false   # it keeps the notes
`
	data, _ := os.ReadFile(path)
	if string(data) != want {
		t.Errorf("kamar.yaml =\n%s\nwant\n%s", data, want)
	}
}

func TestSavingWhatTheFileSaysAlreadyLeavesItAlone(t *testing.T) {
	t.Setenv("HOME", "/home/user")
	content := "repos:\n  - source: /home/user/code/api   # a full path\nlinear:\n  label: kamar\n"
	path := write(t, content)
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Update(func(c *Config) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != content {
		t.Errorf("kamar.yaml =\n%s", data)
	}
}

func TestSavingAFileOfCommentsKeepsThem(t *testing.T) {
	path := write(t, "# Nothing yet.\n")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Update(func(c *Config) error { c.Strange.Zone = "Europe/Madrid"; return nil }); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "# Nothing yet.\nstrange:\n  zone: Europe/Madrid\n" {
		t.Errorf("kamar.yaml =\n%s", data)
	}
}

func TestSavingTakesOutAFalseThatMeantSomething(t *testing.T) {
	path := write(t, "repos:\n  - source: /code/api   # the API, ñandú\n    setup: make\n    ready: false\n    base: main\n")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	err = l.Update(func(c *Config) error {
		c.Repos[0].Ready = nil
		c.Repos[0].Base = "develop"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "repos:\n  - source: /code/api   # the API, ñandú\n    setup: make\n    base: develop\n" {
		t.Errorf("kamar.yaml =\n%s", data)
	}
	if !l.Get().Repos[0].KeepsReady() {
		t.Error("ready: false is still there")
	}
}

func TestWritingTheFileAnewKeepsItAsItWasAndSaysSo(t *testing.T) {
	content := "# My settings.\n{update: {wait: 10m}}\n"
	path := write(t, content)
	var said strings.Builder
	log.SetOutput(&said)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Update(func(c *Config) error { c.Update.Wait = "30m"; return nil }); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "wait: 30m") || strings.Contains(string(data), "My settings") {
		t.Errorf("kamar.yaml =\n%s", data)
	}
	if data, _ := os.ReadFile(path + ".bak"); string(data) != content {
		t.Errorf("kamar.yaml.bak =\n%s", data)
	}
	if !strings.Contains(said.String(), "wrote it anew") || !strings.Contains(said.String(), path+".bak") {
		t.Errorf("the log says %q", said.String())
	}
}

func TestEditingInPlaceLeavesNoCopy(t *testing.T) {
	path := write(t, "# My settings.\nupdate:\n  wait: 10m\n")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Update(func(c *Config) error { c.Update.Wait = "30m"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".bak"); err == nil {
		t.Error("kamar.yaml.bak was written for a change made in place")
	}
}

// What kamar.yaml set for the conversations of kamar's app and the review of the inbox, which are gone, is read and
// dropped: kamar starts, and the next setting saved leaves it out.
func TestTheSettingsThatWentAreReadAndNoLongerWritten(t *testing.T) {
	path := write(t, `# By hand.
rounds: 3
chat:
  server_slots: 4
  permission: plan
  idle: 2h
  attach_mb: 30
  dictation: false
  claude_config: ~/.claude-chats
inbox_review:
  batch: 4
  small_lines: 300
  max: 60
  notices: 10
notify:
  off: [chats, releases]
learn: false
`)
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Update(func(c *Config) error { c.Rounds = 4; return nil }); err != nil {
		t.Fatal(err)
	}
	want := "# By hand.\nrounds: 4\nnotify:\n  off: [releases]\nlearn: false\n"
	if data, _ := os.ReadFile(path); string(data) != want {
		t.Errorf("kamar.yaml =\n%s\nwant\n%s", data, want)
	}
}
