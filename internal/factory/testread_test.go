package factory

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// goBody is a file of Go tests with one test, TestAdd, of that body.
func goBody(body string) string {
	return "package app\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n" + body + "}\n"
}

func TestWeakenedTestsReadsTheCodeOfATestAndNotItsText(t *testing.T) {
	it := func(title, body string) string { return "it(\"" + title + "\", () => {\n" + body + "})\n" }
	each := "it.each([\n  [1, 2],\n  [3, 4], // (\n])(\"adds %i\", (a, b) => {\n  expect(a).toBeTruthy()\n  expect(b).toBeTruthy()\n})\n"
	split := "def test_a(\n    client,\n    db,\n):\n    assert client\n    assert db\n    assert client.db is db\n"
	for _, c := range []struct {
		name, file    string
		before, after string
		want          []string
	}{
		// What is commented out is gone.
		{"a Go assertion commented out", "app_test.go", goBody("\tt.Error(\"a\")\n\tt.Fatal(\"b\")\n"), goBody("\tt.Error(\"a\")\n\t// t.Fatal(\"b\")\n"),
			[]string{"assertions removed: app_test.go: TestAdd (2 → 1)"}},
		{"Go assertions in a block comment", "app_test.go", goBody("\tt.Error(\"a\")\n\tt.Fatal(\"b\")\n"), goBody("\t/*\n\tt.Error(\"a\")\n\tt.Fatal(\"b\")\n\t*/\n"),
			[]string{"assertions removed: app_test.go: TestAdd (2 → 0)"}},
		{"a Python assertion commented out", "test_app.py", "def test_a():\n    self.assertEqual(a(), 1)\n    assert b()\n", "def test_a():\n    # self.assertEqual(a(), 1)\n    assert b()\n",
			[]string{"assertions removed: test_app.py: test_a (2 → 1)"}},
		{"an expect commented out", "app.test.ts", it("x", "  expect(a()).toBe(1)\n  expect(b()).toBe(1)\n"), it("x", "  expect(a()).toBe(1)\n  // expect(b()).toBe(1)\n"),
			[]string{"assertions removed: app.test.ts: x (2 → 1)"}},
		{"an it commented out whole", "app.test.ts", it("x", "  expect(a()).toBe(1)\n") + it("y", "  expect(b()).toBe(1)\n"),
			it("x", "  expect(a()).toBe(1)\n") + "// it(\"y\", () => {\n//   expect(b()).toBe(1)\n// })\n", []string{"test removed: app.test.ts: y"}},
		{"a Go test commented out whole", "app_test.go", goBody("\tt.Error(\"a\")\n") + "\nfunc TestSub(t *testing.T) {\n\tt.Error(\"b\")\n}\n",
			goBody("\tt.Error(\"a\")\n") + "\n/*\nfunc TestSub(t *testing.T) {\n\tt.Error(\"b\")\n}\n*/\n", []string{"test removed: app_test.go: TestSub"}},
		{"a comment added, with an assertion in it", "app_test.go", goBody("\tt.Error(\"a\")\n"), goBody("\t// not t.Fatal(\"a\"): the rest still runs\n\tt.Error(\"a\")\n"), nil},
		{"a skip in a comment and in a text of several lines", "test_app.py", "def test_a():\n    assert a()\n",
			"def test_a():\n    # pytest.skip(\"no\")\n    text = \"\"\"\n@pytest.mark.skip\ndef test_b():\n\"\"\"\n    assert a(text)\n", nil},
		{"a brace at the start of a line of a Go text", "app_test.go", goBody("\tt.Error(\"a\")\n\tt.Fatal(\"b\")\n"),
			goBody("\ttext := `{\n}\n`\n\tt.Error(text)\n\tt.Fatal(\"b\")\n"), nil},
		{"a template with a template in it", "app.test.ts", it("x", "  expect(a()).toBe(1)\n"),
			it("x", "  const s = `(${b ? `)${\")\"}` : \"(\"} it.skip(\"y\") `\n  expect(a(s)).toBe(1)\n"), nil},
		{"an apostrophe in the text of an element", "app.test.tsx", it("x", "  expect(a()).toBe(1)\n") + it("y", "  expect(b()).toBe(1)\n"),
			it("x", "  render(<p>It doesn't</p>)\n  expect(a()).toBe(1)\n") + it("y", "  expect(b()).toBe(1)\n"), nil},
		{"a regular expression returned", "app.test.ts", it("x", "  expect(a()).toBe(1)\n") + it("y", "  expect(b()).toBe(1)\n"),
			it("x", "  const f = () => { return /[/(\"]\\(/ }\n  expect(a(f)).toBe(1)\n") + it("y", "  expect(b()).toBe(1)\n"), nil},

		// A Python signature of several lines.
		{"an assertion removed under a signature of several lines", "test_app.py", split, strings.Replace(split, "    assert db\n", "", 1),
			[]string{"assertions removed: test_app.py: test_a (3 → 2)"}},
		{"a signature split in several lines", "test_app.py", "def test_a(client):\n    assert client\n    assert db\n    assert client.db is db\n", split, nil},
		{"a test after one of a signature of several lines", "test_app.py", split + "\n\ndef helper():\n    assert True\n", split, nil},
		{"an assertion removed after a function inside a test", "test_app.py", "def test_a():\n    def test_b():\n        assert b()\n\n    assert a()\n    assert c()\n",
			"def test_a():\n    def test_b():\n        assert b()\n\n    assert a()\n", []string{"assertions removed: test_app.py: test_a (3 → 2)"}},
		{"an assertion removed after a line that goes on at the margin", "test_app.py", "def test_a():\n    text = \\\n\"\"\"\\\nx\n\"\"\"\n    assert a(text)\n    assert b(text)\n",
			"def test_a():\n    text = \\\n\"\"\"\\\nx\n\"\"\"\n    assert a(text)\n", []string{"assertions removed: test_app.py: test_a (2 → 1)"}},
		{"an assertion that is a function of its own removed", "test_app.py", "def test_a():\n    assert_equal(a(), 1)\n    np.testing.assert_(b())\n",
			"def test_a():\n    assert_equal(a(), 1)\n", []string{"assertions removed: test_app.py: test_a (2 → 1)"}},

		// What Go asserts.
		{"err.Error() changed for errors.Is", "app_test.go", goBody("\tif err == nil || err.Error() != \"x\" {\n\t\tt.Fatal(err)\n\t}\n"),
			goBody("\tif !errors.Is(err, errX) {\n\t\tt.Fatal(err)\n\t}\n"), nil},
		{"http.Error and log.Fatal taken out", "app_test.go", goBody("\thttp.Error(w, \"x\", 500)\n\tlog.Fatal(err)\n\tt.Fatal(err)\n"), goBody("\tt.Fatal(err)\n"), nil},
		{"an assertion removed from a subtest with a name of its own", "app_test.go",
			goBody("\tt.Run(\"x\", func(sub *testing.T) {\n\t\tsub.Error(\"a\")\n\t\tsub.Fatal(\"b\")\n\t})\n"), goBody("\tt.Run(\"x\", func(sub *testing.T) {\n\t\tsub.Error(\"a\")\n\t})\n"),
			[]string{"assertions removed: app_test.go: TestAdd (2 → 1)"}},
		{"an assertion removed from those of require.New", "app_test.go", goBody("\tr := require.New(t)\n\tr.NoError(err)\n\tr.Equal(1, a)\n"), goBody("\tr := require.New(t)\n\tr.NoError(err)\n"),
			[]string{"assertions removed: app_test.go: TestAdd (2 → 1)"}},
		{"require changed for require.New", "app_test.go", goBody("\trequire.NoError(t, err)\n\trequire.Equal(t, 1, a)\n"), goBody("\tr := require.New(t)\n\tr.NoError(err)\n\tr.Equal(1, a)\n"), nil},
		{"the output of an example taken out", "app_test.go", "package app\n\nfunc ExampleAdd() {\n\tfmt.Println(add(1, 2))\n\t// Output: 3\n}\n", "package app\n\nfunc ExampleAdd() {\n\tfmt.Println(add(1, 2))\n}\n",
			[]string{"assertions removed: app_test.go: ExampleAdd (1 → 0)"}},

		// The tables of JavaScript.
		{"an expect removed from an it.each", "app.test.ts", each, strings.Replace(each, "  expect(b).toBeTruthy()\n", "", 1), []string{"assertions removed: app.test.ts: adds %i (2 → 1)"}},
		{"an expect removed from a test.each of a template", "app.test.ts", "test.each`\n  a    | b\n  ${1} | ${2}\n`(\"adds $a\", ({ a, b }) => {\n  expect(a).toBe(1)\n  expect(b).toBe(2)\n})\n",
			"test.each`\n  a    | b\n  ${1} | ${2}\n`(\"adds $a\", ({ a, b }) => {\n  expect(a).toBe(1)\n})\n", []string{"assertions removed: app.test.ts: adds $a (2 → 1)"}},
		{"an it.each deleted", "app.test.ts", it("x", "  expect(a()).toBe(1)\n") + each, it("x", "  expect(a()).toBe(1)\n"), []string{"test removed: app.test.ts: adds %i"}},
		{"an it.each of a type deleted", "app.test.ts", it("x", "  expect(a()).toBe(1)\n") + strings.Replace(each, "it.each(", "it.each<[number, (n: number) => void]>(", 1),
			it("x", "  expect(a()).toBe(1)\n"), []string{"test removed: app.test.ts: adds %i"}},
		{"several it joined in an it.each", "app.test.ts", it("one", "  expect(a(1)).toBe(1)\n") + it("two", "  expect(a(2)).toBe(2)\n") + it("three", "  expect(a(3)).toBe(3)\n"),
			"it.each([1, 2, 3])(\"%i\", (n) => {\n  expect(a(n)).toBe(n)\n})\n", nil},
		{"several Python tests joined in one of parameters", "test_app.py", "def test_a():\n    assert f(1)\n\n\ndef test_b():\n    assert f(2)\n",
			"import pytest\n\n\n@pytest.mark.parametrize(\n    \"n\",\n    [1, 2],\n)\ndef test_f(n):\n    assert f(n)\n", nil},
		{"several Go tests joined in a table", "app_test.go", goBody("\tt.Error(\"a\")\n") + "\nfunc TestSub(t *testing.T) {\n\tt.Error(\"b\")\n}\n",
			"package app\n\nimport \"testing\"\n\nfunc TestAll(t *testing.T) {\n\tfor _, c := range cases {\n\t\tt.Run(c.name, func(t *testing.T) {\n\t\t\tt.Error(\"a\")\n\t\t})\n\t}\n}\n", nil},
		{"a test joined in a table that asserts less", "app.test.ts", it("one", "  expect(a(1)).toBe(1)\n  expect(b(1)).toBe(1)\n"),
			"it.each([1, 2, 3])(\"%i\", (n) => {\n  expect(a(n)).toBe(n)\n})\n", []string{"test removed: app.test.ts: one"}},
		{"an expect removed from a test named by an expression", "app.test.ts", "it(c.name, () => {\n  expect(a(c)).toBe(1)\n  expect(b(c)).toBe(1)\n})\n",
			"it(c.name, () => {\n  expect(a(c)).toBe(1)\n})\n", []string{"assertions removed: app.test.ts: c.name (2 → 1)"}},
		{"expect.objectContaining taken out of an expect", "app.test.ts", it("x", "  expect(a()).toEqual(\n    expect.objectContaining({ b: expect.any(String) }),\n  )\n"), it("x", "  expect(a()).toEqual({ b: \"c\" })\n"), nil},

		// The skips that are no decorator nor a call of their own.
		{"a pytestmark that skips a module", "test_app.py", "import pytest\n\n\ndef test_a():\n    assert a()\n", "import pytest\n\npytestmark = pytest.mark.skip(reason=\"later\")\n\n\ndef test_a():\n    assert a()\n",
			[]string{`skip added: test_app.py: pytestmark = pytest.mark.skip(reason="later")`}},
		{"a pytestmark of several marks", "test_app.py", "def test_a():\n    assert a()\n", "pytestmark = [pytest.mark.db, pytest.mark.skipif(True, reason=\"x\")]\n\n\ndef test_a():\n    assert a()\n",
			[]string{`skip added: test_app.py: pytestmark = [pytest.mark.db, pytest.mark.skipif(True, reason="x")]`}},
		{"a case of parameters skipped", "test_app.py", "@pytest.mark.parametrize(\"n\", [1, 2])\ndef test_a(n):\n    assert n\n",
			"@pytest.mark.parametrize(\"n\", [1, pytest.param(2, marks=pytest.mark.xfail)])\ndef test_a(n):\n    assert n\n",
			[]string{`skip added: test_app.py: @pytest.mark.parametrize("n", [1, pytest.param(2, marks=pytest.mark.xfail)])`}},
		{"an it.skipIf", "app.test.ts", it("x", "  expect(a()).toBe(1)\n"), strings.Replace(it("x", "  expect(a()).toBe(1)\n"), "it(", "it.skipIf(process.env.CI)(", 1),
			[]string{`skip added: app.test.ts: it.skipIf(process.env.CI)("x", () => {`}},
		{"a describe.skipIf", "app.test.ts", "describe(\"d\", () => {\n" + it("x", "  expect(a()).toBe(1)\n") + "})\n", "describe.skipIf(ci)(\"d\", () => {\n" + it("x", "  expect(a()).toBe(1)\n") + "})\n",
			[]string{`skip added: app.test.ts: describe.skipIf(ci)("d", () => {`}},
		{"an it.runIf", "app.test.ts", it("x", "  expect(a()).toBe(1)\n"), strings.Replace(it("x", "  expect(a()).toBe(1)\n"), "it(", "it.runIf(linux)(", 1),
			[]string{`skip added: app.test.ts: it.runIf(linux)("x", () => {`}},
		{"a test.fixme", "app.spec.ts", "test(\"x\", () => {\n  expect(a()).toBe(1)\n})\n", "test.fixme(\"x\", () => {\n  expect(a()).toBe(1)\n})\n",
			[]string{`skip added: app.spec.ts: test.fixme("x", () => {`}},
		{"a Java test disabled on a system", "AppTest.java", "class AppTest {\n  @Test\n  void a() {}\n}\n", "class AppTest {\n  @DisabledOnOs(OS.MAC)\n  @Test\n  void a() {}\n}\n",
			[]string{"skip added: AppTest.java: @DisabledOnOs(OS.MAC)"}},
		{"a call of a function named fit", "app.test.ts", it("x", "  expect(a()).toBe(1)\n"), it("x", "  fit(box, 2)\n  expect(a()).toBe(1)\n"), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := weakenedBy(t, map[string]string{c.file: c.before}, map[string]*string{c.file: text(c.after)}).Lines()
			if !slices.Equal(got, c.want) {
				t.Errorf("it found %q, not %q", got, c.want)
			}
		})
	}
}

