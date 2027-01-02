package strange

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"

	"github.com/17tayyy/wong/memory/graph"
	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

// defect is a defect of a repository's code as its issue says it, with the path of the note that works around it, the
// files it was found in and those that note cited before it went in. Issue is the one the user approved, "" for one that
// waits or that they turned down, and Left says they left it uncreated after approving it.
type defect struct {
	Path  string   `json:"path,omitempty"`
	Files []string `json:"files,omitempty"`
	Cited []string `json:"cited,omitempty"`
	Title string   `json:"title"`
	Body  string   `json:"body,omitempty"`
	Issue string   `json:"issue,omitempty"`
	Left  bool     `json:"left,omitempty"`
}

const (
	// alikeTitle is the share of their words two titles, or two bodies, have in common for both to say the same, and
	// alikeText that of title and body together.
	alikeTitle = 0.5
	alikeText  = 0.3
)

// alike says whether two texts, each a title and a body, say the same by their titles, or by all they say when whole.
// Titles that name files, and none in common, are of two things, however close the rest.
func alike(title, body, otherTitle, otherBody string, whole bool) bool {
	if a, b := fileRE.FindAllString(title, -1), fileRE.FindAllString(otherTitle, -1); len(a) > 0 && len(b) > 0 && !share(a, b) {
		return false
	}
	if strings.EqualFold(title, otherTitle) || graph.Jaccard(graph.Words(title), graph.Words(otherTitle)) >= alikeTitle {
		return true
	}
	return whole && graph.Jaccard(graph.Words(title+"\n"+body), graph.Words(otherTitle+"\n"+otherBody)) >= alikeText
}

// fileRE is the name of a file in a text, with its folders when it says them. What it finds may be a function of a package,
// such as mail.send, so it never tells two defects apart but when both titles name one.
var fileRE = regexp.MustCompile(`[\w./-]*\w\w\.[a-z]\w{0,4}\b`)

// share says whether two lists of files have one in common, which one may say with fewer folders than the other.
func share(a, b []string) bool {
	return slices.ContainsFunc(a, func(x string) bool {
		return slices.ContainsFunc(b, func(y string) bool {
			return x == y || strings.HasSuffix(x, "/"+y) || strings.HasSuffix(y, "/"+x)
		})
	})
}

// same says whether two defects are one, which those found in files apart never are. Those of one note are when their
// titles have most in common, or most of what they say, as a note may work around several. Those of two notes need more
// than their titles: a file in common or, when none is known, the same title or bodies that say the same. In doubt they
// are two: an issue proposed twice costs the user a no, and one taken for another is lost.
func (d defect) same(o defect) bool {
	near := d.near(o)
	switch {
	case len(d.Files) > 0 && len(o.Files) > 0 && !near:
		return false
	case d.Path != "" && d.Path == o.Path:
		return alike(d.Title, d.Body, o.Title, o.Body, true)
	case !alike(d.Title, "", o.Title, "", false):
		return false
	}
	return near || share(d.files(d.Body), o.files(o.Body)) || strings.EqualFold(d.Title, o.Title) ||
		graph.Jaccard(graph.Words(d.Body), graph.Words(o.Body)) >= alikeTitle
}

// near says whether two defects were found in a file in common, or one where the note of the other cites. That both notes
// cite a file says nothing, as they may be the same note, nor does that a note cites the file one of them brought to it,
// unless both have the same title.
func (d defect) near(o defect) bool {
	cited := func(d, o defect) []string {
		return slices.DeleteFunc(slices.Clone(o.Cited), func(f string) bool {
			return d.Path == o.Path && !strings.EqualFold(d.Title, o.Title) && slices.Contains(d.Files, f) && !slices.Contains(d.Cited, f)
		})
	}
	return share(d.files(""), o.files("")) || share(d.files(""), cited(d, o)) || share(o.files(""), cited(o, d))
}

// files are those a defect was found in, and those its title and a text name.
func (d defect) files(text string) []string {
	return slices.Concat(d.Files, fileRE.FindAllString(d.Title+"\n"+text, -1))
}

// filesIn are the files among the sources of a note.
func filesIn(sources []string) []string {
	var out []string
	for _, src := range sources {
		if f, ok := strings.CutPrefix(src, "file:"); ok {
			out = append(out, f)
		}
	}
	return out
}

// defectIn is the defect an issue of a proposal fixes.
func (s *Strange) defectIn(it store.Item) defect {
	d := defect{Title: it.Title, Body: it.Body, Files: it.Files}
	if it.Note != "" {
		d.Path = notePath(noteOf(it))
	}
	if it.Path != "" {
		d.Cited = citedBy(s.version(it.Path, it.Sha))
	}
	return d
}

