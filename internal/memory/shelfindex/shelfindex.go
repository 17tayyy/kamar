// Package shelfindex writes a shelf's MEMORY.md from its notes' frontmatter: what a person wrote by hand on top, the
// map of the shelf's subjects kamar's librarian writes, then a short line per note grouped by kind, and, past a size,
// how many notes each tag has.
package shelfindex

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/memory/note"
)

// Claude Code loads the first 200 lines or about 25 KB of MEMORY.md and cuts the rest.
const (
	DefaultMaxBytes = 6 << 10
	MinMaxBytes     = 2 << 10
	MaxMaxBytes     = 24 << 10
	MaxLines        = 200
)

// widths are how many characters of each description the index tries, the most first: it takes the widest at which
// every pitfall, decision and preference fits, and fills what is left with the other notes at that width; 0 leaves
// descriptions out.
var widths = []int{160, 120, 100, 80, 60, 50, 40, 30, 20, 0}

// listed are the groups whose notes the index lists before any other.
const listed = 3

// Entry is a note of the shelf and its file name.
type Entry struct {
	File string
	Note *note.Note
}

// cutMark is the line that says how many lines a person wrote were cut to keep the index within its size.
const cutMark = "<!-- kamar cut %d lines written here, past the index's size; its history keeps them -->"

var (
	cutRE      = regexp.MustCompile(`^<!-- kamar cut (\d+) lines written here, .*-->$`)
	markRE     = regexp.MustCompile(`(?m)^<!-- kamar writes the rest of this file from the notes, up to (\d+) bytes;.*-->[ \t]*$`)
	noteLineRE = regexp.MustCompile(`^\s*[-*+] .*\]\(([^)/:]+/)?[^)/:]+\.md\)`)
	headingRE  = regexp.MustCompile(`^(#{1,6})\s`)
)

// The lines around the map of the shelf's subjects, which kamar's librarian writes and the index keeps as it is.
const (
	mapStart = "<!-- kamar's librarian writes this map of the shelf's subjects -->"
	mapEnd   = "<!-- end of the map -->"
)

var mapRE = regexp.MustCompile(`(?s)` + regexp.QuoteMeta(mapStart) + `\n(.*?)\n?` + regexp.QuoteMeta(mapEnd) + `[ \t]*\n?`)

// Topic is a subject of a shelf for its map: what the shelf knows of it, in a line, and how many notes say it.
type Topic struct {
	Name    string
	Summary string
	Notes   int
}

// Map is the map an index holds, as its lines, or "" for none.
func Map(index string) string {
	if m := mapRE.FindStringSubmatch(strings.ReplaceAll(index, "\r\n", "\n")); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// MapOf writes the topics as the lines of a map, within maxBytes.
func MapOf(topics []Topic, maxBytes int) string {
	var b strings.Builder
	b.WriteString("## Map\n")
	for _, t := range topics {
		name, summary := strings.Join(strings.Fields(t.Name), " "), strings.Join(strings.Fields(t.Summary), " ")
		if name == "" {
			continue
		}
		count := fmt.Sprintf("%d notes", t.Notes)
		if t.Notes == 1 {
			count = "1 note"
		}
		line := fmt.Sprintf("- **%s** (%s): %s\n", name, count, cut(summary, 160))
		if b.Len()+len(line) > maxBytes {
			break
		}
		b.WriteString(line)
	}
	if b.Len() == len("## Map\n") {
		return ""
	}
	return strings.TrimSpace(b.String())
}

// WithMap is index with lines as its map in place of the one it had; empty lines take the map out.
func WithMap(index, lines string) string {
	index = mapRE.ReplaceAllString(strings.ReplaceAll(index, "\r\n", "\n"), "")
	if lines = strings.TrimSpace(lines); lines == "" {
		return index
	}
	block := mapStart + "\n" + lines + "\n" + mapEnd + "\n"
	if loc := markRE.FindStringIndex(index); loc != nil {
		return index[:loc[0]] + block + index[loc[0]:]
	}
	return strings.TrimRight(index, "\n") + "\n\n" + block
}

func mark(maxBytes int) string {
	return fmt.Sprintf("<!-- kamar writes the rest of this file from the notes, up to %d bytes; your own lines go above -->", maxBytes)
}

// MaxOf is the size the index was last written to, or DefaultMaxBytes for one kamar did not write.
func MaxOf(index string) int {
	if m := markRE.FindStringSubmatch(index); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return Clamp(n)
		}
	}
	return DefaultMaxBytes
}