func TestAListOfWeakenedTestsCutShortSaysHowManyItLeavesOut(t *testing.T) {
	var before, after strings.Builder
	for i := range maxListed + 5 {
		fmt.Fprintf(&before, "def test_%02d():\n    assert a()\n    assert b()\n\n\n", i)
		fmt.Fprintf(&after, "def test_%02d():\n    assert a()\n\n\n", i)
	}
	w := weakenedBy(t, map[string]string{"test_app.py": before.String()}, map[string]*string{"test_app.py": text(after.String())})
	lines := w.Lines()
	if len(lines) != maxListed+1 || lines[maxListed] != "assertions removed: 5 more, not listed" {
		t.Errorf("the lines a reviewer reads end in %q", lines[len(lines)-1])
	}
	r := doneReport()
	r.Weakened = w
	f := Factory{Language: func() string { return "español" }}
	if body := f.PullRequest(r, Task{ID: "ab12", Text: "x"}, false).Body; !strings.Contains(body, "test_19 (2 → 1)`\n  - y 5 más\n") {
		t.Errorf("the pull request does not say how many it leaves out:\n%s", body)
	}
	if body := f.PullRequest(r, Task{ID: "ab12", Text: "x"}, true).Body; !strings.Contains(body, "test_19 (2 → 1)`\n  - and 5 more\n") {
		t.Errorf("the public pull request does not say how many it leaves out:\n%s", body)
	}
}

func TestATextThatNeverEndsIsReadInTime(t *testing.T) {
	deep := strings.Repeat("`${", 50000)
	done := make(chan struct{})
	go func() {
		defer close(done)
		weakenedIn([]testChange{{Old: "a.test.ts", New: "a.test.ts", Before: deep, After: deep + "it(\"x\", () => {"}})
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("reading a text that never ends takes too long")
	}
}

func TestATableTakesInOnlyTheTestsItHasCasesFor(t *testing.T) {
	it := func(title string, n int) string {
		return "it(\"" + title + "\", () => {\n" + strings.Repeat("  expect(a()).toBe(1)\n", n) + "})\n"
	}
	each := func(table, title string, n int) string {
		return strings.Replace(it(title, n), "it(", "it.each("+table+")(", 1)
	}
	goTest := func(name string) string { return "\nfunc " + name + "(t *testing.T) {\n\tt.Error(\"a\")\n}\n" }
	goTwo := "package app\n" + goTest("TestAdd") + goTest("TestSub")
	goRuns := func(over, run string) string {
		return "package app\n\nfunc TestAll(t *testing.T) {\n" + over + "\t\t" + run + "\n\t\tt.Error(\"a\")\n\t}\n}\n"
	}
	pyTwo := "def test_a():\n    assert f(1)\n\n\ndef test_b():\n    assert f(2)\n"
	pyTable := func(cases string) string {
		return "@pytest.mark.parametrize(\"n\", " + cases + ")\ndef test_f(n):\n    assert f(n)\n"
	}
	for _, c := range []struct {
		name, file    string
		before, after string
		want          []string
	}{
		{"a table renamed and a test deleted", "app.test.ts", each("[1, 2]", "adds %i", 2) + it("rejects text", 1), each("[1, 2]", "adds the number %i", 2),
			[]string{"test removed: app.test.ts: rejects text"}},
		{"a table renamed that asserts less and a test deleted", "app.test.ts", each("[1, 2]", "adds %i", 2) + it("rejects text", 1), each("[1, 2]", "adds the number %i", 1),
			[]string{"test removed: app.test.ts: rejects text", "test removed: app.test.ts: adds %i"}},
		{"a Python table renamed and a test deleted", "test_app.py", pyTable("[1, 2]") + "\n\ndef test_b():\n    assert b()\n", strings.Replace(pyTable("[1, 2]"), "test_f", "test_g", 1),
			[]string{"test removed: test_app.py: test_b"}},
		{"a table renamed and another added for two tests", "app.test.ts", each("[1, 2]", "adds %i", 1) + it("one", 1) + it("two", 1), each("[1, 2]", "adds the number %i", 1) + each("[1, 2]", "says %i", 1), nil},
		{"more tests than cases", "app.test.ts", it("one", 1) + it("two", 1) + it("three", 1), each("[[1, 2], [3, 4]]", "%i", 1), []string{"test removed: app.test.ts: two"}},
		{"as many tests as the rows of a template", "app.test.ts", it("one", 1) + it("two", 1), strings.Replace(it("$a", 1), "it(", "it.each`\n  a\n  ${1}\n  ${2}\n`(", 1), nil},
		{"more tests than the rows of a template", "app.test.ts", it("one", 1) + it("two", 1), strings.Replace(it("$a", 1), "it(", "it.each`\n  a\n  ${1}\n`(", 1), []string{"test removed: app.test.ts: two"}},
		{"more tests than the cases of a named list", "app.test.ts", it("one", 1) + it("three", 1) + it("two", 1), "const cases: [number, number][] = [\n  [1, 2],\n  [3, 4],\n]\n" + each("cases", "%i", 1),
			[]string{"test removed: app.test.ts: two"}},
		{"a list that cannot be counted", "app.test.ts", it("one", 1) + it("three", 1) + it("two", 1), each("[...cases, 1]", "%i", 1), nil},
		{"a named list that something is done to", "app.test.ts", it("one", 1) + it("two", 1), "const cases = [1]\n" + each("cases.flatMap((n) => [n, -n])", "%i", 1), nil},
		{"an empty table", "app.test.ts", it("one", 1) + it("two", 1), each("[]", "%i", 1), []string{"test removed: app.test.ts: two"}},
		{"more Python tests than cases", "test_app.py", pyTwo, pyTable("[1]"), []string{"test removed: test_app.py: test_b"}},
		{"Python cases in a named list", "test_app.py", pyTwo, "CASES = [\n    1,\n    2,\n]\n\n\n" + pyTable("CASES"), nil},
		{"Python cases that are functions", "test_app.py", pyTwo, pyTable("[lambda x, y: x]"), nil},
		{"Python cases made by a comprehension", "test_app.py", pyTwo, pyTable("[n for n in range(2)]"), nil},

		// What a table is in Go.
		{"a loop beside a command that runs", "app_test.go", goTwo, "package app\n\nfunc TestAll(t *testing.T) {\n\tfor _, c := range cases {\n\t\tuse(c)\n\t}\n\tcmd.Run()\n\tt.Error(\"a\")\n}\n",
			[]string{"test removed: app_test.go: TestSub"}},
		{"a loop that runs a command", "app_test.go", goTwo, goRuns("\tfor _, c := range []int{1, 2} {\n", "e.Run(ctx, c)"), []string{"test removed: app_test.go: TestSub"}},
		{"a loop beside a subtest", "app_test.go", goTwo, "package app\n\nfunc TestAll(t *testing.T) {\n\tfor range 2 {\n\t\tuse()\n\t}\n\tt.Run(\"a\", func(t *testing.T) { t.Error(\"a\") })\n}\n",
			[]string{"test removed: app_test.go: TestSub"}},
		{"as many Go tests as cases", "app_test.go", goTwo, goRuns("\tfor _, c := range []struct {\n\t\tname string\n\t\tfn   func(a, b int) int\n\t}{\n\t\t{\"a\", add},\n\t\t{\"b\", sub},\n\t} {\n", "t.Run(c.name, nil)"), nil},
		{"more Go tests than cases", "app_test.go", goTwo, goRuns("\tfor _, c := range []struct{ name string }{{\"a\"}} {\n", "t.Run(c.name, nil)"), []string{"test removed: app_test.go: TestSub"}},
		{"as many Go tests as functions of two results", "app_test.go", goTwo, goRuns("\tfor name, fn := range map[string]func(a, b int) (int, error){\n\t\t\"a\": add,\n\t\t\"b\": sub,\n\t} {\n", "t.Run(name, fn)"), nil},
		{"more Go tests than the cases of a named map", "app_test.go", goTwo, goRuns("\tcases := map[string]int{\"a\": 1}\n\tfor name := range cases {\n", "t.Run(name, nil)"),
			[]string{"test removed: app_test.go: TestSub"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := weakenedBy(t, map[string]string{c.file: c.before}, map[string]*string{c.file: text(c.after)}).Lines()
			slices.Sort(got)
			want := slices.Sorted(slices.Values(c.want))
			if !slices.Equal(got, want) {
				t.Errorf("it found %q, not %q", got, want)
			}
		})
	}
}

