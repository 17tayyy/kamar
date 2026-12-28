package factory

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/repo"
)

// WorkPoint is one point of what a task says to do, with where the agent says its change does it, as file:line of
// its branch, or why it says it did not.
type WorkPoint struct {
	Point   string   `json:"point"`
	Where   []string `json:"where,omitempty"`
	NotDone string   `json:"not_done,omitempty"`
}

// workMarker is the line that starts an agent's work map, and removedMarker the one that starts its list of what its
// change removes.
const (
	workMarker    = "WORK MAP"
	removedMarker = "REMOVED"
)

var todoHeading = headingOf(`qu[ée] hacer|what to do`)

// todoPoints are the points of what a task says to do, from the part of its text under «Qué hacer» or "What to do",
// as donePoints reads «Hecho cuando». None when the task does not say.
func todoPoints(text string) []string { return pointsUnder(text, todoHeading) }

// workAsk is the part of an agent's prompt that asks for its work map, with the points it maps numbered, and for the
// list of what its change removes.
func workAsk(points []string) string {
	var b strings.Builder
	b.WriteString("\nThe task says what to do:\n")
	for i, p := range points {
		fmt.Fprintf(&b, "%d. %s\n", i+1, p)
	}
	b.WriteString("After your evidence map, if you give one, and just before your \"Verified:\" line, write your work map: a line " +
		"that says only " + workMarker + ", in these words whatever language you write in, then one line for each of those " +
		"points: its number, a colon, and where your change does it, as file:line of a line your branch adds or changes, " +
		"between backquotes when its path has spaces, separated by commas, such as \"2: internal/x/y.go:42, web/src/z.tsx:10\"; or, for a point you did not do, its " +
		"number, a colon, \"not done:\" and why. Then a line that says only " + removedMarker + ", and a line starting with " +
		"\"- \" for each thing your change removes that existed before, such as an exported function or type, a route, a " +
		"page, an option, a command or a text, with a colon and why, such as \"- the --all option of kamar list: nothing " +
		"reads it\"; or the single line \"- nothing\" when it removes nothing. Before the reviewer reads your change, kamar " +
		"checks that the map covers every point and that each file:line is a line the branch's diff adds or changes, counts " +
		"a point whose file:line is not as not done, and sends the round back to you when the map or the list falls short. " +
		"The reviewer then checks both against the diff.\n")
	return b.String()
}

// workSaid is what an agent's reply says of its work: its map, by the number of the point, nil when it gave none, and
// what it says its change removes, with Nothing when it says it removes nothing.
type workSaid struct {
	Map     map[int]WorkPoint
	Removes []string
	Nothing bool
}

// listed says the reply listed what the change removes, or said it removes nothing.
func (w workSaid) listed() bool { return w.Nothing || len(w.Removes) > 0 }

var notDone = regexp.MustCompile(`(?i)^(?:not done|not possible|did not|didn't|no hecho|no lo hice|no se hizo)\b\s*[:,—–-]?\s*(.*)$`)

// fileLine is a place in a file an agent cites: its path, and its line or run of lines; quotedFileLine is one between
// backquotes, whose path may have spaces; and place is one as the map keeps it.
var (
	fileLine       = regexp.MustCompile("([^\\s,;:'\"()\\[\\]`*]+):(\\d+)(?:\\s*[-–]\\s*(\\d+))?")
	quotedFileLine = regexp.MustCompile("`([^`:]+):(\\d+)(?:\\s*[-–]\\s*(\\d+))?`")
	place          = regexp.MustCompile(`^(.+):(\d+)(?:-(\d+))?$`)
)

// placeOf is a place's path, line and last line, as the map keeps it: path:line or path:first-last.
func placeOf(m []string) string {
	p := strings.TrimSpace(m[0]) + ":" + m[1]
	if m[2] != "" {
		p += "-" + m[2]
	}
	return p
}

var removesNothing = regexp.MustCompile(`(?i)^(?:nothing|none|nada|ninguna?)\b`)

