package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/vault"
)

func TestTheUserGivesATaskTheSecretItAsksFor(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Check Stripe's webhooks", Machine: "desk"})
	k.s.Store.Begin(task.ID, "desk")
	k.s.Store.Start(task.ID)
	k.s.Store.Finish(task.ID, store.Waiting, json.RawMessage(`{"Question":"to check the webhooks' signature","Secret":"STRIPE_WEBHOOK_SECRET","Worktree":{"Dir":"/w"},"Rounds":[{"Agent":{"SessionID":"s"}}]}`), "")
	if _, body := k.do("GET", "/api/tasks/"+task.ID, ""); !strings.Contains(body, `"secret":"STRIPE_WEBHOOK_SECRET"`) {
		t.Errorf("the task does not say which secret it asks for: %s", body)
	}
	if code, body := k.do("POST", "/api/tasks/"+task.ID+"/secret", `{"name":"STRIPE_WEBHOOK_SECRET","value":"whsec_1234567890"}`); code != http.StatusOK {
		t.Fatalf("giving the secret = %d %s", code, body)
	}
	got, _ := k.s.Store.Get(task.ID)
	if got.State != store.Queued || strings.Contains(got.Reply, "whsec_") || !strings.Contains(got.Reply, "$STRIPE_WEBHOOK_SECRET") {
		t.Errorf("the task after the secret: %s %q", got.State, got.Reply)
	}
	if code, body := k.do("GET", "/api/secrets?repo=api", ""); code != http.StatusOK || !strings.Contains(body, `"name":"STRIPE_WEBHOOK_SECRET"`) || strings.Contains(body, "whsec_") {
		t.Errorf("the repository's secrets = %d %s", code, body)
	}
	_, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	if !strings.Contains(body, `"secrets":{"STRIPE_WEBHOOK_SECRET":"whsec_1234567890"}`) {
		t.Errorf("the computer that runs it does not get the secret: %s", body)
	}
	if code, _ := k.do("POST", "/api/secrets", `{"repo":"api","name":"STRIPE_WEBHOOK_SECRET","delete":true}`); code != http.StatusOK {
		t.Errorf("forgetting it = %d", code)
	}
	if env, _ := k.s.Vault.Env("/code/api"); len(env) != 0 {
		t.Errorf("a forgotten secret stays: %v", env)
	}
}

func TestTheHostsOfASecretAreKeptAndItsValueGoesApart(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	for _, body := range []string{`{"repo":"api","name":"PLAIN","value":"plain-1234567"}`,
		`{"repo":"api","name":"API_KEY","value":"key-1234567","hosts":["api.example.com"," "],"header":"x-api-key"}`} {
		if code, body := k.do("POST", "/api/secrets", body); code != http.StatusOK {
			t.Fatalf("keeping it = %d %s", code, body)
		}
	}
	if _, body := k.do("GET", "/api/secrets?repo=api", ""); !strings.Contains(body, `"hosts":["api.example.com"],"header":"x-api-key"`) || strings.Contains(body, "1234567") {
		t.Errorf("the secrets = %s", body)
	}
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Call the API", Machine: "desk"})
	k.s.Store.Begin(task.ID, "desk")
	_, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	if !strings.Contains(body, `"secrets":{"PLAIN":"plain-1234567"}`) || !strings.Contains(body, `"hosted_secrets":[{"name":"API_KEY","hosts":["api.example.com"],"header":"x-api-key","value":"key-1234567"}]`) {
		t.Errorf("the computer that runs it gets %s", body)
	}
	for _, bad := range []string{`{"repo":"api","name":"API_KEY","hosts":["*.example.com"]}`, `{"repo":"api","name":"API_KEY","hosts":["api.example.com"],"header":"a b"}`,
		`{"repo":"api","name":"MISSING","hosts":["api.example.com"]}`} {
		if code, _ := k.do("POST", "/api/secrets", bad); code == http.StatusOK {
			t.Errorf("%s was kept", bad)
		}
	}
	// A new value leaves its hosts, and no hosts takes them away.
	k.do("POST", "/api/secrets", `{"repo":"api","name":"API_KEY","value":"key-7654321"}`)
	if uses := k.s.Config.Get().SecretUses("/code/api"); len(uses) != 1 || uses[0].Header != "x-api-key" {
		t.Errorf("after a new value its hosts are %+v", uses)
	}
	k.do("POST", "/api/secrets", `{"repo":"api","name":"API_KEY","hosts":[]}`)
	if uses := k.s.Config.Get().SecretUses("/code/api"); len(uses) != 0 {
		t.Errorf("without hosts they are %+v", uses)
	}
	k.do("POST", "/api/secrets", `{"repo":"api","name":"API_KEY","hosts":["api.example.com"]}`)
	k.do("POST", "/api/secrets", `{"repo":"api","name":"API_KEY","delete":true}`)
	if uses := k.s.Config.Get().SecretUses("/code/api"); len(uses) != 0 {
		t.Errorf("a forgotten secret leaves %+v", uses)
	}
}