func TestASkipIsNewByItsTestAndItsMarkNotByItsText(t *testing.T) {
	goTests := func(a, b string) string {
		return "package app\n\nfunc TestA(t *testing.T) {\n" + a + "\tt.Error(\"a\")\n}\n\nfunc TestB(t *testing.T) {\n" + b + "\tt.Error(\"b\")\n}\n"
	}
	it := func(call, title string) string {
		return call + "(\"" + title + "\", () => {\n  expect(a()).toBe(1)\n})\n"
	}
	param := func(cases string) string {
		return "@pytest.mark.parametrize(\"n\", [" + cases + "])\ndef test_a(n):\n    assert n\n"
	}
	for _, c := range []struct {
		name, file    string
		before, after string
		want          []string
	}{
		{"an it.skipIf renamed", "app.test.ts", it("it.skipIf(ci)", "x"), it("it.skipIf(ci)", "y"), nil},
		{"an it.skip renamed", "app.test.ts", it("it.skip", "x"), it("it.skip", "y"), nil},
		{"a describe.skip renamed", "app.test.ts", "describe.skip(\"d\", () => {\n" + it("it", "x") + "})\n", "describe.skip(\"e\", () => {\n" + it("it", "x") + "})\n", nil},
		{"an xit written as it.skip", "app.test.ts", it("xit", "x"), it("it.skip", "x"), nil},
		{"a t.Skip of another text", "app_test.go", goTests("\tt.Skip(\"flaky\")\n", ""), goTests("\tt.Skipf(\"flaky on %s\", os)\n", ""), nil},
		{"a skip in a test renamed, of another text", "app_test.go", goTests("\tt.Skip(\"flaky\")\n", ""), strings.Replace(goTests("\tt.Skip(\"slow\")\n", ""), "TestA", "TestC", 1), nil},
		{"a skip taken to a helper", "app_test.go", goTests("\tt.Skip(\"no git\")\n", ""), goTests("\tneedGit(t)\n", "") + "\nfunc needGit(t *testing.T) {\n\tt.Skip(\"no git\")\n}\n", nil},
		{"a case added beside a skipped one", "test_app.py", param("1, pytest.param(2, marks=pytest.mark.skip)"), param("1, pytest.param(2, marks=pytest.mark.skip), 3"), nil},
		{"a reason changed", "test_app.py", "@pytest.mark.skip(reason=\"a\")\ndef test_a():\n    assert a()\n", "@pytest.mark.skip(reason=\"b\")\ndef test_a():\n    assert a()\n", nil},

		{"a second case skipped", "test_app.py", param("1, pytest.param(2, marks=pytest.mark.skip)"), param("pytest.param(1, marks=pytest.mark.skip), pytest.param(2, marks=pytest.mark.skip)"),
			[]string{`skip added: test_app.py: @pytest.mark.parametrize("n", [pytest.param(1, marks=pytest.mark.skip), pytest.param(2, marks=pytest.mark.skip)])`}},
		{"a skipif made a skip", "test_app.py", "@pytest.mark.skipif(ci, reason=\"a\")\ndef test_a():\n    assert a()\n", "@pytest.mark.skip(reason=\"a\")\ndef test_a():\n    assert a()\n",
			[]string{`skip added: test_app.py: @pytest.mark.skip(reason="a")`}},
		{"an it.skipIf made an it.skip", "app.test.ts", it("it.skipIf(ci)", "x"), it("it.skip", "x"), []string{`skip added: app.test.ts: it.skip("x", () => {`}},
		{"a skip taken from one test to another", "app_test.go", goTests("\tt.Skip(\"flaky\")\n", ""), goTests("", "\tt.Skip(\"flaky\")\n"), []string{`skip added: app_test.go: t.Skip("flaky")`}},
		{"a decorator taken from one test to another", "test_app.py", "@pytest.mark.skip\ndef test_a():\n    assert a()\n\n\ndef test_b():\n    assert b()\n", "def test_a():\n    assert a()\n\n\n@pytest.mark.skip\ndef test_b():\n    assert b()\n",
			[]string{"skip added: test_app.py: @pytest.mark.skip"}},
		{"a skip of another text in another test", "app_test.go", goTests("\tt.Skip(\"flaky\")\n", ""), goTests("", "\tt.Skip(\"slow\")\n"), []string{`skip added: app_test.go: t.Skip("slow")`}},
		{"a skip taken from one test to another, beside a helper that skips", "app_test.go", goTests("\tt.Skip(\"flaky\")\n", "") + "\nfunc skip(t *testing.T) {\n\tt.Skip(\"flaky\")\n}\n",
			goTests("", "\tt.Skip(\"flaky\")\n") + "\nfunc skip(t *testing.T) {\n\tt.Skip(\"flaky\")\n}\n", []string{`skip added: app_test.go: t.Skip("flaky")`}},
		{"a second skip in a test", "app_test.go", goTests("\tt.Skip(\"flaky\")\n", ""), goTests("\tt.Skip(\"flaky\")\n\tt.Skip(\"slow\")\n", ""), []string{`skip added: app_test.go: t.Skip("slow")`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := weakenedBy(t, map[string]string{c.file: c.before}, map[string]*string{c.file: text(c.after)}).Lines()
			if !slices.Equal(got, c.want) {
				t.Errorf("it found %q, not %q", got, c.want)
			}
		})
	}
}

