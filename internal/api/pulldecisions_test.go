package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

const lowercaseNote = `---
name: greetings-in-lowercase
description: Greetings are written in lowercase, as the rest of the product's texts
kind: decision
scope: project:web
applies_to: [greet.sh]
---

Decided on reviewing an earlier change.
`

// decisionsKit is the app with a GitHub that keeps the reviews it gets, a decision in the brain, and someone else's
// pull request whose brief found two decisions to ask about.
func decisionsKit(t *testing.T) (*kit, func() []map[string]string) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	k := setup(t)
	k.pair()
	var mu sync.Mutex
	var reviews []map[string]string
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/repos/acme/web/pulls/4/reviews" {
			var in map[string]string
			body, _ := io.ReadAll(r.Body)
			json.Unmarshal(body, &in)
			mu.Lock()
			reviews = append(reviews, in)
			mu.Unlock()
			w.Write([]byte(`{"id":1}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(gh.Close)
	tokenFile := filepath.Join(home, "github-token")
	os.WriteFile(tokenFile, []byte("ghp_test\n"), 0o600)
	k.s.Keys = map[string]Key{"github": {File: func() (string, error) { return tokenFile, nil },
		Who: func(context.Context, string) (string, error) { return "me", nil }}}
	k.s.GitHubAPI = gh.URL
	// A decision of before kamar asked decisions for their sources, as a computer's push brings it.
	if _, err := k.s.Store.PutBrain("projects/web/greetings-in-lowercase.md", []byte(lowercaseNote), "", "test", "push"); err != nil {
		t.Fatal(err)
	}
	k.s.Store.SetVisibility("acme/web", false)
	k.s.Store.SavePull(store.Pull{Repo: "acme/web", Pull: github.Pull{Number: 4, Title: "Shout the greeting", Author: "someone", State: "open",
		HeadSHA: "abc123", URL: "https://github.com/acme/web/pull/4"}, Files: []github.File{{Path: "greet.sh"}, {Path: "test.sh"}}})
	brief, _ := json.Marshal(factory.Brief{SHA: "abc123", Summary: "Greets in uppercase.", Decisions: []factory.BriefDecision{
		{What: "The greeting is written in uppercase.", Instead: "lowercase", Kind: "product", Files: []string{"greet.sh"}, Against: "greetings-in-lowercase"},
		{What: "The greeting goes on its own line.", Instead: "the same line as the name", Kind: "design"},
		{What: "The script uses tr to change the case.", Instead: "awk", Kind: "technical"},
	}})
	k.s.Store.SetBrief("acme/web", 4, "abc123", brief)
	return k, func() []map[string]string {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]string(nil), reviews...)
	}
}

func questionsAt(t *testing.T, k *kit, path string) pullQuestions {
	t.Helper()
	code, body := k.do("GET", path, "")
	var pq pullQuestions
	if code != http.StatusOK || json.Unmarshal([]byte(body), &pq) != nil {
		t.Fatalf("GET %s = %d %s", path, code, body)
	}
	return pq
}

func TestTheRecommendedAnswerFollowsTheDecisionsOfTheBrain(t *testing.T) {
	k, _ := decisionsKit(t)
	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	if pq.URL != "https://github.com/acme/web/pull/4" {
		t.Errorf("the questions say their pull request is at %q", pq.URL)
	}
	if len(pq.Questions) != 2 {
		t.Fatalf("questions = %+v, want the product and the design decisions, not the technical one", pq.Questions)
	}
	upper, line := pq.Questions[0], pq.Questions[1]
	if upper.Ask.Recommended != watch.OptionChange || !upper.Against || upper.Cites == nil || upper.Cites.Name != "greetings-in-lowercase" ||
		!strings.Contains(upper.Ask.Context, "greetings-in-lowercase") || upper.Ask.Options[1].Label != "Change it to lowercase" {
		t.Errorf("a decision against a note of the brain: %+v", upper)
	}
	if line.Ask.Recommended != watch.OptionKeep || line.Cites != nil || len(line.Ask.Options) != 3 {
		t.Errorf("a decision no note says otherwise of: %+v", line)
	}

	brief, _ := json.Marshal(factory.Brief{SHA: "abc123", Summary: "Greets in uppercase.", Decisions: []factory.BriefDecision{
		{What: "The greeting is written in uppercase.", Instead: "lowercase", Kind: "product", Against: "a-note-that-is-gone"}}})
	k.s.Store.SetBrief("acme/web", 4, "abc123", brief)
	if pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions"); len(pq.Questions) != 1 || pq.Questions[0].Ask.Recommended != watch.OptionKeep || pq.Questions[0].Cites != nil {
		t.Errorf("against a note the brain no longer has: %+v", pq.Questions)
	}

	k.s.Config.Update(func(c *config.Config) error {
		c.PullDecisions = config.PullDecisions{Kinds: []string{"technical"}}
		return nil
	})
	brief, _ = json.Marshal(factory.Brief{SHA: "abc123", Summary: "x", Decisions: []factory.BriefDecision{
		{What: "A product one.", Instead: "y", Kind: "product"}, {What: "A technical one.", Instead: "z", Kind: "technical"}}})
	k.s.Store.SetBrief("acme/web", 4, "abc123", brief)
	if pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions"); len(pq.Questions) != 1 || pq.Questions[0].Decision.Kind != "technical" {
		t.Errorf("asking only about the kinds kamar.yaml says: %+v", pq.Questions)
	}
	k.s.Config.Update(func(c *config.Config) error { c.PullDecisions = config.PullDecisions{Off: true}; return nil })
	if pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions"); len(pq.Questions) != 0 {
		t.Errorf("asking with it off: %+v", pq.Questions)
	}
}

func TestChangingADecisionOfSomeoneElsesPullRequest(t *testing.T) {
	k, reviews := decisionsKit(t)
	var inbox []pullQuestions
	if _, body := k.do("GET", "/api/decisions", ""); json.Unmarshal([]byte(body), &inbox) != nil || len(inbox) != 1 || len(inbox[0].Questions) != 2 || inbox[0].Pull != "acme/web#4" {
		t.Fatalf("the inbox = %s", body)
	}
	upper := inbox[0].Questions[0]
	code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+upper.ID, `{"option":2,"note":"It reads as shouting."}`)
	var a store.PullAnswer
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Choice != store.AnswerChange || a.Proposal == "" || a.Task != "" {
		t.Fatalf("changing it = %d %s", code, body)
	}
	if !strings.Contains(a.Draft, "The greeting is written in uppercase.") || !strings.Contains(a.Draft, "lowercase") || !strings.Contains(a.Draft, "It reads as shouting.") {
		t.Errorf("the draft = %q", a.Draft)
	}
	if got := reviews(); len(got) != 0 {
		t.Fatalf("the draft went to GitHub without the user's OK: %+v", got)
	}

	p, err := k.s.Store.GetProposal(a.Proposal)
	// Changing it to lowercase keeps to the note the question cited: kamar proposes that note with the pull request
	// among its sources, rather than a second note that says the same.
	if err != nil || p.State != store.Pending || len(p.Items) != 1 || p.Items[0].Kind != store.ItemNote || p.Items[0].Shelf != "web" ||
		p.Items[0].Path != "projects/web/greetings-in-lowercase.md" || p.Items[0].Sha == "" {
		t.Fatalf("the proposal = %+v %v", p, err)
	}
	n, err := note.Parse([]byte(p.Items[0].Note))
	if err != nil || n.Name != "greetings-in-lowercase" || n.Kind != note.Decision || n.Scope != "project:web" || len(n.Sources) != 1 ||
		n.Sources[0] != "https://github.com/acme/web/pull/4" || strings.Join(n.AppliesTo, ",") != "greet.sh" ||
		!strings.Contains(n.Body, "Decided on reviewing an earlier change.") || !strings.Contains(n.Body, "It reads as shouting.") {
		t.Errorf("the proposed note = %+v %v\n%s", n, err, p.Items[0].Note)
	}

	if _, body := k.do("GET", "/api/decisions", ""); json.Unmarshal([]byte(body), &inbox) != nil || len(inbox) != 1 || len(inbox[0].Questions) != 2 ||
		inbox[0].Questions[0].Answer == nil || !inbox[0].Questions[0].Answer.Drafted() {
		t.Errorf("the draft does not wait in the inbox: %s", body)
	}
	if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+upper.ID, `{"option":1}`); code != http.StatusConflict {
		t.Errorf("answering it twice = %d %s", code, body)
	}

	if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+upper.ID+"/draft", `{"action":"publish","body":"Lowercase, please: it reads as shouting."}`); code != http.StatusOK {
		t.Fatalf("the user's OK = %d %s", code, body)
	}
	if got := reviews(); len(got) != 1 || got[0]["event"] != "COMMENT" || got[0]["body"] != "Lowercase, please: it reads as shouting." {
		t.Errorf("GitHub got %+v", got)
	}
	if code, _ := k.do("POST", "/api/pulls/acme/web/4/decisions/"+upper.ID+"/draft", `{"action":"publish"}`); code != http.StatusNotFound || len(reviews()) != 1 {
		t.Errorf("publishing it twice = %d, GitHub got %d", code, len(reviews()))
	}

	line := inbox[0].Questions[1]
	if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+line.ID, `{"option":3}`); code != http.StatusOK || !strings.Contains(body, `"choice":"talk"`) {
		t.Fatalf("talking it over = %d %s", code, body)
	}
	if _, body := k.do("GET", "/api/decisions", ""); json.Unmarshal([]byte(body), &inbox) != nil || len(inbox) != 1 || len(inbox[0].Questions) != 1 || inbox[0].Questions[0].ID != line.ID {
		t.Errorf("a decision to talk over leaves the inbox: %s", body)
	}
	code, body = k.do("POST", "/api/pulls/acme/web/4/decisions/"+line.ID, `{"option":1}`)
	a = store.PullAnswer{}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Choice != store.AnswerKeep || a.Draft != "" || a.Proposal == "" {
		t.Fatalf("leaving it after talking it over = %d %s", code, body)
	}
	if p, _ := k.s.Store.GetProposal(a.Proposal); len(p.Items) != 1 || !strings.Contains(p.Items[0].Note, "description: The greeting goes on its own line.") {
		t.Errorf("the note of a decision left as it is = %+v", p.Items)
	}
	if _, body := k.do("GET", "/api/decisions", ""); body != "[]\n" && body != "[]" {
		t.Errorf("the inbox once all is answered = %s", body)
	}
	if len(reviews()) != 1 {
		t.Errorf("GitHub got more than the one comment the user sent: %+v", reviews())
	}
}

func TestADraftTheUserDropsNeverGoesToGitHub(t *testing.T) {
	k, reviews := decisionsKit(t)
	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	id := pq.Questions[0].ID
	if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+id, `{"option":2}`); code != http.StatusOK || !strings.Contains(body, "Greetings are written in lowercase") {
		t.Fatalf("changing it on a private repository, without saying why = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+id+"/draft", `{"action":"drop"}`); code != http.StatusOK {
		t.Fatalf("dropping the draft = %d %s", code, body)
	}
	if code, _ := k.do("POST", "/api/pulls/acme/web/4/decisions/"+id+"/draft", `{"action":"publish"}`); code != http.StatusNotFound || len(reviews()) != 0 {
		t.Errorf("publishing a dropped draft = %d, GitHub got %+v", code, reviews())
	}
}

func TestADraftOnAPublicRepositoryCarriesNothingOfTheBrain(t *testing.T) {
	k, _ := decisionsKit(t)
	k.s.Store.SetVisibility("acme/web", true)
	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+pq.Questions[0].ID, `{"option":2}`)
	var a store.PullAnswer
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Draft == "" ||
		strings.Contains(a.Draft, "greetings-in-lowercase") || strings.Contains(a.Draft, "rest of the product") {
		t.Errorf("the draft on a public repository = %d %q", code, a.Draft)
	}
}

func TestADraftOnAPrivateRepositoryMarkedPublicCarriesNothingOfTheBrain(t *testing.T) {
	k, _ := decisionsKit(t)
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: "https://github.com/acme/web", Public: true})
		return nil
	})
	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	if !pq.Public {
		t.Error("the questions do not say the comment is for anyone to read")
	}
	code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+pq.Questions[0].ID, `{"option":2}`)
	var a store.PullAnswer
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Draft == "" ||
		strings.Contains(a.Draft, "greetings-in-lowercase") || strings.Contains(a.Draft, "rest of the product") {
		t.Errorf("the draft on a private repository marked public = %d %q", code, a.Draft)
	}
	if code, body := k.do("GET", "/api/decisions", ""); code != http.StatusOK || !strings.Contains(body, `"public":true`) || strings.Contains(body, `"public":false`) {
		t.Errorf("the decisions waiting = %d %s", code, body)
	}
}

func TestChangingADecisionOfAKamarTaskHasItsAgentChangeIt(t *testing.T) {
	k, reviews := decisionsKit(t)
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Shout the greeting"})
	k.s.Store.Start(task.ID)
	report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1","Text":"Done."}}]}`
	k.s.Store.Finish(task.ID, store.Done, json.RawMessage(report), "")
	p, _ := k.s.Store.GetPull("acme/web", 4)
	p.TaskID = task.ID
	k.s.Store.SavePull(p)

	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	if pq.Task != task.ID || !strings.Contains(pq.Questions[0].Ask.Options[1].Effect, "agent") {
		t.Fatalf("the questions of a task's pull request = %+v", pq)
	}
	code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+pq.Questions[0].ID, `{"option":2,"note":"It reads as shouting."}`)
	var a store.PullAnswer
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Task != task.ID || a.Draft != "" || a.Proposal == "" {
		t.Fatalf("changing it = %d %s", code, body)
	}
	got, _ := k.s.Store.Get(task.ID)
	if got.State != store.Queued || !strings.Contains(got.Reply, "Change it to: lowercase") || !strings.Contains(got.Reply, "It reads as shouting.") {
		t.Errorf("the task = %s, told %q", got.State, got.Reply)
	}
	if len(reviews()) != 0 {
		t.Errorf("a task's pull request got a review on GitHub: %+v", reviews())
	}
}

