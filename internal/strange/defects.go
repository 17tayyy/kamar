package strange

import (
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"

	"github.com/17tayyy/wong/memory/graph"
	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

// defect is a defect of a repository's code as its issue says it, with the path of the note that works around it. Issue
// is the one the user approved, "" for one that waits or that they turned down.
type defect struct {
	Path  string `json:"path,omitempty"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	Issue string `json:"issue,omitempty"`
}

const (
	// alikeTitle is the share of their words two titles have in common for both to say the same, and alikeText that of
	// title and body together.
	alikeTitle = 0.5
	alikeText  = 0.3
)

// alike says whether two texts, each a title and a body, say the same by their titles, or by all they say when whole.
func alike(title, body, otherTitle, otherBody string, whole bool) bool {
	if strings.EqualFold(title, otherTitle) || graph.Jaccard(graph.Words(title), graph.Words(otherTitle)) >= alikeTitle {
		return true
	}
	return whole && graph.Jaccard(graph.Words(title+"\n"+body), graph.Words(otherTitle+"\n"+otherBody)) >= alikeText
}

// same says whether two defects are one: their issues have the title in common, or their notes and most of what they
// say. A note alone does not make them one, as it may work around several.
func (d defect) same(o defect) bool {
	return alike(d.Title, d.Body, o.Title, o.Body, d.Path != "" && d.Path == o.Path)
}

// defectIn is the defect an issue of a proposal fixes.
func defectIn(it store.Item) defect {
	d := defect{Title: it.Title, Body: it.Body}
	if it.Note != "" {
		d.Path = notePath(noteOf(it))
	}
	return d
}

// issueWaiting is the proposal that waits for the user with the issue of a defect of the repository at source, or "".
func (s *Strange) issueWaiting(source string, d defect) string {
	ps, err := s.Store.Proposals("", true, 1000)
	if err != nil {
		return ""
	}
	for _, p := range ps {
		if slices.ContainsFunc(p.Items, func(it store.Item) bool {
			return it.Kind == store.ItemIssue && it.Source == source && defectIn(it).same(d)
		}) {
			return p.ID
		}
	}
	return ""
}

// issuesOf names, among the fixes kamar keeps, the issues of a repository's defects the user decided on.
func issuesOf(source string) string { return "issues:" + source }

// decidedIssues keeps what the user decided on the issues of a proposal, those approved with their note by its index,
// for the defects not to be proposed again. One Linear did not take was not decided against.
func (s *Strange) decidedIssues(items []store.Item, created map[int]withNote) {
	for i, it := range items {
		n, made := created[i]
		if it.Kind != store.ItemIssue || it.Source == "" || it.Kept && !made {
			continue
		}
		d := defectIn(it)
		if d.Issue = n.issue; n.path != "" {
			d.Path = n.path
		}
		data, err := json.Marshal(d)
		if err == nil {
			err = s.Store.AddFixes(issuesOf(it.Source), string(data))
		}
		if err != nil {
			log.Printf("keeping what the user decided of the issue %q: %v", it.Title, err)
		}
	}
}

// decided says whether the user decided already on the issue of a defect of the repository at source: they turned it
// down, or approved it and a note of the brain is still kept until it closes. One approved with no note to say so counts.
func (s *Strange) decided(source string, d defect) bool {
	kept, err := s.Store.FixesOf(issuesOf(source))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(kept, func(data string) bool {
		var o defect
		if json.Unmarshal([]byte(data), &o) != nil || !o.same(d) {
			return false
		}
		return o.Issue == "" || o.Path == "" || s.keptUntil(o.Issue)
	})
}

// keptUntil says whether a note of the brain has an issue among its sources.
func (s *Strange) keptUntil(issue string) bool {
	files, err := s.Store.BrainFiles()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(files, func(f store.BrainFile) bool {
		if _, archived := memory.ShelfOf(f.Path); archived || !memory.IsNote(f.Path) || !strings.Contains(string(f.Content), "linear:"+issue) {
			return false
		}
		n, err := note.Parse(f.Content)
		return err == nil && slices.Contains(linearIn(n), issue)
	})
}

// issuesIn are the issues among the sources of the note of the brain at p.
func (s *Strange) issuesIn(p string) []string {
	f, err := s.Store.BrainFile(p)
	if err != nil {
		return nil
	}
	n, err := note.Parse(f.Content)
	if err != nil {
		return nil
	}
	return linearIn(n)
}

// linearIn are the issues among a note's sources.
func linearIn(n *note.Note) []string {
	var out []string
	for _, src := range n.Sources {
		if id, ok := strings.CutPrefix(src, "linear:"); ok {
			out = append(out, id)
		}
	}
	return out
}

// onLatest is the note of an item as it goes in the brain as it is now, which may have changed while the item waited: a
// change to a note is done again over its current version, a new note whose name or subject the brain has by now is what
// it adds to that one, and a change to a note that is no longer there is a new note with what it added. Its Note is
// empty when that leaves nothing.
func (s *Strange) onLatest(it store.Item) store.Item {
	if it.Path != "" {
		f, err := s.Store.BrainFile(it.Path)
		if err == nil && (it.Sha == "" || it.Sha == f.Sha) {
			return it
		}
		base := s.version(it.Path, it.Sha)
		switch {
		case err == nil:
			if content, err := redone(base, f.Content, []byte(it.Note)); err == nil {
				it.Note, it.Sha = string(content), f.Sha
			}
			return it
		case !errors.Is(err, store.ErrNotFound):
			return it
		}
		it.Shelf, _ = memory.ShelfOf(it.Path)
		it.Path, it.Sha, it.Note = "", "", addedTo(base, it.Note)
		if it.Note == "" {
			return it
		}
	}
	if f, err := s.Store.BrainFile(notePath(it)); err == nil {
		if folded, err := memory.Fold(f.Content, []byte(it.Note)); err == nil {
			it.Path, it.Sha, it.Note = f.Path, f.Sha, string(folded)
		}
		return it
	}
	c, _ := s.ontoSimilar([]store.Item{it})
	return c[0]
}

// version is the content the note of the brain at p had in the version sha, or nil.
func (s *Strange) version(p, sha string) []byte {
	vs, err := s.Store.BrainVersions(p, 1000)
	if err != nil || sha == "" {
		return nil
	}
	if i := slices.IndexFunc(vs, func(v store.BrainChange) bool { return v.Sha == sha }); i >= 0 {
		return vs[i].Content
	}
	return nil
}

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

// redone is what change made of base, done again on now: what it took out goes, unless now has it otherwise, and what it
// added comes last. With no base, what change has and now does not is what it added.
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
	n.Body = "\n" + strings.Join(apply(paragraphs(was.Body), paragraphs(n.Body), paragraphs(to.Body)), "\n\n") + "\n"
	n.Sources, n.Tags = apply(was.Sources, n.Sources, to.Sources), apply(was.Tags, n.Tags, to.Tags)
	n.AppliesTo, n.Supersedes = apply(was.AppliesTo, n.AppliesTo, to.AppliesTo), apply(was.Supersedes, n.Supersedes, to.Supersedes)
	if base != nil && n.Description == was.Description {
		n.Description = to.Description
	}
	return n.Marshal()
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
	had := paragraphs(was.Body)
	added := slices.DeleteFunc(paragraphs(n.Body), func(p string) bool { return slices.Contains(had, p) })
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