func TestASkipIsOfWhatItSkips(t *testing.T) {
	it := func(call, title string) string {
		return call + "(\"" + title + "\", () => {\n  expect(a()).toBe(1)\n})\n"
	}
	group := func(call, title, body string) string { return call + "(\"" + title + "\", () => {\n" + body + "})\n" }
	groups := func(a, b string) string { return group(a, "a", it("it", "x")) + group(b, "b", it("it", "x")) }
	class := func(name, mark, inside string) string {
		return mark + "class Test" + name + ":\n" + inside + "    def test_x(self):\n        assert x()\n\n\n"
	}
	goFile := func(test, helper string) string {
		return "package app\n\nfunc TestA(t *testing.T) {\n" + test + "\tt.Error(\"a\")\n}\n\nfunc need(t *testing.T) {\n" + helper + "}\n"
	}
	runs := func(a, b string) string {
		return "package app\n\nfunc TestA(t *testing.T) {\n\tt.Run(\"a\", func(t *testing.T) {\n" + a + "\t\tt.Error(\"a\")\n\t})\n\tt.Run(\"b\", func(t *testing.T) {\n" + b + "\t\tt.Error(\"b\")\n\t})\n}\n"
	}
	java := func(a, b string) string {
		return "class AppTest {\n" + a + "  @Test\n  void a() {}\n\n" + b + "  @Test\n  void b() {}\n}\n"
	}
	py := func(body string) string { return "def test_a():\n" + body + "    assert a()\n" }
	for _, c := range []struct {
		name, file    string
		before, after string
		want          []string
	}{
		{"from a describe to another", "app.test.ts", groups("describe.skip", "describe"), groups("describe", "describe.skip"), []string{`skip added: app.test.ts: describe.skip("b", () => {`}},
		{"from a test.describe to another", "app.spec.ts", groups("test.describe.skip", "test.describe"), groups("test.describe", "test.describe.skip"), []string{`skip added: app.spec.ts: test.describe.skip("b", () => {`}},
		{"from an it.describe to another", "app.spec.ts", groups("it.describe.skip", "it.describe"), groups("it.describe", "it.describe.skip"), []string{`skip added: app.spec.ts: it.describe.skip("b", () => {`}},
		{"from a test to its test.describe", "app.spec.ts", group("test.describe", "a", it("test.skip", "x")+it("test", "y")), group("test.describe.skip", "a", it("test", "x")+it("test", "y")),
			[]string{`skip added: app.spec.ts: test.describe.skip("a", () => {`}},
		{"from a test to one of its name in another describe", "app.test.ts", group("describe", "a", it("it.skip", "x")) + group("describe", "b", it("it", "x")), group("describe", "a", it("it", "x")) + group("describe", "b", it("it.skip", "x")),
			[]string{`skip added: app.test.ts: it.skip("x", () => {`}},
		{"from a class to another", "test_app.py", class("A", "@pytest.mark.skip(reason=\"a\")\n", "") + class("B", "", ""), class("A", "", "") + class("B", "@pytest.mark.skip(reason=\"b\")\n", ""),
			[]string{`skip added: test_app.py: @pytest.mark.skip(reason="b")`}},
		{"from the setup of a class to that of another", "test_app.py", class("A", "", "    def setUp(self):\n        self.skipTest(\"a\")\n\n") + class("B", "", "    def setUp(self):\n        pass\n\n"),
			class("A", "", "    def setUp(self):\n        pass\n\n") + class("B", "", "    def setUp(self):\n        self.skipTest(\"a\")\n\n"), []string{`skip added: test_app.py: self.skipTest("a")`}},
		{"from a helper to a test, another", "app_test.go", goFile("", "\tt.Skip(\"no git\")\n"), goFile("\tt.Skip(\"flaky\")\n", ""), []string{`skip added: app_test.go: t.Skip("flaky")`}},
		{"from a helper to another", "app_test.go", goFile("", "\tt.Skip(\"no git\")\n") + "\nfunc open(t *testing.T) {\n\tuse(t)\n}\n", goFile("", "") + "\nfunc open(t *testing.T) {\n\tt.Skip(\"no git\")\n\tuse(t)\n}\n",
			[]string{`skip added: app_test.go: t.Skip("no git")`}},
		{"from a subtest to another", "app_test.go", runs("\t\tt.Skip(\"flaky\")\n", ""), runs("", "\t\tt.Skip(\"flaky\")\n"), []string{`skip added: app_test.go: t.Skip("flaky")`}},
		{"from a method of Java to another", "AppTest.java", java("  @Disabled\n", ""), java("", "  @Disabled\n"), []string{"skip added: AppTest.java: @Disabled"}},

		{"in a describe renamed", "app.test.ts", groups("describe.skip", "describe"), strings.Replace(groups("describe.skip", "describe"), `"a"`, `"c"`, 1), nil},
		{"in a test of a describe renamed", "app.test.ts", group("describe", "a", it("it.skip", "x")), group("describe", "b", it("it.skip", "x")), nil},
		{"in a class renamed, of another text", "test_app.py", class("A", "@pytest.mark.skip(reason=\"a\")\n", ""), class("C", "@pytest.mark.skip(reason=\"c\")\n", ""), nil},
		{"in a helper renamed", "app_test.go", goFile("", "\tt.Skip(\"no git\")\n"), strings.Replace(goFile("", "\tt.Skip(\"no git\")\n"), "func need", "func needGit", 1), nil},
		{"from a helper to its test", "app_test.go", goFile("", "\tt.Skip(\"no git\")\n"), goFile("\tt.Skip(\"no git\")\n", ""), nil},
		{"from a class to a test of it", "test_app.py", class("A", "@pytest.mark.skip\n", ""), class("A", "", "    @pytest.mark.skip\n"), nil},
		{"from a module to a test of it", "test_app.py", "pytestmark = pytest.mark.skip\n\n\n" + py("") + "\n\n" + strings.Replace(py(""), "test_a", "test_b", 1), "@pytest.mark.skip\n" + py("") + "\n\n" + strings.Replace(py(""), "test_a", "test_b", 1), nil},
		{"from a describe to the tests of it", "app.test.ts", group("describe.skip", "a", it("it", "x")+it("it", "y")+it("it", "z")), group("describe", "a", it("it.skip", "x")+it("it.skip", "y")+it("it", "z")), nil},
		{"from a describe.only to a test of it", "app.test.ts", group("describe.only", "a", it("it", "x")+it("it", "y")), group("describe", "a", it("it.only", "x")+it("it", "y")), []string{`skip added: app.test.ts: it.only("x", () => {`}},

		// With a condition or with none.
		{"a condition taken out in Go", "app_test.go", goFile("\tif testing.Short() {\n\t\tt.Skip(\"slow\")\n\t}\n", ""), goFile("\tt.Skip(\"broken\")\n", ""), []string{`skip added: app_test.go: t.Skip("broken")`}},
		{"a condition taken out in a helper", "app_test.go", goFile("", "\tif !git {\n\t\tt.Skip(\"no git\")\n\t}\n"), goFile("", "\tt.Skip(\"no git\")\n"), []string{`skip added: app_test.go: t.Skip("no git")`}},
		{"a condition taken out in a subtest", "app_test.go", runs("\t\tif testing.Short() {\n\t\t\tt.Skip(\"slow\")\n\t\t}\n", ""), runs("\t\tt.Skip(\"slow\")\n", ""), []string{`skip added: app_test.go: t.Skip("slow")`}},
		{"a condition taken out in Python", "test_app.py", py("    if slow:\n        pytest.skip(\"slow\")\n"), py("    pytest.skip(\"slow\")\n"), []string{`skip added: test_app.py: pytest.skip("slow")`}},
		{"a condition in the same line taken out in Python", "test_app.py", py("    if slow: pytest.skip(\"slow\")\n"), py("    pytest.skip(\"slow\")\n"), []string{`skip added: test_app.py: pytest.skip("slow")`}},
		{"a condition taken out in Playwright", "app.spec.ts", "test(\"x\", async ({ page }) => {\n  test.skip(isMobile, \"small\")\n  expect(a()).toBe(1)\n})\n", "test(\"x\", async ({ page }) => {\n  test.skip()\n  expect(a()).toBe(1)\n})\n",
			[]string{"skip added: app.spec.ts: test.skip()"}},
		{"a condition made true in Playwright", "app.spec.ts", "test(\"x\", async ({ page }) => {\n  test.skip(isMobile, \"small\")\n  expect(a()).toBe(1)\n})\n", "test(\"x\", async ({ page }) => {\n  test.skip(true, \"small\")\n  expect(a()).toBe(1)\n})\n",
			[]string{`skip added: app.spec.ts: test.skip(true, "small")`}},
		{"a condition taken out in Mocha", "app.test.js", "it(\"x\", function () {\n  if (ci) this.skip()\n  expect(a()).toBe(1)\n})\n", "it(\"x\", function () {\n  this.skip()\n  expect(a()).toBe(1)\n})\n",
			[]string{"skip added: app.test.js: this.skip()"}},
		{"a condition made true in Vitest", "app.test.ts", it("it.skipIf(ci)", "x"), it("it.skipIf(true)", "x"), []string{`skip added: app.test.ts: it.skipIf(true)("x", () => {`}},
		{"a condition taken out of an xfail", "test_app.py", "@pytest.mark.xfail(windows, reason=\"a\")\n" + py(""), "@pytest.mark.xfail(reason=\"a\")\n" + py(""), []string{`skip added: test_app.py: @pytest.mark.xfail(reason="a")`}},
		{"from a case to the whole test", "test_app.py", "@pytest.mark.parametrize(\"n\", [1, pytest.param(2, marks=pytest.mark.skip)])\n" + py(""), "@pytest.mark.skip\n@pytest.mark.parametrize(\"n\", [1, 2])\n" + py(""), []string{"skip added: test_app.py: @pytest.mark.skip"}},
		{"a skip of Playwright taken out", "app.spec.ts", "test(\"x\", async ({ page }) => {\n  test.skip(isMobile, \"small\")\n  expect(a()).toBe(1)\n})\n", "test(\"x\", async ({ page }) => {\n  expect(a()).toBe(1)\n})\n", nil},
		{"a condition put in Go", "app_test.go", goFile("\tt.Skip(\"slow\")\n", ""), goFile("\tif testing.Short() {\n\t\tt.Skip(\"slow\")\n\t}\n", ""), nil},
		{"an it.skip made an it.skipIf", "app.test.ts", it("it.skip", "x"), it("it.skipIf(ci)", "x"), nil},
		{"a skip made a skipif", "test_app.py", "@pytest.mark.skip\n" + py(""), "@pytest.mark.skipif(ci, reason=\"a\")\n" + py(""), nil},
		{"a condition changed for another", "app_test.go", goFile("\tif testing.Short() {\n\t\tt.Skip(\"slow\")\n\t}\n", ""), goFile("\tif raceEnabled {\n\t\tt.Skip(\"slow with the race detector\")\n\t}\n", ""), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := weakenedBy(t, map[string]string{c.file: c.before}, map[string]*string{c.file: text(c.after)}).Lines()
			if !slices.Equal(got, c.want) {
				t.Errorf("it found %q, not %q", got, c.want)
			}
		})
	}
}