// changedByATask is the kit with its pull request made a task's, which is done, with two decisions to change.
func changedByATask(t *testing.T) (*kit, store.Task, []string) {
	k, _ := decisionsKit(t)
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Shout the greeting"})
	k.s.Store.Start(task.ID)
	report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1","Text":"Done."}}]}`
	k.s.Store.Finish(task.ID, store.Done, json.RawMessage(report), "")
	p, _ := k.s.Store.GetPull("acme/web", 4)
	p.TaskID = task.ID
	k.s.Store.SavePull(p)
	var paths []string
	for _, q := range questionsAt(t, k, "/api/pulls/acme/web/4/decisions").Questions {
		paths = append(paths, "/api/pulls/acme/web/4/decisions/"+q.ID)
	}
	if len(paths) != 2 {
		t.Fatalf("%d decisions to ask about, not 2", len(paths))
	}
	return k, task, paths
}

func allChanged(t *testing.T, k *kit, task string) {
	t.Helper()
	for _, q := range questionsAt(t, k, "/api/pulls/acme/web/4/decisions").Questions {
		if q.Answer == nil || q.Answer.Choice != store.AnswerChange || q.Answer.Task != task {
			t.Errorf("%q was answered %+v", q.Decision.What, q.Answer)
		}
	}
}

