package factory

import (
	"regexp"
	"slices"
	"strings"
)

// testScope is what a skip may be of: a whole file, a group or a class of tests, a test, or a function they call. Its
// path is its name after those of the scopes around it, so two tests of one name in two groups are not the same.
type testScope struct{ file, kind, path string }

// The kinds of a scope.
const (
	scopeFile  = "file"
	scopeGroup = "group"
	scopeTest  = "test"
	scopeFunc  = "function"
)

// scopeSep goes between the names of a path.
const scopeSep = "\x00"

// scopeSpan is where a scope is in its file.
type scopeSpan struct {
	testScope
	testSpan
}

// testSkip is a skip of a file of tests, or what runs some alone: the line it is in, what it is of and what it does,
// whatever its text. It does so always or only under a condition, and to the whole scope or to one case of its table.
type testSkip struct {
	language, line string
	of             testScope
	does           string
	always, part   bool
}

var (
	goFunc    = regexp.MustCompile(`(?m)^func (?:\((?:\w+ )?\*?(\w+)[^)]*\) )?(\w+)`)
	pyBlock   = regexp.MustCompile(`(?m)^([ \t]*)(?:async[ \t]+)?(def|class)[ \t]+(\w+)`)
	pyOneLine = regexp.MustCompile(`^[ \t]*(?:if|elif|else|for|while|except)\b.*:[ \t]*(?:raise[ \t]+)?[\w.]*$`)
	pyKeyword = regexp.MustCompile(`^(\w+)\s*=(?:[^=]|$)`)
	jsGroup   = regexp.MustCompile(`(?:^|[^\w.$])([xf]?(?:describe|context|suite)|(?:it|test)\.describe)\b`)
	jsFunc    = regexp.MustCompile(`\bfunction\b\s*\*?\s*([\w$]+)|\b(?:const|let|var)\s+([\w$]+)\s*(?::[^=\n]*)?=\s*(?:async\b\s*)?(?:function\b|\(|[\w$]+\s*=>)`)
	jsArrow   = regexp.MustCompile(`^\s*(?::[^={\n]*)?=>\s*`)
	jsIf      = regexp.MustCompile(`(?:&&|\|\||\?|:|\belse)$`)
	javaScope = regexp.MustCompile(`\b(?:class|interface|enum|record)\s+(\w+)|\b(\w+)\s*\((?:[^()]|\([^()]*\))*\)\s*(?:throws\s+[\w.,\s]+)?\{`)
	javaWords = []string{"if", "for", "while", "switch", "catch", "synchronized", "try"}
	skipCalls = map[string]*regexp.Regexp{
		"python": regexp.MustCompile(`(\bmark\.(?:skip|skipif|xfail)\b|\bpytest\.(?:skip|xfail|importorskip)\(|` +
			`\bunittest\.(?:skip|skipIf|skipUnless|expectedFailure|SkipTest)\b|@(?:skip|skipIf|skipUnless|expectedFailure)\b|\bself\.skipTest\()`),
		"js": regexp.MustCompile(`(?:^|[^\w.$])((?:it|test|describe|context|suite)(?:\.\w+)*\.(?:skip|only|todo|fails|failing|fixme|skipIf|runIf)\b|` +
			`(?:xit|xtest|xdescribe|xcontext)(?:\.\w+)*\s*[("]|(?:fit|ftest|fdescribe|fcontext)(?:\.\w+)*\s*\(\s*"|(?:this|ctx|t)\.skip\()`),
		"java": regexp.MustCompile(`(@(?:Disabled\w*|Ignore)\b)`),
	}
)

// encloses says whether the scope at path outer is the one at inner or one around it.
func encloses(outer, inner string) bool {
	return outer == "" || outer == inner || strings.HasPrefix(inner, outer+scopeSep)
}

// around is the path of the scope around the one at path.
func around(path string) string {
	return path[:max(0, strings.LastIndex(path, scopeSep))]
}

