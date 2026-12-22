package config

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const header = "# kamar's settings. Its apps change them in Settings; what you write here by hand counts too.\n"

// save keeps c in kamar.yaml. When the file is there it changes only the lines of what changed, on the YAML tree of
// the file, so that comments, order and format of the rest stay as they were; when it cannot, it writes the file anew,
// keeps the file as it was beside it, in kamar.yaml.bak, and says so in the log.
func save(path string, c Config) error {
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(old) > 0 {
		if data, ok := edited(c, old); ok {
			if bytes.Equal(data, old) {
				return nil
			}
			return WriteFile(path, data, 0o600)
		}
	}
	data, err := fresh(written(c, old))
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(old)) > 0 {
		if err := WriteFile(path+".bak", old, 0o600); err != nil {
			return err
		}
		log.Printf("%s could not be changed line by line, so kamar wrote it anew: its comments and its format are gone, and the file as it was is in %s", path, path+".bak")
	}
	return WriteFile(path, data, 0o600)
}

// written is c as it goes in the file: without the label it has by default, with sources in the home folder from
// ~/, and with the spelling the file already has for a source or the label, so that saving does not change them.
func written(c Config, old []byte) Config {
	c = c.clone()
	var raw Config
	_ = yaml.Unmarshal(old, &raw)
	if c.Linear.Label == DefaultLabel && raw.Linear.Label != DefaultLabel {
		c.Linear.Label = ""
	}
	if c.GitHub.Label == DefaultLabel && raw.GitHub.Label != DefaultLabel {
		c.GitHub.Label = ""
	}
	home, _ := os.UserHomeDir()
	for i, r := range c.Repos {
		if j := slices.IndexFunc(raw.Repos, func(o Repo) bool { return fullSource(o.Source, home) == r.Source }); j >= 0 {
			c.Repos[i].Source = raw.Repos[j].Source
			continue
		}
		if home == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(r.Source, home+string(filepath.Separator)); ok {
			c.Repos[i].Source = "~/" + filepath.ToSlash(rest)
		}
	}
	return c
}

func fullSource(source, home string) string {
	source = strings.TrimSpace(source)
	if rest, ok := strings.CutPrefix(source, "~/"); ok && home != "" {
		return filepath.Join(home, rest)
	}
	return source
}

// fresh is the whole file for c, as kamar writes it when there is none.
func fresh(c Config) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(header)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	data := buf.Bytes()
	if bytes.Equal(bytes.TrimSpace(data[len(header):]), []byte("{}")) {
		data = []byte(header)
	}
	return data, nil
}

// edited is the file old with the changes that make it say c, or false when they cannot be made line by line. It
// first leaves alone a key the file sets to nothing, such as off: false, which c leaves out because it says the
// same; it checks that the file it makes reads as c, and gives that up when it does not.
func edited(c Config, old []byte) ([]byte, bool) {
	var doc yaml.Node
	if err := yaml.Unmarshal(old, &doc); err != nil {
		return nil, false
	}
	var want yaml.Node
	if err := want.Encode(written(c, old)); err != nil {
		return nil, false
	}
	for _, keepEmpty := range []bool{true, false} {
		data, ok := patch(old, &doc, &want, keepEmpty)
		if ok && reads(data, c) {
			return data, true
		}
	}
	return nil, false
}

// reads says whether data is a kamar.yaml that says c.
func reads(data []byte, c Config) bool {
	got := Config{Linear: Linear{Label: DefaultLabel}, GitHub: OnGitHub{Linear: Linear{Label: DefaultLabel}}}
	if err := yaml.Unmarshal(data, &got); err != nil {
		return false
	}
	if err := got.normalize(); err != nil {
		return false
	}
	a, err1 := yaml.Marshal(got)
	b, err2 := yaml.Marshal(c)
	return err1 == nil && err2 == nil && bytes.Equal(a, b)
}

