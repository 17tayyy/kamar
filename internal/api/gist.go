package api

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/factory"
)

// gistMost is how much a card says of its work under its title: what fits in the three lines it has.
const gistMost = 220

// paragraphMost is how much of a paragraph, and of each part of a text, is read: past it a card has no room, also once what
// others say too is left out.
const paragraphMost = 4 * gistMost

// saying is what a text, such as that of a task or of an issue, says, read once for the cards that show it.
type saying struct {
	// why, what and rest are its sentences: those of the part that says why, those of the part that says what to do, and
	// the others, each without its Markdown. late are those of the parts that only the one who does it needs.
	why, what, rest, late []sentence
	// points is how many it says have to be so for it to be done.
	points int
}

// sentence is one of a text, and same how it is compared with those of others: two that name each its own task are the same.
type sentence struct {
	text, same string
	// opens says it is the first of its paragraph, or of its point of a list, name that it is in bold, before what is said
	// under it, and code that it names some.
	opens, name, code bool
}

// texts keeps what each text says, since the board is asked for each time something changes and its texts seldom do.
type texts struct {
	mu   sync.Mutex
	kept map[string]*saying
}

// textsKept is how many texts are kept: more than any board shows. Over it they are read again.
const textsKept = 4000

// of is what a text says. With titled its first line is its title, which the card has already.
func (x *texts) of(text string, titled bool) *saying {
	key := text
	if titled {
		key = "\x00" + text
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if s, ok := x.kept[key]; ok {
		return s
	}
	if x.kept == nil || len(x.kept) >= textsKept {
		x.kept = map[string]*saying{}
	}
	s := readText(text, titled)
	x.kept[key] = &s
	return &s
}

// wordEnd is where a word ends, also one with an accent, which \b does not see.
const wordEnd = `(?:$|[^\p{L}\p{N}])`

// The parts of a text, by their headings, in the languages tasks are written in.
var (
	whyPart  = regexp.MustCompile(`(?i)^(?:por qu[ée]|why|problema?|qu[ée] pasa|what happens|motivo|reason)` + wordEnd)
	whatPart = regexp.MustCompile(`(?i)^(?:qu[ée] (?:hacer|hay que hacer|cambiar?)|what (?:to do|to change|changes))` + wordEnd)
	latePart = regexp.MustCompile(`(?i)^(?:hecho cuando|listo cuando|est[áa] acabada cuando|done when|tiene que contestar|it has to answer|prueba|proof|fuera|out|out of scope|decidido|decided|notas|notes|a tener en cuenta)` + wordEnd)
	heading  = regexp.MustCompile(`^(?:#{1,6}\s+(.+?)|(?:\*\*|__)([^*_]{2,60}?):?\s*(?:\*\*|__)(?:\s*\([^)]*\))?)\s*:?\s*$`)
	leading  = regexp.MustCompile(`(?i)^(?:\*\*|__)?(por qu[ée]|why|problema?|qu[ée] (?:hacer|cambiar)|what to (?:do|change)|hecho cuando|done when|fuera|decidido|decided)\s*(?:\*\*|__)?\s*(?:\([^)]*\)\s*)?[:.]\s*(?:\*\*|__)?(?:\s+|$)`)
	listItem = regexp.MustCompile(`^(?:[-*+•]|\d{1,3}[.)])\s+(?:\[[ xX]\]\s+)?`)
	// boldName is the name a paragraph starts with, as in "**Stop.** With no room, nothing starts."
	boldName  = regexp.MustCompile(`^\*\*[^*]+(?:[.!?]\*\*|\*\*\.) `)
	contextOf = regexp.MustCompile(`(?i)^(?:contexto|context)\s*:\s*`)
	// aside is a paragraph on where the text comes from or when its turn is, and not on what it asks.
	aside = regexp.MustCompile(`(?i)^\W*(?:va (?:despu[ée]s|detr[áa]s|antes)|goes (?:after|before|behind)|para despu[ée]s|for later|cada parte es|each part is|sale (?:de|del)|comes from|detectad[oa]|visto en|seen (?:in|while)|encontrad[oa]|found (?:in|while|by))` + wordEnd)
)

var (
	picture = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	pathsIn = regexp.MustCompile("\\s*\\((?:[^()]*[\\w-]+/[\\w./-]+[^()]*|`[^`()]*`)\\)")
	webPage = regexp.MustCompile(`<?https?://[^\s>]+>?`)
	// What is between backticks is code, and stays.
	htmlTag = regexp.MustCompile("`[^`]*`" + `|</?([a-zA-Z][^\s/>]*)(?:[^"'>]|"[^"]*"|'[^']*')*>`)
	noteIn  = regexp.MustCompile("(?s)`[^`\n]*`" + `|<!--.*?(?:-->|$)`)
	taskID  = regexp.MustCompile(`\b[0-9a-f]{8}\b`)
	opening = regexp.MustCompile(`^\([^)]*\)\s*:?\s*`)
)

// inLine are the tags that part no words: the text goes on around them.
const inLine = " a abbr b cite code del em i ins kbd mark q s samp small span strike strong sub sup tt u var "

// untagged is a text without the tags of its HTML, and with what they hold.
func untagged(s string) string {
	return htmlTag.ReplaceAllStringFunc(s, func(tag string) string {
		switch m := htmlTag.FindStringSubmatch(tag); {
		case tag[0] == '`':
			return tag
		case strings.Contains(inLine, " "+strings.ToLower(m[1])+" "):
			return ""
		}
		return " "
	})
}

// uncommented is a text without what its writer hid in it, such as what a template asks for.
func uncommented(s string) string {
	return noteIn.ReplaceAllStringFunc(s, func(found string) string {
		if found[0] == '`' {
			return found
		}
		return ""
	})
}

// proseOf is a paragraph as a card says it: without its Markdown, its addresses or the files it names in brackets.
func proseOf(s string) string {
	s = strings.TrimSpace(s)
	code := strings.HasPrefix(s, "`")
	s = untagged(mdLink.ReplaceAllString(picture.ReplaceAllString(s, ""), "$1"))
	for _, not := range []*regexp.Regexp{pathsIn, webPage} {
		s = not.ReplaceAllString(s, "")
	}
	s = opening.ReplaceAllString(strings.Join(strings.Fields(unmarked(s)), " "), "")
	s = strings.TrimSuffix(s, ":")
	if s == "" {
		return ""
	}
	if last, _ := utf8.DecodeLastRuneInString(s); !strings.ContainsRune(".!?…;", last) {
		s += "."
	}
	// kamar goes without a capital, also first.
	if first, n := utf8.DecodeRuneInString(s); !code && unicode.IsLower(first) && !strings.HasPrefix(s, "kamar") {
		s = string(unicode.ToUpper(first)) + s[n:]
	}
	return s
}

// sentencesOf splits a paragraph where a sentence ends and another starts.
func sentencesOf(s string) []string {
	var out []string
	from := 0
	for i, r := range s {
		if r != ' ' || i == 0 {
			continue
		}
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[i+1:])
		if strings.ContainsRune(".!?…", before) && (unicode.IsUpper(after) || unicode.IsDigit(after) || strings.ContainsRune("«\"¿¡", after)) {
			out = append(out, s[from:i])
			from = i + 1
		}
	}
	return append(out, s[from:])
}

