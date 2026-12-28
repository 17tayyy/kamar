package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/settings"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/upgrade"
	"github.com/17tayyy/kamar/internal/vault"
)

// one saves a setting as the new app does, and byTool as an agent does with set_setting.
func (k *kit) one(key, value string) (int, string) {
	return k.do("POST", "/api/settings/one", `{"key":"`+key+`","value":`+value+`}`)
}

func (k *kit) byTool(key, value string) (int, string) {
	code, body := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_setting","arguments":{"key":"`+key+`","value":`+value+`}}}`)
	if strings.Contains(body, `"isError":true`) {
		code = http.StatusBadRequest
	}
	return code, body
}

func (k *kit) window() (v windowView, body string) {
	k.t.Helper()
	code, body := k.do("GET", "/api/settings/window", "")
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the settings of the new app: %d %v %s", code, err, body)
	}
	return v, body
}

func (v sectionView) of(key string) settingNow {
	for _, s := range v.Settings {
		if s.Key == key {
			return s
		}
	}
	return settingNow{}
}

func TestASettingOfEachTypeIsSavedAloneOverWhatWasWrittenByHand(t *testing.T) {
	k := setup(t)
	k.pair()
	path := k.s.Config.Path()
	byHand := "# what I wrote\nrepos:\n  - source: /code/api\nprompt_notes:\n  max: 3 # few\n  min_score: 8.5\nstrange:\n  language: español\n"
	if err := os.WriteFile(path, []byte(byHand), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ key, value, now, yaml string }{
		{"learn", `false`, `false`, "learn: false"},
		{"prompt_notes.max", `4`, `4`, "max: 4"},
		{"strange.zone", `"Europe/Madrid"`, `"Europe/Madrid"`, "zone: Europe/Madrid"},
		{"librarian.at", `"03:15"`, `"03:15"`, `at: "03:15"`},
		{"update.machine_hold", `"45m"`, `"45m"`, "machine_hold: 45m"},
		{"pull_decisions.kinds", `["technical"]`, `["technical"]`, "- technical"},
		{"agents.task.effort", `"high"`, `"high"`, "effort: high"},
	} {
		code, body := k.one(c.key, c.value)
		var now settingNow
		json.Unmarshal([]byte(body), &now)
		if code != http.StatusOK || now.Key != c.key || mustJSON(t, now.Value) != c.now || !now.Changed {
			t.Errorf("saving %s: %d %s", c.key, code, body)
		}
		if yaml, _ := os.ReadFile(path); !strings.Contains(string(yaml), c.yaml) {
			t.Errorf("kamar.yaml has no %q:\n%s", c.yaml, yaml)
		}
	}
	// What was there by hand stays, and nothing that nobody set comes in.
	yaml, _ := os.ReadFile(path)
	for _, want := range []string{"# what I wrote", "min_score: 8.5", "language: español", "source: /code/api"} {
		if !strings.Contains(string(yaml), want) {
			t.Errorf("kamar.yaml lost %q:\n%s", want, yaml)
		}
	}
	for _, not := range []string{"best_share", "idle_weeks", "server_slots", "attach_mb", "reviewer", "mode:"} {
		if strings.Contains(string(yaml), not) {
			t.Errorf("kamar.yaml has %q, which nobody set:\n%s", not, yaml)
		}
	}
	// And so does what someone writes by hand after kamar last read the file.
	if err := os.WriteFile(path, []byte(strings.Replace(string(yaml), "min_score: 8.5", "min_score: 9.5", 1)+"rounds: 4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, body := k.one("prompt_notes.max", `2`); code != http.StatusOK {
		t.Fatalf("saving after a change by hand: %d %s", code, body)
	}
	if c := k.s.Config.Get(); c.PromptNotes.MinScore != 9.5 || c.PromptNotes.Max != 2 || c.Rounds != 4 {
		t.Errorf("the change by hand is gone: %+v, %d rounds", c.PromptNotes, c.Rounds)
	}
	// Back to how kamar comes, it leaves the file.
	code, body := k.one("learn", `true`)
	if yaml, _ := os.ReadFile(path); code != http.StatusOK || strings.Contains(body, `"changed":true`) || strings.Contains(string(yaml), "learn:") {
		t.Errorf("back to its default: %d %s\n%s", code, body, yaml)
	}
}

func TestTwoSettingsSavedAtOnceAreBothKept(t *testing.T) {
	k := setup(t)
	k.pair()
	ways := map[string]func(key, value string) (int, string){"the app": k.one, "set_setting": k.byTool}
	for first, one := range ways {
		for second, other := range ways {
			for n := 1; n <= 10; n++ {
				// Two of one block, which is saved whole, and each time to another value.
				var wg sync.WaitGroup
				var a, b string
				wg.Add(2)
				go func() { defer wg.Done(); _, a = one("prompt_notes.max", strconv.Itoa(n)) }()
				go func() { defer wg.Done(); _, b = other("prompt_notes.min_score", strconv.Itoa(n+10)) }()
				wg.Wait()
				if p := k.s.Config.Get().PromptNotes; p.Most() != n || p.Score() != float64(n+10) {
					t.Fatalf("%s and %s at once, for %d and %d, left %+v:\n%s\n%s", first, second, n, n+10, p, a, b)
				}
			}
		}
	}
	// The same one twice: the last wins.
	k.one("rounds", "3")
	k.byTool("rounds", "5")
	if n := k.s.Config.Get().ReviewRounds(); n != 5 {
		t.Errorf("the last of two left %d rounds", n)
	}
}

func TestSavingASettingHasTheSameEffectsFromTheAppAndFromAnAgent(t *testing.T) {
	k := setup(t)
	k.pair()
	var decided atomic.Int32
	k.s.Tools.DecideAllAlone = func(context.Context) { decided.Add(1) }
	b := memory.Brain{Store: k.s.Store}
	if _, err := b.Create("me", []byte("---\nname: use-uv\ndescription: Run Python with uv\nkind: preference\nscope: global\n---\nBody.\n"), "app"); err != nil {
		t.Fatal(err)
	}
	index := func() string {
		f, _ := k.s.Store.BrainFile("me/MEMORY.md")
		return string(f.Content)
	}
	kb := 2
	for way, save := range map[string]func(key, value string) (int, string){"the app": k.one, "set_setting": k.byTool} {
		events, stop := k.s.Hub.Subscribe()
		decided.Store(0)
		save("pull_decisions.mode", `"ask"`)
		if n := decided.Load(); n != 0 {
			t.Errorf("%s: asking decided alone %d times", way, n)
		}
		select {
		case e := <-events:
			if e.Type != "changed" {
				t.Errorf("%s: event = %+v", way, e)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("%s: the open apps are not told", way)
		}
		stop()
		save("pull_decisions.mode", `"recommended"`)
		save("pull_decisions.mode", `"recommended"`)
		if n := decided.Load(); n != 1 {
			t.Errorf("%s: turned to recommended, kamar decided alone %d times", way, n)
		}
		kb++
		save("brain.index_kb", strconv.Itoa(kb))
		if want := "up to " + strconv.Itoa(kb<<10) + " bytes"; !strings.Contains(index(), want) {
			t.Errorf("%s: the index is not %s:\n%s", way, want, index())
		}
	}
}

func TestARefusedSettingAnswersItsCode(t *testing.T) {
	k := setup(t)
	k.pair()
	for _, c := range []struct{ key, value, want string }{
		{"rounds", `11`, `"code":"limits","data":{"max":10,"min":1}`},
		{"learn", `"yes"`, `"code":"type","data":{"type":"yes_no"}`},
		{"rounds", `2.5`, `"code":"type","data":{"type":"number","whole":true}`},
		{"no_such", `1`, `"code":"unknown"`},
		{"machine", `"nowhere"`, `"code":"computer"`},
		{"error_trackers", `[{"name":"production","url":"https://errors.example.com","secret_name":"not a name"}]`, `"code":"tracker","data":{"field":"secret_name","number":1}`},
		{"error_trackers", `[{"name":"production","url":"https://errors.example.com","secret_name":"ERRORS"},{"name":"production","url":"https://other.example.com","secret_name":"ERRORS"}]`,
			`"code":"tracker","data":{"field":"name","number":2,"repeats":1}`},
	} {
		code, body := k.one(c.key, c.value)
		if code != http.StatusBadRequest || !strings.Contains(body, c.want) {
			t.Errorf("%s given %s: %d %s", c.key, c.value, code, body)
		}
		// The agents read the same words.
		var refused struct{ Error string }
		json.Unmarshal([]byte(body), &refused)
		if c.key == "error_trackers" {
			continue
		}
		if code, body := k.byTool(c.key, c.value); code != http.StatusBadRequest || !strings.Contains(body, strings.Trim(mustJSON(t, refused.Error), `"`)) {
			t.Errorf("set_setting %s: %s, and the app says %q", c.key, body, refused.Error)
		}
	}

	t.Setenv("HOME", t.TempDir())
	token := filepath.Join(os.Getenv("HOME"), ".config", "kamar", "github-token")
	os.MkdirAll(filepath.Dir(token), 0o700)
	os.WriteFile(token, []byte("ghp_mine\n"), 0o600)
	t.Setenv("XDG_CONFIG_HOME", "")
	if code, body := k.one("github.web", `"https://github.example.com"`); code != http.StatusBadRequest || !strings.Contains(body, `"code":"connected","data":{"address":"https://github.com"}`) {
		t.Errorf("another GitHub while connected: %d %s", code, body)
	}

	good, _ := os.ReadFile(k.s.Config.Path())
	os.WriteFile(k.s.Config.Path(), []byte("rounds: [\n"), 0o600)
	v, _ := k.window()
	if v.Problem == "" || len(v.General.Settings) == 0 {
		t.Errorf("the settings do not say kamar.yaml is wrong: %+v", v)
	}
	// Refused, it says the same of the file as the window, and the agents read what to do besides.
	if code, body := k.one("rounds", `3`); code != http.StatusBadRequest || !strings.Contains(body, `"code":"file","data":{"problem":`+mustJSON(t, v.Problem)+`}`) ||
		!strings.Contains(body, mustJSON(t, "kamar.yaml has to be fixed by hand first: "+v.Problem)) {
		t.Errorf("over a kamar.yaml that cannot be read: %d %s", code, body)
	}
	if broken, _ := os.ReadFile(k.s.Config.Path()); string(broken) != "rounds: [\n" {
		t.Errorf("kamar wrote over a kamar.yaml it cannot read:\n%s", broken)
	}
	os.WriteFile(k.s.Config.Path(), good, 0o600)
	if v, _ := k.window(); v.Problem != "" {
		t.Errorf("once fixed it still says %q", v.Problem)
	}
}

func TestEverySettingInSightHasAShortPhraseInBothLanguages(t *testing.T) {
	k := setup(t)
	k.pair()
	v, _ := k.window()
	n := 0
	for _, section := range []sectionView{v.General.sectionView, v.Agents.sectionView, v.Auto.sectionView, v.Notices.sectionView, v.Connections.sectionView, v.Accounts, v.Computers.sectionView} {
		for _, s := range section.Settings {
			if s.Folded {
				continue
			}
			n++
			for lang, says := range map[string]string{"en": s.En.Says, "es": s.Es.Says} {
				if size := utf8.RuneCountInString(says); strings.TrimSpace(says) == "" || size > settings.SaysMost || strings.HasSuffix(says, ".") {
					t.Errorf("%s says in %s %q, of %d letters: it needs a phrase of %d at most, with no full stop", s.Key, lang, says, size, settings.SaysMost)
				}
			}
			if s.En.Says == s.Es.Says {
				t.Errorf("%s says the same in English and Spanish: %q", s.Key, s.En.Says)
			}
		}
	}
	if n < 30 {
		t.Errorf("only %d settings are in sight", n)
	}
}

func TestTheWindowOfTheSettingsHasItsSectionsWhole(t *testing.T) {
	k := setup(t)
	k.pair()
	v, _ := k.window()
	for name, got := range map[string]sectionView{settings.SectionGeneral: v.General.sectionView, settings.SectionAgents: v.Agents.sectionView, settings.SectionAuto: v.Auto.sectionView} {
		var want, keys []string
		for _, o := range settings.Options {
			if o.Section == name {
				want = append(want, o.Key)
			}
		}
		for _, s := range got.Settings {
			keys = append(keys, s.Key)
			if s.Kind == "" || s.En.Label == "" || s.Es.Desc == "" || s.Changed {
				t.Errorf("%s says little of itself, or that it is not as kamar comes: %+v", s.Key, s)
			}
		}
		if !slices.Equal(keys, want) || got.FoldedChanged != 0 {
			t.Errorf("%s has %v, with %d folded changed; want %v", name, keys, got.FoldedChanged, want)
		}
	}
	if s := v.Agents.of("rounds"); s.Folded || s.Kind != settings.KindNumber || !s.Whole || s.Min != 1.0 || s.Max != float64(config.MaxRounds) || s.Value != float64(config.DefaultRounds) {
		t.Errorf("rounds = %+v", s)
	}
	if s := v.Agents.of("prompt_notes.min_score"); s.Kind != settings.KindNumber || s.Whole {
		t.Errorf("prompt_notes.min_score = %+v", s)
	}
	if s := v.Auto.of("brief_wait"); !s.Folded {
		t.Errorf("brief_wait is not folded: %+v", s)
	}
	k.one("update.machine_hold", `"45m"`)
	k.one("learn_notes", `7`)
	k.one("notify.contact", `"mailto:me@example.com"`)
	k.one("rounds", `4`)
	if v, _ = k.window(); v.General.FoldedChanged != 1 || v.Agents.FoldedChanged != 1 || v.Auto.FoldedChanged != 0 || v.FoldedChanged != 3 {
		t.Errorf("the folded ones changed: general %d, agents %d, auto %d, all %d", v.General.FoldedChanged, v.Agents.FoldedChanged, v.Auto.FoldedChanged, v.FoldedChanged)
	}

	// What the app of before reads says nothing new.
	_, body := k.do("GET", "/api/settings/options", "")
	var options []map[string]any
	json.Unmarshal([]byte(body), &options)
	for _, o := range options {
		for field := range o {
			if !slices.Contains([]string{"key", "page", "advanced", "percent", "en", "es", "default"}, field) {
				t.Fatalf("/api/settings/options has %s now: %v", field, o)
			}
		}
	}
}

func TestTheWindowOfTheSettingsHasTheVersionThePausesAndTheRestOfTheNames(t *testing.T) {
	k := setup(t)
	k.pair()
	v, body := k.window()
	if v.General.Update != nil || v.General.Windows != nil || v.Auto.Pauses != (pausesView{}) {
		t.Errorf("a kamar with no updates, no desktop app and no pauses says: %s", body)
	}
	k.s.Update = func() upgrade.Status { return upgrade.Status{Version: "v1", Waiting: "v2", Failed: []string{"v0"}} }
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.55} }
	v, body = k.window()
	if u := v.General.Update; u == nil || u.Version != "v1" || u.Waiting != "v2" || !slices.Equal(u.Failed, []string{"v0"}) {
		t.Errorf("the version: %s", body)
	}
	if v.Auto.Pauses != (pausesView{FiveHour: 90, Week: 55}) {
		t.Errorf("the pauses = %+v", v.Auto.Pauses)
	}
	// Each setting of kamar's is in its section.
	apart := []string{"notify.off", "error_trackers"}
	for _, o := range settings.Options {
		in := v.General.of(o.Key).Key != "" || v.Agents.of(o.Key).Key != "" || v.Auto.of(o.Key).Key != "" || v.Notices.of(o.Key).Key != "" ||
			v.Connections.of(o.Key).Key != "" || v.Accounts.of(o.Key).Key != "" || v.Computers.of(o.Key).Key != ""
		if slices.Contains(apart, o.Key) {
			// The types have a switch each, and the trackers are whole beside the settings.
			if in {
				t.Errorf("%s is shown twice", o.Key)
			}
			continue
		}
		if o.Section != "" && !in {
			t.Errorf("%s of %s is not in the window", o.Key, o.Section)
		}
	}
	if o := v.Computers.of("autostart.fallback"); !o.Computers || o.Es.Label == "" {
		t.Errorf("autostart.fallback = %+v", o)
	}
}

