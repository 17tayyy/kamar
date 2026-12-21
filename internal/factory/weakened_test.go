package factory

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const goTests = `package app

import "testing"

func TestAdd(t *testing.T) {
	if add(1, 2) != 3 {
		t.Fatal("1+2")
	}
	if add(2, 2) != 4 {
		t.Errorf("2+2")
	}
}

func TestSub(t *testing.T) {
	if sub(3, 1) != 2 {
		t.Fatal("3-1")
	}
}
`

const pyTests = `import pytest


def test_parse():
    assert parse("1") == 1


class TestFormat:
    def test_format(self):
        assert format(1) == "1"
        assert format(2) == "2"
`

const jsTests = `import { expect, it, describe } from "vitest"

describe("sum", () => {
  it("adds", () => {
    expect(sum(1, 2)).toBe(3)
  })

  it("adds negatives", () => {
    expect(sum(-1, -2)).toBe(-3)
  })
})
`

// weakenedBy commits files on main, then edits on a branch, and gives what WeakenedTests finds in the branch's diff
// over main. An edit of nil deletes the file.
func weakenedBy(t *testing.T, files map[string]string, edits map[string]*string) *Weakened {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(name, text string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	for name, text := range files {
		write(name, text)
	}
	write("README.md", "app\n")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "change")
	for name, text := range edits {
		if text == nil {
			git("rm", "-q", name)
			continue
		}
		write(name, *text)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "change")
	w, err := WeakenedTests(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func text(s string) *string { return &s }

func TestWeakenedTestsFindsWhatAChangeTakesFromItsTests(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]string
		edits map[string]*string
		want  func(w *Weakened) []string
		finds string
	}{
		{"an assertion removed", map[string]string{"app_test.go": goTests},
			map[string]*string{"app_test.go": text(strings.Replace(goTests, "\tif add(2, 2) != 4 {\n\t\tt.Errorf(\"2+2\")\n\t}\n", "", 1))},
			func(w *Weakened) []string { return w.Fewer }, "app_test.go: TestAdd (2 → 1)"},
		{"a new t.Skip", map[string]string{"app_test.go": goTests},
			map[string]*string{"app_test.go": text(strings.Replace(goTests, "func TestSub(t *testing.T) {\n", "func TestSub(t *testing.T) {\n\tt.Skip(\"flaky\")\n", 1))},
			func(w *Weakened) []string { return w.Skips }, `app_test.go: t.Skip("flaky")`},
		{"a pytest.mark.skip", map[string]string{"tests/test_app.py": pyTests},
			map[string]*string{"tests/test_app.py": text(strings.Replace(pyTests, "def test_parse", "@pytest.mark.skip(reason=\"later\")\ndef test_parse", 1))},
			func(w *Weakened) []string { return w.Skips }, `tests/test_app.py: @pytest.mark.skip(reason="later")`},
		{"a pytest xfail", map[string]string{"tests/test_app.py": pyTests},
			map[string]*string{"tests/test_app.py": text(strings.Replace(pyTests, "    def test_format", "    @pytest.mark.xfail\n    def test_format", 1))},
			func(w *Weakened) []string { return w.Skips }, "tests/test_app.py: @pytest.mark.xfail"},
		{"an it.skip", map[string]string{"web/sum.test.ts": jsTests},
			map[string]*string{"web/sum.test.ts": text(strings.Replace(jsTests, `it("adds negatives"`, `it.skip("adds negatives"`, 1))},
			func(w *Weakened) []string { return w.Skips }, `web/sum.test.ts: it.skip("adds negatives", () => {`},
		{"an .only", map[string]string{"web/sum.test.ts": jsTests},
			map[string]*string{"web/sum.test.ts": text(strings.Replace(jsTests, `it("adds",`, `it.only("adds",`, 1))},
			func(w *Weakened) []string { return w.Skips }, `web/sum.test.ts: it.only("adds", () => {`},
		{"a test file deleted", map[string]string{"app_test.go": goTests, "web/sum.test.ts": jsTests},
			map[string]*string{"web/sum.test.ts": nil},
			func(w *Weakened) []string { return w.Deleted }, "web/sum.test.ts"},
		{"a test removed", map[string]string{"tests/test_app.py": pyTests},
			map[string]*string{"tests/test_app.py": text(strings.Replace(pyTests, "def test_parse():\n    assert parse(\"1\") == 1\n", "", 1))},
			func(w *Weakened) []string { return w.Removed }, "tests/test_app.py: test_parse"},
		{"an assertion removed in Python", map[string]string{"tests/test_app.py": pyTests},
			map[string]*string{"tests/test_app.py": text(strings.Replace(pyTests, "        assert format(2) == \"2\"\n", "", 1))},
			func(w *Weakened) []string { return w.Fewer }, "tests/test_app.py: test_format (2 → 1)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := weakenedBy(t, c.files, c.edits)
			if !w.Any() || !slices.Contains(c.want(w), c.finds) {
				t.Fatalf("it should find %q, and found %+v", c.finds, w)
			}
		})
	}
}

func TestWeakenedTestsLeavesARenamedMovedOrChangedTestAlone(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]string
		edits map[string]*string
	}{
		{"a test renamed", map[string]string{"app_test.go": goTests},
			map[string]*string{"app_test.go": text(strings.Replace(goTests, "TestSub", "TestSubtract", 1))}},
		{"a test moved to another file", map[string]string{"app_test.go": goTests},
			map[string]*string{
				"app_test.go": text(strings.Replace(goTests, "func TestSub(t *testing.T) {\n\tif sub(3, 1) != 2 {\n\t\tt.Fatal(\"3-1\")\n\t}\n}\n", "", 1)),
				"sub_test.go": text("package app\n\nimport \"testing\"\n\nfunc TestSub(t *testing.T) {\n\tif sub(3, 1) != 2 {\n\t\tt.Fatal(\"3-1\")\n\t}\n}\n"),
			}},
		{"a test file renamed", map[string]string{"web/sum.test.ts": jsTests},
			map[string]*string{"web/sum.test.ts": nil, "web/add.test.ts": text(jsTests)}},
		{"an assertion changed for another", map[string]string{"app_test.go": goTests, "tests/test_app.py": pyTests, "web/sum.test.ts": jsTests},
			map[string]*string{
				"app_test.go":       text(strings.Replace(goTests, `t.Errorf("2+2")`, `t.Fatalf("2+2 is %d", add(2, 2))`, 1)),
				"tests/test_app.py": text(strings.Replace(pyTests, `assert format(2) == "2"`, `assert format(2) == "2.0"`, 1)),
				"web/sum.test.ts":   text(strings.Replace(jsTests, "expect(sum(1, 2)).toBe(3)", "expect(sum(1, 2)).toEqual(3)", 1)),
			}},
		{"a skip taken out", map[string]string{"app_test.go": strings.Replace(goTests, "func TestSub(t *testing.T) {\n", "func TestSub(t *testing.T) {\n\tt.Skip(\"flaky\")\n", 1)},
			map[string]*string{"app_test.go": text(goTests)}},
		{"a test added", map[string]string{"app_test.go": goTests},
			map[string]*string{"app_test.go": text(goTests + "\nfunc TestMul(t *testing.T) {\n\tif mul(2, 3) != 6 {\n\t\tt.Fatal(\"2*3\")\n\t}\n}\n")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if w := weakenedBy(t, c.files, c.edits); w.Any() {
				t.Fatalf("it should find nothing, and found %+v", w)
			}
		})
	}
}
