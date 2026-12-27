package api

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

func (v performanceView) agent(name string) performanceAgent {
	for _, a := range v.Agents {
		if a.Agent == name {
			return a
		}
	}
	return performanceAgent{}
}

func didOf(did map[string]int) string {
	var out []string
	for _, what := range slices.Sorted(maps.Keys(did)) {
		out = append(out, fmt.Sprintf("%s=%d", what, did[what]))
	}
	return strings.Join(out, " ")
}

// wholeReport is one every agent had a part in: planned, a round sent back and another approved, tried, learned and reviewed.
const wholeReport = `{"Plan":{"verdict":"ready","text":"Do it","agent":{"CostUSD":0.5}},"Rounds":[
	{"Agent":{"CostUSD":2},"Gates":[{"OK":true}],"Review":{"Agent":{"CostUSD":0.3},"findings":[{"severity":"major"}]}},
	{"Agent":{"CostUSD":1},"Trial":{"CostUSD":0.7},"Verified":"Verified: opened it","Gates":[{"OK":true}],"Review":{"Agent":{"CostUSD":0.2},"findings":[{"severity":"minor"}]}}],
	"Describe":{"CostUSD":0.05},"Learn":{"CostUSD":0.1},"Learned":[{"name":"a"},{"name":"b"}],"NoteReview":{"CostUSD":0.15}}`

// agentsWeek is a week with a work every agent had a part in, one approved at once, one that failed with no round, one
// cancelled that cost, one of another project and one of the week before.
func agentsWeek(t *testing.T) *kit {
	k := setupPerformance(t)
	at := historyNow.Add(-time.Hour)
	k.addRaw("00000001", store.Done, wholeReport, at.Add(-time.Hour), pr("acme/api", 1))
	k.closed("acme/api", 1, "00000001", "kamar", "main", at)
	if err := k.s.Store.SetLearned("00000001", []store.LearnedNote{{Name: "a", Outcome: store.NoteKept}, {Name: "b", Outcome: store.NoteDropped}, {Name: "c", Outcome: store.NoteAccepted}}); err != nil {
		t.Fatal(err)
	}
	k.endedWork("00000002", store.Done, at, goodRound(4), pr("acme/api", 2))
	k.closed("acme/api", 2, "00000002", "kamar", "main", at.Add(-time.Minute))
	k.endedWork("00000003", store.Failed, at, "", nil)
	k.endedWork("00000004", store.Cancelled, at, goodRound(8), map[string]any{"stopped": `{"by":"user"}`})
	k.endedWork("00000005", store.Done, at, goodRound(16), pr("acme/web", 5))
	k.closed("acme/web", 5, "00000005", "kamar", "main", at)
	k.endedWork("00000006", store.Failed, historyNow.AddDate(0, 0, -7), goodRound(32), nil)
	return k
}

func TestWhatEachAgentDidInTheWeek(t *testing.T) {
	k := agentsWeek(t)
	v := k.performance("")
	for name, want := range map[string]string{
		"plan":     "1 0.5 ready=1",
		"task":     "3 31 extra=1 rounds=4",
		"trial":    "1 0.7 tried=1",
		"reviewer": "3 0.5 approved=2 minors=1 reviewed=4 sent_back=1",
		"learn":    "1 0.15 asked=1 described=1 proposed=2",
		"notes":    "1 0.15 dropped=1 kept=2 reviewed=1",
	} {
		a := v.agent(name)
		usd := 0.0
		if a.Cost != nil {
			usd = *a.Cost
		}
		if got := fmt.Sprintf("%d %g %s", a.Works, usd, didOf(a.Did)); got != want {
			t.Errorf("%s did %s, not %s", name, got, want)
		}
		if a.Model == "" || a.Effort == "" {
			t.Errorf("%s runs with %q %q", name, a.Model, a.Effort)
		}
	}
	// The last things each did are works, the latest first, with what it did in each and no error kamar did not write.
	latest := v.agent("task").Latest
	if len(latest) != 4 || latest[0].Task != "00000001" || didOf(latest[0].Did) != "extra=1 rounds=2" || latest[0].Cost == nil {
		t.Errorf("the last works of the agent of the task are %+v", latest)
	}
	if l := v.agent("plan").Latest; len(l) != 1 || l[0].Key != "task:00000001" || didOf(l[0].Did) != "ready=1" {
		t.Errorf("the last works of the planner are %+v", l)
	}
}

