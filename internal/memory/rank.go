package memory

import (
	"math"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/memory/note"
)

// Ranked is a note of a project's shelves with how much it has to do with a text.
type Ranked struct {
	Note  *note.Note
	Score float64
}

// relevantScore is the score from which a note has to do with the text.
const relevantScore = 2

// Relevant says whether the note has to do with the text it was ranked for.
func (r Ranked) Relevant() bool { return r.Score >= relevantScore }

// Rank is the pitfalls, preferences and decisions of these shelves for a text on the repository named repo: those
// that have to do with it first, by score, and the rest as ForWork orders them when there is no text. A note scores
// for the files and folders the text names against its sources and applies_to, and for the words of the text in its
// name and tags, which count three times as much, and in its description, those few notes use counting more.
func (b Brain) Rank(text string, shelves []string, repo string) []Ranked {
	_, project, _ := b.workNotes(shelves, repo)
	return rank(text, repo, project)
}

// RankNotes is Rank over any notes, such as those of a shelf on disk.
func RankNotes(text, repo string, notes []*note.Note) []Ranked { return rank(text, repo, notes) }

func rank(text, repo string, notes []*note.Note) []Ranked {
	out := make([]Ranked, len(notes))
	mentions := mentioned(text)
	words := map[string]bool{}
	for _, w := range wordsOf(text) {
		words[w] = true
	}
	type fields struct{ strong, weak map[string]bool }
	of := make([]fields, len(notes))
	df := map[string]int{}
	for i, n := range notes {
		f := fields{strong: map[string]bool{}, weak: map[string]bool{}}
		for _, w := range wordsOf(n.Name + " " + strings.Join(n.Tags, " ")) {
			f.strong[w] = true
		}
		for _, w := range wordsOf(n.Description) {
			f.weak[w] = true
		}
		for w := range words {
			if f.strong[w] || f.weak[w] {
				df[w]++
			}
		}
		of[i] = f
	}
	for i, n := range notes {
		score := float64(pathScore(n, repo, mentions))
		for w := range words {
			idf := math.Log(float64(len(notes)+1) / float64(max(df[w], 1)))
			switch {
			case of[i].strong[w]:
				score += 3 * idf
			case of[i].weak[w]:
				score += idf
			}
		}
		out[i] = Ranked{Note: n, Score: score}
	}
	slices.SortStableFunc(out, func(a, b Ranked) int {
		switch {
		case a.Relevant() != b.Relevant():
			if a.Relevant() {
				return -1
			}
			return 1
		case !a.Relevant() || a.Score == b.Score:
			return 0
		case a.Score > b.Score:
			return -1
		}
		return 1
	})
	return out
}

var (
	urlRE     = regexp.MustCompile(`\S+://\S+`)
	pathRE    = regexp.MustCompile(`[\p{L}\p{N}_.\-/*~]+`)
	fileExtRE = regexp.MustCompile(`^[^.]+.*\.[A-Za-z][A-Za-z0-9]{0,5}$`)
)

// mention is a file or folder a text names: a path from a repository's root, or a file's name alone.
type mention struct {
	path   string
	folder bool
}

func mentioned(text string) []mention {
	var out []mention
	for _, tok := range pathRE.FindAllString(urlRE.ReplaceAllString(text, " "), -1) {
		tok = strings.TrimLeft(strings.TrimPrefix(tok, "./"), "/")
		tok = strings.TrimRight(tok, ".-")
		folder := strings.HasSuffix(tok, "/")
		tok = strings.TrimRight(tok, "/")
		if tok == "" || strings.ContainsAny(tok, "*~") {
			continue
		}
		file := fileExtRE.MatchString(path.Base(tok))
		if !strings.Contains(tok, "/") && !file && !folder {
			continue
		}
		m := mention{path: tok, folder: folder || !file}
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// pathScore is how closely a note's sources and applies_to reach the files and folders a text names: 10 for the
// same file, 8 for a file of the same name, 6 for a folder holding it or held in it, 3 for a file of the same folder.
func pathScore(n *note.Note, repo string, mentions []mention) int {
	best := 0
	for _, src := range n.Sources {
		rest, ok := strings.CutPrefix(src, "file:")
		if !ok {
			continue
		}
		rest = strings.TrimSuffix(lineAnchor.ReplaceAllString(rest, ""), "/")
		if first, inside, ok := strings.Cut(rest, "/"); ok && strings.EqualFold(first, repo) {
			rest = inside
		}
		for _, m := range mentions {
			best = max(best, reachPath(rest, m))
		}
	}
	for _, g := range n.AppliesTo {
		for _, m := range mentions {
			best = max(best, reachGlob(g, repo, m))
		}
	}
	return best
}

var lineAnchor = regexp.MustCompile(`(:\d+)+$|#.*$`)

func reachPath(ref string, m mention) int {
	switch {
	case !m.folder && !strings.Contains(m.path, "/"):
		if path.Base(ref) == m.path {
			return 8
		}
	case ref == m.path:
		return 10
	case strings.HasPrefix(m.path, ref+"/") || strings.HasPrefix(ref, m.path+"/"):
		return 6
	case !m.folder && path.Dir(ref) == path.Dir(m.path) && path.Dir(ref) != ".":
		return 3
	}
	return 0
}

func reachGlob(g, repo string, m mention) int {
	if !m.folder && !strings.Contains(m.path, "/") {
		if base := path.Base(g); strings.Trim(base, "*") != "" {
			if ok, _ := path.Match(base, m.path); ok {
				return 8
			}
		}
		return 0
	}
	if note.MatchGlob(g, m.path) || note.MatchGlob(g, repo+"/"+m.path) {
		return 10
	}
	literal := g
	if i := strings.IndexAny(g, "*?["); i >= 0 {
		literal = g[:strings.LastIndex(g[:i], "/")+1]
	}
	literal = strings.TrimSuffix(literal, "/")
	switch {
	case literal == "":
	case m.folder && (strings.HasPrefix(literal+"/", m.path+"/") || note.MatchGlob(g, m.path+"/x")):
		return 6
	case !m.folder && literal == path.Dir(m.path):
		return 3
	}
	return 0
}

var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`that this these those with from have when what which where there their they them then
		than will would should could into over about after before only also some more most other such each just like must
		does done been being were your yours make made very much many here want need same says said
		para como pero porque cuando donde esta este esto estos estas tiene tienen hace hacer sobre entre desde hasta todo
		todos toda todas otra otro otras otros cada solo también tambien antes después despues ahora mismo misma puede
		pueden debe deben sean sino aunque mientras según segun nada algo ella ellos hacen sigue siguen igual ya están
		estan será sera sería seria`) {
		stopwords[stem(w)] = true
	}
}

// wordsOf are the words of a text worth comparing, cut to a stem so that a plural or a near form still matches.
func wordsOf(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if utf8.RuneCountInString(w) < 4 {
			continue
		}
		if s := stem(w); !stopwords[s] && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func stem(w string) string {
	w = strings.TrimSuffix(w, "s")
	if r := []rune(w); len(r) > 6 {
		return string(r[:6])
	}
	return w
}
