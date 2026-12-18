package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/settings"
	"github.com/17tayyy/kamar/internal/upgrade"
)

// notOptions are the parts of /api/settings that are no setting of kamar's own: what kamar says of itself, the
// repositories and projects, which have their own pages, and the choices the apps offer.
var notOptions = []string{"notify.webhook.signed", "file", "problem", "projects", "repos", "keys", "automerge", "deps", "tracker_kinds", "chat.modes",
	"notify.kinds", "notify.default_contact", "notify.ready", "pull_decisions.all", "pull_decisions.modes", "update"}

// leaves are the paths of the values of a JSON object, as prompt_notes.max; a list is one value.
func leaves(prefix string, v any, out *[]string) {
	m, ok := v.(map[string]any)
	if !ok {
		*out = append(*out, prefix)
		return
	}
	for k, sub := range m {
		path := k
		if prefix != "" {
			path = prefix + "." + k
		}
		leaves(path, sub, out)
	}
}

func TestEverySettingSaysWhatItDoesInBothLanguages(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Update = func() upgrade.Status { return upgrade.Status{Version: "v1", MaxHold: "15m", MachineHold: "1h"} }
	code, body := k.do("GET", "/api/settings", "")
	if code != http.StatusOK {
		t.Fatalf("settings: %d %s", code, body)
	}
	var tree map[string]any
	if err := json.Unmarshal([]byte(body), &tree); err != nil {
		t.Fatal(err)
	}
	var all []string
	leaves("", tree, &all)
	sort.Strings(all)
	var shown []string
	for _, key := range all {
		if key == "update.max_hold" || key == "update.machine_hold" || !slices.ContainsFunc(notOptions, func(p string) bool { return key == p || strings.HasPrefix(key, p+".") }) {
			shown = append(shown, key)
		}
	}
	if len(shown) < 50 {
		t.Fatalf("only %d settings in /api/settings: %v", len(shown), shown)
	}
	for _, key := range shown {
		o, ok := settings.Find(key)
		if !ok {
			t.Errorf("%s is in /api/settings and says nothing of what it does: add it to settings.Options", key)
			continue
		}
		for lang, text := range map[string]settings.Text{"en": o.En, "es": o.Es} {
			if strings.TrimSpace(text.Label) == "" || strings.TrimSpace(text.Desc) == "" {
				t.Errorf("%s has no name or description in %s", key, lang)
			}
		}
		if o.En.Desc == o.Es.Desc {
			t.Errorf("%s says the same in English and Spanish: %q", key, o.En.Desc)
		}
		if o.Page == "" {
			t.Errorf("%s is on no page", key)
		}
	}
	for _, o := range settings.Options {
		if !slices.Contains(shown, o.Key) {
			t.Errorf("settings.Options has %s, which /api/settings does not show", o.Key)
		}
	}

	code, body = k.do("GET", "/api/settings/options", "")
	var options []struct {
		Key     string
		Default any
		Es      settings.Text
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &options) != nil || len(options) != len(settings.Options) {
		t.Fatalf("the options: %d %s", code, body)
	}
	for _, o := range options {
		want, _ := settings.Value(config.Fixed(config.Config{}).Get(), o.Key)
		if got, _ := json.Marshal(o.Default); string(got) != mustJSON(t, want) {
			t.Errorf("%s defaults to %s, not %s", o.Key, got, mustJSON(t, want))
		}
	}
	if o := options[slices.IndexFunc(options, func(o struct {
		Key     string
		Default any
		Es      settings.Text
	}) bool {
		return o.Key == "ready_every"
	})]; o.Default != float64(config.DefaultReadyEvery.Minutes()) || o.Es.Label == "" {
		t.Errorf("ready_every: %+v", o)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
