package watch

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// overlapFiles is the most files an overlap names.
const overlapFiles = 10

// AtWork is the work going on: the tasks that run and, read as they are needed, the open pull requests of their
// repositories and the files each task touches.
type AtWork struct {
	store   *store.Store
	tasks   []store.Task
	open    map[string][]store.Pull
	touched map[string][]touched
	// root says, by repository and name, whether a file a text names with no folder is at the repository's root.
	root map[[2]string]bool
}

// touched is a file a task or a pull request touches: named says that only the task's text says so, where its path may
// leave out the first folders.
type touched struct {
	path  string
	named bool
}

// ReadAtWork reads the tasks that run now.
func ReadAtWork(s *store.Store) (*AtWork, error) {
	running, err := s.Running()
	return atWork(s, running), err
}

func atWork(s *store.Store, tasks []store.Task) *AtWork {
	return &AtWork{store: s, tasks: tasks, open: map[string][]store.Pull{}, touched: map[string][]touched{}, root: map[[2]string]bool{}}
}

// OverlapsOf is Overlaps with the work going on now.
func OverlapsOf(s *store.Store, name string, t store.Task) ([]factory.Overlap, error) {
	w, err := ReadAtWork(s)
	if err != nil {
		return nil, err
	}
	return w.Overlaps(name, t)
}

// OverlapsOpen is OverlapsOf with the open pull requests alone, each with the files it has on GitHub: what anyone who
// reads the repository there can see.
func OverlapsOpen(s *store.Store, name string, t store.Task) ([]factory.Overlap, error) {
	return atWork(s, nil).Overlaps(name, t)
}

// OverlapsAtStart is OverlapsOf for a task that starts now, with the tasks started before it that still wait in the
// queue.
func OverlapsAtStart(s *store.Store, name string, t store.Task) ([]factory.Overlap, error) {
	w, err := readStarted(s)
	if err != nil {
		return nil, err
	}
	return w.Overlaps(name, t)
}

// OverlapsInTurn is OverlapsAtStart for a task of the backlog that will start on its own, without the tasks that are in
// by then nor their pull requests.
func OverlapsInTurn(s *store.Store, name string, t store.Task) ([]factory.Overlap, error) {
	w, err := readStarted(s)
	if err != nil {
		return nil, err
	}
	open, err := w.pulls(name)
	if err != nil {
		return nil, err
	}
	before, err := inBefore(s, t)
	if err != nil {
		return nil, err
	}
	w.tasks = slices.DeleteFunc(w.tasks, func(r store.Task) bool {
		return slices.ContainsFunc(before, func(b store.Task) bool { return b.ID == r.ID })
	})
	w.open[name] = slices.DeleteFunc(slices.Clone(open), func(p store.Pull) bool {
		return slices.ContainsFunc(before, func(b store.Task) bool { return b.Source == t.Source && pullIsOf(p, b) })
	})
	return w.Overlaps(name, t)
}

