// Package shelfindex writes a shelf's MEMORY.md, which every turn loads, from its notes' frontmatter: what a person
// wrote by hand on top, the core of preferences that hold on every turn, the map of the shelf's subjects kamar's
// librarian draws, and how to search the shelf for the rest, which is not listed.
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

// widths are how many characters of each description of the core the index tries, the most first: it takes the
// widest at which the whole core fits; 0 leaves descriptions out.
var widths = []int{160, 120, 100, 80, 60, 50, 40, 30, 20, 0}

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

// kindOf is a note's kind, from the type Claude Code gives it when it has none of kamar's.
func kindOf(n *note.Note) note.Kind {
	if n.Kind != "" {
		return n.Kind
	}
	return note.KindOf(n.ClaudeType())
}

// InCore says whether a note goes in the core of its shelf's index, which every turn loads: a preference that holds
// everywhere, not only for some files, whose notes reach the agent as it touches them.
func InCore(n *note.Note) bool {
	return n != nil && n.Visibility != note.Local && kindOf(n) == note.Preference && len(n.AppliesTo) == 0
}

const coreHeading = "## Core"

// order is the core as index lists it below kamar's mark, by each note's label.
func order(index string) []string {
	index = mapRE.ReplaceAllString(strings.ReplaceAll(index, "\r\n", "\n"), "")
	loc := markRE.FindStringIndex(index)
	if loc == nil {
		return nil
	}
	var labels []string
	in := false
	for _, line := range strings.Split(index[loc[1]:], "\n") {
		if strings.HasPrefix(line, "#") {
			in = strings.TrimSpace(line) == coreHeading
			continue
		}
		if item, ok := strings.CutPrefix(line, "- "); in && ok {
			label, _, _ := strings.Cut(item, " — ")
			labels = append(labels, label)
		}
	}
	return labels
}

// Core is the core of a shelf with these notes, in the order its index has them: the notes it lists, as it lists them,
// then the others, the last confirmed first.
func Core(index string, entries []Entry) []Entry {
	at := map[string]int{}
	for i, l := range order(index) {
		if _, ok := at[l]; !ok {
			at[l] = i
		}
	}
	place := func(e Entry) int {
		if i, ok := at[label(e)]; ok {
			return i
		}
		return len(at)
	}
	core := slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return !InCore(e.Note) })
	slices.SortStableFunc(core, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(place(a), place(b)), b.Note.Verified.Compare(a.Note.Verified),
			cmp.Compare(strings.ToLower(a.Note.Name), strings.ToLower(b.Note.Name)), cmp.Compare(a.Note.Name, b.Note.Name), cmp.Compare(a.File, b.File))
	})
	return core
}

// WithCore is index with its core in the order of core, for Build to keep: kamar's librarian orders it by how the
// notes serve, and the index keeps that order itself, so that every computer and kamar's server write the same.
func WithCore(index string, core []Entry) string {
	index = strings.ReplaceAll(index, "\r\n", "\n")
	topics, size := Map(index), MaxOf(index)
	index = mapRE.ReplaceAllString(index, "")
	if loc := markRE.FindStringIndex(index); loc != nil {
		index = index[:loc[0]]
	}
	var b strings.Builder
	if index = strings.TrimSpace(index); index != "" {
		b.WriteString(index + "\n\n")
	}
	b.WriteString(mark(size) + "\n" + coreHeading + "\n")
	for _, e := range core {
		b.WriteString("- " + label(e) + "\n")
	}
	return WithMap(b.String(), topics)
}

// Build is the index of a shelf with these notes, keeping what a person wrote in index on top and within maxBytes and
// MaxLines; maxBytes 0 keeps the size index was written to. Below what a person wrote it has the shelf's core, the
// preferences that hold on every turn, in the order the index had them; the map of its subjects kamar's librarian
// draws, or without one its tags; and how to search the shelf for the rest. Notes kept on their computer are left out,
// so that every computer and kamar's server write the same index. A shelf with neither notes nor lines of a person's
// has it empty.
func Build(index string, entries []Entry, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = MaxOf(index)
	}
	maxBytes = Clamp(maxBytes)
	entries = slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return e.Note == nil || e.Note.Visibility == note.Local })
	core := Core(index, entries)
	hand, topics := Hand(index), Map(index)
	if len(entries) == 0 && hand == "" {
		return ""
	}
	others := slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return InCore(e.Note) })
	about := ""
	if topics != "" {
		about = mapStart + "\n" + topics + "\n" + mapEnd
	} else if len(others) > 0 {
		about = "## Tags\nThe other notes, by tag: " + byTag(others)
	}
	fits := func(s string) bool { return len(s) <= maxBytes && strings.Count(s, "\n") <= MaxLines }
	r := func(hand, about string, k, width int) string {
		return render(hand, about, maxBytes, core, k, width, len(entries))
	}
	// What a person wrote stays whole while the core still fits beside it, by name at least; past that, it takes up to
	// half the index, so that the core keeps room.
	if !fits(r(hand, "", len(core), 0)) {
		hand = fitHand(hand, func(hand string) bool {
			return len(hand) <= maxBytes/2 && strings.Count(hand, "\n") < MaxLines/2 && fits(r(hand, "", 0, 0))
		})
	}
	// The map stays while the whole core still fits beside it.
	if about != "" && !fits(r(hand, about, len(core), 0)) {
		about = ""
	}
	for _, w := range widths {
		if fits(r(hand, about, len(core), w)) {
			return r(hand, about, len(core), w)
		}
	}
	k := len(core)
	for k > 0 && !fits(r(hand, about, k, 0)) {
		k--
	}
	return r(hand, about, k, 0)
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

// render writes the first k notes of the core, with descriptions of up to width characters, what the shelf is about,
// and how to search its total notes.
func render(hand, about string, maxBytes int, core []Entry, k, width, total int) string {
	var b strings.Builder
	if hand != "" {
		b.WriteString(hand + "\n\n")
	}
	b.WriteString(mark(maxBytes) + "\n")
	if total == 0 {
		return b.String()
	}
	if len(core) > 0 {
		b.WriteString(coreHeading + "\nWhat holds on every turn, the most useful first:\n")
		for _, e := range core[:k] {
			b.WriteString(line(e, width) + "\n")
		}
		if rest := len(core) - k; rest > 0 {
			fmt.Fprintf(&b, "- and %d more, which the search below finds\n", rest)
		}
	}
	if about != "" {
		b.WriteString(about + "\n")
	}
	notes := fmt.Sprintf("%d notes", total)
	if total == 1 {
		notes = "1 note"
	}
	fmt.Fprintf(&b, "## Search\nThis shelf has %s. The pitfalls and decisions on a file come to you as you read or edit it; "+
		"for anything else, search before you guess: the search_notes tool, or `kamar note search <words>`, and read a note "+
		"with read_note or `kamar note show <note>`.\n", notes)
	return b.String()
}

// label is how the index names a note: by its name, and its file when the name is not the file's.
func label(e Entry) string {
	name := strings.Join(strings.Fields(e.Note.Name), " ")
	if stem := strings.TrimSuffix(e.File, ".md"); stem != name {
		name += " (" + e.File + ")"
	}
	return name
}

func line(e Entry, width int) string {
	desc := strings.Join(strings.Fields(e.Note.Description), " ")
	if desc == "" || width == 0 {
		return "- " + label(e)
	}
	return "- " + label(e) + " — " + cut(desc, width)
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
