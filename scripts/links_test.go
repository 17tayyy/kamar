package scripts

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

var (
	fence      = regexp.MustCompile("^ {0,3}(```+|~~~+)")
	inlineCode = regexp.MustCompile("`[^`]*`")
	heading    = regexp.MustCompile(`^ {0,3}#{1,6}[ \t]+(.+?)[ \t]*#*$`)
	// linkTo finds where a link or an image goes: [text](to), [name]: to, and href or src in HTML.
	linkTo     = regexp.MustCompile(`\]\(\s*<?([^\s)>]+)|^ {0,3}\[[^\]]+\]:\s*<?([^\s>]+)|\b(?:href|src)="([^"]+)"`)
	linkText   = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	ownAnchor  = regexp.MustCompile(`\b(?:id|name)="([^"]+)"`)
	withScheme = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*:|//)`)
)

// prose is the lines of a Markdown text with those of its code blocks empty.
func prose(text string) []string {
	lines := strings.Split(text, "\n")
	open := ""
	for i, l := range lines {
		m := fence.FindStringSubmatch(l)
		switch {
		case open == "" && m != nil:
			open, lines[i] = m[1], ""
		case open != "":
			if m != nil && strings.HasPrefix(m[1], open) {
				open = ""
			}
			lines[i] = ""
		}
	}
	return lines
}

// anchors are the sections of a Markdown text as GitHub names them in its links.
func anchors(text string) map[string]bool {
	has := map[string]bool{}
	for _, l := range prose(text) {
		for _, m := range ownAnchor.FindAllStringSubmatch(inlineCode.ReplaceAllString(l, ""), -1) {
			has[m[1]] = true
		}
		m := heading.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		name := strings.Map(func(r rune) rune {
			switch {
			case r == ' ':
				return '-'
			case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
				return unicode.ToLower(r)
			}
			return -1
		}, linkText.ReplaceAllString(m[1], "$1"))
		one := name
		for n := 1; has[one]; n++ {
			one = fmt.Sprintf("%s-%d", name, n)
		}
		has[one] = true
	}
	return has
}

// brokenLinks says which links of files, paths under root, to other files of root or to a section lead nowhere. It
// leaves alone those to other sites.
func brokenLinks(root string, files ...string) ([]string, error) {
	var broken []string
	for _, file := range files {
		text, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			return nil, err
		}
		for i, l := range prose(string(text)) {
			for _, m := range linkTo.FindAllStringSubmatch(inlineCode.ReplaceAllString(l, "`"), -1) {
				to := m[1] + m[2] + m[3]
				if withScheme.MatchString(to) {
					continue
				}
				if why := leadsNowhere(root, file, to); why != "" {
					broken = append(broken, fmt.Sprintf("%s:%d: %s: %s", file, i+1, to, why))
				}
			}
		}
	}
	return broken, nil
}

// leadsNowhere says why the link to of file goes nowhere, or nothing when it goes somewhere.
func leadsNowhere(root, file, to string) string {
	path, section, _ := strings.Cut(to, "#")
	at := file
	if path != "" {
		at = filepath.Join(filepath.Dir(file), filepath.FromSlash(path))
		if strings.HasPrefix(path, "/") {
			at = filepath.FromSlash(strings.TrimPrefix(path, "/"))
		}
	}
	if !filepath.IsLocal(at) {
		return "it goes out of the repository"
	}
	if _, err := os.Stat(filepath.Join(root, at)); err != nil {
		return "there is no such file"
	}
	if section == "" || filepath.Ext(at) != ".md" {
		return ""
	}
	text, err := os.ReadFile(filepath.Join(root, at))
	if err != nil {
		return err.Error()
	}
	if !anchors(string(text))[section] {
		return "that file has no such section"
	}
	return ""
}

func TestTheLinksOfTheDocsLeadSomewhere(t *testing.T) {
	docs, err := filepath.Glob("../docs/*.md")
	if err != nil {
		t.Fatal(err)
	}
	files := []string{"README.md", "AGENTS.md", "CHANGELOG.md", "CODE_OF_CONDUCT.md", "CONTRIBUTING.md", "SECURITY.md"}
	for _, d := range docs {
		files = append(files, filepath.Join("docs", filepath.Base(d)))
	}
	broken, err := brokenLinks("..", files...)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range broken {
		t.Error(b)
	}
}

func TestBrokenLinksAreFound(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"README.md": "# Shop\n\n<img src=\"logo.svg\"> <a href=\"gone.svg\">logo</a>\n" +
			"[ok](docs/use.md) [ok](docs/use.md#the-queue--more) [ok](#shop) [site](https://example.com/gone#x)\n" +
			"[file](docs/gone.md) [section](docs/use.md#gone) and [own](#gone)\n" +
			"`[code](gone.md)`\n\n```md\n[block](gone.md)\n# Not a section\n```\n\n[in code](#not-a-section)\n[out](../other/README.md)\n",
		"docs/use.md": "# Use\n\n## The `queue` & more\n\n## Twice\n\n## Twice\n\n[up](../README.md) [second](#twice-1) [third](#twice-2)\n\n[ref]: gone.md\n",
		"logo.svg":    "<svg/>",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := brokenLinks(root, "README.md", "docs/use.md")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"README.md:3: gone.svg: there is no such file",
		"README.md:5: docs/gone.md: there is no such file",
		"README.md:5: docs/use.md#gone: that file has no such section",
		"README.md:5: #gone: that file has no such section",
		"README.md:13: #not-a-section: that file has no such section",
		"README.md:14: ../other/README.md: it goes out of the repository",
		"docs/use.md:9: #twice-2: that file has no such section",
		"docs/use.md:11: gone.md: there is no such file",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found\n%s\nand not\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