// workOf splits an agent's reply at its work map and its list of what its change removes: what it says without them,
// and them.
func workOf(reply string) (string, workSaid) {
	var said workSaid
	lines := strings.Split(reply, "\n")
	if i := markerAt(lines, workMarker); i >= 0 {
		said.Map = map[int]WorkPoint{}
		end := i + 1
		for ; end < len(lines); end++ {
			raw := strings.TrimLeft(strings.TrimSpace(lines[end]), "-*•> ")
			line := strings.Trim(raw, "*_` ")
			if line == "" {
				if len(said.Map) == 0 {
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
			if why := notDone.FindStringSubmatch(rest); why != nil {
				said.Map[n] = WorkPoint{NotDone: strings.TrimSpace(why[1])}
				continue
			}
			body := rest
			if r := proofLine.FindStringSubmatch(strings.TrimRight(raw, "*_ ")); r != nil {
				// What the line says as written, with the backquotes that may hold a path with spaces.
				body = r[2]
			}
			var where []string
			for _, q := range quotedFileLine.FindAllStringSubmatch(body, -1) {
				where = append(where, placeOf(q[1:]))
			}
			for _, f := range fileLine.FindAllStringSubmatch(quotedFileLine.ReplaceAllString(body, " "), -1) {
				where = append(where, placeOf(f[1:]))
			}
			said.Map[n] = WorkPoint{Where: where}
		}
		lines = cutLines(lines, i, end)
	}
	if i := markerAt(lines, removedMarker); i >= 0 {
		end := i + 1
		for ; end < len(lines); end++ {
			raw := strings.TrimSpace(lines[end])
			if raw == "" {
				if len(said.Removes) == 0 && !said.Nothing {
					continue
				}
				break
			}
			m := bullet.FindStringSubmatch(raw)
			what := raw
			if m != nil {
				what = m[2]
			} else if said.Nothing || len(said.Removes) > 0 {
				break
			}
			what = strings.TrimSpace(strings.Trim(what, " *_"))
			if removesNothing.MatchString(strings.Trim(what, "`.")) && len(said.Removes) == 0 {
				said.Nothing = true
				continue
			}
			if m == nil {
				break
			}
			said.Removes = append(said.Removes, what)
		}
		if len(said.Removes) > 0 {
			said.Nothing = false
		}
		lines = cutLines(lines, i, end)
	}
	if said.Map == nil && !said.listed() {
		return reply, said
	}
	return strings.TrimSpace(strings.Join(lines, "\n")), said
}

// markerAt is the last line that says only marker, or -1.
func markerAt(lines []string, marker string) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.ToUpper(strings.Trim(lines[i], " \t*#_`>:")) == marker {
			return i
		}
	}
	return -1
}

// cutLines are lines without those from i to end, and without the blank line that kept them apart from the rest.
func cutLines(lines []string, i, end int) []string {
	if i > 0 && strings.TrimSpace(lines[i-1]) == "" && end < len(lines) && strings.TrimSpace(lines[end]) == "" {
		end++
	}
	return append(append([]string(nil), lines[:i]...), lines[end:]...)
}

// mapWork is the work map of a round over the task's points: each point with what the agent said of it, nothing when
// it said nothing, and each file:line with its path as the branch has it, out of the worktree's.
func mapWork(points []string, given map[int]WorkPoint, worktree string) []WorkPoint {
	out := make([]WorkPoint, len(points))
	for i, p := range points {
		out[i] = given[i+1]
		out[i].Point = p
		if len(out[i].Where) > 0 {
			where := make([]string, len(out[i].Where))
			for j, w := range out[i].Where {
				where[j] = pathInBranch(w, worktree)
			}
			out[i].Where = where
		}
	}
	return out
}

func pathInBranch(cited, worktree string) string {
	name := filepath.ToSlash(cited)
	if worktree != "" {
		name = strings.TrimPrefix(name, filepath.ToSlash(worktree)+"/")
	}
	return strings.TrimPrefix(name, "./")
}

// differs says the reply gave a work map or a list of what the change removes that says something else than those the
// last review of rounds read, which may be all a finding asks for: another point done or not done, or another thing
// removed. The agent writes both again each round, so the lines it cites and its reasons do not count.
func (w workSaid) differs(rounds []Round, points []string) bool {
	var read Round
	for _, rd := range rounds {
		if rd.Review != nil && rd.Work != nil {
			read = rd
		}
	}
	if read.Work == nil {
		return w.Map != nil || w.listed()
	}
	done := func(p WorkPoint) bool { return p.NotDone == "" && len(p.Where) > 0 }
	if w.Map != nil {
		for i := range points {
			if i >= len(read.Work) || done(w.Map[i+1]) != done(read.Work[i]) {
				return true
			}
		}
	}
	return w.listed() && !slices.Equal(things(w.Removes), things(read.Removes))
}

// moreShortcuts says an agent declares more shortcuts in said than the last review of rounds read, which may be all a
// finding asks for. It words them anew each round, so only how many they are counts.
func moreShortcuts(rounds []Round, said string) bool {
	read := ""
	for _, rd := range rounds {
		if rd.Review != nil {
			read = rd.Shortcuts
		}
	}
	return countShortcuts(said) > countShortcuts(read)
}

