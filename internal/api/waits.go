package api

import (
	"fmt"
	"strings"

	"github.com/17tayyy/kamar/internal/repos"
	"github.com/17tayyy/kamar/internal/store"
)

// inboxReads is what the inbox reads of kamar to know what waits for the user, as its API gives it: the status, the
// open pull requests, the decisions of pull requests, the setups proposed and the conversations. The app counts the
// same in ui/src/data/waits.ts, and testdata/waits.json holds the two to the same keys.
type inboxReads struct {
	Status      statusRead      `json:"status"`
	Open        []pullRead      `json:"open"`
	Decisions   []pullQuestions `json:"decisions"`
	Suggestions []setupRead     `json:"suggestions"`
	Chats       []chatRead      `json:"chats"`
}

type statusRead struct {
	Waiting   []taskRead `json:"waiting_for_user"`
	Ended     []taskRead `json:"ended_last_day"`
	Asking    []taskRead `json:"asking_ok"`
	Proposals []struct {
		ID    string `json:"id"`
		Items []struct {
			Kind string `json:"kind"`
		} `json:"items"`
	} `json:"proposals_waiting"`
	Repos []struct {
		Repo string `json:"repo"`
	} `json:"repos"`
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
	WaitsTurn *struct{} `json:"waits_turn"`
}

type setupRead struct {
	Repo    string `json:"repo"`
	Source  string `json:"source"`
	State   string `json:"state"`
	Blocked bool   `json:"blocked"`
	At      string `json:"at"`
}

type chatRead struct {
	ID    string   `json:"id"`
	State string   `json:"state"`
	Asks  *askRead `json:"asks"`
}

type askRead struct {
	Request string `json:"request"`
}

// keys are the inbox's keys of what waits for the user, those the user marks it with.
func (in inboxReads) keys() []string {
	known := map[string]bool{}
	for _, r := range in.Status.Repos {
		known[strings.ToLower(r.Repo)] = true
	}
	kept := func(name string) bool { return name == "" || known[strings.ToLower(name)] }
	var keys []string
	for _, t := range in.Status.Waiting {
		if t.State == string(store.Waiting) && kept(t.Repo) {
			what := t.Question
			if what == "" {
				what = t.Secret
			}
			keys = append(keys, "ask:"+t.ID+":"+what)
		}
	}
	for _, t := range in.Status.Ended {
		if t.State == string(store.NeedsHuman) && kept(t.Repo) {
			keys = append(keys, "task:"+t.ID+":"+t.Ended)
		}
	}
	for _, t := range in.Status.Asking {
		if kept(t.Repo) {
			keys = append(keys, "scheduled:"+t.ID)
		}
	}
	for _, p := range in.Status.Proposals {
		// One that only has notes for the brain is kamar's to decide.
		for _, it := range p.Items {
			if it.Kind != store.ItemNote {
				keys = append(keys, "proposal:"+p.ID)
				break
			}
		}
	}
	for _, c := range in.Chats {
		if c.State == string(store.ChatWaiting) && c.Asks != nil {
			keys = append(keys, "chat:"+c.ID+":"+c.Asks.Request)
		}
	}
	for _, pq := range in.Decisions {
		if kept(pq.Repo) {
			keys = append(keys, decisionsKey(pq))
		}
	}
	for _, sg := range in.Suggestions {
		if (repos.Suggestion{State: sg.State, Blocked: sg.Blocked}).Waits() && kept(sg.Repo) {
			keys = append(keys, "setup:"+sg.Source+":"+sg.At)
		}
	}
	for _, p := range in.Open {
		if name, _, _ := strings.Cut(p.Pull, "#"); kept(name) && p.WaitsTurn == nil {
			keys = append(keys, fmt.Sprintf("pull:%s:%d:%d:%s", p.Pull, p.Additions, p.Deletions, p.State))
		}
	}
	return keys
}
