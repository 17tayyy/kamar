package factory

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/repo"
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

// renders is a file of JavaScript tests with one test, "renders", that makes n assertions.
func renders(n int) string {
	return "it(\"renders\", () => {\n" + strings.Repeat("  expect(view()).toBeTruthy()\n", n) + "})\n"
}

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
		{"an expect removed from a test of a name another has", map[string]string{"web/sum.test.ts": jsTests + "\nit(\"adds\", () => {\n  expect(sum(0, 0)).toBe(0)\n})\n"},
			map[string]*string{"web/sum.test.ts": text(jsTests + "\nit(\"adds\", () => {\n  sum(0, 0)\n})\n")},
			func(w *Weakened) []string { return w.Fewer }, "web/sum.test.ts: adds (1 → 0)"},
		{"an assertion removed from a test of a name another file has", map[string]string{"web/a.test.ts": renders(3), "web/b.test.ts": renders(2)},
			map[string]*string{"web/b.test.ts": text(renders(1))},
			func(w *Weakened) []string { return w.Fewer }, "web/b.test.ts: renders (2 → 1)"},
		{"an assertion removed after a comment with a parenthesis", map[string]string{"web/sum.test.ts": jsTests},
			map[string]*string{"web/sum.test.ts": text(strings.Replace(jsTests, "    expect(sum(-1, -2)).toBe(-3)\n", "    // 1) negatives\n", 1))},
			func(w *Weakened) []string { return w.Fewer }, "web/sum.test.ts: adds negatives (1 → 0)"},
		{"a test moved with fewer assertions, beside a larger new test", map[string]string{"web/a.test.ts": renders(3)},
			map[string]*string{"web/a.test.ts": text("\n"),
				"web/b.test.ts": text(renders(2) + "\n" + strings.Replace(renders(5), `it("renders"`, `it("draws"`, 1))},
			func(w *Weakened) []string { return w.Fewer }, "web/b.test.ts: renders, from web/a.test.ts (3 → 2)"},
		{"a test split in two that lose an assertion", map[string]string{"web/a.test.ts": renders(3)},
			map[string]*string{"web/a.test.ts": text(strings.Replace(renders(1), `it("renders"`, `it("renders the label"`, 1) + "\n" +
				strings.Replace(renders(1), `it("renders"`, `it("renders the title"`, 1))},
			func(w *Weakened) []string { return w.Removed }, "web/a.test.ts: renders"},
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
		{"a skip in a string", map[string]string{"app_test.go": goTests},
			map[string]*string{"app_test.go": text(goTests + "\nvar marks = []string{\"it.skip(\", \"t.Skip(\"}\n\nconst skipped = `if slow { t.Skip(\"later\") }`\n")}},
		{"two tests renamed", map[string]string{"tests/test_app.py": pyTests},
			map[string]*string{"tests/test_app.py": text(strings.NewReplacer("def test_parse", "def test_parses", "def test_format", "def test_formats").Replace(pyTests))}},
		{"two tests renamed, the one of fewer assertions first", map[string]string{"tests/test_ab.py": "def test_a():\n    assert a()\n\n\ndef test_b():\n    assert b()\n    assert b(1)\n    assert b(2)\n"},
			map[string]*string{"tests/test_ab.py": text("def test_c():\n    assert a()\n\n\ndef test_d():\n    assert b()\n    assert b(1)\n    assert b(2)\n")}},
		{"a test of a name another has, added before it", map[string]string{"web/sum.test.ts": jsTests},
			map[string]*string{"web/sum.test.ts": text(strings.Replace(jsTests, `  it("adds", () => {`, "  it(\"adds\", () => {\n    sum(0, 0)\n  })\n\n  it(\"adds\", () => {", 1))}},
		{"a hook after the last test changed", map[string]string{"web/sum.test.ts": jsTests + "\nafterAll(() => {\n  expect(calls()).toBe(2)\n})\n"},
			map[string]*string{"web/sum.test.ts": text(jsTests)}},
		{"tests of one name in two files, each renamed", map[string]string{"web/a.test.ts": renders(3), "web/b.test.ts": renders(2)},
			map[string]*string{
				"web/a.test.ts": text(strings.Replace(renders(3), `it("renders"`, `it("renders the label"`, 1)),
				"web/b.test.ts": text(strings.Replace(renders(2), `it("renders"`, `it("renders the title"`, 1)),
			}},
		{"a comment and a regular expression with a parenthesis in a test", map[string]string{"web/sum.test.ts": jsTests},
			map[string]*string{"web/sum.test.ts": text(strings.Replace(jsTests, "    expect(sum(1, 2)).toBe(3)\n",
				"    // 1) small numbers\n    /* 2) more ( later */\n    const closes = /\\)$/\n    expect(sum(1, 2)).toBe(3)\n    expect(\"f(1)\").toMatch(closes)\n", 1))}},
		{"a test moved beside one of its name with fewer assertions", map[string]string{"web/a.test.ts": renders(3), "web/b.test.ts": renders(2)},
			map[string]*string{"web/a.test.ts": text("\n"), "web/b.test.ts": text(renders(2) + "\n" + renders(3))}},
		{"a test split in two", map[string]string{"web/a.test.ts": renders(3)},
			map[string]*string{"web/a.test.ts": text(strings.Replace(renders(2), `it("renders"`, `it("renders the label"`, 1) + "\n" +
				strings.Replace(renders(1), `it("renders"`, `it("renders the title"`, 1))}},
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

