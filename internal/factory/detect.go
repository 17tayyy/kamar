package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/reason"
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

// SetupGate is a check the agent proposes, as kamar writes one: a name and the command, and, for one that checks a
// part of the repository, the paths whose change it checks.
type SetupGate struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Why     string   `json:"why"`
	Paths   []string `json:"paths,omitempty"`
}

// Spec is the gate as kamar's settings write it, "name= command", or "name[glob,glob]= command" with its paths.
func (g SetupGate) Spec() string {
	if len(g.Paths) > 0 {
		return g.Name + "[" + strings.Join(g.Paths, ",") + "]= " + g.Command
	}
	return g.Name + "= " + g.Command
}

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
	res, _, err := f.run(ctx, Task{}, name, RunDetect, agent.Spec{
		Prompt: prompt, Tools: reviewTools, Allowed: reviewAllowed, Denied: readDenied, Schema: detectSchema,
	}, w)
	if err != nil {
		return RepoSetup{}, err
	}
	switch {
	case res.IsError:
		return RepoSetup{}, errors.New(reason.AgentStopped.With(res.Subtype))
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

// DetectFiles proposes a repository's setup and gates from the files at dir, without an agent: what its go.mod,
// package.json, pyproject.toml, Cargo.toml or Makefile say, at its root and in each folder right under it, as a
// monorepo has. A gate of a folder runs only when a task touches it. It is quick, spends nothing of the plan and is
// the same each time; DetectSetup reads the repository with an agent instead, as a person would.
func DetectFiles(dir string) RepoSetup {
	var out RepoSetup
	var setups, found []string
	parts := []string{"."}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() && !skippedFolder(e.Name()) {
				parts = append(parts, e.Name())
			}
		}
	}
	for _, part := range parts {
		p := detectPart(filepath.Join(dir, part))
		if len(p.gates) == 0 && p.setup == "" {
			continue
		}
		if part == "." {
			found = append(found, p.found...)
			if p.setup != "" {
				setups = append(setups, p.setup)
			}
			out.Gates = append(out.Gates, p.gates...)
			continue
		}
		for _, f := range p.found {
			found = append(found, part+"/"+f)
		}
		if p.setup != "" {
			setups = append(setups, "(cd "+part+" && "+p.setup+")")
		}
		for _, g := range p.gates {
			out.Gates = append(out.Gates, SetupGate{Name: part + "-" + g.Name, Command: "cd " + part + " && " + g.Command,
				Why: g.Why, Paths: []string{part + "/**"}})
		}
	}
	out.Setup = strings.Join(setups, " && ")
	if len(found) == 0 {
		out.Notes = "Found nothing kamar knows how to check (go.mod, package.json, pyproject.toml, Cargo.toml or a Makefile with a test target): add the gates by hand."
	} else {
		out.Notes = "Read from " + strings.Join(found, ", ") + ". Check that each gate runs on this computer, and add what your CI runs besides."
	}
	return out
}