func patch(old []byte, doc, want *yaml.Node, keepEmpty bool) ([]byte, bool) {
	text := string(old)
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	p := &patcher{lines: strings.Split(strings.TrimSuffix(text, "\n"), "\n"), keepEmpty: keepEmpty}
	switch {
	case doc.Kind == 0 || len(doc.Content) == 0:
		// A file with only comments: what c says goes after them.
		if len(want.Content) > 0 {
			p.add(edit{start: len(p.lines), end: len(p.lines), lines: block(want, "", "")})
		}
	case doc.Content[0].Kind == yaml.MappingNode && doc.Content[0].Style&yaml.FlowStyle == 0:
		if !p.mapping(doc.Content[0], want, len(p.lines), 0) {
			return nil, false
		}
	default:
		return nil, false
	}
	return p.apply(), true
}

// An edit changes the lines from start to end, not counting end, for lines; or, when inline, the characters from
// from to to of line start.
type edit struct {
	start, end int
	lines      []string
	inline     bool
	from, to   int
	text       string
	depth      int
}

type patcher struct {
	lines     []string
	edits     []edit
	keepEmpty bool
}

func (p *patcher) add(e edit) { p.edits = append(p.edits, e) }

// apply makes the edits from the end of the file to its start, so that each finds its lines where they were.
func (p *patcher) apply() []byte {
	p.edits = merged(p.edits)
	slices.SortStableFunc(p.edits, func(a, b edit) int {
		switch {
		case a.start != b.start:
			return b.start - a.start
		case a.end != b.end:
			return b.end - a.end
		default:
			return a.depth - b.depth
		}
	})
	lines := slices.Clone(p.lines)
	for _, e := range p.edits {
		if e.inline {
			r := []rune(lines[e.start])
			lines[e.start] = string(r[:e.from]) + e.text + string(r[e.to:])
			continue
		}
		lines = slices.Concat(lines[:e.start], e.lines, lines[e.end:])
	}
	if len(lines) == 0 {
		return nil
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

// merged joins the edits that take out lines and overlap, so that none takes out lines another has moved.
func merged(edits []edit) []edit {
	var drops, rest []edit
	for _, e := range edits {
		if !e.inline && e.lines == nil && e.end > e.start {
			drops = append(drops, e)
		} else {
			rest = append(rest, e)
		}
	}
	slices.SortFunc(drops, func(a, b edit) int { return a.start - b.start })
	var out []edit
	for _, d := range drops {
		if n := len(out); n > 0 && d.start < out[n-1].end {
			out[n-1].end = max(out[n-1].end, d.end)
			continue
		}
		out = append(out, d)
	}
	return append(out, rest...)
}

// end is the line after the last of a node that ends before limit, leaving out the blank lines and comments that
// come before what follows it.
func (p *patcher) end(start, limit int) int {
	for limit > start+1 {
		s := strings.TrimSpace(p.lines[limit-1])
		if s != "" && !strings.HasPrefix(s, "#") {
			break
		}
		limit--
	}
	return limit
}

// above is the first line of the comment written just over line start, or start when there is none.
func (p *patcher) above(start, floor int) int {
	for start > floor && strings.HasPrefix(strings.TrimSpace(p.lines[start-1]), "#") {
		start--
	}
	return start
}

func same(a, b *yaml.Node) bool {
	var x, y any
	if a.Decode(&x) != nil || b.Decode(&y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// empty says whether n says nothing: no value, a zero, an empty text or list, or a mapping of those.
func empty(n *yaml.Node) bool {
	var v any
	if n.Decode(&v) != nil {
		return false
	}
	return nothing(v)
}

func nothing(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case map[string]any:
		for _, x := range v {
			if !nothing(x) {
				return false
			}
		}
		return true
	case []any:
		return len(v) == 0
	}
	return reflect.ValueOf(v).IsZero()
}

// prefix is what goes before the key of a pair that starts at line on its first line: its indentation, or the
// indentation and the dash of the item of a list it starts.
func (p *patcher) prefix(line, column int) string {
	r := []rune(p.lines[line])
	if column > len(r) {
		return ""
	}
	return string(r[:column])
}

// mapping makes the block mapping old, whose lines end before limit, say want. A key it did not have goes after the
// one before it in want.
func (p *patcher) mapping(old, want *yaml.Node, limit, depth int) bool {
	if want.Kind != yaml.MappingNode {
		return false
	}
	wants := map[string]*yaml.Node{}
	for i := 0; i+1 < len(want.Content); i += 2 {
		wants[want.Content[i].Value] = want.Content[i+1]
	}
	pairs := len(old.Content) / 2
	if pairs == 0 {
		return false
	}
	kept := map[string]int{}
	for i := range pairs {
		key, value := old.Content[2*i], old.Content[2*i+1]
		start := key.Line - 1
		next := limit
		if i+1 < pairs {
			next = old.Content[2*i+2].Line - 1
		}
		end := p.end(start, next)
		lead := p.prefix(start, key.Column-1)
		w, ok := wants[key.Value]
		if !ok {
			if p.keepEmpty && empty(value) {
				continue
			}
			if strings.TrimSpace(lead) != "" {
				return false
			}
			// The comment over the first key may be the file's or its parent's, so it stays.
			from := start
			if i > 0 {
				from = p.above(start, 0)
			}
			p.drop(from, end, i == 0, depth)
			continue
		}
		kept[key.Value] = end
		if same(value, w) {
			continue
		}
		if p.value(key, value, w, start, next, depth+1) {
			continue
		}
		indent := strings.Repeat(" ", key.Column-1)
		p.add(edit{start: start, end: end, lines: block(pair(key, w), lead, indent), depth: depth})
	}
	indent := strings.Repeat(" ", old.Content[0].Column-1)
	listed := strings.TrimSpace(p.prefix(old.Content[0].Line-1, old.Content[0].Column-1)) != ""
	at := old.Content[0].Line - 1
	var added []string
	flush := func() {
		if len(added) > 0 {
			p.add(edit{start: at, end: at, lines: added, depth: depth})
			added = nil
		}
	}
	for i := 0; i+1 < len(want.Content); i += 2 {
		key := want.Content[i]
		if end, ok := kept[key.Value]; ok {
			flush()
			at = end
			continue
		}
		if listed && at == old.Content[0].Line-1 {
			// Nothing goes before the first key of an item of a list, which has the dash.
			return false
		}
		added = append(added, block(pair(key, want.Content[i+1]), indent, indent)...)
	}
	flush()
	return true
}

// drop takes out the lines from start to end, and the blank lines that would be left over: those before them when
// blank lines follow too, or those after them when they come first in what holds them.
func (p *patcher) drop(start, end int, first bool, depth int) {
	blank := func(i int) bool { return strings.TrimSpace(p.lines[i]) == "" }
	switch {
	case start > 0 && blank(start-1) && (end == len(p.lines) || blank(end)):
		for start > 0 && blank(start-1) {
			start--
		}
	case first:
		for end < len(p.lines) && blank(end) {
			end++
		}
	}
	p.add(edit{start: start, end: end, depth: depth})
}

// value makes the value old of the pair with key, which starts at line start, say want without writing the pair
// anew, or says it cannot.
func (p *patcher) value(key, old, want *yaml.Node, start, limit, depth int) bool {
	switch {
	case old.Kind == yaml.ScalarNode && want.Kind == yaml.ScalarNode:
		return p.scalar(old, want, depth)
	case old.Style&yaml.FlowStyle != 0 && (old.Kind == yaml.SequenceNode || old.Kind == yaml.MappingNode):
		return p.flow(old, want, depth)
	case old.Kind == yaml.MappingNode && old.Line-1 > start:
		return p.mapping(old, want, limit, depth)
	case old.Kind == yaml.SequenceNode && old.Line-1 > start:
		return p.sequence(old, want, limit, depth)
	}
	return false
}

// scalar writes want where the one-line scalar old is, keeping its quotes and what follows it on the line.
func (p *patcher) scalar(old, want *yaml.Node, depth int) bool {
	if old.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || old.Tag == "!!null" && old.Value == "" || old.Alias != nil || old.Anchor != "" {
		return false
	}
	line, from := old.Line-1, old.Column-1
	r := []rune(p.lines[line])
	to, ok := scalarEnd(r, from, old.Style)
	if !ok {
		return false
	}
	n := *want
	if old.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 && n.Tag == "!!str" {
		n.Style = old.Style & (yaml.SingleQuotedStyle | yaml.DoubleQuotedStyle)
	}
	text, ok := oneLine(&n)
	if !ok {
		return false
	}
	p.add(edit{start: line, end: line + 1, inline: true, from: from, to: to, text: text, depth: depth})
	return true
}

// flow writes want in flow style where the one-line flow collection old is.
func (p *patcher) flow(old, want *yaml.Node, depth int) bool {
	if want.Kind != old.Kind {
		return false
	}
	line, from := old.Line-1, old.Column-1
	r := []rune(p.lines[line])
	to, ok := flowEnd(r, from)
	if !ok {
		return false
	}
	n := *want
	n.Style |= yaml.FlowStyle
	if quotes := quoting(old); quotes != 0 {
		n.Content = slices.Clone(n.Content)
		for i, item := range n.Content {
			if item.Kind == yaml.ScalarNode && item.Tag == "!!str" {
				q := *item
				q.Style = quotes
				n.Content[i] = &q
			}
		}
	}
	text, ok := oneLine(&n)
	if !ok {
		return false
	}
	p.add(edit{start: line, end: line + 1, inline: true, from: from, to: to, text: text, depth: depth})
	return true
}

// quoting is the quotes all the texts of the list old are written in, if they share them.
func quoting(old *yaml.Node) yaml.Style {
	var quotes yaml.Style
	for _, item := range old.Content {
		q := item.Style & (yaml.SingleQuotedStyle | yaml.DoubleQuotedStyle)
		if item.Kind != yaml.ScalarNode || q == 0 || quotes != 0 && q != quotes {
			return 0
		}
		quotes = q
	}
	return quotes
}

// sequence makes the block list old, whose lines end before limit, say want: it keeps the items that stay, matched
// by their source, their name or their value, takes out those that go and writes those that come where they go.
func (p *patcher) sequence(old, want *yaml.Node, limit, depth int) bool {
	if want.Kind != yaml.SequenceNode || len(old.Content) == 0 {
		return false
	}
	items := old.Content
	starts := make([]int, len(items))
	ends := make([]int, len(items))
	for i, item := range items {
		starts[i] = item.Line - 1
		next := limit
		if i+1 < len(items) {
			next = items[i+1].Line - 1
		}
		ends[i] = p.end(starts[i], next)
	}
	dash := p.prefix(starts[0], strings.IndexFunc(p.lines[starts[0]], func(r rune) bool { return r != ' ' }))
	if !strings.HasPrefix(strings.TrimLeft(p.lines[starts[0]], " "), "-") {
		return false
	}
	used := make([]bool, len(items))
	match := make([]int, len(want.Content))
	for i, w := range want.Content {
		match[i] = -1
		id := identity(w)
		for j, o := range items {
			if !used[j] && (id != "" && identity(o) == id || id == "" && same(o, w)) {
				match[i], used[j] = j, true
				break
			}
		}
	}
	prev := -1
	for _, j := range match {
		if j < 0 {
			continue
		}
		if j < prev {
			return false
		}
		prev = j
	}
	for j := range items {
		if !used[j] {
			p.drop(p.above(starts[j], 0), ends[j], j == 0, depth)
		}
	}
	at := p.above(starts[0], 0)
	var added []string
	flush := func() {
		if len(added) > 0 {
			p.add(edit{start: at, end: at, lines: added, depth: depth})
			added = nil
		}
	}
	for i, w := range want.Content {
		j := match[i]
		if j < 0 {
			added = append(added, block(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{w}}, dash, dash)...)
			continue
		}
		flush()
		at = ends[j]
		o := items[j]
		if same(o, w) {
			continue
		}
		next := limit
		if j+1 < len(items) {
			next = starts[j+1]
		}
		if o.Kind == yaml.MappingNode && o.Style&yaml.FlowStyle == 0 && p.mapping(o, w, next, depth+1) {
			continue
		}
		if o.Kind == yaml.ScalarNode && w.Kind == yaml.ScalarNode && p.scalar(o, w, depth+1) {
			continue
		}
		p.add(edit{start: starts[j], end: ends[j], lines: block(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{w}}, dash, dash), depth: depth})
	}
	flush()
	return true
}

// identity is what tells an item of a list from the others: its source, its name, or its value.
func identity(n *yaml.Node) string {
	switch n.Kind {
	case yaml.ScalarNode:
		return n.Value
	case yaml.MappingNode:
		for _, k := range []string{"source", "name"} {
			for i := 0; i+1 < len(n.Content); i += 2 {
				if n.Content[i].Value == k {
					return k + "=" + n.Content[i+1].Value
				}
			}
		}
	}
	return ""
}

func pair(key, value *yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: key.Value}, value}}
}

