package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/attach"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/intake"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
	"github.com/17tayyy/kamar/internal/watch"
)

// The sources of an issue: kamar itself, GitHub and Linear.
const (
	kindOwn    = store.KindOwn
	kindGitHub = store.KindGitHub
	kindLinear = store.KindLinear
)

// priorityLabel is what Linear calls a priority.
func priorityLabel(p int) string {
	return map[int]string{1: "Urgent", 2: "High", 3: "Medium", 4: "Low"}[p]
}

// ideaView is an idea whole.
type ideaView struct {
	ID      string          `json:"id"`
	Text    string          `json:"text"`
	Files   []store.Capture `json:"files"`
	Project string          `json:"project,omitempty"`
	// From is app or session, with the session's id.
	From    string          `json:"from"`
	Session string          `json:"session,omitempty"`
	State   store.IdeaState `json:"state"`
	// Issue is the reference of the one it became.
	Issue   string    `json:"issue,omitempty"`
	Created time.Time `json:"created"`
	Edited  time.Time `json:"edited"`
}

func viewOfIdea(i store.Idea) ideaView {
	return ideaView{ID: i.ID, Text: i.Text, Files: captures(i.Files), Project: i.Project, From: i.Origin, Session: i.Session, State: i.State, Issue: i.Issue,
		Created: i.Created, Edited: i.Edited}
}

func captures(files []store.Capture) []store.Capture {
	if files == nil {
		return []store.Capture{}
	}
	return files
}

// issueCard is an issue whole, of any source: what GitHub and Linear have of it with its comments or, for one of kamar's
// own, all kamar keeps.
type issueCard struct {
	issueView
	Comments []issueComment `json:"comments,omitempty"`
	Own      *ownCard       `json:"own,omitempty"`
}

type issueComment struct {
	Author string    `json:"author,omitempty"`
	Body   string    `json:"body"`
	At     time.Time `json:"at"`
}

type ownCard struct {
	// Text is what the user wrote.
	Text       string           `json:"text"`
	Files      []store.Capture  `json:"files"`
	Definition store.Definition `json:"definition"`
	Idea       *ideaView        `json:"idea,omitempty"`
	StartMode  store.Start      `json:"start_mode"`
	After      []boardRef       `json:"after"`
	Machine    string           `json:"machine"`
	// Position is its place in the order of what waits to start, from 0; none for one that does not wait.
	Position *int            `json:"position,omitempty"`
	Demoted  *store.Demotion `json:"demoted,omitempty"`
	Created  time.Time       `json:"created"`
	// ProjectLabels are those the issues of its project have, the most used first.
	ProjectLabels []string `json:"project_labels,omitempty"`
}

// labelsOf are the labels the issues of a project have, the most used first.
func (s *Server) labelsOf(project string) ([]string, error) {
	all, err := s.ownIssues()
	if err != nil {
		return nil, err
	}
	used := map[string]int{}
	for _, i := range all {
		if i.Project == project {
			for _, l := range i.Labels {
				used[l]++
			}
		}
	}
	return slices.SortedFunc(maps.Keys(used), func(a, b string) int {
		if used[a] != used[b] {
			return used[b] - used[a]
		}
		return strings.Compare(a, b)
	}), nil
}

// ownIssues are the issues of kamar's own, each with the project its repository is of now.
func (s *Server) ownIssues() ([]store.OwnIssue, error) {
	all, err := s.Store.OwnIssues()
	if err != nil || len(all) == 0 {
		return all, err
	}
	inProjects(s.Config.Get(), all)
	return all, nil
}

// inItsProject has an issue be of the project its repository is of now, which may have moved to another.
func (s *Server) inItsProject(i *store.OwnIssue) {
	if p := s.Config.Get().ProjectOf(i.Source); p != "" {
		i.Project = p
	}
}

func inProjects(cfg config.Config, all []store.OwnIssue) {
	projects := map[string]string{}
	for _, rp := range cfg.Repos {
		projects[rp.Source] = rp.InProject()
	}
	for k := range all {
		if p := projects[all[k].Source]; p != "" {
			all[k].Project = p
		}
	}
}

// FollowProjects has the ideas and issues follow a project that changed its name.
func (s *Server) FollowProjects() {
	projects := map[string][]string{}
	for _, rp := range s.Config.Get().Repos {
		projects[rp.InProject()] = append(projects[rp.InProject()], rp.Source)
	}
	if err := s.Store.FollowProjects(projects); err != nil {
		log.Printf("following the projects of the ideas and the issues: %v", err)
	}
}

func (s *Server) repoOf(ctx context.Context, source string) string {
	if source == "" {
		return ""
	}
	return s.Tools.RepoOf(ctx, source)
}