func TestTwoDecisionsOfAKamarTaskToChangeGoInOneRound(t *testing.T) {
	k, task, paths := changedByATask(t)
	for _, path := range paths {
		if code, body := k.do("POST", path, `{"option":2}`); code != http.StatusOK {
			t.Fatalf("changing %s = %d %s", path, code, body)
		}
	}
	got, _ := k.s.Store.Get(task.ID)
	if got.State != store.Queued || !strings.Contains(got.Reply, "Change it to: lowercase") || !strings.Contains(got.Reply, "Change it to: the same line as the name") {
		t.Errorf("the task = %s, told %q", got.State, got.Reply)
	}
	if rs, err := k.s.Store.RepliesOf(task.ID); err != nil || len(rs) != 1 {
		t.Errorf("the task went on %d times, %v", len(rs), err)
	}
	allChanged(t, k, task.ID)
}

func TestTwoDecisionsToChangeAtOnceAreBothTaken(t *testing.T) {
	k, task, paths := changedByATask(t)
	var wg sync.WaitGroup
	for _, path := range paths {
		wg.Go(func() {
			if code, body := k.do("POST", path, `{"option":2}`); code != http.StatusOK {
				t.Errorf("changing %s = %d %s", path, code, body)
			}
		})
	}
	wg.Wait()
	got, _ := k.s.Store.Get(task.ID)
	if !strings.Contains(got.Reply, "Change it to: lowercase") || !strings.Contains(got.Reply, "Change it to: the same line as the name") {
		t.Errorf("the task was told %q", got.Reply)
	}
	allChanged(t, k, task.ID)
}

func TestADecisionToChangeWhileTheTaskChangesAnotherIsToldToItsAgent(t *testing.T) {
	k, task, paths := changedByATask(t)
	if code, body := k.do("POST", paths[0], `{"option":2}`); code != http.StatusOK {
		t.Fatalf("changing the first = %d %s", code, body)
	}
	if err := k.s.Store.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("POST", paths[1], `{"option":2}`); code != http.StatusOK {
		t.Fatalf("changing the second = %d %s", code, body)
	}
	said, err := k.s.Store.TaskMessages(task.ID)
	if err != nil || len(said) != 1 || !strings.Contains(said[0].Text, "Change it to: the same line as the name") {
		t.Errorf("its agent was told %+v, %v", said, err)
	}
	allChanged(t, k, task.ID)
}

func TestADraftNeverLeavesWithoutGitHubConnected(t *testing.T) {
	k, reviews := decisionsKit(t)
	k.s.Keys = nil
	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	k.do("POST", "/api/pulls/acme/web/4/decisions/"+pq.Questions[0].ID, `{"option":2}`)
	if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+pq.Questions[0].ID+"/draft", `{"action":"publish"}`); code != http.StatusBadGateway || !strings.Contains(body, "connect GitHub") || len(reviews()) != 0 {
		t.Errorf("publishing with no token = %d %s, GitHub got %+v", code, body, reviews())
	}
	if pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions"); !drafted(pq.Questions[0].Answer) {
		t.Errorf("the draft no longer waits: %+v", pq.Questions[0].Answer)
	}
}

func drafted(a *store.PullAnswer) bool { return a != nil && a.Drafted() }

func TestWhichDecisionsToAskAboutFromSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	k := setup(t)
	k.pair()
	if _, body := k.do("GET", "/api/settings", ""); !strings.Contains(body, `"pull_decisions":{"on":true,"kinds":["product","design"]`) {
		t.Errorf("the defaults = %s", body)
	}
	if code, body := k.do("POST", "/api/settings", `{"pull_decisions":{"on":true,"kinds":["moods"]}}`); code != http.StatusBadRequest {
		t.Errorf("a kind there is not = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"pull_decisions":{"on":true,"kinds":["technical","product"]}}`); code != http.StatusOK {
		t.Fatalf("saving = %d %s", code, body)
	}
	if got := k.s.Config.Get().PullDecisions; got.Off || strings.Join(got.Asked(), ",") != "product,technical" {
		t.Errorf("kamar.yaml = %+v", got)
	}
	k.do("POST", "/api/settings", `{"pull_decisions":{"on":false,"kinds":["product","design"]}}`)
	if got := k.s.Config.Get().PullDecisions; !got.Off || got.Kinds != nil || got.Asked() != nil {
		t.Errorf("turned off = %+v", got)
	}
}

func TestLeavingADecisionAgainstTheBrainRewritesTheNoteItCites(t *testing.T) {
	k, _ := decisionsKit(t)
	wide := strings.Replace(lowercaseNote, "applies_to: [greet.sh]", "tags: [texts]\napplies_to: [greet.sh, web/**]\nsources:\n  - https://example.com/style", 1)
	f, _ := k.s.Store.BrainFile("projects/web/greetings-in-lowercase.md")
	if _, err := (memory.Brain{Store: k.s.Store}).Save(f.Path, []byte(wide), f.Sha, "test"); err != nil {
		t.Fatal(err)
	}
	k.s.Store.PutBrain("projects/web/style.md", []byte("---\nname: style\ndescription: How texts read\nkind: reference\nscope: project:web\n---\n\nSee [[greetings-in-lowercase]].\n"), "", "pc", "push")
	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+pq.Questions[0].ID, `{"option":1,"note":"Shouting fits this one."}`)
	var a store.PullAnswer
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Proposal == "" {
		t.Fatalf("leaving it = %d %s", code, body)
	}
	p, _ := k.s.Store.GetProposal(a.Proposal)
	if len(p.Items) != 1 || p.Items[0].Path != "projects/web/greetings-in-lowercase.md" || p.Items[0].Sha == "" ||
		p.Items[0].Rename != "the-greeting-is-written-in-uppercase" {
		t.Fatalf("leaving what goes against a note proposes a second note, not that one rewritten and renamed: %+v", p.Items)
	}
	n, err := note.Parse([]byte(p.Items[0].Note))
	if err != nil || n.Description != "The greeting is written in uppercase." || !strings.Contains(n.Body, "Shouting fits this one.") ||
		!strings.Contains(n.Body, "It said before: Greetings are written in lowercase") || !strings.Contains(n.Body, "Decided on reviewing an earlier change.") ||
		strings.Join(n.AppliesTo, ",") != "greet.sh,web/**" || !slices.Contains(n.Tags, "texts") ||
		strings.Join(n.Sources, ",") != "https://example.com/style,https://github.com/acme/web/pull/4" {
		t.Errorf("the rewritten note lost what it had = %+v %v\n%s", n, err, p.Items[0].Note)
	}
	got, err := k.s.Strange.Decide(context.Background(), p.ID, []int{1}, false)
	if err != nil || !strings.Contains(got.Items[0].Outcome, "as projects/web/the-greeting-is-written-in-uppercase.md") {
		t.Fatalf("approving it = %+v %v", got.Items, err)
	}
	notes := memory.Brain{Store: k.s.Store}.Decisions([]string{"web"})
	if len(notes) != 1 || notes[0].Name != "the-greeting-is-written-in-uppercase" || notes[0].Description != "The greeting is written in uppercase." {
		t.Errorf("the brain's decisions = %+v", notes)
	}
	if style, _ := k.s.Store.BrainFile("projects/web/style.md"); !strings.Contains(string(style.Content), "[[the-greeting-is-written-in-uppercase]]") {
		t.Errorf("a link to the renamed note was left behind:\n%s", style.Content)
	}
	brief, _ := json.Marshal(factory.Brief{SHA: "abc123", Summary: "x", Decisions: []factory.BriefDecision{
		{What: "Another greeting is written in lowercase.", Instead: "uppercase", Kind: "product", Against: "the-greeting-is-written-in-uppercase"}}})
	k.s.Store.SetBrief("acme/web", 4, "abc123", brief)
	if pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions"); len(pq.Questions) != 1 || pq.Questions[0].Cites == nil ||
		pq.Questions[0].Ask.Recommended != watch.OptionChange || pq.Questions[0].Cites.Description != "The greeting is written in uppercase." {
		t.Errorf("the next question does not cite the user's criterion as it is now: %+v", pq.Questions)
	}
}

