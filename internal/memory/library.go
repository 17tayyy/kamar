package memory

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/memory/note"
)

// Entry is a note as wong's library shows it: what it says of itself, and the notes it links to and that link to it.
type Entry struct {
	Path         string     `json:"path"`
	Shelf        string     `json:"shelf"`
	Name         string     `json:"name"`
	Description  string     `json:"description"`
	Kind         string     `json:"kind,omitempty"`
	Tags         []string   `json:"tags,omitempty"`
	Verified     time.Time  `json:"verified,omitzero"`
	Written      time.Time  `json:"written"`
	Archived     bool       `json:"archived,omitempty"`
	Pending      string     `json:"pending,omitempty"`
	Local        bool       `json:"local,omitempty"`
	Error        string     `json:"error,omitempty"`
	Links        []string   `json:"links,omitempty"`
	Mentions     []string   `json:"mentions,omitempty"`
	SupersededBy []string   `json:"superseded_by,omitempty"`
	Supersedes   []string   `json:"supersedes,omitempty"`
	Sha          string     `json:"-"`
	Note         *note.Note `json:"-"`
}

// Library is every note of the snapshot, live and archived, by shelf and name, with the links between them.
func (sn *Snapshot) Library() []Entry {
	var out []Entry
	at := map[string]int{}
	for p, f := range sn.Files {
		if !IsNote(p) {
			continue
		}
		shelf, archived := ShelfOf(p)
		e := Entry{Path: p, Shelf: shelf, Archived: archived, Name: strings.TrimSuffix(path.Base(p), ".md"), Written: f.Updated, Sha: f.Sha}
		n, err := note.Parse(f.Content)
		if err != nil {
			e.Error = err.Error()
			n = &note.Note{Name: e.Name, Body: string(f.Content)}
		} else {
			e.Name, e.Description, e.Kind, e.Tags, e.Verified, e.Pending = n.Name, n.Description, string(n.Kind), n.Tags, n.Verified, n.Pending
			e.Local = n.Visibility == note.Local
			e.Written, _ = n.LastWrite(f.Updated)
		}
		e.Note = n
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(shelfOrder(a.Shelf), shelfOrder(b.Shelf)), strings.Compare(a.Shelf, b.Shelf),
			strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	for i, e := range out {
		at[e.Path] = i
	}
	for i := range out {
		e := &out[i]
		var names []string
		for _, m := range note.WikiLinkRE.FindAllStringSubmatch(note.WithoutCode(e.Note.Description+"\n"+e.Note.Body), -1) {
			names = append(names, m[1])
		}
		for _, name := range slices.Concat(names, e.Note.Supersedes) {
			target, ok := sn.Resolve(name)
			if !ok || target == e.Path || slices.Contains(e.Links, target) {
				continue
			}
			e.Links = append(e.Links, target)
			if j, ok := at[target]; ok {
				out[j].Mentions = append(out[j].Mentions, e.Path)
			}
		}
		for _, name := range e.Note.Supersedes {
			if target, ok := sn.Resolve(name); ok && target != e.Path {
				e.Supersedes = append(e.Supersedes, target)
				if j, ok := at[target]; ok && !e.Archived {
					out[j].SupersededBy = append(out[j].SupersededBy, e.Path)
				}
			}
		}
	}
	for i := range out {
		slices.Sort(out[i].Links)
		slices.Sort(out[i].Mentions)
	}
	return out
}

func shelfOrder(shelf string) int {
	if shelf == "me" {
		return 0
	}
	return 1
}

// DiffLine is a line of a diff between two versions of a file: same, added or removed.
type DiffLine struct {
	Op   string `json:"op"`
	Text string `json:"text"`
}

// Diff compares two texts line by line with a longest common subsequence.
func Diff(before, after string) []DiffLine {
	a, b := splitLines(before), splitLines(after)
	if len(a)*len(b) > 4_000_000 {
		out := make([]DiffLine, 0, len(a)+len(b))
		for _, l := range a {
			out = append(out, DiffLine{"removed", l})
		}
		for _, l := range b {
			out = append(out, DiffLine{"added", l})
		}
		return out
	}
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []DiffLine
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			out = append(out, DiffLine{"same", a[i]})
			i, j = i+1, j+1
		case lcs[i+1][j] >= lcs[i][j+1]:
			out = append(out, DiffLine{"removed", a[i]})
			i++
		default:
			out = append(out, DiffLine{"added", b[j]})
			j++
		}
	}
	for ; i < len(a); i++ {
		out = append(out, DiffLine{"removed", a[i]})
	}
	for ; j < len(b); j++ {
		out = append(out, DiffLine{"added", b[j]})
	}
	return out
}

// DiffStat counts the lines a diff adds and removes.
func DiffStat(lines []DiffLine) (plus, minus int) {
	for _, l := range lines {
		switch l.Op {
		case "added":
			plus++
		case "removed":
			minus++
		}
	}
	return plus, minus
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// Block is a piece of a note's body the app edits on its own: lines From up to To, and the markdown they hold.
type Block struct {
	From int    `json:"from"`
	To   int    `json:"to"`
	Text string `json:"text"`
}

// Blocks cuts a body at blank lines, keeping fenced code, lists and indented code whole.
func Blocks(body string) []Block {
	lines := strings.Split(body, "\n")
	var blocks []Block
	start, fence := -1, ""
	flush := func(end int) {
		for end > start && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		if start >= 0 && end > start {
			blocks = append(blocks, Block{From: start, To: end, Text: strings.Join(lines[start:end], "\n")})
		}
		start = -1
	}
	for i, line := range lines {
		switch {
		case fence != "":
			if m := fenceRE.FindString(line); m != "" && strings.HasPrefix(strings.TrimLeft(m, " "), fence) && strings.TrimSpace(line[len(m):]) == "" {
				fence = ""
			}
		case strings.TrimSpace(line) == "":
			if start >= 0 && !continues(lines, start, i) {
				flush(i)
			}
		default:
			if start < 0 {
				start = i
			}
			if m := fenceRE.FindStringSubmatch(line); m != nil {
				fence = m[1]
			}
		}
	}
	if start >= 0 {
		flush(len(lines))
	}
	return blocks
}

// continues says whether a list or indented code that starts at line start goes on past the blank line at i.
func continues(lines []string, start, i int) bool {
	j := i
	for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
		j++
	}
	if j == len(lines) {
		return false
	}
	next := lines[j]
	indented := strings.HasPrefix(next, "  ") || strings.HasPrefix(next, "\t")
	switch {
	case listItemRE.MatchString(lines[start]):
		return listItemRE.MatchString(next) || indented
	case strings.HasPrefix(lines[start], "    ") || strings.HasPrefix(lines[start], "\t"):
		return strings.HasPrefix(next, "    ") || strings.HasPrefix(next, "\t")
	}
	return false
}