// block is n written in block style, its first line after first and the others after indent.
func block(n *yaml.Node, first, indent string) []string {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if enc.Encode(n) != nil || enc.Close() != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	for i, l := range lines {
		switch {
		case i == 0:
			lines[i] = first + l
		case l != "":
			lines[i] = indent + l
		}
	}
	return lines
}

func oneLine(n *yaml.Node) (string, bool) {
	data, err := yaml.Marshal(n)
	if err != nil {
		return "", false
	}
	s := strings.TrimSuffix(string(data), "\n")
	return s, !strings.Contains(s, "\n")
}

// scalarEnd is where the scalar that starts at from in line r ends.
func scalarEnd(r []rune, from int, style yaml.Style) (int, bool) {
	if from >= len(r) {
		return 0, false
	}
	switch {
	case style&yaml.DoubleQuotedStyle != 0:
		for i := from + 1; i < len(r); i++ {
			switch r[i] {
			case '\\':
				i++
			case '"':
				return i + 1, true
			}
		}
		return 0, false
	case style&yaml.SingleQuotedStyle != 0:
		for i := from + 1; i < len(r); i++ {
			if r[i] == '\'' {
				if i+1 < len(r) && r[i+1] == '\'' {
					i++
					continue
				}
				return i + 1, true
			}
		}
		return 0, false
	}
	to := len(r)
	for i := from; i < len(r); i++ {
		if r[i] == '#' && i > from && (r[i-1] == ' ' || r[i-1] == '\t') {
			to = i
			break
		}
	}
	for to > from && (r[to-1] == ' ' || r[to-1] == '\t') {
		to--
	}
	return to, to > from
}

// flowEnd is where the flow collection that starts at from in line r ends.
func flowEnd(r []rune, from int) (int, bool) {
	level := 0
	var quote rune
	for i := from; i < len(r); i++ {
		c := r[i]
		switch {
		case quote == '"' && c == '\\':
			i++
		case quote != 0:
			if c == quote {
				if quote == '\'' && i+1 < len(r) && r[i+1] == '\'' {
					i++
					continue
				}
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '[' || c == '{':
			level++
		case c == ']' || c == '}':
			level--
			if level == 0 {
				return i + 1, true
			}
		}
	}
	return 0, false
}
