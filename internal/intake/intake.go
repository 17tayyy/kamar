// Package intake takes the issues handed to kamar in Linear as tasks, and tells each issue how its task went.
package intake

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/store"
)

// Linear takes, from the teams of the configured repositories, the open issues that carry the label. Linear stays
// where the issues live: kamar comments on them and, when the config names the states, moves them. Say, when set,
// gets a line on each issue taken and each thing that went wrong.
type Linear struct {
	Client linear.Client
	Store  *store.Store
	Config *config.Live
	Say    func(string)
}

// Candidate is a labeled issue as kamar sees it: the repository it goes to, if any, and its task, if it has one.
type Candidate struct {
	Issue linear.Issue
	Repo  *config.Repo
	Task  *store.Task
}

// Teams are the Linear teams of the configured repositories.
func (l *Linear) Teams() []string {
	var teams []string
	for _, r := range l.Config.Get().Repos {
		if t := r.Linear.Team; t != "" && !slices.Contains(teams, t) {
			teams = append(teams, t)
		}
	}
	return teams
}

// Candidates lists the labeled open issues of the configured teams, each with its repository and task.
func (l *Linear) Candidates(ctx context.Context) ([]Candidate, error) {
	teams := l.Teams()
	if len(teams) == 0 {
		return nil, nil
	}
	issues, err := l.Client.Labeled(ctx, l.Config.Get().Linear.Label, teams)
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(issues))
	for _, i := range issues {
		c := Candidate{Issue: i, Repo: l.repoFor(i)}
		t, ok, err := l.Store.ForIssue(i.Identifier)
		if err != nil {
			return nil, err
		}
		if ok {
			c.Task = &t
		}
		out = append(out, c)
	}
	return out, nil
}

// Poll queues a task with a pull request for each labeled issue that has a repository and no task yet, tells the
// issue, and moves it to the repository's started state. An issue whose task ended is not taken again: kamar add
// --issue does that. It returns how many it took.
func (l *Linear) Poll(ctx context.Context) (int, error) {
	cs, err := l.Candidates(ctx)
	if err != nil {
		return 0, err
	}
	taken := 0
	for _, c := range cs {
		if c.Repo == nil || c.Task != nil {
			continue
		}
		t, err := l.Take(ctx, c.Issue, *c.Repo, false)
		if err != nil {
			return taken, err
		}
		taken++
		l.say("took %s as task %s: %s", c.Issue.Identifier, t.ID, c.Issue.Title)
	}
	return taken, nil
}

// TakeByID queues the task of an issue named by its identifier, whether or not it carries the label or had a task.
func (l *Linear) TakeByID(ctx context.Context, id string) (store.Task, error) {
	i, err := l.Client.Issue(ctx, id)
	if err != nil {
		return store.Task{}, err
	}
	r := l.repoFor(i)
	if r == nil {
		return store.Task{}, fmt.Errorf("no repository in kamar.yaml takes the issues of team %s, project %q", i.Team, i.Project)
	}
	return l.Take(ctx, i, *r, true)
}

// Take makes the task of an issue on a repository and tells the issue: queued when start, as when the user names the
// issue, or else in the backlog, where it waits for the user to start it.
func (l *Linear) Take(ctx context.Context, i linear.Issue, r config.Repo, start bool) (store.Task, error) {
	return l.TakeOn(ctx, i, r, start, l.Config.Get().Machine)
}

// TakeOn is Take, for the task to run on machine: kamar's server when empty, or one of the user's computers.
func (l *Linear) TakeOn(ctx context.Context, i linear.Issue, r config.Repo, start bool, machine string) (store.Task, error) {
	state := store.Backlog
	if start {
		state = store.Queued
	}
	t, err := l.Store.Add(store.Task{Issue: i.Identifier, Source: r.Source, Base: r.Base, Text: TaskText(i), Gates: gates.Parse(r.Gates), WantsPR: true,
		Machine: machine, State: state})
	if err != nil {
		return t, err
	}
	if !l.handed(i) {
		return t, nil
	}
	if !start {
		l.tell(ctx, i.Identifier, fmt.Sprintf("kamar has this in its backlog as task `%s`: an agent works on it once it is started there.", t.ID))
		return t, nil
	}
	l.tell(ctx, i.Identifier, fmt.Sprintf("kamar took this as task `%s`: an agent works on it, and a draft pull request will follow here.", t.ID))
	return t, nil
}

// issueOf is a task's Linear issue as Linear has it now, when the task has one.
func (l *Linear) issueOf(ctx context.Context, id string) (store.Task, linear.Issue, bool) {
	t, err := l.Store.Get(id)
	if err != nil || !identifier.MatchString(t.Issue) {
		return t, linear.Issue{}, false
	}
	i, err := l.Client.Issue(ctx, t.Issue)
	if err != nil {
		l.say("%s: %v", t.Issue, err)
		return t, i, false
	}
	return t, i, true
}

// Started moves the Linear issue of a task that started to the state its repository names, or else to the team's
// first state of work in progress, unless the issue is further on already. Only the tasks the user started start,
// from the app, through Strange or with kamar, so the issue moves as the user's work does.
func (l *Linear) Started(ctx context.Context, id string) {
	t, i, ok := l.issueOf(ctx, id)
	if !ok || (i.StateType != "backlog" && i.StateType != "unstarted" && i.StateType != "triage") {
		return
	}
	name := ""
	if r := l.repoBySource(t.Source); r != nil {
		name = r.Linear.Started
	}
	l.moveTo(ctx, i, name, func(s linear.State) bool { return s.Type == "started" })
}

