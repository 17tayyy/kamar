package factory

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func specs(s RepoSetup) []string {
	var out []string
	for _, g := range s.Gates {
		out = append(out, g.Spec())
	}
	return out
}

func TestDetectFilesReadsWhatEachKindOfRepositoryRuns(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]string
		setup string
		gates []string
	}{
		{"go", map[string]string{"go.mod": "module example.com/x\n", "main.go": "package main\n"},
			"go mod download", []string{"vet= go vet ./...", "test= go test ./..."}},
		{"npm", map[string]string{"package.json": `{"scripts":{"build":"tsc","lint":"eslint .","test":"node --test"}}`, "package-lock.json": "{}"},
			"npm ci", []string{"lint= npm run lint", "test= npm run test"}},
		{"npm init's test", map[string]string{"package.json": `{"scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`},
			"npm install", nil},
		{"pnpm", map[string]string{"package.json": `{"scripts":{"check":"tsc --noEmit","test":"vitest run"}}`, "pnpm-lock.yaml": ""},
			"pnpm install --frozen-lockfile", []string{"check= pnpm run check", "test= pnpm run test"}},
		{"packageManager", map[string]string{"package.json": `{"packageManager":"yarn@4.1.0","scripts":{"typecheck":"tsc"}}`},
			"yarn install", []string{"typecheck= yarn run typecheck"}},
		{"uv", map[string]string{"pyproject.toml": "[tool.ruff]\n[tool.pytest.ini_options]\n", "uv.lock": ""},
			"uv sync", []string{"lint= uv run ruff check .", "test= uv run pytest"}},
		{"cargo", map[string]string{"Cargo.toml": "[package]\n"},
			"cargo fetch", []string{"clippy= cargo clippy --all-targets -- -D warnings", "test= cargo test"}},
		{"makefile", map[string]string{"Makefile": "build:\n\tcc x.c\ntest: build\n\t./x\n"},
			"", []string{"test= make test"}},
		{"monorepo", map[string]string{"go.mod": "module x\n", "web/package.json": `{"scripts":{"check":"tsc"}}`, "web/pnpm-lock.yaml": "",
			"web/node_modules/a/package.json": `{"scripts":{"test":"x"}}`, ".github/package.json": `{"scripts":{"test":"x"}}`},
			"go mod download && (cd web && pnpm install --frozen-lockfile)",
			[]string{"vet= go vet ./...", "test= go test ./...", "web-check[web/**]= cd web && pnpm run check"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, c.files)
			got := DetectFiles(dir)
			if got.Setup != c.setup || !reflect.DeepEqual(specs(got), c.gates) {
				t.Errorf("setup %q, gates %q; want %q, %q", got.Setup, specs(got), c.setup, c.gates)
			}
			for _, g := range gates.Parse(specs(got)) {
				if g.Name == "" || strings.TrimSpace(g.Command) == "" {
					t.Errorf("gate %+v does not read back", g)
				}
			}
		})
	}
}

func TestDetectFilesSaysWhatItReadOrThatItFoundNothing(t *testing.T) {
	dir := t.TempDir()
	if got := DetectFiles(dir); len(got.Gates) != 0 || !strings.Contains(got.Notes, "add the gates by hand") {
		t.Errorf("an empty repository = %+v", got)
	}
	writeFiles(t, dir, map[string]string{"go.mod": "module x\n", "web/package.json": `{"scripts":{"test":"x"}}`})
	if got := DetectFiles(dir); !strings.Contains(got.Notes, "go.mod, web/package.json") {
		t.Errorf("notes = %q", got.Notes)
	}
	g := gates.Parse(specs(DetectFiles(dir)))
	if last := g[len(g)-1]; !reflect.DeepEqual(last.Paths, []string{"web/**"}) {
		t.Errorf("the gate of web/ checks %v", last.Paths)
	}
}
