package settings

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/config"
)

// noSection are the settings the new app leaves out: one does nothing any more, and the other says again what
// pull_decisions.mode does.
var noSection = []string{"strange.effort", "pull_decisions.on"}

// noLimits are the settings that say none because kamar keeps none: it checks each error tracker, and not how many there
// are, and takes any text for a label, for the command of the notices and for the model and the effort of before the agents
// had their own.
var noLimits = []string{"error_trackers", "linear.label", "github.label", "notify.desktop.command", "strange.model", "strange.effort"}

func TestEverySettingHasItsSectionItsTypeAndItsLimits(t *testing.T) {
	sections := []string{SectionGeneral, SectionNotices, SectionAgents, SectionAuto, SectionAccounts, SectionComputers, SectionConnections}
	kinds := []Kind{KindYesNo, KindNumber, KindText, KindTime, KindDuration, KindList, KindOne}
	defaults, err := Defaults()
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range Options {
		if left := slices.Contains(noSection, o.Key); left != (o.Section == "") || !left && !slices.Contains(sections, o.Section) {
			t.Errorf("%s is on the section %q", o.Key, o.Section)
		}
		if strings.HasPrefix(o.Key, "notify.") != (o.Section == SectionNotices) {
			t.Errorf("%s is on the section %q: the notices, and only they, start with notify.", o.Key, o.Section)
		}
		k := o.Takes
		if !slices.Contains(kinds, k.Kind) {
			t.Errorf("%s has no type: %q", o.Key, k.Kind)
		}
		// The type of the others says all they take, or their limits are looked at below.
		if k.Kind == KindText || k.Kind == KindList {
			if none := k.Min == nil && k.Max == nil && k.Form == "" && len(k.Options) == 0; none && !slices.Contains(noLimits, o.Key) {
				t.Errorf("%s says neither how much nor what it may be", o.Key)
			}
		}
		fits := false
		switch def := defaults[o.Key]; k.Kind {
		case KindYesNo:
			_, fits = def.(bool)
		case KindNumber:
			n, ok := def.(float64)
			least, hasLeast := k.Min.(float64)
			most, hasMost := k.Max.(float64)
			if !hasLeast || !hasMost || least >= most {
				t.Errorf("%s says no least and most: %v to %v", o.Key, k.Min, k.Max)
			}
			fits = ok && n >= least && n <= most
		case KindDuration:
			s, ok := def.(string)
			if _, err := time.ParseDuration(fmt.Sprint(k.Min)); err != nil {
				t.Errorf("%s says no least time: %v", o.Key, k.Min)
			}
			_, err := time.ParseDuration(s)
			fits = ok && (s == "" || err == nil)
		case KindTime, KindText:
			_, text := def.(string)
			fits = text || k.Form == FormSecret
		case KindOne:
			s, ok := def.(string)
			fits = ok && slices.Contains(k.Options, s)
		case KindList:
			_, fits = def.([]any)
		}
		if !fits {
			t.Errorf("%s comes as %v, which is not the %s it says it takes: %+v", o.Key, defaults[o.Key], k.Kind, k)
		}
	}
}

