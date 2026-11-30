package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestTheMCPServersOfARepositoryAreSettingsAndReachTheComputerThatRunsItsTask(t *testing.T) {
	k := setup(t)
	k.pair()
	servers := `[{"name":" errors ","type":"http","url":"https://errors.example.com/mcp","headers":{"Authorization":"Bearer ${ERRORS_TOKEN}"," ":"x"}}]`
	if code, body := k.do("POST", "/api/settings/repos/update", `{"source":"/code/api","mcp_servers":`+servers+`}`); code != http.StatusOK {
		t.Fatalf("saving them = %d %s", code, body)
	}
	got := k.s.Config.Get().Repos[0].MCP
	if len(got) != 1 || got[0].Name != "errors" || len(got[0].Headers) != 1 || got[0].Headers["Authorization"] != "Bearer ${ERRORS_TOKEN}" {
		t.Fatalf("kamar's settings = %+v", got)
	}
	yaml, _ := os.ReadFile(k.s.Config.Path())
	if !strings.Contains(string(yaml), "mcp_servers:") || !strings.Contains(string(yaml), "Authorization: Bearer ${ERRORS_TOKEN}") {
		t.Errorf("kamar.yaml does not say them:\n%s", yaml)
	}
	if _, body := k.do("GET", "/api/settings", ""); !strings.Contains(body, `"mcp_servers":[{"name":"errors","type":"http"`) {
		t.Errorf("the settings do not show them: %s", body)
	}
	k.do("POST", "/api/settings/repos/update", `{"source":"/code/api","setup":"make"}`)
	if len(k.s.Config.Get().Repos[0].MCP) != 1 {
		t.Errorf("an update without them dropped them")
	}
	if code, body := k.do("POST", "/api/settings/repos/update", `{"source":"/code/api","mcp_servers":[{"name":"errors","type":"http"}]}`); code != http.StatusBadRequest || !strings.Contains(body, "url") {
		t.Errorf("a server without its address = %d %s", code, body)
	}

	k.s.Store.Add(store.Task{Source: "/code/api", Text: "Fix the error", Machine: "desk"})
	_, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	var c Claimed
	if err := json.Unmarshal([]byte(body), &c); err != nil || len(c.Tasks) != 1 || len(c.Tasks[0].MCP) != 1 || c.Tasks[0].MCP[0].URL != "https://errors.example.com/mcp" {
		t.Errorf("the computer that runs it got %s", body)
	}

	if code, _ := k.do("POST", "/api/settings/repos/update", `{"source":"/code/api","mcp_servers":[]}`); code != http.StatusOK || k.s.Config.Get().Repos[0].MCP != nil {
		t.Errorf("removing them = %d %+v", code, k.s.Config.Get().Repos[0].MCP)
	}
}