// readText reads a text of Markdown for what a card says of it. It leaves out code, tables, quotes, comments and what is
// folded, and what follows a line of +++, where kamar's sessions put what is only for whoever does it.
func readText(text string, titled bool) saying {
	s := saying{points: factory.CountDone(text)}
	text = strings.TrimSpace(uncommented(text))
	if titled {
		_, text, _ = strings.Cut(text, "\n")
	}
	into := &s.rest
	code, folded := false, 0
	var paragraph []string
	size := map[*[]sentence]int{}
	end := func() {
		whole := strings.Join(paragraph, " ")
		paragraph = paragraph[:0]
		// Past what a card may show, with room for what others say too, the rest of a part does not matter.
		if whole == "" || size[into] > paragraphMost {
			return
		}
		whole = clip(whole, paragraphMost)
		to := into
		if m := leading.FindStringSubmatch(whole); m != nil {
			// A part may have its name on the line it starts with, as in "**Why:** It fails."
			if part := s.partOf(m[1]); part != nil {
				if to, whole = part, whole[len(m[0]):]; whole == "" {
					into = part
				}
			}
		}
		if whole = contextOf.ReplaceAllString(whole, ""); aside.MatchString(whole) {
			return
		}
		named, raw := boldName.MatchString(whole), sentencesOf(strings.ReplaceAll(whole, "**", ""))
		if whole = proseOf(whole); utf8.RuneCountInString(whole) >= 12 {
			size[to] += len(whole)
			for i, x := range sentencesOf(whole) {
				*to = append(*to, sentence{text: x, same: taskID.ReplaceAllString(strings.ToLower(x), "#"),
					opens: i == 0, name: i == 0 && named, code: i < len(raw) && strings.Contains(raw[i], "`")})
			}
		}
	}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			end()
			code = !code
			continue
		}
		if code || strings.HasPrefix(line, "|") || strings.HasPrefix(line, ">") {
			continue
		}
		if strings.HasPrefix(line, "+++") {
			break
		}
		if folded > 0 || strings.HasPrefix(line, "<details") {
			end()
			folded = max(folded+strings.Count(line, "<details")-strings.Count(line, "</details>"), 0)
			continue
		}
		if line == "" || strings.Trim(line, "-*_=") == "" {
			end()
			continue
		}
		if line[0] == '#' || strings.HasPrefix(line, "**") || strings.HasPrefix(line, "__") {
			if m := heading.FindStringSubmatch(line); m != nil {
				end()
				if into = s.partOf(m[1] + m[2]); into == nil {
					into = &s.rest
				}
				continue
			}
		}
		if at := listItem.FindStringIndex(line); at != nil {
			end()
			line = line[at[1]:]
		}
		paragraph = append(paragraph, line)
	}
	end()
	return s
}

