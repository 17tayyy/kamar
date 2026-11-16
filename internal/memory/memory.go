// Package memory is the user's brain inside kamar: notes in markdown with frontmatter, on shelves, the user's own
// (me) and one per project, each with its MEMORY.md index, kept by kamar's server with every version they had. The
// notes and their format are wong's, which kamar took in.
package memory

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/17tayyy/kamar/internal/memory/note"
	"github.com/17tayyy/kamar/internal/memory/secrets"
	"github.com/17tayyy/kamar/internal/store"
)

// Index is the name of each shelf's index.
const Index = "MEMORY.md"

var (
	stemRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	slugRE    = regexp.MustCompile(`[^a-z0-9._-]+`)
	projectRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
)

// Brain is the brain as kamar's store keeps it.
type Brain struct {
	Store *store.Store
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

// Notes are the notes of a shelf, or of all when shelf is empty, archived or not as asked, holding every word of
// query when one is given, the most recently changed first.
func (b Brain) Notes(shelf string, archived bool, query string) ([]Summary, error) {
	files, err := b.Store.BrainFiles()
	if err != nil {
		return nil, err
	}
	words := strings.Fields(fold(query))
	out := []Summary{}
	for _, f := range files {
		if !IsNote(f.Path) {
			continue
		}
		id, arch := ShelfOf(f.Path)
		if (shelf != "" && id != shelf) || arch != archived {
			continue
		}
		if len(words) > 0 {
			text := fold(string(f.Content) + " " + f.Path)
			if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
				continue
			}
		}
		out = append(out, summary(f))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, nil
}

// fold lowers text and drops its accents, so that a search finds a word however it is written.
func fold(s string) string {
	return accents.Replace(strings.ToLower(s))
}

var accents = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n", "à", "a", "è", "e", "ò", "o", "ç", "c")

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
	n, err := check(content)
	if err != nil {
		return "", err
	}
	sha, err := b.Store.PutBrain(p, content, base, machine, "edit")
	if err != nil {
		return sha, err
	}
	if _, archived := ShelfOf(p); !archived {
		err = b.index(p, machine, func(index string) string { return withIndexLine(index, path.Base(p), path.Base(p), n) })
	}
	return sha, err
}

// Create writes a new note on a shelf, named after its name, and adds it to the shelf's index.
func (b Brain) Create(shelf string, content []byte, machine string) (string, error) {
	folder, err := Folder(shelf)
	if err != nil {
		return "", err
	}
	n, err := check(content)
	if err != nil {
		return "", err
	}
	stem, err := Stem(n.Name)
	if err != nil {
		return "", err
	}
	p := folder + "/" + stem + ".md"
	if _, err := b.Store.BrainFile(p); err == nil {
		return "", fmt.Errorf("%s already exists: edit it instead", p)
	}
	if _, err := b.Store.PutBrain(p, content, "", machine, "write"); err != nil {
		return "", err
	}
	return p, b.index(p, machine, func(index string) string { return withIndexEntry(index, path.Base(p), n) })
}

// Archive moves a note to its shelf's archive, out of the index, or brings it back.
func (b Brain) Archive(p string, archive bool, machine string) (string, error) {
	f, err := b.Store.BrainFile(p)
	if err != nil {
		return "", err
	}
	shelf, archived := ShelfOf(p)
	if !IsNote(p) || archived == archive {
		return p, nil
	}
	folder, err := Folder(shelf)
	if err != nil {
		return "", err
	}
	dest := folder + "/archive/" + path.Base(p)
	if !archive {
		dest = folder + "/" + path.Base(p)
	}
	if _, err := b.Store.BrainFile(dest); err == nil {
		return "", fmt.Errorf("%s already exists", dest)
	}
	op := map[bool]string{true: "archive", false: "unarchive"}[archive]
	if _, err := b.Store.PutBrain(dest, f.Content, "", machine, op); err != nil {
		return "", err
	}
	if _, err := b.Store.PutBrain(p, nil, f.Sha, machine, op); err != nil {
		return "", err
	}
	file := path.Base(p)
	if archive {
		return dest, b.index(dest, machine, func(index string) string { return withoutIndexEntry(index, file) })
	}
	n, err := note.Parse(f.Content)
	if err != nil {
		return dest, nil
	}
	return dest, b.index(dest, machine, func(index string) string { return withIndexEntry(index, file, n) })
}

// Remove deletes a note and its line in the index; its versions stay, to bring it back.
func (b Brain) Remove(p, machine string) error {
	f, err := b.Store.BrainFile(p)
	if err != nil {
		return err
	}
	if !IsNote(p) {
		return fmt.Errorf("%s is not a note of the brain", p)
	}
	if _, err := b.Store.PutBrain(p, nil, f.Sha, machine, "remove"); err != nil {
		return err
	}
	return b.index(p, machine, func(index string) string { return withoutIndexEntry(index, path.Base(p)) })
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
	var content []byte
	if v.Sha != "" {
		content = v.Content
	}
	sha, err := b.Store.PutBrain(v.Path, content, now, machine, "restore")
	if err != nil || content == nil {
		return sha, err
	}
	if n, err := note.Parse(content); err == nil {
		if _, archived := ShelfOf(v.Path); !archived {
			err = b.index(v.Path, machine, func(index string) string { return withIndexLine(index, path.Base(v.Path), path.Base(v.Path), n) })
			return sha, err
		}
	}
	return sha, nil
}

// index changes the index of the shelf of the note at p.
func (b Brain) index(p, machine string, change func(string) string) error {
	shelf, _ := ShelfOf(p)
	folder, err := Folder(shelf)
	if err != nil {
		return err
	}
	ip := folder + "/" + Index
	for range 3 {
		old, base := "", ""
		if f, err := b.Store.BrainFile(ip); err == nil {
			old, base = string(f.Content), f.Sha
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		next := change(old)
		if next == old {
			return nil
		}
		_, err := b.Store.PutBrain(ip, []byte(next), base, machine, "index")
		if !errors.Is(err, store.ErrConflict) {
			return err
		}
	}
	return errors.New("the index changed while kamar wrote it: try again")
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
