package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/17tayyy/kamar/internal/attach"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// Own keeps the ideas and the issues of kamar's own for the tools as it does for the apps.
type Own interface {
	// Keeps says why kamar keeps no ideas nor issues of a project, such as one whose issues are in Linear.
	Keeps(project string) error
	// FollowProjects has the ideas and issues follow a project that changed its name.
	FollowProjects()
	Ideas(all bool) ([]store.Idea, error)
	AddIdea(i store.Idea, captures []attach.Attachment) (store.Idea, error)
	EditIdea(id string, in IdeaChange) (store.Idea, error)
	// Issue is an issue whole, as the apps show it.
	Issue(ctx context.Context, ref string) (any, error)
	AddIssue(ctx context.Context, idea string, in IssueChange) (store.OwnIssue, error)
	EditIssue(ctx context.Context, ref string, in IssueChange) (store.OwnIssue, error)
	StartIssue(ctx context.Context, ref, repo string, machine *string, chat string) (store.Task, []factory.Overlap, error)
}

// IdeaChange is what changes of an idea: what it leaves out stays as it is.
type IdeaChange struct {
	Text    *string `json:"text"`
	Project *string `json:"project"`
	// Keep are the captures it keeps, by their ids, all of them when it is left out, and Files those it gets.
	Keep  *[]string           `json:"keep"`
	Files []attach.Attachment `json:"files"`
}

// IssueChange is what is said of an issue of kamar's own: what it leaves out stays as it is.
type IssueChange struct {
	Title      *string           `json:"title"`
	Text       *string           `json:"text"`
	Project    *string           `json:"project"`
	Repo       *string           `json:"repo"`
	Priority   *int              `json:"priority"`
	Labels     *[]string         `json:"labels"`
	Definition *store.Definition `json:"definition"`
	StartMode  *string           `json:"start_mode"`
	After      *[]string         `json:"after"`
	// Machine is where its task runs, as the settings name it; empty, where they say.
	Machine *string             `json:"machine"`
	Keep    *[]string           `json:"keep"`
	Files   []attach.Attachment `json:"files"`
}

const (
	ideaArg  = "The idea's id, as list_ideas gives it."
	ownArg   = "The issue's reference, such as BLO-12."
	placeArg = "counting the tasks of the backlog and the open issues of kamar's own, which wait in one order"
)

func definitionProps() map[string]any {
	return map[string]any{
		"why":  str("Why it is worth doing: the problem or the goal, in the user's terms."),
		"what": list("What changes, one thing in each: what it does, what it says and how it looks."),
		"done_when": map[string]any{"type": "array", "description": "When it is done, each point with its proof.",
			"items": object([]string{"point", "proof"}, map[string]any{
				"point": str("Something that is so once it is done, which someone can check."),
				"proof": str("What proves this point, such as a test, a command or a capture of the app."),
			})},
		"out": list("What it leaves out, one thing in each; when nothing comes near it, say so in one."),
		"decided": map[string]any{"type": "array", "description": "Each decision taken and by whom.",
			"items": object([]string{"what", "by"}, map[string]any{
				"what": str("The decision."),
				"by":   enum("person when the user took it, agent when you did.", store.ByPerson, store.ByAgent),
			})},
	}
}

func issueProps(more map[string]any) map[string]any {
	props := definitionProps()
	for k, v := range map[string]any{
		"title":      str("What it does, in one line."),
		"repo":       str(repoArg + " The one it is for; needed to start it when its project has several."),
		"priority":   integer("1 urgent, 2 high, 3 medium, 4 low, or 0 for none."),
		"labels":     list("Its labels."),
		"captures":   list(capturesArg),
		"start_mode": enum(startArg, "manual", "auto"),
		"after":      list("What it goes after: tasks by their ids and issues of kamar's own by their references."),
		"machine":    str(machineArg + " Default the one kamar's settings give."),
	} {
		props[k] = v
	}
	for k, v := range more {
		props[k] = v
	}
	return props
}

