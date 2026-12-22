package mcp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/settings"
)

func TestGetSettingsSaysWhatEachDoesItsValueAndDefault(t *testing.T) {
	s, _ := world(t)
	cfg := s.Config.Get()
	cfg.LearnNotes = 7
	cfg.Librarian.Off = true
	s.Config = config.Fixed(cfg)

	var all struct{ Settings []settingView }
	callOK(t, s, "get_settings", `{}`, &all)
	if len(all.Settings) != len(settings.Options) {
		t.Fatalf("get_settings gave %d settings of %d", len(all.Settings), len(settings.Options))
	}
	byKey := map[string]settingView{}
	for _, v := range all.Settings {
		if v.Label == "" || v.Description == "" || v.Page == "" {
			t.Errorf("%s says nothing of itself: %+v", v.Key, v)
		}
		byKey[v.Key] = v
	}
	if v := byKey["learn_notes"]; v.Value != float64(7) || v.Default != float64(config.DefaultLearnNotes) {
		t.Errorf("learn_notes = %+v", v)
	}
	if v := byKey["librarian.on"]; v.Value != false || v.Default != true {
		t.Errorf("librarian.on = %+v", v)
	}
	if v := byKey["note_use.repeat_score"]; !v.Advanced || v.Value != float64(config.DefaultRepeatScore) {
		t.Errorf("note_use.repeat_score = %+v", v)
	}
	if v := byKey["update.max_hold"]; v.Value != "15m" || v.Default != "15m" {
		t.Errorf("update.max_hold = %+v", v)
	}

	var found struct{ Settings []settingView }
	callOK(t, s, "get_settings", `{"query":"librarian"}`, &found)
	if len(found.Settings) == 0 || slices.ContainsFunc(found.Settings, func(v settingView) bool {
		return !strings.Contains(strings.ToLower(v.Key+v.Label+v.Description), "librarian")
	}) {
		t.Errorf("get_settings librarian = %+v", found.Settings)
	}
	var page struct{ Settings []settingView }
	callOK(t, s, "get_settings", `{"page":"chat"}`, &page)
	if len(page.Settings) != 5 || page.Settings[0].Key != "chat.server_slots" {
		t.Errorf("the page chat = %+v", page.Settings)
	}
	if text, failed := call(t, s, "get_settings", `{"query":"zebra"}`); !failed || !strings.Contains(text, "no setting") {
		t.Errorf("a query nothing matches: %q", text)
	}
	if s.Writes("get_settings") {
		t.Error("get_settings counts as a change")
	}
}

