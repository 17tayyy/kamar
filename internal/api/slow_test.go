package api

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// slow says the rows of a page and what each says of its works, by the last digit of each: "rounds: 2 review=1 ci=1".
func (v performanceView) slow() string {
	var rows []string
	for _, r := range v.Slow {
		line := r.Row + ":"
		for _, w := range r.Works {
			line += " " + strings.TrimLeft(w.Task, "0")
			for _, c := range append(w.Causes, w.Ways...) {
				line += fmt.Sprintf(" %s=%d", c.Of, c.N)
			}
			if w.Said != "" {
				line += fmt.Sprintf(" %q", w.Said)
			}
			if r.Row == slowPulls {
				if w.Lacked == nil {
					line += " unknown"
				} else {
					line += " [" + w.Lacked.String() + "]"
				}
			}
			if w.WhyCode != "" || w.Why != "" {
				line += fmt.Sprintf(" <%s %s>", w.WhyCode, w.Why)
			}
		}
		rows = append(rows, line)
	}
	return strings.Join(rows, "\n")
}

func (k *kit) slowIs(what, query, want string) {
	k.t.Helper()
	if got := k.performance(query).slow(); got != want {
		k.t.Errorf("%s:\n%s\nnot\n%s", what, got, want)
	}
}

// inside is a work that kamar merged on its own an hour before now, for only its rounds to slow it down.
func (k *kit) inside(n int, rounds string) string {
	k.t.Helper()
	id := fmt.Sprintf("%08d", n)
	at := historyNow.Add(-time.Hour - time.Duration(n)*time.Minute)
	k.endedWork(id, store.Done, at, rounds, pr("acme/web", n))
	k.closed("acme/web", n, id, "kamar", "main", at)
	if err := k.s.Store.SetFlag(watch.MergedAlone+id, fmt.Sprintf("acme/web#%d", n)); err != nil {
		k.t.Fatal(err)
	}
	return id
}

func (k *kit) replied(id string, after store.State, by string, round int, at string) {
	k.t.Helper()
	k.exec(`INSERT INTO task_replies (task, after, by, at, round) VALUES (?, ?, ?, ?, ?)`, id, after, by, at, round)
}

const (
	blocked  = `{"Agent":{"CostUSD":1},"Gates":[{"OK":true}],"Review":{"findings":[{"severity":"major"}]}}`
	failing  = `{"Agent":{"CostUSD":1},"Gates":[{"OK":false}]}`
	unproven = `{"Agent":{"CostUSD":1},"Gates":[{"OK":true}],"Unproven":["1"]}`
	cut      = `{"Agent":{"CostUSD":1},"Cut":true}`
)

func toldRound(text string) string {
	return fmt.Sprintf(`{"Agent":{"CostUSD":1},"Gates":[{"OK":true}],"Review":{"findings":[]},"Told":%q}`, text)
}

func TestAnotherRoundSaysWhyAndLeavesOutWhatOnlyTheUserAsked(t *testing.T) {
	k := setupPerformance(t)
	k.inside(1, goodRound(1))
	k.inside(2, blocked+","+blocked+","+goodRound(1)+`,{"Minors":true,"Gates":[{"OK":true}]}`)
	k.inside(3, failing+","+unproven+","+goodRound(1))
	k.inside(4, goodRound(1)+","+toldRound("Kamar: the CI of your pull request failed"))
	k.inside(5, goodRound(1)+","+toldRound(reason.BaseConflicts.Text()+" main")+","+toldRound(reason.BaseBroke.Text()+" main"))
	k.inside(6, cut+","+toldRound(store.ComputerBack))
	k.inside(7, goodRound(1)+","+toldRound(reason.DecisionsAgainst.Text()+"decisions it made"))
	k.slowIs("the rounds of each", "", strings.Join([]string{
		"rounds: 2 review=2 minors=1", "3 checks=1 proofs=1", "4 ci=1", "5 base=2", "6 cut=1", "7 review=1"}, " "))
	if v := k.performance(""); v.Slow[0].Works[0].Rounds != 4 || v.Slow[0].Works[0].Cost == nil {
		t.Errorf("a work says %+v", v.Slow[0].Works[0])
	}

	// One round of the user's and one of the reviewer's are in a row each, and one of the user's alone only in theirs.
	k = setupPerformance(t)
	both := k.inside(1, blocked+","+goodRound(1)+","+toldRound("Make it blue\nand round"))
	k.replied(both, store.Done, store.ByUser, 3, "2026-12-22T09:00:00Z")
	only := k.inside(2, goodRound(1)+","+toldRound("Make it red"))
	k.replied(only, store.Done, store.ByUser, 2, "2026-12-22T09:00:00Z")
	k.slowIs("with rounds of the user's", "", `user: 1 after=1 "Make it blue" 2 after=1 "Make it red"`+"\n"+"rounds: 1 review=1")
}

