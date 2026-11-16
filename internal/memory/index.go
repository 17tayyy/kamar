package memory

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/memory/note"
)

// A shelf's MEMORY.md has a line per note, "- [name](file) — description", which these keep in step, as wong did.

var anyLinkRE = regexp.MustCompile(`\]\([^)]*\.md\)`)

// withIndexEntry returns an index with a line for the note's file, unless it already links to it.
func withIndexEntry(index, file string, n *note.Note) string {
	if strings.Contains(index, "("+file+")") {
		return index
	}
	if index != "" && !strings.HasSuffix(index, "\n") {
		index += "\n"
	}
	return index + fmt.Sprintf("- [%s](%s) — %s\n", n.Name, file, strings.Join(strings.Fields(n.Description), " "))
}

// withoutIndexEntry returns an index without the link to file, and without its line when no other link is left on it.
func withoutIndexEntry(index, file string) string {
	link := `\[[^\]]*\]\(` + regexp.QuoteMeta(file) + `\)`
	linkRE := regexp.MustCompile(link)
	withSeparatorRE := regexp.MustCompile(`\s*·\s*` + link + `|` + link + `\s*·\s*`)
	lines := strings.SplitAfter(index, "\n")
	lines = slices.DeleteFunc(lines, func(line string) bool {
		return linkRE.MatchString(line) && !anyLinkRE.MatchString(linkRE.ReplaceAllString(line, ""))
	})
	for i, line := range lines {
		if linkRE.MatchString(line) {
			lines[i] = withSeparatorRE.ReplaceAllString(line, "")
		}
	}
	return strings.Join(lines, "")
}

// withIndexLine returns an index whose link to file points to newFile under the note's name and description, adding
// a line when there is none.
func withIndexLine(index, file, newFile string, n *note.Note) string {
	link := `\[[^\]]*\]\(` + regexp.QuoteMeta(file) + `\)`
	label := fmt.Sprintf("[%s](%s)", n.Name, newFile)
	linkRE := regexp.MustCompile(link)
	if !linkRE.MatchString(index) {
		return withIndexEntry(index, newFile, n)
	}
	whole := regexp.MustCompile(`(?m)^(\s*[-*+] )` + link + `(?: — .*)?$`)
	index = whole.ReplaceAllStringFunc(index, func(line string) string {
		return whole.FindStringSubmatch(line)[1] + label + " — " + strings.Join(strings.Fields(n.Description), " ")
	})
	return linkRE.ReplaceAllLiteralString(index, label)
}
