package factory

import (
	"context"
	"fmt"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Weakened is what a change takes away from its tests, as its diff over its base shows it: the test files it deletes,
// the tests it removes, the tests left with fewer assertions and the skips it adds. A test renamed or moved, or an
// assertion changed for another, is none of them.
type Weakened struct {
	Deleted []string `json:",omitempty"`
	Removed []string `json:",omitempty"`
	Fewer   []string `json:",omitempty"`
	Skips   []string `json:",omitempty"`
}

// Any says the change weakens a test.
func (w *Weakened) Any() bool {
	return w != nil && len(w.Deleted)+len(w.Removed)+len(w.Fewer)+len(w.Skips) > 0
}

// Lines are the findings, each in a line, as a reviewer reads them.
func (w *Weakened) Lines() []string {
	if w == nil {
		return nil
	}
	var out []string
	for _, d := range w.Deleted {
		out = append(out, "test file deleted: "+d)
	}
	for _, r := range w.Removed {
		out = append(out, "test removed: "+r)
	}
	for _, f := range w.Fewer {
		out = append(out, "assertions removed: "+f)
	}
	for _, s := range w.Skips {
		out = append(out, "skip added: "+s)
	}
	return out
}

// WeakenedTests finds what the change in dir takes away from its tests, from git diff base...HEAD.
func WeakenedTests(ctx context.Context, dir, base string) (*Weakened, error) {
	git := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.quotePath=false"}, args...)...).Output()
		return string(out), err
	}
	from, err := git("merge-base", base, "HEAD")
	if err != nil {
		return nil, fmt.Errorf("finding where the change starts from %s: %w", base, err)
	}
	from = strings.TrimSpace(from)
	status, err := git("diff", "--name-status", "-M", "--no-color", base+"...HEAD")
	if err != nil {
		return nil, err
	}
	var changes []testChange
	for _, line := range strings.Split(strings.TrimSpace(status), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		var c testChange
		switch kind := fields[0]; {
		case strings.HasPrefix(kind, "R") && len(fields) == 3:
			c.Old, c.New = fields[1], fields[2]
		case kind == "D":
			c.Old = fields[1]
		case kind == "A":
			c.New = fields[1]
		default:
			c.Old, c.New = fields[1], fields[1]
		}
		if testLanguage(c.Old) == "" && testLanguage(c.New) == "" {
			continue
		}
		if c.Old != "" {
			if c.Before, err = git("show", from+":"+c.Old); err != nil {
				return nil, err
			}
		}
		if c.New != "" {
			if c.After, err = git("show", "HEAD:"+c.New); err != nil {
				return nil, err
			}
		}
		changes = append(changes, c)
	}
	return weakenedIn(changes), nil
}

// testChange is a test file as the base has it, at Old, and as the change leaves it, at New; a path is empty when the
// file is not on that side.
type testChange struct {
	Old, New      string
	Before, After string
}

// testFunc is a test of a file: its name, where it is and how many assertions it makes.
type testFunc struct {
	name, file string
	asserts    int
}

func weakenedIn(changes []testChange) *Weakened {
	var w Weakened
	var before, after []testFunc
	skipsBefore := map[string]int{}
	var skipsAfter []string
	for _, c := range changes {
		if l := testLanguage(c.Old); l != "" {
			before = append(before, testsOf(l, c.Old, c.Before)...)
			for _, s := range skipsOf(l, c.Before) {
				skipsBefore[s]++
			}
		}
		if l := testLanguage(c.New); l != "" {
			after = append(after, testsOf(l, c.New, c.After)...)
			for _, s := range skipsOf(l, c.After) {
				skipsAfter = append(skipsAfter, c.New+": "+s)
			}
		}
	}
	for _, s := range skipsAfter {
		_, line, _ := strings.Cut(s, ": ")
		if skipsBefore[line] > 0 {
			skipsBefore[line]--
			continue
		}
		addOnce(&w.Skips, s)
	}
	byName := func(fs []testFunc) map[string][]testFunc {
		m := map[string][]testFunc{}
		for _, f := range fs {
			m[f.name] = append(m[f.name], f)
		}
		return m
	}
	old, now := byName(before), byName(after)
	// What is left of a name on one side once the tests of the same name on the other are paired with them.
	var gone, added []testFunc
	for name, fs := range old {
		kept := now[name]
		for i, f := range fs {
			if i < len(kept) {
				if kept[i].asserts < f.asserts {
					addOnce(&w.Fewer, fmt.Sprintf("%s: %s (%d → %d)", kept[i].file, name, f.asserts, kept[i].asserts))
				}
				continue
			}
			gone = append(gone, f)
		}
	}
	for name, fs := range now {
		if n := len(old[name]); len(fs) > n {
			added = append(added, fs[n:]...)
		}
	}
	slices.SortFunc(gone, func(a, b testFunc) int { return strings.Compare(a.file+a.name, b.file+b.name) })
	slices.SortFunc(added, func(a, b testFunc) int { return b.asserts - a.asserts })
	deletedFiles := map[string]bool{}
	for _, c := range changes {
		if c.New == "" && testLanguage(c.Old) != "" {
			deletedFiles[c.Old] = false
		}
	}
	for _, g := range gone {
		// A new test with as many assertions stands for one renamed or moved.
		if i := slices.IndexFunc(added, func(a testFunc) bool { return a.asserts >= g.asserts }); i >= 0 {
			added = slices.Delete(added, i, i+1)
			continue
		}
		if _, ok := deletedFiles[g.file]; ok {
			deletedFiles[g.file] = true
			continue
		}
		addOnce(&w.Removed, g.file+": "+g.name)
	}
	for _, c := range changes {
		if lost, ok := deletedFiles[c.Old]; ok && (lost || len(testsOf(testLanguage(c.Old), c.Old, c.Before)) == 0) {
			addOnce(&w.Deleted, c.Old)
		}
	}
	if !w.Any() {
		return nil
	}
	return &w
}

