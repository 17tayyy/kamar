package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
)

func TestTheUserHoldsTheNextReleaseFromTheApp(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "https://github.com/acme/api", Base: "main"}}
		return nil
	})
	if code, body := k.do("POST", "/api/next/acme/api/take", "{}"); code != http.StatusOK || !strings.Contains(body, `"user":true`) {
		t.Fatalf("taking it: %d %s", code, body)
	}
	_, body := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"take_release","arguments":{"repo":"acme/api"}}}`,
		mcp.SessionHeader, "s-1")
	if !strings.Contains(body, `"isError":true`) || !strings.Contains(body, "held by the user, from kamar's app on test since") {
		t.Errorf("a session took it: %s", body)
	}
	if code, body := k.do("GET", "/api/next/acme/api", ""); code != http.StatusOK || !strings.Contains(body, `"you":true`) {
		t.Errorf("the page: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/next/acme/api/check", `{"item":"pull:1"}`); code != http.StatusBadRequest {
		t.Errorf("checking an unknown item: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/next/acme/api/drop", "{}"); code != http.StatusOK || !strings.Contains(body, `"let_go":true`) {
		t.Errorf("letting it go: %d %s", code, body)
	}
}
