package memory

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/shelfindex"

	"github.com/17tayyy/kamar/internal/store"
)

// KindOf is a note's kind, from its frontmatter or else from the type Claude Code gave it.
func KindOf(n *note.Note) note.Kind {
	if n.Kind != "" {
		return n.Kind
	}
	return note.KindOf(n.ClaudeType())
}

// TitleOf is what a note is called to the user: its description, or its name without one.
func TitleOf(n *note.Note) string {
	if d := strings.Join(strings.Fields(n.Description), " "); d != "" {
		return d
	}
	return n.Name
}

// What a version did to its note.
const (
	DidCreate    = "created"
	DidEdit      = "edited"
	DidRetouch   = "retouched" // its tags, its description or any other data, but not its text
	DidRelink    = "relinked"  // its links follow another note that was renamed
	DidVerify    = "verified"
	DidRename    = "renamed"
	DidMove      = "moved"
	DidArchive   = "archived"
	DidUnarchive = "unarchived"
	DidRestore   = "restored"
	DidUndo      = "undone"
	DidDelete    = "deleted"
)

const (
	// syncedAtOnce is how many new notes of a computer within syncedWithin are its first upload, when there are more.
	syncedAtOnce = 20
	syncedWithin = time.Minute
	// digestBatch is how many versions are read at a time to keep what they say.
	digestBatch = 500
)

// Life is a note of the brain through its versions, wherever they had it.
type Life struct {
	// Path is where the note is, or was last, and Title what it is called.
	Path, Title string
	Gone        bool
	Born        store.NoteVersion
	// Text is the version that last changed what the note says.
	Text store.NoteVersion
	// Undated says the note came with all those of a computer as it was connected, and its text is still the same: that
	// day says nothing of it.
	Undated  bool
	Versions []LifeVersion

	sha, text, bare string
	merged, arrived bool
}

// LifeVersion is a version of a note with what it did to it, and the path it took it from when it moved it.
type LifeVersion struct {
	store.NoteVersion
	Did  string
	From string
}

// Paths are those the note has had.
func (l *Life) Paths() []string {
	out := []string{l.Path}
	for _, v := range l.Versions {
		for _, p := range []string{v.Path, v.From} {
			if p != "" && !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// Lives are all the notes the brain has had. They do not change once made.
type Lives struct {
	All  []*Life
	live map[string]*Life
	held map[string][]holding
	// removed and pushed are the notes a computer removed and those it brought, by it and their content.
	removed, pushed map[string][]*Life
}

type holding struct {
	life *Life
	from time.Time
}

// Now is the note at a path.
func (l *Lives) Now(p string) *Life { return l.live[p] }

// At is the note a path meant at a moment: the one it had, or the last it had had until then.
func (l *Lives) At(p string, at time.Time) *Life {
	hs := l.held[p]
	for _, h := range slices.Backward(hs) {
		if !h.from.After(at) {
			return h.life
		}
	}
	if len(hs) > 0 {
		return hs[0].life
	}
	return nil
}

// Known is the note a path meant to who knew the brain up to the change seq: the last that had it by then, or else the
// first that had it.
func (l *Lives) Known(p string, seq int64) *Life {
	var known, first *Life
	var last, least int64
	for _, life := range l.All {
		for _, v := range life.Versions {
			switch {
			case v.Path != p:
			case v.Seq <= seq && v.Seq > last:
				known, last = life, v.Seq
			case v.Seq > seq && (first == nil || v.Seq < least):
				first, least = life, v.Seq
			}
		}
	}
	if known != nil {
		return known
	}
	return first
}

// Arrived says whether a note came with all those of a computer as it was connected, whatever changed in it since.
func (life *Life) Arrived() bool { return life.arrived }

// Last is the last note a reference reached, by a path it had, by its name or by that of its file; nil for none.
func (l *Lives) Last(ref string) *Life {
	ref = strings.TrimSpace(ref)
	for _, p := range []string{ref, ref + ".md"} {
		if hs := l.held[p]; len(hs) > 0 {
			return hs[len(hs)-1].life
		}
	}
	if ref == "" {
		return nil
	}
	var last *Life
	var seq int64
	for _, life := range l.All {
		for _, v := range life.Versions {
			if v.Seq > seq && (v.Name == ref || strings.TrimSuffix(path.Base(v.Path), ".md") == ref) {
				last, seq = life, v.Seq
			}
		}
	}
	return last
}

// NoteVersions are the versions of notes made after one, without their texts, once those the history has since it was
// last asked are kept.
func (b Brain) NoteVersions(after int64) ([]store.NoteVersion, error) {
	last, err := b.Store.LastNoteVersion()
	if err != nil {
		return nil, err
	}
	for last = max(last, after); ; {
		vs, err := b.Store.ShelfVersions(last, digestBatch)
		if err != nil {
			return nil, err
		}
		var kept []store.NoteVersion
		for _, v := range vs {
			if last = v.Seq; IsNote(v.Path) {
				kept = append(kept, digest(v))
			}
		}
		if len(kept) > 0 {
			if err := b.Store.AddNoteVersions(kept); err != nil {
				return nil, err
			}
		}
		if len(vs) < digestBatch {
			break
		}
	}
	return b.Store.NoteVersions(after)
}

// digest is what a version says without its text. Whoever changes it empties note_versions in a migration.
func digest(v store.BrainChange) store.NoteVersion {
	d := store.NoteVersion{Seq: v.Seq, Path: v.Path, Sha: v.Sha, At: v.At, Machine: v.Machine, Op: v.Op}
	if v.Sha == "" {
		return d
	}
	body := string(v.Content)
	d.Title = strings.TrimSuffix(path.Base(v.Path), ".md")
	if n, err := note.Parse(v.Content); err == nil {
		d.Name, d.Title, body = n.Name, TitleOf(n), n.Body
	}
	mark := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:12])
	}
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	d.Text = mark(body)
	d.Bare = mark(unnamed([]byte(body)))
	return d
}

