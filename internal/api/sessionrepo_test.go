package api

import (
	"net/http"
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

func TestASessionHearsHowManyNotesEachMessageBrings(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Config.Update(func(c *config.Config) error {
		c.PromptNotes = config.PromptNotes{Max: 3, MinScore: 8, BestShare: 0.5}
		return nil
	})
	for _, remote := range []string{"", "https://github.com/someone/else"} {
		if _, body := k.do("GET", "/api/session/repo?remote="+remote, ""); !strings.Contains(body, `"prompt_notes":{"max":3,"min_score":8,"best_share":0.5}`) {
			t.Errorf("remote %q: %s", remote, body)
		}
	}
}

func TestHowManyNotesAMessageBringsIsASetting(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("GET", "/api/settings", ""); code != http.StatusOK || !strings.Contains(body, `"prompt_notes":{"on":true,"max":5,"min_score":6,"best_share":0.8}`) {
		t.Errorf("the settings = %d %s", code, body)
	}
	for _, share := range []string{"0.05", "1.5", "-1"} {
		if code, body := k.do("POST", "/api/settings", `{"prompt_notes":{"on":true,"max":5,"min_score":6,"best_share":`+share+`}}`); code != http.StatusBadRequest {
			t.Errorf("best_share %s = %d %s", share, code, body)
		}
	}
	if p := k.s.Config.Get().PromptNotes; p != (config.PromptNotes{}) {
		t.Errorf("a refused best_share reached kamar.yaml: %+v", p)
	}
	if code, body := k.do("POST", "/api/settings", `{"prompt_notes":{"on":true,"max":5,"min_score":6,"best_share":0.4}}`); code != http.StatusOK ||
		!strings.Contains(body, `"best_share":0.4`) || k.s.Config.Get().PromptNotes.BestShare != 0.4 {
		t.Errorf("a lower share = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"prompt_notes":{"on":true,"max":5,"min_score":1}}`); code != http.StatusBadRequest {
		t.Errorf("a score any common word reaches = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"prompt_notes":{"on":false,"max":3,"min_score":9}}`); code != http.StatusOK ||
		!strings.Contains(body, `"prompt_notes":{"on":false,"max":3,"min_score":9,"best_share":0.8}`) {
		t.Errorf("changing it = %d %s", code, body)
	}
	if p := k.s.Config.Get().PromptNotes; !p.Off || p.Most() != 0 || p.Max != 3 || p.Score() != 9 {
		t.Errorf("kamar.yaml has %+v", p)
	}
	if code, body := k.do("POST", "/api/settings", `{"prompt_notes":{"on":true,"max":5,"min_score":6,"best_share":0.8}}`); code != http.StatusOK {
		t.Errorf("back to the defaults = %d %s", code, body)
	}
	if p := k.s.Config.Get().PromptNotes; p != (config.PromptNotes{}) {
		t.Errorf("the defaults are written in kamar.yaml: %+v", p)
	}
}