func TestAPullRequestThatWeakensTestsSaysWhichAndKeepsItsSectionUpToDate(t *testing.T) {
	r := doneReport()
	r.Weakened = &Weakened{Deleted: []string{"web/sum.test.ts"}, Fewer: []string{"app_test.go: TestAdd (2 → 1)"},
		Skips: []string{`app_test.go: t.Skip("flaky")`}}
	task := Task{ID: "ab12", Text: "Add x"}
	f := Factory{Language: func() string { return "español" }}
	body := f.PullRequest(r, task, false).Body
	for _, want := range []string{"## Tests que debilita\n\n- Ficheros de test que borra:\n  - `web/sum.test.ts`\n",
		"- Tests con menos aserciones:\n  - `app_test.go: TestAdd (2 → 1)`\n", "- Tests que salta, o que corre solos:\n  - `" + `app_test.go: t.Skip("flaky")` + "`\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("the body lacks %q:\n%s", want, body)
		}
	}
	if public := f.PullRequest(r, task, true).Body; !strings.Contains(public, "## Tests it weakens\n\n- Test files it deletes:\n  - `web/sum.test.ts`") {
		t.Errorf("the public body lacks the section:\n%s", public)
	}
	// The section is kamar's: the next round writes it anew, and takes it out once the tests are whole again.
	r.Weakened = nil
	p := &editingPublisher{body: "Mine.\n" + body}
	if _, err := f.UpdatePR(context.Background(), r, task, 9, false, p); err != nil {
		t.Fatal(err)
	}
	if b := p.edited.Body; strings.Contains(b, "Tests que debilita") || strings.Contains(b, "TestAdd") || !strings.HasPrefix(b, "Mine.") {
		t.Errorf("after a round that weakens no test:\n%s", b)
	}
	if weakenedSection(nil, english) != "" || weakenedSection(&Weakened{}, english) != "" {
		t.Error("a change that weakens no test has the section")
	}
}