func open(t *testing.T) *config.Live {
	t.Helper()
	live, err := config.Open(filepath.Join(t.TempDir(), "kamar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return live
}

func noComputers(name string) (string, error) {
	if name == "" || name == "server" {
		return "", nil
	}
	return "", errors.New("no computer named " + name)
}

func TestTheLimitsASettingSaysAreThoseKamarKeeps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// What a text of each form may be, and what it may not.
	forms := map[string]struct{ in, out []any }{
		"":          {},
		FormAddress: {in: []any{"http://a.example.com", "https://a.example.com"}, out: []any{"a.example.com", "mailto:me@example.com"}},
		FormHTTPS: {in: []any{"https://a.example.com", "http://127.0.0.1:3000", "https://a.example.com/api/v3"},
			out: []any{"a.example.com", "http://a.example.com", "https://me@a.example.com", "https://a.example.com?a=b", "https://a.example.com#a"}},
		FormSite: {in: []any{"https://github.example.com", "http://127.0.0.1:3000"},
			out: []any{"github.example.com", "http://github.example.com", "https://github.example.com/acme", "https://me@github.example.com", "https://github.example.com?a=b", "https://github.example.com#a"}},
		FormContact: {in: []any{"mailto:me@example.com", "https://a.example.com"}, out: []any{"me@example.com", "http://a.example.com"}},
		FormFolder:  {in: []any{"~/.claude-work", "/srv/claude"}, out: []any{"work"}},
		FormModel:   {in: []any{"opus"}, out: []any{"two words"}},
		FormSecret:  {in: []any{"anything goes"}},
		FormSize:    {in: []any{"4G"}, out: []any{"a lot"}},
		FormZone:    {in: []any{"Europe/Madrid"}, out: []any{"Mars/Olympus"}},
	}
	// The apps never let these go past, while kamar.yaml may.
	open999 := []string{"notify.release.pulls", "notify.release.days"}
	for _, o := range Options {
		var in, out []any
		switch o.Takes.Kind {
		case KindNumber:
			least, most := o.Takes.Min.(float64), o.Takes.Max.(float64)
			in, out = []any{least, most}, []any{least - 1, most + 1}
			// It says it is whole when kamar takes no decimals, and only then.
			raw, _ := json.Marshal(least + 0.25)
			_, after, err := Set(open(t), o.Key, raw, noComputers)
			var refused *Refusal
			if errors.As(err, &refused); o.Takes.Whole && (refused == nil || refused.Code != RefusedType || refused.Data["whole"] != true) ||
				!o.Takes.Whole && (err != nil || after != least+0.25) {
				t.Errorf("%s says it takes %+v, and given %s it is %v: %v", o.Key, o.Takes, raw, after, err)
			}
		case KindDuration:
			in, out = []any{o.Takes.Min}, []any{"-1s"}
			if o.Takes.Max != nil {
				in, out = append(in, o.Takes.Max), append(out, "9999h")
			}
			if d, _ := time.ParseDuration(o.Takes.Min.(string)); d > 0 {
				out = append(out, (d - time.Millisecond).String())
			}
		case KindOne:
			for _, option := range o.Takes.Options {
				if option != "any" {
					in = append(in, option)
				}
			}
			out = []any{"nothing-like-it"}
		case KindText:
			form, ok := forms[o.Takes.Form]
			if !ok {
				t.Errorf("%s has the form %q, which nothing here tries", o.Key, o.Takes.Form)
			}
			in, out = form.in, form.out
			for _, option := range o.Takes.Options {
				in = append(in, option)
			}
			if most, ok := o.Takes.Max.(int); ok {
				in, out = append(in, strings.Repeat("x", most)), append(out, strings.Repeat("x", most+1))
			} else if slices.Contains(noLimits, o.Key) {
				in = append(in, strings.Repeat("any text ", 100)+"goes")
			}
			if o.Takes.Min != nil {
				in, out = append(in, o.Takes.Min), append(out, "1M")
			}
		default:
			continue
		}
		for _, v := range in {
			raw, _ := json.Marshal(v)
			if _, after, err := Set(open(t), o.Key, raw, noComputers); err != nil {
				t.Errorf("%s says it takes %s, and kamar refuses it: %v", o.Key, raw, err)
			} else if (o.Takes.Kind == KindNumber || o.Takes.Kind == KindText && o.Takes.Form != FormSecret) && after != v {
				t.Errorf("%s given %s is %v", o.Key, raw, after)
			}
		}
		for _, v := range out {
			raw, _ := json.Marshal(v)
			_, after, err := Set(open(t), o.Key, raw, noComputers)
			var refused *Refusal
			if err != nil {
				if !errors.As(err, &refused) || refused.Code != RefusedLimits && refused.Code != RefusedOptions && refused.Code != RefusedComputer && refused.Code != RefusedForm {
					t.Errorf("%s given %s: %v (%+v)", o.Key, raw, err, refused)
				}
				continue
			}
			// Some take 0 for how kamar comes, or keep the most there is: what is kept is within the limits all the same.
			if text, ok := after.(string); ok && o.Takes.Kind == KindText {
				if most, ok := o.Takes.Max.(int); !ok || utf8.RuneCountInString(text) > most {
					t.Errorf("%s says it takes %+v, and kamar keeps %s as %q", o.Key, o.Takes, raw, text)
				}
				continue
			}
			n, ok := after.(float64)
			if !slices.Contains(open999, o.Key) && (!ok || n < o.Takes.Min.(float64) || n > o.Takes.Max.(float64)) {
				t.Errorf("%s says it takes %v to %v, and kamar keeps %s as %v", o.Key, o.Takes.Min, o.Takes.Max, raw, after)
			}
		}
	}
}

func TestWhatKamarRefusesSaysWhyWithACode(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	tracker := `{"name":"production","url":"https://errors.example.com","token":"ERRORS_TOKEN"}`
	long, _ := json.Marshal(slices.Repeat([]string{"**/gen/**"}, maxGenerated+1))
	for _, c := range []struct{ key, value, code, data string }{
		{"no_such", `1`, RefusedUnknown, `null`},
		{"learn", ``, RefusedMissing, `null`},
		{"learn", `null`, RefusedMissing, `null`},
		{"learn", `"yes"`, RefusedType, `{"type":"yes_no"}`},
		{"rounds", `"three"`, RefusedType, `{"type":"number","whole":true}`},
		{"rounds", `2.5`, RefusedType, `{"type":"number","whole":true}`},
		{"prompt_notes.min_score", `"high"`, RefusedType, `{"type":"number"}`},
		{"librarian.at", `"25:00"`, RefusedType, `{"type":"time"}`},
		{"notify.summary", `"noon"`, RefusedType, `{"options":["off"],"type":"time"}`},
		{"notify.summary", `9`, RefusedType, `{"options":["off"],"type":"time"}`},
		{"update.machine_hold", `"a while"`, RefusedType, `{"type":"duration"}`},
		{"rounds", `11`, RefusedLimits, `{"max":10,"min":1}`},
		{"prompt_notes.best_share", `0.05`, RefusedLimits, `{"max":1,"min":0.1}`},
		{"update.max_hold", `"25h"`, RefusedLimits, `{"max":"24h","min":"0s"}`},
		{"linear.every", `"5s"`, RefusedLimits, `{"min":"30s"}`},
		{"memory", `"100M"`, RefusedLimits, `{"min":"512M"}`},
		{"agents.task.model", `"` + strings.Repeat("x", config.MaxModel+1) + `"`, RefusedLimits, `{"max":80}`},
		{"generated", string(long), RefusedLimits, `{"max":200}`},
		{"pull_decisions.mode", `"maybe"`, RefusedOptions, `{"options":["recommended","ask","off"]}`},
		{"agents.task.effort", `"huge"`, RefusedOptions, `{"options":["low","medium","high","xhigh","max"]}`},
		{"pull_decisions.kinds", `["product","legal"]`, RefusedOptions, `{"options":["product","design","technical"],"value":"legal"}`},
		{"pull_decisions.kinds", `[]`, RefusedEmpty, `null`},
		{"notify.off", `["tasks","mail"]`, RefusedOptions, `{"options":["tasks","proposals","releases","guards"],"value":"mail"}`},
		{"notify.on.pull", `"yes"`, RefusedType, `{"type":"yes_no"}`},
		{"notify.on.mail", `false`, RefusedUnknown, `null`},
		{"strange.zone", `"Mars/Olympus"`, RefusedForm, `{"form":"zone"}`},
		{"github.web", `"github"`, RefusedForm, `{"form":"site"}`},
		{"github.web", `"https://github.example.com/acme"`, RefusedForm, `{"form":"site"}`},
		{"github.api", `"github"`, RefusedForm, `{"form":"https"}`},
		{"notify.webhook.url", `"hooks"`, RefusedForm, `{"form":"address"}`},
		{"notify.contact", `"me"`, RefusedForm, `{"form":"contact"}`},
		{"claude_config", `"work"`, RefusedForm, `{"form":"folder"}`},
		{"memory", `"a lot"`, RefusedForm, `{"form":"size"}`},
		{"agents.task.model", `"two words"`, RefusedForm, `{"form":"model"}`},
		{"machine", `"nowhere"`, RefusedComputer, `null`},
		{"autostart.fallback", `"nowhere"`, RefusedComputer, `null`},
		{"error_trackers", `[` + tracker + `,{"name":"other","url":"errors.example.com","token":"OTHER"}]`, RefusedTracker, `{"field":"url","number":2}`},
		{"error_trackers", `[` + tracker + `,` + tracker + `]`, RefusedTracker, `{"field":"name","number":2,"repeats":1}`},
	} {
		live := open(t)
		was := live.Get()
		_, _, err := Set(live, c.key, json.RawMessage(c.value), noComputers)
		var refused *Refusal
		if !errors.As(err, &refused) {
			t.Errorf("%s given %s: %v is no refusal", c.key, c.value, err)
			continue
		}
		if data, _ := json.Marshal(refused.Data); refused.Code != c.code || string(data) != c.data || refused.Error() == "" {
			t.Errorf("%s given %.60s is refused with %s %s, not %s %s: %v", c.key, c.value, refused.Code, data, c.code, c.data, err)
		}
		if before, _ := Every(was); fmt.Sprint(before) != fmt.Sprint(mustEvery(t, live)) {
			t.Errorf("%s refused changed the settings", c.key)
		}
	}
	// What no setting's type tells of has only its words.
	var refused *Refusal
	if err := refusal(Option{Takes: yesNo()}, json.RawMessage(`true`), errors.New("not now")); !errors.As(err, &refused) || refused.Code != RefusedOther || refused.Data != nil || err.Error() != "not now" {
		t.Errorf("what kamar only has words for: %+v", refused)
	}
}

func TestASettingIsNotRefusedForAnotherThatWasWrongAlready(t *testing.T) {
	const byHand = "autostart:\n  fallback: attic\nstrange:\n  zone: Mars/Olympus\n"
	for _, c := range []struct{ key, value, line string }{
		{"autostart.on", `true`, "  on: true\n"},
		{"autostart.manual", `true`, "  manual: true\n"},
		{"autostart.linear", `true`, "  linear: true\n"},
		{"autostart.github", `true`, "  github: true\n"},
		{"strange.language", `"español"`, "  language: español\n"},
	} {
		live, path := over(t, byHand)
		_, after, err := Set(live, c.key, json.RawMessage(c.value), noComputers)
		if got, _ := json.Marshal(after); err != nil || string(got) != c.value {
			t.Errorf("%s to %s is %s: %v", c.key, c.value, got, err)
		}
		yaml, _ := os.ReadFile(path)
		if without := strings.Replace(string(yaml), c.line, "", 1); !strings.Contains(string(yaml), c.line) || without != byHand {
			t.Errorf("%s to %s leaves\n%s", c.key, c.value, yaml)
		}
	}
	for _, c := range []struct{ key, value, code string }{
		{"autostart.fallback", `"cellar"`, RefusedComputer},
		{"strange.zone", `"Venus"`, RefusedForm},
	} {
		live, path := over(t, byHand)
		_, _, err := Set(live, c.key, json.RawMessage(c.value), noComputers)
		var refused *Refusal
		if yaml, _ := os.ReadFile(path); !errors.As(err, &refused) || refused.Code != c.code || string(yaml) != byHand {
			t.Errorf("%s to %s: %+v\n%s", c.key, c.value, refused, yaml)
		}
	}
}

func TestASettingSavedWritesNothingElse(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	defaults, err := Defaults()
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{"memory": "4G", "claude_config": "~/.claude-work", "github.web": "https://github.example.com",
		"github.api": "https://github.example.com/api/v3", "notify.webhook.url": "https://hooks.example.com", "notify.contact": "mailto:me@example.com",
		"strange.zone": "Europe/Madrid"}
	// Turning off a summary that had its time has always written it.
	saidFirst := map[string]string{"notify.summary": "notify:\n  summary: \"off\"\n"}
	for _, o := range Options {
		other := "learn: false\n"
		if o.Takes.Form == FormSecret {
			// A webhook with no address keeps no secret.
			other += "notify:\n  webhook:\n    url: https://hooks.example.com\n"
		}
		var v any
		switch o.Takes.Kind {
		case KindYesNo:
			v = defaults[o.Key] != true
		case KindNumber:
			if v = o.Takes.Max; v == defaults[o.Key] {
				v = o.Takes.Min
			}
		case KindText:
			if v = "other"; texts[o.Key] != "" {
				v = texts[o.Key]
			}
		case KindTime:
			v = "05:45"
		case KindDuration:
			v = "7m"
		case KindOne:
			for _, option := range o.Takes.Options {
				if option != defaults[o.Key] && option != "any" {
					v = option
				}
			}
		case KindList:
			if v = []string{"other"}; o.Takes.Form == FormTrackers {
				v = []config.ErrorTracker{{Name: "production", URL: "https://errors.example.com", Token: "ERRORS_TOKEN"}}
			} else if len(o.Takes.Options) > 0 {
				v = o.Takes.Options[2:3]
			}
		}
		if v == nil || o.Key == "learn" || o.Key == "machine" {
			continue
		}
		path := filepath.Join(t.TempDir(), "kamar.yaml")
		if err := os.WriteFile(path, []byte(other), 0o600); err != nil {
			t.Fatal(err)
		}
		live, err := config.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		to, _ := json.Marshal(v)
		if _, _, err := Set(live, o.Key, to, noComputers); err != nil {
			t.Errorf("%s to %s: %v", o.Key, to, err)
			continue
		}
		changed, _ := os.ReadFile(path)
		if string(changed) == other {
			t.Errorf("%s to %s wrote nothing", o.Key, to)
		}
		back, _ := json.Marshal(defaults[o.Key])
		if o.Takes.Form == FormSecret {
			back = []byte(`""`)
		}
		// Back to how kamar comes, it leaves the file, and whatever it wrote besides itself is still there.
		if _, _, err := Set(live, o.Key, back, noComputers); err != nil {
			t.Errorf("%s back to %s: %v", o.Key, back, err)
			continue
		}
		if yaml, _ := os.ReadFile(path); string(yaml) != saidFirst[o.Key]+other {
			t.Errorf("%s to %s and back leaves in kamar.yaml:\n%s\nit had, once changed:\n%s", o.Key, to, yaml, changed)
		}
	}
}

func TestWhatIsWrittenByHandStaysThoughItIsHowKamarComes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.yaml")
	byHand := "prompt_notes:\n  max: 5 # as it comes, on purpose\n  min_score: 8\nupdate:\n  max_hold: 6h # so it stays\n  machine_hold: 30m\n"
	if err := os.WriteFile(path, []byte(byHand), 0o600); err != nil {
		t.Fatal(err)
	}
	live, err := config.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"prompt_notes.min_score": `9`, "update.machine_hold": `"45m"`} {
		if _, _, err := Set(live, key, json.RawMessage(value), noComputers); err != nil {
			t.Fatal(err)
		}
	}
	want := strings.NewReplacer("min_score: 8", "min_score: 9", "machine_hold: 30m", "machine_hold: 45m").Replace(byHand)
	if yaml, _ := os.ReadFile(path); string(yaml) != want {
		t.Errorf("kamar.yaml is\n%s\nnot\n%s", yaml, want)
	}
}

