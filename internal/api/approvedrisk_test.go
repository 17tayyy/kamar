package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// ofTheirRisks has four open pull requests that touch one file: #1 of a task whose reviewer approved it, #2 of one that
// stopped without its approval, #3 of somebody else and #4 of dependabot; each with the brief kamar writes of one so,
// which found a high risk where it looked.
func ofTheirRisks(t *testing.T) *kit {
	t.Helper()
	k := setupLists(t)
	k.s.Tools.Data = k.s.Data
	for n, who := range map[int]string{1: "", 2: "", 3: "ana", 4: "dependabot[bot]"} {
		b, id := factory.Brief{SHA: "abc", Summary: "It keeps the cart.", Risks: []factory.BriefRisk{{Level: "high", What: "It may lose carts."}}, Check: []string{"the old carts"}}, ""
		if who == "" {
			review, state := &factory.Review{Summary: "Fine.", Head: "abc"}, store.Done
			b.Review = factory.BriefUnapproved
			if n == 2 {
				review.Findings, state = []factory.Finding{{File: "a.go", Severity: "major", Problem: "It loses the cart"}}, store.NeedsHuman
			} else {
				b.Settle()
			}
			id = fmt.Sprintf("task%d", n)
			k.endedAs(id, state, reportJSON(t, factory.Report{ID: id, Rounds: []factory.Round{{Number: 1, Review: review}}, Log: []repo.Made{{SHA: "abc"}}}),
				map[string]any{"pr_number": n, "pr_url": fmt.Sprintf("https://github.com/acme/api/pull/%d", n)})
		}
		k.onGitHub(n, who, id, func(p *store.Pull) { p.Files = []github.File{{Path: "cart.go", Additions: 3}} })
		raw, _ := json.Marshal(b)
		if err := k.s.Store.SetBrief("acme/api", n, "abc", raw); err != nil {
			t.Fatal(err)
		}
	}
	return k
}

func TestOnlyWhatKamarsReviewerApprovedLosesItsRisksInTheApp(t *testing.T) {
	k := ofTheirRisks(t)
	want := map[int]string{1: "", 2: "high", 3: "high", 4: "high"}

	listed := map[int]string{}
	for _, r := range k.prs("").Open {
		listed[r.Number] = r.Risk
	}
	if fmt.Sprint(listed) != fmt.Sprint(want) {
		t.Errorf("the list of pull requests has the risks %v", listed)
	}
	found := 0
	for _, c := range k.board("").Waiting {
		if p := c.Pull; p != nil {
			found++
			if p.Risk != want[p.Number] {
				t.Errorf("the board has #%d with the risk %q", p.Number, p.Risk)
			}
		}
	}
	if found == 0 {
		t.Error("the board has none of them")
	}

	for n, risk := range want {
		var v struct {
			Pull struct {
				Overlaps []int `json:"overlaps_with"`
				NoRisks  bool  `json:"no_risks"`
				Brief    struct {
					Summary string
					Risks   []factory.BriefRisk
					Check   []string
				}
			}
		}
		of := fmt.Sprintf("acme/api/%d", n)
		if n < 3 {
			of = fmt.Sprintf("task%d", n)
		}
		code, body := k.do("GET", "/api/work/"+of, "")
		if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
			t.Fatalf("the work of #%d = %d %s", n, code, body)
		}
		p := v.Pull
		if p.NoRisks != (risk == "") || len(p.Brief.Risks) != len(risk)/4 || len(p.Brief.Check) != len(risk)/4 || p.Brief.Summary == "" {
			t.Errorf("the work of #%d has %+v", n, p)
		}
		if len(p.Overlaps) != 3 || slices.Contains(p.Overlaps, n) {
			t.Errorf("the work of #%d says it touches the files of %v", n, p.Overlaps)
		}
	}
}

func TestWhatKamarsReviewerApprovedHasNoRisksForASession(t *testing.T) {
	k := ofTheirRisks(t)
	// what_happened has each twice: as opened then, and among those that wait now.
	for call, want := range map[string]int{"list_pulls {}": 3, `what_happened {"since":"7d"}`: 6} {
		if got := strings.Count(strings.ReplaceAll(k.list(call), `\"`, `"`), `"high_risks"`); got != want {
			t.Errorf("%s gives risks %d times, want the %d of the other three", call, got, want)
		}
	}
	for n, looks := range map[int]bool{1: false, 2: true, 3: true, 4: true} {
		got := strings.ReplaceAll(k.list(fmt.Sprintf(`get_pull {"repo":"acme/api","number":%d}`, n)), `\"`, `"`)
		if strings.Contains(got, `"risks"`) != looks || strings.Contains(got, `"check"`) != looks || strings.Contains(got, `"no_risks"`) == looks || !strings.Contains(got, `"overlaps_with"`) {
			t.Errorf("get_pull of #%d = %s", n, got)
		}
	}
}

// A task removed from the history takes nothing off what its reviewer had settled, but does not settle another commit.
func TestWhatKamarsReviewerApprovedHasNoRisksOnceItsTaskIsRemoved(t *testing.T) {
	k := ofTheirRisks(t)
	tells := func(n int) bool {
		t.Helper()
		var v struct {
			Pull struct {
				NoRisks bool `json:"no_risks"`
			}
		}
		code, body := k.do("GET", fmt.Sprintf("/api/work/acme/api/%d", n), "")
		if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
			t.Fatalf("the work of #%d = %d %s", n, code, body)
		}
		return !v.Pull.NoRisks
	}
	for _, id := range []string{"task1", "task2"} {
		if err := k.s.Store.Delete(id); err != nil {
			t.Fatal(err)
		}
	}
	if tells(1) || !tells(2) {
		t.Errorf("with their tasks removed, the approved one tells its risk: %v; the one that was not: %v", tells(1), tells(2))
	}
	// The next sync finds no task for them.
	p, err := k.s.Store.GetPull("acme/api", 1)
	if err != nil {
		t.Fatal(err)
	}
	p.TaskID = ""
	if err := k.s.Store.SavePull(p); err != nil {
		t.Fatal(err)
	}
	if tells(1) {
		t.Error("once synced, the approved one tells its risk")
	}
	p.Pull.HeadSHA = "def"
	if err := k.s.Store.SavePull(p); err != nil {
		t.Fatal(err)
	}
	if !tells(1) {
		t.Error("with another commit since, it still passes for approved")
	}
}

func TestTheNextReleaseTellsNoRiskOfWhatKamarsReviewerApproved(t *testing.T) {
	k, ps := releaseKit(t, nil)
	merge(t, k, 2, inMadrid(18, 9, 0), "", []factory.BriefRisk{{Level: "medium", What: "Slower search"}})
	merge(t, k, 3, inMadrid(19, 9, 0), "", nil)
	b := factory.Brief{Summary: "Change C.", SHA: "h", Risks: []factory.BriefRisk{{Level: "high", What: "Prices may go wrong"}}, Check: []string{"the prices"}}
	b.Settle()
	raw, _ := json.Marshal(b)
	if err := k.s.Store.SetBrief("acme/api", 3, "h", raw); err != nil {
		t.Fatal(err)
	}
	next := k.list(`get_next_release {"repo":"acme/api"}`)
	if !strings.Contains(next, "Slower search") || strings.Contains(next, "Prices may go wrong") || strings.Contains(next, "the prices") {
		t.Errorf("get_next_release = %s", next)
	}
	if k.s.releaseNews(context.Background(), inMadrid(19, 10, 0)) != 0 || len(ps.take()) != 0 {
		t.Error("the user is told of the high risk of one kamar's reviewer approved")
	}
}
