package api

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/settings"
)

// oldYAML is a kamar.yaml as kamar wrote them before the settings were regrouped, with every field there is set
// to something other than its default.
const oldYAML = `github:
  web: https://github.example.com
  api: https://github.example.com/api
linear:
  label: ship-it
  every: 5m
  plan: false
repos:
  - source: /code/api
    project: acme
    base: develop
    gates:
      - test=go test ./...
      - web[web/**]=pnpm test
    setup: make deps
    ready: false
    deps:
      - go.sum
    verify: Run it with make run and open /health.
    linear:
      team: API
      project: Backend
      started: Doing
      review: In review
    release:
      tags: v*
      branch: main
      sections:
        - Steps to deploy
      files:
        - scripts/**
      on_merge: false
      notify: false
    briefs: auto
    automerge: safe
    automerge_protected:
      - deploy/**
    automerge_lines: 120
    mcp_servers:
      - name: docs
        type: http
        url: https://mcp.example.com/mcp
        headers:
          Authorization: Bearer ${DOCS_TOKEN}
      - name: local
        type: stdio
        command: docs-mcp
        args:
          - --read-only
        env:
          DOCS_TOKEN: ${DOCS_TOKEN}
strange:
  model: sonnet
  effort: high
  language: español
  zone: Europe/Madrid
digests:
  - name: Monday review
    ask: What merged last week
    at: "08:30"
    days:
      - mon
notify:
  off:
    - chats
  contact: mailto:me@example.com
  summary: "18:00"
  release:
    day: fri
    at: "16:00"
    pulls: 4
    days: 3
  webhook:
    url: https://hooks.example.com/kamar
    secret: hook-secret
  desktop:
    on: true
    command: my-notifier
projects:
  - name: acme
    author: Someone <someone@example.com>
machine: desk
learn: false
learn_notes: 6
review_notes: false
ci_fix: false
brain:
  "off": true
  fixes_per_day: 10
  index_kb: 8
  most_read: 20
librarian:
  "off": true
  at: "03:15"
  notes_per_day: 40
  idle_weeks: 12
address: https://kamar.example.com
update:
  max_hold: 20m
  machine_hold: 2h
chat:
  server_slots: 4
  permission: plan
  idle: 45m
  attach_mb: 10
  dictation: false
oom_score_adj: 700
diff:
  fold_lines: 900
  generated:
    - '**/gen/**'
live_changes:
  "off": true
  every: 10s
  max_mb: 4
ready_every: 15m
inbox_review:
  batch: 4
  small_lines: 300
  max: 60
  notices: 10
pull_decisions:
  kinds:
    - technical
autostart:
  "on": true
  manual: true
  linear: true
  fallback: desk
error_trackers:
  - name: production
    url: https://errors.example.com
    token: ERRORS_TOKEN
    project: web
    environment: production
    query: is:unresolved level:error
    every: 10m
prompt_notes:
  max: 3
  min_score: 8.5
  best_share: 0.6
note_use:
  unused_weeks: 6
  repeat_score: 150
  half_life_weeks: 12
  search_weight: 0.3
  search_off: true
  ignored_after: 5
`

