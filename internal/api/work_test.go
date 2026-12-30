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
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

type workRead struct {
	Task *struct {
		ID     string `json:"id"`
		State  string `json:"state"`
		Rounds []struct {
			Number   int `json:"number"`
			Evidence []struct {
				Name string `json:"name"`
				URL  string `json:"url"`
			} `json:"evidence"`
			Review *struct {
				Approved bool `json:"approved"`
			} `json:"review"`
		} `json:"rounds"`
	} `json:"task"`
	Pull *struct {
		Pull  string `json:"pull"`
		State string `json:"state"`
		Brief *struct {
			Risks []struct {
				Level string `json:"level"`
			} `json:"risks"`
		} `json:"brief"`
	} `json:"pull"`
	Lines *struct {
		Additions int `json:"additions"`
		Deletions int `json:"deletions"`
	} `json:"lines"`
	Decisions *struct {
		Questions []struct {
			ID string `json:"id"`
		} `json:"questions"`
	} `json:"decisions"`
	From *workFrom `json:"from"`
	Why  string    `json:"why"`
	Does string    `json:"does"`
}

func (k *kit) work(id string) workRead {
	k.t.Helper()
	code, body := k.do("GET", "/api/work/"+id, "")
	var v workRead
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the work %s = %d %s", id, code, body)
	}
	return v
}

func TestAWorkComesWholeInOneAnswer(t *testing.T) {
	k := setupLists(t)
	k.s.Tools.Data = k.s.Data
	report := reportJSON(t, factory.Report{Rounds: []factory.Round{
		{Number: 1, Review: &factory.Review{Summary: "Not yet.", Findings: []factory.Finding{{File: "a.go", Severity: "major", Problem: "It loses the cart"}}}},
		{Number: 2, Evidence: []factory.EvidenceFile{{Name: "cart.png", Kind: "image", Size: 12}}, Review: &factory.Review{Summary: "Good."}},
	}})
	k.addRaw("00000001", store.Done, report, time.Now().Add(-time.Hour), map[string]any{"pr_number": 7, "pr_url": "https://github.com/acme/api/pull/7"})
	kept := factory.EvidenceDir(k.s.Data, "00000001", 2)
	if err := os.MkdirAll(kept, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, "cart.png"), []byte("a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	brief, err := json.Marshal(factory.Brief{Summary: "It keeps the cart.", Why: "It got lost.", Risks: []factory.BriefRisk{{Level: "high", What: "It moves the payments"}},
		Decisions: []factory.BriefDecision{{What: "The cart lives a month", Instead: "A week", Kind: "product"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: "00000001", Pull: github.Pull{Number: 7, Title: "Keep the cart", State: "open", HeadSHA: "abc"},
		Files: []github.File{{Path: "a.go", Additions: 3}}}); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Store.SetBrief("acme/api", 7, "abc", brief); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"00000001", "acme/api/7"} {
		v := k.work(id)
		if v.Task == nil || v.Task.ID != "00000001" || len(v.Task.Rounds) != 2 {
			t.Fatalf("%s: the task = %+v", id, v.Task)
		}
		if r := v.Task.Rounds[1]; r.Review == nil || !r.Review.Approved || len(r.Evidence) != 1 || r.Evidence[0].URL == "" {
			t.Errorf("%s: its last round = %+v", id, r)
		}
		if v.Pull == nil || v.Pull.Pull != "acme/api#7" || v.Pull.Brief == nil || v.Pull.Brief.Risks[0].Level != "high" {
			t.Errorf("%s: its pull request = %+v", id, v.Pull)
		}
		if v.Decisions == nil || len(v.Decisions.Questions) != 1 {
			t.Errorf("%s: its decisions = %+v", id, v.Decisions)
		}
	}
}

func TestAWorkIsSomeoneElsesPullRequestToo(t *testing.T) {
	k := setupLists(t)
	k.pull(9, "", "abc")
	if v := k.work("acme/api/9"); v.Task != nil || v.Pull == nil || v.Pull.State != "open" || v.Decisions != nil {
		t.Errorf("someone else's = %+v", v)
	}
}

