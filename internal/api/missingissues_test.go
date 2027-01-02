package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/linear"
	failures "github.com/17tayyy/kamar/internal/network"
	"github.com/17tayyy/kamar/internal/store"
)

func init() { failures.Waits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond} }

// trackers are a Linear and a GitHub that refuse the issues whose title refused has, and lose the answer of those of lost.
type trackers struct {
	sync.Mutex
	refused, lost map[string]bool
	created       []string
	// asked, when set, hears of each issue before it is answered, and let lets it be.
	asked, let chan string
}

func (tr *trackers) set(refused, lost []string) {
	tr.Lock()
	defer tr.Unlock()
	tr.refused, tr.lost = map[string]bool{}, map[string]bool{}
	for _, title := range refused {
		tr.refused[title] = true
	}
	for _, title := range lost {
		tr.lost[title] = true
	}
}

func (tr *trackers) made() string {
	tr.Lock()
	defer tr.Unlock()
	return strings.Join(tr.created, ", ")
}

// takes says whether an issue is created, or answers that it is not.
func (tr *trackers) takes(w http.ResponseWriter, title, no string, status int) bool {
	tr.Lock()
	asked := tr.asked
	tr.Unlock()
	if asked != nil {
		asked <- title
		<-tr.let
	}
	tr.Lock()
	defer tr.Unlock()
	if tr.lost[title] {
		c, _, _ := w.(http.Hijacker).Hijack()
		c.Close()
		return false
	}
	if tr.refused[title] {
		w.WriteHeader(status)
		w.Write([]byte(no))
		return false
	}
	tr.created = append(tr.created, title)
	return true
}

func withTrackers(t *testing.T) (*kit, *trackers) {
	t.Helper()
	k, tr := setupLists(t), &trackers{let: make(chan string)}
	lin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c struct {
			Query     string
			Variables struct{ Input struct{ Title string } }
		}
		json.NewDecoder(r.Body).Decode(&c)
		switch title := c.Variables.Input.Title; {
		case strings.Contains(c.Query, "teams("):
			w.Write([]byte(`{"data":{"teams":{"nodes":[{"id":"team-ops","labels":{"nodes":[]}}]},"issueLabels":{"nodes":[]}}}`))
		case strings.Contains(c.Query, "createdAt: {gte"):
			w.Write([]byte(`{"data":{"issues":{"nodes":[]}}}`))
		case tr.takes(w, title, `{"errors":[{"message":"Query too complex"}]}`, http.StatusOK):
			fmt.Fprintf(w, `{"data":{"issueCreate":{"success":true,"issue":{"id":"u","identifier":"OPS-1","title":%q,"url":"https://linear.example/OPS-1","team":{"key":"OPS"},"state":{"name":"Backlog"}}}}}`, title)
		}
	}))
	t.Cleanup(lin.Close)
	t.Setenv(linear.EndpointEnv, lin.URL)
	k.s.Strange.LinearKey = func() (string, error) { return "key", nil }
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Title string }
		json.NewDecoder(r.Body).Decode(&in)
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
		} else if tr.takes(w, in.Title, `{"message":"Validation Failed"}`, http.StatusUnprocessableEntity) {
			w.WriteHeader(http.StatusCreated)
			fmt.Fprintf(w, `{"number":12,"title":%q,"state":"open","html_url":"https://github.com/acme/api/issues/12"}`, in.Title)
		}
	}))
	t.Cleanup(hub.Close)
	k.s.Strange.GitHub = func(context.Context, string) (github.Repo, github.Client, error) {
		r, _ := github.Named("acme/api")
		return r, github.Client{Token: "t", API: hub.URL}, nil
	}
	return k, tr
}

func issueInLinear(title string) store.Item {
	return store.Item{Kind: store.ItemIssue, Title: title, Team: "OPS", Body: "x", Source: listSource}
}

func issueOnGitHub(title string) store.Item {
	return store.Item{Kind: store.ItemIssue, Title: title, Repo: "acme/api", Body: "x", Source: listSource}
}

func (k *kit) proposes(items ...store.Item) string {
	k.t.Helper()
	p, err := k.s.Store.Propose(store.Proposal{Why: "What the report found", Items: items})
	if err != nil {
		k.t.Fatal(err)
	}
	return p.ID
}