// skippedFolder says a folder right under a repository's root holds no part of it of its own: dependencies, builds,
// fixtures or what tools keep.
func skippedFolder(name string) bool {
	switch name {
	case "node_modules", "vendor", "testdata", "dist", "build", "target", "out", "docs", "examples":
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// detected is what one folder of a repository says of its setup and gates, and the files it read to say so.
type detected struct {
	setup string
	gates []SetupGate
	found []string
}

func detectPart(dir string) detected {
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	var d detected
	add := func(setup string, gates ...SetupGate) {
		if setup != "" {
			if d.setup != "" {
				d.setup += " && "
			}
			d.setup += setup
		}
		d.gates = append(d.gates, gates...)
	}
	if has("go.mod") {
		d.found = append(d.found, "go.mod")
		add("go mod download",
			SetupGate{Name: "vet", Command: "go vet ./...", Why: "Go's own static checks"},
			SetupGate{Name: "test", Command: "go test ./...", Why: "the Go tests"})
	}
	if has("package.json") {
		d.found = append(d.found, "package.json")
		setup, gates := nodeGates(dir, has)
		add(setup, gates...)
	}
	if has("pyproject.toml") {
		d.found = append(d.found, "pyproject.toml")
		setup, gates := pythonGates(dir, has)
		add(setup, gates...)
	}
	if has("Cargo.toml") {
		d.found = append(d.found, "Cargo.toml")
		add("cargo fetch",
			SetupGate{Name: "clippy", Command: "cargo clippy --all-targets -- -D warnings", Why: "Rust's lints"},
			SetupGate{Name: "test", Command: "cargo test", Why: "the Rust tests"})
	}
	if len(d.gates) == 0 && has("Makefile") {
		data, _ := os.ReadFile(filepath.Join(dir, "Makefile"))
		for _, target := range []string{"lint", "check", "test"} {
			if regexp.MustCompile(`(?m)^` + target + `\s*:`).Match(data) {
				d.gates = append(d.gates, SetupGate{Name: target, Command: "make " + target, Why: "the Makefile's " + target + " target"})
			}
		}
		if len(d.gates) > 0 {
			d.found = append(d.found, "Makefile")
		}
	}
	return d
}

// nodeScripts are the scripts of a package.json kamar takes as gates, in the order they run: the quick ones first.
var nodeScripts = []string{"lint", "format:check", "fmt:check", "typecheck", "type-check", "check", "test"}

// nodeGates are the setup and gates of a folder with a package.json: its scripts that check, run with the package
// manager its lockfile or its packageManager names.
func nodeGates(dir string, has func(string) bool) (string, []SetupGate) {
	var pkg struct {
		Scripts        map[string]string `json:"scripts"`
		PackageManager string            `json:"packageManager"`
	}
	data, _ := os.ReadFile(filepath.Join(dir, "package.json"))
	_ = json.Unmarshal(data, &pkg)
	pm, _, _ := strings.Cut(pkg.PackageManager, "@")
	switch {
	case pm == "pnpm" || pm == "yarn" || pm == "bun" || pm == "npm":
	case has("pnpm-lock.yaml"):
		pm = "pnpm"
	case has("yarn.lock"):
		pm = "yarn"
	case has("bun.lock") || has("bun.lockb"):
		pm = "bun"
	default:
		pm = "npm"
	}
	setup := pm + " install --frozen-lockfile"
	switch {
	case pm == "npm" && has("package-lock.json"):
		setup = "npm ci"
	case pm == "npm":
		setup = "npm install"
	case pm == "yarn" && !has("yarn.lock"), pm == "pnpm" && !has("pnpm-lock.yaml"), pm == "bun" && !has("bun.lock") && !has("bun.lockb"):
		setup = pm + " install"
	}
	var gates []SetupGate
	for _, s := range nodeScripts {
		script, ok := pkg.Scripts[s]
		if !ok || strings.Contains(script, "no test specified") {
			continue
		}
		gates = append(gates, SetupGate{Name: strings.ReplaceAll(s, ":", "-"), Command: pm + " run " + s,
			Why: "the " + s + " script of package.json"})
	}
	return setup, gates
}

// pythonGates are the setup and gates of a folder with a pyproject.toml: ruff and pytest when it uses them, run
// through uv or poetry when it has their lockfile.
func pythonGates(dir string, has func(string) bool) (string, []SetupGate) {
	data, _ := os.ReadFile(filepath.Join(dir, "pyproject.toml"))
	text := string(data)
	setup, run := "", ""
	switch {
	case has("uv.lock"):
		setup, run = "uv sync", "uv run "
	case has("poetry.lock"):
		setup, run = "poetry install", "poetry run "
	}
	var gates []SetupGate
	if strings.Contains(text, "[tool.ruff") || has("ruff.toml") || has(".ruff.toml") {
		gates = append(gates, SetupGate{Name: "lint", Command: run + "ruff check .", Why: "ruff, which the project sets up"})
	}
	if strings.Contains(text, "pytest") || has("pytest.ini") || has("tests") {
		gates = append(gates, SetupGate{Name: "test", Command: run + "pytest", Why: "the Python tests"})
	}
	return setup, gates
}