// oldValues are what each setting of oldYAML is, as get_settings and Settings give it.
var oldValues = map[string]any{
	"autostart.on": true, "autostart.manual": true, "autostart.linear": true, "autostart.github": false, "autostart.fallback": "desk",
	"ci_fix": false, "pull_decisions.on": true, "pull_decisions.kinds": []any{"technical"}, "pull_decisions.mode": "recommended",
	"machine": "desk", "ready_every": 15.0, "oom_score_adj": 700.0,
	"update.max_hold": "20m", "update.machine_hold": "2h",
	"chat.server_slots": 4.0, "chat.permission": "plan", "chat.idle": "45m", "chat.attach_mb": 10.0, "chat.dictation": false,
	"learn": false, "learn_notes": 6.0, "review_notes": false,
	"brain.on": false, "brain.index_kb": 8.0, "brain.most_read": 20.0,
	"librarian.on": false, "librarian.at": "03:15", "librarian.idle_weeks": 12.0,
	"prompt_notes.on": true, "prompt_notes.max": 3.0, "prompt_notes.min_score": 8.5, "prompt_notes.best_share": 0.6,
	"note_use.search_off": true, "note_use.search_weight": 0.3, "note_use.unused_weeks": 6.0, "note_use.repeat_score": 150.0,
	"note_use.half_life_weeks": 12.0, "note_use.ignored_after": 5.0,
	"strange.model": "sonnet", "strange.effort": "high", "strange.language": "español", "strange.zone": "Europe/Madrid",
	"github.web": "https://github.example.com", "github.api": "https://github.example.com/api",
	"linear.label": "ship-it", "linear.every": "5m", "linear.plan": false,
	"error_trackers": []any{map[string]any{"name": "production", "url": "https://errors.example.com", "token": "ERRORS_TOKEN",
		"project": "web", "environment": "production", "query": "is:unresolved level:error", "every": "10m"}},
	"notify.off": []any{"chats"}, "notify.summary": "18:00", "notify.release.day": "fri", "notify.release.at": "16:00",
	"notify.on.serious": true, "notify.on.question": true, "notify.on.secret": true, "notify.on.pull": true, "notify.on.failed": true,
	"notify.on.report": true, "notify.on.start": true, "notify.on.proposals": true, "notify.on.chats": false, "notify.on.other_guards": true,
	"notify.on.releases":   true,
	"notify.release.pulls": 4.0, "notify.release.days": 3.0, "notify.contact": "mailto:me@example.com",
	"notify.webhook.url": "https://hooks.example.com/kamar", "notify.webhook.secret": true, "notify.desktop.on": true,
	"notify.desktop.command": "my-notifier",
	"inbox_review.batch":     4.0, "inbox_review.small_lines": 300.0, "inbox_review.max": 60.0, "inbox_review.notices": 10.0,
	"fold_lines": 900.0, "generated": []any{"**/gen/**"},
	"live_changes.on": false, "live_changes.every": 10.0, "live_changes.max_mb": 4.0,
	// A kamar.yaml of before has no agents block: they run as they did, the librarian and fixing notes with strange.model.
	"agents.plan.model": "claude-opus-5-5", "agents.plan.effort": "medium", "agents.task.model": "claude-opus-5-5", "agents.task.effort": "medium",
	"agents.trial.model": "claude-opus-5-5", "agents.trial.effort": "medium", "agents.reviewer.model": "claude-opus-5-5", "agents.reviewer.effort": "medium",
	"agents.learn.model": "claude-opus-5-5", "agents.learn.effort": "medium", "agents.notes.model": "claude-opus-5-5", "agents.notes.effort": "xhigh",
	"agents.librarian.model": "sonnet", "agents.librarian.effort": "low", "agents.fix_notes.model": "sonnet", "agents.fix_notes.effort": "medium",
	"agents.briefs.model": "claude-opus-5-5", "agents.briefs.effort": "medium", "agents.strange.model": "claude-opus-5-5", "agents.strange.effort": "medium",
	// Nor has it rounds: its tasks take the 2 they took.
	"rounds": 2,
	// Nor the quiet time and the daily cap of the briefs of someone else's pull requests.
	"brief_wait": 30, "briefs_per_day": 3,
	// Nor how long before a GitHub token expires it says so.
	"github_token_notice": 7,
	// Nor a memory limit for the server's tasks: they run with none, as they did.
	"memory": "",
	// Nor how it takes issues from GitHub: as by default.
	"github.label": "kamar", "github.every": "", "github.plan": true,
	// Nor an account of the server's tasks: they run with the one kamar serve started with.
	"claude_config": "",
	// Nor an account of the server's conversations: they run with that of its tasks.
	"chat.claude_config": "",
}

