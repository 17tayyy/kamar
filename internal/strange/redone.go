package strange

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/memory"
)

// section is what a note says under a title, "" for what comes before the first one, with the sections inside it. What it
// says holds under its titles alone, so what two notes say is only ever made one within the same section.
type section struct {
	title string
	// level is that of the title, more for one that is inside more of them.
	level int
	// tight says that no blank line goes after the title.
	tight  bool
	blocks []block
	subs   []section
}

// block is a paragraph of a note's body, or a list or a table with what heads it: the lines before it or the paragraph
// before it. An item says what it does under its heading alone, so the two are never told apart.
type block struct {
	text  string
	parts []string
	// above are the paragraphs right before it that lead to it: all those before a list or a table, and those that head
	// what comes next before a paragraph.
	above []string
	// apart says that a blank line goes between the heading and the first item, and loose that one goes between items.
	apart, loose bool
}

var (
	// itemRE is the start of an item of a list or a row of a table, which say something on their own.
	itemRE = regexp.MustCompile(`^\s*(?:[-*+]\s|\d+[.)]\s|\|)`)
	// titleRE is the title of a section, boldRE a line that is all in bold, which is one too, and fenceRE the line that starts or ends a piece of code, which is kept whole.
	titleRE = regexp.MustCompile(`^(#{1,6})\s`)
	boldRE  = regexp.MustCompile(`^(?:\*{2,3}[^*]+\*{2,3}|_{2,3}[^_]+_{2,3})[:.]?\s*$`)
	fenceRE = regexp.MustCompile("^\\s*(?:```|~~~)")
)

func isRow(part string) bool { return strings.HasPrefix(strings.TrimLeft(part, " \t"), "|") }

func indented(line string) bool { return strings.TrimLeft(line, " \t") != line }

// depth is how far in a part starts, which is more for what is inside an item than for the item.
func depth(part string) int {
	return len(strings.ReplaceAll(part[:len(part)-len(strings.TrimLeft(part, " \t"))], "\t", "    "))
}

// heads says whether some lines head what comes after them, as they end in a colon, in bold or not.
func heads(lines string) bool {
	return strings.HasSuffix(strings.TrimRight(lines, " \t*_"), ":")
}

// partsOf are the lines of a paragraph, an item of a list with all that is inside it and a piece of code whole.
func partsOf(paragraph string) []string {
	var out []string
	code := false
	for line := range strings.SplitSeq(paragraph, "\n") {
		fence := fenceRE.MatchString(line)
		if last := len(out) - 1; code || last >= 0 && itemRE.MatchString(out[last]) && !isRow(out[last]) && depth(line) > depth(out[last]) {
			out[last] += "\n" + line
		} else {
			out = append(out, line)
		}
		code = code != fence
	}
	return out
}

// headed are the pieces of a paragraph, a new one from each line that heads more items after those of the one before.
func headed(paragraph string) []string {
	var out []string
	from, parts := 0, partsOf(paragraph)
	for i := 1; i+1 < len(parts); i++ {
		if itemRE.MatchString(parts[i-1]) && itemRE.MatchString(parts[i+1]) && heads(parts[i]) {
			out, from = append(out, strings.Join(parts[from:i], "\n")), i
		}
	}
	return append(out, strings.Join(parts[from:], "\n"))
}

// sectionOf is a note's body by its titles.
func sectionOf(body string) section {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	// last is the last line with something in it, and its level while nothing is under it.
	levels, code, last := make([]int, len(lines)), false, -1
	for i, l := range lines {
		if !code && strings.TrimSpace(l) != "" {
			if levels[i] = levelOf(lines, i, i > 0 && levels[i-1] > 0); levels[i] > 6 && last >= 0 && levels[last] >= levels[i] {
				levels[i] = levels[last] + 1
			}
			last = i
		}
		code = code != fenceRE.MatchString(l)
	}
	return under("", lines, levels)
}