func TestSteppingInSaysHowAndTheLastThingAsked(t *testing.T) {
	k := setupPerformance(t)
	id := k.inside(1, goodRound(1)+","+toldRound("The left one")+","+cut+","+toldRound("Go on, please")+","+toldRound("Make it blue"))
	k.replied(id, store.Waiting, store.ByUser, 2, "2026-12-22T01:00:00Z")
	k.replied(id, store.Done, store.ByKamar, 3, "2026-12-22T02:00:00Z")
	k.replied(id, store.NeedsHuman, store.ByUser, 4, "2026-12-22T03:00:00Z")
	k.replied(id, store.NeedsHuman, store.ByUser, 5, "2026-12-22T04:00:00Z")
	k.exec(`INSERT INTO task_messages (task, text, at, sender) VALUES (?, 'Hurry', '2026-12-22T03:30:00Z', ''), (?, 'Not yours', '2026-12-22T05:00:00Z', 'kamar')`, id, id)
	k.slowIs("each way", "", "rounds: 1 cut=1\n"+`user: 1 answered=1 after=1 resumed=1 said=1 "Make it blue"`)
	k.exec(`INSERT INTO task_messages (task, text, at, sender) VALUES (?, 'And round'||char(10)||'or not', '2026-12-22T06:00:00Z', '')`, id)
	if w := k.performance("").Slow[1].Works[0]; w.Said != "And round" {
		t.Errorf("the last thing asked is %q", w.Said)
	}

	// What kamar has it go on with is not stepping in, nor is merging its pull request.
	k = setupPerformance(t)
	at := historyNow.Add(-time.Hour)
	k.endedWork("00000001", store.Done, at, goodRound(1)+","+toldRound(store.ComputerBack), pr("acme/web", 1))
	k.closed("acme/web", 1, "00000001", "kamar", "main", at)
	k.replied("00000001", store.Running, store.ByKamar, 2, "2026-12-22T01:00:00Z")
	k.slowIs("without the user", "", "rounds: 1 cut=1\npulls: 1 unknown")

	// Before kamar kept who had a task go on, only its rounds say so.
	k = setupPerformance(t)
	k.inside(1, cut+","+toldRound("Go on")+","+toldRound("Make it blue"))
	k.slowIs("from before", "", `user: 1 after=1 resumed=1 "Make it blue"`)
}