func over(t *testing.T, yaml string) (live *config.Live, path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "kamar.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	live, err := config.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return live, path
}

func TestTheModeOfTheDecisionsIsTheOneAskedForHoweverItWasWritten(t *testing.T) {
	for _, c := range []struct{ byHand, key, value, mode, yaml string }{
		{"  mode: off\n", "pull_decisions.mode", `"recommended"`, config.DecideRecommended, ""},
		{"  mode: off\n", "pull_decisions.on", `true`, config.DecideRecommended, ""},
		{"  mode: off\n", "pull_decisions.mode", `"ask"`, config.DecideAsk, "  mode: ask\n"},
		{"  off: true\n  mode: ask\n", "pull_decisions.mode", `"recommended"`, config.DecideRecommended, ""},
		{"  off: true\n  mode: ask\n", "pull_decisions.mode", `"ask"`, config.DecideAsk, "  mode: ask\n"},
		{"  off: true\n  mode: ask\n", "pull_decisions.mode", `"off"`, config.DecideOff, "  off: true\n  mode: ask\n"},
		{"  mode: recommended # on purpose\n", "pull_decisions.kinds", `["technical"]`, config.DecideRecommended, "  mode: recommended # on purpose\n  kinds:\n    - technical\n"},
		{"  mode: off\n  kinds: [product, design] # as it comes\n", "pull_decisions.mode", `"recommended"`, config.DecideRecommended, "  kinds: [product, design] # as it comes\n"},
	} {
		live, path := over(t, "learn: false\npull_decisions:\n"+c.byHand)
		_, after, err := Set(live, c.key, json.RawMessage(c.value), noComputers)
		if got, _ := json.Marshal(after); err != nil || string(got) != c.value || live.Get().PullDecisions.Decide() != c.mode {
			t.Errorf("over\n%s%s to %s answers %s (%v) and leaves %s", c.byHand, c.key, c.value, got, err, live.Get().PullDecisions.Decide())
		}
		want := "learn: false\n"
		if c.yaml != "" {
			want += "pull_decisions:\n" + c.yaml
		}
		if yaml, _ := os.ReadFile(path); string(yaml) != want {
			t.Errorf("over\n%s%s to %s leaves\n%s\nnot\n%s", c.byHand, c.key, c.value, yaml, want)
		}
	}
}

