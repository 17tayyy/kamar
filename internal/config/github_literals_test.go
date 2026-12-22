package config

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The address of GitHub is the user's to configure, so the code never writes it: it asks config.GitHubNow, and the
// interface the settings. Only this package's github.go has github.com's.

var (
	gitHubHost = regexp.MustCompile(`(?i)\bgithub\.com\b|\bgithubusercontent\.com\b`)
	// goModule is the path of a Go module or package on GitHub, which is a name and no address.
	goModule = regexp.MustCompile(`^github\.com/[\w.-]+/[\w./-]+$`)
	// example is an address a text gives as an example, of the made-up owner acme.
	example    = regexp.MustCompile(`(https://|git@)github\.com[/:]acme/[\w.-]+`)
	tsComment  = regexp.MustCompile(`(?sm:(?:^|[\s{(])/\*.*?\*/)|(?m:^\s*//.*$)|(?m:\s//\s.*$)`)
	regexpDots = strings.NewReplacer(`\.`, ".", `\/`, "/")
)

// elsewhere are the files whose addresses are of github.com wherever the user's GitHub is, and why.
var elsewhere = map[string]string{
	"internal/upgrade/signature.go":      "kamar's own versions are signed by its workflow on github.com",
	"internal/repo/repotest/repotest.go": "only tests use it, to keep them off github.com",
}

// lfsSpec is the name of the format of Git LFS's pointers, which is no address kamar asks.
const lfsSpec = "version https://git-lfs.github.com/spec/v1"

func writesGitHub(literal string) bool {
	if goModule.MatchString(literal) || literal == lfsSpec {
		return false
	}
	return gitHubHost.MatchString(example.ReplaceAllString(regexpDots.Replace(literal), ""))
}

func inGo(t *testing.T, name string, src []byte) []string {
	t.Helper()
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, name, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.BasicLit:
			if n.Kind != token.STRING {
				return true
			}
			if s, err := strconv.Unquote(n.Value); err == nil && writesGitHub(s) {
				found = append(found, set.Position(n.Pos()).String()+": "+n.Value)
			}
		}
		return true
	})
	return found
}

func inInterface(name string, src []byte) []string {
	var found []string
	blank := tsComment.ReplaceAllStringFunc(string(src), func(c string) string { return strings.Repeat("\n", strings.Count(c, "\n")) })
	for i, line := range strings.Split(blank, "\n") {
		if writesGitHub(line) {
			found = append(found, name+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
		}
	}
	return found
}

// isInterface says whether a file is code of what the user sees: kamar's interface, or the plugin's hooks.
func isInterface(rel string) bool {
	return (strings.HasPrefix(rel, "ui/src/") || strings.HasPrefix(rel, "plugin/hooks/")) &&
		(strings.HasSuffix(rel, ".ts") || strings.HasSuffix(rel, ".tsx")) && !strings.Contains(rel, ".test.")
}

func TestNoAddressOfGitHubIsWrittenByHand(t *testing.T) {
	root := filepath.Join("..", "..")
	read, hooks := 0, 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if n := d.Name(); n == "node_modules" || n == "dist" || n == "third_party" || n == "testdata" || (strings.HasPrefix(n, ".") && path != root) {
				return filepath.SkipDir
			}
			return nil
		}
		isGo := strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") && rel != "internal/config/github.go" && elsewhere[rel] == ""
		isUI := isInterface(rel)
		if !isGo && !isUI {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		read++
		if strings.HasPrefix(rel, "plugin/hooks/") {
			hooks++
		}
		found := inInterface(rel, src)
		if isGo {
			found = inGo(t, rel, src)
		}
		for _, f := range found {
			t.Errorf("%s\n\twrites the address of GitHub: take it from config.GitHubNow, or in the interface from the settings", f)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read < 300 || hooks == 0 {
		t.Errorf("read %d files only, %d of them the plugin's: is %s the repository?", read, hooks, root)
	}
}

func TestAnAddressOfGitHubWrittenByHandIsFound(t *testing.T) {
	const pre = "package x\n\nimport _ \"github.com/acme/api\"\n\n// See https://github.com/acme/api.\n"
	for src, want := range map[string]int{
		pre + "var a = \"https://api.github.com\"":                         1,
		pre + "var a = \"https://github.com/\" + name":                     1,
		pre + "var a = host == \"github.com\"":                             1,
		pre + "var a = regexp.MustCompile(`^git@github\\.com:(.+)$`)":      1,
		pre + "var a = \"https://raw.githubusercontent.com/x\"":            1,
		pre + "var a = \"github.com/17tayyy/kamar/internal/config\"":       0,
		pre + "var a = \"a URL, such as https://github.com/acme/api.git\"": 0,
	} {
		if got := inGo(t, "x.go", []byte(src)); len(got) != want {
			t.Errorf("%s\nfound %v, not %d", src, got, want)
		}
	}
	for src, want := range map[string]int{
		`const url = "https://github.com/settings/tokens";`:      1,
		`const m = /github\.com\/([^/]+)\/pull/.exec(url);`:      1,
		"// From https://github.com/someone/thing.\nconst a = 1": 0,
		"// A comment.\nconst a = \"https://github.com/\" + b":   1,
		"const a = \"x/**\";\nconst b = \"github.com\"; // */":   1,
	} {
		if got := inInterface("x.ts", []byte(src)); len(got) != want {
			t.Errorf("%s\nfound %v, not %d", src, got, want)
		}
	}
}