func TestAKamarYAMLOfBeforeReadsAndSavesTheSame(t *testing.T) {
	k := setup(t)
	k.pair()
	device, _, err := k.s.Store.AddDevice("desk")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SetMachine(device.ID, "desk", 2); err != nil {
		t.Fatal(err)
	}
	path := k.s.Config.Path()
	if err := os.WriteFile(path, []byte(oldYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	was := k.s.Config.Get()
	if err := k.s.Config.Err(); err != nil {
		t.Fatalf("the kamar.yaml of before: %v", err)
	}

	// The new settings read it the same: every setting has the value kamar.yaml gives it.
	for _, o := range settings.Options {
		want, ok := oldValues[o.Key]
		if !ok {
			t.Errorf("the kamar.yaml of before sets nothing for %s: add it to the test", o.Key)
			continue
		}
		got, err := settings.Value(was, o.Key)
		if err != nil {
			t.Fatal(err)
		}
		if g, w := mustJSON(t, got), mustJSON(t, want); g != w {
			t.Errorf("%s reads %s, not %s", o.Key, g, w)
		}
	}
	if len(was.Repos) != 1 || len(was.Repos[0].MCP) != 2 || was.Repos[0].MCP[0].Headers["Authorization"] != "Bearer ${DOCS_TOKEN}" ||
		was.Repos[0].MCP[1].Env["DOCS_TOKEN"] != "${DOCS_TOKEN}" || len(was.Digests) != 1 || was.Address != "https://kamar.example.com" {
		t.Fatalf("the rest of kamar.yaml: %+v", was)
	}

	// kamar writes it its own way once; saving it from Settings without touching anything leaves it as it was.
	if err := k.s.Config.Update(func(*config.Config) error { return nil }); err != nil {
		t.Fatal(err)
	}
	written, _ := os.ReadFile(path)
	code, body := k.do("GET", "/api/settings", "")
	if code != http.StatusOK {
		t.Fatalf("settings: %d %s", code, body)
	}
	var view map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &view); err != nil {
		t.Fatal(err)
	}
	for _, block := range []string{"strange", "linear", "github", "notify", "machine", "learn", "learn_notes", "review_notes", "ci_fix", "brain", "chat",
		"oom_score_adj", "memory", "claude_config", "fold_lines", "generated", "live_changes", "prompt_notes", "note_use", "librarian", "ready_every", "pull_decisions",
		"inbox_review", "autostart", "error_trackers", "agents"} {
		if view[block] == nil {
			t.Fatalf("/api/settings has no %s", block)
		}
		if code, body := k.do("POST", "/api/settings", `{"`+block+`":`+string(view[block])+`}`); code != http.StatusOK {
			t.Errorf("saving %s as it is: %d %s", block, code, body)
		}
	}
	holds := map[string]any{}
	for _, key := range []string{"max_hold", "machine_hold"} {
		holds[key], _ = settings.Value(k.s.Config.Get(), "update."+key)
	}
	if code, body := k.do("POST", "/api/settings", `{"update":`+mustJSON(t, holds)+`}`); code != http.StatusOK {
		t.Errorf("saving update as it is: %d %s", code, body)
	}
	var repos []json.RawMessage
	if err := json.Unmarshal(view["repos"], &repos); err != nil || len(repos) != 1 {
		t.Fatalf("repos: %v %s", err, view["repos"])
	}
	if code, body := k.do("POST", "/api/settings/repos/update", string(repos[0])); code != http.StatusOK {
		t.Errorf("saving the repository as it is: %d %s", code, body)
	}
	if now := k.s.Config.Get(); !reflect.DeepEqual(now, was) {
		t.Errorf("saved without changes, kamar.yaml changed:\nwas %+v\nnow %+v", was, now)
	}
	if after, _ := os.ReadFile(path); string(after) != string(written) {
		t.Errorf("saved without changes, kamar.yaml reads otherwise:\n%s", diffLines(string(written), string(after)))
	}

	// And a change saved through set_setting touches that setting alone.
	if _, _, err := settings.Set(k.s.Config, "prompt_notes.max", json.RawMessage(`4`), k.s.Tools.Machine); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if d := diffLines(string(written), string(after)); d != "- max: 3\n+ max: 4\n" {
		t.Errorf("set_setting prompt_notes.max changed more than it:\n%s", d)
	}
}

// diffLines is the lines of a that b lacks, with -, and those of b that a lacks, with +.
func diffLines(a, b string) string {
	in := func(lines []string, l string) bool {
		for _, x := range lines {
			if x == l {
				return true
			}
		}
		return false
	}
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	var out string
	for _, l := range al {
		if !in(bl, l) {
			out += "- " + strings.TrimSpace(l) + "\n"
		}
	}
	for _, l := range bl {
		if !in(al, l) {
			out += "+ " + strings.TrimSpace(l) + "\n"
		}
	}
	return out
}