func TestARunningWorkSaysItsLinesOnceItChangedSome(t *testing.T) {
	k := setupLists(t)
	k.addRaw("00000001", store.Running, "", time.Now(), nil)
	if v := k.work("00000001"); v.Lines != nil {
		t.Errorf("before it changes anything = %+v", v.Lines)
	}
	if err := k.s.Store.LiveChanges("00000001", json.RawMessage(`{"files":[{"path":"a.go","additions":3,"deletions":1}]}`)); err != nil {
		t.Fatal(err)
	}
	if v := k.work("00000001"); v.Lines == nil || v.Lines.Additions != 3 || v.Lines.Deletions != 1 {
		t.Errorf("once it changed some = %+v", v.Lines)
	}
	// What a round before left counts too, until its new run says its own.
	k.addRaw("00000002", store.Running, reportJSON(t, factory.Report{Changes: []repo.Change{{Path: "b.go", Additions: 2}}}), time.Now(), nil)
	if v := k.work("00000002"); v.Lines == nil || v.Lines.Additions != 2 {
		t.Errorf("after a round before = %+v", v.Lines)
	}
}

func TestAWorkWithNoPullRequestHasOnlyItsTask(t *testing.T) {
	k := setupLists(t)
	k.addRaw("00000001", store.Backlog, "", time.Now(), nil)
	// kamar has not read this one's pull request from GitHub yet.
	k.addRaw("00000002", store.Done, "", time.Now(), map[string]any{"pr_number": 8, "pr_url": "https://github.com/acme/api/pull/8"})
	for _, id := range []string{"00000001", "00000002"} {
		if v := k.work(id); v.Task == nil || v.Task.ID != id || v.Pull != nil {
			t.Errorf("%s = %+v", id, v)
		}
	}
	for _, id := range []string{"none", "acme/api/99"} {
		if code, body := k.do("GET", "/api/work/"+id, ""); code != http.StatusNotFound {
			t.Errorf("%s = %d %s", id, code, body)
		}
	}
}

// issuesOutside has kamar read issues of doubles of Linear and GitHub: ENG-1 and acme/api#4, and no other.
func (k *kit) issuesOutside() {
	k.t.Helper()
	lin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if data, _ := io.ReadAll(r.Body); !strings.Contains(string(data), "ENG-1") {
			fmt.Fprint(w, `{"errors":[{"message":"Entity not found: Issue"}]}`)
			return
		}
		fmt.Fprint(w, `{"data":{"issue":{"identifier":"ENG-1","title":"The cart empties","url":"https://linear.example.com/ENG-1","team":{"key":"ENG"},"state":{"name":"Todo","type":"unstarted"}}}}`)
	}))
	k.t.Cleanup(lin.Close)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/api/issues/4" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"number":4,"title":"The cart is slow","html_url":"https://github.example.com/acme/api/issues/4","state":"open"}`)
	}))
	k.t.Cleanup(hub.Close)
	k.t.Cleanup(k.s.Settle)
	k.s.Sources = map[string]Source{
		"linear": LinearIssues{Config: k.s.Config, Key: func() (string, error) { return "lin", nil }, URL: lin.URL},
		"issue": &GitHubIssues{Config: k.s.Config, Access: func(context.Context, string) (github.Repo, github.Client, error) {
			return github.Repo{Owner: "acme", Name: "api"}, github.Client{Token: "t", API: hub.URL}, nil
		}},
	}
}

func TestAPullRequestOfATaskSaysItsIssueAndWhyItWasAsked(t *testing.T) {
	k := setupBloom(t)
	k.issuesOutside()
	own := ask[issueCard](k, 200, "POST", "/api/issues", fields{"title": "The cart forgets", "project": "Bloom"}).Ref
	why := "# The cart empties\n\n## Why\n\nWho reloads the page loses the cart, and `buys` nothing.\n\n## What to do\n\nKeep it."
	number := 100
	for name, c := range map[string]struct {
		task store.Task
		// at once is what it says before kamar reads the issue where it is.
		atOnce, then *workFrom
		why          string
	}{
		"of Linear": {store.Task{Issue: "ENG-1", Text: why}, &workFrom{Kind: "linear", Ref: "ENG-1"},
			&workFrom{"linear", "ENG-1", "The cart empties", "https://linear.example.com/ENG-1"}, "Who reloads the page loses the cart, and buys nothing."},
		"of GitHub": {store.Task{Issue: "acme/api#4", Text: "Make it fast"}, &workFrom{Kind: "github", Ref: "acme/api#4"},
			&workFrom{"github", "acme/api#4", "The cart is slow", "https://github.example.com/acme/api/issues/4"}, ""},
		"of kamar's own": {store.Task{OwnIssue: own, Text: "Remember it"}, &workFrom{Kind: "kamar", Ref: own, Title: "The cart forgets"},
			&workFrom{Kind: "kamar", Ref: own, Title: "The cart forgets"}, ""},
		"of one that is gone": {store.Task{Issue: "ENG-9", Text: "Tidy it"}, &workFrom{Kind: "linear", Ref: "ENG-9"}, &workFrom{Kind: "linear", Ref: "ENG-9"}, ""},
		"of none":             {store.Task{Text: why}, nil, nil, "Who reloads the page loses the cart, and buys nothing."},
	} {
		c.task.Source, c.task.State = listSource, store.Done
		made, err := k.s.Store.Add(c.task)
		if err != nil {
			t.Fatal(err)
		}
		number++
		if err := k.s.Store.SetPR(made.ID, number, fmt.Sprintf("https://github.com/acme/api/pull/%d", number)); err != nil {
			t.Fatal(err)
		}
		k.pull(number, made.ID, "abc")
		if v := k.work(made.ID); !reflect.DeepEqual(v.From, c.atOnce) || v.Why != c.why {
			t.Errorf("%s, at once: %+v, %q", name, v.From, v.Why)
		}
		k.s.Settle()
		if v := k.work(made.ID); !reflect.DeepEqual(v.From, c.then) {
			t.Errorf("%s, once it is read: %+v", name, v.From)
		}
	}
}

