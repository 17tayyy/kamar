// Package memory is the user's brain inside kamar: notes in markdown with frontmatter, on shelves, the user's own
// (me) and one per project, each with its MEMORY.md index, kept by kamar's server with every version they had. The
// notes and their format are wong's, which kamar took in.
package memory

import (
	"bytes"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory/graph"
	"github.com/17tayyy/kamar/internal/memory/note"
	"github.com/17tayyy/kamar/internal/memory/search"
	"github.com/17tayyy/kamar/internal/memory/secrets"
	"github.com/17tayyy/kamar/internal/store"
)

// Index is the name of each shelf's index.
const Index = "MEMORY.md"

var (
	stemRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	slugRE    = regexp.MustCompile(`[^a-z0-9._-]+`)
	projectRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

	fenceRE    = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	listItemRE = regexp.MustCompile(`^ {0,3}([-*+]|\d{1,9}[.)])(\s|$)`)
)

// Brain is the brain as kamar's store keeps it.
type Brain struct {
	Store *store.Store
	// Use, when set, has the search move each note by its utility, as much as it says; nil leaves the search alone.
	Use *config.NoteUse
	// Doubts, when set, says why a note last written then is to review as it reaches a task: empty when it is not.
	Doubts func(n *note.Note, written time.Time) string
}

// Shelf is where notes live: the user's own, me, or a project's, with how many notes it has and has archived.
type Shelf struct {
	ID       string `json:"id"`
	Notes    int    `json:"notes"`
	Archived int    `json:"archived"`
}

