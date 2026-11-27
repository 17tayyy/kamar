package api

import (
	"context"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
)

func TestAnAgentProposesHowToSetUpARepositoryAndTheUserAccepts(t *testing.T) {
	k := setup(t)
	k.pair()
	asked := make(chan string, 4)
	k.s.Detector = func(ctx context.Context, source, base string) (factory.RepoSetup, error) {
		asked <- source
		return factory.RepoSetup{Setup: "cd backend && uv sync", Gates: []factory.SetupGate{{Name: "backend", Command: "cd backend && uv run pytest -q", Why: "the CI runs it"}}, Notes: "From ci.yml."}, nil
	}
	src := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", src).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if code, body := k.do("POST", "/api/settings/repos", `{"sources":["`+src+`"]}`); code != http.StatusOK {
		t.Fatalf("adding a repository = %d %s", code, body)
	}
	select {
	case got := <-asked:
		if got != src {
			t.Fatalf("the agent read %s", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a new repository got no proposal")
	}
	waitFor(t, "the proposal", func() bool { sg, ok := k.s.suggestionOf(src); return ok && sg.State == "ready" })
	if code, body := k.do("GET", "/api/suggestions", ""); code != http.StatusOK || !strings.Contains(body, `uv sync`) || !strings.Contains(body, `"state":"ready"`) {
		t.Errorf("the proposals = %d %s", code, body)
	}
	if _, body := k.do("GET", "/api/settings", ""); !strings.Contains(body, `"suggestion":{"state":"ready"`) {
		t.Errorf("the repository's settings do not show the proposal: %s", body)
	}
	if code, body := k.do("POST", "/api/settings/repos/suggestion", `{"source":"`+src+`","action":"accept","gates":["backend= cd backend && uv run pytest -q -x"]}`); code != http.StatusOK {
		t.Fatalf("accepting = %d %s", code, body)
	}
	for _, rp := range k.s.Config.Get().Repos {
		if rp.Source == src && (rp.Setup != "cd backend && uv sync" || len(rp.Gates) != 1 || rp.Gates[0] != "backend= cd backend && uv run pytest -q -x") {
			t.Errorf("the repository after accepting = %+v", rp)
		}
	}
	if _, body := k.do("GET", "/api/suggestions", ""); strings.TrimSpace(body) != "[]" {
		t.Errorf("an accepted proposal still waits: %s", body)
	}

	// A repository with neither gets one once, and one that has gates gets none.
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: "/code/web"})
		return nil
	})
	k.s.DetectMissing(context.Background())
	if got := <-asked; got != "/code/web" {
		t.Errorf("the agent read %s", got)
	}
	k.s.DetectMissing(context.Background())
	select {
	case got := <-asked:
		t.Errorf("the agent read %s again", got)
	default:
	}
	if code, _ := k.do("POST", "/api/settings/repos/suggestion", `{"source":"/code/web","action":"dismiss"}`); code != http.StatusOK {
		t.Errorf("dismissing = %d", code)
	}

	// One that kamar was reading when it stopped is read again when it starts.
	k.s.setSuggestion("/code/web", suggestion{State: "detecting"})
	k.s.DetectMissing(context.Background())
	if got := <-asked; got != "/code/web" {
		t.Errorf("the agent read %s", got)
	}
}
