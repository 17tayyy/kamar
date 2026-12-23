package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/strange"
)

// Candidate is something the user can attach to a message for Strange, and how it shows in the picker.
type Candidate struct {
	Kind  string     `json:"kind"`
	Ref   string     `json:"ref"`
	Title string     `json:"title"`
	Sub   string     `json:"sub,omitempty"`
	State string     `json:"state,omitempty"`
	URL   string     `json:"url,omitempty"`
	At    *time.Time `json:"at,omitempty"`
	// source is the repository a candidate belongs to, when its reference does not say.
	source string
	// project is the one an idea or an issue of kamar's own is of.
	project string
}

// repoOf is the repository a candidate belongs to, as its reference names it, or its source; empty for none.
func (c Candidate) repoOf() string {
	switch c.Kind {
	case "pull", "issue":
		name, _, _ := strings.Cut(c.Ref, "#")
		return name
	case "branch":
		name, _, _ := strings.Cut(c.Ref, ":")
		return name
	case "release":
		name, _, _ := strings.Cut(c.Ref, "@")
		return name
	}
	return c.source
}

// Source lists the things of one kind that can be attached, those that match q, and reads one for Strange.
type Source interface {
	List(ctx context.Context, q string) ([]Candidate, error)
	Read(ctx context.Context, ref string) (strange.Attached, error)
}

// inProject says whether a candidate belongs to a project: one of its repositories, by source, name or owner/name,
// or nothing in particular, such as a Linear issue. Without a project, everything does.
func (s *Server) inProject(ctx context.Context, project string) func(Candidate) bool {
	if project == "" || s.Config == nil {
		return func(Candidate) bool { return true }
	}
	names := map[string]bool{}
	for _, r := range s.Config.Get().ReposOf(project) {
		names[strings.ToLower(r.Source)] = true
		names[strings.ToLower(repo.Name(r.Source))] = true
		if s.Tools != nil {
			names[strings.ToLower(s.Tools.RepoOf(ctx, r.Source))] = true
		}
	}
	return func(c Candidate) bool {
		if c.project != "" {
			return c.project == project
		}
		name := c.repoOf()
		return name == "" || names[strings.ToLower(name)]
	}
}

// readier is a source that may have nothing to offer yet, such as issues before kamar has the key to read them.
type readier interface{ Ready() bool }

// kinds are the kinds of things to attach, in the order the picker shows them.
var kinds = []string{"pull", "task", kindOwn, "idea", "issue", "linear", "branch", "release"}

func (s *Server) sources() map[string]Source {
	all := map[string]Source{"pull": pulls{s}, "task": tasks{s}, "release": releases{s}, kindOwn: ownIssues{s}, "idea": ideas{s}}
	for k, src := range s.Sources {
		if r, ok := src.(readier); ok && !r.Ready() {
			continue
		}
		all[k] = src
	}
	return all
}

// candidates is the search over what a conversation can take: of one kind, or a few of each with kind "all".
func (s *Server) candidates(w http.ResponseWriter, r *http.Request) {
	kind, q := r.URL.Query().Get("kind"), strings.TrimSpace(r.URL.Query().Get("q"))
	keep := s.inProject(r.Context(), r.URL.Query().Get("project"))
	srcs := s.sources()
	out := struct {
		Kinds  []string          `json:"kinds"`
		Items  []Candidate       `json:"items"`
		Errors map[string]string `json:"errors,omitempty"`
	}{Kinds: []string{}, Items: []Candidate{}}
	type listed struct {
		items []Candidate
		err   error
	}
	got := make([]listed, len(kinds))
	var wg sync.WaitGroup
	for i, k := range kinds {
		if srcs[k] == nil {
			continue
		}
		out.Kinds = append(out.Kinds, k)
		if kind != "" && kind != "all" && kind != k {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
			defer cancel()
			items, err := srcs[k].List(ctx, q)
			got[i] = listed{items, err}
		}()
	}
	wg.Wait()
	limit := 60
	if kind == "" || kind == "all" {
		limit = 6
	}
	for i, k := range kinds {
		if got[i].err != nil {
			if out.Errors == nil {
				out.Errors = map[string]string{}
			}
			out.Errors[k] = got[i].err.Error()
			continue
		}
		var items []Candidate
		for _, c := range got[i].items {
			if keep(c) {
				items = append(items, c)
			}
		}
		out.Items = append(out.Items, items[:min(len(items), limit)]...)
	}
	reply(w, http.StatusOK, out)
}

type ref struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

// attach reads what the user attached, for Strange.
func (s *Server) attach(ctx context.Context, refs []ref) ([]strange.Attached, error) {
	srcs := s.sources()
	var out []strange.Attached
	for _, r := range refs {
		src := srcs[r.Kind]
		if src == nil {
			return nil, fmt.Errorf("kamar cannot attach a %q", r.Kind)
		}
		a, err := src.Read(ctx, r.Ref)
		if err != nil {
			return nil, fmt.Errorf("attaching %s: %w", r.Ref, err)
		}
		a.Kind, a.Ref = r.Kind, r.Ref
		out = append(out, a)
	}
	return out, nil
}

