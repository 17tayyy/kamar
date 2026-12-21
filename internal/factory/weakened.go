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
// assertion changed for another, is none of them. Unread is why kamar could not read them, which counts as weakening
// them: kamar does not merge by itself what it could not look at.
type Weakened struct {
	Deleted []string `json:",omitempty"`
	Removed []string `json:",omitempty"`
	Fewer   []string `json:",omitempty"`
	Skips   []string `json:",omitempty"`
	Unread  string   `json:",omitempty"`
}

// Any says the change weakens a test, or kamar could not tell.
func (w *Weakened) Any() bool {
	return w != nil && (len(w.Deleted)+len(w.Removed)+len(w.Fewer)+len(w.Skips) > 0 || w.Unread != "")
}

// CheckTests keeps in r.Weakened what the change of r's worktree takes away from its tests, or why kamar could not
// read them. A report with no worktree folder is left as it is.
func CheckTests(ctx context.Context, r *Report) {
	if r.Worktree.Dir == "" {
		return
	}
	w, err := WeakenedTests(ctx, r.Worktree.Dir, r.Worktree.Base)
	if err != nil {
		w = &Weakened{Unread: clip(err.Error(), 200)}
	}
	r.Weakened = w
}

// Lines are the findings, each in a line, as a reviewer reads them.
func (w *Weakened) Lines() []string {
	if w == nil {
		return nil
	}
	var out []string
	if w.Unread != "" {
		out = append(out, "tests kamar could not read: "+w.Unread)
	}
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
	sum := func(fs []testFunc) int {
		n := 0
		for _, f := range fs {
			n += f.asserts
		}
		return n
	}
	// Tests of the same name are taken together, wherever they are and in whatever order: what a name loses in
	// assertions goes with the tests of it that are gone, or else is fewer assertions.
	var gone, added []testFunc
	for name, fs := range old {
		kept := now[name]
		lost := sum(fs) - sum(kept)
		if len(kept) >= len(fs) {
			if lost > 0 {
				addOnce(&w.Fewer, fmt.Sprintf("%s: %s (%d → %d)", kept[0].file, name, sum(fs), sum(kept)))
			}
			continue
		}
		for i := range len(fs) - len(kept) {
			g := fs[len(kept)+i]
			g.asserts = 0
			if i == 0 {
				g.asserts = max(lost, 0)
			}
			gone = append(gone, g)
		}
	}
	for name, fs := range now {
		if n := len(old[name]); len(fs) > n {
			added = append(added, fs[n:]...)
		}
	}
	// Each test gone, the one with fewest assertions first, takes the new test with fewest that has as many.
	slices.SortFunc(gone, func(a, b testFunc) int {
		if a.asserts != b.asserts {
			return a.asserts - b.asserts
		}
		return strings.Compare(a.file+a.name, b.file+b.name)
	})
	slices.SortFunc(added, func(a, b testFunc) int { return a.asserts - b.asserts })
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
// end of its call in JavaScript.
func testsOf(l, file, text string) []testFunc {
	lines := strings.Split(text, "\n")
	var out []testFunc
	var cur *testFunc
	indent, depth := -1, 0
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
			if at := jsTest.FindStringSubmatchIndex(line); at != nil {
				m := jsTest.FindStringSubmatch(line)
				name, depth = m[1]+m[2]+m[3], parens(line[at[0]:])
			} else if cur != nil {
				depth += parens(line)
			}
		}
		if name != "" {
			out = append(out, testFunc{name: name, file: file})
			cur = &out[len(out)-1]
		}
		if cur != nil && assert.MatchString(line) {
			cur.asserts++
		}
		if l == "js" && depth <= 0 {
			// The call of the test closed: what follows, such as a hook or a helper, is none of its.
			cur = nil
		}
	}
	return out
}

// parens is how many more parentheses a line of JavaScript opens than it closes, outside its strings.
func parens(line string) int {
	n := 0
	var quote rune
	escaped := false
	for _, c := range line {
		switch {
		case escaped:
			escaped = false
		case quote != 0 && c == '\\':
			escaped = true
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'' || c == '`':
			quote = c
		case c == '(':
			n++
		case c == ')':
			n--
		}
	}
	return n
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