func TestATypeOfNoticeIsSwitchedAloneOverItsKind(t *testing.T) {
	for _, c := range []struct{ byHand, key, value, yaml string }{
		{"", "notify.on.pull", `false`, "[pull]"},
		{"[tasks] # all of them", "notify.on.pull", `true`, "[question, secret, failed, report, start]"},
		{"[serious]", "notify.on.other_guards", `false`, "[guards]"},
		{"[pull] # on purpose", "notify.on.pull", `false`, "[pull] # on purpose"},
		{"[pull, digests]", "notify.off", `["guards"]`, "[pull, guards, digests]"},
		{"[tasks, pull]", "notify.off", `[]`, ""},
		{"[pull] # on purpose", "notify.contact", `"mailto:me@example.com"`, "[pull] # on purpose"},
	} {
		yaml := "learn: false\n"
		if c.byHand != "" {
			yaml += "notify:\n  off: " + c.byHand + "\n"
		}
		live, path := over(t, yaml)
		if _, _, err := Set(live, c.key, json.RawMessage(c.value), noComputers); err != nil {
			t.Errorf("%s to %s over %q: %v", c.key, c.value, c.byHand, err)
			continue
		}
		again, want := over(t, "notify:\n  off: "+cmp.Or(c.yaml, "[]")+"\n")
		got, _ := os.ReadFile(path)
		if !slices.Equal(live.Get().Notify.Off, again.Get().Notify.Off) || strings.Contains(c.yaml, "#") && !strings.Contains(string(got), c.yaml) {
			t.Errorf("%s to %s over %q leaves in kamar.yaml:\n%s\nnot %s, as in %s", c.key, c.value, c.byHand, got, c.yaml, want)
		}
	}

	// Two types at once, as each writes the same line.
	live, path := over(t, "learn: false\n")
	other, err := config.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for key, l := range map[string]*config.Live{"notify.on.pull": live, "notify.on.failed": other, "notify.on.serious": live} {
		wg.Go(func() {
			if _, _, err := Set(l, key, json.RawMessage(`false`), noComputers); err != nil {
				t.Errorf("%s: %v", key, err)
			}
		})
	}
	wg.Wait()
	if off := live.Get().Notify.Off; !slices.Equal(off, []string{"pull", "failed", "serious"}) {
		t.Errorf("three types turned off at once leave off %v", off)
	}

	// The whole block, as today's page sends it, is refused with a type there is not, and nothing is written.
	var in Change
	if err := json.Unmarshal([]byte(`{"notify":{"on":{"mail":false}}}`), &in); err != nil {
		t.Fatal(err)
	}
	was, _ := os.ReadFile(path)
	if err := Save(live, in, noComputers); err == nil || !strings.Contains(err.Error(), `"mail" is not a type of notice`) {
		t.Errorf("a type there is not: %v", err)
	}
	if yaml, _ := os.ReadFile(path); string(yaml) != string(was) {
		t.Errorf("refused, kamar.yaml is\n%s", yaml)
	}
}

