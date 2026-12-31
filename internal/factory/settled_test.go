package factory

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const settling = `{"summary":"Approved. I ran the page past its end, which the agent did not, and it is empty.","findings":[],` +
	`"accepted":[{"what":"The page of 10,000 rows was not timed.","why":"No list has over 100."}],` +
	`"after_deploy":[{"what":"Pay with a real card and see the charge.","why":"Only production has real cards."}]}`

var (
	untimed = Settled{What: "The page of 10,000 rows was not timed.", Why: "No list has over 100."}
	realPay = Settled{What: "Pay with a real card and see the charge.", Why: "Only production has real cards."}
)

// reviewsOf are the prompts of the reviews of a fake's runs, in order.
func reviewsOf(t *testing.T, fk fake) []string {
	t.Helper()
	n, err := strconv.Atoi(strings.TrimSpace(fk.get(t, "count")))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := 1; i <= n; i++ {
		if p := fk.get(t, "prompt-"+strconv.Itoa(i)); strings.Contains(p, "You are reviewing a change") {
			out = append(out, p)
		}
	}
	return out
}

func TestTheFirstReviewHearsAllTheAgentDeclares(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "says-1", `- Paged the list.\n- Left open: what a page past the end shows.\n\nShortcuts: did not try 10,000 rows\nVerified: paged to page 2.`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Page the list"})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	reviews := reviewsOf(t, fk)
	if len(reviews) != 1 {
		t.Fatalf("%d reviews", len(reviews))
	}
	for _, want := range []string{"Left open: what a page past the end shows.", "did not try 10,000 rows", "paged to page 2.", "in after_deploy, only when it truly needs production"} {
		if strings.Count(reviews[0], want) != 1 {
			t.Errorf("the first review has %q %d times:\n%s", want, strings.Count(reviews[0], want), reviews[0])
		}
	}
}

func TestAReviewAfterOneWithNoFindingsHearsAllTheAgentDeclares(t *testing.T) {
	t.Parallel()
	c := approvedOnce(t)
	c.works(t, `echo fixed >> list.go; git add .; git commit --quiet -m fix`)
	if prompt := c.goOn(t, ciFailed); !strings.Contains(prompt, "decided on its own:\n<reply>\nSettled it.\n") {
		t.Errorf("the review does not hear what the agent said since:\n%s", prompt)
	}
}

// What the reviewer accepts and sets aside costs the task nothing: one round, one run of its agent and one review.
func TestWhatTheReviewerSettlesTakesNoRound(t *testing.T) {
	t.Parallel()
	runs := map[string]string{}
	for name, verdict := range map[string]string{"settling": settling, "with nothing to settle": `{"summary":"Fine.","findings":[]}`} {
		fk := newFake(t)
		fk.set(t, "verdict-1", verdict)
		r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Take payments"})
		if err != nil || !r.Done() || r.NeedsHuman || len(r.Rounds) != 1 {
			t.Fatalf("%s: report = %+v, %v", name, r, err)
		}
		runs[name] = strings.TrimSpace(fk.get(t, "count"))
		if name != "settling" {
			continue
		}
		v := r.Rounds[0].Review
		if !v.Approved() || !reflect.DeepEqual(v.Accepted, []Settled{untimed}) || !reflect.DeepEqual(r.Last().Review.AfterDeploy, []Settled{realPay}) {
			t.Errorf("the review accepts %+v and leaves %+v for after deploying", v.Accepted, r.Last().Review.AfterDeploy)
		}
	}
	if runs["settling"] != runs["with nothing to settle"] {
		t.Errorf("runs = %v", runs)
	}
}

func TestReadingOnlyWhatChangedKeepsWhatTheApprovedReviewSettled(t *testing.T) {
	t.Parallel()
	more := `{"summary":"The fix is right.","findings":[],"accepted":[{"what":"The fix has no log.","why":"It cannot fail."}],` +
		`"after_deploy":[{"what":"Look at the first nightly run.","why":"It only runs in production."},{"what":"pay with a real card  and see the charge.","why":"Again."}]}`
	added := []Settled{realPay, {What: "Look at the first nightly run.", Why: "It only runs in production."}}
	accepted := []Settled{untimed, {What: "The fix has no log.", Why: "It cannot fail."}}

	t.Run("once its CI failed", func(t *testing.T) {
		c := approvedOnce(t)
		v := c.r.Last().Review
		v.Accepted, v.AfterDeploy = []Settled{untimed}, []Settled{realPay}
		c.works(t, `echo fixed >> list.go; git add .; git commit --quiet -m fix`)
		c.fk.set(t, "verdict-2", more)
		prompt := c.goOn(t, ciFailed)
		if !strings.Contains(prompt, "stay so, so do not give them again:\n- "+realPay.What) {
			t.Errorf("the reviewer is not told what stays aside:\n%s", prompt)
		}
		last := c.r.Last().Review
		if last.Since == "" || !reflect.DeepEqual(last.Accepted, accepted) || !reflect.DeepEqual(last.AfterDeploy, added) {
			t.Errorf("since %q it accepts %+v and leaves %+v", last.Since, last.Accepted, last.AfterDeploy)
		}
	})
	t.Run("after its minor findings", func(t *testing.T) {
		fk := newFake(t)
		fk.set(t, "verdict-1", strings.Replace(settling, `"findings":[]`, `"findings":[{"file":"work.txt","severity":"minor","problem":"A typo."}]`, 1))
		fk.set(t, "verdict-2", more)
		r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Take payments"})
		if err != nil || !r.Done() || len(r.Rounds) != 2 || !r.Rounds[1].Minors {
			t.Fatalf("report = %+v, %v", r, err)
		}
		if v := r.Last().Review; !reflect.DeepEqual(v.Accepted, accepted) || !reflect.DeepEqual(r.Last().Review.AfterDeploy, added) {
			t.Errorf("it accepts %+v and leaves %+v", v.Accepted, r.Last().Review.AfterDeploy)
		}
	})
}

