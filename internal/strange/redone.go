package strange

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/17tayyy/wong/memory/note"
)

// paragraphs are those of a note's body.
func paragraphs(body string) []string {
	var out []string
	for p := range strings.SplitSeq(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		if p = strings.Trim(p, "\n"); strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return out
}

// itemRE is the start of an item of a list or a row of a table, which say something on their own.
var itemRE = regexp.MustCompile(`^\s*(?:[-*+]\s|\d+[.)]\s|\|)`)

// parts are the lines of a paragraph, an item of a list with those that go on with it.
func parts(paragraph string) []string {
	var out []string
	for line := range strings.SplitSeq(paragraph, "\n") {
		if last := len(out) - 1; last >= 0 && itemRE.MatchString(out[last]) && !itemRE.MatchString(line) && strings.TrimLeft(line, " \t") != line {
			out[last] += "\n" + line
			continue
		}
		out = append(out, line)
	}
	return out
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
	n.Body = "\n" + strings.Join(redoneBody(paragraphs(was.Body), paragraphs(n.Body), paragraphs(to.Body)), "\n\n") + "\n"
	n.Sources, n.Tags = apply(was.Sources, n.Sources, to.Sources), apply(was.Tags, n.Tags, to.Tags)
	n.AppliesTo, n.Supersedes = apply(was.AppliesTo, n.AppliesTo, to.AppliesTo), apply(was.Supersedes, n.Supersedes, to.Supersedes)
	if base != nil && n.Description == was.Description {
		n.Description = to.Description
	}
	return n.Marshal()
}

// redoneBody is redone for the paragraphs of a body. One that change wrote again is done again part by part on what now
// has in its place. When both wrote the same prose again it comes after the rest, without the items now has or took out.
func redoneBody(was, now, to []string) []string {
	out := slices.Clone(now)
	// done are the paragraphs of the base that change kept, or whose new version was found.
	done := slices.Clone(to)
	var added []string
	for _, x := range to {
		if slices.Contains(was, x) || slices.Contains(now, x) {
			continue
		}
		var from []string
		at := -1
		if i := closest(was, x, done); i >= 0 {
			from, done = parts(was[i]), append(done, was[i])
			if at = slices.Index(out, was[i]); at < 0 {
				at = closest(out, was[i], was)
			}
		} else {
			at = closest(out, x, was)
		}
		if at >= 0 {
			has, wants := parts(out[at]), parts(x)
			if both, ok := redoneParts(from, has, wants); ok {
				out[at] = strings.Join(both, "\n")
				continue
			}
			x = strings.Join(slices.DeleteFunc(wants, func(p string) bool {
				return itemRE.MatchString(p) && (slices.Contains(from, p) || slices.Contains(has, p))
			}), "\n")
		}
		added = append(added, x)
	}
	out = slices.DeleteFunc(out, func(p string) bool { return p == "" || slices.Contains(was, p) && !slices.Contains(to, p) })
	return append(out, added...)
}

// closest is the index of the paragraph with the most parts in common with p, but for those in except, or -1.
func closest(paragraphs []string, p string, except []string) int {
	best, most := -1, 0
	of := parts(p)
	for i, o := range paragraphs {
		if slices.Contains(except, o) {
			continue
		}
		n := 0
		for _, part := range parts(o) {
			if strings.ContainsFunc(part, unicode.IsLetter) && slices.Contains(of, part) {
				n++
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
	var had, added []string
	for _, p := range paragraphs(was.Body) {
		had = append(had, parts(p)...)
	}
	for _, p := range paragraphs(n.Body) {
		in := parts(p)
		if !slices.ContainsFunc(in, func(x string) bool { return !slices.Contains(had, x) }) {
			continue
		}
		in = slices.DeleteFunc(in, func(x string) bool { return itemRE.MatchString(x) && slices.Contains(had, x) })
		added = append(added, strings.Join(in, "\n"))
	}
	if len(added) == 0 {
		return ""
	}
	n.Body = "\n" + strings.Join(added, "\n\n") + "\n"
	content, err := n.Marshal()
	if err != nil {
		return changed
	}
	return string(content)
}