// matches reports whether every word of q is in one of the texts.
func matches(q string, texts ...string) bool {
	all := strings.ToLower(strings.Join(texts, " "))
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(all, w) {
			return false
		}
	}
	return true
}

// read runs one of the user's tools and returns what it gives back as JSON, for Strange to read.
func (s *Server) read(ctx context.Context, tool string, args map[string]any) (string, map[string]any, error) {
	raw, _ := json.Marshal(args)
	v, err := s.Tools.Call(ctx, tool, raw)
	if err != nil {
		return "", nil, err
	}
	text, err := json.Marshal(v)
	if err != nil {
		return "", nil, err
	}
	var fields map[string]any
	_ = json.Unmarshal(text, &fields)
	return string(text), fields, nil
}

type pulls struct{ s *Server }

func (p pulls) List(ctx context.Context, q string) ([]Candidate, error) {
	raw, _ := json.Marshal(map[string]any{"state": "all", "limit": 200})
	v, err := p.s.Tools.Call(ctx, "list_pulls", raw)
	if err != nil {
		return nil, err
	}
	data, _ := json.Marshal(v)
	var lines []struct {
		Pull, Title, Author, State, URL string
		Created                         time.Time
		Brief                           *struct{ Summary string }
	}
	if err := json.Unmarshal(data, &lines); err != nil {
		return nil, err
	}
	var out []Candidate
	for _, l := range lines {
		summary := ""
		if l.Brief != nil {
			summary = l.Brief.Summary
		}
		if matches(q, l.Pull, l.Title, l.Author, summary) {
			at := l.Created
			out = append(out, Candidate{Kind: "pull", Ref: l.Pull, Title: l.Title, Sub: l.Pull + " · " + l.Author, State: l.State, URL: l.URL, At: &at})
		}
	}
	return out, nil
}

func (p pulls) Read(ctx context.Context, ref string) (strange.Attached, error) {
	name, num, ok := strings.Cut(ref, "#")
	var n int
	if _, err := fmt.Sscanf(num, "%d", &n); !ok || err != nil {
		return strange.Attached{}, errors.New("a pull request is owner/name#number")
	}
	text, f, err := p.s.read(ctx, "get_pull", map[string]any{"repo": name, "number": n})
	title, _ := f["title"].(string)
	return strange.Attached{Title: title, Text: text}, err
}

type tasks struct{ s *Server }

func (t tasks) List(ctx context.Context, q string) ([]Candidate, error) {
	list, err := t.s.Store.List(300)
	if err != nil {
		return nil, err
	}
	var out []Candidate
	for _, x := range list {
		title, _, _ := strings.Cut(strings.TrimSpace(x.Text), "\n")
		if matches(q, x.ID, x.Text, x.IssueRef(), x.Source) {
			at := x.Created
			out = append(out, Candidate{Kind: "task", Ref: x.ID, Title: clip(title, 120), Sub: x.ID + " · " + repo.Name(x.Source), State: string(x.State), At: &at, source: x.Source})
		}
	}
	return out, nil
}

func (t tasks) Read(ctx context.Context, ref string) (strange.Attached, error) {
	text, f, err := t.s.read(ctx, "get_task", map[string]any{"id": ref})
	title, _ := f["task"].(string)
	return strange.Attached{Title: title, Text: text}, err
}

type releases struct{ s *Server }

func (r releases) List(_ context.Context, q string) ([]Candidate, error) {
	list, err := r.s.Store.Releases("", 60)
	if err != nil {
		return nil, err
	}
	var out []Candidate
	for _, x := range list {
		if matches(q, x.Name, x.Repo) {
			at := x.At
			out = append(out, Candidate{Kind: "release", Ref: x.Repo + "@" + x.Name, Title: x.Name, Sub: fmt.Sprintf("%s · %d PRs", x.Repo, len(x.Pulls)), At: &at})
		}
	}
	return out, nil
}

func (r releases) Read(ctx context.Context, ref string) (strange.Attached, error) {
	name, tag, ok := strings.Cut(ref, "@")
	if !ok {
		return strange.Attached{}, errors.New("a release is owner/name@tag")
	}
	raw, _ := json.Marshal(map[string]any{"repo": name, "limit": 200})
	v, err := r.s.Tools.Call(ctx, "list_releases", raw)
	if err != nil {
		return strange.Attached{}, err
	}
	data, _ := json.Marshal(v)
	var all []map[string]any
	_ = json.Unmarshal(data, &all)
	i := slices.IndexFunc(all, func(m map[string]any) bool { return m["name"] == tag })
	if i < 0 {
		return strange.Attached{}, fmt.Errorf("kamar knows no release %s", ref)
	}
	text, _ := json.Marshal(all[i])
	return strange.Attached{Title: tag, Text: string(text)}, nil
}