// moveTo moves an issue to its team's state of that name, or, with no name, to the first that pick takes, if any.
func (l *Linear) moveTo(ctx context.Context, i linear.Issue, name string, pick func(linear.State) bool) {
	states, err := l.Client.States(ctx, i.Team)
	if err != nil {
		l.say("%s: %v", i.Identifier, err)
		return
	}
	k := slices.IndexFunc(states, func(s linear.State) bool { return (name != "" && strings.EqualFold(s.Name, name)) || (name == "" && pick(s)) })
	if k < 0 {
		if name != "" {
			l.say("%s: team %s has no state named %q", i.Identifier, i.Team, name)
		}
		return
	}
	if strings.EqualFold(states[k].Name, i.State) {
		return
	}
	if err := l.Client.MoveTo(ctx, i.Identifier, states[k]); err != nil {
		l.say("%s: %v", i.Identifier, err)
	}
}

// handed says whether an issue was handed to kamar with the label, the only issues kamar comments on: the others,
// such as those the user starts from the app, it only moves along and links to their pull requests.
func (l *Linear) handed(i linear.Issue) bool {
	label := l.Config.Get().Linear.Label
	return label != "" && i.HasLabel(label)
}

// identifier is what a Linear issue is called, such as ENG-123.
var identifier = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*-[0-9]+$`)

// Finished links the pull request of a task that ended to its Linear issue and moves the issue to the state its
// repository names for review, or else to the team's state of work in progress whose name says review, if it has
// one. An issue handed to kamar with the label is told how the task went, too.
func (l *Linear) Finished(ctx context.Context, id string) {
	t, i, ok := l.issueOf(ctx, id)
	if !ok {
		return
	}
	if l.handed(i) {
		var r factory.Report
		if len(t.Report) > 0 {
			_ = json.Unmarshal(t.Report, &r)
		}
		l.tell(ctx, t.Issue, Outcome(t, r))
	}
	if t.PRURL == "" {
		return
	}
	if err := l.Client.Attach(ctx, i.Identifier, t.PRURL, fmt.Sprintf("Pull request #%d", t.PRNumber)); err != nil {
		l.say("%s: %v", i.Identifier, err)
	}
	if i.StateType == "completed" || i.StateType == "canceled" {
		return
	}
	name := ""
	if r := l.repoBySource(t.Source); r != nil {
		name = r.Linear.Review
	}
	l.moveTo(ctx, i, name, func(s linear.State) bool { return s.Type == "started" && strings.Contains(strings.ToLower(s.Name), "review") })
}

// Outcome is what kamar tells an issue when its task ends.
func Outcome(t store.Task, r factory.Report) string {
	pr := ""
	if t.PRURL != "" {
		pr = fmt.Sprintf("Draft pull request: %s", t.PRURL)
	}
	var b strings.Builder
	switch t.State {
	case store.Done:
		b.WriteString("Done. ")
		if pr != "" {
			b.WriteString(pr + "\n")
		} else if t.Error != "" {
			b.WriteString("The pull request could not be opened: " + t.Error + "\n")
		}
		if summary := strings.TrimSpace(r.Last().Agent.Text); summary != "" {
			b.WriteString("\n" + summary + "\n")
		}
	case store.NeedsHuman:
		fmt.Fprintf(&b, "This needs a human: %s.\n", why(t, r))
		if pr != "" {
			b.WriteString("\n" + pr + ", with what the agent did and the reviewer's findings.\n")
		}
	default:
		fmt.Fprintf(&b, "kamar could not finish this: %s.\n", why(t, r))
	}
	fmt.Fprintf(&b, "\n`kamar task %s` has the rest.", t.ID)
	return b.String()
}

func why(t store.Task, r factory.Report) string {
	switch {
	case t.Error != "":
		return t.Error
	case r.Why != "":
		return r.Why
	}
	return "no reason was recorded"
}

// TaskText is the task an issue makes: its title, its description, and the line that links the pull request to it.
func TaskText(i linear.Issue) string {
	text := i.Title
	if d := strings.TrimSpace(i.Description); d != "" {
		text += "\n\n" + d
	}
	return text + "\n\nFixes " + i.Identifier
}

// RepoFor is the configured repository an issue's task goes to, if kamar.yaml says which.
func (l *Linear) RepoFor(i linear.Issue) *config.Repo { return l.repoFor(i) }

// repoFor is the first configured repository of the issue's team whose project, when it names one, is the issue's.
func (l *Linear) repoFor(i linear.Issue) *config.Repo {
	repos := l.Config.Get().Repos
	for k, r := range repos {
		if strings.EqualFold(r.Linear.Team, i.Team) && (r.Linear.Project == "" || strings.EqualFold(r.Linear.Project, i.Project)) {
			return &repos[k]
		}
	}
	return nil
}

func (l *Linear) repoBySource(source string) *config.Repo {
	repos := l.Config.Get().Repos
	for k, r := range repos {
		if r.Source == source {
			return &repos[k]
		}
	}
	return nil
}

func (l *Linear) tell(ctx context.Context, issue, body string) {
	if err := l.Client.Comment(ctx, issue, body); err != nil {
		l.say("%s: %v", issue, err)
	}
}

func (l *Linear) say(format string, args ...any) {
	if l.Say != nil {
		l.Say(fmt.Sprintf(format, args...))
	}
}