// brought are the files a change to a note says that the note did not cite, where its defect was found when it says any: the
// rest are those of the note, which a change repeats.
func brought(files, cited []string) []string {
	if out := slices.DeleteFunc(slices.Clone(files), func(f string) bool { return slices.Contains(cited, f) }); len(out) > 0 {
		return out
	}
	return files
}

// citedBy are the files a note cites.
func citedBy(content []byte) []string {
	n, err := note.Parse(content)
	if err != nil {
		return nil
	}
	return filesIn(n.Sources)
}

// on is a defect as the note of the brain at p works around it, or will.
func (s *Strange) on(d defect, p string) defect {
	if f, err := s.Store.BrainFile(p); err == nil {
		d.Path, d.Cited = p, citedBy(f.Content)
	}
	return d
}

// issueWaiting is the proposal that waits for the user with the issue of a defect of the repository of a task, or "". One
// that the task's own report proposes does not count, nor does one with no note when noted says the task has it: they
// leave for the issue of what the task learned. One the user approved and was not created counts always.
func (s *Strange) issueWaiting(t store.Task, d defect, noted bool) string {
	ps, err := s.Store.Proposals("", true, 1000)
	if err != nil {
		return ""
	}
	missing, err := s.Store.MissingIssues()
	if err != nil {
		return ""
	}
	for _, p := range append(missing, ps...) {
		if slices.ContainsFunc(p.Items, func(it store.Item) bool {
			counts := !(it.Reported && it.Target == t.ID) && !(noted && it.Note == "")
			if p.State == store.Approved {
				counts = it.Missing() || it.InHand()
			}
			return it.Kind == store.ItemIssue && it.Source == t.Source && counts && s.defectIn(it).same(d)
		}) {
			return p.ID
		}
	}
	return ""
}

// leavesFor says whether an issue that waits leaves for n, that of the same defect a task proposes with what it learned:
// one with no note, when n has it, and one of the task's own report. One that goes to GitHub stays: a note is kept only
// until an issue of Linear closes.
func (s *Strange) leavesFor(n store.Item, t store.Task, it store.Item) bool {
	return n.Kind == store.ItemIssue && it.Kind == store.ItemIssue && it.Source == t.Source && it.Note == "" && it.Repo == "" &&
		(n.Note != "" || it.Reported && it.Target == t.ID) && s.defectIn(n).same(s.defectIn(it))
}

// inWordsOf is an issue of a defect a task learned of, with its note and its files, as said says it: with its title, its
// text, its team and its labels.
func inWordsOf(it, said store.Item) store.Item {
	it.Title, it.Body, it.Labels = said.Title, cmp.Or(said.Body, it.Body), said.Labels
	if said.Team != "" {
		it.Team, it.TeamNamed = said.Team, said.TeamNamed
	}
	for _, f := range said.Files {
		if !slices.Contains(it.Files, f) {
			it.Files = append(slices.Clone(it.Files), f)
		}
	}
	return it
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
		d := s.defectIn(it)
		d.Left = it.Made != nil && it.Made.State == store.IssueLeft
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

// decided says whether the user turned the issue of a defect down, or approved it and a note is still kept until it closes,
// or it is missing and has no note: one a task learned has no issue to go with then.
func (s *Strange) decided(source string, d defect) bool {
	return s.decidedOn(source, d, func(o defect) bool { return o.Issue == "" || s.keptUntil(o.Issue) }) || s.missingWithoutNote(source, d)
}

// missingWithoutNote says whether the user approved the issue of a defect, with no note, and it is still to be created.
func (s *Strange) missingWithoutNote(source string, d defect) bool {
	missing, err := s.Store.MissingIssues()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(missing, func(p store.Proposal) bool {
		return slices.ContainsFunc(p.Items, func(it store.Item) bool {
			return it.Kind == store.ItemIssue && it.Source == source && it.Note == "" && (it.Missing() || it.InHand()) && s.defectIn(it).same(d)
		})
	})
}

// openWithoutNote is the issue the user approved for a defect that no note is kept until, or "". It is "" too when Linear
// cannot be asked: a defect proposed twice costs the user a no, a note tied to a closed issue silences it for good.
func (s *Strange) openWithoutNote(ctx context.Context, source string, d defect) string {
	issue := ""
	if s.issueOpen(source, d) {
		return issue
	}
	s.decidedOn(source, d, func(o defect) bool {
		if !s.withoutNote(o) {
			return false
		}
		closed, err := s.notOpen(ctx, []string{o.Issue})
		if err != nil {
			log.Printf("asking Linear whether %s is open: %v", o.Issue, err)
		} else if len(closed) == 0 {
			issue = o.Issue
		}
		return issue != ""
	})
	return issue
}

// notOpen are those of some issues that Linear does not have open: they closed, or it has them no more. It fails when
// Linear cannot be asked.
func (s *Strange) notOpen(ctx context.Context, issues []string) ([]string, error) {
	if len(issues) == 0 {
		return nil, nil
	}
	key := s.linearKey()
	if key == "" {
		return nil, errors.New("kamar has no key of Linear")
	}
	got, err := linearTracker{linear.Client{Key: key}}.Issues(ctx, issues)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(issues), func(issue string) bool {
		i, ok := got[issue]
		return ok && !i.Closed()
	}), nil
}