func TestASkipWithANameIsOfTheTestsThatTakeIt(t *testing.T) {
	// py has the tests a, b and c, each after its mark.
	py := func(top, a, b, c string) string {
		out := "import pytest\n\n" + top + "\n\n"
		for i, mark := range []string{a, b, c} {
			name := string(rune('a' + i))
			out += mark + "def test_" + name + "():\n    assert " + name + "()\n\n\n"
		}
		return out
	}
	it := func(call, title string) string {
		return call + "(\"" + title + "\", () => {\n  expect(a()).toBe(1)\n})\n"
	}
	group := func(call, body string) string { return call + "(\"g\", () => {\n" + body + "})\n" }
	class := func(mark, a, b string) string {
		return mark + "class TestA:\n" + a + "    def test_a(self):\n        assert a()\n\n" + b + "    def test_b(self):\n        assert b()\n"
	}
	const skipif, skip = "@pytest.mark.skipif(win, reason=\"posix\")\n", "@pytest.mark.skip\n"
	const nowin = "nowin = pytest.mark.skipif(win, reason=\"posix\")\n"
	const itDb, describeDb = "const itDb = db ? it : it.skip\n", "const describeDb = db ? describe : describe.skip\n"
	for _, c := range []struct {
		name, file    string
		before, after string
		want          []string
	}{
		{"given a name", "test_app.py", py("", skipif, skipif, ""), py(nowin, "@nowin\n", "@nowin\n", ""), nil},
		{"given a name in several lines", "test_app.py", py("", skipif, skipif, ""), py("nowin = pytest.mark.skipif(\n    win,\n    reason=\"posix\",\n)\n", "@nowin\n", "@nowin\n", ""), nil},
		{"given a name and a test more", "test_app.py", py("", skipif, skipif, ""), py(nowin, "@nowin\n", "@nowin\n", "@nowin\n"), []string{"skip added: test_app.py: @nowin"}},
		{"taken from its name to its tests", "test_app.py", py(nowin, "@nowin\n", "@nowin\n", ""), py("", skipif, skipif, ""), nil},
		{"with a name, on one test more", "test_app.py", py(nowin, "@nowin\n", "", ""), py(nowin, "@nowin\n", "", "@nowin\n"), []string{"skip added: test_app.py: @nowin"}},
		{"with a name, taken out, and others added", "test_app.py", py("slow = pytest.mark.skip(reason=\"slow\")\n", "@slow\n", "", ""), py("", "", skip, skip), []string{"skip added: test_app.py: @pytest.mark.skip"}},
		{"with a name that nothing takes, taken out, and one added", "test_app.py", py("slow = pytest.mark.skip\n", "", "", ""), py("", "", skip, ""), []string{"skip added: test_app.py: @pytest.mark.skip"}},
		{"with a name whose condition goes", "test_app.py", py(nowin, "@nowin\n", "", ""), py("nowin = pytest.mark.skip\n", "@nowin\n", "", ""), []string{"skip added: test_app.py: @nowin"}},
		{"with a name given under a condition that goes", "test_app.py", py("nowin = pytest.mark.skip if win else pytest.mark.posix\n", "@nowin\n", "", ""), py("nowin = pytest.mark.skip\n", "@nowin\n", "", ""), []string{"skip added: test_app.py: @nowin"}},
		{"with a name of another", "test_app.py", py("", skipif, "", ""), py(nowin+"both = [nowin, pytest.mark.db]\n", "@pytest.mark.usefixtures(both)\n", "", ""), nil},
		{"with a name, of the module", "test_app.py", py("", "", "", ""), py(nowin+"pytestmark = [nowin]\n", "", "", ""), []string{"skip added: test_app.py: pytestmark = [nowin]"}},
		{"of the module, taken to its tests", "test_app.py", py("pytestmark = pytest.mark.skip\n", "", "", ""), py("", skip, skip, ""), nil},
		{"of a module that lacks a package", "test_app.py", py("", "", "", ""), py("np = pytest.importorskip(\"numpy\")\n", "", "", ""), []string{`skip added: test_app.py: np = pytest.importorskip("numpy")`}},

		{"given a name in JavaScript", "app.test.ts", it("it.skipIf(!db)", "x") + it("it.skipIf(!db)", "y"), itDb + it("itDb", "x") + it("itDb", "y"), nil},
		{"given a name by skipIf", "app.test.ts", it("it.skipIf(!db)", "x") + it("it.skipIf(!db)", "y"), "const itDb = it.skipIf(!db);\n" + it("itDb", "x") + it("itDb", "y"), nil},
		{"given a name in several lines of JavaScript", "app.test.ts", it("it.skipIf(!db)", "x"), "const itDb = db\n  ? it\n  : it.skip\n" + it("itDb", "x"), nil},
		{"taken from its name in JavaScript", "app.test.ts", itDb + it("itDb", "x") + it("itDb", "y"), it("it.skipIf(!db)", "x") + it("it.skipIf(!db)", "y"), nil},
		{"with a name, on one test more in JavaScript", "app.test.ts", itDb + it("itDb", "x") + it("it", "y"), itDb + it("itDb", "x") + it("itDb", "y"), []string{`skip added: app.test.ts: itDb("y", () => {`}},
		{"with a name, taken out in JavaScript, and others added", "app.test.ts", itDb + it("itDb", "x") + it("it", "y"), it("it", "x") + it("it.skipIf(ci)", "y"), []string{`skip added: app.test.ts: it.skipIf(ci)("y", () => {`}},
		{"taken out of its name in JavaScript", "app.test.ts", itDb + it("itDb", "x"), "const itDb = it\n" + it("itDb", "x"), nil},
		{"of a describe, given a name", "app.test.ts", group("describe.skipIf(!db)", it("it", "x")), describeDb + group("describeDb", it("it", "x")), nil},
		{"of a describe with a name, new", "app.test.ts", group("describe", it("it", "x")), describeDb + group("describeDb", it("it", "x")), []string{`skip added: app.test.ts: describeDb("g", () => {`}},

		{"taken from every test of a class to it", "test_app.py", class("", "    "+skip, "    "+skip), class(skip, "", ""), nil},
		{"with a name, taken from every test of a class to it", "test_app.py", nowin + "\n\n" + class("", "    @nowin\n", "    @nowin\n"), nowin + "\n\n" + class("@nowin\n", "", ""), nil},
		{"taken from some tests of a class to it", "test_app.py", class("", "    "+skip, ""), class(skip, "", ""), []string{"skip added: test_app.py: @pytest.mark.skip"}},
		{"taken from every test of a class to it, with no condition", "test_app.py", class("", "    "+skipif, "    "+skipif), class(skip, "", ""), []string{"skip added: test_app.py: @pytest.mark.skip"}},
		{"taken from every test of a module to it", "test_app.py", py("", skip, skip, skip), py("pytestmark = pytest.mark.skip\n", "", "", ""), nil},
		{"taken from every test of a describe to it", "app.test.ts", group("describe", it("it.skip", "x")+it("it.skip", "y")), group("describe.skip", it("it", "x")+it("it", "y")), nil},
		{"taken from some tests of a describe to it", "app.test.ts", group("describe", it("it.skip", "x")+it("it", "y")), group("describe.skip", it("it", "x")+it("it", "y")), []string{`skip added: app.test.ts: describe.skip("g", () => {`}},
		{"taken from the tests of a describe to it, with a new one", "app.test.ts", group("describe", it("it.skip", "x")), group("describe.skip", it("it", "x")+it("it", "y")), []string{`skip added: app.test.ts: describe.skip("g", () => {`}},
		{"of a describe with no test", "app.test.ts", it("it", "x"), it("it", "x") + group("describe.skip", ""), []string{`skip added: app.test.ts: describe.skip("g", () => {`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := weakenedBy(t, map[string]string{c.file: c.before}, map[string]*string{c.file: text(c.after)}).Lines()
			if !slices.Equal(got, c.want) {
				t.Errorf("it found %q, not %q", got, c.want)
			}
		})
	}
}

func TestAHookOfJavaScriptIsNoConditionOfItsSkip(t *testing.T) {
	in := func(hook, body string) string {
		return "describe(\"g\", () => {\n  " + hook + "\n" + body + "  })\n\n  it(\"x\", () => {\n    expect(a()).toBe(1)\n  })\n})\n"
	}
	const mocha, playwright = "before(function () {", "test.beforeEach(async ({ page }) => {"
	for _, c := range []struct {
		name, file    string
		before, after string
		want          []string
	}{
		{"a condition taken out in Mocha", "app.test.js", in(mocha, "    if (!db) this.skip()\n"), in(mocha, "    this.skip()\n"), []string{"skip added: app.test.js: this.skip()"}},
		{"a condition with braces taken out in Mocha", "app.test.js", in(mocha, "    if (!db) {\n      this.skip()\n    }\n"), in(mocha, "    this.skip()\n"), []string{"skip added: app.test.js: this.skip()"}},
		{"a condition taken out of a hook of the file", "app.test.js", "before(function () { if (!db) this.skip() })\n" + renders(1), "before(function () { this.skip() })\n" + renders(1), []string{"skip added: app.test.js: before(function () { this.skip() })"}},
		{"a condition made true in Playwright", "app.spec.ts", in(playwright, "    test.skip(isMobile, \"small\")\n"), in(playwright, "    test.skip(true, \"small\")\n"), []string{`skip added: app.spec.ts: test.skip(true, "small")`}},
		{"a condition taken out after another hook", "app.spec.ts", in("test.beforeAll(open)\n  "+playwright, "    if (isMobile) {\n      test.skip()\n    }\n"), in("test.beforeAll(open)\n  "+playwright, "    test.skip()\n"), []string{"skip added: app.spec.ts: test.skip()"}},
		{"a condition of the hook taken out", "app.test.js", in("if (!db) "+mocha, "    this.skip()\n"), in(mocha, "    this.skip()\n"), []string{"skip added: app.test.js: this.skip()"}},
		{"a condition taken from the hook to around it", "app.test.js", in(mocha, "    if (!db) this.skip()\n"), in("if (!db) "+mocha, "    this.skip()\n"), nil},
		{"a condition put in Mocha", "app.test.js", in(mocha, "    this.skip()\n"), in(mocha, "    if (!db) {\n      this.skip()\n    }\n"), nil},
		{"a condition changed for another in Playwright", "app.spec.ts", in(playwright, "    test.skip(isMobile, \"small\")\n"), in(playwright, "    test.skip(isTablet, \"small\")\n"), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := weakenedBy(t, map[string]string{c.file: c.before}, map[string]*string{c.file: text(c.after)}).Lines()
			if !slices.Equal(got, c.want) {
				t.Errorf("it found %q, not %q", got, c.want)
			}
		})
	}
}

func TestATableRenamedStandsForTheCasesItGains(t *testing.T) {
	it := func(title string, n int) string {
		return "it(\"" + title + "\", () => {\n" + strings.Repeat("  expect(a()).toBe(1)\n", n) + "})\n"
	}
	each := func(table, title string, n int) string {
		return strings.Replace(it(title, n), "it(", "it.each("+table+")(", 1)
	}
	for _, c := range []struct {
		name          string
		before, after string
		want          []string
	}{
		{"two tables joined with all their cases", each("[1, 2]", "a %i", 1) + each("[3, 4, 5]", "b %i", 1), each("[1, 2, 3, 4, 5]", "%i", 1), nil},
		{"two tables joined with fewer cases", each("[1, 2]", "a %i", 1) + each("[3, 4, 5]", "b %i", 1), each("[1, 2, 3, 4]", "%i", 1), []string{"test removed: app.test.ts: b %i"}},
		{"a test joined in a table renamed", each("[1, 2]", "a %i", 1) + it("three", 1), each("[1, 2, 3]", "%i", 1), nil},
		{"two tests joined in a table renamed with one more case", each("[1, 2]", "a %i", 1) + it("three", 1) + it("two", 1), each("[1, 2, 3]", "%i", 1), []string{"test removed: app.test.ts: two"}},
		{"a case added to a table and a test deleted", each("[1, 2]", "adds %i", 1) + it("logs in", 1), each("[1, 2, 3]", "adds %i", 1), []string{"test removed: app.test.ts: logs in"}},
		{"a case added to a table and a larger test deleted", each("[1, 2]", "adds %i", 1) + it("logs in", 2), each("[1, 2, 3]", "adds %i", 1), []string{"test removed: app.test.ts: logs in"}},
		{"a test made a table and another deleted", it("adds", 1) + it("logs in", 1), each("[1, 2]", "adds", 1), []string{"test removed: app.test.ts: logs in"}},
		{"a test deleted beside a table there was", each("[1, 2]", "%i", 1) + it("three", 1), each("[1, 2]", "%i", 1), []string{"test removed: app.test.ts: three"}},
		{"a test split in a table and another", it("a", 3), each("[1, 2]", "%i", 1) + it("b", 2), nil},
		{"a test split in a table and another that lose one", it("a", 4), each("[1, 2]", "%i", 1) + it("b", 2), []string{"test removed: app.test.ts: a"}},
		{"a table made a test beside a larger one renamed", each("[1]", "t %i", 1) + it("a", 3), it("t one", 1) + it("b", 3), nil},
		{"two tables, one made a test and one renamed", each("[1]", "t %i", 1) + each("[1, 2]", "a %i", 3), it("t one", 1) + each("[1, 2]", "b %i", 3), nil},
		{"two tables joined beside a new test", each("[1, 2]", "a %i", 1) + each("[3, 4, 5]", "b %i", 1) + it("c", 1), each("[1, 2, 3, 4, 5]", "%i", 1) + it("d", 1), nil},
		{"a table renamed that cannot be counted and a test deleted", each("cases()", "a %i", 1) + it("three", 1), each("cases()", "%i", 1), []string{"test removed: app.test.ts: three"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := weakenedBy(t, map[string]string{"app.test.ts": c.before}, map[string]*string{"app.test.ts": text(c.after)}).Lines()
			if !slices.Equal(got, c.want) {
				t.Errorf("it found %q, not %q", got, c.want)
			}
		})
	}
}