func TestASecretWithHostsAndNoValueYetHasHosts(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	k.do("POST", "/api/secrets", `{"repo":"api","name":"PLAIN","value":"plain-1234567"}`)
	if code, body := k.do("GET", "/api/secrets/hosts?repo=api", ""); code != http.StatusOK || !strings.Contains(body, `"hosts":false`) {
		t.Errorf("without hosts it says %d %s", code, body)
	}
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos[0].Secrets = []secretproxy.Use{{Name: "API_KEY", Hosts: []string{"api.example.com"}}}
		return nil
	})
	if code, body := k.do("GET", "/api/secrets/hosts?repo=api", ""); code != http.StatusOK || !strings.Contains(body, `"hosts":true`) {
		t.Errorf("with hosts and no value it says %d %s", code, body)
	}
}

func TestARepositoryRemovedLeavesNoSecretWithHostsBehind(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	k.do("POST", "/api/secrets", `{"repo":"api","name":"PLAIN","value":"plain-1234567"}`)
	k.do("POST", "/api/secrets", `{"repo":"api","name":"API_KEY","value":"key-1234567","hosts":["api.example.com"]}`)
	was := k.s.Config.Get().Repos[0]
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Call the API", Machine: "desk"})
	k.s.Store.Begin(task.ID, "desk")
	if code, body := k.do("POST", "/api/settings/repos/remove", `{"source":"/code/api"}`); code != http.StatusOK {
		t.Fatalf("removing it = %d %s", code, body)
	}
	if env, err := k.s.Vault.Env("/code/api"); err != nil || len(env) != 1 || env["PLAIN"] == "" {
		t.Errorf("the vault keeps %d secrets, %v", len(env), err)
	}
	if _, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`); !strings.Contains(body, task.ID) || strings.Contains(body, "key-1234567") {
		t.Errorf("its task still alive gets %s", body)
	}
	was.Secrets = nil
	k.s.Config.Update(func(c *config.Config) error { c.Repos = append(c.Repos, was); return nil })
	if plain, hosted := k.s.runSecrets("/code/api"); plain["API_KEY"] != "" || len(hosted) != 0 {
		t.Error("the repository added again has the secret as it is")
	}
}

func TestARequestCutWhileMakingAWorktreeReadyIsAnAlert(t *testing.T) {
	k := setup(t)
	k.pair()
	cut := `{"source":"/code/api","leaks":[{"name":"API_KEY","host":"evil.example.net","at":"2026-12-22T08:00:00Z"}]}`
	if code, _ := k.do("POST", "/api/worker/ready-cut", cut); code != http.StatusForbidden {
		t.Errorf("a device that is not a computer = %d", code)
	}
	k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":0}`)
	if code, body := k.do("POST", "/api/worker/ready-cut", cut); code != http.StatusOK {
		t.Fatalf("telling it = %d %s", code, body)
	}
	a, err := k.s.Store.AlertOf(store.AlertSecretLeak + ":ready:/code/api")
	if err != nil || a == nil || a.Ref != "" || a.Name != "api" || a.Kind != store.AlertSecretLeak || a.Why != "API_KEY to evil.example.net" {
		t.Errorf("the alert = %+v, %v", a, err)
	}
	if code, _ := k.do("POST", "/api/worker/ready-cut", strings.Replace(cut, "/code/api", "/code/other", 1)); code != http.StatusBadRequest {
		t.Errorf("a repository kamar does not follow = %d", code)
	}
}

func TestASecretGivenHostsWhileItsTaskIsReadiedNeverGoesWithItsValueToTheAgent(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	k.do("POST", "/api/secrets", `{"repo":"api","name":"API_KEY","value":"key-1234567"}`)
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Call the API", Machine: "desk"})
	k.s.Store.Begin(task.ID, "desk")
	k.s.ReadyWait = 50 * time.Millisecond
	reading, read := make(chan struct{}), make(chan struct{})
	k.s.NotesFor = func(context.Context, store.Task) memory.Work {
		close(reading)
		<-read
		return memory.Work{}
	}
	claim := `{"machine":"desk","slots":1}`
	if _, body := k.do("POST", "/api/worker/claim", claim); strings.Contains(body, task.ID) {
		t.Fatalf("a task still being readied was handed: %s", body)
	}
	<-reading
	k.do("POST", "/api/secrets", `{"repo":"api","name":"API_KEY","hosts":["api.example.com"]}`)
	close(read)
	k.s.ReadyWait = 0
	_, body := k.do("POST", "/api/worker/claim", claim)
	if !strings.Contains(body, task.ID) || strings.Contains(body, `"secrets":{"API_KEY"`) || !strings.Contains(body, `"hosted_secrets":[{"name":"API_KEY","hosts":["api.example.com"]`) {
		t.Errorf("the computer gets %s", body)
	}
}
