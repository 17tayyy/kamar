package factory

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// testFunc is a test of a file: its name, where it is, how many assertions it makes, and whether it runs a table of
// cases, as it.each does, and so may stand for several tests.
type testFunc struct {
	name, file string
	asserts    int
	table      bool
}

// testSpan is where a test is in its file: it starts at start, and what it does is between body and end.
type testSpan struct {
	name             string
	start, body, end int
	table            bool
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
	goTest   = regexp.MustCompile(`(?m)^func ((?:Test|Fuzz|Benchmark|Example)\w*)\(`)
	goTable  = regexp.MustCompile(`(?s)\brange\b.*\.Run\(`)
	goParam  = regexp.MustCompile(`\b(\w+)[ \t]+(?:\*testing\.[TBF]|testing\.TB)\b`)
	goNew    = regexp.MustCompile(`\b(\w+)[ \t]*:?=[ \t]*(?:assert|require)\.New\(`)
	goOutput = regexp.MustCompile(`(?mi)^\s*// (?:unordered )?output:`)
	pyTest   = regexp.MustCompile(`(?m)^([ \t]*)(?:async[ \t]+)?def[ \t]+(test\w*)[ \t]*\(`)
	pyDef    = regexp.MustCompile(`(?m)^[ \t]*(?:async[ \t]+)?(?:def|class)\b`)
	pyAssert = regexp.MustCompile(`(?m)(?:^|[;:])[ \t]*assert\b|\bself\.(?:assert\w*|fail)\(|\bpytest\.(?:raises|warns|fail)\(|\bassert_\w*\(`)
	jsTest   = regexp.MustCompile(`(?:^|[^\w.$])([xf]?(?:it|test))\b`)
	// The matchers of expect, such as expect.any, are no assertion of their own.
	jsAssert = regexp.MustCompile(`\bexpect(?:TypeOf|\.(?:soft|poll|element|fail|unreachable|assertions|hasAssertions))?\s*(?:<[^()]*>)?\(|` +
		`\bassert(?:\.\w+)*\(|\.should\b|\bt\.(?:is|not|deepEqual|true|false|throws|equal|ok)\(`)
	jsWord    = regexp.MustCompile(`^\.\s*(\w+)`)
	jsRegexp  = regexp.MustCompile(`(?:^|[(,=:\[!&|?{;+\-*%>~^]|\b(?:return|typeof|case|in|of|do|else|void|delete|await|yield))\s*$`)
	skipCalls = map[string]*regexp.Regexp{
		"python": regexp.MustCompile(`(\bmark\.(?:skip|skipif|xfail)\b|\bpytest\.(?:skip|xfail|importorskip)\(|` +
			`\bunittest\.(?:skip|skipIf|skipUnless|expectedFailure|SkipTest)\b|@(?:skip|skipIf|skipUnless|expectedFailure)\b|\bself\.skipTest\()`),
		"js": regexp.MustCompile(`(?:^|[^\w.$])((?:it|test|describe|context|suite)(?:\.\w+)*\.(?:skip|only|todo|fails|failing|fixme|skipIf|runIf)\b|` +
			`(?:xit|xtest|xdescribe|xcontext)(?:\.\w+)*\s*[("]|(?:fit|ftest|fdescribe|fcontext)(?:\.\w+)*\s*\(\s*"|(?:this|ctx|t)\.skip\()`),
		"java": regexp.MustCompile(`(@(?:Disabled\w*|Ignore)\b)`),
	}
)

// jsModifiers are what may come between it or test and its title, and jsCalled those of them that take arguments first.
var (
	jsModifiers = []string{"skip", "only", "todo", "fails", "failing", "fixme", "concurrent", "sequential", "serial", "each", "for", "skipIf", "runIf"}
	jsCalled    = []string{"each", "for", "skipIf", "runIf"}
)