// posts has the app do something with a proposal, and waits until kamar has none of its issues left to create.
func (k *kit) posts(id, does, body string) {
	k.t.Helper()
	if code, got := k.do("POST", "/api/proposals/"+id+"/"+does, body); code != http.StatusOK {
		k.t.Fatalf("%s = %d %s", does, code, got)
	}
	k.s.turns.Wait()
}

// waitsIn are the places that say a proposal waits for the user, which is all of them or none.
func (k *kit) waitsIn(id string) string {
	k.t.Helper()
	var in []string
	if slices.ContainsFunc(k.board("").Waiting, func(c boardWait) bool { return c.Proposal == id }) {
		in = append(in, "inbox")
	}
	if k.frame().Waiting == 1 {
		in = append(in, "number")
	}
	if k.s.waitingCount(context.Background()) == 1 {
		in = append(in, "summary")
	}
	if strings.Contains(k.list("status {}"), id) {
		in = append(in, "status")
	}
	if strings.Contains(k.list("/api/proposals"), id) {
		in = append(in, "proposals")
	}
	return strings.Join(in, " ")
}

const everywhere = "inbox number summary status proposals"

func (k *kit) settledToday() string {
	return titles(k.board("").Resolved, func(r boardResolved) string { return fmt.Sprintf("%s:%s:%d", r.Title, r.How, r.Missing) })
}

func TestAnAcceptedProposalWaitsAgainUntilItsIssuesAreCreated(t *testing.T) {
	for name, issue := range map[string]func(string) store.Item{"Linear": issueInLinear, "GitHub": issueOnGitHub} {
		for state, count := range map[string]boardMissing{"failed": {Failed: 1}, "unsure": {Unsure: 1}} {
			t.Run(name+" "+state, func(t *testing.T) {
				k, tr := withTrackers(t)
				if state == "failed" {
					tr.set([]string{"Two"}, nil)
				} else {
					tr.set(nil, []string{"Two"})
				}
				id := k.proposes(issue("One"), issue("Two"), issue("Left out"))
				if got := k.waitsIn(id); got != everywhere {
					t.Fatalf("before it is decided it waits in %q", got)
				}
				k.posts(id, "decide", `{"keep":[1,2],"soon":true}`)
				if got := k.states(id); got != "created "+state+" -" {
					t.Fatalf("the issues are %q", got)
				}
				if got := k.waitsIn(id); got != everywhere {
					t.Errorf("with one missing it waits in %q", got)
				}
				w := k.board("").Waiting[0]
				if w.Title != "Two" || w.Missing == nil || w.Missing.Failed != count.Failed || w.Missing.Unsure != count.Unsure || w.More != 0 ||
					w.Since == nil || time.Since(*w.Since) > time.Minute {
					t.Errorf("its row has %+v, missing %+v", w, w.Missing)
				}
				if got := k.settledToday(); got != "" {
					t.Errorf("settled today while it waits: %s", got)
				}
				said := k.list("status {}")
				for _, want := range []string{`\"approved\":`, `\"state\":\"` + state + `\"`, "already approved, nothing to decide"} {
					if !strings.Contains(said, want) {
						t.Errorf("status does not say %s: %s", want, said)
					}
				}
				tr.set(nil, nil)
				k.posts(id, "retry", `{"items":[2],"soon":true}`)
				if got := k.waitsIn(id); got != "" || k.states(id) != "created created -" {
					t.Errorf("once all are created it waits in %q, with %q", got, k.states(id))
				}
				if got := k.settledToday(); got != "One:approved:0" {
					t.Errorf("settled today: %s", got)
				}
			})
		}
	}
}

// states is how each issue of a proposal stands, those left out too.
func (k *kit) states(id string) string {
	k.t.Helper()
	p, err := k.s.Store.GetProposal(id)
	if err != nil {
		k.t.Fatal(err)
	}
	var out []string
	for _, it := range p.Items {
		if it.Made == nil {
			out = append(out, "-")
		} else {
			out = append(out, it.Made.State)
		}
	}
	return strings.Join(out, " ")
}