// Clamp keeps a size within what Claude Code reads.
func Clamp(maxBytes int) int {
	if maxBytes <= 0 {
		return DefaultMaxBytes
	}
	return min(max(maxBytes, MinMaxBytes), MaxMaxBytes)
}

// Hand is what a person wrote in the index: what is above kamar's mark, without the lines of notes and the headings
// left with nothing under them.
func Hand(index string) string {
	index = mapRE.ReplaceAllString(strings.ReplaceAll(index, "\r\n", "\n"), "")
	if loc := markRE.FindStringIndex(index); loc != nil {
		index = index[:loc[0]]
	}
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(index, "\r\n", "\n"), "\n") {
		if !noteLineRE.MatchString(line) {
			lines = append(lines, strings.TrimRight(line, " \t"))
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		h := headingRE.FindStringSubmatch(lines[i])
		if h == nil {
			continue
		}
		next := i + 1
		for next < len(lines) && lines[next] == "" {
			next++
		}
		if next == len(lines) {
			lines = slices.Delete(lines, i, next)
			continue
		}
		if n := headingRE.FindStringSubmatch(lines[next]); n != nil && len(n[1]) <= len(h[1]) {
			lines = slices.Delete(lines, i, next)
		}
	}
	var out []string
	for _, line := range lines {
		if line == "" && (len(out) == 0 || out[len(out)-1] == "") {
			continue
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

type group struct {
	kind    note.Kind
	heading string
}

var groups = []group{
	{note.Pitfall, "Pitfalls"}, {note.Decision, "Decisions"}, {note.Preference, "Preferences"}, {note.Reference, "References"},
	{note.Project, "Project"}, {note.Person, "People"}, {note.Client, "Clients"}, {"", "Other notes"},
}

func rank(n *note.Note) int {
	k := n.Kind
	if k == "" {
		k = note.KindOf(n.ClaudeType())
	}
	if i := slices.IndexFunc(groups, func(g group) bool { return g.kind == k }); i >= 0 {
		return i
	}
	return len(groups) - 1
}

// Build is the index of a shelf with these notes, keeping what a person wrote in index on top and within maxBytes and
// MaxLines; maxBytes 0 keeps the size index was written to. Notes kept on their computer are left out, so that every
// computer and kamar's server write the same index. A shelf with neither notes nor lines of a person's has it empty.
func Build(index string, entries []Entry, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = MaxOf(index)
	}
	maxBytes = Clamp(maxBytes)
	entries = slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return e.Note == nil || e.Note.Visibility == note.Local })
	slices.SortStableFunc(entries, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(rank(a.Note), rank(b.Note)), b.Note.Verified.Compare(a.Note.Verified), cmp.Compare(a.Note.Name, b.Note.Name), cmp.Compare(a.File, b.File))
	})
	hand, topics := Hand(index), Map(index)
	if len(entries) == 0 && hand == "" {
		return ""
	}
	fits := func(s string) bool { return len(s) <= maxBytes && strings.Count(s, "\n") <= MaxLines }
	first := 0
	for first < len(entries) && rank(entries[first].Note) < listed {
		first++
	}
	// The map stays while every pitfall, decision and preference still fits beside it and what a person wrote.
	if topics != "" {
		top := mapStart + "\n" + topics + "\n" + mapEnd
		if hand != "" {
			top = hand + "\n\n" + top
		}
		if fits(render(top, maxBytes, entries, first, 0)) {
			hand = top
		}
	}
	// What a person wrote stays whole while every pitfall, decision and preference still fits beside it, by name at
	// least; past that, it takes up to half the index, so that they keep room.
	if !fits(render(hand, maxBytes, entries, first, 0)) {
		hand = fitHand(hand, func(hand string) bool {
			return len(hand) <= maxBytes/2 && strings.Count(hand, "\n") < MaxLines/2 && fits(render(hand, maxBytes, entries, 0, 0))
		})
	}
	for _, w := range widths {
		k := 0
		for k < len(entries) && fits(render(hand, maxBytes, entries, k+1, w)) {
			k++
		}
		if k >= first || w == 0 {
			return render(hand, maxBytes, entries, k, w)
		}
	}
	return ""
}