// levelOf is the level of the title a line is, right after another when titled, or 0: one all in bold that no prose is before heads what comes up to the next,
// and so does one that ends in a colon alone in its paragraph, unless a list or code comes next, all that it heads then.
func levelOf(lines []string, i int, titled bool) int {
	if m := titleRE.FindStringSubmatch(lines[i]); m != nil {
		return len(m[1])
	}
	blank := func(i int) bool { return i < 0 || i >= len(lines) || strings.TrimSpace(lines[i]) == "" }
	starts := titled || blank(i-1)
	switch {
	case itemRE.MatchString(lines[i]) || indented(lines[i]):
		return 0
	case boldRE.MatchString(lines[i]) && (starts || itemRE.MatchString(lines[i-1]) || indented(lines[i-1])):
		return 7
	case !heads(lines[i]) || !starts || !blank(i+1):
		return 0
	}
	next := i + 1
	for next < len(lines) && blank(next) {
		next++
	}
	if next == len(lines) || fenceRE.MatchString(lines[next]) {
		return 0
	}
	for j := next; !blank(j); j++ {
		if itemRE.MatchString(lines[j]) {
			return 0
		}
	}
	return 8
}

// under is the section of a title with the lines below it, given the level of the title each of them is, or 0.
func under(title string, lines []string, levels []int) section {
	// next is the index from i on of the first title of a level up to most.
	next := func(i, most int) int {
		for ; i < len(lines) && (levels[i] == 0 || levels[i] > most); i++ {
		}
		return i
	}
	i := next(0, len(lines)+8)
	out := section{title: strings.TrimSpace(title), tight: i > 0 && strings.TrimSpace(lines[0]) != "", blocks: blocks(lines[:i])}
	for i < len(lines) {
		end := next(i+1, levels[i])
		sub := under(lines[i], lines[i+1:end], levels[i+1:end])
		sub.level = levels[i]
		out.subs, i = append(out.subs, sub), end
	}
	return out
}

// text is a section as a note says it.
func (s section) text() string {
	var out []string
	if len(s.blocks) > 0 {
		out = append(out, joined(s.blocks))
	}
	for _, sub := range s.subs {
		out = append(out, sub.text())
	}
	said := strings.Join(out, "\n\n")
	switch {
	case s.title == "":
		return said
	case said == "":
		return s.title
	case s.tight && len(s.blocks) > 0:
		return s.title + "\n" + said
	}
	return s.title + "\n\n" + said
}

// sub is the section inside s that at is in in, the one with its title and as many of that title before it.
func (s section) sub(in []section, at int) (section, bool) {
	n := 0
	for _, o := range in[:at] {
		if o.title == in[at].title {
			n++
		}
	}
	for _, o := range s.subs {
		if o.title == in[at].title {
			if n == 0 {
				return o, true
			}
			n--
		}
	}
	return section{title: in[at].title, level: in[at].level, tight: in[at].tight}, false
}

// paragraphs are those of some lines, a piece of code being in one with the blank lines it has.
func paragraphs(lines []string) []string {
	var out []string
	from, code := 0, false
	for i := 0; i <= len(lines); i++ {
		if i < len(lines) && (code || strings.TrimSpace(lines[i]) != "") {
			code = code != fenceRE.MatchString(lines[i])
			continue
		}
		if i > from {
			out = append(out, strings.TrimRight(strings.Join(lines[from:i], "\n"), "\n"))
		}
		from = i + 1
	}
	return out
}