// Summary is a note as a list shows it.
type Summary struct {
	Path        string    `json:"path"`
	Shelf       string    `json:"shelf"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Kind        string    `json:"kind"`
	Tags        []string  `json:"tags,omitempty"`
	Verified    time.Time `json:"verified,omitzero"`
	Updated     time.Time `json:"updated"`
	Archived    bool      `json:"archived,omitempty"`
	Pending     string    `json:"pending,omitempty"`
	Local       bool      `json:"local,omitempty"`
	Error       string    `json:"error,omitempty"`
}

// Folder is the folder of a shelf: me, or projects/<id>.
func Folder(shelf string) (string, error) {
	if shelf == "me" {
		return "me", nil
	}
	if !projectRE.MatchString(shelf) {
		return "", fmt.Errorf("%q is not a shelf of the brain: me, or a project's id", shelf)
	}
	return "projects/" + shelf, nil
}

// ShelfOf is the shelf a path of the brain is on, and whether it is archived there; empty for a path on none.
func ShelfOf(p string) (shelf string, archived bool) {
	parts := strings.Split(p, "/")
	switch {
	case len(parts) >= 2 && parts[0] == "me":
		return "me", len(parts) == 3 && parts[1] == "archive"
	case len(parts) >= 3 && parts[0] == "projects":
		return parts[1], len(parts) == 4 && parts[2] == "archive"
	}
	return "", false
}

// IsNote says whether a path of the brain is a note: a markdown file on a shelf, or in its archive, other than an
// index.
func IsNote(p string) bool {
	shelf, _ := ShelfOf(p)
	return shelf != "" && strings.HasSuffix(p, ".md") && path.Base(p) != Index
}

// Stem is the file name, without .md, of a note with this name.
func Stem(name string) (string, error) {
	stem := name
	if !stemRE.MatchString(stem) {
		stem = strings.Trim(slugRE.ReplaceAllString(strings.ToLower(stem), "-"), "-._")
	}
	if stem == "" || stem == strings.TrimSuffix(Index, ".md") {
		return "", fmt.Errorf("the name %q makes no file name", name)
	}
	return stem, nil
}

func summary(f store.BrainFile) Summary {
	shelf, archived := ShelfOf(f.Path)
	s := Summary{Path: f.Path, Shelf: shelf, Archived: archived, Updated: f.Updated, Name: strings.TrimSuffix(path.Base(f.Path), ".md")}
	n, err := note.Parse(f.Content)
	if err != nil {
		s.Error = err.Error()
		return s
	}
	s.Name, s.Description, s.Kind, s.Tags, s.Verified, s.Pending = n.Name, n.Description, string(n.Kind), n.Tags, n.Verified, n.Pending
	s.Local = n.Visibility == "local"
	return s
}

// Shelves are the brain's shelves: me first, then the projects', by id.
func (b Brain) Shelves() ([]Shelf, error) {
	files, err := b.Store.BrainFiles()
	if err != nil {
		return nil, err
	}
	by := map[string]*Shelf{"me": {ID: "me"}}
	for _, f := range files {
		if !IsNote(f.Path) {
			continue
		}
		id, archived := ShelfOf(f.Path)
		if by[id] == nil {
			by[id] = &Shelf{ID: id}
		}
		if archived {
			by[id].Archived++
		} else {
			by[id].Notes++
		}
	}
	out := []Shelf{*by["me"]}
	delete(by, "me")
	ids := make([]string, 0, len(by))
	for id := range by {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		out = append(out, *by[id])
	}
	return out, nil
}

// Notes are the notes of a shelf, or of all when shelf is empty, archived or not as asked: the most recently changed
// first, or with a query, those the search finds for it, the best first.
func (b Brain) Notes(shelf string, archived bool, query string) ([]Summary, error) {
	files, err := b.Store.BrainFiles()
	if err != nil {
		return nil, err
	}
	type found struct {
		s   Summary
		doc search.Doc
	}
	var all []found
	for _, f := range files {
		if !IsNote(f.Path) {
			continue
		}
		id, arch := ShelfOf(f.Path)
		if (shelf != "" && id != shelf) || arch != archived {
			continue
		}
		x := found{s: summary(f)}
		if query != "" {
			n, err := note.Parse(f.Content)
			if err != nil {
				n = &note.Note{Name: x.s.Name, Body: string(f.Content)}
			}
			x.doc = search.FileDoc(n, f.Path)
		}
		all = append(all, x)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].s.Updated.After(all[j].s.Updated) })
	out := []Summary{}
	if query == "" {
		for _, x := range all {
			out = append(out, x.s)
		}
		return out, nil
	}
	docs := make([]search.Doc, len(all))
	for i, x := range all {
		docs[i] = x.doc
	}
	ix := search.New(docs)
	scores := ix.Scores(search.Query{Text: query})
	if u := b.utilities(); u.Weight > 0 {
		of := make([]string, len(all))
		for i, x := range all {
			of[i] = x.s.Path
		}
		search.Nudge(scores, u.For(of), u.Weight)
	}
	for _, h := range search.Hits(scores) {
		out = append(out, all[h.I].s)
	}
	return out, nil
}

// Typed is Notes for a search box that searches as one types: those the search finds, the best first, then those
// that hold every piece of the query inside any word, as a word being typed or the end of one does, the most recently
// changed first.
func (b Brain) Typed(shelf string, archived bool, query string) ([]Summary, error) {
	found, err := b.Notes(shelf, archived, query)
	pieces := strings.Fields(search.Fold(query))
	if err != nil || len(pieces) == 0 {
		return found, err
	}
	files, err := b.Store.BrainFiles()
	if err != nil {
		return nil, err
	}
	content := map[string]string{}
	for _, f := range files {
		content[f.Path] = search.Fold(string(f.Content) + " " + f.Path)
	}
	all, err := b.Notes(shelf, archived, "")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, n := range found {
		seen[n.Path] = true
	}
	for _, n := range all {
		text := content[n.Path]
		if !seen[n.Path] && !slices.ContainsFunc(pieces, func(p string) bool { return !strings.Contains(text, p) }) {
			found = append(found, n)
		}
	}
	return found, nil
}

// Detail is a note as its page shows it: the file, what it says, and its versions.
type Detail struct {
	Summary
	Sha      string              `json:"sha"`
	Content  string              `json:"content"`
	Body     string              `json:"body"`
	Scope    string              `json:"scope,omitempty"`
	Sources  []string            `json:"sources,omitempty"`
	Applies  []string            `json:"applies_to,omitempty"`
	Versions []store.BrainChange `json:"-"`
}

// Read is a note with its versions.
func (b Brain) Read(p string) (Detail, error) {
	f, err := b.Store.BrainFile(p)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Summary: summary(f), Sha: f.Sha, Content: string(f.Content)}
	if n, err := note.Parse(f.Content); err == nil {
		d.Body, d.Scope, d.Sources, d.Applies = n.Body, n.Scope, n.Sources, n.AppliesTo
	}
	d.Versions, err = b.Store.BrainVersions(p, 50)
	return d, err
}

// check refuses a note that does not parse, or that holds what looks like a secret, which must not reach the brain.
func check(content []byte) (*note.Note, error) {
	n, err := note.Parse(content)
	if err != nil {
		return nil, err
	}
	if found := secrets.Scan(content); len(found) > 0 {
		return nil, fmt.Errorf("the note holds what looks like a secret, which must not reach the brain: %s", secrets.List(found))
	}
	return n, nil
}

// Valid checks a note as the brain checks one before it keeps it, and returns it parsed.
func Valid(content []byte) (*note.Note, error) { return check(content) }

// Save writes a note over the version base, keeping its shelf's index in step with its name and description.
func (b Brain) Save(p string, content []byte, base, machine string) (string, error) {
	if !IsNote(p) {
		return "", fmt.Errorf("%s is not a note of the brain", p)
	}
	if _, err := check(content); err != nil {
		return "", err
	}
	sha, err := b.EditNote(machine, p, base, content, Checks{})
	if errors.Is(err, ErrChanged) {
		return sha, store.ErrConflict
	}
	return sha, err
}

// Create writes a new note on a shelf, named after its name, and adds it to the shelf's index, once it passes every
// check a note an agent writes passes.
func (b Brain) Create(shelf string, content []byte, machine string) (string, error) {
	sn, p, content, _, err := b.vet(shelf, content)
	if err != nil {
		return "", err
	}
	folder, _ := Folder(shelf)
	ws := sn.withIndex([]store.BrainWrite{{Path: p, Content: content}}, folder)
	return p, b.commit(machine, store.NewOp("create"), ws)
}

// Vet is what Create would make of a new note on a shelf, without writing it: the path it would take, or why it
// refuses it, with, for ErrSimilar, the paths of the notes on its subject.
func (b Brain) Vet(shelf string, content []byte) (string, []string, error) {
	_, p, _, similar, err := b.vet(shelf, content)
	return p, similar, err
}

func (b Brain) vet(shelf string, content []byte) (*Snapshot, string, []byte, []string, error) {
	folder, err := Folder(shelf)
	if err != nil {
		return nil, "", nil, nil, err
	}
	n, err := check(content)
	if err != nil {
		return nil, "", nil, nil, err
	}
	stem, err := Stem(n.Name)
	if err != nil {
		return nil, "", nil, nil, err
	}
	p := folder + "/" + stem + ".md"
	sn, err := b.Snapshot()
	if err != nil {
		return nil, "", nil, nil, err
	}
	if _, taken := sn.Files[p]; taken {
		return nil, p, nil, nil, refuse(ErrTaken, "%s already exists: edit it instead.", p)
	}
	if err := validSources(n.Sources); err != nil {
		return nil, p, nil, nil, err
	}
	tags := slices.Clone(n.Tags)
	if err := sn.guard(Agent, n, p, nil); err != nil {
		var similar []string
		if errors.Is(err, ErrSimilar) {
			for _, o := range sn.Graph().Similar(graph.Note{Path: p, Note: n}) {
				similar = append(similar, o.Path)
			}
		}
		return nil, p, nil, similar, err
	}
	if !slices.Equal(tags, n.Tags) {
		if content, err = n.Marshal(); err != nil {
			return nil, p, nil, nil, err
		}
	}
	return sn, p, content, nil, nil
}

// Fold is a note with what another one on its subject adds: its body after the note's, and its sources, tags and
// globs besides the note's.
func Fold(into, add []byte) ([]byte, error) {
	n, err := note.Parse(into)
	if err != nil {
		return nil, err
	}
	o, err := note.Parse(add)
	if err != nil {
		return nil, err
	}
	if extra := strings.TrimSpace(o.Body); extra != "" && !strings.Contains(n.Body, extra) {
		n.Body = strings.TrimRight(n.Body, "\n") + "\n\n" + extra + "\n"
	}
	union := func(a, b []string) []string {
		out := slices.Clone(a)
		for _, x := range b {
			if !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
		return out
	}
	n.Sources, n.Tags, n.AppliesTo = union(n.Sources, o.Sources), union(n.Tags, o.Tags), union(n.AppliesTo, o.AppliesTo)
	return n.Marshal()
}

// Archive moves a note to its shelf's archive, out of the index, or brings it back.
func (b Brain) Archive(p string, archive bool, machine string) (string, error) {
	if _, archived := ShelfOf(p); !IsNote(p) || archived == archive {
		return p, nil
	}
	dest, _, err := b.ArchiveNote(machine, p, !archive)
	return dest, err
}

// Remove deletes a note and its line in the index; its versions stay, to bring it back.
func (b Brain) Remove(p, machine string) error {
	if !IsNote(p) {
		return fmt.Errorf("%s is not a note of the brain", p)
	}
	_, err := b.DeleteNote(machine, p)
	return err
}

// Restore makes an earlier version of a note its latest, as undoing what came after; a version that removed the
// note removes it.
func (b Brain) Restore(seq int64, machine string) (string, error) {
	v, err := b.Store.BrainVersion(seq)
	if err != nil {
		return "", err
	}
	now := ""
	if f, err := b.Store.BrainFile(v.Path); err == nil {
		now = f.Sha
	} else if !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	if _, err := b.RestoreVersion(seq, now, machine); err != nil {
		return "", err
	}
	return v.Sha, nil
}

// ShelvesOf are the shelves of the projects that repositories belong to, by owner/name, as the brain's remotes.yaml
// maps them, each once and in the order of the repositories.
// Remote is a repository as the brain knows it: the shelf of its project, and the name of the folder the user keeps
// it in, which its notes cite its files by.
type Remote struct {
	Project string `yaml:"project"`
	Dir     string `yaml:"dir"`
}

// RemoteOf is what the brain knows of the repository owner/name.
func (b Brain) RemoteOf(repo string) (Remote, bool) {
	f, err := b.Store.BrainFile("remotes.yaml")
	if err != nil {
		return Remote{}, false
	}
	var remotes map[string]Remote
	if yaml.Unmarshal(f.Content, &remotes) != nil {
		return Remote{}, false
	}
	for name, rm := range remotes {
		if strings.EqualFold(name, repo) {
			return rm, true
		}
	}
	return Remote{}, false
}

// AddRemote adds the repository owner/name to remotes.yaml, after the entries it has, which stay as they are; it
// says whether it added it, which it does not when the file has it already.
func (b Brain) AddRemote(repo string, rm Remote, machine string) (bool, error) {
	for range 3 {
		var old []byte
		base := ""
		f, err := b.Store.BrainFile("remotes.yaml")
		if err == nil {
			old, base = f.Content, f.Sha
		} else if !errors.Is(err, store.ErrNotFound) {
			return false, err
		}
		var before map[string]Remote
		if err := yaml.Unmarshal(old, &before); err != nil {
			return false, fmt.Errorf("remotes.yaml: %w", err)
		}
		for name := range before {
			if strings.EqualFold(name, repo) {
				return false, nil
			}
		}
		content := bytes.Clone(old)
		if len(content) > 0 && content[len(content)-1] != '\n' {
			content = append(content, '\n')
		}
		buf := bytes.NewBuffer(content)
		enc := yaml.NewEncoder(buf)
		enc.SetIndent(2)
		if err := enc.Encode(map[string]Remote{repo: rm}); err != nil {
			return false, err
		}
		enc.Close()
		content = buf.Bytes()
		var after map[string]Remote
		if yaml.Unmarshal(content, &after) != nil || len(after) != len(before)+1 || after[repo] != rm {
			return false, fmt.Errorf("remotes.yaml: %s cannot be added after what the file has", repo)
		}
		if _, err := b.Store.PutBrain("remotes.yaml", content, base, machine, store.NewOp("link")); !errors.Is(err, store.ErrConflict) {
			return err == nil, err
		}
	}
	return false, fmt.Errorf("remotes.yaml: %w", store.ErrConflict)
}

func (b Brain) ShelvesOf(repos []string) []string {
	f, err := b.Store.BrainFile("remotes.yaml")
	if err != nil {
		return nil
	}
	var remotes map[string]struct {
		Project string `yaml:"project"`
	}
	if yaml.Unmarshal(f.Content, &remotes) != nil {
		return nil
	}
	var out []string
	for _, r := range repos {
		for name, rm := range remotes {
			if strings.EqualFold(name, r) && rm.Project != "" && !slices.Contains(out, rm.Project) {
				out = append(out, rm.Project)
			}
		}
	}
	return out
}

// IndexOf is the index of a shelf, as it is now; empty when it has none.
func (b Brain) IndexOf(shelf string) string {
	folder, err := Folder(shelf)
	if err != nil {
		return ""
	}
	f, err := b.Store.BrainFile(folder + "/" + Index)
	if err != nil {
		return ""
	}
	return string(f.Content)
}