func countShortcuts(said string) int {
	n := 0
	for _, s := range strings.Split(said, ";") {
		if !noShortcuts(s) {
			n++
		}
	}
	return n
}

// things are what a list of removals names, in order and once each, without why: "- thing: why".
func things(removes []string) []string {
	var out []string
	for _, r := range removes {
		name, _, _ := strings.Cut(r, ": ")
		out = append(out, plain(strings.Trim(strings.ReplaceAll(name, "`", ""), " *_.:")))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// undone is what a round's work map and its list of what the change removes lack: each point the map does not cover,
// each file:line it cites that is not a line the branch's diff adds or changes, which leaves its point not done, and
// the list when the agent gave none; in Spanish when es says so.
func undone(work []WorkPoint, listed bool, changed map[string][]repo.Lines, es bool) []string {
	var lacks []string
	for i, p := range work {
		if p.NotDone != "" {
			continue
		}
		if len(p.Where) == 0 {
			lacks = append(lacks, fmt.Sprintf(pick(es, "what to do, point %d, %q: the map says neither where your change does it, as file:line, nor why you did not",
				"qué hacer, punto %d, %q: el mapa no dice dónde lo hace el cambio, como archivo:línea, ni por qué no se hizo"), i+1, p.Point))
			continue
		}
		for _, w := range p.Where {
			if !inDiff(w, changed) {
				lacks = append(lacks, fmt.Sprintf(pick(es, "what to do, point %d, %q: %s is not a line the branch's diff adds or changes, so the point counts as not done",
					"qué hacer, punto %d, %q: %s no es una línea que el diff de la rama añada o cambie, así que el punto cuenta como no hecho"), i+1, p.Point, w))
			}
		}
	}
	if !listed {
		lacks = append(lacks, pick(es, "what your change removes: the reply has no "+removedMarker+" list, with each thing it removes that existed and why, or \"- nothing\"",
			"lo que quita el cambio: la respuesta no trae la lista "+removedMarker+", con cada cosa que existía y quita, y por qué, o «- nothing»"))
	}
	return lacks
}

// inDiff says a file:line, or a file:first-last, takes in a line the branch's diff adds or changes.
func inDiff(where string, changed map[string][]repo.Lines) bool {
	m := place.FindStringSubmatch(where)
	if m == nil {
		return false
	}
	first, _ := strconv.Atoi(m[2])
	last := first
	if m[3] != "" {
		last, _ = strconv.Atoi(m[3])
	}
	for _, l := range changed[m[1]] {
		if l.Has(min(first, last), max(first, last)) {
			return true
		}
	}
	return false
}

// workFeedback sends a round back to its agent with what its work map and its list of what it removes lack, before
// any review.
func workFeedback(lacks []string) string {
	var b strings.Builder
	b.WriteString("Before a reviewer reads your change, kamar checked your work map against the branch's diff, and it lacks this:\n")
	for _, l := range lacks {
		b.WriteString("- " + l + "\n")
	}
	b.WriteString("Do what is left of each point, or say in the map why you do not, cite for each point a line your branch adds " +
		"or changes, as it stands now, and give the whole map and the " + removedMarker + " list again.\n")
	return b.String()
}

// workPrompt is the part of a reviewer's prompt with the agent's work map and its list of what its change removes, for
// it to check them against the diff.
func workPrompt(work []WorkPoint, removes []string, nothing bool) string {
	if len(work) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nThe agent's work map, for each point of what the task says to do, where its change does it, as file:line of " +
		"the branch, or why it did not:\n")
	for i, p := range work {
		fmt.Fprintf(&b, "%d. %s\n   ", i+1, p.Point)
		switch {
		case p.NotDone != "":
			b.WriteString("not done: " + p.NotDone)
		case len(p.Where) > 0:
			b.WriteString(strings.Join(p.Where, ", "))
		default:
			b.WriteString("nothing")
		}
		b.WriteString("\n")
	}
	switch {
	case len(removes) > 0:
		b.WriteString("What the agent says its change removes that existed before, each with why:\n")
		for _, r := range removes {
			b.WriteString("- " + r + "\n")
		}
	case nothing:
		b.WriteString("The agent says its change removes nothing that existed before.\n")
	default:
		b.WriteString("The agent did not say what its change removes.\n")
	}
	b.WriteString("Check both against the diff. Each point must be done, whole and not in part, where the map says: one that is " +
		"not, or that the agent did not do without a good reason, is a finding, major unless the task leaves it out. And the " +
		"change must remove nothing that existed, such as an exported function or type, a route, a page, an option, a command " +
		"or a text, that the list does not name: each such removal is a major finding, and so is one the list names without " +
		"a good reason.\n")
	return b.String()
}