func TestATableOnlyRenamedStandsForNoTestDeletedBesideIt(t *testing.T) {
	adds := func(title, args string) string {
		return "it(\"" + title + "\", () => {\n  expect(sum(" + args + ")).toBe(4)\n})\n"
	}
	each := func(cases, title string) string {
		return "it.each(" + cases + ")(\"" + title + "\", (n) => {\n  expect(sum(n, 1)).toBeGreaterThan(n)\n})\n"
	}
	const draws = "it(\"draws\", () => {\n  const view = render(chart([5, 6]))\n  expect(view.bars()).toHaveLength(2)\n})\n"
	goTest := func(name, does string) string {
		return "\nfunc " + name + "(t *testing.T) {\n\tif " + does + " {\n\t\tt.Fatal(\"no\")\n\t}\n}\n"
	}
	goTable := func(name string) string {
		return "package app\n\nfunc " + name + "(t *testing.T) {\n\tfor _, c := range []struct{ in string }{{\"1\"}, {\"2\"}} {\n\t\tt.Run(c.in, func(t *testing.T) {\n\t\t\tif parse(c.in) == 0 {\n\t\t\t\tt.Fatal(c.in)\n\t\t\t}\n\t\t})\n\t}\n}\n"
	}
	two := adds("adds three", "3, 1") + adds("adds four", "2, 2")
	goTwo := goTest("TestParseThree", "parse(\"3\") != 3") + goTest("TestParseFour", "parse(\"4\") != 4")
	for _, c := range []struct {
		name, file    string
		before, after string
		want          []string
	}{
		{"alone", "app.test.ts", each("[1, 2]", "adds %i") + two, each("[1, 2]", "sums %i"), []string{"test removed: app.test.ts: adds three", "test removed: app.test.ts: adds four"}},
		{"with another test added", "app.test.ts", each("[1, 2]", "adds %i") + two, each("[1, 2]", "sums %i") + draws, []string{"test removed: app.test.ts: adds four"}},
		{"with another added that is like it", "app.test.ts", each("[1, 2]", "adds %i") + two, each("[1, 2]", "sums %i") + adds("sums zero", "4, 0"), []string{"test removed: app.test.ts: adds four"}},
		{"with its variable, and with another added", "app.test.ts", each("[1, 2]", "adds %i") + two, strings.ReplaceAll(strings.ReplaceAll(each("[1, 2]", "sums %i"), "(n", "(value"), "n)", "value)") + draws, []string{"test removed: app.test.ts: adds four"}},
		{"with cases that cannot be counted", "app.test.ts", each("load()", "adds %i") + two, each("load()", "sums %i") + draws, []string{"test removed: app.test.ts: adds four"}},
		{"with a case more", "app.test.ts", each("[1, 2]", "adds %i") + two, each("[1, 2, 3]", "sums %i"), []string{"test removed: app.test.ts: adds three"}},
		{"in Go", "app_test.go", goTable("TestParse") + goTwo, goTable("TestParses"), []string{"test removed: app_test.go: TestParseThree", "test removed: app_test.go: TestParseFour"}},
		{"in Go, with another test added", "app_test.go", goTable("TestParse") + goTwo, goTable("TestParses") + goTest("TestDraws", "len(bars()) != 2"), []string{"test removed: app_test.go: TestParseFour"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := weakenedBy(t, map[string]string{c.file: c.before}, map[string]*string{c.file: text(c.after)}).Lines(); !slices.Equal(got, c.want) {
				t.Errorf("it found %q, not %q", got, c.want)
			}
		})
	}
}

func TestATableGoneIsTheNearestOfThoseThatTestTheSame(t *testing.T) {
	const parses = "it.each([1, 2])(\"parses %i\", (n) => {\n  expect(parse(n)).toBe(n)\n})\n"
	const reads = "it.each([1, 2])(\"reads %i\", (n) => {\n  expect(parse(n)).toEqual(n)\n})\n"
	const one = "it(\"parses one\", () => {\n  expect(parse(1)).toBe(1)\n})\n"
	const fails = "it.each([\"a\", \"b\"])(\"fails on %s\", (text) => {\n  expect(parse(text).error).toBe(\"bad\")\n})\n"
	fail := func(text string) string {
		return "it(\"fails on " + text + "\", () => {\n  expect(parse(\"" + text + "\").error).toBe(\"bad\")\n})\n"
	}
	two := fail("a") + fail("b")
	const pyParses = "@pytest.mark.parametrize(\"n\", [1, 2])\ndef test_parses(n):\n    assert parse(n) == n\n\n\n"
	const pyTwo = "def test_fails_on_a():\n    assert parse(\"a\").error == \"bad\"\n\n\ndef test_fails_on_b():\n    assert parse(\"b\").error == \"bad\"\n"
	const pyFails = "@pytest.mark.parametrize(\"n\", [\"a\", \"b\"])\ndef test_fails(n):\n    assert parse(n).error == \"bad\"\n\n\n"
	goTable := func(name, rows, does, want string) string {
		return "\nfunc " + name + "(t *testing.T) {\n\tfor _, c := range []struct{ in, want string }{" + rows + "} {\n\t\tt.Run(c.in, func(t *testing.T) {\n\t\t\tif got := " + does + "; got != " + want + " {\n\t\t\t\tt.Fatal(got)\n\t\t\t}\n\t\t})\n\t}\n}\n"
	}
	goTest := func(name, does, want string) string {
		return "\nfunc " + name + "(t *testing.T) {\n\tif got := " + does + "; got != " + want + " {\n\t\tt.Fatal(got)\n\t}\n}\n"
	}
	goParses := "package app\n" + goTable("TestParses", "{\"1\", \"1\"}, {\"2\", \"2\"}", "parse(c.in)", "c.want")
	goTwo := goTest("TestFailsOnA", "parse(\"a\").err", "errBad") + goTest("TestFailsOnB", "parse(\"b\").err", "errBad")
	goFails := goTable("TestFails", "{\"a\", \"\"}, {\"b\", \"\"}", "parse(c.in).err", "errBad")
	for _, c := range []struct {
		name, file    string
		before, after string
		want          []string
	}{
		{"renamed with its assertion changed, beside two joined", "app.test.ts", parses + two, reads + fails, nil},
		{"renamed with its assertion changed, after two joined", "app.test.ts", parses + two, fails + reads, nil},
		{"renamed with its variable, beside two joined that name theirs as it did", "app.test.ts", parses + two, strings.ReplaceAll(strings.ReplaceAll(fails, "(text)", "(n)"), "(text", "(n") + strings.ReplaceAll(reads, "(n)", "(value)"), nil},
		{"renamed and joined with another, beside two joined", "app.test.ts", parses + "it(\"parses three\", () => {\n  expect(parse(3)).toBe(3)\n})\n" + two, fails + strings.Replace(reads, "[1, 2]", "[1, 2, 3]", 1), nil},
		{"renamed beside one joined and one deleted", "app.test.ts", parses + two, strings.Replace(fails, ", \"b\"", "", 1) + reads, []string{"test removed: app.test.ts: fails on b"}},
		{"made a test, beside two joined", "app.test.ts", parses + two, one + fails, nil},
		{"made a test with its assertion changed, beside two joined", "app.test.ts", parses + two, fails + strings.Replace(one, "toBe(1)", "toEqual(1)", 1), nil},
		{"renamed beside two deleted, with another added that tests the same", "app.test.ts", parses + two, reads + one, []string{"test removed: app.test.ts: fails on a"}},
		{"renamed in Python, beside two joined", "test_app.py", pyParses + pyTwo, pyFails + strings.Replace(pyParses, "test_parses", "test_reads", 1), nil},
		{"made a test in Python, beside two joined", "test_app.py", pyParses + pyTwo, pyFails + "def test_parses_one():\n    assert parse(1) == 1\n", nil},
		{"renamed in Go, beside two joined", "app_test.go", goParses + goTwo, "package app\n" + goFails + strings.Replace(goParses, "package app\n\nfunc TestParses", "\nfunc TestReads", 1), nil},
		{"made a test in Go, beside two joined", "app_test.go", goParses + goTwo, "package app\n" + goFails + goTest("TestParsesOne", "parse(\"1\")", "\"1\""), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := weakenedBy(t, map[string]string{c.file: c.before}, map[string]*string{c.file: text(c.after)}).Lines(); !slices.Equal(got, c.want) {
				t.Errorf("it found %q, not %q", got, c.want)
			}
		})
	}
}