// Wrote says whether a version of a note is this content, whatever the notes its links name.
func Wrote(v store.NoteVersion, content []byte) bool {
	d := digest(store.BrainChange{Path: v.Path, Sha: store.Sha(content), Content: content})
	return d.Bare == v.Bare && d.Title == v.Title
}

// ofKamar says whether an operation is one of kamar's, which writes all its files at once under a name of its own.
func ofKamar(op string) bool { return strings.Contains(op, ":") }

// LivesOf follows every note through versions, all that were made, in order. An operation of kamar's says where the
// note it moves goes. A computer that renames one only says that a file went and another came: they are the same note
// when they say the same.
func LivesOf(vs []store.NoteVersion) *Lives {
	l := &Lives{live: map[string]*Life{}, held: map[string][]holding{}, removed: map[string][]*Life{}, pushed: map[string][]*Life{}}
	for i := 0; i < len(vs); {
		j := i + 1
		for ofKamar(vs[i].Op) && j < len(vs) && vs[j].Op == vs[i].Op {
			j++
		}
		l.apply(vs[i:j])
		i = j
	}
	l.All = slices.DeleteFunc(l.All, func(life *Life) bool { return life.merged })
	l.undate()
	return l
}

func (l *Lives) apply(vs []store.NoteVersion) {
	kind, _, grouped := strings.Cut(vs[0].Op, ":")
	var gone, made, changed []store.NoteVersion
	for _, v := range vs {
		switch cur := l.live[v.Path]; {
		case cur != nil && v.Sha == "":
			gone = append(gone, v)
		case cur != nil:
			changed = append(changed, v)
		case v.Sha != "":
			made = append(made, v)
		}
	}
	moved := false
	if grouped {
		for _, same := range []func(from *Life, to store.NoteVersion) bool{
			func(from *Life, to store.NoteVersion) bool { return from.sha == to.Sha },
			func(from *Life, to store.NoteVersion) bool { return path.Base(from.Path) == path.Base(to.Path) },
			func(*Life, store.NoteVersion) bool { return len(gone) == 1 && len(made) == 1 },
		} {
			made = slices.DeleteFunc(made, func(to store.NoteVersion) bool {
				i := slices.IndexFunc(gone, func(v store.NoteVersion) bool { return same(l.live[v.Path], to) })
				if i < 0 {
					return false
				}
				l.move(l.live[gone[i].Path], to, kind)
				gone, moved = slices.Delete(gone, i, i+1), true
				return true
			})
		}
	}
	for _, v := range changed {
		l.change(l.live[v.Path], v, kind, moved)
	}
	for _, v := range made {
		l.make(v, kind, grouped)
	}
	for _, v := range gone {
		l.remove(v, kind, grouped)
	}
}

// did is what a version did, when its operation says it whatever else changed.
func did(kind, otherwise string) string {
	switch kind {
	case "undo":
		return DidUndo
	case "restore":
		return DidRestore
	case "verify":
		return DidVerify
	}
	return otherwise
}

