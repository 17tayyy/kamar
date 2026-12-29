package factory

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/store"
)

// Decision is a question for the user as a choice: short, with a line or two of context, from two to four options, of
// which exactly one, Recommended, numbered from 1, is the one its asker would pick.
type Decision struct {
	Question    string   `json:"question"`
	Context     string   `json:"context,omitempty"`
	Options     []Option `json:"options"`
	Recommended int      `json:"recommended"`
}

// Option is one of a decision's choices: a short label, and what happens if the user picks it. Do and Say are what
// kamar does with it, for the decisions kamar makes itself: nothing but pass the choice on to the agent when empty.
type Option struct {
	Label  string `json:"label"`
	Effect string `json:"effect"`
	Do     string `json:"do,omitempty"`
	Say    string `json:"say,omitempty"`
}

// What an option of kamar's own decisions does: have the agent go on with its Say, open the pull request as the
// branch is, leave the task to the user, or cancel it.
const (
	DoGoOn    = "go_on"
	DoPublish = "publish"
	DoLook    = "look"
	DoCancel  = "cancel"
)

// The limits of a decision, in characters.
const (
	maxQuestion = 200
	maxContext  = 400
	maxLabel    = 60
	maxEffect   = 200
)

// decisionForm is how an agent writes a decision, and decisionLimits the limits it has to keep, for the prompts that ask
// for one.
const decisionForm = `{"question": "...", "context": "...", "options": [{"label": "...", "effect": "..."}, {"label": "...", "effect": "..."}], "recommended": 1}`

var decisionLimits = fmt.Sprintf("kamar takes a question of at most %d characters, a context of at most %d in one or two lines, and 2 to 4 "+
	"options, each with a label of at most %d characters and an effect of at most %d, in one line each: count them before you reply",
	maxQuestion, maxContext, maxLabel, maxEffect)

// Valid says what is wrong with a decision, or nothing when it is good.
func (d Decision) Valid() error {
	switch {
	case strings.TrimSpace(d.Question) == "":
		return errors.New("it has no question")
	case utf8.RuneCountInString(d.Question) > maxQuestion:
		return fmt.Errorf("its question is longer than %d characters", maxQuestion)
	case strings.Count(strings.TrimSpace(d.Context), "\n") > 1 || utf8.RuneCountInString(d.Context) > maxContext:
		return fmt.Errorf("its context is longer than two lines or %d characters", maxContext)
	case len(d.Options) < 2 || len(d.Options) > 4:
		return fmt.Errorf("it has %d options, not 2 to 4", len(d.Options))
	case d.Recommended < 1 || d.Recommended > len(d.Options):
		return fmt.Errorf("it recommends option %d, not one of its %d", d.Recommended, len(d.Options))
	}
	for i, o := range d.Options {
		switch {
		case strings.TrimSpace(o.Label) == "":
			return fmt.Errorf("option %d has no label", i+1)
		case utf8.RuneCountInString(o.Label) > maxLabel || strings.Contains(o.Label, "\n"):
			return fmt.Errorf("the label of option %d is longer than %d characters or a line", i+1, maxLabel)
		case utf8.RuneCountInString(o.Effect) > maxEffect || strings.Contains(strings.TrimSpace(o.Effect), "\n"):
			return fmt.Errorf("the effect of option %d is longer than %d characters or a line", i+1, maxEffect)
		}
	}
	return nil
}

// Text is the decision as the question in words, for what reads the question as text.
func (d Decision) Text() string {
	var b strings.Builder
	b.WriteString(d.Question)
	if c := strings.TrimSpace(d.Context); c != "" {
		b.WriteString("\n" + c)
	}
	b.WriteString("\n")
	for i, o := range d.Options {
		fmt.Fprintf(&b, "\n%d. %s", i+1, o.Label)
		if i+1 == d.Recommended {
			b.WriteString(" (recommended)")
		}
		if o.Effect != "" {
			b.WriteString(": " + o.Effect)
		}
	}
	return b.String()
}

// Chosen is what the agent hears when the user picks option n, numbered from 1, with what they add in note.
func (d Decision) Chosen(n int, note string) string {
	o := d.Options[n-1]
	say := store.UserChose + o.Label
	if o.Say != "" {
		say += "\n\n" + strings.TrimSpace(o.Say)
	}
	if note = strings.TrimSpace(note); note != "" {
		say += store.UserAdds + note
	}
	return say
}

// decisionOf is the decision an agent's question holds as a JSON object, or why it holds none that is good.
func decisionOf(question string) (*Decision, error) {
	d, err := readDecision(question)
	if err != nil {
		return nil, err
	}
	if err := d.Valid(); err != nil {
		return nil, err
	}
	return d, nil
}

