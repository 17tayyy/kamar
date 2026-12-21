package watch

import (
	"context"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// overlapFiles is the most files an overlap names.
const overlapFiles = 10

// OverlapsOf are the other tasks at work and the open pull requests of a task's repository, called name on GitHub,
// that touch files it touches too: those it and they changed so far or, for a task that changed none yet, those its
// text names by their path.
func OverlapsOf(s *store.Store, name string, t store.Task) ([]factory.Overlap, error) {
	if t.ReportOnly {
		return nil, nil
	}
	open, err := s.Pulls(name, true, 1000)
	if err != nil {
		return nil, err
	}
	running, err := s.Running()
	if err != nil {
		return nil, err
	}
	pullOf := func(t store.Task) int {
		return slices.IndexFunc(open, func(p store.Pull) bool { return p.TaskID == t.ID || t.PRNumber != 0 && p.Pull.Number == t.PRNumber })
	}
	touched := func(t store.Task) ([]string, error) {
		var files []github.File
		if i := pullOf(t); i >= 0 {
			files = open[i].Files
		}
		return touchedBy(s, t, files)
	}
	mine, err := touched(t)
	if err != nil || len(mine) == 0 {
		return nil, err
	}
	var out []factory.Overlap
	add := func(o factory.Overlap, theirs []string) {
		for _, f := range mine {
			if slices.ContainsFunc(theirs, func(g string) bool { return sameFile(f, g) }) {
				o.Files = append(o.Files, f)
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
	for _, r := range running {
		if r.ID == t.ID || r.Source != t.Source || r.ReportOnly {
			continue
		}
		title, _, _ := strings.Cut(strings.TrimSpace(r.Text), "\n")
		o := factory.Overlap{Task: r.ID, Title: clip(title, 120)}
		if i := pullOf(r); i >= 0 {
			o.Pull = open[i].Pull.Number
			working[o.Pull] = true
		}
		theirs, err := touched(r)
		if err != nil {
			return nil, err
		}
		add(o, theirs)
	}
	own := pullOf(t)
	for i, p := range open {
		if i != own && !working[p.Pull.Number] {
			add(factory.Overlap{Pull: p.Pull.Number, Title: p.Pull.Title}, pathsOf(p.Files))
		}
	}
	return out, nil
}

// Overlapping is OverlapsOf for the task called id, as it is now.
func Overlapping(ctx context.Context, s *store.Store, id string) ([]factory.Overlap, error) {
	t, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	name := repo.Name(t.Source)
	if r, err := github.Upstream(ctx, t.Source); err == nil {
		name = r.String()
	}
	return OverlapsOf(s, name, t)
}

// touchedBy are the files a task changed so far, with those of its pull request, or those its text names while it
// changed none.
func touchedBy(s *store.Store, t store.Task, pull []github.File) ([]string, error) {
	files := pathsOf(pull)
	add := func(cs ...repo.Change) {
		for _, c := range cs {
			files = append(files, c.Path)
			if c.Previous != "" {
				files = append(files, c.Previous)
			}
		}
	}
	var r factory.Report
	if json.Unmarshal(t.Report, &r) == nil {
		add(r.Changes...)
	}
	if t.State == store.Running {
		data, _, err := s.LiveChangesOf(t.ID)
		if err != nil {
			return nil, err
		}
		var live repo.Live
		if json.Unmarshal(data, &live) == nil {
			for _, f := range live.Files {
				add(f.Change)
			}
		}
	}
	if len(files) == 0 {
		files = namedFiles(t.Text)
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

func pathsOf(files []github.File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Path)
		if f.Previous != "" {
			out = append(out, f.Previous)
		}
	}
	return out
}

var namedPath = regexp.MustCompile(`[\w.@~+-]*(?:/[\w.@+\[\]()-]+)+`)

// namedFiles are the files a text names by a path with a folder. A bare name could be many files, and a folder says
// little of what changes in it.
func namedFiles(text string) []string {
	var out []string
	for _, m := range namedPath.FindAllString(text, -1) {
		m = strings.TrimLeft(strings.TrimRight(m, ".)("), "./")
		if ext := path.Ext(m); strings.Contains(m, "/") && len(ext) > 1 {
			out = append(out, m)
		}
	}
	return out
}

// sameFile says whether two paths are of one file, when either may leave out the folders it starts with.
func sameFile(a, b string) bool {
	return a == b || strings.Contains(a, "/") && strings.HasSuffix(b, "/"+a) || strings.Contains(b, "/") && strings.HasSuffix(a, "/"+b)
}
