package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

type reviewReply struct {
	State  string
	Key    string
	Review *factory.InboxReview
}

// ready asks for the review of body until it is ready.
func (k *kit) ready(body string) reviewReply {
	k.t.Helper()
	var r reviewReply
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		code, got := k.do("POST", "/api/inbox/review", body)
		if code != 200 {
			k.t.Fatalf("review = %d %s", code, got)
		}
		r = reviewReply{}
		json.Unmarshal([]byte(got), &r)
		if r.State == "ready" {
			return r
		}
		time.Sleep(10 * time.Millisecond)
	}
	k.t.Fatalf("the review never got ready: %+v", r)
	return r
}

func TestTheInboxReviewIsKeptForWhatTheInboxHolds(t *testing.T) {
	k := setup(t)
	k.pair()
	st := k.s.Store
	st.SavePull(store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 7, Title: "fix(widget): sign", Author: "ada"}})
	st.SetBrief("acme/api", 7, "abc", json.RawMessage(`{"summary":"Signed data only.","decisions":[{"what":"keeps the old key a week","kind":"technical"}],"risks":[{"level":"high","what":"old widgets stop"}]}`))
	k.s.Config.Update(func(c *config.Config) error { c.Review = config.InboxReview{Batch: 4, Max: 2}; return nil })
	runs := make(chan factory.ReviewInput, 10)
	k.s.Review = func(_ context.Context, in factory.ReviewInput) (factory.InboxReview, error) {
		runs <- in
		r := factory.InboxReview{Aside: []factory.ReviewAside{{Text: "nada nuevo", Kind: "other"}}}
		r.Tidy(in)
		return r, nil
	}
	body := `{"items":[{"id":"pull:acme/api#7:3:1:open","kind":"pull","title":"fix(widget): sign"},{"id":"ask:t1:q","kind":"ask","title":"¿Renombro?"},{"id":"proposal:p","kind":"proposal","title":"x"}],"notices":[{"kind":"alone","text":"#5"}]}`
	first := k.ready(body)
	in := <-runs
	if len(in.Items) != 2 || in.Batch != 4 || in.Small != config.DefaultReviewSmall {
		t.Errorf("the review reads %d items in batches of %d of %d lines", len(in.Items), in.Batch, in.Small)
	}
	if p := in.Items[0]; len(p.Unasked) != 1 || p.Unasked[0] != "keeps the old key a week" || len(p.HighRisks) != 1 {
		t.Errorf("a pull request goes with what its brief says: %+v", p)
	}
	if first.Review == nil || len(first.Review.Decisions) != 2 || first.Review.Aside[0].Text != "nada nuevo" {
		t.Fatalf("the review: %+v", first)
	}
	again := k.ready(body)
	if again.Key != first.Key || len(runs) != 0 {
		t.Errorf("the same inbox was reviewed again: %s, %s, %d runs", first.Key, again.Key, len(runs))
	}
	if code, got := k.do("POST", "/api/inbox/review", strings.Replace(body, `"notices"`, `"again":true,"notices"`, 1)); code != 200 || !strings.Contains(got, `"preparing"`) {
		t.Fatalf("«Redo»: %d %s", code, got)
	}
	redo := k.ready(body)
	if redo.Key != first.Key || len(runs) != 1 {
		t.Errorf("«Redo» did not review it anew: %d runs", len(runs))
	}
	<-runs
	changed := k.ready(strings.Replace(body, `"ask:t1:q","kind":"ask","title":"¿Renombro?"`, `"ask:t1:¿Borro?","kind":"ask","title":"¿Borro?"`, 1))
	if changed.Key == first.Key || len(runs) != 1 {
		t.Errorf("an inbox that changed kept its review: %d runs", len(runs))
	}
}

func TestAReviewThatFailsSaysWhy(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Review = func(context.Context, factory.ReviewInput) (factory.InboxReview, error) {
		return factory.InboxReview{}, context.DeadlineExceeded
	}
	r := k.ready(`{"items":[{"id":"proposal:p","kind":"proposal","title":"x"}]}`)
	if r.Review == nil || !strings.Contains(r.Review.Error, "deadline") {
		t.Errorf("a review that failed: %+v", r.Review)
	}
	if r := k.ready(`{"items":[],"notices":[]}`); r.Review == nil || len(r.Review.Decisions) != 0 {
		t.Errorf("an empty inbox: %+v", r)
	}
}