func TestAProposalDoesNotWaitWhileItsIssuesAreCreatedAndCannotBeTakenOffThen(t *testing.T) {
	k, tr := withTrackers(t)
	tr.set([]string{"One", "Two"}, nil)
	id := k.proposes(issueInLinear("One"), issueInLinear("Two"))
	k.posts(id, "decide", `{"keep":[1,2],"soon":true}`)
	first := k.board("").Waiting[0]

	tr.Lock()
	tr.asked = make(chan string)
	tr.Unlock()
	if code, body := k.do("POST", "/api/proposals/"+id+"/retry", `{"soon":true}`); code != http.StatusOK {
		t.Fatalf("trying again = %d %s", code, body)
	}
	k.hears(tr.asked, "One")
	if got := k.waitsIn(id); got != "" {
		t.Errorf("while it is tried again it waits in %q", got)
	}
	if got := k.settledToday(); got != "" {
		t.Errorf("settled today while it is tried again: %s", got)
	}
	if code, body := k.do("POST", "/api/proposals/"+id+"/leave", `{}`); code != http.StatusConflict || !strings.Contains(body, `"trying"`) {
		t.Errorf("taking it off while another device tries it = %d %s", code, body)
	}
	tr.let <- ""
	k.hears(tr.asked, "Two")
	tr.let <- ""
	k.s.turns.Wait()
	if got := k.waitsIn(id); got != everywhere || k.states(id) != "failed failed" {
		t.Errorf("once it fails again it waits in %q, with %q", got, k.states(id))
	}
	if again := k.board("").Waiting[0]; !again.Since.After(*first.Since) || again.Missing.Failed != 2 {
		t.Errorf("it failed at %v and then at %v, with %+v", first.Since, again.Since, again.Missing)
	}
}

func TestTakingAProposalOffTheInboxLeavesWhatIsMissingUncreated(t *testing.T) {
	k, tr := withTrackers(t)
	tr.set([]string{"Two"}, []string{"Three"})
	id := k.proposes(issueInLinear("One"), issueInLinear("Two"), issueInLinear("Three"))
	k.posts(id, "decide", `{"keep":[1,2,3],"soon":true}`)
	// Accepted another day, it is settled the day it is taken off.
	if _, err := k.s.Store.DB().Exec(`UPDATE proposals SET decided_at = '2026-01-02T10:00:00Z' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if got := k.waitsIn(id); got != everywhere {
		t.Fatalf("it waits in %q", got)
	}
	tr.set(nil, nil)
	k.posts(id, "leave", `{}`)
	if got := k.waitsIn(id); got != "" || k.states(id) != "created left left" || tr.made() != "One" {
		t.Errorf("off the inbox it waits in %q, with %q, and there are %q", got, k.states(id), tr.made())
	}
	if got := k.settledToday(); got != "One:left:2" {
		t.Errorf("settled today: %s", got)
	}
	k.posts(id, "retry", `{"items":[2,3],"soon":true}`)
	if tr.made() != "One" {
		t.Errorf("what the user left was created: %s", tr.made())
	}
	if code, body := k.do("POST", "/api/proposals/"+id+"/leave", `{}`); code != http.StatusConflict || strings.Contains(body, `"trying"`) {
		t.Errorf("taking it off twice = %d %s", code, body)
	}
}

func TestAnIssueWithNoTeamIsCreatedOnceSettingsHaveOne(t *testing.T) {
	k, tr := withTrackers(t)
	tr.set(nil, nil)
	it := issueInLinear("One")
	it.Team = ""
	id := k.proposes(it)
	k.posts(id, "decide", `{"keep":[1],"soon":true}`)
	if got := k.waitsIn(id); got != everywhere || k.states(id) != "failed" {
		t.Fatalf("with no team it waits in %q, with %q", got, k.states(id))
	}
	if err := k.s.Config.Update(func(c *config.Config) error { c.Repos[0].Linear.Team = "OPS"; return nil }); err != nil {
		t.Fatal(err)
	}
	k.posts(id, "retry", `{"soon":true}`)
	if got := k.waitsIn(id); got != "" || tr.made() != "One" {
		t.Errorf("with a team it waits in %q, and there are %q", got, tr.made())
	}
}

func TestApprovingAgainWhatIsMissingIsRefusedToAgents(t *testing.T) {
	k, tr := withTrackers(t)
	tr.set([]string{"One"}, nil)
	id := k.proposes(issueInLinear("One"))
	k.posts(id, "decide", `{"keep":[1],"soon":true}`)
	k.s.Tools.Decide = k.s.Strange.Decide
	_, body := k.do("POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"decide_proposal","arguments":{"id":"`+id+`","decision":"approve"}}}`)
	if !strings.Contains(body, `"isError":true`) || !strings.Contains(body, "already approved") {
		t.Errorf("approving it again = %s", body)
	}
	if got := k.list(`get_proposal {"id":"` + id + `"}`); !strings.Contains(got, "already approved, nothing to decide") {
		t.Errorf("get_proposal says %s", got)
	}
}
