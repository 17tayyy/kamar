package factory

import (
	"maps"
	"math"
	"path"
	"regexp"
	"slices"
	"strings"
)

// testFunc is a test of a file: its name, where it is, how many assertions it makes, whether it runs a table of cases,
// as it.each does, and so may stand for as many tests as cases it has, and what it says.
type testFunc struct {
	name, file string
	asserts    int
	table      bool
	cases      int
	says       *testText
}

// testText is what the body of a test says, but for what any test does and for its skips: its lines, the words of them
// and, of these, the names, which are no text nor number. Those of a table have the words of its cases too. about are
// the words, each as wordsIn gives it, of what the test calls and gives, and not those of what it expects.
type testText struct{ lines, words, names, about map[string]bool }

// uncounted is how many cases a table has when its file does not say it.
const uncounted = math.MaxInt

// testSpan is where a test is in its file: its decorators start at top and it at start, and what it does is between
// body and end.
type testSpan struct {
	name                  string
	top, start, body, end int
	table                 bool
	cases                 int
}

// testLanguage is the language of a test file by its path, or "" when it is not one kamar reads. One in a folder of
// tests may be none for all its path says: see namedAsTest.
func testLanguage(p string) string {
	if p == "" {
		return ""
	}
	base := strings.ToLower(path.Base(p))
	ext := path.Ext(base)
	switch {
	case strings.HasSuffix(base, "_test.go"):
		return "go"
	case ext == ".py" && (namedAsTest(p) || inTestFolder(p)):
		return "python"
	case slices.Contains([]string{".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".mts", ".cts"}, ext) && (namedAsTest(p) || inTestFolder(p)):
		return "js"
	case ext == ".java" && (strings.HasSuffix(base, "test.java") || strings.HasSuffix(base, "tests.java")):
		return "java"
	}
	return ""
}

// namedAsTest says whether the name of a file says it has tests. One that only is in a folder of tests, such as
// tests/helpers.js, is a file of tests when it has some.
func namedAsTest(p string) bool {
	base := strings.ToLower(path.Base(p))
	if ext := path.Ext(base); ext == ".py" {
		return base == "tests.py" || strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py")
	}
	return strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, ".java") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.")
}

var (
	goTest   = regexp.MustCompile(`(?m)^func ((?:Test|Fuzz|Benchmark|Example)\w*)\(`)
	goRange  = regexp.MustCompile(`\brange[ \t]+`)
	goType   = regexp.MustCompile(`^(?:\*|\[\w*\]|func\([^)]*\)[ \t]*(?:\([^)]*\)[ \t]*)?|[\w.]+)*[ \t]*\{`)
	goParam  = regexp.MustCompile(`\b(\w+)[ \t]+(?:\*testing\.[TBF]|testing\.TB)\b`)
	goNew    = regexp.MustCompile(`\b(\w+)[ \t]*:?=[ \t]*(?:assert|require)\.New\(`)
	goOutput = regexp.MustCompile(`(?mi)^\s*// (?:unordered )?output:`)
	pyTest   = regexp.MustCompile(`(?m)^([ \t]*)(?:async[ \t]+)?def[ \t]+(test\w*)[ \t]*\(`)
	pyDef    = regexp.MustCompile(`(?m)^[ \t]*(?:async[ \t]+)?(?:def|class)\b`)
	pyAssert = regexp.MustCompile(`(?m)(?:^|[;:])[ \t]*assert\b|\bself\.(?:assert\w*|fail)\(|\bpytest\.(?:raises|warns|fail)\(|\bassert_\w*\(`)
	textWord = regexp.MustCompile("\"(?:[^\"\\\\\\n]|\\\\.)*\"|'(?:[^'\\\\\\n]|\\\\.)*'|`[^`]*`|[\\w$]+")
	skipLine = regexp.MustCompile(`\.(?:[sS]kip\w*|xfail|fixme|importorskip)\(`)
	jsMarked = regexp.MustCompile(`^[xf](?:it|test|describe|context|suite)\b`)
	// The matchers of expect, such as expect.any, are no assertion of their own.
	jsAssert = regexp.MustCompile(`\bexpect(?:TypeOf|\.(?:soft|poll|element|fail|unreachable|assertions|hasAssertions))?\s*(?:<[^()]*>)?\(|` +
		`\bassert(?:\.\w+)*\(|\.should\b|\bt\.(?:is|not|deepEqual|true|false|throws|equal|ok)\(`)
	word     = regexp.MustCompile(`^[A-Za-z_$][\w$]*`)
	loopWord = regexp.MustCompile(`^\s(?:async\s+)?for\s`)
	jsWord   = regexp.MustCompile(`^\.\s*(\w+)`)
	jsRegexp = regexp.MustCompile(`(?:^|[(,=:\[!&|?{;+\-*%>~^]|\b(?:return|typeof|case|in|of|do|else|void|delete|await|yield))\s*$`)
)

// jsTest is what calls a test of JavaScript.
const jsTest = `[xf]?(?:it|test)`

// jsModifiers are what may come between it or test and its title, and jsCalled those of them that take arguments first.
var (
	jsModifiers = []string{"skip", "only", "todo", "fails", "failing", "fixme", "concurrent", "sequential", "serial", "parallel", "each", "for", "skipIf", "runIf"}
	jsCalled    = []string{"each", "for", "skipIf", "runIf"}
)

// hasTests says whether a text in language l has a test.
func hasTests(l, text string) bool {
	switch l {
	case "python":
		return pyTest.MatchString(text)
	case "js":
		return len(jsSpans(text, codeOf(l, text))) > 0
	}
	return l != ""
}

// goCalls finds the calls of a method, as a pattern says it, on one of names or on what re names in code.
func goCalls(code, method string, re *regexp.Regexp, names ...string) *regexp.Regexp {
	for _, m := range re.FindAllStringSubmatch(code, -1) {
		if !slices.Contains(names, m[1]) {
			names = append(names, m[1])
		}
	}
	return regexp.MustCompile(`(\b(?:` + strings.Join(names, "|") + `)\.` + method + `\()`)
}

// readTests are the tests of a file in language l, its skips and what they may be of. Of Java, kamar reads no test.
func readTests(l, file, text string) ([]testFunc, []testSkip, []testScope) {
	code := codeOf(l, text)
	var spans []testSpan
	var assert *regexp.Regexp
	switch l {
	case "go":
		// Only what a test says of itself is an assertion: err.Error() and log.Fatal are not.
		spans, assert = goSpans(code), goCalls(code, `(?:Error|Errorf|Fatal|Fatalf|Fail|FailNow)`, goParam, "t")
	case "python":
		spans, assert = pySpans(code), pyAssert
	case "js":
		spans, assert = jsSpans(text, code), jsAssert
	}
	values, calls := namedValues(l, code), testCallsOf(l, code)
	var out []testFunc
	for i := range spans {
		s := &spans[i]
		if i+1 < len(spans) {
			s.end = max(s.body, min(s.end, spans[i+1].top))
		}
		does := code[s.body:s.end]
		f := testFunc{name: s.name, file: file, table: s.table, cases: s.cases, asserts: len(assert.FindAllString(does, -1))}
		if l == "go" {
			for _, call := range goCalls(does, `[A-Z]\w*`, goNew, "assert", "require").FindAllString(does, -1) {
				if !strings.HasSuffix(call, ".New(") {
					f.asserts++
				}
			}
			if strings.HasPrefix(s.name, "Example") && goOutput.MatchString(text[s.body:s.end]) {
				f.asserts++
			}
		}
		f.says = textOf(l, text, code, *s, values, calls)
		out = append(out, f)
	}
	scopes := scopesOf(l, file, text, code, spans)
	of := []testScope{{file, scopeFile, ""}}
	for _, s := range scopes {
		of = append(of, s.testScope)
	}
	return out, skipsOf(l, file, text, code, scopes), of
}

// anyTest are the words of any test, which say nothing of what one is about.
var anyTest = setOf("if else for range in of not is and or with as try except catch switch case return func function def class " +
	"lambda async await const let var new nil null None undefined true false True False err self this t b tt tc page expect assert require " +
	"it test describe Run Error Errorf Fatal Fatalf Helper NoError Equal True False toBe toEqual toStrictEqual not resolves rejects " +
	"assertEqual assertTrue assertFalse assertIn assertIsNone assertRaises pytest raises mark parametrize each done string int struct name")

func setOf(words string) map[string]bool {
	set := map[string]bool{}
	for w := range strings.FieldsSeq(words) {
		set[w] = true
	}
	return set
}

// textOf is what the test at s says in text, whose code is code, gives names to values and has calls.
func textOf(l, text, code string, s testSpan, values []testSpan, calls testCalls) *testText {
	said := testText{lines: map[string]bool{}, words: map[string]bool{}, names: map[string]bool{}}
	add := func(from, to int, lines bool) {
		start := from
		for i := from; i <= to; i++ {
			if i < to && !strings.ContainsRune("\n;{}", rune(code[i])) {
				continue
			}
			// The strings are only in text, but so are the comments, which are left out.
			line := []byte(text[start:i])
			for j := range line {
				if code[start+j] == ' ' {
					line[j] = ' '
				}
			}
			start = i + 1
			if skipLine.Match(line) {
				continue
			}
			says := false
			for _, w := range textWord.FindAllString(string(line), -1) {
				if anyTest[w] {
					continue
				}
				said.words[strings.Trim(w, "\"'`")], says = true, true
				if word.MatchString(w) {
					said.names[w] = true
				}
			}
			if lines && says {
				said.lines[strings.Trim(strings.Join(strings.Fields(string(line)), " "), ", ")] = true
			}
		}
	}
	if s.table {
		add(s.top, s.body, false)
		for _, v := range values {
			if v.end <= s.top && said.names[v.name] {
				add(v.body, v.end, false)
			}
		}
	}
	body := s.body
	if body < len(code) && code[body] == '(' {
		// The title of a test of JavaScript is its name.
		body, _ = firstArgument(code, body)
	}
	end := max(body, s.end)
	said.about = calls.words(l, text[body:end], code[body:end], s.table)
	for word := range said.words {
		// The name of a table is among the words of its cases.
		if word != s.name {
			maps.Copy(said.about, wordsIn(word))
		}
	}
	add(body, end, true)
	return &said
}

func goSpans(code string) []testSpan {
	var out []testSpan
	run := goCalls(code, `Run`, goParam, "t")
	for _, m := range goTest.FindAllStringSubmatchIndex(code, -1) {
		s := testSpan{name: code[m[2]:m[3]], top: m[0], start: m[0], body: closing(code, m[1]-1), end: len(code)}
		if open := strings.IndexByte(code[s.body:], '{'); open >= 0 {
			s.end = closing(code, s.body+open)
		}
		s.table, s.cases = goCases(code[:s.end], s.body, run)
		out = append(out, s)
	}
	return out
}

// goCases says whether the test of Go at the end of code, from body on, runs a subtest, as run finds them, for each of
// a list, and how many the lists have.
func goCases(code string, body int, run *regexp.Regexp) (table bool, cases int) {
	for _, m := range goRange.FindAllStringIndex(code[body:], -1) {
		at := body + m[1]
		n, loop := goList(code, at)
		if n == uncounted {
			loop = at
			if name := word.FindString(code[at:]); name != "" && strings.HasPrefix(strings.TrimLeft(code[at+len(name):], " \t"), "{") {
				if list := listNamed(code[:at], name); list >= 0 {
					n, _ = goList(code, list)
				}
			}
		}
		for depth := 0; loop < len(code) && (depth > 0 || code[loop] != '{'); loop++ {
			switch code[loop] {
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				depth--
			}
		}
		if loop < len(code) && run.MatchString(code[loop:closing(code, loop)]) {
			table = true
			if cases = cases + n; n == uncounted || cases < 0 {
				return true, uncounted
			}
		}
	}
	return table, cases
}

// goList is how many elements the slice, array or map written at code[at] has, and where it ends.
func goList(code string, at int) (int, int) {
	i := at
	if strings.HasPrefix(code[i:], "map[") {
		i += len("map")
	}
	if i >= len(code) || code[i] != '[' {
		return uncounted, at
	}
	i = closing(code, i)
	if strings.HasPrefix(code[i:], "struct") {
		open := strings.IndexByte(code[i:], '{')
		if open < 0 {
			return uncounted, at
		}
		i = closing(code, i+open)
		i += len(code[i:]) - len(strings.TrimLeft(code[i:], " \t"))
		if i >= len(code) || code[i] != '{' {
			return uncounted, at
		}
	} else if t := goType.FindString(code[i:]); t != "" {
		i += len(t) - 1
	} else {
		return uncounted, at
	}
	return elements(code, i), closing(code, i)
}

// pySpans are the tests of a file of Python: each runs to the first line that is no deeper than its def, past those its
// signature or another bracket takes.
func pySpans(code string) []testSpan {
	var out []testSpan
	last, outer := 0, 0
	for _, m := range pyTest.FindAllStringSubmatchIndex(code, -1) {
		s := testSpan{name: code[m[4]:m[5]], top: m[0], start: m[0], body: closing(code, m[1]-1)}
		indent := m[3] - m[2]
		if len(out) > 0 && s.start < out[len(out)-1].end && indent > outer {
			// A function inside a test is part of it, whatever its name.
			continue
		}
		outer = indent
		s.end = pyEnd(code, s.body, indent)
		s.top = pyTop(code, last, m[0], code[m[2]:m[3]])
		s.table, s.cases = pyCases(code, s.top, s.start)
		last = m[1]
		out = append(out, s)
	}
	return out
}

// pyEnd is where the block of Python whose first line goes on at body ends: at the next line no deeper than indent.
func pyEnd(code string, body, indent int) int {
	depth := 0
	for i := body; i < len(code); i++ {
		switch code[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case '\n':
			if code[i-1] == '\\' {
				continue
			}
			line, _, _ := strings.Cut(code[i+1:], "\n")
			if depth <= 0 && strings.TrimSpace(line) != "" && len(line)-len(strings.TrimLeft(line, " \t")) <= indent {
				return i + 1
			}
		}
	}
	return len(code)
}

// pyTop is where the decorators of the def or the class at start begin: after the def or the class before it, which is
// past last, and as deep as itself.
func pyTop(code string, last, start int, indent string) int {
	from := min(last, start)
	if ds := pyDef.FindAllStringIndex(code[from:start], -1); ds != nil {
		from += ds[len(ds)-1][1]
	}
	if at := strings.Index(code[from:start], "\n"+indent+"@"); at >= 0 {
		return from + at + 1
	}
	if from == 0 && strings.HasPrefix(code, "@") {
		return 0
	}
	return start
}

// pyCases says whether the decorators between top and start give a test parameters, and how many cases they make.
func pyCases(code string, top, start int) (bool, int) {
	const mark = ".parametrize("
	table, cases := false, 1
	for i := top; ; {
		n := strings.Index(code[i:start], mark)
		if n < 0 {
			break
		}
		table = true
		i += n + len(mark)
		end, more := firstArgument(code, i-1)
		if !more {
			return true, uncounted
		}
		end++
		end += len(code[end:]) - len(strings.TrimLeft(code[end:], " \t\n"))
		of := listCases(code, end+len(code[end:])-len(strings.TrimPrefix(code[end:], "argvalues=")), i)
		if of == uncounted || of > 0 && cases > uncounted/of {
			return true, uncounted
		}
		cases *= of
	}
	if !table {
		return false, 0
	}
	return true, cases
}

// listCases is how many elements the list at code[at] has, written there or under the name it has before.
func listCases(code string, at, before int) int {
	if name := word.FindString(code[at:]); name != "" {
		if next := strings.TrimLeft(code[at+len(name):], " \t\r\n"); next == "" || next[0] != ')' && next[0] != ',' {
			return uncounted
		}
		at = listNamed(code[:before], name)
	}
	if at < 0 || at >= len(code) || code[at] != '[' && code[at] != '(' {
		return uncounted
	}
	// What is done to a list, such as adding another to it, may change how many it has.
	if after := strings.TrimLeft(code[closing(code, at):], " \t\r\n"); after != "" && strings.ContainsRune(".+*[", rune(after[0])) {
		return uncounted
	}
	return elements(code, at)
}

// listNamed is where the value last given to a name in code starts, or -1.
func listNamed(code, name string) int {
	at := -1
	for _, m := range regexp.MustCompile(`\b`+regexp.QuoteMeta(name)+`[ \t]*(?::[^=\n]*)?=[ \t]*`).FindAllStringIndex(code, -1) {
		if next := code[m[1]:]; next != "" && next[0] != '=' && next[0] != '>' {
			at = m[1]
		}
	}
	return at
}

// elements is how many elements the list that opens at open has, or uncounted when it takes in another, a loop makes
// them or one is a lambda, whose commas are its own.
func elements(code string, open int) int {
	n, depth, some := 0, 0, false
	for i := open; i < len(code); i++ {
		switch c := code[i]; c {
		case '(', '[', '{':
			some = depth > 0
			depth++
		case ')', ']', '}':
			if depth--; depth == 0 {
				if some {
					n++
				}
				return n
			}
		case ',':
			if depth == 1 {
				if some {
					n++
				}
				some = false
			}
		case ' ', '\t', '\r', '\n':
		default:
			if depth == 1 && (strings.HasPrefix(code[i:], "...") || strings.HasPrefix(code[i:], "lambda") || c == '*' && !some || some && loopWord.MatchString(code[i-1:])) {
				return uncounted
			}
			some = true
		}
	}
	return uncounted
}

func jsSpans(text, code string) []testSpan {
	var out []testSpan
	for _, m := range jsCalls(code, jsTest).FindAllStringSubmatchIndex(code, -1) {
		if s, ok := jsSpan(text, code, m[2], m[3]); ok {
			out = append(out, s)
		}
	}
	return out
}

// jsSpan is the test whose it or test is code[start:at], past its modifiers and their arguments, as in
// it.each([1, 2])("adds %i", …); or false when that is no call of a test.
func jsSpan(text, code string, start, at int) (testSpan, bool) {
	s := testSpan{top: start, start: start}
	focused := jsMarked.MatchString(code[start:at])
	modifier := ""
	for {
		at += len(code[at:]) - len(strings.TrimLeft(code[at:], " \t\r\n"))
		if at >= len(code) {
			return s, false
		}
		switch called := slices.Contains(jsCalled, modifier); {
		case code[at] == '.':
			m := jsWord.FindStringSubmatch(code[at:])
			if m == nil || !slices.Contains(jsModifiers, m[1]) {
				return s, false
			}
			modifier = m[1]
			s.table = s.table || modifier == "each" || modifier == "for"
			at += len(m[0])
		case code[at] == '<':
			depth := 0
			for ; at < len(code); at++ {
				if code[at] == '<' {
					depth++
				} else if code[at] == '>' && code[at-1] != '=' {
					if depth--; depth == 0 {
						at++
						break
					}
				}
			}
		case code[at] == '"' && called:
			from := at
			for at < len(code) && code[at] == '"' {
				at++
			}
			// Each row of the table has its values, and the first has the names.
			s.cases = 0
			for row := range strings.SplitSeq(text[from:at], "\n") {
				if strings.Contains(row, "${") {
					s.cases++
				}
			}
			modifier = ""
		case code[at] == '(' && called:
			if modifier == "each" || modifier == "for" {
				open := at + 1 + len(code[at+1:]) - len(strings.TrimLeft(code[at+1:], " \t\r\n"))
				s.cases = listCases(code, open, start)
			}
			at = closing(code, at)
			modifier = ""
		case code[at] == '(':
			s.body, s.end = at, closing(code, at)
			title, more := firstArgument(code, at)
			said := strings.TrimSpace(code[at+1 : title])
			from := at + 1 + strings.Index(code[at+1:title], said)
			s.name = text[from : from+len(said)]
			if len(said) > 1 && strings.Trim(said, `"`) == "" {
				s.name = s.name[1 : len(s.name)-1]
				return s, true
			}
			// A title that is no text is one only for a test with a body: any function may be called it or test.
			// Before a text it is the condition of the skip that Playwright takes inside a test.
			s.name = strings.Join(strings.Fields(s.name), " ")
			reason := more && strings.HasPrefix(strings.TrimLeft(code[title+1:], " \t\r\n"), `"`)
			return s, more && !reason && !focused && s.name != ""
		default:
			return s, false
		}
	}
}

// firstArgument is where the first argument of the call that opens at open ends, and whether there are more.
func firstArgument(code string, open int) (int, bool) {
	depth := 0
	for i := open + 1; i < len(code); i++ {
		switch code[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth < 0 {
				return i, false
			}
		case ',':
			if depth == 0 {
				return i, true
			}
		}
	}
	return len(code), false
}

// closing is where the bracket that opens at open has closed, or the end of code when it never does.
func closing(code string, open int) int {
	depth := 0
	for i := open; i < len(code); i++ {
		switch code[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return len(code)
}

// codeOf is the text of a file in language l with its comments blank and each of its strings, and regular expressions,
// all double quotes, those of several lines a single one: what is left is code, each byte where it was.
func codeOf(l, text string) string {
	out := []byte(text)
	// Each template with no end is read to the end of the file: past a few, they are left as they are.
	endless := 0
	for i := 0; i < len(text); {
		end, with := i+1, byte(0)
		switch c := text[i]; {
		case l == "python" && c == '#', l != "python" && strings.HasPrefix(text[i:], "//"):
			end, with = lineEnd(text, i), ' '
		case l != "python" && strings.HasPrefix(text[i:], "/*"):
			end, with = len(text), ' '
			if n := strings.Index(text[i+2:], "*/"); n >= 0 {
				end = i + 2 + n + 2
			}
		case c == '"', c == '\'', c == '`' && endless < 50, c == '/' && l == "js" && jsRegexp.Match(out[max(0, i-40):i]):
			if e := literalEnd(l, text, i); e > 0 {
				end, with = e, '"'
			} else if c == '`' {
				endless++
			}
		}
		for ; with != 0 && i < end; i++ {
			if with == '"' || out[i] != '\n' {
				out[i] = with
			}
		}
		i = end
	}
	return string(out)
}

func lineEnd(text string, i int) int {
	if n := strings.IndexByte(text[i:], '\n'); n >= 0 {
		return i + n
	}
	return len(text)
}

// literalEnd is where the string or regular expression that starts at text[i] has ended, or 0 when it never does, as an
// apostrophe in the text of an element.
func literalEnd(l, text string, i int) int {
	quote := text[i]
	if triple := strings.Repeat(string(quote), 3); (l == "python" || l == "java") && strings.HasPrefix(text[i:], triple) {
		for j := i + 3; j < len(text); j++ {
			if text[j] == '\\' {
				j++
			} else if strings.HasPrefix(text[j:], triple) {
				return j + 3
			}
		}
		return 0
	}
	if quote == '`' {
		if l == "js" {
			return templateEnd(text, i)
		}
		if n := strings.IndexByte(text[i+1:], '`'); n >= 0 && l == "go" {
			return i + 1 + n + 1
		}
		return 0
	}
	class := false
	for j := i + 1; j < len(text) && text[j] != '\n'; j++ {
		switch c := text[j]; {
		case c == '\\':
			j++
		case quote == '/' && c == '[':
			class = true
		case quote == '/' && c == ']':
			class = false
		case c == quote && !class:
			return j + 1
		}
	}
	return 0
}

// templateEnd is where the template of JavaScript that starts at text[start] has ended, with the code in it and the
// templates in that, or 0 when it never does.
func templateEnd(text string, start int) int {
	// Each template open is how many braces are open in its code, or 0 while in its text.
	open := []int{0}
	for i := start + 1; i < len(text); i++ {
		braces := &open[len(open)-1]
		switch c := text[i]; {
		case c == '\\':
			i++
		case c == '`' && *braces == 0:
			if open = open[:len(open)-1]; len(open) == 0 {
				return i + 1
			}
		case c == '`':
			open = append(open, 0)
		case *braces == 0:
			if strings.HasPrefix(text[i:], "${") {
				*braces = 1
				i++
			}
		case c == '{':
			*braces++
		case c == '}':
			*braces--
		case c == '"' || c == '\'':
			if e := literalEnd("js", text, i); e > 0 {
				i = e - 1
			}
		}
	}
	return 0
}
