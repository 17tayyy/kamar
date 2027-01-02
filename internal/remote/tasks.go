package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
)

// Task is a task as kamar's server lists it.
type Task struct {
	ID         string     `json:"id"`
	State      string     `json:"state"`
	Repo       string     `json:"repo"`
	Issue      string     `json:"issue"`
	Task       string     `json:"task"`
	PR         string     `json:"pr"`
	Created    *time.Time `json:"created"`
	Started    *time.Time `json:"started"`
	Ended      *time.Time `json:"ended"`
	Why        string     `json:"why"`
	Machine    string     `json:"machine"`
	Publishing bool       `json:"publishing"`
	Question   string     `json:"question"`
	Secret     string     `json:"secret"`
	Start      string     `json:"start"`
	After      []string   `json:"after"`
	// StartsAlone says the factory working alone starts it from the backlog on its own.
	StartsAlone bool `json:"starts_alone"`
}

// TaskDetail is a task whole as kamar's server tells it: what it asked for and each round of its agent.
type TaskDetail struct {
	Task
	Source  string      `json:"source"`
	Base    string      `json:"base"`
	Asked   string      `json:"asked"`
	Branch  string      `json:"branch"`
	Commits []string    `json:"commits"`
	Changes string      `json:"changes"`
	Rounds  []TaskRound `json:"rounds"`
	// ReportOnly says the task ends with its agent's report instead of a change: Report is that report, Issues the issues it
	// proposes and Unpublished what its agent changed all the same.
	ReportOnly  bool                 `json:"report_only"`
	Report      string               `json:"report"`
	Issues      []factory.IssueDraft `json:"issues"`
	Unpublished []string             `json:"unpublished"`
	// SecretsRead, SecretsHosted and SecretLeaks are as ReadSecrets, HostedSecrets and Leaks of the task's report.
	SecretsRead   []string           `json:"secrets_read"`
	SecretsHosted []string           `json:"secrets_hosted"`
	SecretLeaks   []secretproxy.Leak `json:"secret_leaks"`
}

// TaskRound is a round of a task's agent, with its gates and the reviewer's verdict.
type TaskRound struct {
	Number       int    `json:"number"`
	AgentSaid    string `json:"agent_said"`
	AgentStopped string `json:"agent_stopped"`
	AgentAsked   string `json:"agent_asked"`
	Turns        int    `json:"turns"`
	Committed    bool   `json:"committed_by_kamar"`
	Gates        []struct {
		Name     string `json:"name"`
		Passed   bool   `json:"passed"`
		TimedOut bool   `json:"timed_out"`
		Output   string `json:"output"`
		Skipped  string `json:"skipped"`
	} `json:"gates"`
	Review *struct {
		Approved bool              `json:"approved"`
		Summary  string            `json:"summary"`
		Findings []factory.Finding `json:"findings"`
		Problem  string            `json:"problem"`
	} `json:"review"`
}

// Tasks lists the latest tasks of kamar's server, newest first, only those in state when it is not empty.
func (c Client) Tasks(ctx context.Context, state string, limit int) ([]Task, error) {
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if state != "" {
		q.Set("state", state)
	}
	var out []Task
	_, err := c.do(ctx, http.MethodGet, "/api/tasks?"+q.Encode(), "", nil, &out)
	return out, err
}

// Task reads a task of kamar's server whole.
func (c Client) Task(ctx context.Context, id string) (TaskDetail, error) {
	var out TaskDetail
	_, err := c.do(ctx, http.MethodGet, "/api/tasks/"+url.PathEscape(id), "", nil, &out)
	return out, err
}

type proposal struct {
	ID           string       `json:"id"`
	Conversation string       `json:"conversation"`
	Task         string       `json:"task"`
	Why          string       `json:"why"`
	State        string       `json:"state"`
	ReplacedBy   string       `json:"replaced_by"`
	Items        []store.Item `json:"items"`
	Created      time.Time    `json:"created"`
	Decided      *time.Time   `json:"decided"`
	Missed       *time.Time   `json:"missed"`
}

func (p proposal) proposal() store.Proposal {
	out := store.Proposal{ID: p.ID, Conversation: p.Conversation, Task: p.Task, Why: p.Why, State: store.ProposalState(p.State),
		ReplacedBy: p.ReplacedBy, Items: p.Items, Created: p.Created}
	if p.Decided != nil {
		out.Decided = *p.Decided
	}
	if p.Missed != nil {
		out.Missed = *p.Missed
	}
	return out
}

// Proposals lists the latest proposals of kamar's server that wait for the user, newest first, or all of them.
func (c Client) Proposals(ctx context.Context, all bool) ([]store.Proposal, error) {
	path := "/api/proposals"
	if all {
		path += "?all=1"
	}
	var in []proposal
	if _, err := c.do(ctx, http.MethodGet, path, "", nil, &in); err != nil {
		return nil, err
	}
	out := make([]store.Proposal, 0, len(in))
	for _, p := range in {
		out = append(out, p.proposal())
	}
	return out, nil
}

// Proposal reads a proposal of kamar's server, by its id or the start of it.
func (c Client) Proposal(ctx context.Context, id string) (store.Proposal, error) {
	var out proposal
	_, err := c.do(ctx, http.MethodGet, "/api/proposals/"+url.PathEscape(id), "", nil, &out)
	return out.proposal(), err
}

// Decide settles a proposal of kamar's server as the user decided it: approved with the items of keep, numbered from
// 1, or rejected when keep is empty; start queues the tasks it approves at once.
func (c Client) Decide(ctx context.Context, id string, keep []int, start bool) (store.Proposal, error) {
	if keep == nil {
		keep = []int{}
	}
	var out proposal
	err := c.post(ctx, "/api/proposals/"+url.PathEscape(id)+"/decide", map[string]any{"keep": keep, "start": start}, &out)
	return out.proposal(), err
}

// SetStart changes how a task of kamar's server's backlog starts: its start mode, the tasks it goes after, and its
// place in the backlog from 1, each only when given.
func (c Client) SetStart(ctx context.Context, id string, start *string, after *[]string, position *int) (Task, error) {
	in := map[string]any{}
	if start != nil {
		in["start_mode"] = *start
	}
	if after != nil {
		in["after"] = *after
	}
	if position != nil {
		in["position"] = *position
	}
	body, err := json.Marshal(in)
	if err != nil {
		return Task{}, err
	}
	var out Task
	_, err = c.do(ctx, http.MethodPost, "/api/tasks/"+url.PathEscape(id)+"/start-mode", "application/json", body, &out)
	return out, err
}

// Unqueue puts a queued task of kamar's server that has not started back in its backlog.
func (c Client) Unqueue(ctx context.Context, id string) (Task, error) {
	var out Task
	err := c.post(ctx, "/api/tasks/"+url.PathEscape(id)+"/unqueue", map[string]any{}, &out)
	return out, err
}

// Edit rewrites what a task of kamar's server's backlog asks, by its whole id.
func (c Client) Edit(ctx context.Context, id, text string) error {
	return c.post(ctx, "/api/tasks/"+url.PathEscape(id)+"/edit", map[string]any{"text": text}, nil)
}
