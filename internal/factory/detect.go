package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/repo"
)

// RepoSetup is what an agent that read a repository proposes for kamar's tasks on it: the command that readies a new
// worktree, and the checks a change must pass, with why each, and a word on what it saw.
type RepoSetup struct {
	Setup  string      `json:"setup"`
	Gates  []SetupGate `json:"gates"`
	Verify string      `json:"verify"`
	Notes  string      `json:"notes"`
}

// SetupGate is a check the agent proposes, as kamar writes one: a name and the command.
type SetupGate struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Why     string `json:"why"`
}

// Spec is the gate as kamar's settings write it, "name= command".
func (g SetupGate) Spec() string { return g.Name + "= " + g.Command }

const detectSchema = `{"type":"object","additionalProperties":false,"required":["setup","gates","verify","notes"],"properties":{` +
	`"setup":{"type":"string"},"verify":{"type":"string"},` +
	`"gates":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["name","command","why"],"properties":{"name":{"type":"string"},"command":{"type":"string"},"why":{"type":"string"}}}},` +
	`"notes":{"type":"string"}}}`

const detectPrompt = `You are setting kamar up for this repository. Kamar has coding agents work on it, each in a fresh git
worktree of it on the user's computer, where the user develops it and has its tools installed (uv, npm, go and so
on). Before an agent starts, kamar runs one setup command in the new worktree; after the agent's change, it runs the
repository's gates, checks that must pass before the change goes up as a pull request.

Read the repository and propose them. Look at its CI (.github/workflows, .gitlab-ci.yml and the like), its Makefile,
package.json scripts, pyproject.toml, go.mod, Cargo.toml, its README, CONTRIBUTING, AGENTS.md or CLAUDE.md. Do not
run anything: only read.

- setup: one shell command, run from the root of the worktree, that installs what the gates need, the way the CI or
  the README does (uv sync, npm ci, go mod download...), each part in the folder it belongs to (cd into it). Never
  start services, containers or databases, never deploy, never need a secret. Empty when nothing needs installing.
- gates: the checks the CI runs on a change that work on a laptop without services, network or secrets: lint, format
  check, type check, unit tests. Each a short lowercase name and one shell command run from the root of the worktree.
  Prefer what the CI runs, scoped as the CI scopes it (the same folders); if the tests are slow and the repository
  already runs them in parallel or has a parallel runner, use it. Leave out deploys, docker builds, end-to-end tests
  and tests that need a database, a browser or a cloud account. A monorepo gets a gate per part.
- verify: how a person tries a change in this repository end to end, beyond its tests, on that computer: what to
  start and how to reach it (a URL, a command), so that an agent can go through the path a change touches and see it
  work. Kamar runs one trial at a time per computer, and the user may be running their own copy at the same time:
  prefer starting only the part a change needs over the whole stack, say how to stop what it starts, and mention the
  ports it uses. Two to four plain sentences, from what the README and the repository's scripts say. Empty when
  nothing can be started without secrets or a device.
- notes: two or three short sentences for the user: what you based it on, and anything they should check or that
  you left out on purpose.
`

// DetectSetup has an agent that only reads look at a repository, at its base in a worktree made for it and removed
// after, and propose its setup and gates. It runs as on code nobody vouched for: no settings or hooks of the
// repository's own.
func (f Factory) DetectSetup(ctx context.Context, source, base string) (RepoSetup, error) {
	name := fmt.Sprintf("detect-%s-%d", repo.Name(source), time.Now().Unix())
	dir := filepath.Join(f.Data, "worktrees", name)
	w, _, err := f.worktreeAt(ctx, Task{Source: source, Base: base}, dir, "kamar/"+name, false)
	if err != nil {
		return RepoSetup{}, err
	}
	defer func() {
		_ = f.removeWorktree(context.WithoutCancel(ctx), source, dir, "kamar/"+name)
		_ = os.RemoveAll(dir)
	}()
	prompt := detectPrompt + f.writeIn("Write the notes and each why in %s, keeping commands, files and names as they are.")
	res, _, err := f.run(ctx, Task{}, name, "detect", agent.Spec{
		Prompt: prompt, Tools: reviewTools, Allowed: reviewAllowed, Denied: readDenied, Schema: detectSchema, Untrusted: true,
	}, w)
	if err != nil {
		return RepoSetup{}, err
	}
	switch {
	case res.IsError:
		return RepoSetup{}, fmt.Errorf("the agent stopped: %s", res.Subtype)
	case len(res.Structured) == 0:
		return RepoSetup{}, fmt.Errorf("the agent ended without a proposal")
	}
	var out RepoSetup
	if err := json.Unmarshal(res.Structured, &out); err != nil {
		return RepoSetup{}, err
	}
	out.Setup, out.Verify = strings.TrimSpace(out.Setup), strings.TrimSpace(out.Verify)
	var gates []SetupGate
	for _, g := range out.Gates {
		g.Name = strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(g.Name, "=", " ")), "-"))
		g.Command = strings.TrimSpace(g.Command)
		if g.Name != "" && g.Command != "" {
			gates = append(gates, g)
		}
	}
	out.Gates = gates
	return out, nil
}