// decisionJSON is the JSON object an agent's question holds, in the quotes of JSON whatever ones it is written in, or why
// it holds none or holds more than one decision, of which the user would only see the first.
func decisionJSON(question string) ([]byte, error) {
	before, raw, after := "", question, ""
	if out, in, ok := strings.Cut(raw, "```json"); ok {
		before = out
		raw, after, _ = strings.Cut(in, "```")
	}
	start, end := strings.Index(raw, "{"), strings.LastIndex(raw, "}")
	if start < 0 || end < start {
		return nil, errors.New("it has no JSON object")
	}
	object, left, more := raw[start:end+1], raw[end+1:], false
	if !json.Valid([]byte(object)) {
		// Its quotes may be all that is wrong with it, or what comes after it.
		if plain, rest, _ := plainJSON(raw[start:]); json.Valid([]byte(plain)) {
			object, left, more = plain, rest, jsonLeft.MatchString(rest)
		}
	}
	if more || decisionKey.MatchString(before) || meantDecision(left) || meantDecision(after) {
		return nil, errors.New("it has more JSON besides its first object, and kamar takes one decision at a time: ask only the one you need first")
	}
	if each, _ := apart(object); len(each) > 1 {
		return nil, errors.New("its JSON holds more than one decision, and kamar takes one at a time: ask only the one you need first")
	}
	return []byte(object), nil
}

// readDecision is the decision an agent's question holds as a JSON object, whatever its limits.
func readDecision(question string) (*Decision, error) {
	raw, err := decisionJSON(question)
	if err != nil {
		return nil, err
	}
	var in struct {
		Question string `json:"question"`
		Context  string `json:"context"`
		Options  []struct {
			Label       string `json:"label"`
			Effect      string `json:"effect"`
			Recommended bool   `json:"recommended"`
		} `json:"options"`
		Recommended json.RawMessage `json:"recommended"`
	}
	var wrong *json.UnmarshalTypeError
	if err := json.Unmarshal(raw, &in); errors.As(err, &wrong) {
		return nil, fmt.Errorf("its JSON does not read: %s is a %s, not what kamar takes there", cmp.Or(strings.Trim(wrong.Field, "."), "it"), wrong.Value)
	} else if err != nil {
		return nil, fmt.Errorf("its JSON does not read: %w", err)
	}
	d := Decision{Question: strings.TrimSpace(in.Question), Context: strings.TrimSpace(in.Context)}
	if d.Question == "" && len(in.Options) == 0 {
		return nil, errors.New("its JSON has no question and no options, under those names")
	}
	var picked []int
	for i, o := range in.Options {
		d.Options = append(d.Options, Option{Label: strings.TrimSpace(o.Label), Effect: strings.TrimSpace(o.Effect)})
		if o.Recommended {
			picked = append(picked, i+1)
		}
	}
	if len(in.Recommended) > 0 && string(in.Recommended) != "null" {
		var one int
		var many []int
		switch {
		case json.Unmarshal(in.Recommended, &one) == nil:
			many = []int{one}
		case json.Unmarshal(in.Recommended, &many) != nil:
			return nil, errors.New("its recommended is not the number of an option")
		}
		for _, n := range many {
			if !slices.Contains(picked, n) {
				picked = append(picked, n)
			}
		}
	}
	if len(picked) != 1 {
		return nil, fmt.Errorf("it recommends %d options, not exactly one", len(picked))
	}
	d.Recommended = picked[0]
	return &d, nil
}

const (
	// jsonQuote is a quote as an agent may write it in JSON: double or single, straight or curly, and escaped or not.
	jsonQuote = "\\\\*[\"“”'‘’]"
	// decisionKeys are the keys of a decision's JSON.
	decisionKeys = "(question|context|options|label|effect|recommended)"
	// jsonColon is what follows a key without quotes, and not a name of code such as parent:: or options :=.
	jsonColon = "\\s*:([^:=]|$)"
	// jsonKey is a key of an object without its quotes.
	jsonKey = "[\\p{L}\\p{N}_$-]+" + jsonColon
)

