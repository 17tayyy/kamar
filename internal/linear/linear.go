// Package linear reads the issues handed to kamar from Linear's GraphQL API and writes back how they went.
package linear

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/network"
)

// Endpoint is Linear's GraphQL API.
const Endpoint = "https://api.linear.app/graphql"

// ErrNoTeam says Linear has no team of the key given.
var ErrNoTeam = errors.New("linear: there is no team")

// ErrNotFound says Linear has nothing by the reference given, or nothing the key reaches.
var ErrNotFound = errors.New("Entity not found")

// EndpointEnv, when set in kamar's environment, is the address that stands for Linear's API, such as a local Linear
// to try kamar against without the user's.
const EndpointEnv = "KAMAR_LINEAR_API"

// Client calls Linear's API with a personal API key. URL is Linear's own unless a test sets another.
type Client struct {
	Key  string
	URL  string
	HTTP *http.Client
}

// Issue is an issue as kamar takes it: its ids, what it says, where it is and the team and project it belongs to.
type Issue struct {
	ID          string
	Identifier  string
	Title       string
	Description string
	URL         string
	Team        string
	Project     string
	State       string
	// StateType is the kind of state: backlog, unstarted, started, completed or canceled.
	StateType string
	Created   time.Time
	Updated   time.Time
	// Parent is the reference of the issue it is a part of, and ParentTitle its title.
	Parent      string
	ParentTitle string
	// Priority goes from 1, urgent, to 4, low; 0 is none.
	Priority      int
	PriorityLabel string
	Assignee      string
	// Creator is who created the issue.
	Creator string
	Labels  []string
}

// HasLabel says whether the issue carries the label, whatever its case.
func (i Issue) HasLabel(label string) bool {
	for _, l := range i.Labels {
		if strings.EqualFold(l, label) {
			return true
		}
	}
	return false
}

// KeyFile is where kamar keeps its Linear API key: linear-token in kamar's config folder.
func KeyFile() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "linear-token"), nil
}

// ReadKey reads the API key from path, refusing a file others can read.
func ReadKey(path string) (string, error) {
	return config.ReadSecret(path, "create a personal API key in Linear, under Settings, Security & access")
}

const viewerQuery = `query { viewer { name } }`

// Viewer is the name of the person the key belongs to, which also proves the key works.
func (c Client) Viewer(ctx context.Context) (string, error) {
	var out struct {
		Viewer struct{ Name string }
	}
	err := c.query(ctx, viewerQuery, nil, &out)
	return out.Viewer.Name, err
}

// issueFields are what kamar reads of each issue.
const issueFields = "id identifier title description url createdAt updatedAt priority priorityLabel " +
	"parent { identifier title } team { key } project { name } state { name type } assignee { name } creator { name } labels(first: 20) { nodes { name } }"

const issueQuery = `query($id: String!) {
  issue(id: $id) { ` + issueFields + ` }
}`

type issueNode struct {
	ID, Identifier, Title, URL string
	Description                *string
	CreatedAt, UpdatedAt       time.Time
	Priority                   float64
	PriorityLabel              string
	Team                       struct{ Key string }
	Parent                     *struct{ Identifier, Title string }
	Project                    *struct{ Name string }
	State                      struct{ Name, Type string }
	Assignee                   *struct{ Name string }
	Creator                    *struct{ Name string }
	Labels                     struct{ Nodes []struct{ Name string } }
}

func (n issueNode) issue() Issue {
	i := Issue{ID: n.ID, Identifier: n.Identifier, Title: n.Title, URL: n.URL, Team: n.Team.Key, State: n.State.Name, StateType: n.State.Type,
		Created: n.CreatedAt, Updated: n.UpdatedAt, Priority: int(n.Priority), PriorityLabel: n.PriorityLabel}
	if n.Description != nil {
		i.Description = *n.Description
	}
	if n.Parent != nil {
		i.Parent, i.ParentTitle = n.Parent.Identifier, n.Parent.Title
	}
	if n.Project != nil {
		i.Project = n.Project.Name
	}
	if n.Assignee != nil {
		i.Assignee = n.Assignee.Name
	}
	if n.Creator != nil {
		i.Creator = n.Creator.Name
	}
	for _, l := range n.Labels.Nodes {
		i.Labels = append(i.Labels, l.Name)
	}
	return i
}

