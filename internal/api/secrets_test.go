package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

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
