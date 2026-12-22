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