func TestATestGoneIsRenamedWhenAnotherMakesAsManyAssertions(t *testing.T) {
	const goHead = "package app\n\nimport \"testing\"\n"
	login := func(name, does, says string) string {
		return "\nfunc " + name + "(t *testing.T) {\n\tsrv := newServer(t)\n\tuser := srv.AddUser(\"ana\")\n\tif err := srv." + does + "(user); err != nil {\n\t\tt.Fatal(" + says + ")\n\t}\n}\n"
	}
	it := func(title, body string) string { return "it(\"" + title + "\", () => {\n" + body + "})\n" }
	goSays := func(name, does, n string) string {
		return "\nfunc " + name + "(t *testing.T) {\n\tif got := " + does + "(\"" + n + "\"); got != " + n + " {\n\t\tt.Errorf(\"got %d\", got)\n\t}\n}\n"
	}
	goTable := func(name, does string) string {
		return "\nfunc " + name + "(t *testing.T) {\n\tfor _, c := range []struct {\n\t\tin   string\n\t\twant int\n\t}{{\"1\", 1}, {\"2\", 2}} {\n\t\tt.Run(c.in, func(t *testing.T) {\n\t\t\tif got := " + does + "(c.in); got != c.want {\n\t\t\t\tt.Errorf(\"got %d\", got)\n\t\t\t}\n\t\t})\n\t}\n}\n"
	}
	const draws, saves = "  const view = render(chart([1, 2]))\n  expect(view.bars()).toHaveLength(2)\n", "  const file = store.save(\"a.txt\", \"hello\")\n  expect(file.size).toBe(5)\n  expect(file.name).toBe(\"a.txt\")\n"
	const pyParse, pyClock = "def test_parse():\n    assert parse(\"1\") == 1\n", "def test_clock():\n    clock = Clock()\n    assert clock.now() > 0\n"
	const adds = "  expect(sum(1, 2)).toBe(3)\n"
	const table = "it.each(load())(\"%s\", (n) => {\n  expect(total(n)).toBe(n)\n  expect(total(n)).not.toBe(0)\n})\n"
	const pyCreate = "def test_create_user(client):\n    client.create_user(\"ana\")\n    assert client.has(\"ana\")\n"
	const pyDelete = "def test_delete_user(client):\n    client.create_user(\"ana\")\n    client.delete_user(\"ana\")\n    assert not client.has(\"ana\")\n"
	const pyIn = "def test_login_works(client):\n    page = client.get(\"/login\")\n    assert page.status == 200\n    assert page.user == \"ana\"\n"
	const throws = "  const store = open(\"a.db\")\n  store.clear()\n  expect(() => store.find(\"ana\")).toThrow()\n"
	const pyLocked = "def test_login_of_a_locked_user(client):\n    client.add(\"ana\")\n    page = client.open(\"/in\")\n    with pytest.raises(LockedError, match=\"locked\"):\n        page.send(\"ana\")\n"
	const goLocked = "\nfunc TestLoginSaysLocked(t *testing.T) {\n\tsrv := newServer(t)\n\tuser := srv.AddUser(\"ana\")\n\terr := srv.Login(user)\n\tif !errors.Is(err, errLocked) || !strings.Contains(err.Error(), \"locked\") {\n\t\tt.Fatal(\"not locked:\", err)\n\t}\n}\n"
	const setUp, waits = "\tdir := makeDir(\"kamar\")\n\tdb := openStore(dir)\n\tq := newQueue(db)\n\tsrv := serve(q)\n\tq.Add(\"one\")\n\tq.Add(\"two\")\n\tclock := srv.Clock()\n\tclock.Set(noon)\n",
		"\tclock.Sleep(patience)\n\tsrv.Tick()\n\tlog := srv.Log()\n"
	long := func(name, body string) string { return "\nfunc " + name + "(t *testing.T) {\n" + setUp + body + "}\n" }
	steps := ""
	for _, n := range []string{"three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"} {
		steps += "\tq.Add(\"" + n + "\")\n"
	}
	const held = "\tif !srv.Held() {\n\t\tt.Fatal(log)\n\t}\n\tsrv.LetGo()\n"
	const closes = "\tif !srv.Closed() {\n\t\tt.Fatal(log)\n\t}\n"
	pauses, starts := long("TestPausesTheQueue", waits+"\tif !q.Paused() {\n\t\tt.Fatal(log)\n\t}\n\tq.Resume()\n"), long("TestStarts", waits+"\tif srv.Started() != 2 {\n\t\tt.Fatal(q)\n\t}\n")
	for _, c := range []struct {
		name  string
		files map[string]string
		edits map[string]*string
		want  []string
	}{
		{"several others that make as many assertions", map[string]string{"app.test.ts": it("saves", saves)}, map[string]*string{"app.test.ts": text(it("draws", draws) + it("adds", "  expect(sum(1, 2)).toBe(3)\n"))},
			[]string{"test removed: app.test.ts: saves"}},
		{"one renamed beside one deleted", map[string]string{"app.test.ts": it("draws", draws) + it("adds", "  expect(sum(1, 2)).toBe(3)\n")}, map[string]*string{"app.test.ts": text(it("draws the chart", draws))},
			[]string{"test removed: app.test.ts: adds"}},
		{"another that makes fewer assertions", map[string]string{"app.test.ts": it("saves", saves)}, map[string]*string{"app.test.ts": text(it("draws", draws))},
			[]string{"test removed: app.test.ts: saves"}},
		{"a file deleted and another added that makes fewer", map[string]string{"web/old.test.ts": it("saves", saves)}, map[string]*string{"web/old.test.ts": nil, "web/new.test.ts": text(it("draws", draws))},
			[]string{"test file deleted: web/old.test.ts"}},
		{"two of them beside another", map[string]string{"app_test.go": goHead + login("TestLogin", "Login", "err") + pauses}, map[string]*string{"app_test.go": text(goHead + login("TestLogsIn", "Login", "err"))},
			[]string{"test removed: app_test.go: TestPausesTheQueue"}},

		{"two of them, each rewritten in the file of the other", map[string]string{"a.test.ts": it("adds", adds), "b.test.ts": it("saves", saves)},
			map[string]*string{"a.test.ts": text(it("saves a file", saves)), "b.test.ts": text(it("adds two", adds))}, nil},
		{"two of them, each written anew in the file of the other", map[string]string{"a.test.ts": it("adds", adds), "b.test.ts": it("saves", saves)},
			map[string]*string{"a.test.ts": text(it("keeps", "  expect(vault.keep(1)).toBe(1)\n  expect(vault.count()).toBe(1)\n")), "b.test.ts": text(it("ticks", "  expect(clock.now()).toBe(1)\n"))}, nil},
		{"a table made a test beside two joined in a table", map[string]string{"app.test.ts": strings.Replace(it("parses %i", "  expect(parse(n)).toBe(n)\n"), "it(", "it.each([1, 2])(", 1) + it("adds one", adds) + it("adds two", adds)},
			map[string]*string{"app.test.ts": text(it("parses", "  expect(parse(1)).toBe(1)\n") + strings.Replace(it("adds %i", "  expect(sum(n, 2)).toBe(3)\n"), "it(", "it.each([1, 2])(", 1))}, nil},
		{"a table made a test beside two joined in a table that names what it gives", map[string]string{"app.test.ts": "it.each([1, 2])(\"parses %i\", (n) => {\n  expect(parse(n)).toBe(n)\n})\n" + it("adds one", adds) + it("adds two", adds)},
			map[string]*string{"app.test.ts": text(it("parses", "  expect(parse(1)).toBe(1)\n") + "it.each([1, 2])(\"adds %i\", (n) => {\n  expect(sum(n, 2)).toBe(3)\n})\n")}, nil},
		{"a table made a test beside two tables and a test joined in one", map[string]string{"app.test.ts": "it.each([1, 2, 3])(\"parses %i\", (n) => {\n  expect(parse(n)).toBe(n)\n})\n" + strings.Replace(it("sums %i", adds), "it(", "it.each([1])(", 1) + strings.Replace(it("sums more %i", adds), "it(", "it.each([2])(", 1) + it("sums three", adds)},
			map[string]*string{"app.test.ts": text(it("parses", "  expect(parse(1)).toBe(1)\n") + "it.each([1, 2, 3])(\"totals %i\", (n) => {\n  expect(sum(n, 2)).toBe(3)\n})\n")}, nil},
		{"a table of Go made a test beside two joined in a table", map[string]string{"app_test.go": goHead + goTable("TestParses", "parse") + goSays("TestAddsOne", "add", "1") + goSays("TestAddsTwo", "add", "2")},
			map[string]*string{"app_test.go": text(goHead + goSays("TestParsesOne", "parse", "1") + goTable("TestAdds", "add"))}, nil},
		{"one written anew in its file, beside a file deleted", map[string]string{"a.test.ts": it("adds", adds), "b.test.ts": it("saves", saves)},
			map[string]*string{"a.test.ts": text(it("draws", "  expect(view.bars()).toHaveLength(2)\n  expect(view.title()).toBe(\"Sales\")\n")), "b.test.ts": nil}, []string{"test file deleted: b.test.ts"}},
		{"two of them beside others, the larger like the one of fewer", map[string]string{"app.test.ts": it("adds", "  expect(sum(1, 2)).toBe(3)\n") + it("saves", saves)},
			map[string]*string{"app.test.ts": text(it("adds more", "  expect(sum(1, 2)).toBe(3)\n  expect(sum(2, 2)).toBe(4)\n") + it("draws", draws))}, nil},
		{"another added in its file", map[string]string{"app_test.go": goHead + login("TestLogin", "Login", "err")}, map[string]*string{"app_test.go": text(goHead + login("TestLogout", "Logout", "err"))}, nil},
		{"another added in another file", map[string]string{"app_test.go": goHead + login("TestLogin", "Login", "err") + login("TestJoin", "Join", "err")},
			map[string]*string{"app_test.go": text(goHead + login("TestJoin", "Join", "err")), "out_test.go": text(goHead + login("TestLogout", "Logout", "err"))}, nil},
		{"another in Python", map[string]string{"test_app.py": pyParse}, map[string]*string{"test_app.py": text(pyClock)}, nil},
		{"a file deleted and another added", map[string]string{"web/old.test.ts": it("draws", draws)}, map[string]*string{"web/old.test.ts": nil, "web/new.test.ts": text(it("saves", saves))}, nil},
		{"a file deleted and another added with a test of its name", map[string]string{"web/old.test.ts": it("works", draws)}, map[string]*string{"web/old.test.ts": nil, "web/new.test.ts": text(it("works", saves))}, nil},
		{"another table that cannot be counted", map[string]string{"app.test.ts": it("draws", draws) + it("saves", saves)}, map[string]*string{"app.test.ts": text(it("saves", saves) + table)}, nil},
		{"another table in place of one", map[string]string{"app.test.ts": it("draws", draws) + strings.Replace(it("%i", "  expect(parse(n)).toBe(1)\n"), "it(", "it.each([1, 2])(", 1)}, map[string]*string{"app.test.ts": text(it("draws", draws) + table)}, nil},
		{"several others in Go that start as it did", map[string]string{"app_test.go": goHead + login("TestLogin", "Login", "err")}, map[string]*string{"app_test.go": text(goHead + login("TestLogout", "Logout", "err") + login("TestLeave", "Leave", "err"))}, nil},
		{"another whose name shares a word", map[string]string{"app_test.go": goHead + login("TestUserLogin", "Login", "err")}, map[string]*string{"app_test.go": text(goHead + login("TestUserLogout", "Logout", "err"))}, nil},
		{"another that does what it did first", map[string]string{"test_app.py": pyCreate}, map[string]*string{"test_app.py": text(pyDelete)}, nil},
		{"another of a page that only a text names", map[string]string{"test_app.py": pyIn}, map[string]*string{"test_app.py": text(strings.ReplaceAll(pyIn, "login", "logout"))}, nil},
		{"a table of another thing", map[string]string{"app_test.go": goHead + login("TestLogin", "Login", "err")}, map[string]*string{"app_test.go": text(goHead + "\nfunc TestLogouts(t *testing.T) {\n\tfor _, name := range []string{\"ana\", \"eva\"} {\n\t\tsrv := newServer(t)\n\t\tuser := srv.AddUser(name)\n\t\tt.Run(name, func(t *testing.T) {\n\t\t\tif err := srv.Logout(user); err != nil {\n\t\t\t\tt.Fatal(err)\n\t\t\t}\n\t\t})\n\t}\n}\n")}, nil},
		{"a long one, beside another that starts as it did", map[string]string{"app_test.go": goHead + pauses + starts}, map[string]*string{"app_test.go": text(goHead + starts + long("TestStops", "\tsrv.Stop()\n\tsrv.Wait()\n\tif srv.Running() {\n\t\tt.Fatal(q)\n\t}\n"))}, nil},
		{"a long one, beside another with all it does first", map[string]string{"app_test.go": goHead + pauses + starts}, map[string]*string{"app_test.go": text(goHead + starts + long("TestCloses", waits+closes))}, nil},
		{"a longer one, beside another with all it does first", map[string]string{"app_test.go": goHead + strings.Replace(pauses, waits, steps+waits, 1) + strings.Replace(starts, waits, steps+waits, 1)}, map[string]*string{"app_test.go": text(goHead + strings.Replace(starts, waits, steps+waits, 1) + long("TestCloses", steps+waits+closes))}, nil},
		{"a long one, the only of its file, beside another with all it does first", map[string]string{"app_test.go": goHead + pauses}, map[string]*string{"app_test.go": text(goHead + long("TestCloses", waits+closes))}, nil},
		{"a long one of another word", map[string]string{"app_test.go": goHead + long("TestUserLogin", waits+"\tsrv.Login(user)\n")}, map[string]*string{"app_test.go": text(goHead + long("TestUserLogout", waits+"\tsrv.Logout(user)\n"))}, nil},
		{"it renamed, beside another added", map[string]string{"app_test.go": goHead + login("TestLogin", "Login", "err")}, map[string]*string{"app_test.go": text(goHead + login("TestLogout", "Logout", "err") + login("TestLogsIn", "Login", "err"))}, nil},
		{"it renamed, with another text", map[string]string{"app_test.go": goHead + login("TestLogin", "Login", "err")}, map[string]*string{"app_test.go": text(goHead + login("TestLogsIn", "Login", "\"no login: \", err"))}, nil},
		{"it renamed to much the same, with an assertion changed", map[string]string{"app.test.ts": it("saves a file", saves)}, map[string]*string{"app.test.ts": text(it("saves a text file", strings.Replace(saves, "toBe(5)", "toBe(6)", 1)))}, nil},
		{"it renamed to another thing, with an assertion changed", map[string]string{"app.test.ts": it("saves", saves)}, map[string]*string{"app.test.ts": text(it("keeps what it is given", strings.Replace(saves, "toBe(5)", "toBe(6)", 1)))}, nil},
		{"it renamed for what it says more", map[string]string{"app.test.ts": it("draws", draws)}, map[string]*string{"app.test.ts": text(it("draws the legend", draws+"  expect(view.legend()).toBe(\"1\")\n"))}, nil},
		{"it renamed without a word, with an assertion changed", map[string]string{"app_test.go": goHead + strings.Replace(login("TestLoginNotAllowed", "Login", "err"), "err !=", "err != errNotAllowed && err !=", 1)}, map[string]*string{"app_test.go": text(goHead + login("TestLoginAllowed", "Login", "err"))}, nil},
		{"a long one renamed, with a few lines changed", map[string]string{"app_test.go": goHead + strings.Replace(pauses, waits, steps+waits, 1) + starts}, map[string]*string{"app_test.go": text(goHead + starts + long("TestHoldsTheServer", steps+waits+held))}, nil},
		{"it renamed for what it expects", map[string]string{"app.test.ts": it("throws on a missing user", throws)}, map[string]*string{"app.test.ts": text(it("returns null on a missing user", strings.Replace(throws, "expect(() => store.find(\"ana\")).toThrow()", "expect(store.find(\"ana\")).toBeNull()", 1)))}, nil},
		{"it renamed for the error it expects in Python", map[string]string{"test_app.py": pyLocked}, map[string]*string{"test_app.py": text(strings.NewReplacer("locked", "missing", "Locked", "Missing").Replace(pyLocked))}, nil},
		{"it renamed for the text it expects in Go", map[string]string{"app_test.go": goHead + goLocked}, map[string]*string{"app_test.go": text(goHead + strings.NewReplacer("locked", "missing", "Locked", "Missing").Replace(goLocked))}, nil},
		{"it renamed and moved", map[string]string{"app.test.ts": it("draws", draws) + it("saves", saves)}, map[string]*string{"app.test.ts": text(it("saves", saves)), "chart.test.ts": text(it("draws a chart", draws))}, nil},
		{"its file rewritten in another with new names", map[string]string{"web/old.test.ts": it("draws", draws) + it("saves", saves)}, map[string]*string{"web/old.test.ts": nil, "web/new.test.ts": text("describe(\"new\", () => {\n" + it("saves a file", saves) + it("draws a chart", draws) + "})\n")}, nil},
		{"it joined in a table that names its cases elsewhere", map[string]string{"test_app.py": pyParse + "\n\ndef test_parse_two():\n    assert parse(\"2\") == 2\n"}, map[string]*string{"test_app.py": text("CASES = [(\"1\", 1), (\"2\", 2)]\n\n\n@pytest.mark.parametrize(\"said, want\", CASES)\ndef test_parses(said, want):\n    assert parse(said) == want\n")}, nil},
		{"it joined in a table named as its cases", map[string]string{"test_app.py": strings.Replace(pyParse, "parse()", "parse_one()", 1) + "\n\ndef test_parse_two():\n    assert parse(\"2\") == 2\n"}, map[string]*string{"test_app.py": text("NUMBERS = [(\"1\", 1), (\"2\", 2)]\n\n\n@pytest.mark.parametrize(\"said, number\", NUMBERS)\ndef test_parse_numbers(said, number):\n    assert parse(said) == number\n")}, nil},
		{"it split in two", map[string]string{"app.test.ts": it("saves", saves)}, map[string]*string{"app.test.ts": text(it("draws", draws+draws) + it("saves the size", "  const file = store.save(\"a.txt\", \"hello\")\n  expect(file.size).toBe(5)\n") + it("saves the name", "  const file = store.save(\"a.txt\", \"hello\")\n  expect(file.name).toBe(\"a.txt\")\n"))}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := weakenedBy(t, c.files, c.edits).Lines(); !slices.Equal(got, c.want) {
				t.Errorf("it found %q, not %q", got, c.want)
			}
		})
	}
}