// Issue reads one issue by its id or identifier, such as ENG-123.
func (c Client) Issue(ctx context.Context, id string) (Issue, error) {
	var out struct{ Issue issueNode }
	err := c.query(ctx, issueQuery, map[string]any{"id": id}, &out)
	return out.Issue.issue(), err
}

const commentsQuery = `query($id: String!) {
  issue(id: $id) { comments(first: 100) { nodes { body createdAt user { name } } } }
}`

// Comment is what someone said on an issue, and when.
type Comment struct {
	Author string
	Body   string
	At     time.Time
}

// Comments reads the comments of an issue named by its id or identifier, oldest first: the latest limit of them.
func (c Client) Comments(ctx context.Context, id string, limit int) ([]Comment, error) {
	var out struct {
		Issue struct {
			Comments struct {
				Nodes []struct {
					Body      string
					CreatedAt time.Time
					User      *struct{ Name string }
				}
			}
		}
	}
	if err := c.query(ctx, commentsQuery, map[string]any{"id": id}, &out); err != nil {
		return nil, err
	}
	var cs []Comment
	for _, n := range out.Issue.Comments.Nodes {
		who := ""
		if n.User != nil {
			who = n.User.Name
		}
		cs = append(cs, Comment{Author: who, Body: n.Body, At: n.CreatedAt})
	}
	slices.SortStableFunc(cs, func(a, b Comment) int { return a.At.Compare(b.At) })
	if len(cs) > limit {
		cs = cs[len(cs)-limit:]
	}
	return cs, nil
}

const labeledQuery = `query($label: String!, $teams: [String!]) {
  issues(first: 100, filter: {
    labels: {some: {name: {eqIgnoreCase: $label}}},
    team: {key: {in: $teams}},
    state: {type: {nin: ["completed", "canceled", "duplicate"]}}
  }) {
    nodes { ` + issueFields + ` }
  }
}`

// Labeled returns the open issues of the teams that carry the label, as kamar's hand-off.
func (c Client) Labeled(ctx context.Context, label string, teams []string) ([]Issue, error) {
	var out struct {
		Issues struct{ Nodes []issueNode }
	}
	if err := c.query(ctx, labeledQuery, map[string]any{"label": label, "teams": teams}, &out); err != nil {
		return nil, err
	}
	issues := make([]Issue, 0, len(out.Issues.Nodes))
	for _, n := range out.Issues.Nodes {
		issues = append(issues, n.issue())
	}
	return issues, nil
}

const commentMutation = `mutation($issue: String!, $body: String!) {
  commentCreate(input: {issueId: $issue, body: $body}) { success }
}`

// Comment writes a comment, in Markdown, on an issue named by its id or identifier.
func (c Client) Comment(ctx context.Context, issue, body string) error {
	var out struct {
		CommentCreate struct{ Success bool }
	}
	if err := c.query(ctx, commentMutation, map[string]any{"issue": issue, "body": body}, &out); err != nil {
		return err
	}
	if !out.CommentCreate.Success {
		return fmt.Errorf("linear: the comment on %s was not created", issue)
	}
	return nil
}

const statesQuery = `query($team: String!, $name: String!) {
  workflowStates(filter: {team: {key: {eq: $team}}, name: {eqIgnoreCase: $name}}) { nodes { id name } }
}`

const moveMutation = `mutation($issue: String!, $state: String!) {
  issueUpdate(id: $issue, input: {stateId: $state}) { success }
}`

// Move puts an issue of a team in the team's state of that name.
func (c Client) Move(ctx context.Context, issue, team, state string) error {
	var states struct {
		WorkflowStates struct {
			Nodes []struct{ ID, Name string }
		}
	}
	if err := c.query(ctx, statesQuery, map[string]any{"team": team, "name": state}, &states); err != nil {
		return err
	}
	if len(states.WorkflowStates.Nodes) == 0 {
		return fmt.Errorf("linear: team %s has no state named %q", team, state)
	}
	var out struct {
		IssueUpdate struct{ Success bool }
	}
	if err := c.query(ctx, moveMutation, map[string]any{"issue": issue, "state": states.WorkflowStates.Nodes[0].ID}, &out); err != nil {
		return err
	}
	if !out.IssueUpdate.Success {
		return fmt.Errorf("linear: %s did not move to %s", issue, state)
	}
	return nil
}

// State is one of a team's workflow states: its kind is backlog, unstarted, started, completed or canceled, and
// Position orders them as the team's board does.
type State struct {
	ID       string
	Name     string
	Type     string
	Position float64
}