var (
	// decisionKey is a key of a decision's JSON, in quotes or, in an object, without them: a question that has one was
	// meant as a decision.
	decisionKey = regexp.MustCompile("(?i)" + jsonQuote + decisionKeys + jsonQuote + "\\s*:|\\{([^{}]*,)?\\s*" + decisionKeys + jsonColon)
	// jsonOpens is how JSON may start on a line, in a fence or in quotes or not: a json fence, a brace, or a list of
	// objects, texts or comments.
	jsonOpens = regexp.MustCompile("(?im)^\\s*(```json|(```\\w*\\s*|json\\s*\\n\\s*)?[\"“]?(\\{|\\[[\\s\\[]*(" + jsonQuote + "|\\{|/[/*])))")
	// jsonObject is an object of JSON and not a block of code: its brace has a key after it, with comments before it or not.
	jsonObject = regexp.MustCompile("(?s)^\\{(\\s|\\\\[nrt]|//[^\\n]*\\n|/\\*.*?\\*/)*(" + jsonQuote + "|" + jsonKey + ")")
	// placeholder is a brace of words, not of JSON, such as {id} or {{id}}.
	placeholder = regexp.MustCompile("^\\{\\{?[^{}\\[\\]\"“”'‘’:]+\\}")
	jsonCloses  = regexp.MustCompile("[}\\]][\\s`\"”]*$")
	// labelSaid is the label or the effect of an option, even when its JSON does not read or was cut halfway.
	labelSaid = regexp.MustCompile(`(?i)"(label|effect)"\s*:\s*"((?:[^"\\]|\\.)*)`)
	// decisionOptions is where its options start, listStart where a list of any key does, and optionPiece what they are
	// made of: a brace, a bracket, or a string, followed by a colon when it is a key.
	decisionOptions = regexp.MustCompile(`(?i)"options"\s*:\s*[\[{]`)
	listStart       = regexp.MustCompile(`^\s*\[|"(?:[^"\\]|\\.)*"\s*:\s*\[`)
	optionPiece     = regexp.MustCompile(`[{}\[\]]|"((?:[^"\\]|\\.)*)"?(\s*:)?`)

	// decisionPick is the option a decision recommends, by its number or its label.
	decisionPick = regexp.MustCompile(`(?i)"recommended"\s*:\s*\[?\s*(\d+|"(?:[^"\\]|\\.)*")`)
	jsonStart    = regexp.MustCompile("(?i)(```\\w*\\s*)?[\"“]?([\\[{][\\s\\[{]*" + jsonQuote + "|\\{\\s*" + jsonKey + ")")
	// jsonEnd is what closes the list and the text a decision's JSON may be in.
	jsonEnd = regexp.MustCompile(`^([\s\]]*\])?["”]`)
	// anySaid is a text with its key, whatever it is.
	anySaid = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"\s*:\s*"((?:[^"\\]|\\.)*)"?`)
	// restBlank is what follows JSON that has its lines for itself.
	restBlank = regexp.MustCompile("^[\"”]?[ \\t\\r`]*(\\n|$)")
	// The pieces plainJSON looks for: a quote, a comment, a key without quotes, one escape, and what follows a quote
	// that closes its text.
	anyQuote   = regexp.MustCompile(jsonQuote)
	anyComment = regexp.MustCompile(`^(//[^\n]*|/\*(?s:.*?)\*/)`)
	bareKey    = regexp.MustCompile(`^([\p{L}\p{N}_$-]+)\s*:`)
	oneEscape  = regexp.MustCompile(`(?s)\\([^u])`)
	quoteEnds  = regexp.MustCompile(`^\s*([,:}\]]|$)`)
	fence      = regexp.MustCompile("```\\w*")
	// jsonLeft is JSON left in what follows a decision's.
	jsonLeft = regexp.MustCompile(`^[\s\]]*,|[\[{]\s*["{\[]|"\s*:\s*["\[{]`)
)

// meantDecision says whether an agent wrote its question as a decision in JSON, good or not.
func meantDecision(question string) bool {
	return decisionKey.MatchString(question) || jsonAt(question) >= 0
}

// jsonAt is where a question has JSON as a decision's goes, whatever its keys and however they are written: at its
// start, where any brace but a placeholder's counts, or from a line on to its end, also cut halfway, or in lines of its
// own with a list of options. It is -1 when it has none: other JSON with words after it may be an example in a question
// in words.
func jsonAt(question string) int {
	for _, at := range jsonOpens.FindAllStringIndex(question, -1) {
		rest, opened := question[at[0]:], question[at[1]-1:]
		if placeholder.MatchString(opened) || at[0] > 0 && opened[0] == '{' && !jsonObject.MatchString(opened) {
			continue
		}
		cut := strings.Count(rest, "{")+strings.Count(rest, "[") > strings.Count(rest, "}")+strings.Count(rest, "]")
		if at[0] == 0 || cut || jsonCloses.MatchString(rest) {
			return at[0]
		}
		plain, left, _ := plainJSON(fromBracket(rest))
		if options, _, _ := listed(plain); len(options) > 1 && restBlank.MatchString(left) {
			return at[0]
		}
	}
	return -1
}

// fromBracket is s from its first brace or bracket on, or whole when it has none.
func fromBracket(s string) string { return s[max(strings.IndexAny(s, "[{"), 0):] }

// plainJSON is the first object or list s starts with, in the quotes of JSON whatever ones it is written in, and what
// s has left after it; whole is false when it never closes.
func plainJSON(s string) (plain, left string, whole bool) {
	for range 3 {
		if !strings.HasPrefix(anyQuote.FindString(s), `\`) {
			break
		}
		s = oneEscape.ReplaceAllStringFunc(s, func(e string) string {
			return cmp.Or(map[string]string{`\n`: "\n", `\r`: "\r", `\t`: "\t"}[e], e[1:])
		})
	}
	var b strings.Builder
	depth, last := 0, ' '
	for i := 0; i < len(s); {
		rest := s[i:]
		r, n := utf8.DecodeRuneInString(rest)
		if said := anyComment.FindString(rest); said != "" {
			i += len(said)
			continue
		}
		if key := bareKey.FindStringSubmatch(rest); key != nil && (last == '{' || last == ',') {
			b.WriteString(`"` + key[1] + `"`)
			i, last = i+len(key[1]), '"'
			continue
		}
		if strings.ContainsRune(`"“”'‘’`, r) {
			text, size := plainText(rest)
			b.WriteString(text)
			i, last = i+size, '"'
			continue
		}
		b.WriteRune(r)
		i += n
		switch r {
		case '{', '[':
			depth++
		case '}', ']':
			if depth--; depth <= 0 {
				return b.String(), s[i:], true
			}
		}
		if !unicode.IsSpace(r) {
			last = r
		}
	}
	return b.String(), "", false
}

// plainText is the text s starts with, in the quotes of JSON, and how much of s it takes. A quote that is not JSON's
// closes it only where a text of JSON ends, since it may be an apostrophe; one never closed is left so.
func plainText(s string) (string, int) {
	open, i := utf8.DecodeRuneInString(s)
	alike := `"`
	if open != '"' {
		if alike = `"“”`; strings.ContainsRune(`'‘’`, open) {
			alike = `'‘’`
		}
	}
	var b strings.Builder
	b.WriteByte('"')
	for i < len(s) {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		switch {
		case r == '\\' && i < len(s):
			next, n := utf8.DecodeRuneInString(s[i:])
			i += n
			if !strings.ContainsRune(`'‘’“”`, next) {
				b.WriteRune(r)
			}
			b.WriteRune(next)
		case strings.ContainsRune(alike, r) && (open == '"' || quoteEnds.MatchString(s[i:])):
			b.WriteByte('"')
			return b.String(), i
		case r == '"':
			b.WriteString(`\"`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r != '\r':
			b.WriteRune(r)
		}
	}
	return b.String(), i
}

// salvaged is what the user gets of a decision its agent wrote wrong twice: the decision cut to its limits when its
// length is all that is wrong with it, and in any case the question in words, whole and without its JSON.
func salvaged(question string) (*Decision, string) {
	if d, err := readDecision(question); err == nil {
		if fits := d.fitted(); fits.Valid() == nil {
			return &fits, d.Text()
		}
	}
	return nil, inWords(question)
}

// fitted is d with what is longer than its limits cut to them.
func (d Decision) fitted() Decision {
	line := func(s string, n int) string { return clipRunes(strings.Join(strings.Fields(s), " "), n) }
	d.Question, d.Context = clipRunes(d.Question, maxQuestion), line(d.Context, maxContext)
	d.Options = slices.Clone(d.Options)
	for i, o := range d.Options {
		d.Options[i].Label, d.Options[i].Effect = line(o.Label, maxLabel), line(o.Effect, maxEffect)
	}
	return d
}

// inWords is a question written as a decision in JSON kamar cannot use, in words: what goes around the JSON, and what
// it says, with its options numbered.
func inWords(question string) string {
	start := len(question)
	if at := jsonAt(question); at >= 0 {
		start = at
	}
	for _, re := range []*regexp.Regexp{jsonStart, decisionKey} {
		if at := re.FindStringIndex(question); at != nil {
			start = min(start, at[0])
		}
	}
	before, rest := strings.TrimSpace(question[:start]), question[start:]
	after := ""
	goesOn := func(s string) bool { return meantDecision(s) || jsonLeft.MatchString(s) }
	words := func(s string) string { return strings.Trim(jsonEnd.ReplaceAllString(s, ""), " \t\r\n`,]") }
	if one, left, whole := plainJSON(fromBracket(rest)); whole && !goesOn(left) {
		rest, after = one, words(left)
	} else if in, out, ok := strings.Cut(rest, "\n```"); ok && !goesOn(out) {
		// The fence closes the JSON, also one cut halfway.
		rest, after = in, strings.TrimSpace(out)
	} else if end := strings.LastIndex(rest, "}"); end >= 0 && !goesOn(rest[end+1:]) {
		rest, after = rest[:end+1], words(rest[end+1:])
	}
	all, lost := decisionsIn(rest)
	var asked []string
	options := 0
	for _, one := range all {
		d, whole := saidIn(one)
		lost = lost || !whole
		options += len(d.Options)
		if text := strings.TrimSpace(d.Text()); text != "" {
			asked = append(asked, text)
		}
	}
	switch {
	case before+after == "" && len(asked) == 0:
	case options == 0:
		after = strings.TrimSpace("kamar could not read any options in it: what the agent wrote, whole, is in its session.\n\n" + after)
	case lost:
		after = strings.TrimSpace("kamar does not show all of it here: what the agent wrote, whole, is in its session.\n\n" + after)
	}
	var out []string
	for _, part := range append(append([]string{before}, asked...), after) {
		if part != "" {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return "The agent asked something kamar could not read: its session has it."
	}
	return strings.Join(out, "\n\n")
}

// decisionsIn is the JSON of what an agent asked, in the quotes of JSON: that of each decision when it has several with
// kamar's keys, one after another or in a list or an object, and otherwise all of it as one. lost says there was more
// around them.
func decisionsIn(raw string) (all []string, lost bool) {
	for left, whole := raw, true; whole && left != ""; {
		if at := len(left) - len(fromBracket(left)); !decisionKey.MatchString(left[:at]) {
			lost = lost || len(all) > 0 && strings.ContainsFunc(fence.ReplaceAllString(left[:at], ""), unicode.IsLetter)
			left = left[at:]
		}
		var one string
		one, left, whole = plainJSON(left)
		all = append(all, one)
	}
	var each []string
	several, more := 0, false
	for _, one := range all {
		held, around := apart(one)
		if several += len(held); len(held) == 0 {
			held, around = []string{one}, ""
		}
		each, more = append(each, held...), more || !wordless(around)
	}
	if several > 1 {
		return each, lost || more
	}
	return []string{strings.Join(all, "")}, lost
}

// apart is each object of JSON that has a question or options under kamar's keys, in the order they start and without
// those inside it, and the JSON left around them.
func apart(raw string) (each []string, around string) {
	type object struct {
		n    int // Its place among all the objects.
		asks bool
		text string
	}
	held, count := map[int]string{}, 0
	open := []object{{}}
	closes := func() {
		in, last := &open[len(open)-2], open[len(open)-1]
		if last.asks {
			held[last.n], last.text = last.text, "{}"
		}
		in.text += last.text
		open = open[:len(open)-1]
	}
	from := 0
	for _, m := range optionPiece.FindAllStringSubmatchIndex(raw, -1) {
		piece := raw[m[0]:m[1]]
		open[len(open)-1].text += raw[from:m[0]]
		if from = m[1]; piece == "{" {
			count++
			open = append(open, object{n: count})
		}
		in := &open[len(open)-1]
		in.text += piece
		if m[4] >= 0 && slices.Contains([]string{"question", "options"}, strings.ToLower(raw[m[2]:m[3]])) {
			in.asks = true
		}
		if piece == "}" && len(open) > 1 {
			closes()
		}
	}
	open[len(open)-1].text += raw[from:]
	for len(open) > 1 {
		closes()
	}
	for _, n := range slices.Sorted(maps.Keys(held)) {
		each = append(each, held[n])
	}
	return each, open[0].text
}

// wordless says whether JSON has nothing but keys, brackets and what is empty.
func wordless(js string) bool {
	for _, m := range optionPiece.FindAllStringSubmatch(js, -1) {
		if m[2] == "" && unquoted(m[1]) != "" {
			return false
		}
	}
	return strings.Trim(strings.ReplaceAll(optionPiece.ReplaceAllString(js, ""), "null", ""), " \t\r\n,:") == ""
}

// saidIn is what a decision's JSON says, whether it reads or not and whatever its keys, and whether that is all it says.
func saidIn(raw string) (d Decision, all bool) {
	options, start, end := optionsSaid(raw)
	d.Options = options
	around := raw[:start] + raw[end:]
	if m := decisionPick.FindStringSubmatch(around); m != nil {
		pick := unquoted(strings.Trim(m[1], `"`))
		n, err := strconv.Atoi(pick)
		if err != nil {
			n = 1 + slices.IndexFunc(options, func(o Option) bool { return o.Label == pick })
		}
		if n > 0 && n <= len(options) {
			d.Recommended, around = n, strings.Replace(around, m[0], "", 1)
		}
	}
	var more []string
	for _, m := range anySaid.FindAllStringSubmatch(around, -1) {
		key, said := strings.ToLower(m[1]), unquoted(m[2])
		switch {
		case said == "":
		case key == "question" && d.Question == "":
			d.Question = said
		case key == "context" && d.Context == "":
			d.Context = said
		case start < end || key != "label" && key != "effect":
			more = append(more, said)
		}
	}
	// With keys of its own, the first text around the options is what it asks.
	if d.Question == "" && len(more) > 0 {
		d.Question, more = more[0], more[1:]
	}
	d.Context = strings.TrimSpace(d.Context + "\n" + strings.Join(more, "\n"))
	return d, wordless(anySaid.ReplaceAllString(around, "")) && wordless(optionPiece.ReplaceAllString(raw[start:end], ""))
}

// optionsSaid is the options of a decision's JSON, and where they start and end: those under kamar's key, or else its
// list, or else, with both ends at the end of raw, its labels and effects wherever they are.
func optionsSaid(raw string) (options []Option, start, end int) {
	if at := decisionOptions.FindStringIndex(raw); at != nil {
		each, n := optionsIn(raw[at[1]:])
		options, start, end = each, at[0], at[1]+n
	}
	if len(options) == 0 {
		options, start, end = listed(raw)
	}
	var labels []Option
	for _, m := range labelSaid.FindAllStringSubmatch(raw, -1) {
		if said := unquoted(m[2]); said == "" {
			continue
		} else if strings.EqualFold(m[1], "label") {
			labels = append(labels, Option{Label: said})
		} else if len(labels) > 0 {
			labels[len(labels)-1].Effect = said
		}
	}
	// Read one by one, options of any form come whole, each with its own effect.
	if len(labels) > len(options) {
		return labels, len(raw), len(raw)
	}
	return options, start, end
}

// listed is the options of JSON with keys of its own: its first list of two objects or more, or else of two things or
// more, or itself when it is one, and where it starts and ends, both the end of raw when it has none.
func listed(raw string) (options []Option, start, end int) {
	start, end = len(raw), len(raw)
	for _, at := range listStart.FindAllStringIndex(raw, -1) {
		objects := strings.HasPrefix(strings.TrimLeft(raw[at[1]:], " \t\r\n"), "{")
		if options != nil && !objects {
			continue
		}
		if each, n := optionsIn(raw[at[1]:]); len(each) > 1 {
			if options, start, end = each, at[0], at[1]+n; objects {
				break
			}
		}
	}
	return options, start, end
}

// optionsIn is the options of a list, or of an object by their names, given from after its bracket, and how much of raw
// they take: each a string, or an object whose label is its "label", or else its first string, and the rest the effect.
func optionsIn(raw string) ([]Option, int) {
	var out []Option
	depth, key := 1, ""
	for _, at := range optionPiece.FindAllStringSubmatchIndex(raw, -1) {
		piece, said := raw[at[0]:at[1]], ""
		if at[2] >= 0 {
			said = unquoted(raw[at[2]:at[3]])
		}
		switch {
		case piece == "{" || piece == "[":
			if depth++; depth == 2 {
				out = append(out, Option{Label: key})
				key = ""
			}
		case piece == "}" || piece == "]":
			key = ""
			if depth--; depth == 0 {
				return labelled(out), at[1]
			}
		case at[4] >= 0:
			if key = said; depth == 1 && slices.Contains([]string{"question", "context", "recommended"}, strings.ToLower(key)) {
				// The options were never closed: this is the decision's again.
				return labelled(out), at[0]
			}
		case said == "":
		case depth == 1 && key != "":
			out = append(out, Option{Label: key, Effect: said})
			key = ""
		case depth == 1:
			out = append(out, Option{Label: said})
		default:
			switch o := &out[len(out)-1]; {
			case o.Label == "":
				o.Label = said
			case depth == 2 && strings.EqualFold(key, "label"):
				o.Label, o.Effect = said, strings.TrimSuffix(o.Label+"; "+o.Effect, "; ")
			case o.Effect == "":
				o.Effect = said
			default:
				o.Effect += "; " + said
			}
		}
	}
	return labelled(out), len(raw)
}

// labelled is the options that say something.
func labelled(options []Option) []Option {
	return slices.DeleteFunc(options, func(o Option) bool { return o.Label == "" })
}

// unquoted is what a JSON string says, given without its quotes, even when it was cut or has line breaks in it.
func unquoted(said string) string {
	_ = json.Unmarshal([]byte(`"`+strings.ReplaceAll(said, "\n", `\n`)+`"`), &said)
	return strings.TrimSpace(said)
}

// questionUnread is what an agent is told when kamar could not take the decision its question holds, why, to write it
// again.
func questionUnread(why error) string {
	return "kamar could not take the question your last reply ended with as a decision: " + why.Error() + ". The user has not seen it.\n\n" +
		"Ask it again now, the same question, and do nothing else: end your reply with a line that says only " + askMarker +
		", followed by its JSON object, of this form: " + decisionForm + ". Mind its limits: " + decisionLimits + ". Shorten what is " +
		"longer, without leaving out what the user needs to choose. Only if you no longer need the answer, finish the task instead, " +
		"with the reply you were asked for at first.\n"
}

// lookOption and cancelOption are the options every stop has, in Spanish when es says so, as all kamar asks on its own.
func lookOption(es bool) Option {
	return Option{Do: DoLook, Label: pick(es, "I'll look at it myself", "Lo miro yo"),
		Effect: pick(es, "The work waits as it is; its agent goes on only with what you tell it.", "El trabajo espera como está; su agente solo sigue con lo que tú le digas.")}
}

func cancelOption(es bool) Option {
	return Option{Do: DoCancel, Label: pick(es, "Cancel the work", "Cancelar el trabajo"),
		Effect: pick(es, "The work ends cancelled, with its worktree and branch left as they are.", "El trabajo acaba cancelado, y su worktree y su rama se quedan como están.")}
}

// publishOption opens the pull request as the branch is, which carries says what it goes with.
func publishOption(es bool, carries string) Option {
	return Option{Do: DoPublish, Label: pick(es, "Open the PR as it is", "Abrir el PR como está"),
		Effect: pick(es, "kamar pushes the branch and opens the draft pull request, ", "kamar sube la rama y abre el pull request en borrador, ") + carries + "."}
}

func withFindings(es bool) string {
	return pick(es, "with the findings in it", "con lo que encontró el revisor dentro")
}

// afterRounds is how many rounds a task had, in words.
func afterRounds(es bool, n int) string {
	if n == 1 {
		return pick(es, "after 1 round", "tras 1 ronda")
	}
	return fmt.Sprintf(pick(es, "after %d rounds", "tras %d rondas"), n)
}

// goesOn ends the question of every stop.
func goesOn(es bool) string {
	return pick(es, " How does the work go on?", " ¿Cómo sigue el trabajo?")
}

// ReviewerStop is the decision of a task whose reviewer still finds problems after rounds rounds, with the feedback
// another round gives the agent, in Spanish when es says so.
func ReviewerStop(rounds int, feedback string, es bool) *Decision {
	return &Decision{
		Question: pick(es, "The reviewer still finds problems ", "El revisor sigue viendo problemas ") + afterRounds(es, rounds) + "." + goesOn(es),
		Context: pick(es, "The agent has not seen the last review yet; its findings are in the last round.",
			"El agente todavía no ha visto la última revisión; lo que encontró está en la última ronda."),
		Options: []Option{
			{Label: pick(es, "Another round with what the reviewer asks", "Otra ronda con lo que pide el revisor"),
				Effect: pick(es, "The agent fixes the last review's findings, then the gates and the reviewer judge it again.",
					"El agente arregla lo que encontró la última revisión, y luego las comprobaciones y el revisor lo juzgan otra vez."),
				Do: DoGoOn, Say: "Do another round on what the reviewer asks for in its last review.\n\n" + feedback},
			publishOption(es, withFindings(es)),
			lookOption(es),
			cancelOption(es),
		},
		Recommended: 1,
	}
}

// stuckOptions are the choices of a task that stops with rounds left because another alone would not help: the user
// says what to do, first and recommended, or has the agent try again with say. Its pull request can be opened as it is
// when carries says what it would go with.
func stuckOptions(say, carries string, es bool) []Option {
	out := []Option{
		lookOption(es),
		{Label: pick(es, "Another round all the same", "Otra ronda de todos modos"),
			Effect: pick(es, "The agent gets the same problems again, with what you add, and kamar judges what it does.",
				"El agente recibe otra vez los mismos problemas, con lo que añadas, y kamar juzga lo que haga."),
			Do: DoGoOn, Say: "Do another round on this: fix it in another way than before, or say what shows that it is wrong.\n\n" + say},
	}
	if carries != "" {
		out = append(out, publishOption(es, carries))
	}
	return append(out, cancelOption(es))
}

// UnchangedStop is the decision of a task whose agent changed nothing in the round it had for what the reviewer found,
// with what the agent said of it and the feedback another round gives it, in Spanish when es says so.
func UnchangedStop(said, feedback string, es bool) *Decision {
	context := pick(es, "The reviewer's findings are in the last round it read.", "Lo que encontró el revisor está en la última ronda que leyó.")
	if said = strings.Join(strings.Fields(said), " "); said != "" {
		context = clipRunes(pick(es, "Its agent said: ", "Su agente dijo: ")+said, maxContext)
	}
	return &Decision{Question: pick(es, "The agent changed nothing for what the reviewer found.", "El agente no cambió nada de lo que encontró el revisor.") + goesOn(es),
		Context: context, Options: stuckOptions(feedback, withFindings(es), es), Recommended: 1}
}

// RepeatStop is the decision of a task whose reviewer finds again, in what, a problem its agent had a round to fix, with
// opening its pull request among the options when publish says it can have one, in Spanish when es says so.
func RepeatStop(what, feedback string, publish, es bool) *Decision {
	carries := ""
	if publish {
		carries = withFindings(es)
	}
	return &Decision{Question: pick(es, "The reviewer finds a problem again that the agent had a round to fix.",
		"El revisor vuelve a ver un problema que el agente ya tuvo una ronda para arreglar.") + goesOn(es),
		Context: clipRunes(pick(es, "Found again: ", "Lo vuelve a ver: ")+what, maxContext), Options: stuckOptions(feedback, carries, es), Recommended: 1}
}

// MapsUnchangedStop is the decision of a task whose agent's maps lack the same after a round for it, with opening its
// pull request among the options when publish says it can have one, in Spanish when es says so, as lacks is.
func MapsUnchangedStop(lacks []string, feedback string, publish, es bool) *Decision {
	carries := ""
	if publish {
		carries = pick(es, "without what its maps lack", "sin lo que les falta a sus mapas")
	}
	return &Decision{Question: pick(es, "The agent had a round for what its maps lack, and they still lack the same.",
		"El agente tuvo una ronda para completar sus mapas y les sigue faltando lo mismo.") + goesOn(es),
		Context: clipRunes(pick(es, "Missing", "Falta")+lackingIn(lacks, es)+".", maxContext), Options: stuckOptions(feedback, carries, es), Recommended: 1}
}

// GatesUnchangedStop is the decision of a task whose gates still fail after a round to fix them that changed nothing, in
// Spanish when es says so.
func GatesUnchangedStop(failed []string, feedback string, es bool) *Decision {
	return &Decision{Question: pick(es, "The gates still fail, and the agent changed nothing to fix them.",
		"Las comprobaciones siguen fallando y el agente no cambió nada para arreglarlas.") + goesOn(es),
		Context: clipRunes(pick(es, "Failing: ", "Fallan: ")+strings.Join(failed, ", ")+".", maxContext), Options: stuckOptions(feedback, "", es), Recommended: 1}
}

// GatesStop is the decision of a task whose gates still fail after rounds rounds, with the feedback another round
// gives the agent, in Spanish when es says so.
func GatesStop(rounds int, failed []string, feedback string, es bool) *Decision {
	which := strings.Join(failed, ", ")
	if which == "" {
		which = pick(es, "the gates", "las comprobaciones")
	}
	label := pick(es, "Another round to fix ", "Otra ronda para arreglar ") + which
	if utf8.RuneCountInString(label) > maxLabel {
		label = pick(es, "Another round to fix the gates", "Otra ronda para arreglar las comprobaciones")
	}
	// Their names give way before what follows them.
	unseen := pick(es, ". The agent has not seen their last output yet.", ". El agente todavía no ha visto su última salida.")
	return &Decision{
		Question: pick(es, "The gates still fail ", "Las comprobaciones siguen fallando ") + afterRounds(es, rounds) + "." + goesOn(es),
		Context:  clipRunes(pick(es, "Failing: ", "Fallan: ")+which, maxContext-utf8.RuneCountInString(unseen)) + unseen,
		Options: []Option{
			{Label: label, Effect: pick(es, "The agent gets the last output of what failed, fixes it, and kamar runs the gates again.",
				"El agente recibe la última salida de lo que falló, lo arregla, y kamar pasa las comprobaciones otra vez."),
				Do: DoGoOn, Say: "Do another round to fix what still fails.\n\n" + feedback},
			lookOption(es),
			cancelOption(es),
		},
		Recommended: 1,
	}
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// failedGates are the names of the gates that failed.
func failedGates(outcomes []gates.Outcome) []string {
	var out []string
	for _, o := range outcomes {
		if !o.OK {
			out = append(out, o.Gate.Name)
		}
	}
	return out
}