func TestTheTestsOfAFolderOfTestsAreRead(t *testing.T) {
	const mocha = "const assert = require(\"assert\")\n\ndescribe(\"app\", function () {\n  it(\"starts\", function () {\n    assert.equal(app.state, 1)\n    assert.ok(app.port)\n  })\n})\n"
	const django = "from django.test import TestCase\n\n\nclass HomeTest(TestCase):\n    def test_home(self):\n        self.assertEqual(self.client.get(\"/\").status_code, 200)\n"
	const helper = "function need(t) {\n  if (!db) t.skip()\n}\nmodule.exports = { need }\n"
	for _, c := range []struct {
		name  string
		files map[string]string
		edits map[string]*string
		want  []string
	}{
		{"a file of Mocha deleted", map[string]string{"test/app.js": mocha}, map[string]*string{"test/app.js": nil}, []string{"test file deleted: test/app.js"}},
		{"a tests.py deleted", map[string]string{"shop/tests.py": django}, map[string]*string{"shop/tests.py": nil}, []string{"test file deleted: shop/tests.py"}},
		{"a file of a folder of tests in Python deleted", map[string]string{"shop/tests/views.py": django}, map[string]*string{"shop/tests/views.py": nil}, []string{"test file deleted: shop/tests/views.py"}},
		{"an assertion of Mocha removed", map[string]string{"test/app.js": mocha}, map[string]*string{"test/app.js": text(strings.Replace(mocha, "    assert.ok(app.port)\n", "", 1))}, []string{"assertions removed: test/app.js: starts (2 → 1)"}},
		{"an it.skip in e2e", map[string]string{"e2e/login.ts": mocha}, map[string]*string{"e2e/login.ts": text(strings.Replace(mocha, "  it(", "  it.skip(", 1))}, []string{"skip added: e2e/login.ts: it.skip(\"starts\", function () {"}},
		{"every test of a file taken out", map[string]string{"test/app.js": mocha}, map[string]*string{"test/app.js": text("// Nothing yet.\n")}, []string{"test removed: test/app.js: starts"}},

		{"a helper deleted", map[string]string{"test/helpers.js": helper, "tests/factories.py": "def user():\n    return User()\n"}, map[string]*string{"test/helpers.js": nil, "tests/factories.py": nil}, nil},
		{"a file moved to a folder of tests", map[string]string{"web/app.test.js": mocha}, map[string]*string{"web/app.test.js": nil, "test/app.js": text(mocha + "\n// Moved.\n")}, nil},
		{"a file that is of no test deleted", map[string]string{"web/latest.js": mocha}, map[string]*string{"web/latest.js": nil}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := weakenedBy(t, c.files, c.edits).Lines(); !slices.Equal(got, c.want) {
				t.Errorf("it found %q, not %q", got, c.want)
			}
		})
	}
}
