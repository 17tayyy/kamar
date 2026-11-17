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

var lineLinkRE = regexp.MustCompile(`\]\(([^)]*\.md)\)`)

// MergeIndex joins two copies of a shelf's index that changed apart: here's lines in their order, then the lines
// only there has whose notes here does not list yet; a line whose notes are all gone from the shelf, as exists
// says, is dropped.
func MergeIndex(here, there []byte, exists func(file string) bool) []byte {
	keep := func(line string) bool {
		links := lineLinkRE.FindAllStringSubmatch(line, -1)
		if len(links) == 0 {
			return true
		}
		for _, l := range links {
			if exists(l[1]) {
				return true
			}
		}
		return false
	}
	var out []string
	listed := map[string]bool{}
	seen := map[string]bool{}
	add := func(line string) {
		out = append(out, line)
		seen[strings.TrimSpace(line)] = true
		for _, l := range lineLinkRE.FindAllStringSubmatch(line, -1) {
			listed[l[1]] = true
		}
	}
	for _, line := range strings.Split(strings.TrimRight(string(here), "\n"), "\n") {
		if keep(line) {
			add(line)
		}
	}
	for _, line := range strings.Split(strings.TrimRight(string(there), "\n"), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || seen[t] || !keep(line) {
			continue
		}
		links := lineLinkRE.FindAllStringSubmatch(line, -1)
		if len(links) == 0 {
			continue
		}
		known := false
		for _, l := range links {
			known = known || listed[l[1]]
		}
		if !known {
			add(line)
		}
	}
	return []byte(strings.Join(out, "\n") + "\n")
}