func TestThePullRequestsThatDidNotGoInAloneSayWhatTheyLacked(t *testing.T) {
	k := setupPerformance(t)
	merged := func(n int, repo string, miss *store.MergeMiss) {
		id := fmt.Sprintf("%08d", n)
		at := historyNow.Add(-time.Duration(n) * time.Minute)
		k.endedWork(id, store.Done, at, goodRound(1), pr(repo, n))
		k.exec(`UPDATE tasks SET source = ? WHERE id = ?`, map[string]string{"acme/api": listSource, "acme/web": webSource}[repo], id)
		k.closed(repo, n, id, "kamar", "main", at)
		if miss != nil {
			miss.Repo, miss.Number, miss.Task, miss.At = repo, n, id, at
			if err := k.s.Store.KeepMergeMiss(*miss); err != nil {
				t.Fatal(err)
			}
		}
	}
	merged(1, "acme/web", nil)
	merged(2, "acme/web", &store.MergeMiss{Code: watch.MissSize, Detail: "900/400"})
	merged(3, "acme/web", &store.MergeMiss{})
	merged(4, "acme/api", &store.MergeMiss{Code: store.MissOff})
	k.inside(5, goodRound(1))
	k.slowIs("what each lacked, with that of before last", "", "pulls: 2 [size (900/400)] 3 [] 4 [off] 1 unknown")
	k.slowIs("of a project", "?project=api", "pulls: 4 [off]")
	if v := k.performance(""); len(v.Slow[0].Works) != v.week(thisWeek).Alone.Of-v.week(thisWeek).Alone.N {
		t.Errorf("the row has %d, and the figure says %+v", len(v.Slow[0].Works), v.week(thisWeek).Alone)
	}
	if err := k.s.Config.Update(func(c *config.Config) error { c.Repos[1].AutoMerge = config.AutoMergeSafe; return nil }); err != nil {
		t.Fatal(err)
	}
	k.slowIs("what was kept stays as the setting changes", "?project=api", "pulls: 4 [off]")
}

func TestWhatDidNotMakeItIsWhatTheHistorySaysDidNot(t *testing.T) {
	k := setupPerformance(t)
	at := historyNow.Add(-time.Hour)
	open := func(n int) {
		k.exec(`INSERT INTO pulls (repo, number, pull, files, task_id, updated_at) VALUES ('acme/api', ?, ?, '[]', ?, '2026-12-22T10:00:00Z')`,
			n, fmt.Sprintf(`{"number":%d,"state":"open"}`, n), fmt.Sprintf("%08d", n))
	}
	with := func(n int, why string) map[string]any {
		more := pr("acme/api", n)
		more["error"] = why
		return more
	}
	k.endedWork("00000001", store.Failed, at, goodRound(1), map[string]any{"error": "It broke: badly"})
	k.endedWork("00000002", store.NeedsHuman, at.Add(-time.Minute), goodRound(1), with(2, "the gates still fail after 3 rounds: lint"))
	open(2)
	k.endedWork("00000003", store.NeedsHuman, at.Add(-time.Hour), goodRound(1), with(3, "the gates still fail after 3 rounds: lint"))
	k.closed("acme/api", 3, "00000003", "kamar", "main", at)
	k.endedWork("00000004", store.Cancelled, at, goodRound(1), map[string]any{"stopped": `{"by":"user"}`})
	k.endedWork("00000005", store.Cancelled, at.Add(-2*time.Minute), goodRound(1), map[string]any{"stopped": `{"by":"kamar"}`, "error": "stopped on request"})
	k.slowIs("what did not make it", "", "failed: 1 2 <gates the gates still fail after 3 rounds: lint> 5 <stopped stopped on request>\npulls: 3 unknown")

	failed := 0
	for _, d := range k.history("?filter=failed&days=31").Days {
		failed += len(d.Rows)
	}
	if n := len(k.performance("").Slow[0].Works); n != failed {
		t.Errorf("the page has %d, and the history %d", n, failed)
	}
}

func TestNothingSlowsAWeekWhoseWorksWentAlone(t *testing.T) {
	k := setupPerformance(t)
	if v := k.performance(""); v.Slow == nil || len(v.Slow) != 0 {
		t.Errorf("a week with nothing has %+v", v.Slow)
	}
	k.inside(1, goodRound(1))
	k.slowIs("one that went in alone at first", "", "")
	k.slowIs("the week before", "?week="+lastWeek, "")
	k.inside(2, blocked+","+goodRound(1))
	k.slowIs("of its week", "", "rounds: 2 review=1")
	k.slowIs("not of another", "?week="+lastWeek, "")
}