func TestAQuestionCitesTheProjectsDecisionBeforeASharedOneOfItsName(t *testing.T) {
	const own = "projects/web/greetings-in-lowercase.md"
	for name, d := range map[string]factory.BriefDecision{
		"against it": {What: "The greeting is written in uppercase.", Instead: "lowercase", Kind: "product", Against: "greetings-in-lowercase"},
		"keeping it": {What: "The greeting is written in lowercase.", Instead: "uppercase", Kind: "product", Follows: "greetings-in-lowercase"},
	} {
		// The shelf's name is before or after the project's, by path.
		for _, shelf := range []string{"common", "words"} {
			t.Run(name+", with "+shelf, func(t *testing.T) {
				k, _ := decisionsKit(t)
				shared := "projects/" + shelf + "/greetings-in-lowercase.md"
				for p, content := range map[string]string{"remotes.yaml": "acme/web:\n  project: web\n  dir: web\n  also: [" + shelf + "]\n",
					shared: strings.ReplaceAll(lowercaseNote, "project:web", "project:"+shelf)} {
					if _, err := k.s.Store.PutBrain(p, []byte(content), "", "pc", "push"); err != nil {
						t.Fatal(err)
					}
				}
				brief, _ := json.Marshal(factory.Brief{SHA: "abc123", Summary: "x", Decisions: []factory.BriefDecision{d}})
				k.s.Store.SetBrief("acme/web", 4, "abc123", brief)
				pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
				if len(pq.Questions) != 1 || pq.Questions[0].Cites == nil || pq.Questions[0].Cites.Path != own {
					t.Fatalf("the question cites %+v, want the project's own", pq.Questions)
				}
				code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+pq.Questions[0].ID, `{"option":1}`)
				var a store.PullAnswer
				if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Proposal == "" {
					t.Fatalf("leaving it proposes nothing = %d %s", code, body)
				}
				if p, _ := k.s.Store.GetProposal(a.Proposal); len(p.Items) != 1 || p.Items[0].Path != own {
					t.Errorf("leaving it proposes %+v, want the project's note written again", p.Items)
				}
			})
		}
	}
}

func TestACorrectedDecisionIsCitedToTheUserAsItWasUntilItIsWrittenAgain(t *testing.T) {
	k, _ := decisionsKit(t)
	const was, says = "Greetings are written in lowercase, as the rest of the product's texts", "Only in the emails."
	if code, body := k.do("POST", "/api/wong/notes/correct", `{"path":"projects/web/greetings-in-lowercase.md","text":"`+says+`"}`); code != http.StatusOK {
		t.Fatalf("correcting it = %d %s", code, body)
	}
	var inbox []pullQuestions
	var work struct{ Decisions pullQuestions }
	if _, body := k.do("GET", "/api/decisions", ""); json.Unmarshal([]byte(body), &inbox) != nil || len(inbox) != 1 {
		t.Fatalf("the inbox = %s", body)
	}
	if _, body := k.do("GET", "/api/work/acme/web/4", ""); json.Unmarshal([]byte(body), &work) != nil || len(work.Decisions.Questions) == 0 {
		t.Fatalf("the work = %s", body)
	}
	pull := questionsAt(t, k, "/api/pulls/acme/web/4/decisions").Questions
	for where, qs := range map[string][]watch.Question{"the pull request": pull, "the inbox": inbox[0].Questions, "the work": work.Decisions.Questions} {
		if q := qs[0]; q.Cites == nil || q.Cites.Description != was || !strings.HasSuffix(q.Ask.Context, ": "+was) {
			t.Errorf("in %s it is cited as %+v, with %q", where, q.Cites, q.Ask.Context)
		}
	}
	comment := func(number int, note string) string {
		t.Helper()
		id := questionsAt(t, k, fmt.Sprintf("/api/pulls/acme/web/%d/decisions", number)).Questions[0].ID
		code, body := k.do("POST", fmt.Sprintf("/api/pulls/acme/web/%d/decisions/%s", number, id), fmt.Sprintf(`{"option":2,"note":%q}`, note))
		var a store.PullAnswer
		if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Draft == "" {
			t.Fatalf("changing it on #%d = %d %s", number, code, body)
		}
		return a.Draft
	}
	again := func(number int, task string) {
		p, _ := k.s.Store.GetPull("acme/web", 4)
		p.Pull.Number, p.TaskID = number, task
		k.s.Store.SavePull(p)
		k.s.Store.SetBrief("acme/web", number, "abc123", p.Brief)
	}
	for _, number := range []int{5, 6, 7} {
		again(number, "")
	}
	if got := comment(4, ""); !strings.HasSuffix(got, "I'd rather change it to: lowercase.") {
		t.Errorf("the comment for its author gives as the reason what the user said is not so: %q", got)
	}
	if got := comment(5, "It reads as shouting."); !strings.HasSuffix(got, "Why: It reads as shouting.") {
		t.Errorf("the comment for its author, with the user's reason = %q", got)
	}

	// The agents read the user's words too.
	if notes := (memory.Brain{Store: k.s.Store}).Decisions([]string{"web"}); len(notes) != 1 || !strings.Contains(notes[0].Description, says) {
		t.Errorf("the decisions of the brain = %+v", notes)
	}
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Shout the greeting"})
	k.s.Store.Start(task.ID)
	k.s.Store.Finish(task.ID, store.Done, json.RawMessage(`{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1","Text":"Done."}}]}`), "")
	again(8, task.ID)
	k.s.DecideAlone(context.Background(), "acme/web", 8)
	if got, _ := k.s.Store.Get(task.ID); !strings.Contains(got.Reply, "It goes against: greetings-in-lowercase: ") || !strings.Contains(got.Reply, says) {
		t.Errorf("the task's agent is told %q", got.Reply)
	}

	// Written again, the note is the reason as it is now; and as it was, with the correction undone.
	b := memory.Brain{Store: k.s.Store}
	w, _ := k.s.Store.WordsOn("projects/web/greetings-in-lowercase.md")
	k.s.Store.SetRewriting(w.ID, store.WordsRewriting, "", 0, time.Time{})
	w, _ = k.s.Store.WordsOn(w.Path)
	f, _ := k.s.Store.BrainFile(w.Path)
	if err := b.RewriteCorrected("kamar", *w, f.Sha, memory.Rewritten{Description: "Emails greet in lowercase", Body: "Only the emails do.", Kind: "decision"}); err != nil {
		t.Fatal(err)
	}
	if got := comment(6, ""); !strings.HasSuffix(got, "Why: Emails greet in lowercase") {
		t.Errorf("the comment for its author, once written again = %q", got)
	}
	if _, err := b.UndoCorrection("phone", w.Path); err != nil {
		t.Fatal(err)
	}
	if got := comment(7, ""); !strings.HasSuffix(got, "Why: "+was) {
		t.Errorf("the comment for its author, with the correction undone = %q", got)
	}
}