func init() {
	tools = append(tools,
		tool{
			Name:  "add_idea",
			Title: "Note an idea down",
			Description: "Note down an idea of the user's, half thought as it is. When they drop one in passing, note it without asking, tell them in " +
				"one line and go on with what you were doing. Only the user's: an idea of your own is proposed to them, not noted. Look at list_ideas " +
				"first: what is close to one still open goes in that one, with edit_idea and add. Leave project out when it is not clear, and do not ask for " +
				"it. A project whose issues are in Linear keeps none in kamar: this refuses and says so.",
			InputSchema: object([]string{"text"}, map[string]any{
				"text":     str("The idea, in the user's words, with what they said of it."),
				"project":  str("The project it is for, as the status names them; left out when it is not clear."),
				"captures": list(capturesArg),
				"apart":    boolean("Note it even though it reads like an open one, because it is another idea."),
			}),
			Annotations: writes,
			run:         addIdea,
		},
		tool{
			Name:  "list_ideas",
			Title: "List the ideas",
			Description: "The user's ideas still open, in their order: each with its text, cut when it is long, its project, its captures and when it was " +
				"noted. Look here before you note one or define an issue: with project, note says when that project has its ideas and issues in Linear.",
			InputSchema: object(nil, map[string]any{
				"id":      str("Only this idea, whole."),
				"project": str("Only those of this project."),
				"query":   str("Only those whose text has these words."),
				"all":     boolean("Those made an issue or dropped too, which their state says."),
				"limit":   integer(limitArg + " Default 50."),
			}),
			Annotations: readOnly,
			run:         listIdeas,
		},
		tool{
			Name:  "edit_idea",
			Title: "Change an open idea",
			Description: "Add to an open idea, or rewrite it, or change its project or captures. When the user comes back to one, or has one close to it, " +
				"add what is new.",
			InputSchema: object([]string{"id"}, map[string]any{
				"id":              str(ideaArg),
				"add":             str("What to add below what it says."),
				"text":            str("What it says now, whole: it replaces what it said."),
				"project":         str("The project it is for; empty for none."),
				"captures":        list(capturesArg + " They go with the ones it has."),
				"remove_captures": list("The captures to take away, by their ids."),
			}),
			Annotations: writes,
			run:         editIdea,
		},
		tool{
			Name:        "drop_idea",
			Title:       "Drop an idea",
			Description: "Put an open idea aside, only when the user says so. One that becomes an issue is not dropped: create_issue takes it.",
			InputSchema: object([]string{"id"}, map[string]any{"id": str(ideaArg)}),
			Annotations: stops,
			run:         dropIdea,
		},
		tool{
			Name:  "create_issue",
			Title: "Create an issue in kamar",
			Description: "Create an issue in kamar for a project whose issues are not in Linear, whole, so that an agent carries it out without asking: " +
				"why, what changes, when it is done with the proof of each point, what is left out, and what is decided and by whom. When a part is " +
				"missing it creates nothing and says which; what is still half defined stays an idea. First look at the code, the brain, list_issues and list_ideas, " +
				"ask the user every open decision of product, each with 2 to 4 options and the recommended one first, show them a short summary, and create " +
				"it once they say yes; kamar's plugin has the method in its skill define-issue. With start, for when they want it done now, it also starts. " +
				"In a project of Linear it refuses and says so. For an issue of GitHub or Linear, or a loose job, use add_task.",
			InputSchema: object([]string{"title", "why", "what", "done_when", "out", "decided"}, issueProps(map[string]any{
				"idea":    str("The idea it comes from, by its id: the issue takes its captures and project, and the idea is no longer open."),
				"project": str("Its project, as the status names them; not needed with repo, nor with an idea that has one."),
				"start":   boolean("Start it at once, when the user wants it done now. Default false: it waits until they start it."),
			})),
			Annotations: writes,
			run:         createIssue,
		},
		tool{
			Name:  "get_issue",
			Title: "Read an issue of kamar's own",
			Description: "An issue kept in kamar, whole: its definition, its captures, the idea it comes from, its place, from 1, its state, its task, and, in missing, " +
				"what its definition still lacks. For one of GitHub or Linear, use list_issues with full_body.",
			InputSchema: object([]string{"ref"}, map[string]any{"ref": str(ownArg)}),
			Annotations: readOnly,
			run:         getIssue,
		},
		tool{
			Name:  "edit_issue",
			Title: "Change an issue of kamar's own",
			Description: "Change what an open issue of kamar's own says: only what you give changes, each list whole. A change to its definition has to leave it " +
				"whole, as create_issue asks. Show the user the change before, and make it once they agree. One already started is not edited: tell its task with answer_task.",
			InputSchema: object([]string{"ref"}, issueProps(map[string]any{
				"ref":             str(ownArg),
				"project":         str("The project it moves to."),
				"remove_captures": list("The captures to take away, by their ids."),
			})),
			Annotations: idempotent,
			run:         editIssue,
		},
		tool{
			Name:  "order_issue",
			Title: "Move an issue of kamar's own",
			Description: "Move an open issue of kamar's own in the order of what waits to start, which it shares with the tasks of the backlog. Say one of " +
				"position, move, before or below. Only when the user asks.",
			InputSchema: object([]string{"ref"}, map[string]any{
				"ref":      str(ownArg),
				"position": integer("Its new place, from 1 for the first, " + placeArg + "."),
				"move":     enum("To the top, one place up, one place down, or to the bottom.", "top", "up", "down", "bottom"),
				"before":   str("Just before this other issue, by its reference, or task of the backlog, by its id."),
				"below":    str("Just below this other issue or task; it does not wait for it, as with after."),
			}),
			Annotations: idempotent,
			run:         orderIssue,
		},
		tool{
			Name:        "drop_issue",
			Title:       "Drop an issue of kamar's own",
			Description: "Put an open issue of kamar's own aside, only when the user says so. One whose task goes on is not: cancel_task comes first.",
			InputSchema: object([]string{"ref"}, map[string]any{"ref": str(ownArg)}),
			Annotations: stops,
			run:         dropIssue,
		},
		tool{
			Name:  "start_issue",
			Title: "Start an issue of kamar's own",
			Description: "Have kamar's agents carry an open issue of kamar's own out: it makes its task, with the whole definition and the captures, and this " +
				"session follows it. Only when the user asked. When get_issue says something is missing, define it with them first, unless they want it started as it is.",
			InputSchema: object([]string{"ref"}, map[string]any{
				"ref":     str(ownArg),
				"repo":    str(repoArg + " Needed when the issue does not say which of its project's."),
				"machine": str(machineArg + " Default the one the issue has."),
			}),
			Annotations: writes,
			run:         startIssue,
		},
	)
}

