package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	guards "github.com/17tayyy/kamar/internal/guard"
	"github.com/17tayyy/kamar/internal/settings"
	"github.com/17tayyy/kamar/internal/store"
)

func (k *kit) me() store.Device {
	k.t.Helper()
	ds, err := k.s.Store.Devices()
	if err != nil || len(ds) == 0 {
		k.t.Fatalf("no device: %v", err)
	}
	return ds[0]
}

func TestTheNoticesOfTheWindowHaveASwitchForEachTypeAndWhatTheDeviceNeeds(t *testing.T) {
	k := setup(t)
	k.pair()
	v, _ := k.window()
	var shown, folded []string
	for _, s := range v.Notices.Settings {
		if s.Folded {
			folded = append(folded, s.Key)
		} else {
			shown = append(shown, s.Key)
		}
	}
	if want := []string{"notify.on.serious", "notify.on.question", "notify.on.secret", "notify.on.pull", "notify.on.failed", "notify.on.report", "notify.summary"}; !slices.Equal(shown, want) {
		t.Errorf("in sight are %v, want %v", shown, want)
	}
	if len(folded) != 14 || slices.Contains(folded, "notify.off") {
		t.Errorf("folded are %v", folded)
	}
	if v.Notices.Push.Ready || v.Notices.Push.Key != "" || v.Notices.Push.Subscriptions == nil {
		t.Errorf("a kamar that cannot push says %+v", v.Notices.Push)
	}

	// Of a kind of before that is off, each type is off, and turning one on turns on only that one.
	if err := k.s.Config.Update(func(c *config.Config) error { c.Notify.Off = []string{"tasks"}; return nil }); err != nil {
		t.Fatal(err)
	}
	if code, body := k.one("notify.on.secret", `true`); code != http.StatusOK {
		t.Fatalf("turning one type on: %d %s", code, body)
	}
	v, _ = k.window()
	for key, on := range map[string]bool{"notify.on.secret": true, "notify.on.question": false, "notify.on.pull": false, "notify.on.failed": false, "notify.on.report": false, "notify.on.serious": true} {
		if v.Notices.of(key).Value != on {
			t.Errorf("%s is %v", key, v.Notices.of(key).Value)
		}
	}
}

func TestTheWindowSaysTheServerOfTheWebhookAndNoKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	k := setup(t)
	k.pair()
	own := filepath.Join(home, ".config", "kamar", "github-token")
	linear := filepath.Join(home, ".config", "kamar", "linear-token")
	who := func(_ context.Context, key string) (string, error) {
		if !strings.HasPrefix(key, "value-of-") {
			return "", errors.New("it is not a key")
		}
		return "octocat", nil
	}
	k.s.Keys = map[string]Key{"github": {File: func() (string, error) { return own, nil }, Who: who}, "linear": {File: func() (string, error) { return linear, nil }, Who: who}}
	for _, name := range []string{"github", "github:acme", "linear"} {
		if code, body := k.do("POST", "/api/settings/keys", `{"name":"`+name+`","key":"value-of-`+strings.TrimPrefix(name, "github:")+`"}`); code != http.StatusOK || strings.Contains(body, "value-of-") {
			t.Fatalf("saving the key %s: %d %s", name, code, body)
		}
	}
	_, address := k.one("notify.webhook.url", `"https://me:value-of-user@hooks.example.com:8443/services/value-of-path?key=value-of-query#value-of-hash"`)
	_, signed := k.one("notify.webhook.secret", `"value-of-secret"`)
	v, body := k.window()
	for what, answer := range map[string]string{"saving the address": address, "saving the secret": signed, "the window": body} {
		if i := strings.Index(answer, "value-of-"); i >= 0 {
			t.Errorf("%s says %s", what, answer[i:min(len(answer), i+40)])
		}
	}
	if s := v.Notices.of("notify.webhook.url"); s.Value != "hooks.example.com:8443" || !s.Changed {
		t.Errorf("the webhook = %+v", s)
	}
	if s := v.Notices.of("notify.webhook.secret"); s.Value != true {
		t.Errorf("whether it signs = %+v", s)
	}
	// Whose a key is was asked as it was saved: the window says it the first time.
	g := v.Connections.GitHub
	if len(g.Keys) != 2 || g.Keys[0].Name != "github" || g.Keys[1].Owner != "acme" || g.Keys[1].Who != "octocat" || !g.Held || g.Connected || g.Accounts != nil ||
		g.Web != config.GitHubNow().Web {
		t.Errorf("GitHub = %+v", g)
	}
	if l := v.Connections.Linear; l.State != "saved" || l.Who != "octocat" || l.At == nil {
		t.Errorf("Linear = %+v", l)
	}
	if code, body := k.one("github.web", `"https://github.example.com"`); code != http.StatusBadRequest || !strings.Contains(body, `"code":"connected"`) {
		t.Errorf("moving GitHub with keys kept: %d %s", code, body)
	}
}