func TestChangingADecisionNamesTheNoteAfterWhatItIsAbout(t *testing.T) {
	k, _ := decisionsKit(t)
	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+pq.Questions[1].ID, `{"option":2}`)
	var a store.PullAnswer
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil {
		t.Fatalf("changing it = %d %s", code, body)
	}
	p, _ := k.s.Store.GetProposal(a.Proposal)
	n, err := note.Parse([]byte(p.Items[0].Note))
	if err != nil || p.Items[0].Path != "" || n.Name != "the-greeting-goes-on-its-own-line" ||
		n.Description != "the same line as the name, instead of: The greeting goes on its own line." {
		t.Errorf("the note = %q %q %v", n.Name, n.Description, err)
	}
}

func TestADraftOutlivesABriefThatWordsItsDecisionOtherwise(t *testing.T) {
	k, reviews := decisionsKit(t)
	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	id := pq.Questions[0].ID
	k.do("POST", "/api/pulls/acme/web/4/decisions/"+id, `{"option":2}`)
	brief, _ := json.Marshal(factory.Brief{SHA: "def456", Summary: "Greets in uppercase.", Decisions: []factory.BriefDecision{
		{What: "Greetings are shouted in capitals.", Instead: "lowercase", Kind: "product"}}})
	k.s.Store.SetBrief("acme/web", 4, "def456", brief)
	pq = questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	var kept *watch.Question
	for i, q := range pq.Questions {
		if q.ID == id {
			kept = &pq.Questions[i]
		}
	}
	if kept == nil || !drafted(kept.Answer) || kept.Decision.Instead != "lowercase" || kept.Decision.Kind != "product" {
		t.Fatalf("the draft left the pull request's page: %+v", pq.Questions)
	}
	var inbox []pullQuestions
	if _, body := k.do("GET", "/api/decisions", ""); json.Unmarshal([]byte(body), &inbox) != nil || len(inbox) != 1 ||
		!slices.ContainsFunc(inbox[0].Questions, func(q watch.Question) bool { return q.ID == id }) {
		t.Errorf("the draft left the inbox: %s", body)
	}
	if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+id+"/draft", `{"action":"publish"}`); code != http.StatusOK || len(reviews()) != 1 {
		t.Errorf("publishing it = %d %s", code, body)
	}
	if pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions"); slices.ContainsFunc(pq.Questions, func(q watch.Question) bool { return q.ID == id }) {
		t.Errorf("a published draft of a decision the brief no longer has still shows: %+v", pq.Questions)
	}
}

func TestADecisionAnsweredFromTheMCPProposesTheNoteTheWebDoes(t *testing.T) {
	proposed := func(k *kit, id string) string {
		t.Helper()
		answers, _ := k.s.Store.PullAnswers("acme/web", 4)
		a := answers["acme/web#4"][id]
		p, err := k.s.Store.GetProposal(a.Proposal)
		if err != nil || len(p.Items) != 1 {
			t.Fatalf("the proposal of %+v = %+v %v", a, p, err)
		}
		return p.Items[0].Path + "\n" + p.Items[0].Note
	}
	web, _ := decisionsKit(t)
	pq := questionsAt(t, web, "/api/pulls/acme/web/4/decisions")
	id := pq.Questions[0].ID
	if code, body := web.do("POST", "/api/pulls/acme/web/4/decisions/"+id, `{"option":1,"note":"Shouting fits this one."}`); code != http.StatusOK {
		t.Fatalf("answering from the web = %d %s", code, body)
	}

	k, _ := decisionsKit(t)
	k.s.Tools.PullQuestions, k.s.Tools.AnswerPull = k.s.PullQuestions, k.s.AnswerPull
	text, failed := k.mcpCall("get_pull", `{"repo":"acme/web","number":4}`)
	var v struct {
		Decisions []struct {
			ID          string
			Options     []struct{ Option int }
			Recommended int
			Open        bool
		}
	}
	if failed || json.Unmarshal([]byte(text), &v) != nil || len(v.Decisions) != len(pq.Questions) {
		t.Fatalf("get_pull = %s", text)
	}
	if d := v.Decisions[0]; d.ID != id || len(d.Options) != 3 || d.Options[1].Option != 2 || d.Recommended != pq.Questions[0].Ask.Recommended || !d.Open {
		t.Errorf("get_pull gives the decision as %+v, the web as %+v", d, pq.Questions[0])
	}
	if text, failed := k.mcpCall("answer_pull_decision", fmt.Sprintf(`{"repo":"acme/web","number":4,"id":%q,"option":1,"note":"Shouting fits this one."}`, id)); failed ||
		!strings.Contains(text, `"answered":"keep"`) || !strings.Contains(text, `"proposal"`) {
		t.Fatalf("answer_pull_decision = %s", text)
	}
	if got, want := proposed(k, id), proposed(web, id); got != want {
		t.Errorf("from the MCP the note proposed is\n%s\nand from the web\n%s", got, want)
	}
	if text, failed := k.mcpCall("answer_pull_decision", fmt.Sprintf(`{"repo":"acme/web","number":4,"id":%q,"option":2}`, id)); !failed || !strings.Contains(text, "already answered") {
		t.Errorf("answering it again = %s", text)
	}
	if text, failed := k.mcpCall("answer_pull_decision", `{"repo":"acme/web","number":4,"id":"nope","option":1}`); !failed || !strings.Contains(text, "no decision") {
		t.Errorf("answering a decision it does not have = %s", text)
	}
}