// goCalls finds the calls of a method, as a pattern says it, on one of names or on what re names in code.
func goCalls(code, method string, re *regexp.Regexp, names ...string) *regexp.Regexp {
	for _, m := range re.FindAllStringSubmatch(code, -1) {
		if !slices.Contains(names, m[1]) {
			names = append(names, m[1])
		}
	}
	return regexp.MustCompile(`(\b(?:` + strings.Join(names, "|") + `)\.` + method + `\()`)
}

// testsOf are the tests of a file in language l. Of Java, kamar reads only the skips.
func testsOf(l, file, text string) []testFunc {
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
	var out []testFunc
	for i, s := range spans {
		if i+1 < len(spans) {
			s.end = max(s.body, min(s.end, spans[i+1].start))
		}
		does := code[s.body:s.end]
		f := testFunc{name: s.name, file: file, table: s.table, asserts: len(assert.FindAllString(does, -1))}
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
		out = append(out, f)
	}
	return out
}

func goSpans(code string) []testSpan {
	var out []testSpan
	for _, m := range goTest.FindAllStringSubmatchIndex(code, -1) {
		s := testSpan{name: code[m[2]:m[3]], start: m[0], body: closing(code, m[1]-1), end: len(code)}
		if open := strings.IndexByte(code[s.body:], '{'); open >= 0 {
			s.end = closing(code, s.body+open)
		}
		s.table = goTable.MatchString(code[s.body:s.end])
		out = append(out, s)
	}
	return out
}

// pySpans are the tests of a file of Python: each runs to the first line that is no deeper than its def, past those its
// signature or another bracket takes.
func pySpans(code string) []testSpan {
	var out []testSpan
	last, outer := 0, 0
	for _, m := range pyTest.FindAllStringSubmatchIndex(code, -1) {
		s := testSpan{name: code[m[4]:m[5]], start: m[0], body: closing(code, m[1]-1), end: len(code)}
		indent, depth := m[3]-m[2], 0
		if len(out) > 0 && s.start < out[len(out)-1].end && indent > outer {
			// A function inside a test is part of it, whatever its name.
			continue
		}
		outer = indent
	lines:
		for i := s.body; i < len(code); i++ {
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
					s.end = i + 1
					break lines
				}
			}
		}
		// Its decorators are what comes after the def or the class before it.
		above := code[min(last, m[0]):m[0]]
		if ds := pyDef.FindAllStringIndex(above, -1); ds != nil {
			above = above[ds[len(ds)-1][1]:]
		}
		s.table = strings.Contains(above, ".parametrize(")
		last = m[1]
		out = append(out, s)
	}
	return out
}

func jsSpans(text, code string) []testSpan {
	var out []testSpan
	for _, m := range jsTest.FindAllStringSubmatchIndex(code, -1) {
		if s, ok := jsSpan(text, code, m[2], m[3]); ok {
			out = append(out, s)
		}
	}
	return out
}

// jsSpan is the test whose it or test is code[start:at], past its modifiers and their arguments, as in
// it.each([1, 2])("adds %i", …); or false when that is no call of a test.
func jsSpan(text, code string, start, at int) (testSpan, bool) {
	s := testSpan{start: start}
	focused := code[start] == 'x' || code[start] == 'f'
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
			for at < len(code) && code[at] == '"' {
				at++
			}
			modifier = ""
		case code[at] == '(' && called:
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
			s.name = strings.Join(strings.Fields(s.name), " ")
			return s, more && !focused && s.name != ""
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

// skipsOf are the lines of a file in language l that skip a test, or run some alone, as they read without spaces
// around.
func skipsOf(l, text string) []string {
	code := codeOf(l, text)
	re := skipCalls[l]
	if l == "go" {
		re = goCalls(code, `(?:Skip|Skipf|SkipNow)`, goParam, "t")
	}
	if re == nil {
		return nil
	}
	var out []string
	end := -1
	for _, m := range re.FindAllStringSubmatchIndex(code, -1) {
		if m[2] <= end {
			continue
		}
		start := strings.LastIndexByte(text[:m[2]], '\n') + 1
		end = lineEnd(text, m[2])
		out = append(out, clip(strings.TrimSpace(text[start:end]), 120))
	}
	return out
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