// blocks are those some lines of a note's body make, with no title among them.
func blocks(lines []string) []block {
	var out []block
	for _, p := range paragraphs(lines) {
		for i, piece := range headed(p) {
			parts := partsOf(piece)
			if len(out) > 0 && i == 0 {
				last := &out[len(out)-1]
				end := &last.parts[len(last.parts)-1]
				item, inside := itemRE.MatchString(piece), 0
				if itemRE.MatchString(*end) && !isRow(*end) {
					for ; inside < len(parts) && depth(parts[inside]) > depth(*end); inside++ {
						*end += map[bool]string{true: "\n\n", false: "\n"}[inside == 0] + parts[inside]
					}
					if inside > 0 || item && !isRow(piece) {
						last.parts, last.loose, last.text = append(last.parts, parts[inside:]...), last.loose || inside == 0, last.text+"\n\n"+piece
						continue
					}
				}
				if item && last.first() < 0 && !memory.SaysIssue(last.text) {
					last.parts, last.apart, last.text = append(last.parts, parts...), true, last.text+"\n\n"+piece
					continue
				}
			}
			out = append(out, block{text: piece, parts: parts})
		}
	}
	var above []string
	for i := range out {
		switch b := &out[i]; {
		case memory.SaysIssue(b.text):
		case b.first() >= 0:
			b.above, above = above, nil
		default:
			from := len(above)
			for from > 0 && heads(above[from-1]) {
				from--
			}
			b.above, above = above[from:], append(slices.Clone(above), b.text)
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

// heading is all that heads its items: the paragraphs above it, the lines before them and the names of the columns of a
// table.
func (b block) heading() string {
	i := b.first()
	if i < 0 {
		return ""
	}
	if isRow(b.parts[i]) {
		i++
	}
	return strings.TrimSpace(strings.Join(slices.Concat(b.above, b.parts[:i]), "\n"))
}

// is says whether two blocks say the same, under the same.
func (b block) is(o block) bool { return b.text == o.text && slices.Equal(b.above, o.above) }

func has(bs []block, b block) bool { return slices.ContainsFunc(bs, b.is) }

func hasText(bs []block, b block) bool {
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
	// Two notes of their own on two subjects are each headed by what it is about.
	apart := base == nil && !alike(n.Description, "", to.Description, "", false)
	about := strings.TrimSpace(to.Description)
	if about != "" {
		about = strings.TrimRight(about, ".:") + ":"
	}
	n.Body = "\n" + redoneSection(sectionOf(was.Body), sectionOf(n.Body), sectionOf(to.Body), about, apart).text() + "\n"
	n.Sources, n.Tags = apply(was.Sources, n.Sources, to.Sources), apply(was.Tags, n.Tags, to.Tags)
	n.AppliesTo, n.Supersedes = apply(was.AppliesTo, n.AppliesTo, to.AppliesTo), apply(was.Supersedes, n.Supersedes, to.Supersedes)
	if base != nil && n.Description == was.Description {
		n.Description = to.Description
	}
	return n.Marshal()
}

// redoneSection is redone for a section, and for each of those inside it with that of its title. A section that only
// change has comes whole after the rest of its level.
func redoneSection(was, now, to section, about string, apart bool) section {
	out := section{title: now.title, level: now.level, tight: now.tight, blocks: redoneBody(was.blocks, now.blocks, to.blocks, about, apart)}
	// What the other subject says under a line in a colon stays whole, below about, which within it would end what that heads.
	whole := func(s section) bool { return apart && s.level > 7 }
	for i, n := range now.subs {
		w, had := was.sub(now.subs, i)
		t, stays := to.sub(now.subs, i)
		if stays && whole(n) {
			out.subs = append(out.subs, n)
			continue
		}
		if had || stays {
			n = redoneSection(w, n, t, about, apart)
		}
		if !had || stays || len(n.blocks)+len(n.subs) > 0 {
			out.subs = append(out.subs, n)
		}
	}
	for i, t := range to.subs {
		if n, there := now.sub(to.subs, i); !there || whole(t) {
			n.blocks, n.subs = nil, nil
			w, had := was.sub(to.subs, i)
			if t = redoneSection(w, n, t, about, apart); there && about != "" {
				t = section{title: about, level: t.level, subs: []section{t}}
			}
			if !had || len(t.blocks)+len(t.subs) > 0 {
				// It goes before the first whose title would take it in.
				k := slices.IndexFunc(out.subs, func(o section) bool { return o.level < t.level })
				if k < 0 {
					k = len(out.subs)
				}
				out.subs = slices.Insert(out.subs, k, t)
			}
		}
	}
	return out
}

// redoneBody is redone for the blocks of a section, between each two that all three have.
func redoneBody(was, now, to []block, about string, apart bool) []block {
	texts := func(bs []block) []string {
		out := make([]string, len(bs))
		for i, b := range bs {
			out[i] = b.text
		}
		return out
	}
	var out []block
	inNow, inTo := matches(texts(was), texts(now)), matches(texts(was), texts(to))
	for w, n, t := 0, 0, 0; ; {
		i := w
		for i < len(was) && (inNow[i] < 0 || inTo[i] < 0) {
			i++
		}
		endNow, endTo := len(now), len(to)
		if i < len(was) {
			endNow, endTo = inNow[i], inTo[i]
		}
		old, there := was[w:i], now[n:endNow]
		// What both added, each in a place of its own, stays once.
		wants := slices.DeleteFunc(slices.Clone(to[t:endTo]), func(b block) bool { return has(now, b) && !has(there, b) && !hasText(was, b) })
		if slices.Equal(texts(old), texts(there)) {
			out = append(out, wants...)
		} else {
			out = append(out, redoneBlocks(old, there, wants, about, apart, len(out) > 0)...)
		}
		if i == len(was) {
			return out
		}
		out = append(out, now[endNow])
		w, n, t = i+1, endNow+1, endTo+1
	}
}

// redoneBlocks is redone for blocks both may have changed. One that change wrote again is done again part by part on what
// now has in its place. When both wrote the same prose again it comes after the rest, without the items now has or took out
// under the same heading. What change added comes after the rest too, a list with what heads it: what is above it when now
// has that elsewhere, or about when nothing is, not to go on with what is there.
func redoneBlocks(was, now, to []block, about string, apart, after bool) []block {
	lists := slices.ContainsFunc(to, func(b block) bool { return b.first() >= 0 })
	if apart = apart && lists && len(now) > 0 && about != ""; apart {
		to = slices.Clone(to)
		for i := range to {
			if to[i].first() >= 0 {
				to[i].above = append([]string{about}, to[i].above...)
			}
		}
	}
	// from is the block of the base that each of change was, those under the same heading first, and at that of now.
	from, at, taken := make([]int, len(to)), make([]int, len(to)), slices.Clone(to)
	for i, x := range to {
		from[i] = slices.IndexFunc(was, x.is)
	}
	for _, renamed := range []bool{false, true} {
		for i, x := range to {
			if from[i] < 0 {
				if from[i] = closest(was, x, taken, renamed); from[i] >= 0 {
					taken = append(taken, was[from[i]])
				}
			}
		}
	}
	// One of now is done again with a single one that was in the base, as it takes out what that one left out.
	done := map[int]bool{}
	for i, x := range to {
		if at[i] = slices.IndexFunc(now, x.is); at[i] >= 0 || from[i] < 0 {
			continue
		}
		w := was[from[i]]
		if at[i] = slices.IndexFunc(now, w.is); at[i] < 0 {
			at[i] = slices.IndexFunc(now, func(o block) bool { return o.text == w.text })
		}
		for _, renamed := range []bool{false, true} {
			if at[i] < 0 {
				at[i] = closest(now, w, was, renamed)
			}
		}
		if at[i] >= 0 && done[at[i]] {
			at[i] = -1
		}
		done[at[i]] = true
	}
	for i, x := range to {
		if at[i] < 0 && from[i] < 0 {
			if at[i] = closest(now, x, was, false); at[i] >= 0 && done[at[i]] {
				at[i] = -1
			}
		}
	}
	out, again := slices.Clone(now), make([]bool, len(now))
	// before and next are what goes right before and after each of now.
	before, next := make([][]block, len(now)), make([][]block, len(now))
	var added []block
	for i, x := range to {
		if has(was, x) || has(now, x) {
			continue
		}
		var base []string
		if from[i] >= 0 {
			base = was[from[i]].parts
		}
		if k := at[i]; k >= 0 {
			o := out[k]
			if both, ok := redoneParts(base, o.parts, x.parts); ok {
				spaced, loose := o.apart, o.loose
				if o.first() <= 0 {
					spaced = x.apart
				}
				if o.first() < 0 {
					loose = x.loose
				}
				out[k], again[k] = blockOf(both, spaced, loose), true
				continue
			}
			if o.heading() == x.heading() {
				x = x.without(base, o.parts)
			}
		}
		if x.first() < 0 {
			// Prose that leads to a list now has goes right before it.
			k := i + 1
			for k < len(to) && to[k].first() < 0 {
				k++
			}
			if k < len(to) && at[k] >= 0 && slices.Contains(to[k].above, x.text) {
				before[at[k]] = append(before[at[k]], x)
				continue
			}
		} else if k := slices.IndexFunc(now, func(o block) bool { return o.first() >= 0 && slices.Equal(o.above, x.above) }); k >= 0 && len(x.above) > 0 {
			next[k] = append(next[k], x)
			continue
		}
		added = append(added, x)
	}
	var all []block
	for i, b := range out {
		all = append(all, before[i]...)
		if again[i] || !(has(was, b) && !has(to, b)) && !(hasText(was, b) && !hasText(to, b)) {
			all = append(all, b)
		}
		all = append(all, next[i]...)
	}
	if apart && len(added) > 0 {
		added = append([]block{{text: about, parts: []string{about}}}, added...)
	}
	for _, x := range added {
		if apart && x.first() >= 0 {
			x.above = x.above[1:]
		} else if len(x.above) == 0 && x.first() == 0 && !isRow(x.parts[0]) && about != "" && (after || len(all) > 0) {
			x = blockOf(append([]string{about}, x.parts...), false, x.loose)
		}
		all = led(all, x)
	}
	return all
}

// led is some blocks with one more, after all that is above it, of which they may end in some.
func led(bs []block, b block) []block {
	end := len(bs)
	for end > 0 && slices.Contains(b.above, bs[end-1].text) {
		end--
	}
	out := slices.Clone(bs[:end])
	for _, p := range b.above {
		out = append(out, block{text: p, parts: partsOf(p)})
	}
	return append(out, b)
}

// without is a block without the items that others have.
func (b block) without(others ...[]string) block {
	out := blockOf(slices.DeleteFunc(slices.Clone(b.parts), func(p string) bool {
		return itemRE.MatchString(p) && slices.ContainsFunc(others, func(o []string) bool { return slices.Contains(o, p) })
	}), b.apart, b.loose)
	out.above = b.above
	return out
}

// closest is the index of the block with the most parts in common with b, but for those in except, or -1. Two blocks are
// close only under the same heading or, when renamed, two paragraphs under any and two lists with most of their items in
// common and none under b's. A paragraph above a list is that list's, so it takes the items of no other.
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
		switch {
		case b.first() < 0 && o.first() < 0 && !renamed && !slices.Equal(o.above, b.above):
			continue
		case b.first() >= 0 && o.first() < 0 && slices.ContainsFunc(bs, func(l block) bool { return l.first() >= 0 && slices.Contains(l.above, o.text) }):
			continue
		case b.first() < 0 || o.first() < 0:
		case o.heading() == b.heading():
			n++
		default:
			there := slices.ContainsFunc(bs, func(o block) bool { return o.first() >= 0 && o.heading() == b.heading() })
			if !renamed || there || 2*items <= max(len(o.parts)-o.first(), len(b.parts)-b.first()) {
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
			added := slices.DeleteFunc(slices.Clone(wants), func(x string) bool { return slices.Contains(old, x) || slices.Contains(has, x) })
			kept, added := redoneInside(old, slices.Clone(has), wants, added)
			kept = slices.DeleteFunc(kept, func(x string) bool { return slices.Contains(old, x) && !slices.Contains(wants, x) })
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
		if !itemRE.MatchString(x) || count(once, x) < max(count(now, x), count(to, x), 1) {
			once = append(once, x)
		}
	}
	return once, true
}

// redoneInside is what now has and what change, to, added, with each item both have once, but for what is inside it, made one
// in its place.
func redoneInside(was, now, to, added []string) ([]string, []string) {
	split := func(part string) (string, []string) {
		line, inside, ok := strings.Cut(part, "\n")
		if !ok {
			return line, nil
		}
		return line, partsOf(inside)
	}
	var rest []string
	for _, x := range added {
		line, in := split(x)
		same := func(p string) bool { l, _ := split(p); return l == line }
		once := func(ps []string) bool {
			i := slices.IndexFunc(ps, same)
			return i >= 0 && !slices.ContainsFunc(ps[i+1:], same) && !strings.Contains(ps[i], "\n\n")
		}
		if !itemRE.MatchString(line) || isRow(line) || !once(now) || !once(to) {
			rest = append(rest, x)
			continue
		}
		k := slices.IndexFunc(now, same)
		var base []string
		if w := slices.IndexFunc(was, same); w >= 0 {
			_, base = split(was[w])
		}
		_, has := split(now[k])
		both, ok := redoneParts(base, has, in)
		if !ok {
			rest = append(rest, x)
			continue
		}
		now[k] = strings.Join(append([]string{line}, both...), "\n")
	}
	return now, rest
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
	added := addedIn(sectionOf(was.Body), sectionOf(n.Body))
	if len(added.blocks)+len(added.subs) == 0 {
		return ""
	}
	n.Body = "\n" + added.text() + "\n"
	content, err := n.Marshal()
	if err != nil {
		return changed
	}
	return string(content)
}

// addedIn is a section with only what it adds to what it was.
func addedIn(was, now section) section {
	out := section{title: now.title, level: now.level, tight: now.tight}
	for _, x := range now.blocks {
		if has(was.blocks, x) {
			continue
		}
		if i := closest(was.blocks, x, nil, false); i >= 0 {
			had := was.blocks[i].parts
			if !slices.ContainsFunc(x.parts, func(p string) bool { return !slices.Contains(had, p) }) {
				continue
			}
			x = x.without(had)
		}
		out.blocks = led(out.blocks, x)
	}
	for i, x := range now.subs {
		w, had := was.sub(now.subs, i)
		if x = addedIn(w, x); !had || len(x.blocks)+len(x.subs) > 0 {
			out.subs = append(out.subs, x)
		}
	}
	return out
}