func TestAPullRequestOfATaskSaysWhatItDoesAsItWasAskedOrAsItsDescriptionOpens(t *testing.T) {
	k := setupBloom(t)
	const asked, body = "# The cart empties\n\n## What to do\n\n- Keep it with the user. For a month.\n- The page says so.", "The cart is now kept with its user.\n\n## Checks\n\ngo test"
	number := 100
	for name, c := range map[string]struct {
		text, body string
		state      store.State
		does       string
	}{
		"as it was asked":             {asked, body, store.Done, "Keep it with the user. The page says so."},
		"as it goes on again":         {asked, body, store.Running, "Keep it with the user. The page says so."},
		"asked with no part for it":   {"The cart empties", body, store.Done, "The cart is now kept with its user."},
		"one that did not work out":   {asked, body, store.NeedsHuman, "The cart is now kept with its user."},
		"with nothing that says what": {"The cart empties", "", store.Done, ""},
	} {
		made, err := k.s.Store.Add(store.Task{Source: listSource, Text: c.text})
		if err != nil {
			t.Fatal(err)
		}
		k.exec("UPDATE tasks SET state = ? WHERE id = ?", c.state, made.ID)
		number++
		if err := k.s.Store.SetPR(made.ID, number, fmt.Sprintf("https://github.com/acme/api/pull/%d", number)); err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: made.ID, Pull: github.Pull{Number: number, State: "open", Body: c.body}}); err != nil {
			t.Fatal(err)
		}
		if v := k.work(made.ID); v.Does != c.does {
			t.Errorf("%s: it does %q, not %q", name, v.Does, c.does)
		}
	}
}

func TestAnyoneElsesPullRequestSaysTheIssueItNamesOnceItIsKnownToBeOne(t *testing.T) {
	k := setupBloom(t)
	k.issuesOutside()
	own := ask[issueCard](k, 200, "POST", "/api/issues", fields{"title": "The cart forgets", "project": "Bloom"}).Ref
	number := 100
	for name, c := range map[string]struct {
		pull github.Pull
		ref  string
	}{
		"in its branch":                 {github.Pull{Head: "eng-1-keep-the-cart"}, "ENG-1"},
		"in its title":                  {github.Pull{Title: "Keep the cart (ENG-1)"}, "ENG-1"},
		"one of kamar's own":            {github.Pull{Head: strings.ToLower(own) + "-cart"}, own},
		"in what it closes":             {github.Pull{Body: "It keeps it.\n\nFixes #4"}, "acme/api#4"},
		"after what is no issue":        {github.Pull{Title: "Read UTF-8", Body: "Closes acme/api#4"}, "acme/api#4"},
		"only what is no issue":         {github.Pull{Title: "Read UTF-8"}, ""},
		"in the example of a template":  {github.Pull{Body: "<!-- such as Closes #4 -->\nIt keeps it."}, ""},
		"in what a bot tells of others": {github.Pull{Author: "updates[bot]", Body: "Fixes #4"}, ""},
	} {
		number++
		c.pull.Number, c.pull.State = number, "open"
		if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", Pull: c.pull}); err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("acme/api/%d", number)
		k.work(id)
		k.s.Settle()
		if from := k.work(id).From; c.ref == "" && from != nil || c.ref != "" && (from == nil || from.Ref != c.ref || from.Title == "") {
			t.Errorf("%s: %+v", name, from)
		}
	}
}