const teamStatesQuery = `query($team: String!) {
  workflowStates(filter: {team: {key: {eq: $team}}}) { nodes { id name type position } }
}`

// States are a team's workflow states, in the team's order.
func (c Client) States(ctx context.Context, team string) ([]State, error) {
	var out struct {
		WorkflowStates struct{ Nodes []State }
	}
	if err := c.query(ctx, teamStatesQuery, map[string]any{"team": team}, &out); err != nil {
		return nil, err
	}
	states := out.WorkflowStates.Nodes
	slices.SortStableFunc(states, func(a, b State) int { return cmp.Compare(a.Position, b.Position) })
	return states, nil
}

// MoveTo puts an issue in a state, by the state's id.
func (c Client) MoveTo(ctx context.Context, issue string, state State) error {
	var out struct {
		IssueUpdate struct{ Success bool }
	}
	if err := c.query(ctx, moveMutation, map[string]any{"issue": issue, "state": state.ID}, &out); err != nil {
		return err
	}
	if !out.IssueUpdate.Success {
		return fmt.Errorf("linear: %s did not move to %s", issue, state.Name)
	}
	return nil
}

func (c Client) query(ctx context.Context, query string, vars map[string]any, out any) error {
	err := c.ask(ctx, query, vars, out)
	if u := (network.Unsure{}); errors.As(err, &u) {
		return u.Err
	}
	return err
}

// ask is query for what changes something: its error is network.Unsure when Linear may have done it.
func (c Client) ask(ctx context.Context, query string, vars map[string]any, out any) error {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	url := c.URL
	if url == "" {
		url = cmp.Or(os.Getenv(EndpointEnv), Endpoint)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", c.Key)
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		if network.Unsent(err) {
			return fmt.Errorf("linear: %w", err)
		}
		return network.Unsure{Err: fmt.Errorf("linear: %w", err)}
	}
	defer resp.Body.Close()
	unsure := func(err error) error {
		if resp.StatusCode/100 == 4 {
			return err
		}
		return network.Unsure{Err: err}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return unsure(fmt.Errorf("linear: %w", err))
	}
	var envelope struct {
		Data   json.RawMessage
		Errors []struct{ Message string }
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return unsure(fmt.Errorf("linear: %s: %s", resp.Status, strings.TrimSpace(string(data))))
	}
	if len(envelope.Errors) > 0 {
		err := fmt.Errorf("linear: %s", envelope.Errors[0].Message)
		if rest, ok := strings.CutPrefix(envelope.Errors[0].Message, ErrNotFound.Error()); ok {
			err = fmt.Errorf("linear: %w%s", ErrNotFound, rest)
		}
		if resp.StatusCode >= http.StatusInternalServerError {
			return unsure(err)
		}
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return unsure(fmt.Errorf("linear: %s", resp.Status))
	}
	if err := json.Unmarshal(envelope.Data, out); err != nil {
		return unsure(err)
	}
	return nil
}

// reference is a word that may name an issue, as ENG-12 does, or its number alone.
var reference = regexp.MustCompile(`^(?:([A-Za-z][A-Za-z0-9]*)-|#)?([0-9]{1,9})$`)

// Open returns the open issues of the teams, or the ones assigned to the key's owner when no team is given, the
// most recently updated first; with a term, only those with each of its words in their title or as their reference.
func (c Client) Open(ctx context.Context, teams []string, term string, first int) ([]Issue, error) {
	filter := []string{`state: {type: {nin: ["completed", "canceled", "duplicate"]}}`}
	vars := map[string]any{"first": first}
	params := []string{"$first: Int!"}
	if len(teams) > 0 {
		filter = append(filter, "team: {key: {in: $teams}}")
		vars["teams"] = teams
		params = append(params, "$teams: [String!]")
	} else {
		filter = append(filter, "assignee: {isMe: {eq: true}}")
	}
	var words []string
	for i, word := range strings.Fields(term) {
		n := ""
		if i > 0 {
			n = strconv.Itoa(i + 1)
		}
		vars["term"+n] = word
		params = append(params, "$term"+n+": String!")
		has := "{title: {containsIgnoreCase: $term" + n + "}}"
		if m := reference.FindStringSubmatch(word); m != nil {
			number, _ := strconv.Atoi(m[2])
			vars["number"+n] = number
			params = append(params, "$number"+n+": Float!")
			is := "number: {eq: $number" + n + "}"
			if m[1] != "" {
				vars["team"+n] = m[1]
				params = append(params, "$team"+n+": String!")
				is += ", team: {key: {eqIgnoreCase: $team" + n + "}}"
			}
			has = "{or: [" + has + ", {" + is + "}]}"
		}
		words = append(words, has)
	}
	if len(words) > 0 {
		filter = append(filter, "and: ["+strings.Join(words, ", ")+"]")
	}
	query := "query(" + strings.Join(params, ", ") + ") {\n  issues(first: $first, orderBy: updatedAt, filter: {" + strings.Join(filter, ", ") +
		"}) {\n    nodes { " + issueFields + " }\n  }\n}"
	var out struct {
		Issues struct{ Nodes []issueNode }
	}
	if err := c.query(ctx, query, vars, &out); err != nil {
		return nil, err
	}
	issues := make([]Issue, 0, len(out.Issues.Nodes))
	for _, n := range out.Issues.Nodes {
		issues = append(issues, n.issue())
	}
	return issues, nil
}