func TestKamarAnswersTheDecisionsOfItsTaskAloneWithTheRecommendedOption(t *testing.T) {
	k, reviews := decisionsKit(t)
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Shout the greeting"})
	k.s.Store.Start(task.ID)
	report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1","Text":"Done."}}]}`
	k.s.Store.Finish(task.ID, store.Done, json.RawMessage(report), "")
	p, _ := k.s.Store.GetPull("acme/web", 4)
	p.TaskID = task.ID
	k.s.Store.SavePull(p)
	if mode := k.s.Config.Get().PullDecisions.Decide(); mode != config.DecideRecommended {
		t.Fatalf("the mode unless kamar.yaml says otherwise = %s", mode)
	}

	k.s.DecideAlone(context.Background(), "acme/web", 4)

	if _, body := k.do("GET", "/api/decisions", ""); strings.TrimSpace(body) != "[]" {
		t.Errorf("decisions that wait for the user = %s", body)
	}
	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	if len(pq.Questions) != 2 {
		t.Fatalf("the questions = %+v", pq.Questions)
	}
	for _, q := range pq.Questions {
		if q.Open() || q.Answer == nil || !q.Answer.ByKamar || q.Answer.Proposal == "" {
			t.Fatalf("%q was answered %+v", q.Decision.What, q.Answer)
		}
		switch q.Decision.Kind {
		case "product":
			if q.Answer.Choice != store.AnswerChange || q.Answer.Task != task.ID {
				t.Errorf("the decision against the brain was answered %+v", q.Answer)
			}
		case "design":
			if q.Answer.Choice != store.AnswerKeep || q.Answer.Task != "" {
				t.Errorf("the decision to leave was answered %+v", q.Answer)
			}
			if p, _ := k.s.Store.GetProposal(q.Answer.Proposal); len(p.Items) != 1 || !strings.Contains(p.Items[0].Note, "The greeting goes on its own line.") ||
				!strings.Contains(p.Items[0].Note, "kamar decided it alone with the recommended option") || strings.Contains(p.Items[0].Note, "not looked") ||
				!strings.Contains(p.Why, "kamar decided alone") {
				t.Errorf("the note it proposes = %+v", p)
			}
		}
	}
	got, _ := k.s.Store.Get(task.ID)
	if got.State != store.Queued || !strings.Contains(got.Reply, "Change it to: lowercase") {
		t.Errorf("the task = %s, told %q", got.State, got.Reply)
	}
	if len(reviews()) != 0 {
		t.Errorf("a task's pull request got a review on GitHub: %+v", reviews())
	}

	k.s.DecideAlone(context.Background(), "acme/web", 4)
	if again, _ := k.s.Store.Get(task.ID); again.Reply != got.Reply || again.State != store.Queued {
		t.Errorf("deciding again told the task %q", again.Reply)
	}
	changed := pq.Questions[0]
	if pq.Questions[0].Decision.Kind == "design" {
		changed = pq.Questions[1]
	}
	if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+changed.ID, `{"option":1}`); code != http.StatusConflict || !strings.Contains(body, "has not ended") {
		t.Errorf("leaving it while the round kamar started waits = %d %s", code, body)
	}
	k.s.Store.Start(task.ID)
	k.s.Store.Finish(task.ID, store.Done, json.RawMessage(report), "")
	code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+changed.ID, `{"option":1,"note":"Shouting is fine here."}`)
	var a store.PullAnswer
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.ByKamar || a.Choice != store.AnswerKeep || a.Task != task.ID {
		t.Errorf("the user changing what kamar decided = %d %s", code, body)
	}
	if back, _ := k.s.Store.Get(task.ID); back.State != store.Queued || !strings.Contains(back.Reply, "left as it was") || !strings.Contains(back.Reply, "Shouting is fine here.") {
		t.Errorf("the task = %s, told %q", back.State, back.Reply)
	}
	if p, _ := k.s.Store.GetProposal(changed.Answer.Proposal); p.State != store.Superseded || p.ReplacedBy != a.Proposal || a.Proposal == "" {
		t.Errorf("kamar's proposal once the user answered otherwise = %s, replaced by %q, not %q", p.State, p.ReplacedBy, a.Proposal)
	}
	if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+changed.ID, `{"option":2}`); code != http.StatusConflict {
		t.Errorf("answering what the user answered = %d %s", code, body)
	}
	kept := pq.Questions[0]
	if kept.ID == changed.ID {
		kept = pq.Questions[1]
	}
	before, _ := k.s.Store.Get(task.ID)
	if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+kept.ID, `{"option":3}`); code != http.StatusOK {
		t.Errorf("talking over what kamar left = %d %s", code, body)
	}
	if after, _ := k.s.Store.Get(task.ID); after.Reply != before.Reply {
		t.Errorf("talking it over told the task %q", after.Reply)
	}
	if p, _ := k.s.Store.GetProposal(kept.Answer.Proposal); p.State != store.Rejected {
		t.Errorf("kamar's proposal once the user talks it over = %s", p.State)
	}

	// A later brief that words the decision otherwise does not have kamar send the task to another round.
	k.s.Store.Start(task.ID)
	k.s.Store.Finish(task.ID, store.Done, json.RawMessage(report), "")
	again, _ := json.Marshal(factory.Brief{SHA: "abc124", Summary: "Greets in uppercase.", Decisions: []factory.BriefDecision{
		{What: "The greeting is in capitals.", Instead: "lowercase", Kind: "product", Files: []string{"greet.sh"}, Against: "greetings-in-lowercase"},
	}})
	k.s.Store.SetBrief("acme/web", 4, "abc124", again)
	k.s.DecideAlone(context.Background(), "acme/web", 4)
	if back, _ := k.s.Store.Get(task.ID); back.State != store.Done {
		t.Errorf("a second round kamar sent alone: the task is %s, told %q", back.State, back.Reply)
	}
	var waiting []pullQuestions
	if _, body := k.do("GET", "/api/decisions", ""); json.Unmarshal([]byte(body), &waiting) != nil || len(waiting) != 1 ||
		len(waiting[0].Questions) != 1 || waiting[0].Questions[0].Answer != nil {
		t.Errorf("the decision that came back waits for the user = %s", body)
	}
}

func TestKamarLeavesTheDraftOfSomeoneElsesPullRequestToTheUser(t *testing.T) {
	k, reviews := decisionsKit(t)
	k.s.DecideAllAlone(context.Background())
	var waiting []pullQuestions
	if _, body := k.do("GET", "/api/decisions", ""); json.Unmarshal([]byte(body), &waiting) != nil || len(waiting) != 1 ||
		len(waiting[0].Questions) != 1 || !drafted(waiting[0].Questions[0].Answer) || !waiting[0].Questions[0].Answer.ByKamar {
		t.Errorf("decisions that wait for the user = %s", body)
	}
	if len(reviews()) != 0 {
		t.Errorf("a review went to GitHub without the user's OK: %+v", reviews())
	}
}

func TestKamarAsksWhenTheModeSaysSo(t *testing.T) {
	k, _ := decisionsKit(t)
	if code, body := k.do("POST", "/api/settings", `{"pull_decisions":{"mode":"ask","kinds":["product","design"]}}`); code != http.StatusOK {
		t.Fatalf("saving = %d %s", code, body)
	}
	k.s.DecideAlone(context.Background(), "acme/web", 4)
	var waiting []pullQuestions
	if _, body := k.do("GET", "/api/decisions", ""); json.Unmarshal([]byte(body), &waiting) != nil || len(waiting) != 1 || len(waiting[0].Questions) != 2 {
		t.Errorf("decisions that wait for the user = %s", body)
	}
	// An app that only knows the switch sends the mode it read with it.
	k.do("POST", "/api/settings", `{"pull_decisions":{"on":false,"mode":"ask","kinds":["product","design"]}}`)
	if d := k.s.Config.Get().PullDecisions; d.Decide() != config.DecideOff {
		t.Errorf("turned off by the switch = %+v", d)
	}
	k.do("POST", "/api/settings", `{"pull_decisions":{"on":true,"mode":"ask","kinds":["product","design"]}}`)
	if code, _ := k.do("POST", "/api/settings", `{"pull_decisions":{"mode":"sometimes","kinds":["product"]}}`); code != http.StatusBadRequest {
		t.Errorf("a mode there is not = %d", code)
	}

	// Back to deciding alone, kamar answers what waited, but for the draft that waits for the user's OK.
	if code, body := k.do("POST", "/api/settings", `{"pull_decisions":{"mode":"recommended","kinds":["product","design"]}}`); code != http.StatusOK {
		t.Fatalf("saving = %d %s", code, body)
	}
	waiting = nil
	if _, body := k.do("GET", "/api/decisions", ""); json.Unmarshal([]byte(body), &waiting) != nil || len(waiting) != 1 ||
		len(waiting[0].Questions) != 1 || !drafted(waiting[0].Questions[0].Answer) || !waiting[0].Questions[0].Answer.ByKamar {
		t.Errorf("decisions that wait for the user once kamar decides = %s", body)
	}
}