// fitHand cuts what a person wrote from its end, by lines, until fits takes it, and says so in its last line: kamar's
// history of the file keeps what was cut.
func fitHand(hand string, fits func(string) bool) string {
	if fits(hand) {
		return hand
	}
	var lines []string
	cut := 0
	for _, line := range strings.Split(hand, "\n") {
		if m := cutRE.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			cut += n
			continue
		}
		lines = append(lines, line)
	}
	for keep := len(lines) - 1; keep >= 0; keep-- {
		text := fmt.Sprintf(cutMark, cut+len(lines)-keep)
		if kept := strings.TrimSpace(strings.Join(lines[:keep], "\n")); kept != "" {
			text = kept + "\n" + text
		}
		if fits(text) {
			return text
		}
	}
	return ""
}

// render writes the first k entries, by kind and name, with descriptions of up to width characters, and sums up the
// rest by tag.
func render(hand string, maxBytes int, entries []Entry, k, width int) string {
	var b strings.Builder
	if hand != "" {
		b.WriteString(hand + "\n\n")
	}
	b.WriteString(mark(maxBytes) + "\n")
	shown := slices.Clone(entries[:k])
	slices.SortStableFunc(shown, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(rank(a.Note), rank(b.Note)), cmp.Compare(strings.ToLower(a.Note.Name), strings.ToLower(b.Note.Name)), cmp.Compare(a.File, b.File))
	})
	last := -1
	for _, e := range shown {
		if r := rank(e.Note); r != last {
			fmt.Fprintf(&b, "## %s\n", groups[r].heading)
			last = r
		}
		b.WriteString(line(e, width) + "\n")
	}
	if rest := entries[k:]; len(rest) > 0 {
		fmt.Fprintf(&b, "## More notes\n%d more notes, not listed here: find them with search_notes or read_note. By tag: %s\n", len(rest), byTag(rest))
	}
	return b.String()
}

func line(e Entry, width int) string {
	name := strings.Join(strings.Fields(e.Note.Name), " ")
	if stem := strings.TrimSuffix(e.File, ".md"); stem != name {
		name += " (" + e.File + ")"
	}
	desc := strings.Join(strings.Fields(e.Note.Description), " ")
	if desc == "" || width == 0 {
		return "- " + name
	}
	return "- " + name + " — " + cut(desc, width)
}

// cut shortens s to at most width characters, at a word when it can.
func cut(s string, width int) string {
	if utf8.RuneCountInString(s) <= width {
		return s
	}
	r := []rune(s)[:width-1]
	if i := strings.LastIndexByte(string(r), ' '); i > len(string(r))/2 {
		return strings.TrimRight(string(r)[:i], " ,.;:—-") + "…"
	}
	return strings.TrimRight(string(r), " ") + "…"
}

// maxTags is how many tags the sum of the notes left out names, the ones with most notes.
const maxTags = 25

func byTag(rest []Entry) string {
	count := map[string]int{}
	untagged := 0
	for _, e := range rest {
		if len(e.Note.Tags) == 0 {
			untagged++
		}
		for _, t := range e.Note.Tags {
			count[t]++
		}
	}
	tags := make([]string, 0, len(count))
	for t := range count {
		tags = append(tags, t)
	}
	slices.SortFunc(tags, func(a, b string) int { return cmp.Or(cmp.Compare(count[b], count[a]), cmp.Compare(a, b)) })
	var parts []string
	for _, t := range tags[:min(len(tags), maxTags)] {
		parts = append(parts, fmt.Sprintf("%s (%d)", t, count[t]))
	}
	if more := len(tags) - maxTags; more > 0 {
		parts = append(parts, fmt.Sprintf("%d more tags", more))
	}
	if untagged > 0 {
		parts = append(parts, fmt.Sprintf("no tag (%d)", untagged))
	}
	return strings.Join(parts, ", ")
}
