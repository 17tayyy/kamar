package strange

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/memory"
)

// block is a paragraph of a note's body, or a list or a table with what heads it: the line before it or the paragraph
// before it. An item says what it does under its heading alone, so the two are never told apart.
type block struct {
	text  string
	parts []string
	// apart says that a blank line goes between the heading and the first item, and loose that one goes between items.
	apart, loose bool
}

// itemRE is the start of an item of a list or a row of a table, which say something on their own.
var itemRE = regexp.MustCompile(`^\s*(?:[-*+]\s|\d+[.)]\s|\|)`)

func isRow(part string) bool { return strings.HasPrefix(strings.TrimLeft(part, " \t"), "|") }

func indented(line string) bool { return strings.TrimLeft(line, " \t") != line }

// partsOf are the lines of a paragraph, an item of a list with those that go on with it.
func partsOf(paragraph string) []string {
	var out []string
	for line := range strings.SplitSeq(paragraph, "\n") {
		if last := len(out) - 1; last >= 0 && itemRE.MatchString(out[last]) && !itemRE.MatchString(line) && indented(line) {
			out[last] += "\n" + line
			continue
		}
		out = append(out, line)
	}
	return out
}

// headed are the pieces of a paragraph, a new one from each line that heads more items after those of the one before.
func headed(paragraph string) []string {
	var out []string
	from, parts := 0, partsOf(paragraph)
	for i := 1; i+1 < len(parts); i++ {
		if itemRE.MatchString(parts[i-1]) && itemRE.MatchString(parts[i+1]) && (strings.HasSuffix(strings.TrimSpace(parts[i]), ":") || strings.HasPrefix(parts[i], "#")) {
			out, from = append(out, strings.Join(parts[from:i], "\n")), i
		}
	}
	return append(out, strings.Join(parts[from:], "\n"))
}

// blocks are those of a note's body.
func blocks(body string) []block {
	var out []block
	for p := range strings.SplitSeq(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		if p = strings.Trim(p, "\n"); strings.TrimSpace(p) == "" {
			continue
		}
		for i, piece := range headed(p) {
			parts := partsOf(piece)
			if len(out) > 0 && i == 0 {
				last := &out[len(out)-1]
				end := &last.parts[len(last.parts)-1]
				item, list := itemRE.MatchString(piece), itemRE.MatchString(*end) && !isRow(*end)
				switch {
				case list && item && !isRow(piece):
					last.parts, last.loose, last.text = append(last.parts, parts...), true, last.text+"\n\n"+piece
					continue
				case list && !item && indented(piece):
					*end, last.text = *end+"\n\n"+piece, last.text+"\n\n"+piece
					continue
				case item && last.first() < 0 && !memory.SaysIssue(last.text):
					last.parts, last.apart, last.text = append(last.parts, parts...), true, last.text+"\n\n"+piece
					continue
				}
			}
			out = append(out, block{text: piece, parts: parts})
		}
	}
	return out
}

// blockOf is the block of some parts, spaced as said.
func blockOf(parts []string, apart, loose bool) block {
	var b strings.Builder
	first := slices.IndexFunc(parts, itemRE.MatchString)
	for i, p := range parts {
		switch {
		case i == 0:
		case i == first && apart, i > first && first >= 0 && loose && itemRE.MatchString(p) && !isRow(p):
			b.WriteString("\n\n")
		default:
			b.WriteString("\n")
		}
		b.WriteString(p)
	}
	return block{text: b.String(), parts: parts, apart: apart, loose: loose}
}

func joined(bs []block) string {
	texts := make([]string, len(bs))
	for i, b := range bs {
		texts[i] = b.text
	}
	return strings.Join(texts, "\n\n")
}

// first is the index of its first item, or -1 when it has none.
func (b block) first() int { return slices.IndexFunc(b.parts, itemRE.MatchString) }

// heading is the line that heads its items, with the names of the columns of a table; "" when none does.
func (b block) heading() string {
	i := b.first()
	if i < 0 {
		return ""
	}
	h := ""
	if i > 0 {
		h = strings.TrimSpace(b.parts[i-1])
	}
	if isRow(b.parts[i]) {
		h += "\n" + strings.TrimSpace(b.parts[i])
	}
	return h
}

func has(bs []block, b block) bool {
	return slices.ContainsFunc(bs, func(o block) bool { return o.text == b.text })
}