func TestTheInboxReviewIsSetInTheSettings(t *testing.T) {
	k := setup(t)
	k.pair()
	if _, body := k.do("GET", "/api/settings", ""); !strings.Contains(body, `"inbox_review":{"batch":3,"small_lines":200,"max":40,"notices":20}`) {
		t.Errorf("the settings before: %s", body)
	}
	if code, body := k.do("POST", "/api/settings", `{"inbox_review":{"batch":1,"small_lines":200,"max":40,"notices":20}}`); code != 400 {
		t.Errorf("a batch of one: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"inbox_review":{"batch":5,"small_lines":200,"max":40,"notices":20}}`); code != 200 || !strings.Contains(body, `"batch":5`) {
		t.Errorf("saving: %d %s", code, body)
	}
	if got := k.s.Config.Get().Review; got != (config.InboxReview{Batch: 5}) {
		t.Errorf("kamar.yaml keeps %+v", got)
	}
}

func TestTheInboxReviewKeyIsWhatTheInboxHoldsNotHowOld(t *testing.T) {
	k := setup(t)
	k.pair()
	runs := 0
	k.s.Review = func(_ context.Context, in factory.ReviewInput) (factory.InboxReview, error) {
		runs++
		r := factory.InboxReview{}
		r.Tidy(in)
		return r, nil
	}
	first := k.ready(`{"items":[{"id":"proposal:p","kind":"proposal","title":"x","age":"5m"}],"notices":[{"key":"notice:run:t1","kind":"run","text":"t1 runs","age":"5m"}]}`)
	later := k.ready(`{"items":[{"id":"proposal:p","kind":"proposal","title":"x","age":"7h"}],"notices":[{"key":"notice:run:t1","kind":"run","text":"t1 runs","age":"7h"}]}`)
	if later.Key != first.Key || runs != 1 {
		t.Errorf("the same inbox, later, was reviewed anew: %s, %s, %d runs", first.Key, later.Key, runs)
	}
	other := k.ready(`{"items":[{"id":"proposal:p","kind":"proposal","title":"x"}],"notices":[{"key":"notice:run:t2","kind":"run","text":"t1 runs"}]}`)
	if other.Key == first.Key || runs != 2 {
		t.Errorf("another notice kept the review: %d runs", runs)
	}
}

func TestTheInboxReviewSumsUpAsManyNoticesAsKamarYamlSays(t *testing.T) {
	k := setup(t)
	k.pair()
	got := make(chan factory.ReviewInput, 1)
	k.s.Review = func(_ context.Context, in factory.ReviewInput) (factory.InboxReview, error) {
		got <- in
		return factory.InboxReview{}, nil
	}
	notices := `[{"key":"notice:a","kind":"done","text":"newest"},{"key":"notice:b","kind":"done","text":"older"},{"key":"notice:c","kind":"done","text":"oldest"}]`
	k.ready(`{"items":[],"notices":` + notices + `}`)
	if in := <-got; len(in.Notices) != 3 {
		t.Errorf("by default the review sums up 20 notices, and it got %d of 3", len(in.Notices))
	}
	k.s.Config.Update(func(c *config.Config) error { c.Review.Notices = 2; return nil })
	k.ready(`{"items":[],"notices":` + notices + `}`)
	if in := <-got; len(in.Notices) != 2 || in.Notices[0].Text != "newest" || in.Notices[1].Text != "older" {
		t.Errorf("with notices: 2 the review got %+v", in.Notices)
	}
}

func TestTheInboxReviewSaysHowManyItLeftOut(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Config.Update(func(c *config.Config) error { c.Review.Max = 1; return nil })
	k.s.Review = func(_ context.Context, in factory.ReviewInput) (factory.InboxReview, error) {
		return factory.InboxReview{}, nil
	}
	body := `{"items":[{"id":"proposal:a","kind":"proposal","title":"a"},{"id":"proposal:b","kind":"proposal","title":"b"},{"id":"proposal:c","kind":"proposal","title":"c"}]}`
	k.ready(body)
	if _, got := k.do("POST", "/api/inbox/review", body); !strings.Contains(got, `"left":2`) {
		t.Errorf("a review of 1 of 3 things: %s", got)
	}
}

func TestAskingForChangesOnSomeoneElsesPullRequestDraftsAReviewCommentThatWaits(t *testing.T) {
	k := setup(t)
	k.pair()
	st := k.s.Store
	st.SavePull(store.Pull{Repo: "acme/web", Pull: github.Pull{Number: 8, Title: "Greet in uppercase", Author: "bo", State: "open"}})
	st.SavePull(store.Pull{Repo: "acme/web", TaskID: "t1", Pull: github.Pull{Number: 9, Title: "A task's", Author: "kamar-bot", State: "open"}})
	drafted := func() []string {
		var pq struct {
			Questions []struct {
				ID     string
				Answer *store.PullAnswer
			}
		}
		_, got := k.do("GET", "/api/pulls/acme/web/8/decisions", "")
		json.Unmarshal([]byte(got), &pq)
		var out []string
		for _, q := range pq.Questions {
			if q.Answer != nil && q.Answer.Drafted() {
				out = append(out, q.Answer.Draft)
			}
		}
		return out
	}
	if code, got := k.do("POST", "/api/pulls/acme/web/8/changes", `{"body":"  Add a test, please  "}`); code != 200 || !strings.Contains(got, `"kept":true`) {
		t.Fatalf("asking for changes: %d %s", code, got)
	}
	if d := drafted(); len(d) != 1 || d[0] != "Add a test, please" {
		t.Errorf("the draft that waits: %q", d)
	}
	if _, got := k.do("GET", "/api/decisions", ""); !strings.Contains(got, "acme/web#8") {
		t.Errorf("the draft does not wait in the inbox: %s", got)
	}
	k.do("POST", "/api/pulls/acme/web/8/changes", `{"body":"Add two tests"}`)
	if d := drafted(); len(d) != 1 || d[0] != "Add two tests" {
		t.Errorf("a new draft takes the place of the one that waited: %q", d)
	}
	k.do("POST", "/api/pulls/acme/web/8/changes", `{"body":""}`)
	if d := drafted(); len(d) != 0 {
		t.Errorf("an empty one drops it: %q", d)
	}
	if code, _ := k.do("POST", "/api/pulls/acme/web/9/changes", `{"body":"x"}`); code != 400 {
		t.Errorf("a task's pull request is changed by its agent, not by a comment: %d", code)
	}
}