// queuePage is how many issues Queue asks Linear for at a time: as many as Open's query has always asked for, which
// keeps each page within the complexity Linear allows.
const queuePage = 100

// queueMost is how many issues Queue reads at most, so that a workspace with thousands of open issues stops somewhere.
const queueMost = 2000

// Queue returns the open issues the key's owner could take, the most recently updated first: of the teams, those
// assigned to them or to nobody, since those assigned to someone else are that person's; with no team, those assigned
// to them, in every team. It reads page after page, up to queueMost.
func (c Client) Queue(ctx context.Context, teams []string) ([]Issue, error) {
	filter := `state: {type: {nin: ["completed", "canceled", "duplicate"]}}, assignee: {isMe: {eq: true}}`
	params := "$first: Int!, $after: String"
	vars := map[string]any{"first": queuePage}
	if len(teams) > 0 {
		filter = `state: {type: {nin: ["completed", "canceled", "duplicate"]}}, team: {key: {in: $teams}}, ` +
			`or: [{assignee: {isMe: {eq: true}}}, {assignee: {null: true}}]`
		params += ", $teams: [String!]"
		vars["teams"] = teams
	}
	query := "query(" + params + ") {\n  issues(first: $first, after: $after, orderBy: updatedAt, filter: {" + filter +
		"}) {\n    nodes { " + issueFields + " }\n    pageInfo { hasNextPage endCursor }\n  }\n}"
	var issues []Issue
	for {
		var out struct {
			Issues struct {
				Nodes    []issueNode
				PageInfo struct {
					HasNextPage bool
					EndCursor   string
				}
			}
		}
		if err := c.query(ctx, query, vars, &out); err != nil {
			return nil, err
		}
		for _, n := range out.Issues.Nodes {
			issues = append(issues, n.issue())
		}
		next := out.Issues.PageInfo
		if !next.HasNextPage || next.EndCursor == "" || len(out.Issues.Nodes) == 0 || len(issues) >= queueMost {
			break
		}
		vars["after"] = next.EndCursor
	}
	slices.SortStableFunc(issues, func(a, b Issue) int { return b.Updated.Compare(a.Updated) })
	return issues, nil
}

// TeamKeys lists the keys of the Linear teams the key reaches, such as ENG.
func (c Client) TeamKeys(ctx context.Context) ([]string, error) {
	var out struct {
		Teams struct{ Nodes []struct{ Key string } }
	}
	if err := c.query(ctx, `query { teams(first: 250) { nodes { key } } }`, nil, &out); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(out.Teams.Nodes))
	for _, t := range out.Teams.Nodes {
		keys = append(keys, t.Key)
	}
	return keys, nil
}

const closingsQuery = `query($team: String!, $numbers: [Float!]) {
  issues(first: 250, includeArchived: true, filter: {team: {key: {eq: $team}}, number: {in: $numbers}}) {
    nodes { identifier url completedAt canceledAt state { name type } }
  }
}`

// Closing is where an issue stands, and when it was done or cancelled, if it was.
type Closing struct {
	Identifier string
	URL        string
	State      string
	Type       string
	ClosedAt   time.Time
}

