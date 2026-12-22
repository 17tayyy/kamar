package factory

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestATestIsAboutWhatItCallsAndNotWhatItExpects(t *testing.T) {
	in := map[string]string{
		"go":     "package app\n\nfunc TestIt(t *testing.T) {\n%\n}\n",
		"python": "def test_it():\n    %\n",
		"js":     "it(\"does\", async () => {\n  %\n})\n",
	}
	for _, c := range []struct{ l, body, want string }{
		{"js", "expect(() => store.find(\"ana\")).toThrow()", "ana find"},
		{"js", "expect(store.find(\"ana\")).not.toBeNull()", "ana find"},
		{"js", "await expect(load(\"one\")).rejects\n    .toThrow(Missing(\"two\"))\n  close()", "close load one"},
		{"js", "expect(render(<LoginPage />).text()).toContain(\"closed\")", "login page render text"},
		{"js", "assert.strictEqual(store.find(\"ana\"), none(\"two\"))", "ana find"},
		{"js", "cy.visit(\"/login\").should(\"have.text\", title(\"home\"))", "login visit"},
		{"js", "const want = \"closed\"\n  expect(state).toBe(want)", ""},
		{"python", "assert client.get(\"/login\").state == State(\"open\")", "get login"},
		{"python", "assert \"gone\" in read(\"log\"), explain(\"why\")", "log read"},
		{"python", "assert not client.has(\"ana\")", "ana has"},
		{"python", "with pytest.raises(LockedError, match=\"locked\"):\n        client.login(\"ana\")", "ana login"},
		{"python", "self.assertEqual(parse(\"one\"), first(\"two\"))", "one parse"},
		{"python", "mailer.assert_called_once_with(\"ana\")", ""},
		{"go", "\tif err := srv.Login(user); !errors.Is(err, errLocked) {\n\t\tt.Fatal(\"not locked\", explain(err))\n\t}", "login"},
		{"go", "\tassert.Equal(t, \"open\", srv.State(\"door\"))", "door state"},
		{"go", "\tif !strings.Contains(srv.Page(\"login\"), \"closed\") {\n\t\tt.Error()\n\t}", "login page"},
		{"go", "\tfor _, c := range []string{\"one\", \"two\"} {\n\t\tt.Run(c, func(t *testing.T) {\n\t\t\tparse(c)\n\t\t})\n\t}", "one parse t testing two"},
	} {
		tests, _, _ := readTests(c.l, "app", strings.Replace(in[c.l], "%", c.body, 1))
		if len(tests) != 1 {
			t.Errorf("%s: it read %d tests", c.body, len(tests))
			continue
		}
		if got := strings.Join(slices.Sorted(maps.Keys(tests[0].says.about)), " "); got != c.want {
			t.Errorf("%s: it is about %q, not %q", c.body, got, c.want)
		}
	}
}