// withoutNote says whether the user approved the issue of a defect and no note was ever kept until it closes.
func (s *Strange) withoutNote(d defect) bool {
	if d.Issue == "" || d.Path != "" {
		return false
	}
	notes, err := s.Store.FixesOf(notesUntil(d.Issue))
	return err == nil && len(notes) == 0
}

// toBeUntil are the issues a note a task learned, waiting on p, is to be kept until once it is written, for Linear to say
// first that they are still open. Those of the notes of the brain it takes the place of, which all says, do not count.
func (s *Strange) toBeUntil(p store.Proposal, it store.Item, all []store.Item) []string {
	at := notePath(it)
	n, err := note.Parse([]byte(it.Note))
	if p.Task == "" || at == "" || it.Archive || err != nil {
		return nil
	}
	var had []string
	for _, o := range all {
		if o.Path != "" && (o.Path == at || o.After == at) {
			had = append(had, s.issuesIn(o.Path)...)
		}
	}
	return slices.DeleteFunc(linearIn(n), func(issue string) bool {
		return slices.Contains(had, issue) || !saysUntil(n, issue)
	})
}

// approvedAs is the defect of the repository of a task that the issue the user approved fixes, as that issue said it.
func (s *Strange) approvedAs(task, issue string) *memory.Fix {
	t, err := s.Store.Get(task)
	if err != nil {
		return nil
	}
	kept, err := s.Store.FixesOf(issuesOf(t.Source))
	if err != nil {
		return nil
	}
	for _, data := range kept {
		var d defect
		if json.Unmarshal([]byte(data), &d) == nil && d.Issue == issue {
			return &memory.Fix{Title: d.Title, Body: d.Body}
		}
	}
	return nil
}

// notesUntil names, among the fixes kamar keeps, the notes of the brain written to be kept until an issue closes.
func notesUntil(issue string) string { return "until:" + issue }

// tied keeps which issues the note written at p is kept until, if any, by the lines that say so. Such an issue is the
// note's fix: a finding that repeats the note asks for no other.
func (s *Strange) tied(p, content string) {
	n, err := note.Parse([]byte(content))
	if err != nil {
		return
	}
	for _, issue := range linearIn(n) {
		if !saysUntil(n, issue) {
			continue
		}
		if err := errors.Join(s.Store.AddFixes(notesUntil(issue), p), s.Store.AddFixes(p, issue)); err != nil {
			log.Printf("keeping that %s fixes what %s works around: %v", issue, p, err)
		}
	}
}

// issueOpen says whether the user approved the issue of a defect of the repository at source and a note of the brain is
// still kept until it closes.
func (s *Strange) issueOpen(source string, d defect) bool {
	return s.decidedOn(source, d, func(o defect) bool { return o.Issue != "" && s.keptUntil(o.Issue) })
}

// decidedOn says whether the user decided on the issue of a defect of the repository at source in a way that counts.
func (s *Strange) decidedOn(source string, d defect, counts func(defect) bool) bool {
	kept, err := s.Store.FixesOf(issuesOf(source))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(kept, func(data string) bool {
		var o defect
		return json.Unmarshal([]byte(data), &o) == nil && o.same(d) && counts(o)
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
// empty when that leaves nothing. A new note whose name is that of one that cannot be read stays new, which is not written.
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
				it.Note, it.Sha = stillUntil(f.Content, content), f.Sha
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
	into := it
	if f, err := s.Store.BrainFile(notePath(it)); err == nil {
		into.Path, into.Sha = f.Path, f.Sha
	} else {
		c, _ := s.ontoSimilar([]store.Item{it})
		into = c[0]
	}
	if into.Path == "" {
		return it
	}
	if both, err := s.once(into, []byte(it.Note)); err == nil {
		return both
	}
	return it
}

// once is an item whose note, content, goes into the one of the brain at its path, with each paragraph and each item of a
// list both have there once: the note of an issue is written with no reviewer to see that it says something twice. It
// fails when the two cannot be made one, such as when the one of the brain cannot be read, and must not be written over it.
func (s *Strange) once(it store.Item, content []byte) (store.Item, error) {
	f, err := s.Store.BrainFile(it.Path)
	if err != nil {
		return it, err
	}
	if f.Sha != it.Sha {
		return it, fmt.Errorf("%s changed meanwhile", it.Path)
	}
	both, err := redone(nil, f.Content, content)
	if err != nil {
		return it, fmt.Errorf("adding to %s: %w", it.Path, err)
	}
	it.Note = stillUntil(f.Content, both)
	return it, nil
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