func (s *Server) ownView(ctx context.Context, i store.OwnIssue) issueView {
	v := issueView{Kind: kindOwn, Ref: i.Ref, Title: i.Title, Body: factory.IssueText(i, s.Config.Get().Strange.Language), State: string(i.State), Where: i.Project, Project: i.Project,
		Labels: i.Labels, Priority: i.Priority, PriorityLabel: priorityLabel(i.Priority), Updated: i.Edited, Repo: s.repoOf(ctx, i.Source)}
	if i.Task != "" && i.State != store.IssueOpen {
		if t, err := s.Store.Glance(i.Task); err == nil {
			v.Task = &issueTask{ID: t.ID, State: t.State}
		}
	}
	return v
}

// inLinear is why a project has no ideas nor issues in kamar: they are in its team of Linear.
type inLinear struct{ project, team string }

func (e inLinear) Error() string {
	return fmt.Sprintf("the ideas and the issues of %s go in Linear, in its team %s, not in kamar", e.project, e.team)
}

// Keeps says why kamar keeps no ideas nor issues of a project, such as one whose issues are in Linear, or nothing when it does.
func (s *Server) Keeps(project string) error {
	if project == "" {
		return nil
	}
	repos := s.Config.Get().ReposOf(project)
	if len(repos) == 0 {
		return fmt.Errorf("%w: %q", errNoProject, project)
	}
	for _, rp := range repos {
		if t := rp.LinearTeam(); t != "" {
			return inLinear{project, strings.ToUpper(t)}
		}
	}
	return nil
}

// ownRepo is the source of the repository of the project the apps call name, or with only the end of it when no other ends
// so; with no name, that of its only one, or none
// for the user to say later.
func (s *Server) ownRepo(ctx context.Context, project, name string) (string, error) {
	repos := s.Config.Get().ReposOf(project)
	if name == "" {
		if len(repos) == 1 {
			return repos[0].Source, nil
		}
		return "", nil
	}
	var short []string
	for _, rp := range repos {
		if rp.Source == name || strings.EqualFold(s.repoOf(ctx, rp.Source), name) || strings.EqualFold(repoName(ctx, rp.Source), name) {
			return rp.Source, nil
		}
		if strings.EqualFold(repo.Name(rp.Source), name) {
			short = append(short, rp.Source)
		}
	}
	switch len(short) {
	case 0:
		return "", fmt.Errorf("%s is no repository of the project %s", name, project)
	case 1:
		return short[0], nil
	}
	return "", fmt.Errorf("%s is more than one repository of the project %s: say it as owner/name", name, project)
}

// ownFail answers why an idea or an issue could not be kept or changed.
func ownFail(w http.ResponseWriter, err error) {
	var l inLinear
	switch {
	case errors.As(err, &l):
		reply(w, http.StatusConflict, map[string]string{"error": err.Error(), "goes_in": kindLinear, "team": l.team})
	case errors.Is(err, store.ErrNoIdea), errors.Is(err, store.ErrNoIssue):
		fail(w, http.StatusNotFound, err)
	case errors.Is(err, store.ErrState):
		fail(w, http.StatusConflict, err)
	default:
		fail(w, http.StatusBadRequest, err)
	}
}

// capturesLimit is the most the captures of an idea or an issue may take in all.
const capturesLimit = 20 << 20

// keepCaptures checks the files sent, along with those had, and keeps them.
func (s *Server) keepCaptures(had []store.Capture, files []attach.Attachment) ([]store.Capture, error) {
	total := 0
	for _, c := range had {
		total += c.Size
	}
	for _, f := range files {
		total += len(f.Data)
	}
	if total > capturesLimit {
		return nil, attach.TooBig{Limit: capturesLimit}
	}
	if err := attach.Check(files, capturesLimit); err != nil {
		return nil, err
	}
	kept, err := attach.Keep(store.CapturesDir(s.Data), files)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(had)
	for _, f := range kept {
		out = append(out, store.Capture{ID: f.ID, Name: f.Name, Type: f.Type, Size: f.Size})
	}
	return out, nil
}

// dropCaptures takes away those of files that nothing has any more.
func (s *Server) dropCaptures(files []store.Capture) {
	for _, c := range files {
		if used, err := s.Store.CaptureUsed(c.ID); err != nil || used {
			continue
		}
		if err := os.Remove(filepath.Join(store.CapturesDir(s.Data), filepath.Base(c.ID))); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("removing the capture %s: %v", c.ID, err)
		}
	}
}

// kept are those of files whose ids are in ids; all of them when ids says nothing.
func kept(files []store.Capture, ids *[]string) []store.Capture {
	if ids == nil {
		return files
	}
	var out []store.Capture
	for _, c := range files {
		if slices.Contains(*ids, c.ID) {
			out = append(out, c)
		}
	}
	return out
}