func TestSetSettingChangesOneAsSettingsDoes(t *testing.T) {
	s, _ := world(t)
	path := filepath.Join(t.TempDir(), "kamar.yaml")
	live, err := config.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Config = live

	type change struct {
		Key    string
		Before any
		After  any
	}
	var got change
	callOK(t, s, "set_setting", `{"key":"prompt_notes.max","value":7}`, &got)
	if got.Before != float64(config.DefaultPromptNotes) || got.After != float64(7) {
		t.Fatalf("prompt_notes.max = %+v", got)
	}
	if p := live.Get().PromptNotes; p.Max != 7 || p.Off || p.MinScore != 0 {
		t.Errorf("the rest of prompt_notes changed: %+v", p)
	}
	callOK(t, s, "set_setting", `{"key":"pull_decisions.on","value":false}`, &got)
	if d := live.Get().PullDecisions; d.Decide() != config.DecideOff {
		t.Errorf("pull_decisions.on turned off = %+v", d)
	}
	callOK(t, s, "set_setting", `{"key":"pull_decisions.on","value":true}`, &got)
	if d := live.Get().PullDecisions; d.Decide() != config.DecideRecommended {
		t.Errorf("pull_decisions.on turned on = %+v", d)
	}
	callOK(t, s, "set_setting", `{"key":"pull_decisions.mode","value":"ask"}`, &got)
	if d := live.Get().PullDecisions; d.Decide() != config.DecideAsk || got.Before != "recommended" || got.After != "ask" {
		t.Errorf("pull_decisions.mode to ask = %+v %+v", d, got)
	}
	callOK(t, s, "set_setting", `{"key":"pull_decisions.mode","value":"off"}`, &got)
	if d := live.Get().PullDecisions; d.Decide() != config.DecideOff {
		t.Errorf("pull_decisions.mode to off = %+v", d)
	}
	callOK(t, s, "set_setting", `{"key":"pull_decisions.mode","value":"recommended"}`, &got)
	if d := live.Get().PullDecisions; d.Decide() != config.DecideRecommended {
		t.Errorf("pull_decisions.mode back to recommended = %+v", d)
	}
	callOK(t, s, "set_setting", `{"key":"learn","value":false}`, &got)
	callOK(t, s, "set_setting", `{"key":"notify.release.day","value":"fri"}`, &got)
	if got.Before != "mon" || got.After != "fri" {
		t.Errorf("notify.release.day = %+v", got)
	}
	callOK(t, s, "set_setting", `{"key":"rounds","value":4}`, &got)
	if got.Before != float64(config.DefaultRounds) || got.After != float64(4) || live.Get().ReviewRounds() != 4 {
		t.Errorf("rounds = %+v", got)
	}
	callOK(t, s, "set_setting", `{"key":"brief_wait","value":45}`, &got)
	if got.Before != float64(config.DefaultBriefWait) || got.After != float64(45) || live.Get().BriefQuiet() != 45*time.Minute {
		t.Errorf("brief_wait = %+v", got)
	}
	callOK(t, s, "set_setting", `{"key":"briefs_per_day","value":5}`, &got)
	if got.Before != float64(config.DefaultBriefsPerDay) || got.After != float64(5) || live.Get().BriefsADay() != 5 {
		t.Errorf("briefs_per_day = %+v", got)
	}
	callOK(t, s, "set_setting", `{"key":"github_token_notice","value":14}`, &got)
	if got.Before != float64(config.DefaultTokenNotice) || got.After != float64(14) || live.Get().TokenNotice() != 14*24*time.Hour {
		t.Errorf("github_token_notice = %+v", got)
	}
	callOK(t, s, "set_setting", `{"key":"update.max_hold","value":"20m"}`, &got)
	if got.Before != "15m" || got.After != "20m" {
		t.Errorf("update.max_hold = %+v", got)
	}
	yaml, _ := os.ReadFile(path)
	for _, want := range []string{"learn: false", "prompt_notes:\n  max: 7", "notify:\n  release:\n    day: fri", "update:\n  max_hold: 20m", "rounds: 4", "brief_wait: 45", "briefs_per_day: 5", "github_token_notice: 14"} {
		if !strings.Contains(string(yaml), want) {
			t.Errorf("kamar.yaml has no %q:\n%s", want, yaml)
		}
	}
	callOK(t, s, "set_setting", `{"key":"learn","value":true}`, &got)
	if yaml, _ := os.ReadFile(path); strings.Contains(string(yaml), "learn:") || got.Before != false || got.After != true {
		t.Errorf("back to its default, learn stays in kamar.yaml: %+v\n%s", got, yaml)
	}

	was := live.Get()
	for args, want := range map[string]string{
		`{"key":"prompt_notes.max","value":50}`:        "a message brings 1 to",
		`{"key":"learn","value":"yes"}`:                "learn",
		`{"key":"machine","value":"nowhere"}`:          "no computer named",
		`{"key":"chat.permission","value":"anything"}`: "no permission mode",
		`{"key":"librarian.at","value":"25:00"}`:       "write a time of day",
		`{"key":"pull_decisions.kinds","value":[]}`:    "at least one kind",
		`{"key":"update.machine_hold","value":"3d"}`:   "0 to 24h",
		`{"key":"rounds","value":0}`:                   "rounds goes from 1 to",
		`{"key":"brief_wait","value":0}`:               "brief_wait goes from 1 to",
		`{"key":"briefs_per_day","value":51}`:          "briefs_per_day goes from 1 to",
		`{"key":"github_token_notice","value":0}`:      "github_token_notice goes from 1 to",
		`{"key":"no_such","value":1}`:                  "no setting",
		`{"key":"repos","value":[]}`:                   "no setting",
		`{"key":"learn"}`:                              "new value",
	} {
		if text, failed := call(t, s, "set_setting", args); !failed || !strings.Contains(text, want) {
			t.Errorf("set_setting %s: %q, want %q", args, text, want)
		}
	}
	if now := live.Get(); now.PromptNotes != was.PromptNotes || now.Machine != was.Machine || now.Librarian != was.Librarian || now.Chat.Permission != was.Chat.Permission {
		t.Errorf("a refused change changed kamar.yaml: %+v", now)
	}
	if !s.Writes("set_setting") {
		t.Error("set_setting does not count as a change")
	}
	i := slices.IndexFunc(tools, func(t tool) bool { return t.Name == "set_setting" })
	if d := tools[i].Description; !strings.Contains(d, "show the user") || !strings.Contains(d, "once they agree") {
		t.Errorf("set_setting does not say to show the user the change first: %s", d)
	}
}

func TestSetSettingHandsKamarTheDecisionsThatWaitedWhenItTurnsToRecommended(t *testing.T) {
	s, _ := world(t)
	live, err := config.Open(filepath.Join(t.TempDir(), "kamar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	s.Config = live
	calls := 0
	s.DecideAllAlone = func(context.Context) { calls++ }

	steps := []struct {
		args  string
		calls int
	}{
		{`{"key":"pull_decisions.kinds","value":["product"]}`, 0}, // already recommended
		{`{"key":"pull_decisions.mode","value":"ask"}`, 0},
		{`{"key":"pull_decisions.kinds","value":["product","design"]}`, 0},
		{`{"key":"pull_decisions.mode","value":"recommended"}`, 1},
		{`{"key":"pull_decisions.mode","value":"recommended"}`, 1}, // it was so already
		{`{"key":"pull_decisions.on","value":false}`, 1},
		{`{"key":"pull_decisions.on","value":true}`, 2},
		{`{"key":"rounds","value":3}`, 2},
	}
	for _, step := range steps {
		var got any
		callOK(t, s, "set_setting", step.args, &got)
		if calls != step.calls {
			t.Errorf("after %s kamar decided alone %d times, want %d", step.args, calls, step.calls)
		}
	}
}

func TestTheBrainKeepsItsSettingsWhileOff(t *testing.T) {
	s, _ := world(t)
	live, err := config.Open(filepath.Join(t.TempDir(), "kamar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := live.Update(func(c *config.Config) error {
		c.Brain = config.BrainUpkeep{Off: true, MostRead: 10}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Config = live
	var got struct{ Before, After any }
	callOK(t, s, "set_setting", `{"key":"brain.index_kb","value":8}`, &got)
	callOK(t, s, "set_setting", `{"key":"brain.on","value":true}`, &got)
	if b := live.Get().Brain; b != (config.BrainUpkeep{MostRead: 10, IndexKB: 8}) {
		t.Errorf("turning the brain on lost how many notes it lists: %+v", b)
	}
	callOK(t, s, "set_setting", `{"key":"brain.most_read","value":50}`, &got)
	if got.Before != float64(10) || got.After != float64(50) || live.Get().Brain.MostRead != 0 {
		t.Errorf("back to the default: %+v, kamar.yaml has %+v", got, live.Get().Brain)
	}
}