// redone is what change made of base, done again on now: what it took out goes, unless now has it otherwise, and what it
// added comes last, or in its place within a list or a paragraph both changed. With no base, what change has and now does
// not is what it added.
func redone(base, now, change []byte) ([]byte, error) {
	if base != nil && string(base) == string(change) {
		return now, nil
	}
	was := &note.Note{}
	if base != nil {
		var err error
		if was, err = note.Parse(base); err != nil {
			return nil, err
		}
	}
	n, err := note.Parse(now)
	if err != nil {
		return nil, err
	}
	to, err := note.Parse(change)
	if err != nil {
		return nil, err
	}
	apply := func(was, now, to []string) []string {
		out := slices.DeleteFunc(slices.Clone(now), func(x string) bool { return slices.Contains(was, x) && !slices.Contains(to, x) })
		for _, x := range to {
			if !slices.Contains(was, x) && !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
		return out
	}
	n.Body = "\n" + joined(redoneBody(blocks(was.Body), blocks(n.Body), blocks(to.Body), to.Description)) + "\n"
	n.Sources, n.Tags = apply(was.Sources, n.Sources, to.Sources), apply(was.Tags, n.Tags, to.Tags)
	n.AppliesTo, n.Supersedes = apply(was.AppliesTo, n.AppliesTo, to.AppliesTo), apply(was.Supersedes, n.Supersedes, to.Supersedes)
	if base != nil && n.Description == was.Description {
		n.Description = to.Description
	}
	return n.Marshal()
}

// redoneBody is redone for the blocks of a body. One that change wrote again is done again part by part on what now has in
// its place. When both wrote the same prose again it comes after the rest, without the items now has or took out under the
// same heading. A list that nothing heads is headed by about when it comes after the rest, not to go on with what is there.
func redoneBody(was, now, to []block, about string) []block {
	// from is the block of the base that each of change was, those under the same heading first.
	from, taken := map[int]int{}, slices.Clone(to)
	for _, renamed := range []bool{false, true} {
		for i, x := range to {
			if _, ok := from[i]; ok || has(was, x) {
				continue
			}
			if j := closest(was, x, taken, renamed); j >= 0 {
				from[i], taken = j, append(taken, was[j])
			}
		}
	}
	out := slices.Clone(now)
	var added []block
	for i, x := range to {
		if has(was, x) || has(now, x) {
			continue
		}
		var base []string
		at := -1
		if j, ok := from[i]; ok {
			base = was[j].parts
			at = slices.IndexFunc(out, func(o block) bool { return o.text == was[j].text })
			for _, renamed := range []bool{false, true} {
				if at < 0 {
					at = closest(out, was[j], was, renamed)
				}
			}
		} else {
			at = closest(out, x, was, false)
		}
		if at >= 0 {
			o := out[at]
			if both, ok := redoneParts(base, o.parts, x.parts); ok {
				apart, loose := o.apart, o.loose
				if o.first() <= 0 {
					apart = x.apart
				}
				if o.first() < 0 {
					loose = x.loose
				}
				out[at] = blockOf(both, apart, loose)
				continue
			}
			if o.heading() == x.heading() {
				x = x.without(base, o.parts)
			}
		}
		added = append(added, x)
	}
	out = slices.DeleteFunc(out, func(b block) bool { return b.text == "" || has(was, b) && !has(to, b) })
	for _, x := range added {
		if about = strings.TrimSpace(about); len(out) > 0 && about != "" && x.first() == 0 && !isRow(x.parts[0]) {
			x = blockOf(append([]string{strings.TrimRight(about, ".:") + ":"}, x.parts...), false, x.loose)
		}
		out = append(out, x)
	}
	return out
}

// without is a block without the items that others have.
func (b block) without(others ...[]string) block {
	return blockOf(slices.DeleteFunc(slices.Clone(b.parts), func(p string) bool {
		return itemRE.MatchString(p) && slices.ContainsFunc(others, func(o []string) bool { return slices.Contains(o, p) })
	}), b.apart, b.loose)
}

// closest is the index of the block with the most parts in common with b, but for those in except, or -1. Two lists are
// close only under the same heading or, when renamed, with most of their items in common and none under b's.
func closest(bs []block, b block, except []block, renamed bool) int {
	best, most := -1, 0
	for i, o := range bs {
		if has(except, o) {
			continue
		}
		n, items := 0, 0
		for _, p := range o.parts {
			if slices.Contains(b.parts, p) && strings.ContainsFunc(p, unicode.IsLetter) {
				if n++; itemRE.MatchString(p) {
					items++
				}
			}
		}
		if b.first() >= 0 && o.first() >= 0 && o.heading() != b.heading() {
			under := slices.ContainsFunc(bs, func(o block) bool { return o.first() >= 0 && o.heading() == b.heading() })
			if !renamed || under || 2*items <= max(len(o.parts)-o.first(), len(b.parts)-b.first()) {
				continue
			}
		}
		if n > most {
			best, most = i, n
		}
	}
	return best
}

// redoneParts is redone for the parts of a paragraph, was being empty for one the base does not have. It is false when both
// wrote the same prose again, which reads as neither with the lines of both.
func redoneParts(was, now, to []string) ([]string, bool) {
	var out []string
	inNow, inTo := matches(was, now), matches(was, to)
	for w, n, t := 0, 0, 0; ; {
		// Up to the next part that both leave as it was.
		i := w
		for i < len(was) && (inNow[i] < 0 || inTo[i] < 0) {
			i++
		}
		endNow, endTo := len(now), len(to)
		if i < len(was) {
			endNow, endTo = inNow[i], inTo[i]
		}
		old, has, wants := was[w:i], now[n:endNow], to[t:endTo]
		switch {
		case slices.Equal(old, wants):
			out = append(out, has...)
		case slices.Equal(old, has):
			out = append(out, wants...)
		default:
			kept := slices.DeleteFunc(slices.Clone(has), func(x string) bool { return slices.Contains(old, x) && !slices.Contains(wants, x) })
			added := slices.DeleteFunc(slices.Clone(wants), func(x string) bool { return slices.Contains(old, x) || slices.Contains(has, x) })
			// Lines both added after the same one hold, one after the other, as do an item of each.
			bothAdd := len(was) > 0 && len(old) == 0
			if len(kept) > 0 && !bothAdd && slices.ContainsFunc(added, func(x string) bool { return !itemRE.MatchString(x) }) {
				return nil, false
			}
			out = append(append(out, kept...), added...)
		}
		if i == len(was) {
			break
		}
		out = append(out, was[i])
		w, n, t = i+1, endNow+1, endTo+1
	}
	// An item both added in two places stays once.
	count := func(in []string, x string) int {
		n := 0
		for _, o := range in {
			if o == x {
				n++
			}
		}
		return n
	}
	var once []string
	for _, x := range out {
		if !itemRE.MatchString(x) || count(once, x) < max(count(now, x), count(to, x)) {
			once = append(once, x)
		}
	}
	return once, true
}

// matches pairs the parts of a with those of b along the longest run, in order, that both have: the index in b of each
// of a, or -1.
func matches(a, b []string) []int {
	run := make([][]int, len(a)+1)
	for i := range run {
		run[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if run[i][j] = max(run[i+1][j], run[i][j+1]); a[i] == b[j] {
				run[i][j] = run[i+1][j+1] + 1
			}
		}
	}
	out := make([]int, len(a))
	for i, j := 0, 0; i < len(a); i++ {
		out[i] = -1
		for j < len(b) && a[i] != b[j] && run[i][j+1] == run[i][j] {
			j++
		}
		if j < len(b) && a[i] == b[j] {
			out[i] = j
			j++
		}
	}
	return out
}

// addedTo is a changed note with only what it added to base in its body, or "" when it added nothing.
func addedTo(base []byte, changed string) string {
	was, err := note.Parse(base)
	if err != nil {
		return changed
	}
	n, err := note.Parse([]byte(changed))
	if err != nil {
		return changed
	}
	had := blocks(was.Body)
	var added []block
	for _, x := range blocks(n.Body) {
		if has(had, x) {
			continue
		}
		if i := closest(had, x, nil, false); i >= 0 {
			if !slices.ContainsFunc(x.parts, func(p string) bool { return !slices.Contains(had[i].parts, p) }) {
				continue
			}
			x = x.without(had[i].parts)
		}
		added = append(added, x)
	}
	if len(added) == 0 {
		return ""
	}
	n.Body = "\n" + joined(added) + "\n"
	content, err := n.Marshal()
	if err != nil {
		return changed
	}
	return string(content)
}