func (s *Server) capture(w http.ResponseWriter, r *http.Request) {
	serveKept(w, r, store.CapturesDir(s.Data), r.PathValue("file"), errors.New("no such capture"))
}

// workCapture gives a computer a capture of a task it runs.
func (s *Server) workCapture(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	id := r.PathValue("file")
	if !slices.ContainsFunc(t.Files, func(c store.Capture) bool { return c.ID == id }) {
		fail(w, http.StatusNotFound, fmt.Errorf("task %s has no such capture", t.ID))
		return
	}
	f, err := os.Open(filepath.Join(store.CapturesDir(s.Data), filepath.Base(id)))
	if err != nil {
		fail(w, http.StatusNotFound, fmt.Errorf("the capture %s is gone", id))
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = io.Copy(w, f)
}

func (s *Server) listIdeas(w http.ResponseWriter, r *http.Request) {
	all, err := s.Ideas(r.URL.Query().Get("all") == "1")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	project := r.URL.Query().Get("project")
	out := []ideaView{}
	for _, i := range all {
		if project == "" || i.Project == project {
			out = append(out, viewOfIdea(i))
		}
	}
	reply(w, http.StatusOK, map[string]any{"ideas": out})
}

func (s *Server) giveIdea(w http.ResponseWriter, id string) {
	i, err := s.Store.GetIdea(id)
	if err != nil {
		ownFail(w, err)
		return
	}
	reply(w, http.StatusOK, viewOfIdea(i))
}

func (s *Server) oneIdea(w http.ResponseWriter, r *http.Request) { s.giveIdea(w, r.PathValue("id")) }

func (s *Server) addIdea(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text    string              `json:"text"`
		Project string              `json:"project"`
		Session string              `json:"session"`
		Files   []attach.Attachment `json:"files"`
	}
	if err := attach.Read(w, r, &in, capturesLimit); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	i := store.Idea{Text: in.Text, Project: in.Project, Session: in.Session, Origin: store.FromApp}
	if in.Session != "" {
		i.Origin = store.FromSession
	}
	i, err := s.AddIdea(i, in.Files)
	if err != nil {
		ownFail(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	s.giveIdea(w, i.ID)
}

// AddIdea notes an idea down with its captures.
func (s *Server) AddIdea(i store.Idea, captures []attach.Attachment) (store.Idea, error) {
	if err := s.Keeps(i.Project); err != nil {
		return i, err
	}
	files, err := s.keepCaptures(nil, captures)
	if err != nil {
		return i, err
	}
	s.FollowProjects()
	i.Text, i.Files = strings.TrimSpace(i.Text), files
	if i, err = s.Store.AddIdea(i); err == nil {
		err = s.know(i.Project)
	}
	if err != nil {
		s.dropCaptures(files)
	}
	return i, err
}

// Ideas are the open ideas in their order, or all of them, whatever became of each.
func (s *Server) Ideas(all bool) ([]store.Idea, error) {
	s.FollowProjects()
	if all {
		return s.Store.Ideas()
	}
	return s.Store.OpenIdeas()
}

// know notes the repositories of a project, for its ideas and issues to follow it when its name changes.
func (s *Server) know(project string) error {
	var sources []string
	for _, rp := range s.Config.Get().ReposOf(project) {
		sources = append(sources, rp.Source)
	}
	return s.Store.KnowProject(project, sources)
}

func (s *Server) editIdea(w http.ResponseWriter, r *http.Request) {
	var in mcp.IdeaChange
	if err := attach.Read(w, r, &in, capturesLimit); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	i, err := s.EditIdea(r.PathValue("id"), in)
	if err != nil {
		ownFail(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	s.giveIdea(w, i.ID)
}

// EditIdea changes what in says of an open idea.
func (s *Server) EditIdea(id string, in mcp.IdeaChange) (store.Idea, error) {
	s.FollowProjects()
	i, err := s.Store.GetIdea(id)
	if err != nil {
		return i, err
	}
	if in.Text != nil {
		i.Text = strings.TrimSpace(*in.Text)
	}
	if in.Project != nil {
		if err := s.Keeps(*in.Project); err != nil {
			return i, err
		}
		i.Project = *in.Project
	}
	files, err := s.keepCaptures(kept(i.Files, in.Keep), in.Files)
	if err != nil {
		return i, err
	}
	if err = s.Store.EditIdea(i.ID, i.Text, files, i.Project); err == nil {
		err = s.know(i.Project)
	}
	s.dropCaptures(append(files, i.Files...))
	if err != nil {
		return i, err
	}
	return s.Store.GetIdea(i.ID)
}

// changeIdea does something to the idea of the request and gives it back.
func (s *Server) changeIdea(w http.ResponseWriter, r *http.Request, do func(i store.Idea) error) {
	i, err := s.Store.GetIdea(r.PathValue("id"))
	if err == nil {
		err = do(i)
	}
	if err != nil {
		ownFail(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	s.giveIdea(w, i.ID)
}

func (s *Server) dropIdea(w http.ResponseWriter, r *http.Request) {
	s.changeIdea(w, r, func(i store.Idea) error { return s.Store.DropIdea(i.ID) })
}

func (s *Server) restoreIdea(w http.ResponseWriter, r *http.Request) {
	s.changeIdea(w, r, func(i store.Idea) error { return s.Store.RestoreIdea(i.ID) })
}

func (s *Server) orderIdea(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Position *int `json:"position"`
	}
	if err := read(r, &in); err != nil || in.Position == nil {
		fail(w, http.StatusBadRequest, errors.New("say its position among the open ideas, from 0"))
		return
	}
	s.changeIdea(w, r, func(i store.Idea) error { return s.Store.MoveIdea(i.ID, *in.Position) })
}

// into puts what the request says in i, with the files it sends kept.
func (s *Server) into(ctx context.Context, in mcp.IssueChange, i store.OwnIssue) (store.OwnIssue, error) {
	if in.Title != nil {
		i.Title = *in.Title
	}
	if in.Text != nil {
		i.Text = strings.TrimSpace(*in.Text)
	}
	name := i.Source
	if in.Project != nil && *in.Project != i.Project {
		i.Project, name = *in.Project, ""
	}
	if i.Project == "" {
		return i, errors.New("an issue is of a project: say which")
	}
	if err := s.Keeps(i.Project); err != nil {
		return i, err
	}
	if in.Repo != nil {
		name = *in.Repo
	}
	var err error
	if in.Repo != nil || name == "" {
		if i.Source, err = s.ownRepo(ctx, i.Project, name); err != nil {
			return i, err
		}
	}
	if in.Priority != nil {
		i.Priority = *in.Priority
	}
	if in.Labels != nil {
		i.Labels = *in.Labels
	}
	if in.Definition != nil {
		i.Definition = *in.Definition
	}
	if in.StartMode != nil {
		if i.Start, err = store.ParseStart(*in.StartMode); err != nil {
			return i, err
		}
	}
	if in.After != nil {
		i.After = *in.After
	}
	if in.Machine != nil {
		if i.Machine, i.Placed = "", *in.Machine != ""; i.Placed {
			if i.Machine, err = s.Tools.Machine(*in.Machine); err != nil {
				return i, err
			}
			if i.Source != "" {
				if i.Machine, err = s.Store.PlaceFor(i.Machine, true, i.Source); err != nil {
					return i, err
				}
			}
		}
	}
	i.Files, err = s.keepCaptures(kept(i.Files, in.Keep), in.Files)
	return i, err
}

// taken are the keys of the teams of Linear kamar knows, which no issue of its own is called by.
func (s *Server) taken(ctx context.Context) []string {
	cfg := s.Config.Get()
	teams := linearTeams(cfg)
	if had, err := s.Store.TeamsOfTasks(); err == nil {
		teams = append(teams, had...)
	}
	for _, i := range s.linearRead(ctx, cfg) {
		teams = append(teams, i.Team, strings.SplitN(i.Identifier, "-", 2)[0])
	}
	for k := range teams {
		teams[k] = strings.ToUpper(teams[k])
	}
	return teams
}

// linearRead are the issues of Linear as kamar last read them, without asking it.
func (s *Server) linearRead(ctx context.Context, cfg config.Config) []linear.Issue {
	c, ok, err := s.Store.Cached(linearKey(cfg))
	if err != nil || !ok {
		return nil
	}
	var issues []linear.Issue
	_ = json.Unmarshal(c.Value, &issues)
	return issues
}

// ranks are the priorities in Linear of the tasks of the backlog, by their ids, as kamar last read them.
func (s *Server) ranks(ctx context.Context) map[string]int {
	by := map[string]int{}
	for _, i := range s.linearRead(ctx, s.Config.Get()) {
		by[strings.ToLower(i.Identifier)] = i.Priority
	}
	if len(by) == 0 {
		return nil
	}
	out := map[string]int{}
	tasks, _ := s.Store.Backlog()
	for _, t := range tasks {
		if t.Issue != "" {
			out[t.ID] = by[strings.ToLower(t.Issue)]
		}
	}
	return out
}

// makeIssue makes i an issue with what in says of it.
func (s *Server) makeIssue(ctx context.Context, in mcp.IssueChange, i store.OwnIssue) (store.OwnIssue, error) {
	had := i.Files
	i, err := s.into(ctx, in, i)
	if err != nil {
		return i, err
	}
	files := i.Files
	if i, err = s.Store.AddOwnIssue(i, s.taken(ctx), s.ranks(ctx)); err != nil {
		s.dropCaptures(slices.DeleteFunc(slices.Clone(files), func(c store.Capture) bool { return slices.Contains(had, c) }))
		return i, err
	}
	return i, s.know(i.Project)
}

// AddIssue keeps an issue of kamar's own; with idea, made of that idea, with its text and captures, and called as its first
// line unless in says.
func (s *Server) AddIssue(ctx context.Context, idea string, in mcp.IssueChange) (store.OwnIssue, error) {
	s.FollowProjects()
	if idea == "" {
		return s.makeIssue(ctx, in, store.OwnIssue{})
	}
	i, err := s.Store.GetIdea(idea)
	if err != nil {
		return store.OwnIssue{}, err
	}
	if i.Project == "" && (in.Project == nil || *in.Project == "") {
		return store.OwnIssue{}, fmt.Errorf("%w: the idea has no project, and an issue needs one: give it one first", store.ErrState)
	}
	return s.makeIssue(ctx, in, store.OwnIssue{Title: firstLine(i.Text, 120), Text: i.Text, Files: i.Files, Project: i.Project, Idea: i.ID})
}

func (s *Server) addIssue(w http.ResponseWriter, r *http.Request) { s.keepIssue(w, r, "") }

func (s *Server) ideaToIssue(w http.ResponseWriter, r *http.Request) {
	s.keepIssue(w, r, r.PathValue("id"))
}

func (s *Server) keepIssue(w http.ResponseWriter, r *http.Request, idea string) {
	var in mcp.IssueChange
	if err := attach.Read(w, r, &in, capturesLimit); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	i, err := s.AddIssue(r.Context(), idea, in)
	if err != nil {
		ownFail(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	s.giveIssue(w, r, i.Ref)
}

func (s *Server) editIssue(w http.ResponseWriter, r *http.Request) {
	var in mcp.IssueChange
	if err := attach.Read(w, r, &in, capturesLimit); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	i, err := s.EditIssue(r.Context(), r.PathValue("ref"), in)
	if err != nil {
		ownFail(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	s.giveIssue(w, r, i.Ref)
}

// EditIssue changes what in says of an open issue of kamar's own.
func (s *Server) EditIssue(ctx context.Context, ref string, in mcp.IssueChange) (store.OwnIssue, error) {
	s.FollowProjects()
	was, err := s.Store.GetOwnIssue(ref)
	if err != nil {
		return was, err
	}
	s.inItsProject(&was)
	i, err := s.into(ctx, in, was)
	if err != nil {
		return i, err
	}
	if err = s.Store.EditOwnIssue(i); err == nil {
		err = s.know(i.Project)
	}
	s.dropCaptures(append(i.Files, was.Files...))
	return i, err
}

// changeIssue does something to the issue of the request and gives it back.
func (s *Server) changeIssue(w http.ResponseWriter, r *http.Request, do func(ref string) error) {
	ref := r.PathValue("ref")
	if err := do(ref); err != nil {
		ownFail(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	s.giveIssue(w, r, ref)
}

func (s *Server) dropIssue(w http.ResponseWriter, r *http.Request) {
	s.changeIssue(w, r, s.Store.DropOwnIssue)
}

func (s *Server) restoreIssue(w http.ResponseWriter, r *http.Request) {
	s.changeIssue(w, r, func(ref string) error { return s.Store.RestoreOwnIssue(ref, s.ranks(r.Context())) })
}

// orderIssues moves a task of the backlog, by its id, or an open issue of kamar's own in the one order of both.
func (s *Server) orderIssues(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Item     string `json:"item"`
		Position *int   `json:"position"`
	}
	if err := read(r, &in); err != nil || in.Item == "" || in.Position == nil {
		fail(w, http.StatusBadRequest, errors.New("say in item the task or the issue to move, and in position its place among those that wait, from 0"))
		return
	}
	if err := s.Store.Move(in.Item, *in.Position); err != nil {
		ownFail(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"item": in.Item, "position": *in.Position})
}

func (s *Server) startIssue(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Repo    string  `json:"repo"`
		Machine *string `json:"machine"`
	}
	if err := read(r, &in); err != nil && r.ContentLength != 0 {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.startOwn(w, r, r.PathValue("ref"), in.Repo, in.Machine)
}

// startOwn has an issue of kamar's own carried out, on the computer the user picked, or its own.
func (s *Server) startOwn(w http.ResponseWriter, r *http.Request, ref, name string, on *string) {
	t, overlaps, err := s.StartIssue(r.Context(), ref, name, on)
	if err != nil && t.ID == "" {
		ownFail(w, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	out := map[string]any{"id": t.ID, "state": t.State, "issue": t.OwnIssue}
	sayOverlaps(out, overlaps, err)
	reply(w, http.StatusOK, out)
}

// StartIssue makes the task that carries an open issue of kamar's own out, in the repository of its project called name, or
// its own, on the computer on names, or its own. It gives the other work on the files the task is to touch; an error with a task is only of reading that.
func (s *Server) StartIssue(ctx context.Context, ref, name string, on *string) (store.Task, []factory.Overlap, error) {
	s.FollowProjects()
	i, err := s.Store.GetOwnIssue(ref)
	if err != nil {
		return store.Task{}, nil, err
	}
	s.inItsProject(&i)
	if name != "" {
		source, err := s.ownRepo(ctx, i.Project, name)
		if err != nil {
			return store.Task{}, nil, err
		}
		if source != i.Source {
			i.Source = source
			if err := s.Store.EditOwnIssue(i); err != nil {
				return store.Task{}, nil, err
			}
			if i, err = s.Store.GetOwnIssue(ref); err != nil {
				return store.Task{}, nil, err
			}
		}
	}
	t, err := s.IssueTask(i)
	if err == nil && on != nil {
		t.Machine, t.Placed = "", true
		if t.Machine, err = s.Tools.Machine(*on); err == nil {
			t.Machine, err = s.Store.PlaceFor(t.Machine, true, i.Source)
		}
	}
	if err != nil {
		return store.Task{}, nil, err
	}
	if t, err = s.Store.StartOwnIssue(i, t); err != nil {
		return store.Task{}, nil, err
	}
	overlaps, err := watch.OverlapsAtStart(s.Store, repoName(ctx, t.Source), t)
	return t, overlaps, err
}

// HasRepo says whether a repository, by its source, is one of kamar's.
func (s *Server) HasRepo(source string) bool {
	return slices.ContainsFunc(s.Config.Get().Repos, func(rp config.Repo) bool { return rp.Source == source })
}

// IssueTask is the task that carries an issue of kamar's own out, as kamar.yaml has its repository now: with a pull
// request when kamar has GitHub.
func (s *Server) IssueTask(i store.OwnIssue) (store.Task, error) {
	if i.Source == "" {
		return store.Task{}, fmt.Errorf("%w: say first which repository %s is for", store.ErrState, i.Ref)
	}
	cfg := s.Config.Get()
	at := slices.IndexFunc(cfg.Repos, func(rp config.Repo) bool { return rp.Source == i.Source })
	if at < 0 {
		return store.Task{}, fmt.Errorf("%w: kamar no longer has the repository of %s", store.ErrState, i.Ref)
	}
	rp := cfg.Repos[at]
	t := store.Task{Source: rp.Source, Base: rp.Base, Text: factory.IssueTask(i, cfg.Strange.Language), Gates: gates.Parse(rp.Gates), Machine: i.Machine, Placed: true,
		WantsPR: s.Tools == nil || s.Tools.GitHub == nil || s.Tools.GitHub()}
	if !i.Placed {
		t.Machine = s.Store.HomeOf(cfg.Machine, rp.Source)
	}
	return t, nil
}

// oneIssue gives an issue of any source whole, in one request. The reference of one of kamar's own reads like one of
// Linear's: kind says which, and without it kamar's own goes first.
func (s *Server) oneIssue(w http.ResponseWriter, r *http.Request) {
	ref, kind := strings.TrimSpace(r.URL.Query().Get("ref")), r.URL.Query().Get("kind")
	if kind == kindOwn || kind == "" && s.Store.IsOwn(ref) {
		s.giveIssue(w, r, ref)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var c issueCard
	var err error
	switch {
	case kind != kindLinear && strings.Contains(ref, "#"):
		c, err = s.gitHubCard(ctx, ref)
	case kind != kindGitHub && linearIdentifier.MatchString(ref):
		c, err = s.linearCard(ctx, ref)
	default:
		fail(w, http.StatusBadRequest, errors.New("say which issue in ref: BLO-12 of kamar's own, owner/name#123 on GitHub, or ENG-123 in Linear"))
		return
	}
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	if t, ok, err := s.Store.ForIssue(c.Ref); err == nil && ok {
		c.Task = &issueTask{ID: t.ID, State: t.State}
	}
	reply(w, http.StatusOK, c)
}

// gitHubIssue is an issue of a repository of kamar's on GitHub, with the client that reads more of it.
type gitHubIssue struct {
	of     config.Repo
	repo   github.Repo
	client github.Client
	issue  github.Issue
}

// gitHubIssue reads an issue of GitHub by its reference.
func (s *Server) gitHubIssue(ctx context.Context, ref string) (gitHubIssue, error) {
	name, num, _ := strings.Cut(ref, "#")
	n, err := strconv.Atoi(num)
	g, ok := s.Sources["issue"].(*GitHubIssues)
	if err != nil || !ok {
		return gitHubIssue{}, errors.New("an issue on GitHub is owner/name#123, and kamar needs GitHub connected to read it")
	}
	for _, rp := range s.Config.Get().Repos {
		gr, c, err := g.Access(ctx, rp.Source)
		if err != nil || !strings.EqualFold(gr.String(), name) {
			continue
		}
		i, err := c.Issue(ctx, gr, n)
		return gitHubIssue{of: rp, repo: gr, client: c, issue: i}, err
	}
	return gitHubIssue{}, fmt.Errorf("%s is not one of kamar's repositories", name)
}

func (s *Server) gitHubCard(ctx context.Context, ref string) (issueCard, error) {
	on, err := s.gitHubIssue(ctx, ref)
	if err != nil {
		return issueCard{}, err
	}
	i, gr := on.issue, on.repo
	out := issueCard{issueView: issueView{Kind: kindGitHub, Ref: fmt.Sprintf("%s#%d", gr, i.Number), Title: i.Title, Body: i.Body, State: i.State, URL: i.URL, Where: gr.String(),
		Project: on.of.InProject(), Creator: i.Author, Assignee: strings.Join(i.Assignees, ", "), Labels: i.Labels, Updated: i.Updated, Repo: gr.String()}}
	if i.Comments > 0 {
		said, err := on.client.IssueComments(ctx, gr, i.Number, 100)
		if err != nil {
			return out, err
		}
		for _, x := range said {
			out.Comments = append(out.Comments, issueComment{x.Author, x.Body, x.At})
		}
	}
	return out, nil
}

// LinearText is the title and description of an issue of Linear that a repository of the project of kamar's called
// project takes. Both are empty when there is no such issue, and the error says why kamar does not give one there may be:
// Linear did not answer, or it is of another project.
func (s *Server) LinearText(ctx context.Context, project, ref string) (string, error) {
	repos := s.Config.Get().Repos
	if l, ok := s.Sources["linear"].(LinearIssues); !ok || !l.Ready() {
		if slices.ContainsFunc(repos, func(rp config.Repo) bool { return rp.InProject() == project && rp.LinearTeam() != "" }) {
			return "", errNoLinear
		}
		return "", nil
	}
	_, i, err := s.linearIssue(ctx, ref)
	switch {
	case errors.Is(err, linear.ErrNotFound):
		return "", nil
	case err != nil:
		return "", err
	}
	// Several projects may share a team: it is of each that has a repository to take it, and not only of the one its task
	// would go to. The only repository there is takes any, as on the board, unless it says whose issues are its own.
	if !slices.ContainsFunc(repos, func(rp config.Repo) bool {
		return rp.InProject() == project && (intake.Takes(rp, i) || len(repos) == 1 && rp.LinearTeam() == "")
	}) {
		return "", fmt.Errorf("%s is not of the project %s", ref, project)
	}
	return i.Identifier + " " + i.Title + "\n\n" + i.Description, nil
}

var errNoLinear = errors.New("connect Linear in kamar's settings first")

// linearIssue reads an issue of Linear by its reference, and gives the client that reads more of it.
func (s *Server) linearIssue(ctx context.Context, ref string) (linear.Client, linear.Issue, error) {
	l, ok := s.Sources["linear"].(LinearIssues)
	if !ok || !l.Ready() {
		return linear.Client{}, linear.Issue{}, errNoLinear
	}
	c, err := l.client()
	if err != nil {
		return c, linear.Issue{}, err
	}
	i, err := c.Issue(ctx, ref)
	if err == nil && !strings.EqualFold(i.Identifier, ref) {
		err = fmt.Errorf("Linear did not give the issue %s", ref)
	}
	return c, i, err
}

func (s *Server) linearCard(ctx context.Context, ref string) (issueCard, error) {
	c, i, err := s.linearIssue(ctx, ref)
	if err != nil {
		return issueCard{}, err
	}
	cfg := s.Config.Get()
	v := linearView(i, cfg)
	// Its project is kamar's, as its card says on the board, and not the one it has in Linear.
	v.Body, v.Project = i.Description, ""
	if rp := s.linearRepo(i, cfg.Repos); rp != nil {
		v.Repo, v.Project = repoName(ctx, rp.Source), rp.InProject()
	}
	out := issueCard{issueView: v}
	said, err := c.Comments(ctx, i.Identifier, 100)
	if err != nil {
		return out, err
	}
	for _, x := range said {
		out.Comments = append(out.Comments, issueComment{x.Author, x.Body, x.At})
	}
	return out, nil
}

// giveIssue gives an issue of kamar's own whole.
func (s *Server) giveIssue(w http.ResponseWriter, r *http.Request, ref string) {
	c, err := s.ownCardOf(r.Context(), ref)
	switch {
	case errors.Is(err, store.ErrNoIssue):
		ownFail(w, err)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		reply(w, http.StatusOK, c)
	}
}

// Issue is an issue of kamar's own whole.
func (s *Server) Issue(ctx context.Context, ref string) (any, error) { return s.ownCardOf(ctx, ref) }

func (s *Server) ownCardOf(ctx context.Context, ref string) (issueCard, error) {
	s.FollowProjects()
	i, err := s.Store.GetOwnIssue(ref)
	if err != nil {
		return issueCard{}, err
	}
	s.inItsProject(&i)
	own := ownCard{Text: i.Text, Files: captures(i.Files), Definition: i.Definition, StartMode: i.Start, After: []boardRef{}, Demoted: i.Demoted, Created: i.Created}
	if i.Placed {
		own.Machine = store.MachineKey(i.Machine)
	}
	for _, a := range i.After {
		if ref, ok := store.OwnRef(a); ok {
			before, _ := s.Store.GetOwnIssue(ref)
			own.After = append(own.After, boardRef{Issue: ref, Title: before.Title})
			continue
		}
		t, _ := s.Store.Glance(a)
		own.After = append(own.After, boardRef{Task: a, Title: firstLine(t.Text, 120)})
	}
	if own.ProjectLabels, err = s.labelsOf(i.Project); err != nil {
		return issueCard{}, err
	}
	if i.Idea != "" {
		if idea, err := s.Store.GetIdea(i.Idea); err == nil {
			v := viewOfIdea(idea)
			own.Idea = &v
		}
	}
	if i.State == store.IssueOpen {
		at, err := s.Store.PlaceOf(i.Ref)
		if err != nil {
			return issueCard{}, err
		}
		own.Position = &at
	}
	return issueCard{issueView: s.ownView(ctx, i), Own: &own}, nil
}

// ownIssues and ideas are those kept in kamar as the user searches them, the dropped ones too, which their state says.
type ownIssues struct{ s *Server }

func (o ownIssues) List(ctx context.Context, q string) ([]Candidate, error) {
	all, err := o.s.ownIssues()
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(all, func(a, b store.OwnIssue) int { return b.Edited.Compare(a.Edited) })
	var out []Candidate
	for _, i := range all {
		if text := factory.IssueText(i, ""); matches(q, i.Ref, i.Title, i.Text, text, strings.Join(i.Labels, " ")) {
			at := i.Created
			out = append(out, Candidate{Kind: kindOwn, Ref: i.Ref, Title: i.Title, Sub: i.Ref + " · " + i.Project, State: string(i.State), At: &at, project: i.Project})
		}
	}
	return out, nil
}

func (o ownIssues) Read(ctx context.Context, ref string) (strange.Attached, error) {
	i, err := o.s.Store.GetOwnIssue(ref)
	if err != nil {
		return strange.Attached{}, err
	}
	head := fmt.Sprintf("Issue %s, kept in kamar (%s, project %s): %s", i.Ref, i.State, i.Project, i.Title)
	return strange.Attached{Title: i.Title, Text: discussion(head, factory.IssueText(i, o.s.Config.Get().Strange.Language), nil)}, nil
}

type ideas struct{ s *Server }

func (o ideas) List(ctx context.Context, q string) ([]Candidate, error) {
	all, err := o.s.Store.Ideas()
	if err != nil {
		return nil, err
	}
	var out []Candidate
	for _, i := range all {
		if matches(q, i.Text, i.ID) {
			at := i.Created
			out = append(out, Candidate{Kind: "idea", Ref: i.ID, Title: firstLine(i.Text, 120), Sub: strings.TrimPrefix(i.Project+" · "+i.Issue, " · "), State: string(i.State), At: &at,
				project: i.Project})
		}
	}
	return out, nil
}

func (o ideas) Read(ctx context.Context, ref string) (strange.Attached, error) {
	i, err := o.s.Store.GetIdea(ref)
	if err != nil {
		return strange.Attached{}, err
	}
	return strange.Attached{Title: firstLine(i.Text, 120), Text: discussion("Idea noted in kamar ("+string(i.State)+")", i.Text, nil)}, nil
}
