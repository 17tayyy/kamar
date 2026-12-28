package words

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var name = regexp.MustCompile(`\{[a-z]+\}`)

func TestEveryTextIsInBothLanguages(t *testing.T) {
	for k := range count {
		en, es := English.Say(k), Spanish.Say(k)
		t.Logf("%-88s | %s", en, es)
		if en == "" || es == "" {
			t.Errorf("text %d is not in both languages: %q, %q", k, en, es)
		}
		if en == es {
			t.Errorf("%q says the same in both languages", en)
		}
		if !slices.Equal(name.FindAllString(en, -1), name.FindAllString(es, -1)) {
			t.Errorf("%q and %q do not have the same names in them", en, es)
		}
	}
}

// says are the calls and the fields of the app's own code that show a text to the user.
var says = []string{"Add", "AddSubmenu", "AddCheckbox", "AddButton", "SetTitle", "SetMessage", "SetTooltip", "Title", "Body"}

func TestTheAppSaysNothingButItsWords(t *testing.T) {
	files, err := filepath.Glob("../*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no code of the app", err)
	}
	literal := func(file string, what string, e ast.Expr) {
		ast.Inspect(e, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if f, ok := call.Fun.(*ast.SelectorExpr); ok && f.Sel.Name == "Say" {
					return false
				} else if ok && f.Sel.Name == "Error" && len(call.Args) == 0 {
					t.Errorf("%s: %s says the text of an error, which is in English and for the log", file, what)
				}
			}
			if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING && regexp.MustCompile(`\pL{2}`).MatchString(l.Value) && l.Value != `"Kamar"` {
				t.Errorf("%s: %s says %s, which is not in app/words", file, what, l.Value)
			}
			return true
		})
	}
	seen := 0
	for _, file := range files {
		tree, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if f, ok := n.Fun.(*ast.SelectorExpr); ok && slices.Contains(says, f.Sel.Name) && len(n.Args) > 0 {
					seen++
					literal(file, f.Sel.Name, n.Args[0])
				}
			case *ast.KeyValueExpr:
				if f, ok := n.Key.(*ast.Ident); ok && slices.Contains(says, f.Name) {
					literal(file, f.Name, n.Value)
				}
			}
			return true
		})
	}
	if seen < 15 {
		t.Errorf("found only %d texts: the app shows them in another way now", seen)
	}
}

func TestTheWordsOfTheInterfaceAreItsWords(t *testing.T) {
	files, err := filepath.Glob("../../ui/src/strings/*.ts")
	if err != nil || len(files) == 0 {
		t.Fatal("no words of the interface", err)
	}
	var ui strings.Builder
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		ui.Write(data)
	}
	for key, k := range map[string]Key{
		"frame.idea":                  NoteIdea,
		"board.queued.machine_paused": Paused,
		"set.m.pausedOpen":            PausedOpen,
		"set.m.resumed":               Started,
	} {
		for _, l := range []Lang{English, Spanish} {
			if want := `"` + key + `": "` + l.Say(k) + `"`; !strings.Contains(ui.String(), want) {
				t.Errorf("ui/src/strings does not say %s", want)
			}
		}
	}
	for part, k := range map[string]Key{"set.m.pause.forever": OpenLetEnd, "set.s.computers": NoWorkHere} {
		for _, m := range regexp.MustCompile(`"`+regexp.QuoteMeta(part)+`": "([^"]+)"`).FindAllStringSubmatch(ui.String(), -1) {
			if !strings.Contains(English.Say(k)+Spanish.Say(k), m[1]) {
				t.Errorf("the app does not say %q as the interface does", m[1])
			}
		}
	}
}

func TestTheLanguageIsTheFirstOfWindowsThatTheAppSpeaks(t *testing.T) {
	for _, c := range []struct {
		preferred []string
		want      Lang
	}{
		{[]string{"es-ES", "en-US"}, Spanish},
		{[]string{"en-GB", "es-ES"}, English},
		{[]string{"es_MX.UTF-8"}, Spanish},
		{[]string{"ca-ES", "es-ES", "en-US"}, Spanish},
		{[]string{"fr-FR"}, English},
		{[]string{"est-EE"}, English},
		{nil, English},
	} {
		if got := Of(c.preferred); got != c.want {
			t.Errorf("%v is %s, not %s", c.preferred, got, c.want)
		}
	}
}
