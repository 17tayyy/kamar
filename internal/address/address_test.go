package address

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// written is each address kamar's server writes, by the function that builds it.
var written = map[string]string{
	"Task":        Task("t1"),
	"Pull":        Pull("acme/shop", 7),
	"Page":        Page("p1"),
	"Guard":       Guard("g1"),
	"Proposal":    Proposal("7"),
	"Board":       Board(),
	"Yesterday":   Yesterday(),
	"NextRelease": NextRelease(),
	"Notices":     Notices(),
	"GitHub":      GitHub(),
	"Keys":        Keys("https://github.com/acme/shop"),
}

// The app's tests open those of testdata/addresses.json, so one that is not there, or is not what kamar writes, would
// have no place in the app without anything failing.
func TestTheAppIsToldOfEveryAddress(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "address.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Name.IsExported() && f.Name.Name != "Of" && written[f.Name.Name] == "" {
			t.Errorf("%s builds an address that is not in written: add it, and to testdata/addresses.json", f.Name.Name)
		}
	}
	data, err := os.ReadFile("testdata/addresses.json")
	if err != nil {
		t.Fatal(err)
	}
	var told map[string]string
	if err := json.Unmarshal(data, &told); err != nil {
		t.Fatal(err)
	}
	for name, path := range written {
		if told[name] != path {
			t.Errorf("testdata/addresses.json has %q for %s, and kamar writes %q", told[name], name, path)
		}
	}
	for name := range told {
		if written[name] == "" {
			t.Errorf("testdata/addresses.json has %s, which kamar does not write", name)
		}
	}
}

func TestOf(t *testing.T) {
	for _, c := range [][3]string{
		{"https://kamar.example.org", Task("t1"), "https://kamar.example.org/tasks/t1"},
		{" https://kamar.example.org/ ", Board(), "https://kamar.example.org/"},
		{"", Task("t1"), ""},
		{" ", Task("t1"), ""},
	} {
		if got := Of(c[0], c[1]); got != c[2] {
			t.Errorf("Of(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// ofTheApp is an address of the app, or the start of one, as it is written in the code. Those kamar's server answers at are
// under /api, or have the method before them.
var ofTheApp = regexp.MustCompile(`^/(tasks|pulls|pages|guards|schedules|settings|brain|chat|inbox|review|releases|memory|metrics|agents)([/?#].*)?$|^/\?(work|view|open|settings)=`)

// Paths of other services, and what the interface was served at, by the file they are in.
var others = map[string][]string{
	"internal/github/github.go": {"/pulls", "/pulls?state=open&head="},
	"internal/api/github.go":    {"/settings/apps/new?state="},
	"internal/remote/remote.go": {"/inbox"},
}

// everyText goes over the texts of the code of the server and the terminal, those of the tests aside.
func everyText(t *testing.T, see func(name string, line int, text string)) {
	t.Helper()
	root := filepath.Join("..", "..")
	read := 0
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			name, _ := filepath.Rel(root, path)
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, path, nil, 0)
			if err != nil {
				return err
			}
			read++
			ast.Inspect(file, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil {
						see(filepath.ToSlash(name), set.Position(lit.Pos()).Line, s)
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if read < 100 {
		t.Fatalf("it read %d files", read)
	}
}

func TestNoAddressOfTheAppIsWrittenElsewhere(t *testing.T) {
	everyText(t, func(name string, line int, s string) {
		if name != "internal/address/address.go" && ofTheApp.MatchString(s) && !slices.Contains(others[name], s) {
			t.Errorf("%s:%d writes %q: build it in internal/address", name, line, s)
		}
	})
}

// ofBefore are the names the app of before gave its pages, as a text says them, and its agent, but for the author of a
// change of the brain.
var ofBefore = regexp.MustCompile(`(?i)bandeja|\b(the|your|its|an) inbox\b|(trust|confianza|factory|fábrica) ›|(settings|ajustes)( ›|,) (repositor|github|linear|agentes de|factory|fábrica|brain|cerebro|chat)|\bstrange (proposes|propone|asks|hears|te|will|is)\b|\b(tell|ask|de|a|by) strange\b`)

// The review of the inbox and its marks stay in the server until they go from it whole.
var ofTheReview = []string{"internal/factory/inboxreview.go", "internal/api/inboxreview.go", "internal/store/marks.go"}

// What a tool answers, a refusal or a notice is read by the user too, as the help and the descriptions are.
func TestNoTextOfTheServerNamesAPageOfBefore(t *testing.T) {
	everyText(t, func(name string, line int, s string) {
		if slices.Contains(ofTheReview, name) || strings.HasPrefix(name, "internal/settings/") && regexp.MustCompile(`(?i)(inbox review|review of the inbox|the inbox, the rest stay out|repaso)`).MatchString(s) {
			return
		}
		if m := ofBefore.FindString(s); m != "" {
			t.Errorf("%s:%d names %q: %s", name, line, m, s)
		}
	})
}