func addOnce(list *[]string, item string) {
	if !slices.Contains(*list, item) && len(*list) < maxListed {
		*list = append(*list, item)
	}
}

// testLanguage is the language of a test file by its path, or "" when it is not one kamar reads.
func testLanguage(p string) string {
	if p == "" {
		return ""
	}
	base := strings.ToLower(path.Base(p))
	ext := path.Ext(base)
	switch {
	case strings.HasSuffix(base, "_test.go"):
		return "go"
	case ext == ".py" && (strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py")):
		return "python"
	case slices.Contains([]string{".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".mts", ".cts"}, ext) &&
		(strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") || strings.Contains(strings.ToLower(p), "__tests__/")):
		return "js"
	case ext == ".java" && (strings.HasSuffix(base, "test.java") || strings.HasSuffix(base, "tests.java")):
		return "java"
	}
	return ""
}

var (
	goTest   = regexp.MustCompile(`^func ((?:Test|Fuzz|Benchmark|Example)\w*)\(`)
	pyTest   = regexp.MustCompile(`^(\s*)(?:async\s+)?def (test\w*)\s*\(`)
	jsTest   = regexp.MustCompile(`(?:^|[^\w.])(?:it|test)(?:\.\w+)*\s*\(\s*(?:"([^"]*)"|'([^']*)'|` + "`([^`]*)`)")
	goAssert = regexp.MustCompile(`\b\w+\.(?:Error|Errorf|Fatal|Fatalf|Fail|FailNow)\(|\b(?:assert|require)\.\w+\(`)
	pyAssert = regexp.MustCompile(`^\s*assert\b|\bself\.assert\w*\(|\bself\.fail\(|\bpytest\.(?:raises|warns|fail)\(|\.assert_\w+\(`)
	jsAssert = regexp.MustCompile(`\bexpect(?:\.\w+)?\(|\bassert(?:\.\w+)?\(|\.should\b|\bt\.(?:is|not|deepEqual|true|false|throws|equal|ok)\(`)
	// A skip starts its line, so that one in a string, as a test of skips has, does not count.
	skipLine = map[string]*regexp.Regexp{
		"go":     regexp.MustCompile(`^\s*\w+\.(?:Skip|Skipf|SkipNow)\(`),
		"python": regexp.MustCompile(`^\s*(?:@pytest\.mark\.(?:skip|skipif|xfail)\b|pytest\.(?:skip|xfail)\(|@unittest\.(?:skip|skipIf|skipUnless|expectedFailure)\b|self\.skipTest\()`),
		"js":     regexp.MustCompile(`^\s*(?:(?:it|test|describe|context|suite)(?:\.\w+)*\.(?:skip|only|todo|fails)\b|(?:xit|xtest|xdescribe|xcontext|fit|fdescribe|ftest)\s*\()`),
		"java":   regexp.MustCompile(`^\s*@(?:Disabled|Ignore)\b`),
	}
)

// testsOf are the tests of a file in language l: each runs to the end of its body as Go and Python mark it, or to the
// next test in JavaScript.
func testsOf(l, file, text string) []testFunc {
	lines := strings.Split(text, "\n")
	var out []testFunc
	var cur *testFunc
	indent := -1
	assert := map[string]*regexp.Regexp{"go": goAssert, "python": pyAssert, "js": jsAssert}[l]
	if assert == nil {
		// Of Java, kamar reads only the skips.
		return nil
	}
	for _, line := range lines {
		name := ""
		switch l {
		case "go":
			if m := goTest.FindStringSubmatch(line); m != nil {
				name = m[1]
			} else if cur != nil && strings.HasPrefix(line, "}") {
				cur = nil
				continue
			}
		case "python":
			if m := pyTest.FindStringSubmatch(line); m != nil {
				name, indent = m[2], len(m[1])
			} else if cur != nil && strings.TrimSpace(line) != "" && len(line)-len(strings.TrimLeft(line, " \t")) <= indent {
				cur = nil
			}
		case "js":
			if m := jsTest.FindStringSubmatch(line); m != nil {
				name = m[1] + m[2] + m[3]
			}
		}
		if name != "" {
			out = append(out, testFunc{name: name, file: file})
			cur = &out[len(out)-1]
		}
		if cur != nil && assert.MatchString(line) {
			cur.asserts++
		}
	}
	return out
}

// skipsOf are the lines of a file in language l that skip a test, or run some alone, as they read without spaces
// around.
func skipsOf(l, text string) []string {
	re := skipLine[l]
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if re != nil && re.MatchString(line) {
			out = append(out, clip(strings.TrimSpace(line), 120))
		}
	}
	return out
}
