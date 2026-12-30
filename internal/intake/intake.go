// Package intake takes the issues handed to kamar in Linear and on GitHub as tasks, and tells those of Linear how their
// tasks went.
package intake

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/address"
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
	// Address, when set, is where the user opens kamar, for what kamar tells an issue to link its task's page.
	Address func() string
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
		if t := r.LinearTeam(); t != "" && !slices.Contains(teams, t) {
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
	plans := l.Config.Get().Linear.Plans()
	mode := store.Manual
	if l.Config.Get().Autostart.Linear {
		mode = store.Auto
	}
	text, read := TaskText(i), ""
	if plans {
		text = l.issueText(ctx, i)
		read = text
	}
	t, err := l.Store.Add(store.Task{Issue: i.Identifier, Source: r.Source, Base: r.Base, Text: text, Gates: gates.Parse(r.Gates), WantsPR: true,
		Machine: l.Store.HomeOf(machine, r.Source), Placed: true, State: state, Plan: plans, IssueRead: read, Start: mode})
	if err != nil {
		return t, err
	}
	if !l.handed(i) {
		return t, nil
	}
	if !start && mode == store.Auto {
		l.tell(ctx, i.Identifier, fmt.Sprintf("kamar has this in its backlog as task `%s`: it starts on its own when there is room for it.", t.ID))
		return t, nil
	}
	if !start {
		l.tell(ctx, i.Identifier, fmt.Sprintf("kamar has this in its backlog as task `%s`: an agent works on it once it is started there.", t.ID))
		return t, nil
	}
	if plans {
		l.tell(ctx, i.Identifier, fmt.Sprintf("kamar took this as task `%s`: a planner makes it a task for an agent first, and says here what it made "+
			"or what it needs from you.", t.ID))
		return t, nil
	}
	l.tell(ctx, i.Identifier, fmt.Sprintf("kamar took this as task `%s`: an agent works on it, and a draft pull request will follow here.", t.ID))
	return t, nil
}

// commentsRead is how many of an issue's latest comments its planner reads.
const commentsRead = 50

// issueText is the task an issue makes for its planner to read: TaskText, with the issue's comments after it.
func (l *Linear) issueText(ctx context.Context, i linear.Issue) string {
	text, err := l.withComments(ctx, i)
	if err != nil {
		l.say("%s: reading its comments: %v", i.Identifier, err)
	}
	return text
}

// withComments is issueText, or TaskText and why when Linear did not give the comments.
func (l *Linear) withComments(ctx context.Context, i linear.Issue) (string, error) {
	text := TaskText(i)
	cs, err := l.Client.Comments(ctx, i.Identifier, commentsRead)
	if err != nil {
		return text, err
	}
	said := make([]comment, len(cs))
	for k, c := range cs {
		said[k] = comment(c)
	}
	return discussed(text, said), nil
}

// comment is what someone said on an issue, and when.
type comment struct {
	Author string
	Body   string
	At     time.Time
}

// discussed is an issue's text with its comments after it.
func discussed(text string, cs []comment) string {
	if len(cs) == 0 {
		return text
	}
	var b strings.Builder
	b.WriteString(text + "\n\nComments:\n")
	for _, c := range cs {
		who := c.Author
		if who == "" {
			who = "someone"
		}
		fmt.Fprintf(&b, "\n%s, %s:\n%s\n", who, c.At.Format("2006-01-02"), strings.TrimSpace(c.Body))
	}
	return strings.TrimRight(b.String(), "\n")
}

// IssueText is what the planner of a task that has yet to make it reads when it starts: its issue as Linear has it
// now, with its latest comments, after what the user wrote in the task when they edited it in the backlog. When Linear
// cannot be read, it is what the planner read last, or the task's text before any; any other task's text is as it is.
func (l *Linear) IssueText(ctx context.Context, t store.Task) string {
	if !t.Plan || !identifier.MatchString(t.Issue) {
		return t.Text
	}
	last, made := lastRead(t)
	if made {
		return t.Text
	}
	i, err := l.Client.Issue(ctx, t.Issue)
	var now string
	if err == nil {
		now, err = l.withComments(ctx, i)
	}
	if err != nil {
		l.say("%s: reading it again for its planner: %v", t.Issue, err)
		return last
	}
	return withEdit(t, "The issue in Linear now reads", now)
}

// lastRead is what the planner of a task read last, or the task's text before any, and whether the task is made already.
func lastRead(t store.Task) (last string, made bool) {
	if len(t.Report) == 0 {
		return t.Text, false
	}
	var r factory.Report
	if err := json.Unmarshal(t.Report, &r); err != nil || len(r.Rounds) > 0 || r.Plan.Ready() {
		return t.Text, true
	}
	if r.Plan != nil && r.Plan.Issue != "" {
		return r.Plan.Issue, false
	}
	return t.Text, false
}

// withEdit is the issue of a task for its planner, after what the user wrote in the task when they edited it; reads
// says of when the issue is.
func withEdit(t store.Task, reads, issue string) string {
	if t.IssueRead == "" || strings.TrimSpace(t.Text) == strings.TrimSpace(t.IssueRead) {
		return issue
	}
	return strings.TrimSpace(t.Text) + "\n\n---\nThe user edited the task above in kamar, and what they wrote goes first. " + reads + ":\n\n" + issue
}