func TestTheReviewerHearsOfTheTestsTheChangeWeakens(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "app_test.go"), []byte(goTests), 0o644)
	git("add", ".")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "kamar/t1")
	os.WriteFile(filepath.Join(dir, "app_test.go"), []byte(strings.Replace(goTests, "func TestSub(t *testing.T) {\n", "func TestSub(t *testing.T) {\n\tt.Skip(\"flaky\")\n", 1)), 0o644)
	git("commit", "-qam", "change")
	w := repo.Worktree{Dir: dir, Base: "main", Branch: "kamar/t1"}
	prompt := weakenedPrompt(context.Background(), w)
	for _, want := range []string{"found that it weakens these tests:\n- skip added: app_test.go: t.Skip(\"flaky\")\n", "one it does not ask for is a blocker"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the reviewer's prompt lacks %q:\n%s", want, prompt)
		}
	}
	git("checkout", "-q", "main")
	git("checkout", "-q", "-b", "kamar/t2")
	if p := weakenedPrompt(context.Background(), repo.Worktree{Dir: dir, Base: "main", Branch: "kamar/t2"}); p != "" {
		t.Errorf("a change that weakens no test: %q", p)
	}
}

func TestTheTestsOfADeletedFileDoNotTakeThePartsOfASplitTest(t *testing.T) {
	split := strings.Replace(renders(2), `it("renders"`, `it("renders the label"`, 1) + "\n" +
		strings.Replace(renders(1), `it("renders"`, `it("renders the title"`, 1)
	w := weakenedBy(t, map[string]string{"web/a.test.ts": renders(3), "web/old.test.ts": strings.Replace(renders(2), `it("renders"`, `it("draws"`, 1)},
		map[string]*string{"web/a.test.ts": text(split), "web/old.test.ts": nil})
	if w == nil || !slices.Equal(w.Deleted, []string{"web/old.test.ts"}) || len(w.Removed)+len(w.Fewer)+len(w.Skips) > 0 {
		t.Errorf("it should find only the file deleted, and found %+v", w)
	}
}

func TestTestsOfOneNameAreComparedEachInItsFile(t *testing.T) {
	goNew := func(n int) string {
		return "package app\n\nfunc TestNew(t *testing.T) {\n" + strings.Repeat("\trequire.NoError(t, check())\n", n) + "}\n"
	}
	pyInit := func(n int) string { return "def test_init():\n" + strings.Repeat("    assert check()\n", n) }
	for _, c := range []struct {
		name  string
		files map[string]string
		edits map[string]*string
		fewer []string
	}{
		{"one file loses what another gains", map[string]string{"web/a.test.ts": renders(3), "web/b.test.ts": renders(3)},
			map[string]*string{"web/a.test.ts": text(renders(1)), "web/b.test.ts": text(renders(5))},
			[]string{"web/a.test.ts: renders (3 → 1)"}},
		{"one Go package loses what another gains", map[string]string{"a/new_test.go": goNew(3), "b/new_test.go": goNew(3)},
			map[string]*string{"a/new_test.go": text(goNew(1)), "b/new_test.go": text(goNew(5))},
			[]string{"a/new_test.go: TestNew (3 → 1)"}},
		{"one Python module loses what another gains", map[string]string{"a/test_new.py": pyInit(3), "b/test_new.py": pyInit(3)},
			map[string]*string{"a/test_new.py": text(pyInit(5)), "b/test_new.py": text(pyInit(1))},
			[]string{"b/test_new.py: test_init (3 → 1)"}},
		{"several files lose", map[string]string{"web/a.test.ts": renders(3), "web/b.test.ts": renders(2), "web/c.test.ts": renders(4)},
			map[string]*string{"web/a.test.ts": text(renders(1)), "web/b.test.ts": text(renders(1)), "web/c.test.ts": text(renders(9))},
			[]string{"web/a.test.ts: renders (3 → 1)", "web/b.test.ts: renders (2 → 1)"}},
		{"one moved whole, and another that loses in its place", map[string]string{"web/a.test.ts": renders(3), "web/b.test.ts": renders(2), "web/c.test.ts": renders(4)},
			map[string]*string{"web/a.test.ts": text("\n"), "web/b.test.ts": text(renders(2) + "\n" + renders(3)), "web/c.test.ts": text(renders(1))},
			[]string{"web/c.test.ts: renders (4 → 1)"}},
		{"one moved that loses, beside one that gains", map[string]string{"web/a.test.ts": renders(3), "web/c.test.ts": renders(1)},
			map[string]*string{"web/a.test.ts": text("\n"), "web/b.test.ts": text(renders(1)), "web/c.test.ts": text(renders(6))},
			[]string{"web/b.test.ts: renders, from web/a.test.ts (3 → 1)"}},
		{"two of one file, the larger of them moved", map[string]string{"web/a.test.ts": renders(3) + "\n" + renders(2)},
			map[string]*string{"web/a.test.ts": text(renders(2)), "web/b.test.ts": text(renders(3))}, nil},
		{"two of one file, the smaller of them moved", map[string]string{"web/a.test.ts": renders(3) + "\n" + renders(2)},
			map[string]*string{"web/a.test.ts": text(renders(3)), "web/b.test.ts": text(renders(2))}, nil},
		{"two of one file in the other order", map[string]string{"web/a.test.ts": renders(3) + "\n" + renders(1)},
			map[string]*string{"web/a.test.ts": text(renders(1) + "\n" + renders(3))}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := weakenedBy(t, c.files, c.edits)
			if w == nil {
				w = &Weakened{}
			}
			if !slices.Equal(w.Fewer, c.fewer) || len(w.Deleted)+len(w.Removed)+len(w.Skips) > 0 {
				t.Errorf("it should find %q, and found %+v", c.fewer, w)
			}
		})
	}
}