// partOf is the part of a text a heading starts, or nil for one that says nothing of what it is.
func (s *saying) partOf(name string) *[]sentence {
	name = strings.Trim(name, "*_ ")
	switch {
	case whyPart.MatchString(name):
		return &s.why
	case whatPart.MatchString(name):
		return &s.what
	case latePart.MatchString(name):
		return &s.late
	}
	return nil
}

// shared says which sentences more than one of the texts has, as what is pasted in each of the parts of a work: it tells
// none of them apart.
func shared(all map[*saying]bool) map[string]bool {
	in, out := map[string]*saying{}, map[string]bool{}
	for s := range all {
		for _, part := range [][]sentence{s.why, s.what, s.rest} {
			for _, x := range part {
				if of, ok := in[x.same]; !ok {
					in[x.same] = s
				} else if of != s {
					out[x.same] = true
				}
			}
		}
	}
	return out
}

// gist is what a card says of a text: why it is asked or, once done, what it asked, and then the rest, without the
// sentences in but.
func (s *saying) gist(done bool, but map[string]bool) string {
	parts := [][]sentence{s.why, s.rest, s.what, s.late}
	if done {
		parts = [][]sentence{s.what, s.rest, s.why, s.late}
	}
	first := func(but map[string]bool) string {
		var b strings.Builder
		for _, part := range parts {
			for _, x := range part {
				// Whatever its letters take, this is more than fits.
				if b.Len() > utf8.UTFMax*gistMost {
					return b.String()
				}
				if !but[x.same] {
					b.WriteString(x.text + " ")
				}
			}
		}
		return b.String()
	}
	own := first(but)
	if own == "" {
		own = first(nil)
	}
	return shorten(strings.TrimSpace(own), gistMost)
}

// reasonMost and changeMost are how much the panel of a pull request says of why it was made, and of what it does: about
// two sentences of each.
const (
	reasonMost = 280
	changeMost = 340
)

// whileRoom are the first of some sentences, whole while they fit in most characters.
func whileRoom(all []sentence, most int) string {
	var b strings.Builder
	for _, x := range all {
		if aside.MatchString(x.text) {
			continue
		}
		if b.Len() > 0 && utf8.RuneCountInString(b.String()+x.text) > most {
			break
		}
		b.WriteString(x.text + " ")
	}
	return shorten(strings.TrimSpace(b.String()), most)
}

// reason is why a text says its work is asked, in its own words: empty when it does not say.
func (s *saying) reason() string { return whileRoom(s.why, reasonMost) }

// change is what a text says to do, by how each of its points starts, which is what they are about: the rest is detail for
// whoever does it, and so are the points that start with names of the code, after the first. It is empty when it has no
// part for it.
func (s *saying) change() string {
	var points []sentence
	for i, x := range s.what {
		if !x.opens {
			continue
		}
		if words := len(strings.Fields(x.text)); words <= 2 || x.name && words <= 5 {
			// It is only its name, or what heads the points under it.
			if i+1 == len(s.what) || s.what[i+1].opens {
				continue
			}
			x = s.what[i+1]
		}
		if x.code && len(points) > 0 {
			continue
		}
		if point, ok := strings.CutSuffix(x.text, ";"); ok {
			x.text = point + "."
		}
		points = append(points, x)
	}
	return whileRoom(points, changeMost)
}

// openingSays is what the description of a pull request opens with.
func (x *texts) openingSays(body string) string {
	s := x.of(openingOf(body), false)
	return whileRoom(slices.Concat(s.what, s.rest, s.why, s.late), changeMost)
}

// shorten cuts a text to most characters at the end of a word.
func shorten(s string, most int) string {
	r := []rune(s)
	if len(r) <= most {
		return s
	}
	cut := string(r[:most-1])
	if i := strings.LastIndexByte(cut, ' '); i > len(cut)/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.(«\"") + "…"
}

// headline is the title of a card: the first line of its text, cut at the end of a word.
func headline(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return shorten(strings.TrimSpace(mdTitle.ReplaceAllString(line, "")), headlineMost)
}

// headlineMost is how much of a title the board gives: more than its cards and rows have room for.
const headlineMost = 200

// openingOf is the first paragraph of the description of a pull request that says something. What follows it is how it was
// done, or what a bot adds to all of them.
func openingOf(body string) string {
	for part := range strings.SplitSeq(uncommented(strings.ReplaceAll(body, "\r\n", "\n")), "\n\n") {
		if s := readText(part, false); len(s.why)+len(s.what)+len(s.rest)+len(s.late) > 0 {
			return part
		}
	}
	return ""
}
