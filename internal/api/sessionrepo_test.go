package api

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/vault"
)

func TestASessionHearsOfItsRepositoryAndOnlyAComputerGetsItsSecrets(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "https://github.com/acme/api.git", Setup: "uv sync", Gates: []string{"test= go test ./..."}}}
		return nil
	})
	k.s.Vault = &vault.Vault{DB: k.s.Store.DB(), KeyFile: filepath.Join(t.TempDir(), "vault.key")}
	k.s.Vault.Set("https://github.com/acme/api.git", "STRIPE_KEY", "sk_test_123456")
	ask := func() string {
		_, body := k.do("GET", "/api/session/repo?remote=git@github.com:acme/api.git", "")
		return body
	}
	if body := ask(); !strings.Contains(body, `"repo":"acme/api"`) || !strings.Contains(body, `"setup":"uv sync"`) ||
		!strings.Contains(body, `"test= go test ./..."`) || strings.Contains(body, "sk_test") {
		t.Errorf("a device that is not a computer: %s", body)
	}
	k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":0}`)
	if body := ask(); !strings.Contains(body, `"secrets":{"STRIPE_KEY":"sk_test_123456"}`) {
		t.Errorf("one of the user's computers: %s", body)
	}
	if _, body := k.do("GET", "/api/session/repo?remote=https://github.com/someone/else", ""); !strings.Contains(body, `"repo":""`) {
		t.Errorf("a repository that is not kamar's: %s", body)
	}
}
