package api

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/repos"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// inboxReads is what the inbox reads of kamar to know what waits for the user, as its API gives it: the status, the
// open pull requests, the decisions of pull requests and the setups proposed.
type inboxReads struct {
	Status      statusRead      `json:"status"`
	Open        []pullRead      `json:"open"`
	Decisions   []pullQuestions `json:"decisions"`
	Suggestions []setupRead     `json:"suggestions"`
}

type statusRead struct {
	Waiting   []taskRead     `json:"waiting_for_user"`
	Ended     []taskRead     `json:"ended_last_day"`
	Asking    []taskRead     `json:"asking_ok"`
	Proposals []proposalRead `json:"proposals_waiting"`
	Repos     []repoRead     `json:"repos"`
}

type repoRead struct {
	Repo string `json:"repo"`
}

type proposalRead struct {
	ID    string     `json:"id"`
	Items []itemRead `json:"items"`
	// why, at and missing, and what each item says, are only for the board. Missing are the issues of one the user approved
	// that were not created.
	why     string
	at      time.Time
	missing *boardMissing
}

type itemRead struct {
	Kind string `json:"kind"`
	repo string
	// says is the task it is, or the title of the issue of a defect a task learned.
	says string
}

type taskRead struct {
	ID       string `json:"id"`
	Repo     string `json:"repo"`
	State    string `json:"state"`
	Ended    string `json:"ended"`
	Question string `json:"question"`
	Secret   string `json:"secret"`
}

type pullRead struct {
	Pull      string `json:"pull"`
	State     string `json:"state"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	// WaitsTurn is set while kamar has yet to have its task bring it up to date with its base: it is not the user's.
	WaitsTurn *watch.Waiting `json:"waits_turn"`
	// task is the one that opened it, and goesOn says it has not ended: until it does, there is nothing for the user to
	// review. Only for the board.
	task   string
	goesOn bool
}

type setupRead struct {
	Repo    string `json:"repo"`
	Source  string `json:"source"`
	State   string `json:"state"`
	Blocked bool   `json:"blocked"`
	At      string `json:"at"`
}

// wait is one thing that waits for the user: its key, its kind, and where it is in what
// inboxReads has of that kind.
type wait struct {
	key  string
	kind waitKind
	at   int
}

type waitKind string

const (
	waitAsk       waitKind = "ask"
	waitTask      waitKind = "task"
	waitScheduled waitKind = "scheduled"
	waitProposal  waitKind = "proposal"
	waitDecisions waitKind = "decisions"
	waitSetup     waitKind = "setup"
	waitPull      waitKind = "pull"
)

// workOf is the work a wait is of: its task, or a pull request no task of kamar's opened; none for a proposal or a setup.
func (in inboxReads) workOf(w wait) string {
	task, pull := "", ""
	switch w.kind {
	case waitAsk:
		task = in.Status.Waiting[w.at].ID
	case waitTask:
		task = in.Status.Ended[w.at].ID
	case waitScheduled:
		task = in.Status.Asking[w.at].ID
	case waitDecisions:
		task, pull = in.Decisions[w.at].Task, in.Decisions[w.at].Pull
	case waitPull:
		task, pull = in.Open[w.at].task, in.Open[w.at].Pull
	}
	if task != "" {
		return task
	}
	return strings.ToLower(pull)
}

// byWork puts together what waits of the same work, such as a question and the pull request of its task: the board has
// it in one card, and the frame counts it once.
func (in inboxReads) byWork(all []wait) [][]wait {
	var out [][]wait
	at := map[string]int{}
	for _, w := range all {
		work := in.workOf(w)
		if i, ok := at[work]; ok && work != "" {
			out[i] = append(out[i], w)
			continue
		}
		at[work] = len(out)
		out = append(out, []wait{w})
	}
	return out
}

func (in inboxReads) waits() []wait {
	known := map[string]bool{}
	for _, r := range in.Status.Repos {
		known[strings.ToLower(r.Repo)] = true
	}
	kept := func(name string) bool { return name == "" || known[strings.ToLower(name)] }
	var out []wait
	add := func(kind waitKind, at int, key string) { out = append(out, wait{key, kind, at}) }
	for i, t := range in.Status.Waiting {
		if t.State == string(store.Waiting) && kept(t.Repo) {
			what := t.Question
			if what == "" {
				what = t.Secret
			}
			add(waitAsk, i, "ask:"+t.ID+":"+what)
		}
	}
	for i, t := range in.Status.Ended {
		if t.State == string(store.NeedsHuman) && kept(t.Repo) {
			add(waitTask, i, "task:"+t.ID+":"+t.Ended)
		}
	}
	for i, t := range in.Status.Asking {
		if kept(t.Repo) {
			add(waitScheduled, i, "scheduled:"+t.ID)
		}
	}
	for i, p := range in.Status.Proposals {
		// One that only has notes for the brain is kamar's to decide.
		for _, it := range p.Items {
			if it.Kind != store.ItemNote {
				add(waitProposal, i, "proposal:"+p.ID)
				break
			}
		}
	}
	for i, pq := range in.Decisions {
		if kept(pq.Repo) {
			add(waitDecisions, i, decisionsKey(pq))
		}
	}
	for i, sg := range in.Suggestions {
		if (repos.Suggestion{State: sg.State, Blocked: sg.Blocked}).Waits() && kept(sg.Repo) {
			add(waitSetup, i, "setup:"+sg.Source+":"+sg.At)
		}
	}
	for i, p := range in.Open {
		if name, _, _ := strings.Cut(p.Pull, "#"); kept(name) && p.WaitsTurn == nil && !p.goesOn {
			add(waitPull, i, p.key())
		}
	}
	return out
}

func (p pullRead) key() string {
	return fmt.Sprintf("pull:%s:%d:%d:%s", p.Pull, p.Additions, p.Deletions, p.State)
}

// pullOf is the open pull request of a task that goes on.
func (in inboxReads) pullOf(task string) (pullRead, bool) {
	i := slices.IndexFunc(in.Open, func(p pullRead) bool { return p.goesOn && p.task == task })
	if i < 0 {
		return pullRead{}, false
	}
	return in.Open[i], true
}

// turns are the pull requests that wait for their turn to catch up with their base, and not for the user: the board has
// them under way.
func (in inboxReads) turns() []wait {
	var out []wait
	for i, p := range in.Open {
		if p.WaitsTurn != nil {
			out = append(out, wait{p.key(), waitPull, i})
		}
	}
	return out
}