func (s *Server) own() (Own, error) {
	if s.Own == nil {
		return nil, errors.New("this kamar keeps no ideas nor issues of its own")
	}
	return s.Own, nil
}

// ownProject is the project a call names, checked to be one of kamar's and in reach of this server.
func (s *Server) ownProject(name string) (string, error) {
	if name = strings.TrimSpace(name); name == "" {
		return s.Project, nil
	}
	names := s.Config.Get().ProjectNames()
	if s.Project != "" {
		names = []string{s.Project}
	}
	if i := slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, name) }); i >= 0 {
		return names[i], nil
	}
	return "", fmt.Errorf("kamar has no project named %q; its projects are %s", name, strings.Join(names, ", "))
}

// keptProject is ownProject for what kamar is to keep: one whose issues are in Linear is refused before anything else is asked.
func (s *Server) keptProject(own Own, name string) (string, error) {
	project, err := s.ownProject(name)
	if err != nil {
		return "", err
	}
	return project, own.Keeps(project)
}

// idea is the one called id, when this server reaches it, of its project as it is called now.
func (s *Server) idea(id string) (store.Idea, error) {
	if s.Own != nil {
		s.Own.FollowProjects()
	}
	i, err := s.Store.GetIdea(strings.TrimSpace(id))
	if err == nil && s.Project != "" && i.Project != s.Project {
		return i, fmt.Errorf("%w: %s", store.ErrNoIdea, id)
	}
	return i, err
}

// ownIssue is the issue called ref, when this server reaches it, of its project as it is called now.
func (s *Server) ownIssue(ref string) (store.OwnIssue, error) {
	if s.Own != nil {
		s.Own.FollowProjects()
	}
	i, err := s.Store.GetOwnIssue(ref)
	if errors.Is(err, store.ErrNoIssue) {
		return i, fmt.Errorf("%w; list_issues has those of GitHub and Linear", err)
	}
	if err == nil && s.Project != "" && cmp.Or(s.Config.Get().ProjectOf(i.Source), i.Project) != s.Project {
		return i, fmt.Errorf("%w: %s", store.ErrNoIssue, i.Ref)
	}
	return i, err
}

type ideaLine struct {
	ID       string          `json:"id"`
	Text     string          `json:"text"`
	Cut      bool            `json:"cut,omitempty"`
	Project  string          `json:"project,omitempty"`
	Captures []captureLine   `json:"captures,omitempty"`
	State    store.IdeaState `json:"state"`
	Issue    string          `json:"issue,omitempty"`
	Noted    time.Time       `json:"noted"`
}

