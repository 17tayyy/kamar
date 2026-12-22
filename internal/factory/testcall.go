package factory

import (
	"maps"
	"regexp"
	"strings"
)

// testCalls finds, in the code of a file, the calls that only say what a test expects: those of told say nothing else,
// as t.Fatal and pytest.raises do, and those of looked are given what they look at too, as assert.Equal is.
type testCalls struct{ told, looked []*regexp.Regexp }

var (
	goLooked = regexp.MustCompile(`\b(?:errors\.(?:Is|As)|strings\.(?:Contains|HasPrefix|HasSuffix|EqualFold)|reflect\.DeepEqual|(?:slices|maps|bytes)\.Equal|cmp\.(?:Diff|Equal))\(`)
	pyTold   = regexp.MustCompile(`\bpytest\.(?:raises|warns|fail)\(`)
	pyLooked = regexp.MustCompile(`\bself\.(?:assert\w*|fail)\(|\bassert_\w*\(`)
	pySays   = regexp.MustCompile(`(?m)(?:^|[;:])[ \t]*assert\b`)
	pyThan   = regexp.MustCompile(`[=!<>]=|[<>]|\b(?:not[ \t]+)?in\b|\bis\b`)
	jsExpect = regexp.MustCompile(`\bexpect(?:\w*|\.\w+)\s*(?:<[^()<>]*>)?\(`)
	jsLooked = regexp.MustCompile(`\bassert(?:\.\w+)*\(|\bt\.(?:is|not|deepEqual|true|false|throws|equal|ok)\(`)
	jsShould = regexp.MustCompile(`\.should\b`)
	jsLink   = regexp.MustCompile(`^\s*\??\.\s*\w+\s*(?:<[^()<>]*>)?`)
	// A call, an element of JSX, or a string as codeOf leaves it.
	called = regexp.MustCompile(`([\p{L}_$][\w$]*)[ \t]*(?:<[^<>()]*>)?\(|\B<([A-Z][\w.]*)|"+`)
)

func testCallsOf(l, code string) testCalls {
	switch l {
	case "go":
		return testCalls{[]*regexp.Regexp{goCalls(code, `(?:Error|Errorf|Fatal|Fatalf|Fail|FailNow|Log|Logf|Skip|Skipf|SkipNow)`, goParam, "t")},
			[]*regexp.Regexp{goCalls(code, `[A-Z]\w*`, goNew, "assert", "require"), goLooked}}
	case "python":
		return testCalls{[]*regexp.Regexp{pyTold}, []*regexp.Regexp{pyLooked}}
	case "js":
		return testCalls{nil, []*regexp.Regexp{jsExpect, jsLooked}}
	}
	return testCalls{}
}

// words are those of what a test calls and of the texts it gives, its body being text and code: what it is about, and
// not what it expects of it, which may change with no other test in its place. A table may give a text anywhere.
func (c testCalls) words(l, text, code string, table bool) map[string]bool {
	left := []byte(code)
	blank := func(from, to int) {
		for i := from; i < to; i++ {
			left[i] = ' '
		}
	}
	// look leaves, of a call that says what a test expects, the first of its arguments that calls something.
	look := func(at, open int) {
		blank(at, open)
		for from, more, found := open, true, false; more; {
			var to int
			to, more = firstArgument(code, from)
			if found || !called.MatchString(strings.ReplaceAll(code[from+1:to], `"`, " ")) {
				blank(from+1, to)
			} else {
				found = true
			}
			from = to
		}
	}
	for _, re := range c.looked {
		for _, m := range re.FindAllStringIndex(code, -1) {
			look(m[0], m[1]-1)
			if re == jsExpect {
				blank(closing(code, m[1]-1), linksEnd(code, closing(code, m[1]-1)))
			}
		}
	}
	for _, re := range c.told {
		for _, m := range re.FindAllStringIndex(code, -1) {
			blank(m[0], closing(code, m[1]-1))
		}
	}
	switch l {
	case "js":
		for _, m := range jsShould.FindAllStringIndex(code, -1) {
			blank(m[0], linksEnd(code, m[0]))
		}
	case "python":
		for _, m := range pySays.FindAllStringIndex(code, -1) {
			end := valueEnd(l, code, m[1])
			if says, _ := firstArgument(code, m[1]-1); says < end {
				blank(says, end)
				end = says
			}
			for _, than := range pyThan.FindAllStringIndex(code[m[1]:end], -1) {
				before, after := code[m[1]:m[1]+than[0]], code[m[1]+than[1]:end]
				if strings.Count(before, "(")+strings.Count(before, "[") != strings.Count(before, ")")+strings.Count(before, "]") {
					continue
				}
				if called.MatchString(strings.ReplaceAll(before, `"`, " ")) {
					blank(end-len(after), end)
				} else {
					blank(m[1], m[1]+len(before))
				}
				break
			}
		}
	}
	words := map[string]bool{}
	var open []byte
	at := 0
	for _, m := range called.FindAllSubmatchIndex(left, -1) {
		for ; at < m[0]; at++ {
			switch left[at] {
			case '(', '[', '{':
				open = append(open, left[at])
			case ')', ']', '}':
				open = open[:max(0, len(open)-1)]
			}
		}
		switch {
		case m[2] >= 0:
			if name := string(left[m[2]:m[3]]); !anyTest[name] {
				maps.Copy(words, wordsIn(name))
			}
		case m[4] >= 0:
			maps.Copy(words, wordsIn(string(left[m[4]:m[5]])))
		case table || len(open) > 0 && open[len(open)-1] == '(':
			maps.Copy(words, wordsIn(text[m[0]:m[1]]))
		}
	}
	return words
}

// linksEnd is where what is chained at i in JavaScript ends, as .not.toBe(1) is to an expect.
func linksEnd(code string, i int) int {
	for {
		link := jsLink.FindStringIndex(code[i:])
		if link == nil {
			return i
		}
		if i += link[1]; i < len(code) && code[i] == '(' {
			i = closing(code, i)
		}
	}
}