func TestTheDevicesOfTheWindowHaveThisOneFirstAndTheComputersInTheirSection(t *testing.T) {
	k := setup(t)
	k.pair()
	me := k.me()
	phone, _, err := k.s.Store.AddDevice("iPhone")
	if err != nil {
		t.Fatal(err)
	}
	desk, _, err := k.s.Store.AddDevice("kamar on desk")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SetMachine(desk.ID, "desk", 2); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.Subscribe(store.Subscription{Endpoint: "https://push.example.com/1", Device: phone.ID, P256dh: "k", Auth: "a"}); err != nil {
		t.Fatal(err)
	}
	v, _ := k.window()
	d := v.Devices
	if len(d.Devices) != 2 || d.Devices[0].ID != me.ID || !d.Devices[0].This || d.Devices[1].ID != phone.ID || !d.Devices[1].Notified || d.Devices[0].Notified {
		t.Errorf("the devices = %+v", d.Devices)
	}
	if ms := v.Computers.Machines; len(ms) != 1 || ms[0].Device != desk.ID || ms[0].Name != "desk" {
		t.Errorf("the computers = %+v", ms)
	}
	if code, body := k.do("POST", "/api/devices/"+phone.ID+"/remove", `{}`); code != http.StatusOK {
		t.Fatalf("removing one: %d %s", code, body)
	}
	if v, _ = k.window(); len(v.Devices.Devices) != 1 {
		t.Errorf("once removed: %+v", v.Devices.Devices)
	}
}

func TestATrackerIsAddedChangedAndRemovedAloneAndSaysWhatStoppedItsGuards(t *testing.T) {
	k := setup(t)
	k.pair()
	save := func(body string) (int, []trackerView, string) {
		code, answer := k.do("POST", "/api/settings/tracker", body)
		var now []trackerView
		if code == http.StatusOK {
			if err := json.Unmarshal([]byte(answer), &now); err != nil {
				t.Fatal(err)
			}
		}
		return code, now, answer
	}
	if v, body := k.window(); v.Connections.Trackers == nil || len(v.Connections.Trackers) != 0 || !strings.Contains(body, `"tracker_kinds":["sentry","other"]`) {
		t.Errorf("with none: %s", body)
	}
	if code, now, body := save(`{"tracker":{"name":"production","url":"https://errors.example.com","secret_name":"ERRORS_TOKEN","every":"10m"}}`); code != http.StatusOK || len(now) != 1 ||
		now[0].SecretName != "ERRORS_TOKEN" || now[0].Every != "10m" {
		t.Fatalf("adding one: %d %s", code, body)
	}
	if code, _, body := save(`{"tracker":{"name":"staging","url":"https://staging.example.com","secret_name":"STAGING_TOKEN"}}`); code != http.StatusOK {
		t.Fatalf("adding another: %d %s", code, body)
	}
	g, err := k.s.Store.AddGuard(store.Guard{Name: "New errors", Kind: store.GuardErrors, Source: "production", Repos: []string{"/code/api"}, Start: store.Notify, Cap: 1, On: true})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := k.s.Store.RaiseAlert(store.Alert{Key: guards.AlertKey(g.ID), Kind: store.AlertGuard, Ref: g.ID, Name: g.Name, Fix: guards.FixToken, Why: "401", Times: 3, Since: now, At: now}); err != nil {
		t.Fatal(err)
	}
	v, _ := k.window()
	e := v.Connections.Trackers
	if len(e) != 2 || !slices.Equal(e[0].Guards, []string{"New errors"}) || len(e[0].Alerts) != 1 || e[0].Alerts[0].Fix != guards.FixToken || len(e[1].Guards)+len(e[1].Alerts) != 0 {
		t.Errorf("the trackers = %+v", e)
	}
	if code, now, body := save(`{"was":"production","tracker":{"name":"prod","url":"https://errors.example.com","secret_name":"ERRORS_TOKEN"}}`); code != http.StatusOK || len(now) != 2 ||
		now[0].Name != "prod" || now[1].Name != "staging" || len(now[0].Guards) != 0 {
		t.Errorf("giving it another name: %d %s", code, body)
	}
	for body, want := range map[string]string{
		`{"was":"production","tracker":{"name":"x","url":"https://errors.example.com","secret_name":"A"}}`: `"code":"` + settings.RefusedGone + `"`,
		`{"tracker":{"name":"staging","url":"https://errors.example.com","secret_name":"A"}}`:              `"repeats":2`,
		`{"tracker":{"name":"x","url":"https://errors.example.com","secret_name":"the key itself"}}`:       `"field":"secret_name"`,
		`{"tracker":{"name":"x","url":"errors.example.com","secret_name":"A"}}`:                            `"field":"url"`,
		`{"tracker":{"name":"x","url":"https://errors.example.com","secret_name":"A","every":"1s"}}`:       `"field":"every"`,
		`{"was":"","remove":true}`: `"code":"` + settings.RefusedGone + `"`,
	} {
		if code, _, answer := save(body); code != http.StatusBadRequest || !strings.Contains(answer, want) {
			t.Errorf("%s: %d %s, want %s", body, code, answer, want)
		}
	}
	if code, now, body := save(`{"was":"prod","remove":true}`); code != http.StatusOK || len(now) != 1 || now[0].Name != "staging" {
		t.Errorf("removing one: %d %s", code, body)
	}
	if yaml, _ := os.ReadFile(k.s.Config.Path()); strings.Contains(string(yaml), "prod") || !strings.Contains(string(yaml), "STAGING_TOKEN") {
		t.Errorf("kamar.yaml:\n%s", yaml)
	}
}
