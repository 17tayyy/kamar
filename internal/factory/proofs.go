package factory

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Proof is one point of when a task is done, as its text says it, with the files of the round's evidence the agent
// says show it, or why it says it could not show it.
type Proof struct {
	Point   string   `json:"point"`
	Files   []string `json:"files,omitempty"`
	NotDone string   `json:"not_done,omitempty"`
}

// proofsMarker is the line that starts an agent's evidence map, at the end of its reply.
const proofsMarker = "EVIDENCE MAP"

// doneHeading is a line that starts the part of a task that says when it is done, in the languages tasks are written
// in.
var doneHeading = headingOf(`hecho cuando|done when|listo cuando`)

// headingOf is a line that starts the part of a task with one of names, as a Markdown heading, in bold, or followed
// by a colon, and what comes after it on the same line.
func headingOf(names string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)^\s*(?:#{1,6}\s*)?(?:\*\*|__)?\s*(?:` + names + `)\s*(?:$|:\s*(?:\*\*|__)?\s*(.*)$|(?:\*\*|__)\s*:?\s*(.*)$)`)
}

// sectionHeading is a line that starts another part of a task: a Markdown heading, or a line in bold on its own.
var sectionHeading = regexp.MustCompile(`^\s*(?:#{1,6}\s+\S|(?:\*\*|__)[^*_]+(?:\*\*|__)\s*:?\s*$)`)

var bullet = regexp.MustCompile(`^(\s*)(?:[-*+•]|\d{1,3}[.)])\s+(.*)$`)

// presents is what follows a heading on its line and only introduces the list under it: it goes on from the heading with
// a comma, ends with a colon or halfway, as in "there are tests that", or is all in brackets.
var presents = regexp.MustCompile(`(?i)^[\s*_]*,|(?::|\b(?:que|that))[\s*_]*$|^[\s*_]*\([^()]*\)[\s*_]*$`)

// donePoints are the points of when a task is done, from the part of its text under «Hecho cuando» or "Done when":
// each item of its list at the outermost level, with the items nested in it, or the whole part when it has no list.
// None when the task does not say. ui/src/work/done.ts reads them for the app, and testdata/points.json tests both.
func donePoints(text string) []string { return pointsUnder(text, doneHeading) }

// CountDone is how many points a text says have to be so for it to be done.
func CountDone(text string) int { return len(donePoints(text)) }

