package strange

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/linear"
	"github.com/17tayyy/kamar/internal/store"
)

// linearThat has a Linear answer each issue it is asked to create as on says of its title, with the titles it created.
func linearThat(t *testing.T, on func(title string, w http.ResponseWriter) (created bool)) func() []string {
	t.Helper()
	var mu sync.Mutex
	var titles []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c struct {
			Query     string
			Variables struct {
				Title string
				Input struct{ Title string }
			}
		}
		json.NewDecoder(r.Body).Decode(&c)
		if strings.Contains(c.Query, "createdAt: {gte") {
			if on("look for "+c.Variables.Title, w) {
				mu.Lock()
				defer mu.Unlock()
				w.Write([]byte(`{"data":{"issues":{"nodes":[` + named(titles, c.Variables.Title) + `]}}}`))
			}
			return
		}
		if strings.Contains(c.Query, "teams(") {
			w.Write([]byte(`{"data":{"teams":{"nodes":[{"id":"team-ops","labels":{"nodes":[]}}]},"issueLabels":{"nodes":[]}}}`))
			return
		}
		title := c.Variables.Input.Title
		if !on(title, w) {
			return
		}
		mu.Lock()
		titles = append(titles, title)
		n := len(titles)
		mu.Unlock()
		w.Write([]byte(`{"data":{"issueCreate":{"success":true,"issue":` + issueNamed(n, title) + `}}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv(linear.EndpointEnv, srv.URL)
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), titles...)
	}
}

// issueNamed is the nth issue created, as Linear answers it, and named those of titles called title.
func issueNamed(n int, title string) string {
	return fmt.Sprintf(`{"id":"u%[1]d","identifier":"OPS-%[1]d","title":%[2]q,"url":"https://linear.example/OPS-%[1]d","team":{"key":"OPS"},"state":{"name":"Backlog"}}`, n, title)
}

func named(titles []string, title string) string {
	var out []string
	for i, t := range titles {
		if t == title {
			out = append(out, issueNamed(i+1, t))
		}
	}
	return strings.Join(out, ",")
}

func proposed(t *testing.T, s *Strange, titles ...string) store.Proposal {
	t.Helper()
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: "/code/api", Base: "main", Linear: config.LinearRepo{Team: "OPS"}}}})
	s.LinearKey = func() (string, error) { return "lin_key", nil }
	var issues []string
	for _, title := range titles {
		issues = append(issues, `{"title":"`+title+`","body":"x"}`)
	}
	task := doneReport(t, s, `{"ReportOnly":true,"Written":"x","Issues":[`+strings.Join(issues, ",")+`]}`)
	s.Reported(context.Background(), task.ID)
	ps, err := s.Store.Proposals("", true, 10)
	if err != nil || len(ps) != 1 {
		t.Fatalf("proposals = %+v, %v", ps, err)
	}
	return ps[0]
}

func statesOf(p store.Proposal) string {
	var out []string
	for _, it := range p.Items {
		if it.Made == nil {
			out = append(out, "-")
			continue
		}
		out = append(out, it.Made.State)
	}
	return strings.Join(out, " ")
}

func TestIssuesGoOnBeingCreatedAfterTheRequestIsCut(t *testing.T) {
	s, _ := setup(t)
	ctx, cut := context.WithCancel(context.Background())
	var p store.Proposal
	kept := ""
	created := linearThat(t, func(title string, _ http.ResponseWriter) bool {
		if title == "Two" {
			cut()
			now, _ := s.Store.GetProposal(p.ID)
			kept = statesOf(now)
		}
		return true
	})
	p = proposed(t, s, "One", "Two", "Three", "Four")
	if _, err := s.Decide(ctx, p.ID, []int{1, 2, 3}, false); err != nil {
		t.Fatal(err)
	}
	if kept != "created creating waits -" {
		t.Errorf("while the second was created, the proposal had %q", kept)
	}
	now, _ := s.Store.GetProposal(p.ID)
	if got := strings.Join(created(), " "); got != "One Two Three" || statesOf(now) != "created created created -" {
		t.Errorf("created %q, kept %q", got, statesOf(now))
	}
}

func TestOnlyTheIssuesThatWereNotCreatedAreTriedAgain(t *testing.T) {
	s, _ := setup(t)
	down := true
	created := linearThat(t, func(title string, w http.ResponseWriter) bool {
		switch {
		case down && title == "Refused":
			w.Write([]byte(`{"errors":[{"message":"no room"}]}`))
			return false
		case down && title == "Lost":
			// It takes the request and cuts the answer.
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return false
		}
		return true
	})
	p := proposed(t, s, "Fine", "Refused", "Lost")
	got, err := s.Decide(context.Background(), p.ID, []int{1, 2, 3}, false)
	if err != nil {
		t.Fatal(err)
	}
	if statesOf(got) != "created failed unsure" || got.Items[1].Made.Why != store.IssueRefused || !strings.Contains(got.Items[1].Made.Detail, "no room") {
		t.Fatalf("states %q, %+v", statesOf(got), got.Items[1].Made)
	}
	down = false
	again := func(items ...int) (store.Proposal, error) {
		p, err := s.WaitAgain(p.ID, items)
		if err != nil {
			return p, err
		}
		return s.CreateIssues(context.Background(), p)
	}
	if got, err = again(); err != nil || statesOf(got) != "created created unsure" {
		t.Fatalf("after trying again: %q, %v", statesOf(got), err)
	}
	if got, err = again(); err != nil || strings.Join(created(), " ") != "Fine Refused" {
		t.Errorf("a second press created %v, %v", created(), err)
	}
	if got, err = again(3); err != nil || statesOf(got) != "created created created" {
		t.Errorf("the one the user asked for by hand: %q, %v", statesOf(got), err)
	}
	if all := strings.Join(created(), " "); all != "Fine Refused Lost" {
		t.Errorf("created %q", all)
	}
}

// linearOf is a Linear with the teams of those keys alone, and has says what it created, each with its team.
func linearOf(t *testing.T, teams ...string) (has func() string, adds func(team string)) {
	t.Helper()
	var mu sync.Mutex
	var created []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var c struct {
			Query     string
			Variables struct {
				Team  string
				Input struct{ TeamID, Title string }
			}
		}
		json.NewDecoder(r.Body).Decode(&c)
		switch in := c.Variables.Input; {
		case strings.Contains(c.Query, "createdAt: {gte"):
			w.Write([]byte(`{"data":{"issues":{"nodes":[]}}}`))
		case !strings.Contains(c.Query, "teams("):
			created = append(created, in.TeamID+": "+in.Title)
			w.Write([]byte(`{"data":{"issueCreate":{"success":true,"issue":` + issueNamed(len(created), in.Title) + `}}}`))
		case slices.Contains(teams, c.Variables.Team):
			w.Write([]byte(`{"data":{"teams":{"nodes":[{"id":"` + c.Variables.Team + `","labels":{"nodes":[]}}]},"issueLabels":{"nodes":[]}}}`))
		default:
			w.Write([]byte(`{"data":{"teams":{"nodes":[]},"issueLabels":{"nodes":[]}}}`))
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv(linear.EndpointEnv, srv.URL)
	return func() string {
			mu.Lock()
			defer mu.Unlock()
			return strings.Join(created, ", ")
		}, func(team string) {
			mu.Lock()
			defer mu.Unlock()
			teams = append(teams, team)
		}
}

func TestAnIssueTriedAgainGoesToTheTeamSettingsHaveByThen(t *testing.T) {
	const title = "Expire the cache of the sessions"
	for name, c := range map[string]struct {
		// named is the team its report names, settings the one they have as it is approved and before each time it is tried
		// again, and ends how the issue stands after each.
		named    string
		settings []string
		ends     []string
		created  string
	}{
		"one misspelled in Settings and put right": {"", []string{"OPSS", "OPS"}, []string{"no_such_team OPSS", "created OPS"}, "OPS: " + title},
		"one Settings lacked, then misspelled and put right": {"", []string{"", "OPSS", "OPS"},
			[]string{"no_team ", "no_such_team OPSS", "created OPS"}, "OPS: " + title},
		"one Settings no longer have":             {"", []string{"OPSS", ""}, []string{"no_such_team OPSS", "no_such_team OPSS"}, ""},
		"one its report misspells as Settings do": {"OPSS", []string{"OPSS", "OPS"}, []string{"no_such_team OPSS", "created OPS"}, "OPS: " + title},
		// The user approved it for that team, so it is not created in another.
		"one its report names": {"WEB", []string{"OPS", "OPS"}, []string{"no_such_team WEB", "no_such_team WEB"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := setup(t)
			s.LinearKey = func() (string, error) { return "lin_key", nil }
			created, adds := linearOf(t, "OPS")
			have := func(team string) {
				s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: "/code/api", Linear: config.LinearRepo{Team: team}}}})
			}
			stands := func(p store.Proposal) string {
				it := p.Items[0]
				return cmp.Or(it.Made.Why, it.Made.State) + " " + it.Team
			}
			have(c.settings[0])
			task := doneReport(t, s, `{"ReportOnly":true,"Written":"x","Issues":[{"title":"`+title+`","body":"x","team":"`+c.named+`"}]}`)
			s.Reported(context.Background(), task.ID)
			p, _ := pendingOne(t, s)
			p, err := s.Decide(context.Background(), p.ID, []int{1}, false)
			if err != nil || stands(p) != c.ends[0] {
				t.Fatalf("approved, it stands as %q, %v", stands(p), err)
			}
			again := func() {
				t.Helper()
				if p, err = s.WaitAgain(p.ID, nil); err == nil {
					p, err = s.CreateIssues(context.Background(), p)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			for i, team := range c.settings[1:] {
				have(team)
				if again(); stands(p) != c.ends[i+1] {
					t.Errorf("tried again with %q in Settings, it stands as %q", team, stands(p))
				}
			}
			if got := created(); got != c.created {
				t.Errorf("created %q", got)
			}
			if c.named == "" || c.created != "" {
				return
			}
			adds(c.named)
			if again(); stands(p) != "created "+c.named || created() != c.named+": "+title {
				t.Errorf("once Linear has the team, it stands as %q, and there is %q", stands(p), created())
			}
		})
	}
}

func TestAnIssueMadeByHandOnceItFailedIsLinkedAndNotCreatedAgain(t *testing.T) {
	s, _ := setup(t)
	byHand := false
	var asked []string
	linearThat(t, func(title string, w http.ResponseWriter) bool {
		asked = append(asked, title)
		switch {
		case !byHand:
			w.Write([]byte(`{"errors":[{"message":"Query too complex"}]}`))
			return false
		case title == "look for Made by hand":
			w.Write([]byte(`{"data":{"issues":{"nodes":[` + issueNamed(7, "Made by hand") + `]}}}`))
			return false
		}
		return true
	})
	p := proposed(t, s, "Made by hand", "Not made")
	got, err := s.Decide(context.Background(), p.ID, []int{1, 2}, false)
	if err != nil || statesOf(got) != "failed failed" {
		t.Fatalf("states %q, %v", statesOf(got), err)
	}
	byHand, asked = true, nil
	if got, err = s.WaitAgain(p.ID, nil); err == nil {
		got, err = s.CreateIssues(context.Background(), got)
	}
	if err != nil || statesOf(got) != "created created" {
		t.Fatalf("after trying again: %q, %v", statesOf(got), err)
	}
	if it := got.Items[0]; it.Made.Ref != "OPS-7" || it.URL != "https://linear.example/OPS-7" || it.Outcome != "created OPS-7" {
		t.Errorf("the one made by hand is kept as %+v, %+v", it, it.Made)
	}
	if all := strings.Join(asked, ", "); all != "look for Made by hand, look for Not made, Not made" {
		t.Errorf("Linear was asked for: %s", all)
	}
}

func TestAnIssueThatFailedStaysSoWhenItCannotBeLookedFor(t *testing.T) {
	s, _ := setup(t)
	up := false
	created := linearThat(t, func(title string, w http.ResponseWriter) bool {
		if !up && strings.HasPrefix(title, "look for ") {
			cut(w)
		} else if !up {
			w.Write([]byte(`{"errors":[{"message":"no room"}]}`))
		}
		return up
	})
	p := proposed(t, s, "One")
	again := func() store.Proposal {
		t.Helper()
		got, err := s.WaitAgain(p.ID, nil)
		if err == nil {
			got, err = s.CreateIssues(context.Background(), got)
		}
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
		t.Fatal(err)
	}
	if got := again(); statesOf(got) != "failed" || got.Items[0].Made.Why != store.IssueUnreached || !strings.HasPrefix(got.Items[0].Outcome, "not created: ") {
		t.Errorf("with Linear down it is %q: %+v", got.Items[0].Outcome, got.Items[0].Made)
	}
	up = true
	if got := again(); statesOf(got) != "created" || len(created()) != 1 {
		t.Errorf("once Linear is back: %q, created %v", statesOf(got), created())
	}
}

func TestPressingTwiceCreatesEachIssueOnce(t *testing.T) {
	s, _ := setup(t)
	created := linearThat(t, func(string, http.ResponseWriter) bool { return true })
	p := proposed(t, s, "One", "Two")
	var all sync.WaitGroup
	var mu sync.Mutex
	took := 0
	for range 4 {
		all.Go(func() {
			if _, err := s.Decide(context.Background(), p.ID, []int{1, 2}, false); err == nil {
				mu.Lock()
				took++
				mu.Unlock()
			}
		})
	}
	all.Wait()
	if took != 1 || len(created()) != 2 {
		t.Errorf("%d decisions were taken and created %v", took, created())
	}
}

func TestAKamarThatRestartsGoesOnWithTheIssuesItHadNotAskedFor(t *testing.T) {
	s, _ := setup(t)
	created := linearThat(t, func(string, http.ResponseWriter) bool { return true })
	p := proposed(t, s, "Asked for", "Not yet")
	if _, err := s.Store.Approve(p.ID, []int{0, 1}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Store.ChangeItem(p.ID, 0, func(it *store.Item) bool { it.Made.State = store.IssueCreating; return true }); err != nil {
		t.Fatal(err)
	}
	if err := s.ResumeIssues(context.Background()); err != nil {
		t.Fatal(err)
	}
	now, _ := s.Store.GetProposal(p.ID)
	if statesOf(now) != "unsure created" || strings.Join(created(), " ") != "Not yet" {
		t.Errorf("states %q, created %v", statesOf(now), created())
	}
}

func TestAProposalOfANewRoundSaysWhichTookItsPlace(t *testing.T) {
	s, _ := setup(t)
	old := proposed(t, s, "One")
	if err := s.Store.Finish(old.Items[0].Target, store.Done, json.RawMessage(`{"ReportOnly":true,"Written":"x","Issues":[{"title":"Two"}]}`), ""); err != nil {
		t.Fatal(err)
	}
	s.Reported(context.Background(), old.Items[0].Target)
	ps, _ := s.Store.Proposals("", true, 10)
	was, _ := s.Store.GetProposal(old.ID)
	if len(ps) != 1 || was.State != store.Superseded || was.ReplacedBy != ps[0].ID {
		t.Errorf("the one before is %s, replaced by %q; waiting: %+v", was.State, was.ReplacedBy, ps)
	}
}

// cut takes a request to Linear and loses its answer.
func cut(w http.ResponseWriter) {
	conn, _, _ := w.(http.Hijacker).Hijack()
	conn.Close()
}

func TestAnIssueWhoseAnswerWasLostIsFoundInLinearWithItsNote(t *testing.T) {
	const look = "look for " + sentTitle
	for _, c := range []struct {
		name, first string
		// reached says whether Linear answers when it is asked for the issue.
		reached bool
	}{{"at once", "created", true}, {"tried again, once Linear answers", "unsure", false}} {
		t.Run(c.name, func(t *testing.T) {
			s, _, _ := withDefects(t, "OPS")
			reached := c.reached
			created := linearThat(t, func(title string, w http.ResponseWriter) bool {
				if title == sentTitle || title == look && !reached {
					cut(w)
				}
				return title != look || reached
			})
			task := ends(t, s, learnedReport(sentIsQueued, agreeSent))
			p, _ := pendingOne(t, s)
			got, err := s.Decide(context.Background(), p.ID, []int{1}, false)
			if err != nil || statesOf(got) != c.first {
				t.Fatalf("states %q, %+v, %v", statesOf(got), got.Items, err)
			}
			if !c.reached {
				if inBrain(s, sentPath) {
					t.Error("the note is kept with an issue nobody knows of")
				}
				if got, err = s.WaitAgain(p.ID, []int{1}); err == nil {
					got, err = s.CreateIssues(context.Background(), got)
				}
				if err != nil || statesOf(got) != "unsure" || len(created()) != 1 {
					t.Fatalf("while Linear cannot be asked for it: %q, %v, created %v", statesOf(got), err, created())
				}
				if it := got.Items[0]; it.Made.Why != store.IssueUnreached || !strings.HasPrefix(it.Outcome, "maybe created: kamar could not look for it in Linear: linear: ") {
					t.Errorf("why it could not be looked for = %+v, %q", it.Made, it.Outcome)
				}
				key := s.LinearKey
				s.LinearKey = nil
				if got, err = s.WaitAgain(p.ID, []int{1}); err == nil {
					got, err = s.CreateIssues(context.Background(), got)
				}
				s.LinearKey = key
				if it := got.Items[0]; err != nil || statesOf(got) != "unsure" || it.Made.Why != store.IssueNoLinear || it.Outcome != "maybe created: kamar could not look for it in Linear: this kamar has no Linear key" {
					t.Errorf("without a key, why it could not be looked for = %+v, %q, %v", it.Made, it.Outcome, err)
				}
				reached = true
				if got, err = s.WaitAgain(p.ID, []int{1}); err == nil {
					got, err = s.CreateIssues(context.Background(), got)
				}
			}
			if it := got.Items[0]; err != nil || it.Made.State != store.IssueCreated || it.Made.Ref != "OPS-1" || it.URL == "" || it.Outcome != "created OPS-1; wrote the note "+sentPath {
				t.Fatalf("the issue Linear had = %+v, %v", it, err)
			}
			if n := parsed(t, s.Store, sentPath); len(created()) != 1 || !slices.Contains(n.Sources, "linear:OPS-1") {
				t.Errorf("created %v, the sources of the note %v", created(), n.Sources)
			}
			if n := learnedOf(t, s, task.ID)["sent-is-queued"]; n.Outcome != store.NoteAccepted {
				t.Errorf("what came of the note = %+v", n)
			}
		})
	}
}

func TestAKamarThatStoppedFindsInLinearTheIssueItWasCreating(t *testing.T) {
	s, _, _ := withDefects(t, "OPS")
	created := linearThat(t, func(string, http.ResponseWriter) bool { return true })
	ends(t, s, learnedReport(sentIsQueued, agreeSent))
	p, it := pendingOne(t, s)
	if _, err := s.Store.Approve(p.ID, []int{0}); err != nil {
		t.Fatal(err)
	}
	// It stops with the issue in Linear and nothing kept of it.
	p, _, err := s.Store.ChangeItem(p.ID, 0, func(it *store.Item) bool { it.Made = &store.IssueMade{State: store.IssueCreating}; return true })
	if err != nil {
		t.Fatal(err)
	}
	if made, _ := s.createIssue(context.Background(), it); made.State != store.IssueCreated {
		t.Fatalf("made = %+v", made)
	}
	if err := s.ResumeIssues(context.Background()); err != nil {
		t.Fatal(err)
	}
	now, _ := s.Store.GetProposal(p.ID)
	if statesOf(now) != "created" || len(created()) != 1 || !slices.Contains(parsed(t, s.Store, sentPath).Sources, "linear:OPS-1") {
		t.Errorf("states %q, created %v", statesOf(now), created())
	}
}