// Planned tells an issue handed to kamar with the label the task its planner made of it, which an agent starts on, with
// where the task's page is.
func (l *Linear) Planned(ctx context.Context, id string) {
	t, i, ok := l.issueOf(ctx, id)
	if !ok || !l.handed(i) {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "kamar made this into the task below, which an agent starts on now%s.\n\n", l.page(t.ID))
	b.WriteString(strings.TrimSpace(t.Text))
	l.tell(ctx, t.Issue, b.String())
}

// page is where the user opens a task, as the end of a sentence, or what to run when kamar has no address.
func (l *Linear) page(id string) string {
	if l.Address != nil {
		if page := address.Of(l.Address(), address.Task(id)); page != "" {
			return ": " + page
		}
	}
	return ", as `kamar task " + id + "` shows"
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

// Started moves the Linear issue of a task that started to the state its repository names in kamar.yaml for work
// in progress, unless the issue is further on already. Without one, kamar leaves the issue to Linear's own GitHub
// integration, which moves it as the task's pull request goes, since the pull request names it.
func (l *Linear) Started(ctx context.Context, id string) {
	t, err := l.Store.Get(id)
	if err != nil || !identifier.MatchString(t.Issue) {
		return
	}
	r := l.repoBySource(t.Source)
	if r == nil || r.Linear.Started == "" {
		return
	}
	i, err := l.Client.Issue(ctx, t.Issue)
	if err != nil {
		l.say("%s: %v", t.Issue, err)
		return
	}
	if i.StateType == "backlog" || i.StateType == "unstarted" || i.StateType == "triage" {
		l.moveTo(ctx, i, r.Linear.Started)
	}
}

// moveTo moves an issue to its team's state of that name, unless it is there already.
func (l *Linear) moveTo(ctx context.Context, i linear.Issue, name string) {
	if strings.EqualFold(i.State, name) {
		return
	}
	states, err := l.Client.States(ctx, i.Team)
	if err != nil {
		l.say("%s: %v", i.Identifier, err)
		return
	}
	k := slices.IndexFunc(states, func(s linear.State) bool { return strings.EqualFold(s.Name, name) })
	if k < 0 {
		l.say("%s: team %s has no state named %q", i.Identifier, i.Team, name)
		return
	}
	if err := l.Client.MoveTo(ctx, i.Identifier, states[k]); err != nil {
		l.say("%s: %v", i.Identifier, err)
	}
}

// handed says whether an issue was handed to kamar with the label, the only issues kamar comments on: the others,
// such as those the user starts from the app, only get named by their pull requests.
func (l *Linear) handed(i linear.Issue) bool {
	label := l.Config.Get().Linear.Label
	return label != "" && i.HasLabel(label)
}

// identifier is what a Linear issue is called, such as ENG-123.
var identifier = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*-[0-9]+$`)

// Finished tells an issue handed to kamar with the label how its task went, and moves the issue of a task whose pull
// request opened to the state its repository names in kamar.yaml for review. Without one, Linear's own GitHub
// integration moves it, as the pull request names it.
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
		if t.State == store.Waiting && r.Plan != nil && len(r.Rounds) == 0 {
			l.tell(ctx, t.Issue, Unplanned(r.Plan, l.page(t.ID)))
		} else {
			l.tell(ctx, t.Issue, Outcome(t, r))
		}
	}
	if r := l.repoBySource(t.Source); t.PRURL != "" && r != nil && r.Linear.Review != "" && i.StateType != "completed" && i.StateType != "canceled" {
		l.moveTo(ctx, i, r.Linear.Review)
	}
}

// Unplanned is what kamar tells an issue whose planner found it not ready for an agent: where it is done already, when
// it is, and what the user must answer, at page, before an agent starts.
func Unplanned(p *factory.Plan, page string) string {
	var b strings.Builder
	switch p.Verdict {
	case factory.PlanDone:
		b.WriteString("No agent started on this: it looks done already.\n\n" + p.DoneIn + "\n")
	case factory.PlanContradiction:
		b.WriteString("No agent started on this: it asks for things that cannot all hold.\n")
	default:
		b.WriteString("No agent started on this: it needs a decision of yours first.\n")
	}
	if len(p.Questions) > 0 {
		b.WriteString("\n")
		for k, q := range p.Questions {
			fmt.Fprintf(&b, "%d. %s\n", k+1, q)
		}
	}
	fmt.Fprintf(&b, "\nAnswer in kamar%s, and the planner makes the task again with what you say.", page)
	return b.String()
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

// TaskText is the task an issue makes: its title and its description. The line that links the issue goes in the
// task's pull request, not in the task, for the agent not to copy it into its commits.
func TaskText(i linear.Issue) string {
	text := i.Title
	if d := strings.TrimSpace(i.Description); d != "" {
		text += "\n\n" + d
	}
	return text
}

// RepoFor is the configured repository an issue's task goes to, if kamar.yaml says which.
func (l *Linear) RepoFor(i linear.Issue) *config.Repo { return l.repoFor(i) }

// repoFor is the first configured repository of the issue's team whose project, when it names one, is the issue's.
func (l *Linear) repoFor(i linear.Issue) *config.Repo {
	repos := l.Config.Get().Repos
	for k, r := range repos {
		if Takes(r, i) {
			return &repos[k]
		}
	}
	return nil
}

// Takes says whether an issue is of the team of a repository and, when it names one, of its project. Several
// repositories may take the same issue, and its task goes to the first of them.
func Takes(r config.Repo, i linear.Issue) bool {
	return strings.EqualFold(r.LinearTeam(), i.Team) && (r.Linear.Project == "" || strings.EqualFold(r.Linear.Project, i.Project))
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