func TestKamarChangesWhatGoesAgainstTwoNotesInOneRound(t *testing.T) {
	k, _ := decisionsKit(t)
	second := strings.NewReplacer("greetings-in-lowercase", "greetings-without-exclamations",
		"Greetings are written in lowercase, as the rest of the product's texts", "Greetings end without exclamation marks").Replace(lowercaseNote)
	if _, err := k.s.Store.PutBrain("projects/web/greetings-without-exclamations.md", []byte(second), "", "test", "push"); err != nil {
		t.Fatal(err)
	}
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Shout the greeting"})
	k.s.Store.Start(task.ID)
	report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1","Text":"Done."}}]}`
	k.s.Store.Finish(task.ID, store.Done, json.RawMessage(report), "")
	p, _ := k.s.Store.GetPull("acme/web", 4)
	p.TaskID = task.ID
	k.s.Store.SavePull(p)
	brief, _ := json.Marshal(factory.Brief{SHA: "abc123", Summary: "Shouts the greeting.", Decisions: []factory.BriefDecision{
		{What: "The greeting is written in uppercase.", Instead: "lowercase", Kind: "product", Files: []string{"greet.sh"}, Against: "greetings-in-lowercase"},
		{What: "The greeting ends with three exclamation marks.", Instead: "no exclamation mark", Kind: "design", Files: []string{"greet.sh"}, Against: "greetings-without-exclamations"},
	}})
	k.s.Store.SetBrief("acme/web", 4, "abc123", brief)

	k.s.DecideAlone(context.Background(), "acme/web", 4)

	got, _ := k.s.Store.Get(task.ID)
	if got.State != store.Queued || !strings.Contains(got.Reply, "Change it to: lowercase") || !strings.Contains(got.Reply, "Change it to: no exclamation mark") {
		t.Errorf("the task = %s, told %q", got.State, got.Reply)
	}
	if _, body := k.do("GET", "/api/decisions", ""); strings.TrimSpace(body) != "[]" {
		t.Errorf("decisions that wait for the user = %s", body)
	}
	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	for _, q := range pq.Questions {
		if q.Answer == nil || !q.Answer.ByKamar || q.Answer.Choice != store.AnswerChange || q.Answer.Task != task.ID || q.Answer.Cites == "" {
			t.Errorf("%q was answered %+v", q.Decision.What, q.Answer)
		}
	}
}

// kamarChangedATask is the kit with someone else's pull request made a task's, whose decisions kamar answered alone:
// the one against the brain changed in a round of the task, which ended, and the other left. It returns the task and
// the id of the decision kamar had changed.
func kamarChangedATask(t *testing.T) (*kit, store.Task, string) {
	k, _ := decisionsKit(t)
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Shout the greeting"})
	k.s.Store.Start(task.ID)
	report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1","Text":"Done."}}]}`
	k.s.Store.Finish(task.ID, store.Done, json.RawMessage(report), "")
	p, _ := k.s.Store.GetPull("acme/web", 4)
	p.TaskID = task.ID
	k.s.Store.SavePull(p)
	k.s.DecideAlone(context.Background(), "acme/web", 4)
	told, _ := k.s.Store.Get(task.ID)
	heard, _ := json.Marshal(told.Reply)
	k.s.Store.Start(task.ID)
	after := strings.Replace(report, "]}", `,{"Number":2,"Agent":{"SessionID":"s1","Text":"Changed."},"Told":`+string(heard)+"}]}", 1)
	k.s.Store.Finish(task.ID, store.Done, json.RawMessage(after), "")
	for _, q := range questionsAt(t, k, "/api/pulls/acme/web/4/decisions").Questions {
		if q.Answer != nil && q.Answer.ByKamar && q.Answer.Choice == store.AnswerChange {
			return k, task, q.ID
		}
	}
	t.Fatal("kamar changed no decision")
	return nil, task, ""
}

// What kamar wants changed on its own is kamar's, and what the user then answers of it is theirs.
func TestWhatKamarChangesAloneIsNotTheUserSteppingIn(t *testing.T) {
	k, task, id := kamarChangedATask(t)
	spoken := func(want bool) {
		t.Helper()
		if got, err := k.s.Store.SpokenTo([]string{task.ID}); err != nil || len(got[task.ID]) > 0 != want {
			t.Errorf("the user told the task something: %v, %v", got[task.ID], err)
		}
	}
	spoken(false)
	all, _ := k.s.Store.RepliesOf(task.ID)
	if len(all) != 1 || all[0].By != store.ByKamar {
		t.Errorf("the task went on %+v", all)
	}

	if m, _ := k.s.Store.Measures([]string{task.ID}); len(m[task.ID].Rounds) != 2 || m[task.ID].Rounds[1].Why != store.WhyDecisions || m[task.ID].Rounds[1].Said != "" {
		t.Errorf("it measures %+v", m[task.ID])
	}

	if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+id, `{"option":1}`); code != http.StatusOK {
		t.Fatalf("leaving it as it was = %d %s", code, body)
	}
	spoken(true)
}

// saidOnGoingOn is what is kept that the user asked of a queued task once it went on with it.
func saidOnGoingOn(t *testing.T, k *kit, id string) string {
	t.Helper()
	task, err := k.s.Store.Get(id)
	if err != nil || task.State != store.Queued {
		t.Fatalf("the task is %s, %v: it does not go on", task.State, err)
	}
	k.s.Store.Start(id)
	told, _ := json.Marshal(task.Reply)
	k.s.Store.Finish(id, store.Done, json.RawMessage(`{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1},{"Number":2,"Agent":{"SessionID":"s1"},"Told":`+string(told)+`}]}`), "")
	all, err := k.s.Store.Measures([]string{id})
	if err != nil || len(all[id].Rounds) != 2 || all[id].Rounds[1].Why != store.WhyUser {
		t.Fatalf("it measures %+v, %v", all[id], err)
	}
	return all[id].Rounds[1].Said
}

func TestWhatTheUserAnswersToADecisionIsKeptAsWhatTheyAsked(t *testing.T) {
	for note, want := range map[string]string{`"We never shout.\nNot here."`: "We never shout.", `""`: "Change it to: lowercase"} {
		k, _ := decisionsKit(t)
		task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Shout the greeting"})
		k.s.Store.Start(task.ID)
		k.s.Store.Finish(task.ID, store.Done, json.RawMessage(`{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`), "")
		p, _ := k.s.Store.GetPull("acme/web", 4)
		p.TaskID = task.ID
		k.s.Store.SavePull(p)
		id := questionsAt(t, k, "/api/pulls/acme/web/4/decisions").Questions[0].ID
		if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+id, `{"option":2,"note":`+note+`}`); code != http.StatusOK {
			t.Fatalf("changing it = %d %s", code, body)
		}
		if got := saidOnGoingOn(t, k, task.ID); got != want {
			t.Errorf("changing it with the note %s keeps %q, not %q", note, got, want)
		}
	}
	for note, want := range map[string]string{`"Shouting is fine here."`: "Shouting is fine here.", `""`: "It decided: The greeting is written in uppercase."} {
		k, task, id := kamarChangedATask(t)
		if code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+id, `{"option":1,"note":`+note+`}`); code != http.StatusOK {
			t.Fatalf("leaving it = %d %s", code, body)
		}
		if got := saidOnGoingOn(t, k, task.ID); got != want {
			t.Errorf("leaving it with the note %s keeps %q, not %q", note, got, want)
		}
	}
}

func TestACommentOnThePageOfATaskIsKeptAsWhatTheUserAsked(t *testing.T) {
	k := setup(t)
	k.pair()
	for _, spot := range []string{"", "#total"} {
		task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Draw the plan"})
		k.s.Store.Start(task.ID)
		page, err := k.s.Store.PublishPage("", "The plan: a draft", task.ID, map[string][]byte{"index.html": []byte("x")})
		if err != nil {
			t.Fatal(err)
		}
		k.s.Store.Finish(task.ID, store.Done, json.RawMessage(`{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1"}}]}`), "")
		if code, body := k.do("POST", "/api/pages/"+page.ID+"/comments", `{"spot":"`+spot+`","text":"Round it\nand up"}`); code != http.StatusCreated || !strings.Contains(body, `"not_told":""`) {
			t.Fatalf("the comment = %d %s", code, body)
		}
		if got := saidOnGoingOn(t, k, task.ID); got != "Round it" {
			t.Errorf("a comment at %q is kept as %q", spot, got)
		}
	}
}