func TestASettingSavedAloneIsAsWithItsWholeBlock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	defaults, err := Defaults()
	if err != nil {
		t.Fatal(err)
	}
	for name, byHand := range map[string]string{
		"nothing": "",
		"what comes, written": "rounds: 3\nlearn: true\nci_fix: true\npull_decisions: {mode: recommended, kinds: [design, product]}\nchat: {permission: auto, idle: 30m, dictation: true}\n" +
			"librarian: {at: \"04:00\"}\nlinear: {plan: true}\ngithub: {web: \"https://github.com\", api: \"https://api.github.com\", plan: true}\n" +
			"agents: {task: {model: claude-opus-5-5, effort: medium}}\nerror_trackers: [{name: a, kind: sentry, url: \"https://a.example.com\", token: A}]\n",
		"past what it says": "chat: {server_slots: 99, attach_mb: 9999, permission: none, idle: 1s}\nbrain: {index_kb: 9999, most_read: 9999}\nlibrarian: {idle_weeks: 9999, at: \"4\"}\n" +
			"live_changes: {every: 1s, max_mb: 9999}\ninbox_review: {batch: 9999, small_lines: 99999, max: 9999, notices: 9999}\nnote_use: {unused_weeks: 9999, repeat_score: 1, half_life_weeks: 9999, search_weight: 9, ignored_after: 9999}\n" +
			"learn_notes: 9999\noom_score_adj: 5000\ndiff: {fold_lines: 9999999}\npull_decisions: {mode: other, kinds: [other]}\n",
		"off twice":       "pull_decisions: {off: true, mode: off}\nbrain: {off: true}\nlibrarian: {off: true}\nprompt_notes: {off: true}\nlive_changes: {off: true}\nnote_use: {search_off: true}\nnotify: {summary: \"off\", webhook: {secret: x}}\n",
		"off another way": "pull_decisions: {mode: off}\nstrange: {model: opus}\nagents: {librarian: {model: opus}, fix_notes: {model: claude-opus-5-5}}\ngithub: {web: \"https://a.example.com\", api: \"https://a.example.com/api/v3\"}\n",
		"off and asking":  "pull_decisions: {off: true, mode: ask}\ngithub: {api: \"https://a.example.com/api/v3\"}\n",
	} {
		live, _ := over(t, byHand)
		was := live.Get()
		for _, o := range Options {
			values := []any{defaults[o.Key]}
			switch o.Takes.Kind {
			case KindYesNo:
				values = []any{true, false}
			case KindNumber, KindDuration:
				if values = append(values, o.Takes.Min); o.Takes.Max != nil {
					values = append(values, o.Takes.Max)
				}
			case KindOne, KindList:
				for _, option := range o.Takes.Options {
					if o.Takes.Kind == KindList {
						values = append(values, []string{option})
					} else if option != "any" {
						values = append(values, option)
					}
				}
			}
			for _, v := range values {
				value, _ := json.Marshal(v)
				alone, whole := config.Fixed(was), config.Fixed(was)
				_, after, err := Set(alone, o.Key, value, noComputers)
				in, notWhole := changeOf(whole.Get(), o.Key, value)
				if notWhole == nil {
					notWhole = Save(whole, in, noComputers)
				}
				if (err == nil) != (notWhole == nil) {
					t.Errorf("over %s, %s to %s: %v, and with its block: %v", name, o.Key, value, err, notWhole)
				} else if want := mustEvery(t, whole)[o.Key]; err == nil && fmt.Sprint(after) != fmt.Sprint(want) {
					t.Errorf("over %s, %s to %s is %v, and with its block %v", name, o.Key, value, after, want)
				}
			}
		}
	}
}