// says has the life say what v does. Its text only changes by its links when v relinks it to a note that moved.
func (life *Life) says(v store.NoteVersion, relinks bool) (changed bool) {
	changed = v.Text != life.text
	if relinks {
		changed = v.Bare != life.bare
	}
	if changed {
		life.Text = v
	}
	life.Title, life.sha, life.text, life.bare = v.Title, v.Sha, v.Text, v.Bare
	return changed
}

func (l *Lives) change(life *Life, v store.NoteVersion, kind string, relinks bool) {
	what := DidRetouch
	if relinks && v.Text != life.text {
		what = DidRelink
	}
	if life.says(v, relinks) {
		what = DidEdit
	}
	// One that only follows another to its name was not undone nor restored itself.
	if what != DidRelink {
		what = did(kind, what)
	}
	life.Versions = append(life.Versions, LifeVersion{NoteVersion: v, Did: what})
}

// move takes a note to the path of v.
func (l *Lives) move(life *Life, v store.NoteVersion, kind string) {
	from := life.Path
	fromShelf, wasArchived := ShelfOf(from)
	toShelf, archived := ShelfOf(v.Path)
	what := DidRename
	switch {
	case archived && !wasArchived:
		what = DidArchive
	case wasArchived && !archived:
		what = DidUnarchive
	case fromShelf != toShelf:
		what = DidMove
	}
	life.says(v, true)
	life.Versions = append(life.Versions, LifeVersion{NoteVersion: v, Did: did(kind, what), From: from})
	if l.live[from] == life {
		delete(l.live, from)
	}
	life.Path, life.Gone = v.Path, false
	l.live[v.Path] = life
	l.held[v.Path] = append(l.held[v.Path], holding{life, v.At})
}

func (l *Lives) make(v store.NoteVersion, kind string, grouped bool) {
	if hs := l.held[v.Path]; len(hs) > 0 {
		if last := hs[len(hs)-1].life; last.Gone && last.Path == v.Path && (last.text == v.Text || kind == "undo" || kind == "restore") {
			last.says(v, false)
			last.Gone, l.live[v.Path] = false, last
			last.Versions = append(last.Versions, LifeVersion{NoteVersion: v, Did: did(kind, DidRestore)})
			return
		}
	}
	key := v.Machine + "\x00" + v.Sha
	if !grouped {
		if was := lastOf(l.removed[key], func(o *Life) bool { return o.Gone && o.sha == v.Sha }); was != nil {
			// What removed it was half of the move.
			was.Versions = was.Versions[:len(was.Versions)-1]
			l.move(was, v, kind)
			return
		}
	}
	life := &Life{Path: v.Path, Born: v, Text: v}
	life.says(v, false)
	life.Text = v
	life.Versions = []LifeVersion{{NoteVersion: v, Did: DidCreate}}
	l.All = append(l.All, life)
	l.live[v.Path] = life
	l.held[v.Path] = append(l.held[v.Path], holding{life, v.At})
	if !grouped {
		l.pushed[key] = append(l.pushed[key], life)
	}
}

func (l *Lives) remove(v store.NoteVersion, kind string, grouped bool) {
	life := l.live[v.Path]
	delete(l.live, v.Path)
	key := v.Machine + "\x00" + life.sha
	if !grouped {
		twin := lastOf(l.pushed[key], func(o *Life) bool {
			return o != life && !o.Gone && !o.merged && len(o.Versions) == 1 && o.Born.Seq > life.Born.Seq
		})
		if twin != nil {
			// The new file came before the old one went: it was this note from then on.
			twin.merged = true
			hs := l.held[twin.Path]
			l.held[twin.Path] = hs[:len(hs)-1]
			l.move(life, twin.Born, kind)
			return
		}
		l.removed[key] = append(l.removed[key], life)
	}
	life.Gone = true
	life.Versions = append(life.Versions, LifeVersion{NoteVersion: v, Did: did(kind, DidDelete)})
}

func lastOf(lives []*Life, ok func(*Life) bool) *Life {
	for _, life := range slices.Backward(lives) {
		if ok(life) {
			return life
		}
	}
	return nil
}