// The works of the agents are those of the week, and their costs add up to its total, in every filter of the page.
func TestTheAgentsAddUpToTheWeek(t *testing.T) {
	k := agentsWeek(t)
	for _, query := range []string{"", "?project=api", "?project=web", "?week=" + lastWeek, "?week=2026-11-16"} {
		v := k.performance(query)
		sum, total := 0.0, 0.0
		for _, a := range v.Agents {
			if a.Cost != nil {
				sum = dollars(sum + *a.Cost)
			}
		}
		if v.Cost.USD != nil {
			total = *v.Cost.USD
		}
		if sum != total {
			t.Errorf("%q: the agents cost %g and the week %g", query, sum, total)
		}
		week := v.week(v.Week).Untouched.Of
		// The one that failed before its first round is of the week and of no agent.
		if query == "" || query == "?project=api" {
			week--
		}
		if a := v.agent("task"); a.Works != week {
			t.Errorf("%q: the agent of the task had %d works and the week %d", query, a.Works, week)
		}
	}
}

func TestAnAgentThatDidNothingIsThereAndTheSummariesOnlyInTheWeekOfToday(t *testing.T) {
	k := setupPerformance(t)
	names := func(v performanceView) string {
		var out []string
		for _, a := range v.Agents {
			out = append(out, a.Agent)
			if a.Works != 0 || a.Cost != nil || a.Latest == nil {
				t.Errorf("with nothing done, %+v", a)
			}
		}
		return strings.Join(out, " ")
	}
	if got := names(k.performance("")); got != "plan task trial reviewer learn notes briefs" {
		t.Errorf("this week has %s", got)
	}
	if got := names(k.performance("?week=" + lastWeek)); got != "plan task trial reviewer learn notes" {
		t.Errorf("the last week has %s", got)
	}
	open := func(repo string, number int, brief string) {
		// The second is kamar's, which the user signs, and the third the user's own.
		task, author := map[int]string{2: "00000009"}[number], map[int]string{1: "ana", 2: "me", 3: "me"}[number]
		p := store.Pull{Repo: repo, TaskID: task, Files: []github.File{{Path: "a.go", Additions: 3}}, Pull: github.Pull{Number: number, Title: "Pull", Author: author, State: "open", Base: "main",
			Created: historyNow, Updated: historyNow, HeadSHA: "abc", URL: fmt.Sprintf("https://github.com/%s/pull/%d", repo, number)}}
		if err := k.s.Store.SavePull(p); err != nil {
			t.Fatal(err)
		}
		if brief != "" {
			if err := k.s.Store.SetBrief(repo, number, brief, []byte(`{"SHA":"`+brief+`","Summary":"It does"}`)); err != nil {
				t.Fatal(err)
			}
		}
	}
	open("acme/api", 1, "abc")
	open("acme/api", 2, "")
	open("acme/web", 3, "abc")
	for query, want := range map[string]string{"": "fresh=2 open=3 overlap=2", "?project=api": "fresh=1 open=2 overlap=2", "?project=web": "fresh=1 open=1"} {
		a := k.performance(query).agent("briefs")
		if got := didOf(a.Did); got != want || a.Cost != nil || a.Works != 0 {
			t.Errorf("%q: the summaries are %s that cost %v, not %s", query, got, a.Cost, want)
		}
	}
	if l := k.performance("").agent("briefs").Latest; len(l) != 3 || l[0].Brief != "fresh" || l[2].Pull != "acme/api#2" || l[2].Brief == "fresh" || l[0].Kind != "" || l[0].Task != "" || l[0].Mine || !l[1].Mine || l[2].Task != "00000009" {
		t.Errorf("the last summaries are %+v", l)
	}
}

func TestWhatTheAgentsDidReadsNoWholeReport(t *testing.T) {
	k := agentsWeek(t)
	_, want := k.do("GET", "/api/performance", "")
	k.exec(`ALTER TABLE tasks RENAME COLUMN report TO gone`)
	if code, got := k.do("GET", "/api/performance", ""); code != http.StatusOK || got != want {
		t.Errorf("without the whole reports the page is %d\n%s\nand with them\n%s", code, got, want)
	}
}