// pointsUnder are the points of the part of a task that heading starts: each item of its list at the outermost
// level, with the items nested in it, after what the line of the heading says unless it only presents them, or the
// whole part when it has no list. None when the task has no such part.
func pointsUnder(text string, heading *regexp.Regexp) []string {
	lines := strings.Split(text, "\n")
	start := -1
	var inline string
	for i, line := range lines {
		if m := heading.FindStringSubmatch(line); m != nil {
			start, inline = i+1, strings.TrimSpace(m[1]+m[2])
			break
		}
	}
	if start < 0 {
		return nil
	}
	var points, paragraph []string
	outer := -1
part:
	for _, line := range lines[start:] {
		if sectionHeading.MatchString(line) {
			break
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		if m := bullet.FindStringSubmatch(line); m != nil {
			indent, what := len(m[1]), strings.TrimSpace(m[2])
			if outer < 0 || indent <= outer {
				outer = indent
				points = append(points, what)
			} else {
				points[len(points)-1] += " " + what
			}
			continue
		}
		switch {
		case len(points) == 0:
			paragraph = append(paragraph, strings.TrimSpace(line))
		case line[0] == ' ' || line[0] == '\t':
			points[len(points)-1] += " " + strings.TrimSpace(line)
		default:
			break part
		}
	}
	if len(points) == 0 {
		if inline != "" {
			paragraph = append([]string{inline}, paragraph...)
		}
		if len(paragraph) > 0 {
			points = []string{strings.Join(paragraph, " ")}
		}
	} else if inline != "" && !presents.MatchString(inline) {
		points = append([]string{inline}, points...)
	}
	return points
}

// proofsAsk is the part of an agent's prompt that asks for its evidence map, with the points it maps numbered.
func proofsAsk(points []string) string {
	var b strings.Builder
	b.WriteString("\nThe task says it is done when:\n")
	for i, p := range points {
		fmt.Fprintf(&b, "%d. %s\n", i+1, p)
	}
	b.WriteString("End your reply, just before its \"Verified:\" line, with your evidence map: a line that says only " + proofsMarker +
		", in these words whatever language you write in, then one line for each of those points: its number, a colon, and " +
		"the names of the files you left in KAMAR_EVIDENCE that show it, separated by commas, such as \"2: go-test.txt, " +
		"page.png\"; or, for a point you could not show, its number, a colon, \"not possible:\" and why. Cite only files of " +
		"this round's folder, by the name kamar keeps them with, and leave none empty: before the reviewer reads your " +
		"change, kamar checks that the map covers every point and that each file it cites is there with something in it, " +
		"and sends the round back to you when it does not. Whether each file shows its point is the reviewer's to judge.\n")
	return b.String()
}

var proofLine = regexp.MustCompile(`^(\d{1,3})\s*[.:)]?\s*[:—–-]?\s*(.*)$`)

var notPossible = regexp.MustCompile(`(?i)^(?:not possible|could not|couldn't|no se pudo|no es posible)\b\s*[:,—–-]?\s*(.*)$`)

// proofsOf splits an agent's reply at its evidence map: what it says without it, and the map, by the number of the
// point, nil when it gave none.
func proofsOf(reply string) (string, map[int]Proof) {
	lines := strings.Split(reply, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.ToUpper(strings.Trim(lines[i], " \t*#_`>:")) != proofsMarker {
			continue
		}
		proofs := map[int]Proof{}
		end := i + 1
		for ; end < len(lines); end++ {
			line := strings.Trim(strings.TrimLeft(strings.TrimSpace(lines[end]), "-*•> "), "*_` ")
			if line == "" {
				if len(proofs) == 0 {
					continue
				}
				break
			}
			m := proofLine.FindStringSubmatch(line)
			if m == nil {
				break
			}
			n, _ := strconv.Atoi(m[1])
			rest := strings.TrimSpace(strings.Trim(m[2], " *_`"))
			if why := notPossible.FindStringSubmatch(rest); why != nil {
				proofs[n] = Proof{NotDone: strings.TrimSpace(why[1])}
				continue
			}
			var files []string
			for _, f := range strings.FieldsFunc(rest, func(r rune) bool { return r == ',' || r == ';' }) {
				if f = strings.Trim(strings.TrimSpace(f), "`*_\"'"); f != "" {
					files = append(files, f)
				}
			}
			proofs[n] = Proof{Files: files}
		}
		if i > 0 && strings.TrimSpace(lines[i-1]) == "" && end < len(lines) && strings.TrimSpace(lines[end]) == "" {
			end++
		}
		says := append(append([]string(nil), lines[:i]...), lines[end:]...)
		return strings.TrimSpace(strings.Join(says, "\n")), proofs
	}
	return reply, nil
}

// mapProofs is the evidence map of a round over the task's points: each point with what the agent said of it, nothing
// when it said nothing. A file it cites that the round's evidence keeps under another name, as one cited by its path
// or moved out of a subfolder, goes by that name, for the page and the reviewer to find it.
func mapProofs(points []string, given map[int]Proof, rd Round, dir string) []Proof {
	sizes, flattened := evidenceSizes(rd), flattenedNames(rd)
	out := make([]Proof, len(points))
	for i, p := range points {
		out[i] = given[i+1]
		out[i].Point = p
		if len(out[i].Files) > 0 {
			out[i].Files = slices.Clone(out[i].Files)
		}
		for j, f := range out[i].Files {
			if name := evidenceNameOf(f, dir, flattened); name != f {
				if _, ok := sizes[name]; ok {
					out[i].Files[j] = name
				}
			}
		}
	}
	return out
}

func evidenceSizes(rd Round) map[string]int64 {
	sizes := map[string]int64{}
	for _, f := range rd.Evidence {
		sizes[f.Name] = f.Size
	}
	return sizes
}

// flattenedNames are the names a round's evidence keeps the files moved out of a subfolder with, by their path.
func flattenedNames(rd Round) map[string]string {
	flattened := map[string]string{}
	for _, f := range rd.Flattened {
		if orig, kept, ok := strings.Cut(f, ": kept as "); ok {
			flattened[orig] = kept
		}
	}
	return flattened
}

// evidenceNameOf is the name under which a round's evidence keeps a file an agent cites: as it left it, out of its
// folder's path, or moved out of a subfolder.
func evidenceNameOf(cited, dir string, flattened map[string]string) string {
	name := filepath.ToSlash(strings.TrimSpace(cited))
	for _, prefix := range []string{filepath.ToSlash(dir) + "/", "$KAMAR_EVIDENCE/", "${KAMAR_EVIDENCE}/", "KAMAR_EVIDENCE/", "./"} {
		name = strings.TrimPrefix(name, prefix)
	}
	if kept, ok := flattened[name]; ok {
		return kept
	}
	return strings.ReplaceAll(name, "/", "-")
}

// unproven is what a round's evidence map lacks: each point it does not cover, and each file it cites that the
// round's evidence does not have or has empty, in Spanish when es says so. Nothing when the task does not say when it is
// done.
func unproven(proofs []Proof, rd Round, dir string, es bool) []string {
	sizes := evidenceSizes(rd)
	flattened := flattenedNames(rd)
	var lacks []string
	for i, p := range proofs {
		switch {
		case p.NotDone != "":
		case len(p.Files) == 0:
			lacks = append(lacks, fmt.Sprintf(pick(es, "point %d, %q: the map cites no file for it, nor says why it could not be shown",
				"punto %d, %q: el mapa no cita ningún archivo que lo enseñe, ni dice por qué no se pudo enseñar"), i+1, p.Point))
		default:
			for _, f := range p.Files {
				size, ok := sizes[evidenceNameOf(f, dir, flattened)]
				switch {
				case !ok:
					lacks = append(lacks, fmt.Sprintf(pick(es, "point %d, %q: %s is not in this round's evidence", "punto %d, %q: %s no está entre las pruebas de esta ronda"), i+1, p.Point, f))
				case size == 0:
					lacks = append(lacks, fmt.Sprintf(pick(es, "point %d, %q: %s is empty", "punto %d, %q: %s está vacío"), i+1, p.Point, f))
				}
			}
		}
	}
	return lacks
}

// proofsFeedback sends a round back to its agent with what its evidence map lacks, before any review.
func proofsFeedback(lacks []string, dir string) string {
	var b strings.Builder
	b.WriteString("Before a reviewer reads your change, kamar checked your evidence map against this round's evidence, in " + dir +
		", and it lacks this:\n")
	for _, l := range lacks {
		b.WriteString("- " + l + "\n")
	}
	b.WriteString("Leave the evidence of each point in the new round's KAMAR_EVIDENCE: what you left in " + dir + " stays " +
		"there, and you may copy into the new folder what of it still shows its point. Then give the whole map again. When " +
		"you cannot show a point, say so in the map with why.\n")
	return b.String()
}

// proofsPrompt is the part of a reviewer's prompt with the agent's evidence map, for it to judge whether each file
// shows its point.
func proofsPrompt(proofs []Proof, dir string) string {
	if len(proofs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nThe agent's evidence map, for each point of when the task is done, the files of this round's evidence, in " +
		dir + ", that it says show it, or why it could not show it:\n")
	for i, p := range proofs {
		fmt.Fprintf(&b, "%d. %s\n   ", i+1, p.Point)
		switch {
		case p.NotDone != "":
			b.WriteString("not possible: " + p.NotDone)
		case len(p.Files) > 0:
			b.WriteString(strings.Join(p.Files, ", "))
		default:
			b.WriteString("nothing")
		}
		b.WriteString("\n")
	}
	b.WriteString("Read each file and judge whether it shows its point. A point it does not show, or one the agent says it could " +
		"not show without a good reason, is a finding on the file \"evidence\".\n")
	return b.String()
}