// Closings reads where the issues among ids such as ENG-76 stand, by identifier; ids Linear does not have are left out.
func (c Client) Closings(ctx context.Context, ids []string) (map[string]Closing, error) {
	byTeam := map[string][]int{}
	for _, id := range ids {
		team, number, _ := strings.Cut(id, "-")
		n, err := strconv.Atoi(number)
		if err != nil || team == "" {
			return nil, fmt.Errorf("%q is not an issue's identifier", id)
		}
		byTeam[team] = append(byTeam[team], n)
	}
	out := map[string]Closing{}
	for team, numbers := range byTeam {
		for chunk := range slices.Chunk(numbers, 250) {
			var got struct {
				Issues struct {
					Nodes []struct {
						Identifier  string
						URL         string
						CompletedAt *time.Time
						CanceledAt  *time.Time
						State       struct{ Name, Type string }
					}
				}
			}
			if err := c.query(ctx, closingsQuery, map[string]any{"team": team, "numbers": chunk}, &got); err != nil {
				return nil, err
			}
			for _, n := range got.Issues.Nodes {
				cl := Closing{Identifier: n.Identifier, URL: n.URL, State: n.State.Name, Type: n.State.Type}
				switch {
				case n.CompletedAt != nil:
					cl.ClosedAt = *n.CompletedAt
				case n.CanceledAt != nil:
					cl.ClosedAt = *n.CanceledAt
				}
				out[n.Identifier] = cl
			}
		}
	}
	return out, nil
}

const titledQuery = `query($team: String!, $title: String!, $since: DateTimeOrDuration!) {
  issues(first: 50, filter: {team: {key: {eq: $team}}, title: {eq: $title}, createdAt: {gte: $since}}) { nodes { ` + issueFields + ` } }
}`

// Titled returns the issues of the team with that key created since then with that title.
func (c Client) Titled(ctx context.Context, team, title string, since time.Time) ([]Issue, error) {
	var out struct{ Issues struct{ Nodes []issueNode } }
	vars := map[string]any{"team": team, "title": title, "since": since.UTC().Format(time.RFC3339)}
	if err := c.query(ctx, titledQuery, vars, &out); err != nil {
		return nil, err
	}
	var issues []Issue
	for _, n := range out.Issues.Nodes {
		if n.Title == title && n.Team.Key == team {
			issues = append(issues, n.issue())
		}
	}
	return issues, nil
}

// It asks for one team: Linear counts the labels once for each team asked for, 50 if it does not say, and refuses it.
const teamLabelsQuery = `query($team: String!) {
  teams(first: 1, filter: {key: {eq: $team}}) { nodes { id labels(first: 250) { nodes { id name } } } }
  issueLabels(first: 250, filter: {team: {null: true}}) { nodes { id name } }
}`

const createMutation = `mutation($input: IssueCreateInput!) {
  issueCreate(input: $input) { success issue { ` + issueFields + ` } }
}`

// Create makes an issue in the team with that key, such as ENG, with its text in Markdown and the labels of those
// names, the team's or the workspace's, whatever their case. It returns the issue, and the labels it did not find,
// which it leaves out.
func (c Client) Create(ctx context.Context, team, title, body string, labels []string) (Issue, []string, error) {
	type label struct{ ID, Name string }
	var found struct {
		Teams struct {
			Nodes []struct {
				ID     string
				Labels struct{ Nodes []label }
			}
		}
		IssueLabels struct{ Nodes []label }
	}
	if err := c.query(ctx, teamLabelsQuery, map[string]any{"team": team}, &found); err != nil {
		return Issue{}, nil, err
	}
	if len(found.Teams.Nodes) == 0 {
		return Issue{}, nil, fmt.Errorf("%w %s", ErrNoTeam, team)
	}
	known := slices.Concat(found.Teams.Nodes[0].Labels.Nodes, found.IssueLabels.Nodes)
	ids, missing := []string{}, []string(nil)
	for _, name := range labels {
		i := slices.IndexFunc(known, func(l label) bool { return strings.EqualFold(l.Name, strings.TrimSpace(name)) })
		if i < 0 {
			missing = append(missing, name)
			continue
		}
		if !slices.Contains(ids, known[i].ID) {
			ids = append(ids, known[i].ID)
		}
	}
	input := map[string]any{"teamId": found.Teams.Nodes[0].ID, "title": title, "description": body, "labelIds": ids}
	var out struct {
		IssueCreate struct {
			Success bool
			Issue   *issueNode
		}
	}
	if err := c.ask(ctx, createMutation, map[string]any{"input": input}, &out); err != nil {
		return Issue{}, missing, err
	}
	if !out.IssueCreate.Success || out.IssueCreate.Issue == nil {
		return Issue{}, missing, fmt.Errorf("linear: the issue %q was not created", title)
	}
	return out.IssueCreate.Issue.issue(), missing, nil
}