func TestTwoKamarsOnAComputerSavingAtOnceKeepBoth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kamar.yaml")
	// kamar serve and a kamar mcp each have the file open.
	var kamars [2]*config.Live
	for i := range kamars {
		live, err := config.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		kamars[i] = live
	}
	for n := 1; n <= 50; n++ {
		n := n%9 + 1
		var wg sync.WaitGroup
		for i, key := range []string{"prompt_notes.max", "rounds"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, _, err := Set(kamars[i], key, json.RawMessage(strconv.Itoa(n)), noComputers); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		for i, live := range kamars {
			if c := live.Get(); c.PromptNotes.Most() != n || c.ReviewRounds() != n {
				t.Fatalf("both saving %d, the kamar %d has %d and %d", n, i, c.PromptNotes.Most(), c.ReviewRounds())
			}
		}
	}
}

func mustEvery(t *testing.T, live *config.Live) map[string]any {
	t.Helper()
	v, err := Every(live.Get())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// What the app calls work a setting does too, and a task is only a scheduled one.
func TestSettingsSayWorkAndNotTask(t *testing.T) {
	scheduled := regexp.MustCompile(`(?i)scheduled tasks?|tareas? programadas?`)
	task := regexp.MustCompile(`(?i)\b(tasks?|tareas?)\b`)
	for _, o := range Options {
		for _, x := range []Text{o.En, o.Es} {
			says := strings.Join([]string{x.Label, x.Says, x.Desc, x.Unit, x.Default}, " ")
			if in := task.FindString(scheduled.ReplaceAllString(says, "")); in != "" {
				t.Errorf("%s says %q: %s", o.Key, in, says)
			}
		}
	}
}

// What a setting says in Spanish names its choices as the app shows them. Only in brackets is one as kamar.yaml writes it.
func TestSpanishNamesNoChoiceInEnglish(t *testing.T) {
	written := regexp.MustCompile(`(?i)\b(low|max|off|gates?|setups?)\b`)
	brackets := regexp.MustCompile(`\([a-z_]+\)`)
	for _, o := range Options {
		if o.Section == "" {
			continue
		}
		if in := written.FindString(brackets.ReplaceAllString(o.Es.Label+" "+o.Es.Says+" "+o.Es.Desc, "")); in != "" {
			t.Errorf("%s says %q in Spanish", o.Key, in)
		}
	}
}

// The app shows only the first sentence of a folded setting: it says there whose settings the work loads, as they are not
// the user's own when it runs with another account.
func TestTheUsersSettingsInTheWorkSayInSightWhichFolderTheyComeFrom(t *testing.T) {
	for _, o := range Options {
		if o.Key != "agents.harness.user_settings" {
			continue
		}
		for text, says := range map[string]string{o.En.Desc: "the folder of the account the work runs with", o.Es.Desc: "la carpeta de la cuenta con la que corren los trabajos"} {
			if first, _, _ := strings.Cut(text, ". "); !strings.Contains(first, says) {
				t.Errorf("its first sentence, %q, does not say %q", first, says)
			}
		}
		return
	}
	t.Error("there is no such setting")
}