// inBefore are the tasks that are in before t starts on its own: those it goes after and, while one of them is still in
// the backlog, those that one goes after in turn. One that started already waits for none.
func inBefore(s *store.Store, t store.Task) ([]store.Task, error) {
	var out []store.Task
	seen := map[string]bool{t.ID: true}
	for next := slices.Clone(t.After); len(next) > 0; {
		id := next[0]
		next = next[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		b, err := s.Get(id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, b)
		if b.State == store.Backlog {
			next = append(next, b.After...)
		}
	}
	return out, nil
}

// OverlapsAgain is OverlapsAtStart for a task that tries before again, which likely touches the files that one did. Its
// pull request counts as any other while it is open.
func OverlapsAgain(s *store.Store, name string, t, before store.Task) ([]factory.Overlap, error) {
	w, err := readStarted(s)
	if err != nil {
		return nil, err
	}
	open, err := w.pulls(name)
	if err != nil {
		return nil, err
	}
	mine, err := w.files(open, t)
	if err != nil {
		return nil, err
	}
	theirs, err := w.files(open, before)
	if err != nil {
		return nil, err
	}
	w.touched[t.ID] = tidy(slices.Concat(mine, theirs))
	return w.Overlaps(name, t)
}

// readStarted is ReadAtWork with the tasks in the queue.
func readStarted(s *store.Store) (*AtWork, error) {
	w, err := ReadAtWork(s)
	if err != nil {
		return nil, err
	}
	queued, err := s.Queued()
	w.tasks = append(w.tasks, queued...)
	return w, err
}

// pulls are the open pull requests of the repository called name on GitHub.
func (w *AtWork) pulls(name string) ([]store.Pull, error) {
	if open, ok := w.open[name]; ok {
		return open, nil
	}
	open, err := w.store.OpenPulls(name)
	if err == nil {
		w.open[name] = open
	}
	return open, err
}

// pullOf is the place of a task's pull request among the open ones, or -1.
func pullOf(open []store.Pull, t store.Task) int {
	return slices.IndexFunc(open, func(p store.Pull) bool { return pullIsOf(p, t) })
}

// pullIsOf says whether p, a pull request of a task's repository, is the task's.
func pullIsOf(p store.Pull, t store.Task) bool {
	return p.TaskID == t.ID || t.PRNumber != 0 && p.Pull.Number == t.PRNumber
}

// files are those a task touches, as touchedBy has them, with the open pull requests of its repository.
func (w *AtWork) files(open []store.Pull, t store.Task) ([]touched, error) {
	if files, ok := w.touched[t.ID]; ok {
		return files, nil
	}
	var pull []github.File
	if i := pullOf(open, t); i >= 0 {
		pull = open[i].Files
	}
	files, err := touchedBy(w.store, t, pull)
	if err == nil {
		w.touched[t.ID] = files
	}
	return files, err
}

// Overlaps are the other tasks at work and the open pull requests of a task's repository, called name on GitHub, that
// touch files it touches too: those it and they changed so far and, for a task that has not ended or that changed none,
// those its text names by their path.
func (w *AtWork) Overlaps(name string, t store.Task) ([]factory.Overlap, error) {
	if t.ReportOnly {
		return nil, nil
	}
	open, err := w.pulls(name)
	if err != nil {
		return nil, err
	}
	mine, err := w.files(open, t)
	if err != nil || len(mine) == 0 {
		return nil, err
	}
	var out []factory.Overlap
	add := func(o factory.Overlap, theirs []touched) {
		for _, f := range mine {
			if slices.ContainsFunc(theirs, func(g touched) bool { return f.is(g) && (!f.bare() || !g.bare() || w.atRoot(t.Source, f.path)) }) {
				o.Files = append(o.Files, f.path)
			}
		}
		if n := len(o.Files) - overlapFiles; n > 0 {
			o.Files, o.More = o.Files[:overlapFiles], n
		}
		if len(o.Files) > 0 {
			out = append(out, o)
		}
	}
	working := map[int]bool{}
	for _, r := range w.tasks {
		if r.ID == t.ID || r.Source != t.Source || r.ReportOnly {
			continue
		}
		title, _, _ := strings.Cut(strings.TrimSpace(r.Text), "\n")
		o := factory.Overlap{Task: r.ID, Title: clip(title, 120), Queued: r.State == store.Queued}
		if i := pullOf(open, r); i >= 0 {
			o.Pull = open[i].Pull.Number
			working[o.Pull] = true
		}
		theirs, err := w.files(open, r)
		if err != nil {
			return nil, err
		}
		add(o, theirs)
	}
	own := pullOf(open, t)
	for i, p := range open {
		if i != own && !working[p.Pull.Number] {
			add(factory.Overlap{Pull: p.Pull.Number, Title: p.Pull.Title}, pathsOf(p.Files))
		}
	}
	return out, nil
}

// atRoot says whether the repository at source has a file called name at its root, as kamar's clone of it has it: none
// when kamar has no clone here. Two texts may well say the same Node.js or store.Get, which are no files.
func (w *AtWork) atRoot(source, name string) bool {
	key := [2]string{source, name}
	is, ok := w.root[key]
	if !ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		is = repo.Clone{Dir: repo.CloneDir(w.store.Folder(), source)}.HasFile(ctx, name)
		w.root[key] = is
	}
	return is
}

