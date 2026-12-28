package reason

import (
	"bytes"
	"encoding/json"
	"go/scanner"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// aCase is a text as kamar has written it, with what it is sorted by. The app's test reads the same ones.
type aCase struct {
	Text    string
	Counts  Code
	Part    string
	Reasons []struct {
		Code Code
		Args map[string]string
	}
}

func cases(t *testing.T) []aCase {
	t.Helper()
	data, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cs []aCase
	if err := json.Unmarshal(data, &cs); err != nil {
		t.Fatal(err)
	}
	return cs
}

// sorted checks that c sorts text as the case says.
func sorted(t *testing.T, c catalogue, text string, want aCase) {
	t.Helper()
	got := c.of(text)
	same := len(got) == len(want.Reasons)
	for i := range got {
		same = same && got[i].Code == want.Reasons[i].Code && maps.Equal(got[i].Args, want.Reasons[i].Args)
	}
	if !same {
		t.Errorf("%q reads as %+v, not %+v", text, got, want.Reasons)
	}
	if code := c.codeOf(text); code != want.Counts {
		t.Errorf("%q counts as %q, not %q", text, code, want.Counts)
	}
	if part := c.partOf(text); part != want.Part {
		t.Errorf("%q ended in %q, not %q", text, part, want.Part)
	}
}

// The texts here are frozen: the tasks that ended before keep them, so one that changes stays in its reason's was.
func TestTheTextsKamarHasWrittenKeepTheirCodes(t *testing.T) {
	seen := map[Code]bool{}
	for _, c := range cases(t) {
		sorted(t, known, c.Text, c)
		for _, r := range c.Reasons {
			seen[r.Code] = true
		}
	}
	for _, e := range known.Reasons {
		if !seen[e.Code] {
			t.Errorf("no case has %s", e.Code)
		}
	}
	for told, code := range map[string]Code{
		"Kamar: the CI of your pull request #7 failed on commit abc":                   CIFailed,
		"Kamar: the base of your pull request #7, main, moved on":                      BaseConflicts,
		"Kamar: what came into the base of your pull request breaks it: #7, main":      BaseBroke,
		"Kamar: the user stored the secret API_KEY.":                                   SecretStored,
		"On reviewing the pull request, kamar found decisions it made that go against": DecisionsAgainst,
	} {
		for _, e := range known.Told {
			if Tells(told, e.Code) != (e.Code == code) {
				t.Errorf("%q tells %s: %v", told, e.Code, e.Code != code)
			}
		}
	}
}

func TestChangingATextDoesNotChangeHowItIsSorted(t *testing.T) {
	var changed catalogue
	if err := json.Unmarshal(file, &changed); err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]entry{changed.Reasons, changed.Told} {
		for i := range list {
			list[i].Was = append(list[i].Was, list[i].Text)
			list[i].Text = "in other words " + string(list[i].Code) + " of " + strings.Join(arg.FindAllString(list[i].Text, -1), " and ") + "!"
		}
	}
	data, err := json.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	after, err := read(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases(t) {
		sorted(t, after, c.Text, c)
		var said []string
		for _, r := range c.Reasons {
			if r.Code == "" {
				said = append(said, r.Args[what])
				continue
			}
			var args []any
			for name, value := range r.Args {
				args = append(args, name, value)
			}
			text := after.text(r.Code, args...)
			if after.entry(r.Code).Detail && r.Args[what] != "" {
				text += ": " + r.Args[what]
			}
			said = append(said, text)
		}
		text := strings.Join(said, "; ")
		if c.Counts != "" && text == c.Text {
			t.Errorf("%q did not change", text)
		}
		sorted(t, after, text, c)
	}
	for _, e := range after.Told {
		if !after.tells(e.Text+" #7", e.Code) || !after.tells(e.Was[0]+" #7", e.Code) {
			t.Errorf("%s is not told by its new text and its old one", e.Code)
		}
	}
}

func TestTheCodesAreThoseOfTheList(t *testing.T) {
	src, err := os.ReadFile("reason.go")
	if err != nil {
		t.Fatal(err)
	}
	var named, listed []string
	for _, m := range regexp.MustCompile(`(?m)^\t\w+ +Code = "(\w+)"$`).FindAllSubmatch(src, -1) {
		named = append(named, string(m[1]))
	}
	for _, e := range slices.Concat(known.Reasons, known.Told) {
		listed = append(listed, string(e.Code))
		if e.As != "" {
			known.entry(e.As)
		}
	}
	slices.Sort(named)
	slices.Sort(listed)
	if !slices.Equal(named, listed) || len(slices.Compact(listed)) != len(named) {
		t.Errorf("the codes of reason.go are\n%v\nand those of reasons.json\n%v", named, listed)
	}
}

func TestTheAppReadsTheSameReasons(t *testing.T) {
	const copied = "../../ui/src/work/reasons.json"
	app, err := os.ReadFile(copied)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(app, file) {
		t.Errorf("%s is not internal/reason/reasons.json: copy it there", copied)
	}
}

// A reason written by hand would be sorted by nothing once its text changed.
func TestNobodyWritesAReasonByHand(t *testing.T) {
	filled := strings.NewReplacer("%d", "1", "%s", "x", "%v", "x", "%w", "x", "%q", "x")
	for _, root := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var s scanner.Scanner
			files := token.NewFileSet()
			s.Init(files.AddFile(path, -1, len(src)), src, nil, 0)
			for {
				at, tok, lit := s.Scan()
				if tok == token.EOF {
					return nil
				}
				text, err := strconv.Unquote(lit)
				if tok != token.STRING || err != nil {
					continue
				}
				text = filled.Replace(text)
				// With an x after it, for one that goes on with + and what is particular to the task.
				for _, said := range []string{text, text + "x"} {
					if code := CodeOf(said); code != "" && said != string(code) {
						t.Errorf("%s writes the reason %s by hand: say it with its code", files.Position(at), code)
						break
					}
				}
				for _, e := range known.Told {
					if strings.HasPrefix(text, e.Text) {
						t.Errorf("%s writes what kamar tells for %s by hand: say it with its code", files.Position(at), e.Code)
					}
				}
			}
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// A report's Why has a code: the factory, and what follows its pull requests, write it with this package, or join two
// that have one.
func TestTheReportsSayWhyWithACode(t *testing.T) {
	wrote := regexp.MustCompile(`(?m)\br\.Why = (?:true, )?(?:"", )?(.*)$`)
	n := 0
	for _, dir := range []string{"../factory", "../queue", "../watch"} {
		files, err := filepath.Glob(dir + "/*.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range wrote.FindAllSubmatch(src, -1) {
				says := string(m[1])
				if strings.HasPrefix(says, "false, ") {
					continue
				}
				n++
				if !strings.HasPrefix(says, "reason.") && !strings.HasPrefix(says, "joinWhy(") && says != "why" {
					t.Errorf("%s has a report's Why be %s: say it with a code", path, says)
				}
			}
		}
	}
	if n < 10 {
		t.Errorf("only %d places write a report's Why", n)
	}
}