// undate finds the notes that came with all those of a computer as it was connected.
func (l *Lives) undate() {
	by := map[string][]*Life{}
	for _, life := range l.All {
		if !ofKamar(life.Born.Op) {
			by[life.Born.Machine] = append(by[life.Born.Machine], life)
		}
	}
	for _, lives := range by {
		slices.SortStableFunc(lives, func(a, b *Life) int { return a.Born.At.Compare(b.Born.At) })
		first := 0
		for i, life := range lives {
			for life.Born.At.Sub(lives[first].Born.At) >= syncedWithin {
				first++
			}
			if i-first+1 <= syncedAtOnce {
				continue
			}
			for _, o := range lives[first : i+1] {
				o.arrived, o.Undated = true, o.Text.Seq == o.Born.Seq
			}
		}
	}
}

var topicRE = regexp.MustCompile(`(?m)^- \*\*(.+?)\*\* \((\d+) notes?\)`)

// Topics are the subjects of the map an index of a shelf has, with how many notes say each; none without a map.
func Topics(index string) []shelfindex.Topic {
	var out []shelfindex.Topic
	for _, m := range topicRE.FindAllStringSubmatch(shelfindex.Map(index), -1) {
		n := 0
		for _, d := range m[2] {
			n = n*10 + int(d-'0')
		}
		out = append(out, shelfindex.Topic{Name: m[1], Notes: n})
	}
	return out
}

var (
	linkRE   = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	leadRE   = regexp.MustCompile(`^\s*(?:>\s*)*(?:[-*+]\s+|\d{1,9}[.)]\s+)?(?:\[[ xX]\]\s+)?`)
	emphRE   = regexp.MustCompile("\\*\\*|__|`")
	italicRE = regexp.MustCompile(`(^|[\s(«"])[*_]([^*_\s](?:[^*_]*[^*_\s])?)[*_]`)
	endRE    = regexp.MustCompile(`[.!?…]+["'»”)]*(?:\s+["'«“(¿¡]*[\p{Lu}\p{N}]|\s*$)`)
	stopRE   = regexp.MustCompile(`^[.!?…]+["'»”)]*`)
)

// FirstSentence is the first sentence of what a note says, in plain text and up to most characters: past its headings
// and code, what every decision of a pull request begins with, and a sentence that only repeats its title. What such a
// decision turned down keeps its label, or it would read as what was decided.
func FirstSentence(n *note.Note, most int) string {
	body := n.Body
	if KindOf(n) == note.Decision {
		body = pullWordsRE.ReplaceAllStringFunc(body, func(words string) string {
			if !strings.HasSuffix(words, ":") || words == "It stays:" || words == "Se queda:" {
				return ""
			}
			return "\n" + words
		})
	}
	title := strings.TrimRight(TitleOf(n), " .…")
	var paragraph []string
	fence, first := "", ""
	end := func() string {
		text := strings.Join(strings.Fields(strings.Join(paragraph, " ")), " ")
		paragraph = nil
		for text != "" {
			cut := len(text)
			if at := endRE.FindStringIndex(text); at != nil {
				cut = at[0] + len(stopRE.FindString(text[at[0]:]))
			}
			sentence := strings.TrimSpace(text[:cut])
			if first == "" {
				first = sentence
			}
			if strings.TrimRight(sentence, " .…") != title {
				return sentence
			}
			text = strings.TrimSpace(text[cut:])
		}
		return ""
	}
	for _, line := range append(strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n"), "") {
		if m := fenceRE.FindString(line); m != "" || fence != "" {
			if mark := strings.TrimSpace(m); fence == "" {
				fence = mark
			} else if strings.HasPrefix(mark, fence) {
				fence = ""
			}
			continue
		}
		bare := strings.TrimSpace(line)
		apart := bare == "" || strings.HasPrefix(bare, "#") || strings.HasPrefix(bare, "<!--") || strings.HasPrefix(bare, "|") || strings.Trim(bare, "-*_ ") == ""
		if (apart || listItemRE.MatchString(line)) && len(paragraph) > 0 {
			if s := end(); s != "" {
				return ends(s, most)
			}
		}
		if apart {
			continue
		}
		bare = leadRE.ReplaceAllString(line, "")
		bare = note.WikiLinkRE.ReplaceAllStringFunc(bare, func(m string) string {
			at := note.WikiLinkRE.FindStringSubmatch(m)
			if at[2] != "" {
				return at[2]
			}
			return at[1]
		})
		bare = emphRE.ReplaceAllString(linkRE.ReplaceAllString(bare, "$1"), "")
		paragraph = append(paragraph, italicRE.ReplaceAllString(bare, "$1$2"))
	}
	return ends(first, most)
}

func ends(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return strings.TrimSpace(string(r[:most])) + "…"
	}
	return s
}