type captureLine struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const ideaExcerpt = 500

func lineOfIdea(i store.Idea, whole bool) ideaLine {
	l := ideaLine{ID: i.ID, Text: i.Text, Project: i.Project, State: i.State, Issue: i.Issue, Noted: i.Created}
	if !whole {
		l.Text = clip(i.Text, ideaExcerpt)
		l.Cut = l.Text != i.Text
	}
	for _, f := range i.Files {
		l.Captures = append(l.Captures, captureLine{f.ID, f.Name})
	}
	return l
}

func addIdea(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		captureArgs
		Text    string `json:"text"`
		Project string `json:"project"`
		Apart   bool   `json:"apart"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	own, err := s.own()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(a.Text) == "" {
		return nil, errors.New("say in text what the idea is")
	}
	project, err := s.ownProject(a.Project)
	if err != nil {
		return nil, fmt.Errorf("%w; leave project out when it is not clear", err)
	}
	if err := own.Keeps(project); err != nil {
		return nil, err
	}
	if !a.Apart {
		open, err := own.Ideas(false)
		if err != nil {
			return nil, err
		}
		for _, i := range open {
			if (i.Project == project || i.Project == "" || project == "") && alike(i.Text, a.Text) {
				return nil, fmt.Errorf("not noted: the open idea %s reads the same: %q. Add what is new to it with edit_idea and add, or, when it is another idea, note it with apart",
					i.ID, clip(strings.Join(strings.Fields(i.Text), " "), 200))
			}
		}
	}
	files, err := a.files(ctx)
	if err != nil {
		return nil, err
	}
	i, err := own.AddIdea(store.Idea{Text: a.Text, Project: project, Origin: store.FromSession, Session: s.session(ctx)}, files)
	if err != nil {
		return nil, err
	}
	return lineOfIdea(i, false), nil
}

func listIdeas(_ context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID      string `json:"id"`
		Project string `json:"project"`
		Query   string `json:"query"`
		All     bool   `json:"all"`
		Limit   int    `json:"limit"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	own, err := s.own()
	if err != nil {
		return nil, err
	}
	if a.ID != "" {
		i, err := s.idea(a.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ideas": []ideaLine{lineOfIdea(i, true)}, "total": 1}, nil
	}
	project, err := s.ownProject(a.Project)
	if err != nil {
		return nil, err
	}
	all, err := own.Ideas(a.All)
	if err != nil {
		return nil, err
	}
	out, total := []ideaLine{}, 0
	for _, i := range all {
		if project != "" && i.Project != project || !hasWords(i.Text, a.Query) {
			continue
		}
		if total++; len(out) < limit(a.Limit, 50) {
			out = append(out, lineOfIdea(i, false))
		}
	}
	answer := map[string]any{"ideas": out, "total": total}
	if err := own.Keeps(project); err != nil {
		answer["note"] = err.Error()
	}
	return answer, nil
}

func hasWords(text, query string) bool {
	text = strings.ToLower(text)
	for _, w := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

func editIdea(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		captureArgs
		ID      string   `json:"id"`
		Add     string   `json:"add"`
		Text    *string  `json:"text"`
		Project *string  `json:"project"`
		Remove  []string `json:"remove_captures"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	own, err := s.own()
	if err != nil {
		return nil, err
	}
	i, err := s.idea(a.ID)
	if err != nil {
		return nil, err
	}
	in := IdeaChange{Text: a.Text}
	if add := strings.TrimSpace(a.Add); add != "" {
		if a.Text != nil {
			return nil, errors.New("say what to add in add, or what it says whole in text, not both")
		}
		text := strings.TrimSpace(i.Text + "\n\n" + add)
		in.Text = &text
	}
	if a.Project != nil {
		project := ""
		if *a.Project != "" {
			if project, err = s.keptProject(own, *a.Project); err != nil {
				return nil, err
			}
		}
		in.Project = &project
	}
	if in.Keep, err = without(i.Files, a.Remove); err != nil {
		return nil, err
	}
	if in.Files, err = a.files(ctx); err != nil {
		return nil, err
	}
	if in.Text == nil && in.Project == nil && in.Keep == nil && in.Files == nil {
		return nil, errors.New("say what changes of the idea: add, text, project, captures or remove_captures")
	}
	if i, err = own.EditIdea(i.ID, in); err != nil {
		return nil, err
	}
	return lineOfIdea(i, false), nil
}

// without are the ids of the captures left once those of ids are taken away, or nil when none is.
func without(files []store.Capture, ids []string) (*[]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	left := []string{}
	for _, f := range files {
		if !slices.Contains(ids, f.ID) {
			left = append(left, f.ID)
		}
	}
	for _, id := range ids {
		if !slices.ContainsFunc(files, func(f store.Capture) bool { return f.ID == id }) {
			return nil, fmt.Errorf("it has no capture %s", id)
		}
	}
	return &left, nil
}

func dropIdea(_ context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	i, err := s.idea(a.ID)
	if err != nil {
		return nil, err
	}
	if err := s.Store.DropIdea(i.ID); err != nil {
		return nil, err
	}
	if i, err = s.Store.GetIdea(i.ID); err != nil {
		return nil, err
	}
	return lineOfIdea(i, false), nil
}

// issueArgs are what create_issue and edit_issue take of an issue.
type issueArgs struct {
	captureArgs
	Title     *string           `json:"title"`
	Project   *string           `json:"project"`
	Repo      *string           `json:"repo"`
	Priority  *int              `json:"priority"`
	Labels    *[]string         `json:"labels"`
	StartMode *string           `json:"start_mode"`
	After     *[]string         `json:"after"`
	Machine   *string           `json:"machine"`
	Why       *string           `json:"why"`
	What      *[]string         `json:"what"`
	DoneWhen  *[]store.Point    `json:"done_when"`
	Out       *[]string         `json:"out"`
	Decided   *[]store.Decision `json:"decided"`
}

// define is d with the parts the call gives, and whether it gives any.
func (a issueArgs) define(d store.Definition) (store.Definition, bool) {
	given := false
	if a.Why != nil {
		d.Why, given = *a.Why, true
	}
	if a.What != nil {
		d.What, given = *a.What, true
	}
	if a.DoneWhen != nil {
		d.DoneWhen, given = *a.DoneWhen, true
	}
	if a.Out != nil {
		d.Out, given = *a.Out, true
	}
	if a.Decided != nil {
		d.Decided, given = *a.Decided, true
	}
	return d, given
}

// change is what the call says of an issue but its definition and its captures, with its project and its repository checked.
func (a issueArgs) change(ctx context.Context, s *Server) (IssueChange, error) {
	in := IssueChange{Title: a.Title, Priority: a.Priority, Labels: a.Labels, StartMode: a.StartMode, After: a.After, Machine: a.Machine}
	if a.Project != nil && strings.TrimSpace(*a.Project) != "" {
		project, err := s.ownProject(*a.Project)
		if err != nil {
			return in, err
		}
		in.Project = &project
	}
	if a.Repo != nil && strings.TrimSpace(*a.Repo) != "" {
		r, err := s.configured(ctx, *a.Repo)
		if err != nil {
			return in, err
		}
		project := r.InProject()
		if in.Project != nil && *in.Project != project {
			return in, fmt.Errorf("%s is a repository of the project %s, not of %s", *a.Repo, project, *in.Project)
		}
		in.Project, in.Repo = &project, &r.Source
	}
	return in, nil
}

// missing are the parts a definition lacks for an agent to carry the issue out without asking, each with what to say in it.
func missing(d store.Definition) []string {
	var out []string
	filled := func(list []string) bool {
		return slices.ContainsFunc(list, func(l string) bool { return strings.TrimSpace(l) != "" })
	}
	if strings.TrimSpace(d.Why) == "" {
		out = append(out, "why: the problem or the goal")
	}
	if !filled(d.What) {
		out = append(out, "what: what changes")
	}
	points := 0
	for _, p := range d.DoneWhen {
		point, proof := strings.TrimSpace(p.Point), strings.TrimSpace(p.Proof)
		switch {
		case point == "" && proof == "":
			continue
		case point == "":
			out = append(out, fmt.Sprintf("done_when: the point that %q proves", clip(proof, 80)))
		case proof == "":
			out = append(out, fmt.Sprintf("done_when: the proof of %q", clip(point, 80)))
		}
		points++
	}
	if points == 0 {
		out = append(out, "done_when: when it is done, each point with its proof")
	}
	if !filled(d.Out) {
		out = append(out, "out: what it leaves out, or that nothing comes near it")
	}
	decided := 0
	for _, k := range d.Decided {
		what := strings.TrimSpace(k.What)
		if what == "" {
			continue
		}
		if k.By != store.ByPerson && k.By != store.ByAgent {
			out = append(out, fmt.Sprintf("decided: who decided %q, %s or %s", clip(what, 80), store.ByPerson, store.ByAgent))
		}
		decided++
	}
	if decided == 0 {
		out = append(out, "decided: what is decided, and by whom")
	}
	return out
}

func createIssue(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		issueArgs
		Idea  string `json:"idea"`
		Start bool   `json:"start"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	own, err := s.own()
	if err != nil {
		return nil, err
	}
	in, err := a.change(ctx, s)
	if err != nil {
		return nil, err
	}
	project := s.Project
	if a.Idea != "" {
		i, err := s.idea(a.Idea)
		if err != nil {
			return nil, err
		}
		a.Idea, project = i.ID, cmp.Or(i.Project, project)
	}
	if in.Project != nil {
		project = *in.Project
	}
	// Ahead of what it lacks, for nobody to define with the user an issue kamar does not keep.
	if err := own.Keeps(project); err != nil {
		return nil, err
	}
	lacks := []string{}
	if a.Title == nil || strings.TrimSpace(*a.Title) == "" {
		lacks = append(lacks, "title: what it does, in one line")
	}
	if project == "" {
		lacks = append(lacks, "project: say which in project or in repo; kamar's are "+strings.Join(s.Config.Get().ProjectNames(), ", "))
	} else if repos := s.Config.Get().ReposOf(project); a.Start && in.Repo == nil && len(repos) > 1 {
		lacks = append(lacks, fmt.Sprintf("repo: which one of %s it is for, to start it: %s", project, strings.Join(s.namesOf(ctx, repos), ", ")))
	}
	d, _ := a.define(store.Definition{})
	if lacks = append(lacks, missing(d)...); len(lacks) > 0 {
		keep := "note what is known with add_idea, for nothing of this call is kept"
		if a.Idea != "" {
			keep = "add what is known to the idea " + a.Idea + " with edit_idea, for nothing of this call is kept"
		}
		return nil, fmt.Errorf("not created, because it is not whole. It lacks: %s. Settle with the user what only they can decide. Until it is whole it stays an idea: %s",
			strings.Join(lacks, "; "), keep)
	}
	in.Project, in.Definition = &project, &d
	if in.Files, err = a.files(ctx); err != nil {
		return nil, err
	}
	i, err := own.AddIssue(ctx, a.Idea, in)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"ref": i.Ref, "title": i.Title, "project": i.Project, "state": i.State}
	if i.Source != "" {
		out["repo"] = s.repoOf(ctx, i.Source)
	}
	if !a.Start {
		out["note"] = "it waits until the user starts it, from the app or with start_issue " + i.Ref
		if i.Start == store.Auto {
			out["note"] = "it starts on its own once the factory works alone and what it goes after is in; the user can start it before, from the app or with start_issue " + i.Ref
		}
		return out, nil
	}
	started, err := s.startOwn(ctx, own, i.Ref, "", nil)
	if err != nil {
		out["not_started"] = err.Error()
		out["note"] = "it is created but did not start: start it with start_issue " + i.Ref + " once that is settled, and do not create it again"
		return out, nil
	}
	for k, v := range started {
		out[k] = v
	}
	return out, nil
}

func (s *Server) namesOf(ctx context.Context, repos []config.Repo) []string {
	var names []string
	for _, r := range repos {
		names = append(names, s.repoOf(ctx, r.Source))
	}
	return names
}

func getIssue(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Ref string `json:"ref"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	return s.issueWhole(ctx, a.Ref)
}

func (s *Server) issueWhole(ctx context.Context, ref string) (any, error) {
	own, err := s.own()
	if err != nil {
		return nil, err
	}
	i, err := s.ownIssue(ref)
	if err != nil {
		return nil, err
	}
	got, err := own.Issue(ctx, i.Ref)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(got)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	// Its definition says the same by its parts.
	delete(out, "body")
	// The apps count its place from 0, and order_issue from 1.
	if card, _ := out["own"].(map[string]any); card != nil {
		if at, ok := card["position"].(float64); ok {
			card["position"] = at + 1
		}
	}
	if lacks := missing(i.Definition); i.State == store.IssueOpen && len(lacks) > 0 {
		out["missing"] = lacks
	}
	return out, nil
}

func editIssue(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		issueArgs
		Ref    string   `json:"ref"`
		Remove []string `json:"remove_captures"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	own, err := s.own()
	if err != nil {
		return nil, err
	}
	i, err := s.ownIssue(a.Ref)
	if err != nil {
		return nil, err
	}
	in, err := a.change(ctx, s)
	if err != nil {
		return nil, err
	}
	project := cmp.Or(s.Config.Get().ProjectOf(i.Source), i.Project)
	if in.Project != nil {
		project = *in.Project
	}
	if err := own.Keeps(project); err != nil {
		return nil, err
	}
	d, defines := a.define(i.Definition)
	if lacks := missing(d); defines && len(lacks) > 0 {
		return nil, fmt.Errorf("not changed, because its definition would not be whole. It lacks: %s", strings.Join(lacks, "; "))
	}
	if in.Files, err = a.files(ctx); err != nil {
		return nil, err
	}
	if defines {
		in.Definition = &d
	}
	if in.Keep, err = without(i.Files, a.Remove); err != nil {
		return nil, err
	}
	if i, err = own.EditIssue(ctx, i.Ref, in); err != nil {
		return nil, err
	}
	return s.issueWhole(ctx, i.Ref)
}

func orderIssue(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Ref string `json:"ref"`
		place
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	i, err := s.ownIssue(a.Ref)
	if err != nil {
		return nil, err
	}
	if i.State != store.IssueOpen {
		return nil, fmt.Errorf("%s is %s: only an open issue has a place among those that wait", i.Ref, i.State)
	}
	moved, err := s.move(i.Ref, a.place)
	if err != nil {
		return nil, err
	}
	if !moved {
		return nil, errors.New("say its place in position, move, before or below")
	}
	at, err := s.Store.PlaceOf(i.Ref)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ref": i.Ref, "title": i.Title, "position": at + 1}, nil
}

func dropIssue(_ context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Ref string `json:"ref"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	i, err := s.ownIssue(a.Ref)
	if err != nil {
		return nil, err
	}
	if err := s.Store.DropOwnIssue(i.Ref); err != nil {
		return nil, err
	}
	return map[string]any{"ref": i.Ref, "title": i.Title, "state": store.IssueDropped}, nil
}

func startIssue(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Ref     string  `json:"ref"`
		Repo    string  `json:"repo"`
		Machine *string `json:"machine"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	own, err := s.own()
	if err != nil {
		return nil, err
	}
	i, err := s.ownIssue(a.Ref)
	if err != nil {
		return nil, err
	}
	return s.startOwn(ctx, own, i.Ref, a.Repo, a.Machine)
}

// startOwn starts an issue of kamar's own, whose task the session follows from then on.
func (s *Server) startOwn(ctx context.Context, own Own, ref, repo string, machine *string) (map[string]any, error) {
	t, overlaps, err := own.StartIssue(ctx, ref, repo, machine, s.chat(ctx))
	if t.ID == "" {
		return nil, err
	}
	if session := s.session(ctx); session != "" {
		if err := s.Store.Follow(session, store.FollowTask, t.ID); err != nil {
			return nil, err
		}
	}
	out := map[string]any{"ref": t.OwnIssue, "state": store.IssueRunning, "task": t.ID, "repo": s.repoOf(ctx, t.Source),
		"note": "its task is queued; get_task " + t.ID + " says how it goes" + s.updating(t.Machine)}
	if len(overlaps) > 0 {
		out["overlaps"], out["warning"] = overlaps, overlapsWarning
	}
	return out, nil
}

// alike says whether two ideas read the same: most of the words that say something in the shorter one are in the other.
func alike(a, b string) bool {
	in, of := meaning(a), meaning(b)
	if len(in) > len(of) {
		in, of = of, in
	}
	shared := 0
	for w := range in {
		if of[w] {
			shared++
		}
	}
	if len(in) < 3 {
		return len(in) > 0 && len(in) == len(of) && shared == len(in)
	}
	return shared >= 3 && shared*10 >= len(in)*7
}

var smallWords = strings.Fields("the and for with that this from into not are its las los una uno unos unas con por que para del sus como más sin este esta esto cuando")

// meaning are the words of a text, without those too short or common to say what it is about.
func meaning(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= 3 && !slices.Contains(smallWords, w) {
			out[w] = true
		}
	}
	return out
}