func TestKamarTellsItsChangesToATaskThatRunsAsItsOwn(t *testing.T) {
	k, _ := decisionsKit(t)
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Shout the greeting"})
	k.s.Store.Start(task.ID)
	p, _ := k.s.Store.GetPull("acme/web", 4)
	p.TaskID = task.ID
	k.s.Store.SavePull(p)
	k.s.DecideAlone(context.Background(), "acme/web", 4)
	said, _ := k.s.Store.TaskMessages(task.ID)
	if len(said) != 1 || said[0].Sender != "kamar" || !strings.Contains(said[0].Text, "Change it to: lowercase") {
		t.Errorf("the task was told %+v", said)
	}
	if got, _ := k.s.Store.SpokenTo([]string{task.ID}); len(got[task.ID]) > 0 {
		t.Error("what kamar told it as it ran counts as the user's")
	}
}

func TestLeavingWhatKamarChangedAfterTalkingItOverUndoesIt(t *testing.T) {
	k, task, id := kamarChangedATask(t)
	before, _ := k.s.Store.Get(task.ID)
	code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+id, `{"option":3}`)
	var a store.PullAnswer
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Choice != store.AnswerTalk || a.Task != task.ID {
		t.Fatalf("talking over what kamar changed = %d %s", code, body)
	}
	if after, _ := k.s.Store.Get(task.ID); after.State != store.Done || after.Reply != before.Reply {
		t.Errorf("talking it over told the task: %s %q", after.State, after.Reply)
	}

	// While it is talked over, a later brief that words it otherwise sends no round of its own.
	again, _ := json.Marshal(factory.Brief{SHA: "abc124", Summary: "Greets in uppercase.", Decisions: []factory.BriefDecision{
		{What: "The greeting is written in uppercase.", Instead: "lowercase", Kind: "product", Files: []string{"greet.sh"}, Against: "greetings-in-lowercase"},
		{What: "The greeting is in capitals.", Instead: "lowercase", Kind: "product", Files: []string{"greet.sh"}, Against: "greetings-in-lowercase"},
	}})
	k.s.Store.SetBrief("acme/web", 4, "abc124", again)
	k.s.DecideAlone(context.Background(), "acme/web", 4)
	if after, _ := k.s.Store.Get(task.ID); after.State != store.Done {
		t.Errorf("a second round kamar sent alone: the task is %s, told %q", after.State, after.Reply)
	}

	code, body = k.do("POST", "/api/pulls/acme/web/4/decisions/"+id, `{"option":1,"note":"Shouting is fine here."}`)
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Choice != store.AnswerKeep || a.Task != task.ID {
		t.Fatalf("leaving it after talking it over = %d %s", code, body)
	}
	if back, _ := k.s.Store.Get(task.ID); back.State != store.Queued || !strings.Contains(back.Reply, "left as it was") {
		t.Errorf("the task = %s, told %q", back.State, back.Reply)
	}
}

func TestChangingWhatKamarChangedAfterTalkingItOverSendsNoOtherRound(t *testing.T) {
	k, task, id := kamarChangedATask(t)
	k.do("POST", "/api/pulls/acme/web/4/decisions/"+id, `{"option":3}`)
	code, body := k.do("POST", "/api/pulls/acme/web/4/decisions/"+id, `{"option":2}`)
	var a store.PullAnswer
	if code != http.StatusOK || json.Unmarshal([]byte(body), &a) != nil || a.Choice != store.AnswerChange || a.Task != task.ID || a.ByKamar {
		t.Fatalf("changing it after talking it over = %d %s", code, body)
	}
	if after, _ := k.s.Store.Get(task.ID); after.State != store.Done {
		t.Errorf("the task had another round: %s, told %q", after.State, after.Reply)
	}
}

func TestKamarTriesAgainTheChangesItsTaskCouldNotTake(t *testing.T) {
	k, _ := decisionsKit(t)
	// Queued, as to fix its CI: it cannot go on with another round until that ends.
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Shout the greeting"})
	p, _ := k.s.Store.GetPull("acme/web", 4)
	p.TaskID = task.ID
	k.s.Store.SavePull(p)

	k.s.DecideAlone(context.Background(), "acme/web", 4)

	pq := questionsAt(t, k, "/api/pulls/acme/web/4/decisions")
	for _, q := range pq.Questions {
		switch q.Decision.Kind {
		case "product":
			if q.Answer != nil || q.Stuck != "" {
				t.Errorf("the change its task could not take yet was answered %+v, stuck %q", q.Answer, q.Stuck)
			}
		case "design":
			if q.Answer == nil || !q.Answer.ByKamar || q.Answer.Choice != store.AnswerKeep {
				t.Errorf("the decision to leave was answered %+v", q.Answer)
			}
		}
	}

	k.s.Store.Start(task.ID)
	report := `{"Worktree":{"Dir":"/w/x","Branch":"kamar/x"},"Rounds":[{"Number":1,"Agent":{"SessionID":"s1","Text":"Done."}}]}`
	k.s.Store.Finish(task.ID, store.Done, json.RawMessage(report), "")
	k.s.DecideAllAlone(context.Background())

	if _, body := k.do("GET", "/api/decisions", ""); strings.TrimSpace(body) != "[]" {
		t.Errorf("decisions that wait for the user = %s", body)
	}
	for _, q := range questionsAt(t, k, "/api/pulls/acme/web/4/decisions").Questions {
		if q.Decision.Kind == "product" && (q.Answer == nil || !q.Answer.ByKamar || q.Answer.Choice != store.AnswerChange || q.Answer.Task != task.ID) {
			t.Errorf("the change, once its task can take it, was answered %+v", q.Answer)
		}
	}
	if got, _ := k.s.Store.Get(task.ID); got.State != store.Queued || !strings.Contains(got.Reply, "Change it to: lowercase") {
		t.Errorf("the task = %s, told %q", got.State, got.Reply)
	}
}

func TestADecisionWhoseTaskCannotGoOnSaysWhyKamarDidNotChangeIt(t *testing.T) {
	k, _ := decisionsKit(t)
	// It ended before it had a worktree: no waiting lets it go on.
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Shout the greeting"})
	k.s.Store.Start(task.ID)
	k.s.Store.Finish(task.ID, store.Failed, json.RawMessage(`{}`), "it failed")
	p, _ := k.s.Store.GetPull("acme/web", 4)
	p.TaskID = task.ID
	k.s.Store.SavePull(p)

	// Whoever reads it says so, before kamar tried anything, as the kamar mcp of a computer does.
	for _, q := range questionsAt(t, k, "/api/pulls/acme/web/4/decisions").Questions {
		if q.Stuck != mcp.NewTaskNoWorktree {
			t.Errorf("%q, before kamar decided, says stuck %q", q.Decision.What, q.Stuck)
		}
	}

	k.s.DecideAlone(context.Background(), "acme/web", 4)

	for _, q := range questionsAt(t, k, "/api/pulls/acme/web/4/decisions").Questions {
		switch q.Decision.Kind {
		case "product":
			if q.Answer != nil || q.Stuck != mcp.NewTaskNoWorktree {
				t.Errorf("the change its task cannot take was answered %+v, stuck %q", q.Answer, q.Stuck)
			}
		case "design":
			if q.Answer == nil || !q.Answer.ByKamar || q.Stuck != "" {
				t.Errorf("the decision to leave was answered %+v, stuck %q", q.Answer, q.Stuck)
			}
		}
	}
	k.s.Tools.PullQuestions = k.s.PullQuestions
	if text, failed := k.mcpCall("get_pull", `{"repo":"acme/web","number":4}`); failed || !strings.Contains(text, `"takes_a_new_task":"its task ended before it had a worktree"`) {
		t.Errorf("get_pull = %s", text)
	}
}