func TestASkipTakenOutOfOneFileDoesNotHideOneAddedToAnother(t *testing.T) {
	marked := func(name string, skip bool) string {
		mark := ""
		if skip {
			mark = "@pytest.mark.skip\n"
		}
		return mark + "def " + name + "():\n    assert check()\n"
	}
	java := func(name string, skip bool) string {
		mark := ""
		if skip {
			mark = "  @Disabled\n"
		}
		return "class " + name + " {\n" + mark + "  @Test\n  void checks() { assertTrue(check()); }\n}\n"
	}
	for _, c := range []struct {
		name  string
		files map[string]string
		edits map[string]*string
		skips []string
	}{
		{"taken out of one and added to another", map[string]string{"test_a.py": marked("test_a", true), "test_b.py": marked("test_b", false)},
			map[string]*string{"test_a.py": text(marked("test_a", false)), "test_b.py": text(marked("test_b", true))},
			[]string{"test_b.py: @pytest.mark.skip"}},
		{"gone with its test and added to another", map[string]string{"test_a.py": marked("test_a", true) + marked("test_c", false), "test_b.py": marked("test_b", false)},
			map[string]*string{"test_a.py": text(marked("test_c", false)), "test_b.py": text(marked("test_b", true) + marked("test_d", false))},
			[]string{"test_b.py: @pytest.mark.skip"}},
		{"moved with its test", map[string]string{"test_a.py": marked("test_a", true) + marked("test_c", false), "test_b.py": marked("test_b", false)},
			map[string]*string{"test_a.py": text(marked("test_c", false)), "test_b.py": text(marked("test_b", false) + marked("test_a", true))}, nil},
		{"an it that turns into an xit", map[string]string{"web/a.test.ts": renders(1)},
			map[string]*string{"web/a.test.ts": text("x" + renders(1))}, []string{`web/a.test.ts: xit("renders", () => {`}},
		{"an xit moved", map[string]string{"web/a.test.ts": "x" + renders(1) + jsTests, "web/b.test.ts": "\n"},
			map[string]*string{"web/a.test.ts": text(jsTests), "web/b.test.ts": text("x" + renders(1))}, nil},
		{"moved in Java, whose tests kamar does not read", map[string]string{"ATest.java": java("ATest", true), "BTest.java": java("BTest", false)},
			map[string]*string{"ATest.java": text(java("ATest", false)), "BTest.java": text(java("BTest", true))}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := weakenedBy(t, c.files, c.edits)
			if w == nil {
				w = &Weakened{}
			}
			if !slices.Equal(w.Skips, c.skips) || len(w.Deleted)+len(w.Removed)+len(w.Fewer) > 0 {
				t.Errorf("it should find %q, and found %+v", c.skips, w)
			}
		})
	}
}
