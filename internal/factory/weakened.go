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

// testSkip is a line of a test file that skips a test, or runs some alone.
type testSkip struct{ language, file, line string }

// move is where a test moved from and to.
type move struct{ from, to string }

func weakenedIn(changes []testChange) *Weakened {
	var w Weakened
	var before, after []testFunc
	var skipsBefore, skipsAfter []testSkip
	for _, c := range changes {
		if l := testLanguage(c.Old); l != "" {
			// A test of a file renamed is where the file is now.
			file := c.Old
			if c.New != "" {
				file = c.New
			}
			before = append(before, testsOf(l, file, c.Before)...)
			for _, s := range skipsOf(l, c.Before) {
				skipsBefore = append(skipsBefore, testSkip{l, file, s})
			}
		}
		if l := testLanguage(c.New); l != "" {
			after = append(after, testsOf(l, c.New, c.After)...)
			for _, s := range skipsOf(l, c.After) {
				skipsAfter = append(skipsAfter, testSkip{l, c.New, s})
			}
		}
	}
	fewer, gone, added, moved := pairNamed(before, after)
	for _, f := range fewer {
		addOnce(&w.Fewer, f)
	}
	// A skip is not new when its file had it, or when it came with a test moved from a file that did. Of Java, whose
	// tests kamar does not read, any file will do.
	had := func(s testSkip, from func(b testSkip) bool) bool {
		i := slices.IndexFunc(skipsBefore, func(b testSkip) bool { return b.line == s.line && from(b) })
		if i >= 0 {
			skipsBefore = slices.Delete(skipsBefore, i, i+1)
		}
		return i >= 0
	}
	skipsAfter = slices.DeleteFunc(skipsAfter, func(s testSkip) bool {
		return had(s, func(b testSkip) bool { return b.file == s.file })
	})
	for _, s := range skipsAfter {
		if !had(s, func(b testSkip) bool {
			return moved[move{b.file, s.file}] || s.language == "java" && b.language == "java"
		}) {
			addOnce(&w.Skips, s.file+": "+s.line)
		}
	}
	sum := func(fs []testFunc) int {
		n := 0
		for _, f := range fs {
			n += f.asserts
		}
		return n
	}
	without := func(fs, taken []testFunc) []testFunc {
		fs = slices.Clone(fs)
		for _, t := range taken {
			if i := slices.Index(fs, t); i >= 0 {
				fs = slices.Delete(fs, i, i+1)
			}
		}
		return fs
	}
	deletedFiles := map[string]bool{}
	for _, c := range changes {
		if c.New == "" && testLanguage(c.Old) != "" {
			deletedFiles[c.Old] = false
		}
	}
	// A test renamed, or split into several, tends to stay in its file: each test gone takes first, of the new tests
	// of its file, the one with fewest assertions that has as many, or else the largest of them that make as many
	// together; then, of the new tests left anywhere, the one with fewest that has as many.
	var unpaired []testFunc
	for _, g := range gone {
		if i := slices.IndexFunc(added, func(a testFunc) bool { return a.file == g.file && a.asserts >= g.asserts }); i >= 0 {
			added = slices.Delete(added, i, i+1)
			continue
		}
		var parts []testFunc
		for i := len(added) - 1; i >= 0 && sum(parts) < g.asserts; i-- {
			if added[i].file == g.file {
				parts = append(parts, added[i])
			}
		}
		if len(parts) > 0 && sum(parts) >= g.asserts {
			added = without(added, parts)
			continue
		}
		unpaired = append(unpaired, g)
	}
	for _, g := range unpaired {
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

// pairNamed pairs the tests a change had before it with those of their name after it, and gives those left with fewer
// assertions, each with its own count, those with no pair on either side, the ones of fewest assertions first, and the
// files a test moved between. A test is looked for in its own file, and in the others only when the change leaves its
// file with more or fewer tests of its name: what one file loses, another that gains does not make up for.
func pairNamed(before, after []testFunc) (fewer []string, gone, added []testFunc, moved map[move]bool) {
	moved = map[move]bool{}
	order := func(a, b testFunc) int {
		if a.asserts != b.asserts {
			return a.asserts - b.asserts
		}
		return strings.Compare(a.file+"\x00"+a.name, b.file+"\x00"+b.name)
	}
	gone, added = slices.SortedFunc(slices.Values(before), order), slices.SortedFunc(slices.Values(after), order)
	type place struct{ file, name string }
	more := map[place]int{}
	for _, f := range after {
		more[place{f.file, f.name}]++
	}
	for _, f := range before {
		more[place{f.file, f.name}]--
	}
	anywhere := func(b, a testFunc) bool { return a.name == b.name }
	inFile := func(b, a testFunc) bool { return a.name == b.name && a.file == b.file }
	inFileOfAsMany := func(b, a testFunc) bool { return inFile(b, a) && more[place{b.file, b.name}] == 0 }
	for _, pass := range []struct {
		fits  func(b, a testFunc) bool
		whole bool // only the pairs that lose no assertion
	}{{inFile, true}, {inFileOfAsMany, false}, {anywhere, true}, {inFile, false}, {anywhere, false}} {
		// From the test of most assertions, each takes the one of fewest that has as many, or else the largest.
		for i := len(gone) - 1; i >= 0; i-- {
			b, to := gone[i], -1
			for j, a := range added {
				if !pass.fits(b, a) || pass.whole && a.asserts < b.asserts {
					continue
				}
				to = j
				if pass.whole {
					break
				}
			}
			if to < 0 {
				continue
			}
			a, from := added[to], ""
			if a.file != b.file {
				moved[move{b.file, a.file}] = true
				from = ", from " + b.file
			}
			if a.asserts < b.asserts {
				fewer = append(fewer, fmt.Sprintf("%s: %s%s (%d → %d)", a.file, a.name, from, b.asserts, a.asserts))
			}
			gone, added = slices.Delete(gone, i, i+1), slices.Delete(added, to, to+1)
		}
	}
	slices.Sort(fewer)
	return fewer, gone, added, moved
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
	jsTest   = regexp.MustCompile(`(?:^|[^\w.])[xf]?(?:it|test)(?:\.\w+)*\s*\(\s*(?:"([^"]*)"|'([^']*)'|` + "`([^`]*)`)")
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
	indent, depth, comment := -1, 0, false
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
				name = m[1] + m[2] + m[3]
				depth, comment = parens(line[at[0]:], false)
			} else if cur != nil {
				var d int
				d, comment = parens(line, comment)
				depth += d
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

// parens is how many more parentheses a line of JavaScript opens than it closes, outside its strings, comments and
// regular expressions. Comment says a block comment is open where the line starts, and it returns whether one is open
// where it ends.
func parens(line string, comment bool) (int, bool) {
	rs := []rune(line)
	n := 0
	// last is the last rune outside spaces and comments, which tells a regular expression from a division.
	var last rune
	for i := 0; i < len(rs); i++ {
		c, next := rs[i], rune(0)
		if i+1 < len(rs) {
			next = rs[i+1]
		}
		switch {
		case comment:
			if c == '*' && next == '/' {
				comment = false
				i++
			}
			continue
		case c == '/' && next == '/':
			return n, false
		case c == '/' && next == '*':
			comment = true
			i++
			continue
		case c == '"' || c == '\'' || c == '`':
			i = closing(rs, i, func(r rune) bool { return r == c })
		case c == '/' && (last == 0 || strings.ContainsRune("(,=:[!&|?{};+-*%<>~^", last)):
			inClass := false
			end := closing(rs, i, func(r rune) bool {
				switch r {
				case '[':
					inClass = true
				case ']':
					inClass = false
				}
				return r == '/' && !inClass
			})
			if end < len(rs) {
				i = end
			}
		case c == '(':
			n++
		case c == ')':
			n--
		}
		if c != ' ' && c != '\t' {
			last = c
		}
	}
	return n, comment
}

// closing is where, after rs[start], the first rune that ends is, past the escaped ones, or len(rs) when none does.
func closing(rs []rune, start int, ends func(rune) bool) int {
	for j := start + 1; j < len(rs); j++ {
		if rs[j] == '\\' {
			j++
			continue
		}
		if ends(rs[j]) {
			return j
		}
	}
	return len(rs)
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