// secretField is what ui/src/data/kept.ts leaves out of the copy of an answer it keeps.
var secretField = regexp.MustCompile(`(?i)(^|_)(token|password|passphrase|private_?key|api_?key|access_?key|client_?secret|secret_?value|authorization|cookie)s?$`)

func TestTheSettingsNeverSayWhatAKeyIs(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	if err := k.s.Vault.Set("/code/api", "DEPLOY_KEY", "value-of-the-key"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "linear-token")
	os.WriteFile(file, []byte("value-of-linear\n"), 0o600)
	k.s.Keys = map[string]Key{"linear": {File: func() (string, error) { return file, nil }, Who: func(context.Context, string) (string, error) { return "Ada", nil }}}
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Repos[0].MCP = []config.MCPServer{
			{Name: "docs", Type: config.MCPHTTP, URL: "https://mcp.example.com/mcp", Headers: map[string]string{"X-Docs": "value-of-the-header"}},
			{Name: "local", Type: config.MCPStdio, Command: "docs-mcp", Env: map[string]string{"DOCS_REGION": "value-of-the-variable"}}}
		c.Notify.Webhook = config.Webhook{URL: "https://hooks.example.com", Secret: "value-of-the-webhook"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_, saved := k.one("error_trackers", `[{"name":"production","url":"https://errors.example.com","secret_name":"ERRORS_TOKEN"}]`)
	if e := k.s.Config.Get().Errors; len(e) != 1 || e[0].Token != "ERRORS_TOKEN" || !strings.Contains(saved, `"secret_name":"ERRORS_TOKEN"`) {
		t.Errorf("the error tracker: %+v %s", e, saved)
	}
	_, signed := k.one("notify.webhook.secret", `"value-of-another"`)
	v, body := k.window()
	k.s.Settle()
	_, later := k.window()
	for what, answer := range map[string]string{"the window": body, "the window, later": later, "saving an error tracker": saved, "saving the webhook's secret": signed} {
		if i := strings.Index(answer, "value-of-"); i >= 0 {
			t.Errorf("%s says %s", what, answer[i:min(len(answer), i+40)])
		}
		var tree any
		json.Unmarshal([]byte(answer), &tree)
		var walk func(any)
		walk = func(v any) {
			switch v := v.(type) {
			case map[string]any:
				for name, sub := range v {
					if secretField.MatchString(name) {
						t.Errorf("%s has a field %s, which the app does not keep", what, name)
					}
					walk(sub)
				}
			case []any:
				for _, sub := range v {
					walk(sub)
				}
			}
		}
		walk(tree)
	}
	if len(v.Projects.Projects) != 1 || len(v.Projects.Projects[0].Repos) != 1 || v.Projects.Projects[0].Repos[0].Name != "api" ||
		len(v.Projects.Projects[0].Repos[0].Keys) != 1 || v.Projects.Projects[0].Repos[0].Keys[0].Name != "DEPLOY_KEY" {
		t.Errorf("the names to search: %+v", v.Projects)
	}
}

func TestTheSettingsDoNotWaitForGitHubNorLinear(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	k := setup(t)
	k.pair()
	var silent atomic.Bool
	k.s.Keys = map[string]Key{}
	for name, who := range map[string]string{"github": "octocat", "linear": "Ada"} {
		file := filepath.Join(t.TempDir(), name)
		os.WriteFile(file, []byte("key\n"), 0o600)
		k.s.Keys[name] = Key{File: func() (string, error) { return file, nil }, Who: func(ctx context.Context, _ string) (string, error) {
			if silent.Load() {
				<-ctx.Done()
				return "", errors.New("no answer")
			}
			return who, nil
		}}
	}
	quick := func(when string) sourcesView {
		t.Helper()
		start := time.Now()
		v, _ := k.window()
		if took := time.Since(start); took > 500*time.Millisecond {
			t.Errorf("%s the settings took %s", when, took)
		}
		if v.Agents.Sources != v.Auto.Sources && mustJSON(t, v.Agents.Sources) != mustJSON(t, v.Auto.Sources) {
			t.Errorf("%s two sections say otherwise: %+v %+v", when, v.Agents.Sources, v.Auto.Sources)
		}
		return v.Agents.Sources
	}

	// Never heard from, it says so.
	if v := quick("the first time"); v.GitHub.State != sourceUnknown || v.Linear.State != sourceUnknown || v.GitHub.At != nil {
		t.Errorf("before GitHub and Linear ever answered: %+v", v)
	}
	k.s.Settle()
	heard := quick("once they answered")
	if heard.GitHub.State != "saved" || heard.GitHub.Who != "octocat" || heard.Linear.Who != "Ada" || heard.GitHub.At == nil || time.Since(*heard.GitHub.At) > time.Minute {
		t.Fatalf("once GitHub and Linear answered: %+v", heard)
	}

	// Silent later, it says what they last said and when, and asks again behind.
	silent.Store(true)
	for name, key := range k.s.Keys {
		_, stamp, _ := readKeyFile(key)
		k.s.stale("whose:" + name + ":" + stamp)
	}
	for range 3 {
		if v := quick("with GitHub and Linear silent"); mustJSON(t, v) != mustJSON(t, heard) {
			t.Errorf("with GitHub and Linear silent: %+v, not %+v", v, heard)
		}
	}
	k.stop()
	k.s.Settle()
}

// aKey is a key kept in a file, whose who says.
func aKey(t *testing.T, path string, who func() string) Key {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return Key{File: func() (string, error) { return path, nil }, Who: func(context.Context, string) (string, error) { return who(), nil }}
}

func TestTheAppsAreToldOfAKeyOnlyWhenWhatItSaysChanges(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	k := setup(t)
	k.pair()
	var who atomic.Value
	who.Store("Ada")
	key := aKey(t, filepath.Join(t.TempDir(), "linear"), func() string { return who.Load().(string) })
	k.s.Keys = map[string]Key{"linear": key}
	k.window()
	k.s.Settle()
	_, stamp, _ := readKeyFile(key)
	if err := k.s.Store.SetCached("heard:linear:"+stamp, store.Cached{Value: []byte{}, At: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	first, _ := k.window()
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	again := func() (sourceView, int) {
		k.s.stale("whose:linear:" + stamp)
		k.window()
		k.s.Settle()
		told := len(events)
		for range told {
			<-events
		}
		v, _ := k.window()
		return v.Agents.Sources.Linear, told
	}
	was := first.Agents.Sources.Linear
	if was.Who != "Ada" || was.At == nil {
		t.Fatalf("Linear once it answered: %+v", was)
	}
	if now, told := again(); told != 0 || now.Who != "Ada" || now.At == nil || !now.At.After(*was.At) {
		t.Errorf("the same key read again: %+v after %s, and the apps told %d times", now, was.At, told)
	}
	who.Store("Grace")
	if now, told := again(); told != 1 || now.Who != "Grace" {
		t.Errorf("the key of another: %+v, and the apps told %d times", now, told)
	}
}

func TestGitHubWithTokensOnlyForSomeOwnersIsNotMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	k := setup(t)
	k.pair()
	own := filepath.Join(home, ".config", "kamar", "github-token")
	var expired atomic.Value
	expired.Store("")
	k.s.Keys = map[string]Key{"github": {File: func() (string, error) { return own, nil }, Who: func(_ context.Context, key string) (string, error) {
		if strings.Contains(expired.Load().(string), key) {
			return "", errors.New(key + " has expired")
		}
		return "octocat", nil
	}}}
	sources := func() sourceView {
		v, _ := k.window()
		k.s.Settle()
		return v.Agents.Sources.GitHub
	}
	if v := sources(); v.State != "missing" {
		t.Errorf("with no token: %+v", v)
	}
	// One that others can read does not hide the one that works.
	aKey(t, own+"-acme", nil)
	if err := os.Chmod(own+"-acme", 0o644); err != nil {
		t.Fatal(err)
	}
	if v := sources(); v.State != "open" || v.Problem == "" {
		t.Errorf("with a token for an owner that others can read: %+v", v)
	}
	aKey(t, own+"-globex", nil)
	sources()
	if v := sources(); v.State != "saved" || v.Who != "octocat" || v.At == nil {
		t.Errorf("with a token for an owner: %+v", v)
	}

	// Nor does one that worked and no longer does, though it is the first.
	again := func(expire string) sourceView {
		expired.Store(expire)
		for name, key := range k.s.allKeys() {
			if _, stamp, not := readKeyFile(key); not == nil {
				k.s.stale("whose:" + name + ":" + stamp)
			}
		}
		sources()
		return sources()
	}
	for _, owner := range []string{"acme", "globex"} {
		if err := os.WriteFile(own+"-"+owner, []byte("key-of-"+owner+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(own+"-"+owner, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if v := again(""); v.State != "saved" || v.Problem != "" {
		t.Errorf("with tokens that work for two owners: %+v", v)
	}
	if v := again("key-of-acme"); v.State != "saved" || v.Problem != "" || v.At == nil {
		t.Errorf("with the first of two tokens expired: %+v", v)
	}
	if v := again("key-of-acme key-of-globex"); v.State != "saved" || !strings.Contains(v.Problem, "key-of-acme has expired") {
		t.Errorf("with both tokens expired: %+v", v)
	}
}

func TestTheAppsHearOfASettingAnotherKamarSaves(t *testing.T) {
	k := setup(t)
	go k.s.watch(k.s.ctx, 20*time.Millisecond)
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	other, err := config.Open(k.s.Config.Path())
	if err != nil {
		t.Fatal(err)
	}
	// Once it looks, so that what it hears is the setting.
	time.Sleep(100 * time.Millisecond)
	for len(events) > 0 {
		<-events
	}
	if _, _, err := settings.Set(other, "rounds", json.RawMessage(`4`), nil); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-events:
		if e.Type != "changed" || k.s.Config.Get().ReviewRounds() != 4 {
			t.Errorf("event = %+v, with %d rounds", e, k.s.Config.Get().ReviewRounds())
		}
	case <-time.After(10 * time.Second):
		t.Error("the open apps are not told")
	}
}