// A review that sends the change back is followed by one of the whole change, which says again what still holds.
func TestAWholeReviewSettlesTheChangeAnew(t *testing.T) {
	t.Parallel()
	fk := newFake(t)
	fk.set(t, "verdict-1", strings.Replace(settling, `"findings":[]`, `"findings":[{"file":"work.txt","severity":"major","problem":"It pays twice."}]`, 1))
	fk.set(t, "verdict-2", `{"summary":"Fine.","findings":[]}`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Take payments"})
	if err != nil || !r.Done() || len(r.Rounds) != 2 {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if left := r.Last().Review.AfterDeploy; len(left) != 0 {
		t.Errorf("it leaves %+v", left)
	}
	reviews := reviewsOf(t, fk)
	if last := reviews[len(reviews)-1]; !strings.Contains(last, "give again in after_deploy each that still has to wait for it:\n- "+realPay.What) {
		t.Errorf("the reviewer is not told what the one before set aside:\n%s", last)
	}
}

// A review that ended without a verdict settled nothing: the one after it hears what the one before it set aside.
func TestAReviewWithoutAVerdictHidesNothingOfTheOneBefore(t *testing.T) {
	t.Parallel()
	c := approvedOnce(t)
	v := c.r.Last().Review
	v.Accepted, v.AfterDeploy = []Settled{untimed}, []Settled{realPay}
	c.works(t, `echo more >> list.go; git add .; git commit --quiet -m more`)
	c.fk.set(t, "verdict-2", "none")
	c.goOn(t, "Sum the mean too.")
	if last := c.r.Last().Review; last == nil || last.Invalid == "" {
		t.Fatalf("the second review = %+v", last)
	}
	c.calls = c.count(t)
	prompt := c.goOn(t, "Go on.")
	for _, want := range []string{"give again in accepted each that still holds:\n- " + untimed.What, "give again in after_deploy each that still has to wait for it:\n- " + realPay.What} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the third review is not told %q:\n%s", want, prompt)
		}
	}
}

func TestTheReviewOfAReportSettlesNothing(t *testing.T) {
	t.Parallel()
	args := func(report bool) string {
		fk := newFake(t)
		if _, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Look at the list", ReportOnly: report}); err != nil {
			t.Fatal(err)
		}
		return fk.get(t, "args-2")
	}
	if got := args(true); !strings.Contains(got, `"findings"`) || strings.Contains(got, "after_deploy") {
		t.Errorf("the reviewer of a report is run with:\n%s", got)
	}
	if got := args(false); !strings.Contains(got, "after_deploy") {
		t.Errorf("the reviewer of a change is run with:\n%s", got)
	}
}

// What automerge waits for a person on: what the reviewer accepts once the change it approved went out and changed.
func TestWhatIsAcceptedOnceApprovedIsToldApart(t *testing.T) {
	t.Parallel()
	const nothingNew = `{"summary":"The fix is right.","findings":[],"accepted":[],"after_deploy":[{"what":"Look at the first nightly run.","why":"It only runs in production."}]}`
	const another = `{"summary":"The fix is right.","findings":[],"accepted":[{"what":"The fix has no log.","why":"It cannot fail."}],"after_deploy":[]}`
	c := approvedOnce(t)
	c.r.Last().Review.Accepted = []Settled{untimed}
	since := func(verdict, file string) []Settled {
		c.works(t, `echo more >> `+file+`; git add .; git commit --quiet -m `+file)
		c.fk.set(t, "verdict-"+strconv.Itoa(len(c.r.Rounds)+1), verdict)
		c.goOn(t, ciFailed)
		if v := c.r.Last().Review; v == nil || !v.Approved() || len(v.Accepted) == 0 {
			t.Fatalf("the review = %+v", v)
		}
		c.calls = c.count(t)
		return c.r.Last().Review.AcceptedSince
	}
	if got := since(nothingNew, "one.txt"); len(got) != 0 {
		t.Errorf("with nothing new but for after deploying, it accepted since %+v", got)
	}
	want := []Settled{{What: "The fix has no log.", Why: "It cannot fail."}}
	if got := since(another, "two.txt"); !reflect.DeepEqual(got, want) {
		t.Errorf("it accepted since %+v", got)
	}
	// kamar has it go on again: nobody has seen it yet.
	if got := since(nothingNew, "three.txt"); !reflect.DeepEqual(got, want) {
		t.Errorf("once more, it accepted since %+v", got)
	}

	// The round at its minor findings is of the run that made the change, before it went out.
	fk := newFake(t)
	fk.set(t, "verdict-1", strings.Replace(settling, `"findings":[]`, `"findings":[{"file":"work.txt","severity":"minor","problem":"A typo."}]`, 1))
	fk.set(t, "verdict-2", another)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Take payments"})
	if err != nil || len(r.Rounds) != 2 || len(r.Last().Review.Accepted) != 2 || len(r.Last().Review.AcceptedSince) != 0 {
		t.Errorf("after its minor findings, review = %+v, %v", r.Last().Review, err)
	}
}