// Overlapping is what of, such as OverlapsOf or OverlapsAtStart, gives for the task called id, as it is now.
func Overlapping(ctx context.Context, s *store.Store, id string, of func(*store.Store, string, store.Task) ([]factory.Overlap, error)) ([]factory.Overlap, error) {
	t, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	name := repo.Name(t.Source)
	if r, err := github.Upstream(ctx, t.Source); err == nil {
		name = r.String()
	}
	return of(s, name, t)
}

// touchedBy are the files a task changed so far, with those of its pull request, and those its text names, which it may
// still change: once it ended, only while it changed none.
func touchedBy(s *store.Store, t store.Task, pull []github.File) ([]touched, error) {
	files := pathsOf(pull)
	if t.Report == nil && t.State != store.Running {
		// A list gives it so, whatever it changed. One at work is read from what its run last said, below: the status,
		// which lists them all, reads no whole report.
		before, err := s.ReportFiles(t.ID)
		if err != nil {
			return nil, err
		}
		for _, f := range before {
			files = append(files, touched{path: f})
		}
	}
	// The report has the diffs too, which are not read.
	var r struct {
		Changes []struct{ Path, Previous string }
	}
	if json.Unmarshal(t.Report, &r) == nil {
		for _, c := range r.Changes {
			files = append(files, changed(c.Path, c.Previous)...)
		}
	}
	if t.State == store.Running {
		live, err := s.LiveFiles(t.ID)
		if err != nil {
			return nil, err
		}
		for _, f := range live {
			files = append(files, touched{path: f})
		}
	}
	if len(files) == 0 || t.State != store.NeedsHuman && !store.Ended(t.State) {
		for _, f := range namedFiles(t.Text) {
			files = append(files, touched{path: f, named: true})
		}
	}
	return tidy(files), nil
}

// tidy sorts files, each once, without those a text names that are one of the changed ones.
func tidy(files []touched) []touched {
	var out []touched
	for _, f := range files {
		if !f.named || !slices.ContainsFunc(files, func(g touched) bool { return !g.named && f.is(g) }) {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b touched) int { return strings.Compare(a.path, b.path) })
	return slices.Compact(out)
}

func pathsOf(files []github.File) []touched {
	var out []touched
	for _, f := range files {
		out = append(out, changed(f.Path, f.Previous)...)
	}
	return out
}

// changed is a changed file, with the path it had before if it was renamed.
func changed(now, before string) []touched {
	if before == "" {
		return []touched{{path: now}}
	}
	return []touched{{path: now}, {path: before}}
}

var namedPath = regexp.MustCompile(`[\w.@~+-]*(?:/[\w.@+\[\]()-]+)+|[\w@+-][\w.@+-]*\.[A-Za-z]\w*`)

// namedFiles are the files a text names, by their path or by a bare name, which is only that of a file at the root of
// the repository: elsewhere it could be many. A folder is left out, as it says little of what changes in it.
func namedFiles(text string) []string {
	var out []string
	for _, m := range namedPath.FindAllString(text, -1) {
		m = strings.TrimLeft(strings.TrimRight(m, ".)("), "./")
		if len(path.Ext(m)) > 1 {
			out = append(out, m)
		}
	}
	return out
}

// is says whether two are one file: by their whole paths when both changed, as two folders may have a file with the same
// path within.
func (f touched) is(g touched) bool {
	return f.path == g.path || (f.named || g.named) && sameFile(f.path, g.path)
}

// bare says whether a text names the file with no folder, as it also may a word that is no file.
func (f touched) bare() bool { return f.named && !strings.Contains(f.path, "/") }

// sameFile says whether two paths are of one file, when either may leave out the first folders of several.
func sameFile(a, b string) bool {
	return a == b || strings.Contains(a, "/") && strings.HasSuffix(b, "/"+a) || strings.Contains(b, "/") && strings.HasSuffix(a, "/"+b)
}