// scopesOf are the scopes of a file in language l, whose tests are at tests, in the order they start.
func scopesOf(l, file, text, code string, tests []testSpan) []scopeSpan {
	var out []scopeSpan
	at := map[int]testSpan{}
	add := func(kind string, s testSpan) { out = append(out, scopeSpan{testScope{file, kind, s.name}, s}) }
	for _, s := range tests {
		at[s.start] = s
		add(scopeTest, s)
	}
	switch l {
	case "go":
		for _, m := range goFunc.FindAllStringSubmatchIndex(code, -1) {
			if _, ok := at[m[0]]; ok {
				continue
			}
			s := testSpan{name: code[m[4]:m[5]], top: m[0], start: m[0], body: m[1], end: lineEnd(code, m[0])}
			if m[2] >= 0 {
				s.name = code[m[2]:m[3]] + "." + s.name
			}
			if !strings.HasSuffix(strings.TrimSpace(code[s.start:s.end]), "}") {
				if n := strings.Index(code[s.start:], "\n}"); n >= 0 {
					s.end = s.start + n + 2
				}
			}
			add(scopeFunc, s)
		}
		for _, m := range goCalls(code, `Run`, goParam, "t").FindAllStringIndex(code, -1) {
			if title, more := firstArgument(code, m[1]-1); more {
				name := strings.Join(strings.Fields(text[m[1]:title]), " ")
				add(scopeTest, testSpan{name: strings.Trim(name, "\"`"), top: m[0], start: m[0], body: title, end: closing(code, m[1]-1)})
			}
		}
	case "python":
		last, inside := 0, 0
		for _, m := range pyBlock.FindAllStringSubmatchIndex(code, -1) {
			from := last
			last = m[1]
			if m[0] < inside {
				// A function or a class inside a function is part of it.
				continue
			}
			s, ok := at[m[0]]
			if !ok {
				s = testSpan{name: code[m[6]:m[7]], top: pyTop(code, from, m[0], code[m[2]:m[3]]), start: m[0], body: m[1], end: pyEnd(code, m[1], m[3]-m[2])}
			}
			if code[m[4]:m[5]] == "class" {
				add(scopeGroup, s)
				continue
			}
			inside = s.end
			if !ok {
				add(scopeFunc, s)
			}
		}
	case "js":
		for _, m := range jsGroup.FindAllStringSubmatchIndex(code, -1) {
			if s, ok := jsSpan(text, code, m[2], m[3]); ok {
				add(scopeGroup, s)
			}
		}
		for _, m := range jsFunc.FindAllStringSubmatchIndex(code, -1) {
			if s, ok := jsFunction(code, m); ok {
				add(scopeFunc, s)
			}
		}
	case "java":
		for _, m := range javaScope.FindAllStringSubmatchIndex(code, -1) {
			s := testSpan{top: m[0], start: m[0], body: m[1], end: len(code)}
			if open := strings.IndexByte(code[m[1]-1:], '{'); open >= 0 {
				s.end = closing(code, m[1]-1+open)
			}
			if m[2] >= 0 {
				s.name = code[m[2]:m[3]]
				add(scopeGroup, s)
			} else if s.name = code[m[4]:m[5]]; !slices.Contains(javaWords, s.name) {
				add(scopeTest, s)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b scopeSpan) int { return a.start - b.start })
	var open []scopeSpan
	for i := range out {
		for len(open) > 0 && open[len(open)-1].end <= out[i].start {
			open = open[:len(open)-1]
		}
		if len(open) > 0 {
			out[i].path = open[len(open)-1].path + scopeSep + out[i].path
		}
		open = append(open, out[i])
	}
	return out
}

// jsFunction is the function of JavaScript with a name that jsFunc found at m.
func jsFunction(code string, m []int) (testSpan, bool) {
	s := testSpan{top: m[0], start: m[0], body: m[1]}
	arrow := false
	if m[2] >= 0 {
		s.name = code[m[2]:m[3]]
	} else {
		s.name = code[m[4]:m[5]]
		arrow = strings.HasSuffix(code[m[0]:m[1]], "=>")
	}
	if !arrow {
		open := strings.IndexByte(code[m[1]-1:], '(')
		if open < 0 {
			return s, false
		}
		s.body = closing(code, m[1]-1+open)
		if strings.HasSuffix(code[m[0]:m[1]], "(") {
			// A value in brackets is a function only with an arrow after them.
			n := len(jsArrow.FindString(code[s.body:]))
			if n == 0 {
				return s, false
			}
			s.body += n
			arrow = true
		}
	}
	rest := code[s.body:]
	if arrow && !strings.HasPrefix(strings.TrimLeft(rest, " \t\r\n"), "{") {
		s.end = lineEnd(code, s.body)
		return s, true
	}
	open := strings.IndexByte(rest, '{')
	if open < 0 {
		return s, false
	}
	s.end = closing(code, s.body+open)
	return s, true
}

// skipsOf are the skips of a file in language l whose scopes are at scopes, each with its line as it reads without
// spaces around.
func skipsOf(l, file, text, code string, scopes []scopeSpan) []testSkip {
	re := skipCalls[l]
	if l == "go" {
		re = goCalls(code, `(?:Skip|Skipf|SkipNow)`, goParam, "t")
	}
	if re == nil {
		return nil
	}
	var out []testSkip
	for _, m := range re.FindAllStringSubmatchIndex(code, -1) {
		at := m[2]
		start := strings.LastIndexByte(text[:at], '\n') + 1
		s := testSkip{language: l, line: clip(strings.TrimSpace(text[start:lineEnd(text, at)]), 120), of: testScope{file, scopeFile, ""}}
		of := scopeSpan{testSpan: testSpan{end: len(code)}}
		for _, c := range scopes {
			if l == "java" {
				// What an annotation is of comes after it.
				if c.start > at {
					of, s.of = c, c.testScope
					break
				}
			} else if c.top <= at && at < c.end {
				of, s.of = c, c.testScope
			}
		}
		s.does, s.always = skipDoes(l, code, code[at:m[3]], m[3])
		switch l {
		case "go":
			s.always = braces(code[of.top:at]) <= 1
		case "python":
			s.always = s.always && !pyUnderCondition(code, of, at)
			if open := strings.LastIndex(code[of.top:at], "param("); open >= 0 {
				s.part = closing(code, of.top+open+len("param")) > at
			}
		case "js":
			if of.start != at || s.of.kind == scopeFile || s.of.kind == scopeFunc {
				deep := 1
				if s.of.kind == scopeFile {
					deep = 0
				}
				s.always = s.always && braces(code[of.top:at]) <= deep && !jsUnderCondition(code[of.top:at])
			}
		}
		out = append(out, s)
	}
	return out
}

// skipDoes is what the call or the decorator of a skip does, two ways to write the same being one, and whether it does
// it always, by its name and by what it is given in the brackets after at.
func skipDoes(l, code, call string, at int) (does string, always bool) {
	given := ""
	if open := at + len(code[at:]) - len(strings.TrimLeft(code[at:], " \t\r\n")); strings.HasSuffix(call, "(") || open < len(code) && code[open] == '(' {
		if strings.HasSuffix(call, "(") {
			open = at - 1
		}
		end, _ := firstArgument(code, open)
		given = strings.TrimSpace(code[min(open+1, end):end])
	}
	text := given == "" || strings.Trim(given, `"`) == ""
	name := strings.Trim(call, "@(\" \t\r\n")
	first, _, _ := strings.Cut(name, ".")
	name = name[strings.LastIndexByte(name, '.')+1:]
	switch l {
	case "python":
		if k := pyKeyword.FindStringSubmatch(given); k != nil {
			if k[1] == "condition" {
				given = strings.TrimSpace(given[strings.IndexByte(given, '=')+1:])
			} else {
				text = true
			}
		}
		switch name {
		case "skipif", "skipIf":
			return "skip", given == "True"
		case "skipUnless":
			return "skip", given == "False"
		case "importorskip":
			return "skip", false
		case "xfail":
			return "xfail", text || given == "True"
		case "expectedFailure":
			return "xfail", true
		}
		return "skip", true
	case "js":
		switch {
		case strings.HasPrefix(first, "x"):
			return "skip", true
		case strings.HasPrefix(first, "f"):
			return "only", true
		}
		switch name {
		case "skipIf":
			return "skip", given == "true"
		case "runIf":
			return "skip", given == "false"
		case "skip", "fixme":
			// The skip that Playwright takes inside a test, or a group, may have its condition first.
			_, titled := jsSpan(code, code, at-len(call), at-len(call)+len(first))
			return "skip", text || given == "true" || titled
		case "failing":
			return "fails", true
		}
		return name, true
	case "java":
		return "skip", name == "Disabled" || name == "Ignore"
	}
	return "skip", true
}

// braces is how many braces code leaves open.
func braces(code string) int { return strings.Count(code, "{") - strings.Count(code, "}") }

// jsUnderCondition says whether what comes after code runs only when a condition before it, with no braces, holds.
func jsUnderCondition(code string) bool {
	code = strings.TrimRight(code, " \t\r\n")
	if !strings.HasSuffix(code, ")") {
		return jsIf.MatchString(code)
	}
	depth := 0
	for i := len(code) - 1; i >= 0; i-- {
		switch code[i] {
		case ')', ']', '}':
			depth++
		case '(', '[', '{':
			if depth--; depth == 0 {
				before := strings.TrimRight(code[:i], " \t\r\n")
				return before == "if" || strings.HasSuffix(before, "if") && !word.MatchString(before[len(before)-3:])
			}
		}
	}
	return false
}

// pyUnderCondition says whether what is at code[at] is in a block inside of, or after a condition in its own line.
func pyUnderCondition(code string, of scopeSpan, at int) bool {
	if at < of.start {
		return false
	}
	body := of.body
	if of.kind != "" {
		body = lineEnd(code, body)
		if at < body {
			return false
		}
	}
	indent := func(i int) int { return len(code[i:]) - len(strings.TrimLeft(code[i:], " \t")) }
	first, line, depth := -1, body, 0
	if of.kind == "" {
		first = 0
	}
	for i := body; i < at; i++ {
		switch code[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case '\n':
			if depth <= 0 && (i == 0 || code[i-1] != '\\') {
				line = i + 1
			}
		case ' ', '\t', '\r':
		default:
			if first < 0 {
				first = indent(line)
			}
		}
	}
	return first >= 0 && indent(line) > first || pyOneLine.MatchString(code[line:at])
}

// newSkips are the skips after a change that were not there before it. One was when what it is of had it, or had one
// that does the same with another text, under its name or, renamed or moved, under one the change takes out; when the
// scope around had it for all its tests; or when the same line comes from a function its test may call or goes to one.
// had and has are the scopes of the files before and after, and moved the files that tests moved between.
func newSkips(before, after []testSkip, had, has map[testScope]bool, moved map[move]bool) []testSkip {
	covers := func(b, a testSkip) bool {
		return b.language == a.language && b.does == a.does && (b.always || !a.always) && (!b.part || a.part)
	}
	renamed := func(b, a testSkip) bool { return b.of.kind == a.of.kind && !has[b.of] && !had[a.of] }
	inFile := func(b, a testSkip) bool { return b.of.file == a.of.file && renamed(b, a) }
	inAnother := func(b, a testSkip) bool {
		return renamed(b, a) && (b.of.path == a.of.path || moved[move{b.of.file, a.of.file}])
	}
	sameLine := func(same func(b, a testSkip) bool) func(b, a testSkip) bool {
		return func(b, a testSkip) bool { return b.line == a.line && same(b, a) }
	}
	owned := func(b, a testSkip) bool { return b.of == a.of && covers(b, a) }
	for _, pass := range []struct {
		same func(b, a testSkip) bool
		many bool // one before stands for all it covers after
	}{
		{same: sameLine(owned)},
		{same: owned},
		{same: sameLine(func(b, a testSkip) bool { return inFile(b, a) && covers(b, a) })},
		{same: func(b, a testSkip) bool { return inFile(b, a) && covers(b, a) }},
		{same: sameLine(func(b, a testSkip) bool {
			if b.of.file != a.of.file {
				return false
			}
			if a.of.kind == scopeFunc {
				// Whether the test calls it under a condition is not known.
				return b.of.kind != scopeFunc && b.does == a.does && encloses(around(a.of.path), b.of.path)
			}
			return b.of.kind == scopeFunc && covers(b, a) && encloses(around(b.of.path), a.of.path)
		})},
		{same: func(b, a testSkip) bool {
			return b.of.file == a.of.file && b.part && a.part && covers(b, a) && (encloses(b.of.path, a.of.path) || encloses(a.of.path, b.of.path))
		}},
		{many: true, same: func(b, a testSkip) bool {
			if b.does == "only" || b.part || b.of.kind == scopeFunc || !covers(b, a) || !encloses(b.of.path, a.of.path) {
				return false
			}
			was := testScope{b.of.file, a.of.kind, a.of.path}
			return b.of.file == a.of.file || had[was] && !has[was] && !had[a.of]
		}},
		{same: sameLine(func(b, a testSkip) bool { return inAnother(b, a) && covers(b, a) })},
		{same: func(b, a testSkip) bool { return inAnother(b, a) && covers(b, a) }},
		// Of Java, whose tests kamar does not read, any other file will do.
		{same: sameLine(func(b, a testSkip) bool {
			return b.language == "java" && a.language == "java" && b.of.file != a.of.file
		})},
	} {
		after = slices.DeleteFunc(slices.Clone(after), func(a testSkip) bool {
			i := slices.IndexFunc(before, func(b testSkip) bool { return pass.same(b, a) })
			if i >= 0 && !pass.many {
				before = slices.Delete(slices.Clone(before), i, i+1)
			}
			return i >= 0
		})
	}
	return after
}
