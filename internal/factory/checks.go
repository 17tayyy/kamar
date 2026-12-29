package factory

import (
	"bytes"
	"context"
	"os/exec"
	"path"
	"strings"

	"github.com/17tayyy/kamar/internal/repo"
)

// reviewRules is the repository's REVIEW.md as its base has it, never as the change has it, so that a change cannot
// write its own review.
func reviewRules(ctx context.Context, w repo.Worktree) string {
	for _, name := range []string{"REVIEW.md", ".claude/REVIEW.md", "docs/REVIEW.md"} {
		out, err := exec.CommandContext(ctx, "git", "-C", w.Dir, "show", w.Base+":"+name).Output()
		if err == nil && len(bytes.TrimSpace(out)) > 0 {
			return clip(strings.TrimSpace(string(out)), 8<<10)
		}
	}
	return ""
}

// checkFiles are the files a change touches that define the checks judging it: tests, CI, the configuration of
// lint, types and tests, the review rules and Claude Code's settings.
func checkFiles(ctx context.Context, w repo.Worktree) []string {
	out, err := exec.CommandContext(ctx, "git", "-C", w.Dir, "diff", "--name-only", w.Base+"...HEAD").Output()
	if err != nil {
		return nil
	}
	var touched []string
	for _, p := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if p = strings.TrimSpace(p); p != "" && isCheckFile(p) {
			touched = append(touched, p)
		}
	}
	if len(touched) > 20 {
		touched = append(touched[:20], "and more")
	}
	return touched
}

var checkConfigs = map[string]bool{
	"pyproject.toml": true, "setup.cfg": true, "tox.ini": true, "pytest.ini": true, "conftest.py": true, "mypy.ini": true,
	"ruff.toml": true, ".ruff.toml": true, "package.json": true, "tsconfig.json": true, ".pre-commit-config.yaml": true,
	"makefile": true, ".golangci.yml": true, ".golangci.yaml": true, "review.md": true, "biome.json": true,
}

func isCheckFile(p string) bool {
	lower := strings.ToLower(p)
	base := path.Base(lower)
	for _, dir := range []string{".github/workflows/", ".gitlab-ci", ".circleci/", ".claude/"} {
		if strings.HasPrefix(lower, dir) {
			return true
		}
	}
	if checkConfigs[base] {
		return true
	}
	for _, prefix := range []string{".eslintrc", "eslint.config.", "vitest.config.", "jest.config.", "playwright.config.", "tsconfig."} {
		if strings.HasPrefix(base, prefix) {
			return true
		}
	}
	if inTestFolder(p) {
		return true
	}
	if strings.HasSuffix(base, "_test.go") || strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py") || base == "tests.py" {
		return true
	}
	for _, mid := range []string{".test.", ".spec."} {
		if strings.Contains(base, mid) {
			return true
		}
	}
	return false
}

// inTestFolder says whether a path is in one of the folders where tests go.
func inTestFolder(p string) bool {
	p = strings.ToLower(p)
	for _, dir := range []string{"test/", "tests/", "__tests__/", "spec/", "e2e/"} {
		if strings.HasPrefix(p, dir) || strings.Contains(p, "/"+dir) {
			return true
		}
	}
	return false
}
