package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

func (k *kit) prs(query string) prsView {
	k.t.Helper()
	code, body := k.do("GET", "/api/prs"+query, "")
	var v prsView
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("prs%s = %d %s", query, code, body)
	}
	return v
}

// onGitHub keeps a pull request of acme/api, opened by who, with what change says of it.
func (k *kit) onGitHub(number int, who, task string, change func(*store.Pull)) {
	k.t.Helper()
	at := time.Now().Add(-time.Duration(100-number) * time.Minute)
	p := store.Pull{Repo: "acme/api", TaskID: task, Files: []github.File{{Path: fmt.Sprintf("f%d.go", number), Additions: 3, Deletions: 1}},
		Pull: github.Pull{Number: number, Title: fmt.Sprintf("Number %d", number), Author: who, State: "open", HeadSHA: "abc", Created: at, Updated: at,
			URL: fmt.Sprintf("https://github.com/acme/api/pull/%d", number)}}
	if change != nil {
		change(&p)
	}
	if err := k.s.Store.SavePull(p); err != nil {
		k.t.Fatal(err)
	}
}

func (k *kit) flag(name, value string) {
	k.t.Helper()
	if err := k.s.Store.SetFlag(name, value); err != nil {
		k.t.Fatal(err)
	}
}

// waiting are the open ones that wait for the user, and others the rest of those open.
func (v prsView) waiting() []prRow {
	return slices.DeleteFunc(slices.Clone(v.Open), func(r prRow) bool { return !r.Counts || r.Auto != "" })
}

func (v prsView) others() []prRow {
	return slices.DeleteFunc(slices.Clone(v.Open), func(r prRow) bool { return r.Counts && r.Auto == "" })
}

// over are those that merged, or closed, of all the days.
func (v prsView) over(state string) (out []prRow) {
	for _, d := range v.Days {
		for _, r := range d.Rows {
			if r.State == state {
				out = append(out, r)
			}
		}
	}
	return out
}

func numbers(rows []prRow) (out []int) {
	for _, r := range rows {
		out = append(out, r.Number)
	}
	return out
}

func asDraft(p *store.Pull) { p.Pull.Draft = true }

func merged(at time.Time) func(*store.Pull) {
	return func(p *store.Pull) { p.Pull.State, p.Pull.Merged, p.Pull.Updated = "closed", &at, at }
}

func isolatedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	return home
}

func TestTheOpenPullRequestsSayWhoTheyWaitFor(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	now := time.Now()
	report := reportJSON(t, factory.Report{Why: "the gates fail", Rounds: []factory.Round{{Number: 1}, {Number: 2}}})
	for id, state := range map[string]store.State{"00000001": store.Done, "00000002": store.Running, "00000003": store.NeedsHuman, "00000004": store.Cancelled,
		"00000005": store.Done, "00000006": store.Queued, "00000007": store.Running, "00000008": store.Running} {
		k.addRaw(id, state, report, now, nil)
	}
	if err := k.s.Store.LiveChanges("00000007", json.RawMessage(`{"files":[{"path":"a.go","additions":3,"deletions":1}]}`)); err != nil {
		t.Fatal(err)
	}
	k.onGitHub(1, "me", "00000001", asDraft)
	k.onGitHub(2, "me", "00000002", asDraft)
	k.onGitHub(3, "me", "00000003", nil)
	k.onGitHub(4, "me", "00000004", asDraft)
	k.onGitHub(5, "me", "00000005", nil)
	k.flag(watch.AutoMerge("acme/api", 5), "squash")
	k.onGitHub(6, "me", "00000006", nil)
	k.onGitHub(10, "me", "", nil)
	k.onGitHub(11, "ana", "", nil)
	k.onGitHub(12, "ana", "", asDraft)
	k.onGitHub(13, "dependabot[bot]", "", nil)
	k.onGitHub(14, "kamar-app[bot]", "", nil)
	k.flag(watch.RevertOf("acme/api", 14), "9")
	k.onGitHub(15, "ana", "", merged(now))
	k.onGitHub(16, "ana", "", func(p *store.Pull) { p.Pull.State = "closed" })
	// A mark on one whose checks fail does not have it merged: it waits for the user.
	k.onGitHub(17, "ana", "", nil)
	k.flag(watch.AutoMerge("acme/api", 17), "squash")
	k.flag(watch.ChecksRead("acme/api", 17), `{"sha":"abc","total":1,"failed":1}`)
	// Nor does one that got another commit since.
	k.onGitHub(18, "ana", "", nil)
	k.flag(watch.AutoMerge("acme/api", 18), "squash")
	k.flag(watch.AskedAt("acme/api", 18), "of before")
	// One that stayed out says why, until it gets another commit.
	k.onGitHub(19, "ana", "", nil)
	k.flag(watch.Stayed("acme/api", 19), "abc conflicts")
	k.onGitHub(20, "ana", "", nil)
	k.flag(watch.Stayed("acme/api", 20), "older review")
	// Of a repository kamar no longer has.
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/gone", Pull: github.Pull{Number: 30, State: "open"}}); err != nil {
		t.Fatal(err)
	}

	v := k.prs("")
	for what, c := range map[string]struct{ got, want []int }{
		"open, those of robots last": {numbers(v.Open), []int{20, 19, 18, 17, 14, 12, 11, 10, 6, 5, 4, 3, 2, 1, 13}},
		"those that wait":            {numbers(v.waiting()), []int{20, 19, 18, 17, 14, 11, 10, 4, 3, 1}},
		"merged":                     {numbers(v.over("merged")), []int{15}},
		"closed":                     {numbers(v.over("closed")), []int{16}},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s = %v, want %v", what, c.got, c.want)
		}
	}
	if v.Counts != (prCounts{Open: 15, Merged: 1, Closed: 1}) {
		t.Errorf("they count %+v", v.Counts)
	}
	of := map[int]prRow{}
	for _, r := range v.Open {
		of[r.Number] = r
	}
	if r := of[2]; r.TaskState != "running" || r.Round != 2 {
		t.Errorf("one kamar is at = %+v", r)
	}
	if of[6].TaskState != "queued" || of[5].Auto != autoUser {
		t.Errorf("one that goes on = %+v, and one that goes in on its own = %+v", of[6], of[5])
	}
	// A task with none yet has only its card on the board.
	if slices.ContainsFunc(v.Open, func(r prRow) bool { return r.Task == "00000007" }) {
		t.Error("a task with no pull request is among them")
	}
	if n, c := of[3], of[4]; n.Stopped != stoppedFailed || n.Why != "the gates fail" || c.Stopped != stoppedCancelled {
		t.Errorf("those that did not make it = %+v and %+v", n, c)
	}
	if moved, red := of[18], of[17]; moved.Stayed != watch.StayedMoved || moved.Auto != "" || red.Stayed != "" || red.Auto != "" || !red.Red {
		t.Errorf("one with another commit and one in red = %+v and %+v", moved, red)
	}
	if out, again := of[19], of[20]; out.Stayed != watch.StayedConflicts || again.Stayed != "" {
		t.Errorf("one that stayed out and one with another commit since = %+v and %+v", out, again)
	}
	var work struct{ Stayed string }
	if _, body := k.do("GET", "/api/work/acme/api/19", ""); json.Unmarshal([]byte(body), &work) != nil || work.Stayed != watch.StayedConflicts {
		t.Errorf("its work = %s", body)
	}
	counted := 0
	for _, c := range k.board("").Waiting {
		if c.Pull != nil && c.Pull.Counts && c.Pull.Auto == "" {
			counted++
		}
	}
	if counted != 10 {
		t.Errorf("the board has %d of those that wait", counted)
	}
}

// One that only waits for kamar to run its gates on its base goes in on its own; one whose checks on GitHub do not pass
// either waits for the user, with what they lack.
func TestOneWhoseBaseMovedGoesInOnItsOwnOnlyIfItsChecksDo(t *testing.T) {
	for name, c := range map[string]struct {
		read, lacks, stayed string
		unmarked            bool
	}{
		"with checks that pass": {read: `{"sha":"abc","total":1,"passed":1}`},
		"while they run":        {read: `{"sha":"abc","total":2,"passed":1,"pending":1}`},
		"with none on GitHub":   {read: `{"sha":"abc"}`, lacks: "none"},
		"with one that fails":   {read: `{"sha":"abc","total":1,"failed":1}`, lacks: "failed"},
		"of another commit":     {read: `{"sha":"older","total":1,"passed":1}`, lacks: "unread"},
		"not read yet":          {lacks: "unread"},
		// Kamar's mark is still on, and GitHub asks for a review.
		"kept out by GitHub": {read: `{"sha":"abc","total":1,"passed":1}`, stayed: watch.StayedReview},
		// The user asked, it stayed out and their mark came off: kamar puts its own the next time.
		"kept out as the user asked": {read: `{"sha":"abc","total":1,"passed":1}`, stayed: watch.StayedReview, unmarked: true},
	} {
		t.Run(name, func(t *testing.T) {
			isolatedHome(t)
			k := setupLists(t)
			k.addRaw("00000001", store.Done, reportJSON(t, factory.Report{Log: []repo.Made{{SHA: "abc"}}, Rounds: []factory.Round{{Number: 1,
				Gates: []gates.Outcome{{Gate: gates.Gate{Name: "test"}, OK: true}}, Review: &factory.Review{Summary: "Fine."},
				Proofs: []factory.Proof{{Point: "it works", Files: []string{"test.txt"}}}}}}), time.Now(),
				map[string]any{"pr_number": 1, "pr_url": "https://github.com/acme/api/pull/1"})
			k.onGitHub(1, "me", "00000001", nil)
			brief, _ := json.Marshal(factory.Brief{SHA: "abc", Summary: "It works."})
			if err := k.s.Store.SetBrief("acme/api", 1, "abc", brief); err != nil {
				t.Fatal(err)
			}
			k.flag(watch.ChecksRead("acme/api", 1), c.read)
			k.flag(watch.BasePending("acme/api", 1), "base")
			if c.stayed != "" {
				if !c.unmarked {
					k.flag(watch.AutoMerge("acme/api", 1), "squash")
					k.flag(watch.ByKamar("acme/api", 1), "abc")
				}
				k.flag(watch.Stayed("acme/api", 1), "abc "+c.stayed)
			}
			v, counted := k.prs(""), k.frame().Waiting
			if len(v.Open) != 1 {
				t.Fatalf("the open ones are %+v", v.Open)
			}
			if c.lacks+c.stayed == "" {
				if len(v.waiting()) != 0 || v.Open[0].Auto != autoKamar || counted != 0 {
					t.Errorf("it waits for the user, counted %d: %+v", counted, v.Open)
				}
				return
			}
			if len(v.waiting()) != 1 || counted != 1 {
				t.Fatalf("it is left to go in, counted %d: %+v", counted, v.Open)
			}
			if c.stayed != "" {
				// It says why it waits, and that it goes in on its own once it can, until the user takes it off.
				says := `"stayed":"` + c.stayed + `","marked":true`
				if r := v.Open[0]; r.Auto != "" || r.Stayed != c.stayed || !r.Marked {
					t.Errorf("its line = %+v", r)
				}
				if _, body := k.do("GET", "/api/work/00000001", ""); !strings.Contains(body, says) {
					t.Errorf("its work = %s", body)
				}
				if code, body := k.do("POST", "/api/pulls/acme/api/1/act", `{"action":"hold"}`); code != http.StatusOK {
					t.Fatalf("taking it off = %d %s", code, body)
				}
				if v := k.prs(""); len(v.waiting()) != 1 || v.Open[0].Marked || v.Open[0].Stayed != "" {
					t.Errorf("once taken off = %+v", v.Open)
				}
				if _, body := k.do("GET", "/api/work/00000001", ""); strings.Contains(body, `"marked"`) || strings.Contains(body, `"stayed"`) {
					t.Errorf("its work, once taken off = %s", body)
				}
				return
			}
			if m := v.Open[0].Misses; m == nil || *m != (watch.Missing{Code: watch.MissChecks, Detail: c.lacks}) {
				t.Errorf("it lacks %+v", m)
			}
		})
	}
}

// One that changed once approved, and in which its reviewer accepted something new, says so in the list and waits for the
// user, whichever kamar the computer that reviewed it has: a pass of the server tells it from the rounds.
func TestOneWhoseReviewerAcceptedSomethingNewOnceApprovedWaitsForTheUser(t *testing.T) {
	old, fresh := factory.Settled{What: "It was not timed."}, factory.Settled{What: "The fix has no log."}
	for name, accepted := range map[string][]factory.Settled{"something new": {old, fresh}, "nothing new": {old}} {
		t.Run(name, func(t *testing.T) {
			isolatedHome(t)
			k := setupLists(t)
			round := func(n int, told string, accepted ...factory.Settled) factory.Round {
				return factory.Round{Number: n, Told: told, Gates: []gates.Outcome{{Gate: gates.Gate{Name: "test"}, OK: true}},
					Review: &factory.Review{Summary: "Fine.", Accepted: accepted}, Proofs: []factory.Proof{{Point: "it works", Files: []string{"test.txt"}}}}
			}
			k.addRaw("00000001", store.Done, reportJSON(t, factory.Report{Log: []repo.Made{{SHA: "abc"}},
				Rounds: []factory.Round{round(1, "", old), round(2, "Kamar: the CI of your pull request #1 failed on commit abc", accepted...)}}), time.Now(),
				map[string]any{"pr_number": 1, "pr_url": "https://github.com/acme/api/pull/1"})
			k.onGitHub(1, "me", "00000001", nil)
			brief, _ := json.Marshal(factory.Brief{SHA: "abc", Summary: "It works.", Review: factory.BriefApproved})
			if err := k.s.Store.SetBrief("acme/api", 1, "abc", brief); err != nil {
				t.Fatal(err)
			}
			k.flag(watch.ChecksRead("acme/api", 1), `{"sha":"abc","total":1,"passed":1}`)
			if err := (&watch.Watcher{Store: k.s.Store}).SettleBriefs(); err != nil {
				t.Fatal(err)
			}
			v, got := k.prs(""), strings.ReplaceAll(k.list(`get_pull {"repo":"acme/api","number":1}`), `\"`, `"`)
			if len(v.Open) != 1 {
				t.Fatalf("the open ones are %+v", v.Open)
			}
			r, waits := v.Open[0], len(accepted) > 1
			if said := r.Misses != nil && *r.Misses == (watch.Missing{Code: watch.MissReview, Detail: "accepted"}); said != waits || (r.Auto == "") != waits {
				t.Errorf("its line = %+v, and it lacks %+v", r, r.Misses)
			}
			if strings.Contains(got, `{"code":"review","detail":"accepted"}`) != waits || strings.Contains(got, `"ready":true`) == waits {
				t.Errorf("get_pull = %s", got)
			}
		})
	}
}

// A mark on one that no task opened stays on too, whatever GitHub says: only another commit than the one the user saw ends it.
func TestOneKeptOutWithItsMarkOnStillGoesIn(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	for n := range 3 {
		k.onGitHub(n+1, "ana", "", nil)
		k.flag(watch.Stayed("acme/api", n+1), "abc "+watch.StayedReview)
	}
	k.flag(watch.AutoMerge("acme/api", 1), "squash")
	k.flag(watch.AutoMerge("acme/api", 2), "squash")
	k.flag(watch.AskedAt("acme/api", 2), "older")
	v := k.prs("")
	if len(v.waiting()) != 3 || k.frame().Waiting != 3 {
		t.Fatalf("they do not wait for the user: %+v", v)
	}
	for _, r := range v.Open {
		want := map[int]prRow{1: {Stayed: watch.StayedReview, Marked: true}, 2: {Stayed: watch.StayedMoved}, 3: {Stayed: watch.StayedReview}}[r.Number]
		if r.Auto != "" || r.Stayed != want.Stayed || r.Marked != want.Marked {
			t.Errorf("#%d stayed out for %q, marked %t, auto %q", r.Number, r.Stayed, r.Marked, r.Auto)
		}
	}
}

func TestTheLineOfAPullRequest(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	report := reportJSON(t, factory.Report{Rounds: []factory.Round{{Number: 1, Gates: []gates.Outcome{{Gate: gates.Gate{Name: "test"}, OK: true},
		{Gate: gates.Gate{Name: "lint"}, Skipped: "no change of its paths"}, {Gate: gates.Gate{Name: "build"}}}}}})
	k.addRaw("00000001", store.Done, report, time.Now(), nil)
	if _, err := k.s.Store.DB().Exec(`UPDATE tasks SET worked = 90`); err != nil {
		t.Fatal(err)
	}
	files := func(p *store.Pull) { p.Files = []github.File{{Path: "a.go", Additions: 3}} }
	k.onGitHub(1, "me", "00000001", files)
	k.onGitHub(2, "ana", "", files)
	brief, _ := json.Marshal(factory.Brief{SHA: "abc", Summary: "It keeps v1.2 of the cart. And more.", Risks: []factory.BriefRisk{{Level: "low"}, {Level: "high"}}})
	if err := k.s.Store.SetBrief("acme/api", 1, "abc", brief); err != nil {
		t.Fatal(err)
	}
	k.flag(watch.ChecksRead("acme/api", 1), `{"sha":"abc","total":2,"failed":1,"pending":1}`)
	k.flag(watch.ChecksRead("acme/api", 2), `{"sha":"of before","total":1,"failed":1}`)
	line := func(number int) prRow {
		t.Helper()
		v := k.prs("")
		return v.Open[slices.IndexFunc(v.Open, func(r prRow) bool { return r.Number == number })]
	}
	r := line(1)
	if r.Summary != "It keeps v1.2 of the cart. And more." || r.Risk != "high" || r.Additions != 3 || r.Project != "api" || r.Rounds != 1 || r.Worked != 90 {
		t.Errorf("its line = %+v", r)
	}
	if r.Checks == nil || *r.Checks != (prChecks{Passed: 2, Of: 3}) || !r.Red || !r.Pending {
		t.Errorf("its checks = %+v, red %t, pending %t", r.Checks, r.Red, r.Pending)
	}
	if r.Misses == nil || r.Misses.Code != watch.MissReview {
		t.Errorf("it misses %+v first", r.Misses)
	}
	if o := line(2); o.Red || o.Misses != nil || o.Checks != nil {
		t.Errorf("one kamar knows nothing of its commit = %+v", o)
	}
	k.s.Config.Update(func(c *config.Config) error { c.Repos[0].AutoMerge = config.AutoMergeOff; return nil })
	if r := line(1); r.Misses != nil {
		t.Errorf("where nothing is merged alone it misses %+v", r.Misses)
	}
}

func TestTheOnesThatEndedComeByWholeDays(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	noon := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	k.s.Now = func() time.Time { return noon }
	k.addRaw("00000001", store.Done, "", noon, nil)
	k.onGitHub(1, "me", "00000001", merged(noon.Add(-time.Hour)))
	k.flag(watch.MergedAlone+"00000001", "acme/api#1")
	k.onGitHub(2, "ana", "", merged(noon.AddDate(0, 0, -1)))
	// It closed the day before, whatever was said on it since.
	k.onGitHub(3, "ana", "", func(p *store.Pull) {
		p.Pull.State, p.Pull.Closed, p.Pull.Updated = "closed", new(noon.AddDate(0, 0, -1)), noon
	})
	for i := range 80 {
		k.onGitHub(100+i, "ana", "", merged(noon.AddDate(0, 0, -3).Add(-time.Duration(i)*time.Minute)))
	}
	k.onGitHub(200, "ana", "", merged(noon.AddDate(0, 0, -9)))
	if err := k.s.Store.SaveRelease(store.Release{Repo: "acme/api", Name: "v1", At: noon.AddDate(0, 0, -1), Pulls: []int{2}}); err != nil {
		t.Fatal(err)
	}
	days := func(v prsView) (out []string) {
		for _, d := range v.Days {
			out = append(out, fmt.Sprintf("%s %d", d.Day, len(d.Rows)))
		}
		return out
	}
	v := k.prs("")
	if got := days(v); !slices.Equal(got, []string{"2026-12-20 1", "2026-12-19 2", "2026-12-17 80"}) || !v.More || v.Today != "2026-12-20" {
		t.Fatalf("the days = %q, more %t, today %s", got, v.More, v.Today)
	}
	if a, b := v.Days[0].Rows[0], v.over("merged")[1]; !a.Alone || a.Ships != shipsPending || b.Alone || b.Ships != shipsProduction {
		t.Errorf("their lines = %+v and %+v", a, b)
	}
	if v.Counts != (prCounts{Merged: 83, Closed: 1}) {
		t.Errorf("they count %+v", v.Counts)
	}
	if v := k.prs("?rows=84"); len(v.Days) != 4 || v.More {
		t.Errorf("with all asked for = %q, more %t", days(v), v.More)
	}
	if v := k.prs("?rows=2"); !slices.Equal(days(v), []string{"2026-12-20 1", "2026-12-19 2"}) || !v.More {
		t.Errorf("with two asked for = %q, more %t", days(v), v.More)
	}
	// Of one state the numbers are still those of all.
	if v := k.prs("?state=closed"); !slices.Equal(days(v), []string{"2026-12-19 1"}) || v.More || v.Counts.Merged != 83 {
		t.Errorf("those closed = %q, more %t, %+v", days(v), v.More, v.Counts)
	}
}

// What an agent wrote of a day names its pull requests in the list of them too, by their task when they are of one.
func TestAPullRequestGoesByWhatWasWrittenOfItsDay(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	noon := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	k.s.Now = func() time.Time { return noon }
	k.addRaw("00000001", store.Done, "", noon, nil)
	yesterday := noon.AddDate(0, 0, -1)
	k.onGitHub(1, "me", "00000001", merged(yesterday))
	k.onGitHub(2, "ana", "", merged(yesterday))
	k.onGitHub(3, "ana", "", func(p *store.Pull) { merged(yesterday)(p); p.Pull.Body = "The cart keeps what it had." })
	text, _ := json.Marshal(factory.DayText{Summary: "A day.", Works: []factory.DaySaid{{Key: "task:00000001", Title: "The cart lives", Says: "It is kept."},
		{Key: "pull:acme/api#2", Title: "The login lives"}}})
	if err := k.s.Store.SetDayText("2026-12-19", text, noon); err != nil {
		t.Fatal(err)
	}
	of := map[int]prRow{}
	for _, r := range k.prs("").over("merged") {
		of[r.Number] = r
	}
	if of[1].Short != "The cart lives" || of[1].Summary != "It is kept." || of[2].Short != "The login lives" || of[3].Short != "" || of[3].Summary != "The cart keeps what it had." {
		t.Errorf("they go by %+v", of)
	}
}

// The history says how many there are in its list, whichever project is asked for.
func TestTheHistorySaysHowManyPullRequestsThereAre(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	k.onGitHub(1, "ana", "", nil)
	k.onGitHub(2, "ana", "", merged(time.Now()))
	k.onGitHub(3, "ana", "", func(p *store.Pull) { p.Pull.State = "closed" })
	for n, state := range map[int]string{4: "open", 5: "closed"} {
		if err := k.s.Store.SavePull(store.Pull{Repo: "acme/gone", Pull: github.Pull{Number: n, State: state, Updated: time.Now()}}); err != nil {
			t.Fatal(err)
		}
	}
	for query, want := range map[string]int{"": 4, "?project=api": 3} {
		v := k.prs(query)
		var h historyView
		if code, body := k.do("GET", "/api/history"+query, ""); code != http.StatusOK || json.Unmarshal([]byte(body), &h) != nil {
			t.Fatalf("the history%s = %d %s", query, code, body)
		}
		if n := v.Counts.Open + v.Counts.Merged + v.Counts.Closed; n != want || h.Pulls != want || len(v.Open)+len(v.over("merged"))+len(v.over("closed")) != want {
			t.Errorf("%q: the history says %d and the list %+v, want %d", query, h.Pulls, v.Counts, want)
		}
	}
}

// One that goes in on its own waits for nobody: the bar does not count it, and it can be taken off there.
func TestOneThatGoesInOnItsOwnWaitsForNobodyOnTheBoard(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	k.onGitHub(1, "ana", "", nil)
	k.onGitHub(2, "ana", "", nil)
	cards := func() (out []string) {
		for _, w := range k.board("").Waiting {
			if w.Pull != nil {
				out = append(out, fmt.Sprintf("%d%s %t", w.Pull.Number, w.Pull.Auto, w.Pull.Counts))
			}
		}
		slices.Sort(out)
		return out
	}
	waiting := k.frame().Waiting
	k.flag(watch.AutoMerge("acme/api", 1), "squash")
	if got := cards(); !slices.Equal(got, []string{"1user true", "2 true"}) {
		t.Errorf("the board has %q", got)
	}
	if f := k.frame(); f.Waiting != waiting-1 {
		t.Errorf("the bar counts %d, and had %d", f.Waiting, waiting)
	}
	k.flag(watch.AutoMerge("acme/api", 1), "")
	if f := k.frame(); f.Waiting != waiting {
		t.Errorf("taken off, the bar counts %d, want %d", f.Waiting, waiting)
	}
}

// One that waits for its turn to catch up with its base is kamar's: the board has it under the others, and says behind
// which one. The one button puts it next, and leaves it to go in on its own.
func TestOneThatWaitsForItsTurnIsNotTheUsersAndGoesNextOnceAskedFor(t *testing.T) {
	home := isolatedHome(t)
	k := setupLists(t)
	h := oneOnGitHub{state: "open", mergeable: "dirty"}
	act := k.onGitHubOnly(home, &h)
	k.addRaw("000000e1", store.Done, `{}`, time.Now().Add(-time.Hour), map[string]any{"pr_number": 4, "pr_url": "https://github.com/acme/api/pull/4"})
	k.onGitHub(4, "me", "000000e1", nil)
	before := k.frame()
	if v := k.prs(""); !slices.Equal(numbers(v.waiting()), []int{4}) {
		t.Fatalf("with no turn to wait for, the user's are %v", numbers(v.waiting()))
	}
	k.flag(watch.BaseWait("acme/api", 4), `{"base":"","behind":3,"turn":2,"computer":"laptop"}`)
	seen := func(auto string) {
		t.Helper()
		v := k.prs("")
		if len(v.waiting()) != 0 || len(v.Open) != 1 || v.Open[0].WaitsTurn == nil || v.Open[0].WaitsTurn.Behind != 3 || v.Open[0].WaitsTurn.Computer != "laptop" || v.Open[0].Auto != auto {
			t.Errorf("the open ones are %+v", v.Open)
		}
		if f := k.frame(); f.Waiting != before.Waiting-1 {
			t.Errorf("the bar counts %d, and had %d", f.Waiting, before.Waiting)
		}
		cards := k.board("").Waiting
		if i := slices.IndexFunc(cards, func(w boardWait) bool { return w.Task == "000000e1" }); i < 0 || cards[i].Pull == nil || cards[i].Pull.WaitsTurn == nil || cards[i].Pull.Auto != auto {
			t.Errorf("the board has %+v", cards)
		}
	}
	seen("")
	flags := func() (first bool, method, at string) {
		raw, _, _ := k.s.Store.Flag(watch.BaseFirst("acme/api", 4))
		method, _, _ = k.s.Store.Flag(watch.AutoMerge("acme/api", 4))
		at, _, _ = k.s.Store.Flag(watch.AskedAt("acme/api", 4))
		return raw != "", method, at
	}
	if code, body := act(`{"action":"land","sha":"old"}`); code != http.StatusConflict {
		t.Errorf("asked for at another commit = %d %s", code, body)
	}
	if first, method, _ := flags(); first || method != "" {
		t.Errorf("refused, it goes next %t, to be merged as %q", first, method)
	}
	if code, body := act(`{"action":"land","sha":"abc"}`); code != http.StatusOK || !strings.Contains(body, `"done":"next"`) || len(h.did) != 0 {
		t.Fatalf("asked for = %d %s, and GitHub was asked to %v", code, body, h.did)
	}
	inTurn := func() string {
		raw, _, _ := k.s.Store.Flag(watch.AskedInTurn("acme/api", 4))
		return raw
	}
	if first, method, at := flags(); !first || method != "squash" || at != "abc" || inTurn() != "abc" {
		t.Errorf("it goes next %t, to be merged as %q at %q, in its turn at %q", first, method, at, inTurn())
	}
	seen(autoUser)
	// That it cannot go in yet, as it conflicts, does not take it off.
	k.flag(watch.Stayed("acme/api", 4), "abc "+watch.StayedConflicts)
	seen(autoUser)
	if code, body := act(`{"action":"hold"}`); code != http.StatusOK {
		t.Fatalf("held back = %d %s", code, body)
	}
	if first, method, at := flags(); first || method != "" || at != "" || inTurn() != "" {
		t.Errorf("held back, it goes next %t, to be merged as %q at %q, in its turn at %q", first, method, at, inTurn())
	}
	seen("")
	// With a check in red, once the user says yes, it goes next and waits for them then.
	h.checks = `{"name":"ci","status":"completed","conclusion":"failure"}`
	if code, body := act(`{"action":"land","sha":"abc"}`); code != http.StatusConflict || !strings.Contains(body, `"sure"`) {
		t.Errorf("asked for in red = %d %s", code, body)
	}
	if code, body := act(`{"action":"land","sha":"abc","sure":true}`); code != http.StatusOK || !strings.Contains(body, `"done":"first"`) || len(h.did) != 0 {
		t.Errorf("asked for in red, sure = %d %s, and GitHub was asked to %v", code, body, h.did)
	}
	if first, method, at := flags(); !first || method != "" || at != "" {
		t.Errorf("in red it goes next %t, to be merged as %q at %q", first, method, at)
	}
	seen("")
}

func TestOneBroughtUpToDateInItsTurnStillGoesInAsAskedUntilKamarLooksAtIt(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	k.addRaw("000000e1", store.Done, `{}`, time.Now().Add(-time.Hour), map[string]any{"pr_number": 4, "pr_url": "https://github.com/acme/api/pull/4"})
	k.onGitHub(4, "me", "000000e1", nil)
	k.flag(watch.AutoMerge("acme/api", 4), "squash")
	k.flag(watch.AskedAt("acme/api", 4), "old")
	row := func() prRow {
		t.Helper()
		v := k.prs("")
		if len(v.Open) == 1 {
			return v.Open[0]
		}
		t.Fatalf("the page has %+v", v)
		return prRow{}
	}
	if r := row(); r.Auto != "" || r.Stayed != watch.StayedMoved {
		t.Errorf("with another commit it goes in as %q and stayed for %q", r.Auto, r.Stayed)
	}
	k.flag(watch.AskedInTurn("acme/api", 4), "old began")
	if r := row(); r.Auto != autoUser || r.Stayed != "" {
		t.Errorf("once its round pushed it goes in as %q and stayed for %q", r.Auto, r.Stayed)
	}
}

func TestOneIsUndoneOnlyWhileWhatUndoesItStands(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	merged := func(p *store.Pull) { p.Pull.State, p.Pull.Merged = "closed", new(time.Now()) }
	k.onGitHub(1, "me", "", merged)
	k.flag(watch.RevertedBy("acme/api", 1), "2")
	by := func(what string, want int) {
		t.Helper()
		in := k.prs("").over("merged")
		i := slices.IndexFunc(in, func(r prRow) bool { return r.Number == 1 })
		if i < 0 || in[i].RevertedBy != want {
			t.Errorf("%s: undone by %+v, want %d", what, in, want)
		}
	}
	by("not known", 0)
	k.onGitHub(2, "me", "", nil)
	by("open", 2)
	k.s.settle("acme/api#2", "merged")
	by("just merged", 2)
	k.s.settle("acme/api#2", "closed")
	by("just closed", 0)
	k.onGitHub(2, "me", "", func(p *store.Pull) { p.Pull.State = "closed" })
	by("closed", 0)
	k.onGitHub(2, "me", "", merged)
	by("merged", 2)
}

func TestTheFilterLooksInAllKamarKeeps(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	k.onGitHub(1, "ana", "", func(p *store.Pull) { p.Pull.Title = "Fix the cart" })
	k.onGitHub(2, "leo", "", func(p *store.Pull) { p.Pull.Title = "The cart lives a month"; merged(time.Now().AddDate(0, -2, 0))(p) })
	k.onGitHub(3, "leo", "", func(p *store.Pull) { p.Pull.Title, p.Pull.State = "Another cart", "closed" })
	k.onGitHub(4, "leo", "", nil)
	for query, want := range map[string]struct{ open, merged, closed []int }{
		"?q=CART":              {open: []int{1}, merged: []int{2}, closed: []int{3}},
		"?q=cart&author=leo":   {merged: []int{2}, closed: []int{3}},
		"?q=cart&state=merged": {merged: []int{2}},
		"?state=open":          {open: []int{4, 1}},
		"?repo=acme/other":     {},
	} {
		v := k.prs(query)
		if !slices.Equal(numbers(v.Open), want.open) || !slices.Equal(numbers(v.over("merged")), want.merged) || !slices.Equal(numbers(v.over("closed")), want.closed) {
			t.Errorf("%s = %v, %v and %v", query, numbers(v.Open), numbers(v.over("merged")), numbers(v.over("closed")))
		}
		if !slices.Equal(v.Authors, []string{"ana", "leo"}) || !slices.Equal(v.Repos, []string{"acme/api"}) {
			t.Errorf("%s can be narrowed to %v and %v", query, v.Authors, v.Repos)
		}
	}
	// With nothing it is an empty list: the app goes through each of them.
	if _, body := k.do("GET", "/api/prs?q=nothing", ""); strings.Contains(body, "null") {
		t.Errorf("a filter that finds nothing = %s", body)
	}
	if code, _ := k.do("GET", "/api/prs?project=none", ""); code != http.StatusBadRequest {
		t.Errorf("a project there is not = %d", code)
	}
}

// oneOnGitHub is a double of GitHub with the one pull request acme/api#4.
type oneOnGitHub struct {
	draft     bool
	state     string
	mergeable string
	review    string
	checks    string
	refuses   string
	// starts are the checks that being ready starts, and stuck says GitHub does not make it a draft again.
	starts string
	stuck  bool
	did    []string
}

// onGitHubOnly has kamar talk to that double, and gives how it does what the user asks of acme/api#4.
func (k *kit) onGitHubOnly(home string, h *oneOnGitHub) (act func(string) (int, string)) {
	k.t.Helper()
	gh := httptest.NewServer(h)
	k.t.Cleanup(gh.Close)
	token := filepath.Join(home, "github-token")
	if err := os.WriteFile(token, []byte("ghp_test\n"), 0o600); err != nil {
		k.t.Fatal(err)
	}
	k.s.Keys = map[string]Key{"github": {File: func() (string, error) { return token, nil }}}
	k.s.GitHubAPI = gh.URL
	return func(body string) (int, string) { return k.do("POST", "/api/pulls/acme/api/4/act", body) }
}

func (h *oneOnGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	const pull = "/repos/acme/api/pulls/4"
	switch {
	case r.Method == http.MethodGet && r.URL.Path == pull:
		fmt.Fprintf(w, `{"node_id":"N","state":%q,"draft":%t,"mergeable_state":%q,"head":{"sha":"abc"}}`, h.state, h.draft, h.mergeable)
	case r.URL.Path == "/repos/acme/api/commits/abc/check-runs":
		fmt.Fprintf(w, `{"total_count":1,"check_runs":[%s]}`, h.checks)
	case r.URL.Path == "/repos/acme/api/commits/abc/status":
		fmt.Fprint(w, `{"statuses":[]}`)
	case r.URL.Path == "/graphql" && strings.Contains(string(body), "reviewDecision"):
		fmt.Fprintf(w, `{"data":{"node":{"reviewDecision":%q}}}`, h.review)
	case r.URL.Path == "/graphql" && h.stuck && strings.Contains(string(body), "convertPullRequestToDraft"):
		w.WriteHeader(http.StatusForbidden)
	case r.URL.Path == "/graphql":
		if h.draft = strings.Contains(string(body), "convertPullRequestToDraft"); !h.draft && h.starts != "" {
			h.checks = h.starts
		}
		h.did = append(h.did, map[bool]string{true: "draft", false: "ready"}[h.draft])
		fmt.Fprint(w, `{"data":{}}`)
	case r.Method == http.MethodPut && r.URL.Path == pull+"/merge":
		h.did = append(h.did, "merge")
		if h.refuses != "" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			fmt.Fprintf(w, `{"message":%q}`, h.refuses)
			return
		}
		fmt.Fprint(w, `{"merged":true}`)
	case r.Method == http.MethodPatch && r.URL.Path == pull:
		if h.refuses != "" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			fmt.Fprintf(w, `{"message":%q}`, h.refuses)
			return
		}
		h.did = append(h.did, string(body))
		fmt.Fprint(w, `{}`)
	default:
		http.NotFound(w, r)
	}
}

// What the user does stands wherever kamar tells of the pull request, though it has not read it since from GitHub.
func TestWhatTheUserDidStandsBeforeGitHubIsReadAgain(t *testing.T) {
	home := isolatedHome(t)
	k := setupLists(t)
	h := oneOnGitHub{state: "open", mergeable: "clean", checks: `{"name":"ci","status":"completed","conclusion":"success"}`}
	act := k.onGitHubOnly(home, &h)
	k.onGitHub(4, "ana", "", asDraft)
	k.flag(watch.AutoMerge("acme/api", 4), "squash")
	stands := func(what, state string, open, merged, closed, counted int) {
		t.Helper()
		v := k.prs("")
		if v.Counts != (prCounts{Open: open, Merged: merged, Closed: closed}) || len(v.Open) != open || len(v.over("merged")) != merged || len(v.over("closed")) != closed {
			t.Errorf("%s: %+v, open %v, merged %v, closed %v", what, v.Counts, numbers(v.Open), numbers(v.over("merged")), numbers(v.over("closed")))
		}
		var work struct {
			Auto string
			Pull struct{ State string }
		}
		_, body := k.do("GET", "/api/work/acme/api/4", "")
		if err := json.Unmarshal([]byte(body), &work); err != nil || work.Pull.State != state || work.Auto != "" {
			t.Errorf("%s: its work says %q and auto %q, not %q: %v", what, work.Pull.State, work.Auto, state, err)
		}
		if len(v.waiting()) != counted {
			t.Errorf("%s: %v wait for the user, want %d", what, numbers(v.waiting()), counted)
		}
	}
	do := func(action string) {
		t.Helper()
		if code, body := act(`{"action":"` + action + `"}`); code != http.StatusOK {
			t.Fatalf("%s = %d %s", action, code, body)
		}
	}
	h.refuses = "Not now"
	if code, body := act(`{"action":"close"}`); code != http.StatusBadGateway || !strings.Contains(body, "Not now") {
		t.Errorf("a close GitHub refuses = %d %s", code, body)
	}
	if v := k.prs(""); len(v.Open) != 1 || v.Open[0].Auto != autoUser {
		t.Errorf("after it the list has %+v", v)
	}
	h.refuses = ""
	do("close")
	stands("closed", "closed", 0, 0, 1, 0)
	do("reopen")
	stands("opened again, still a draft", "draft", 1, 0, 0, 0)

	// The same when kamar has it closed, and it is ready.
	k.onGitHub(4, "ana", "", func(p *store.Pull) { p.Pull.State = "closed" })
	stands("opened again, and kept as closed", "open", 1, 0, 0, 1)
	do("land")
	k.onGitHub(4, "ana", "", nil)
	stands("merged", "merged", 0, 1, 0, 0)

	// What kamar reads of later stands over it.
	k.onGitHub(4, "ana", "", func(p *store.Pull) { p.Pull.Updated = time.Now().Add(time.Second) })
	stands("open on GitHub after that", "open", 1, 0, 0, 1)
}

// One kamar merges on its own does not go back to the user until it is read from GitHub.
func TestWhatKamarMergedDoesNotWaitForTheUserAgain(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	k.addRaw("00000001", store.Done, "", time.Now(), map[string]any{"pr_number": 1, "pr_url": "https://github.com/acme/api/pull/1"})
	k.onGitHub(1, "me", "00000001", nil)
	k.onGitHub(2, "ana", "", nil)
	k.flag(watch.MergedAlone+"00000001", "acme/api#1")
	if err := k.s.Store.SaveRelease(store.Release{Repo: "acme/api", Name: "v1", At: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 2} {
		k.s.PullMerged("acme/api", n)
	}
	v := k.prs("")
	if len(v.Open) != 0 || len(v.over("merged")) != 2 {
		t.Fatalf("the list has %v open and %v merged", numbers(v.Open), numbers(v.over("merged")))
	}
	for _, r := range v.over("merged") {
		if r.Alone != (r.Number == 1) {
			t.Errorf("#%d went in on its own: %t", r.Number, r.Alone)
		}
		// No release was made since.
		if r.Ships != shipsPending {
			t.Errorf("#%d ships as %q", r.Number, r.Ships)
		}
	}
	if f, b := k.frame(), k.board(""); f.Waiting != 0 || slices.ContainsFunc(b.Waiting, func(c boardWait) bool { return c.Pull != nil }) {
		t.Errorf("the bar counts %d, and the board has %+v", f.Waiting, b.Waiting)
	} else if len(b.Ended) != 2 || slices.ContainsFunc(b.Ended, func(c boardEnded) bool { return c.Kind != endedMerged }) {
		t.Errorf("the board has them ended as %+v", b.Ended)
	}
}

func TestTheOneButtonToMerge(t *testing.T) {
	const passed, runs, failed = `{"name":"ci","status":"completed","conclusion":"success"}`, `{"name":"ci","status":"in_progress"}`,
		`{"name":"ci","status":"completed","conclusion":"failure"}`
	for name, c := range map[string]struct {
		hub  oneOnGitHub
		body string
		risk string
		code int
		did  []string
		says string
		auto string
	}{
		"ready":                         {hub: oneOnGitHub{checks: passed}, code: 200, did: []string{"merge"}, says: `"done":"merged"`},
		"a draft, in one go":            {hub: oneOnGitHub{checks: passed, draft: true}, code: 200, did: []string{"ready", "merge"}, says: `"done":"merged"`},
		"while its checks run":          {hub: oneOnGitHub{checks: runs, draft: true}, code: 200, says: `"done":"waits"`, auto: "squash"},
		"with a check in red":           {hub: oneOnGitHub{checks: failed}, code: 409, says: `"red":["ci"]`},
		"in red, and the user is sure":  {hub: oneOnGitHub{checks: failed}, body: `,"sure":true`, code: 200, did: []string{"merge"}, says: `"done":"merged"`},
		"with a high risk":              {hub: oneOnGitHub{checks: passed}, risk: "high", code: 409, says: `"high":true`},
		"with one the review settled":   {hub: oneOnGitHub{checks: passed}, risk: "settled", code: 200, did: []string{"merge"}, says: `"done":"merged"`},
		"with conflicts":                {hub: oneOnGitHub{checks: passed, draft: true, mergeable: "dirty"}, code: 409, says: `"code":"conflicts"`},
		"when it needs a review":        {hub: oneOnGitHub{checks: runs, draft: true, review: "REVIEW_REQUIRED"}, code: 409, says: `"code":"review"`},
		"closed":                        {hub: oneOnGitHub{checks: passed, state: "closed"}, code: 409, says: `"code":"closed"`},
		"when another commit came":      {hub: oneOnGitHub{checks: passed}, body: `,"sha":"old"`, code: 409, says: `"code":"moved"`},
		"a draft GitHub does not merge": {hub: oneOnGitHub{checks: passed, draft: true, refuses: "Not allowed here"}, code: 502, did: []string{"ready", "merge", "draft"}, says: "Not allowed here"},
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedHome(t)
			k := setupLists(t)
			h := c.hub
			if h.state == "" {
				h.state = "open"
			}
			if h.mergeable == "" {
				h.mergeable = "clean"
			}
			act := k.onGitHubOnly(home, &h)
			k.onGitHub(4, "ana", "", nil)
			if c.risk != "" {
				b := factory.Brief{Summary: "x", Risks: []factory.BriefRisk{{Level: "high"}}}
				if c.risk == "settled" {
					b.Settle()
				}
				brief, _ := json.Marshal(b)
				if err := k.s.Store.SetBrief("acme/api", 4, "abc", brief); err != nil {
					t.Fatal(err)
				}
			}
			code, body := act(`{"action":"land"` + c.body + `}`)
			if code != c.code || !strings.Contains(body, c.says) || !slices.Equal(h.did, c.did) {
				t.Errorf("= %d %s, and GitHub was asked to %v", code, body, h.did)
			}
			if auto, _, _ := k.s.Store.Flag(watch.AutoMerge("acme/api", 4)); auto != c.auto {
				t.Errorf("it is left to be merged as %q, want %q", auto, c.auto)
			}
			if at, _, _ := k.s.Store.Flag(watch.AskedAt("acme/api", 4)); (at == "abc") != (c.auto != "") {
				t.Errorf("it keeps %q as the commit the user saw", at)
			}
			// What was merged is so at once, before kamar reads it again; the rest stays where it was.
			v := k.prs("")
			if in := v.Counts.Merged == 1 && len(v.Open) == 0; in != strings.Contains(c.says, "merged") {
				t.Errorf("then the list has %v open, and counts %+v", numbers(v.Open), v.Counts)
			}
			if c.auto == "" {
				return
			}
			if len(v.Open) != 1 || v.Open[0].Auto != autoUser || !v.Open[0].Pending {
				t.Errorf("left to be merged, the list has %+v", v.Open)
			}
			if code, body := act(`{"action":"hold"}`); code != http.StatusOK || len(k.prs("").waiting()) != 1 {
				t.Errorf("held back = %d %s", code, body)
			}
		})
	}
}

// GitHub refuses a merge for the checks being ready starts some seconds before it lists them.
func TestADraftWaitsForChecksGitHubHasYetToList(t *testing.T) {
	const failed = `{"name":"ci","status":"completed","conclusion":"failure"}`
	for name, c := range map[string]struct {
		refuses, starts, readied string
		waits                    bool
	}{
		"one it expects":           {refuses: `Required status check "ci" is expected.`, waits: true, readied: watch.ReadiedAwaits},
		"several":                  {refuses: "2 of 2 required status checks are pending.", waits: true, readied: watch.ReadiedAwaits},
		"one that failed":          {refuses: `Required status check "ci" is failing.`},
		"one expected, one failed": {refuses: "2 of 2 required status checks have not succeeded: 1 expected and 1 failing."},
		"another that is red":      {refuses: `Required status check "lint" is expected.`, starts: failed},
		"something else":           {refuses: "Squash merges are not allowed on this repository."},
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedHome(t)
			k := setupLists(t)
			h := oneOnGitHub{state: "open", mergeable: "clean", draft: true, refuses: c.refuses, starts: c.starts}
			act := k.onGitHubOnly(home, &h)
			k.onGitHub(4, "ana", "", asDraft)
			code, body := act(`{"action":"land"}`)
			readied, _, _ := k.s.Store.Flag(watch.Readied("acme/api", 4))
			if waits := code == http.StatusOK && strings.Contains(body, `"done":"waits"`); waits != c.waits || h.draft == c.waits || readied != c.readied {
				t.Errorf("it = %d %s, a draft %t, marked ready %q", code, body, h.draft, readied)
			}
		})
	}
}

// One kamar marked ready to merge it, and that waits for the checks this started, is a draft again once the user does not
// want it merged so.
func TestOneMarkedReadyToMergeIsADraftAgainOnceItIsTakenOff(t *testing.T) {
	const passed, runs = `{"name":"ci","status":"completed","conclusion":"success"}`, `{"name":"ci","status":"in_progress"}`
	for action, did := range map[string][]string{
		"hold":          {"ready", "merge", "draft"},
		"automerge_off": {"ready", "merge", "draft"},
		"close":         {"ready", "merge", "draft", `{"state":"closed"}`},
	} {
		t.Run(action, func(t *testing.T) {
			home := isolatedHome(t)
			k := setupLists(t)
			h := oneOnGitHub{state: "open", mergeable: "clean", checks: passed, draft: true, refuses: "Required status check \"ci\" is expected", starts: runs}
			act := k.onGitHubOnly(home, &h)
			k.onGitHub(4, "ana", "", asDraft)
			flags := func() (method, readied string) {
				method, _, _ = k.s.Store.Flag(watch.AutoMerge("acme/api", 4))
				readied, _, _ = k.s.Store.Flag(watch.Readied("acme/api", 4))
				return method, readied
			}
			// Asked twice, it is still one that was a draft.
			for range 2 {
				if code, body := act(`{"action":"land"}`); code != http.StatusOK || !strings.Contains(body, `"done":"waits"`) {
					t.Fatalf("asked to merge = %d %s", code, body)
				}
			}
			if method, readied := flags(); method != "squash" || readied != "yes" || h.draft {
				t.Fatalf("it waits as %q, marked ready %q, a draft %t", method, readied, h.draft)
			}
			// When GitHub does not make it a draft, nothing changes and it can be taken off again.
			h.stuck = true
			if code, body := act(`{"action":"` + action + `"}`); code != http.StatusBadGateway {
				t.Errorf("with GitHub refusing = %d %s", code, body)
			}
			if method, readied := flags(); method != "squash" || readied != "yes" {
				t.Errorf("with GitHub refusing it waits as %q, marked ready %q", method, readied)
			}
			h.stuck, h.refuses = false, ""
			if code, body := act(`{"action":"` + action + `"}`); code != http.StatusOK {
				t.Fatalf("taking it off = %d %s", code, body)
			}
			if method, readied := flags(); method != "" || readied != "" || !h.draft || !slices.Equal(h.did, did) {
				t.Errorf("it waits as %q, marked ready %q, a draft %t, and GitHub was asked to %q", method, readied, h.draft, h.did)
			}
		})
	}
}

func TestAWorkSaysWhoseItsPullRequestIs(t *testing.T) {
	isolatedHome(t)
	k := setupLists(t)
	k.addRaw("00000001", store.Done, "", time.Now(), map[string]any{"pr_number": 1, "pr_url": "https://github.com/acme/api/pull/1"})
	k.onGitHub(1, "me", "00000001", nil)
	k.onGitHub(2, "me", "", nil)
	k.onGitHub(3, "ana", "", nil)
	for id, own := range map[string]bool{"1": true, "2": true, "3": false} {
		if _, body := k.do("GET", "/api/work/acme/api/"+id, ""); strings.Contains(body, `"own":true`) != own {
			t.Errorf("#%s is own: %t, in %s", id, !own, body)
		}
	}
}

// TestMeasurePrs says how long the page takes over 300 pull requests, 100 of them open and of tasks with reports of
// 200 KB, and that it is under 100 ms. It runs only when asked with KAMAR_MEASURE_LISTS=1.
func TestMeasurePrs(t *testing.T) {
	if os.Getenv("KAMAR_MEASURE_LISTS") == "" {
		t.Skip("KAMAR_MEASURE_LISTS=1 measures the page of the pull requests")
	}
	isolatedHome(t)
	k := setupLists(t)
	report := reportJSON(t, longReport(3, 10_500))
	brief, _ := json.Marshal(factory.Brief{SHA: "abc", Summary: strings.Repeat("It does. ", 1000), Risks: []factory.BriefRisk{{Level: "low", What: "x"}}})
	for i := range 300 {
		id, change := fmt.Sprintf("%08d", i+1), asDraft
		if i >= 100 {
			change = merged(time.Now().Add(-time.Duration(i) * time.Minute))
		}
		k.addRaw(id, store.Done, report, time.Now().Add(-time.Duration(i)*time.Minute), nil)
		k.onGitHub(i+1, "me", id, change)
		if err := k.s.Store.SetBrief("acme/api", i+1, "abc", brief); err != nil {
			t.Fatal(err)
		}
	}
	v := k.prs("")
	t.Logf("300 pull requests with briefs of %d KB: %d open, %d merged", len(brief)>>10, len(v.Open), v.Counts.Merged)
	for _, path := range []string{"/api/prs", "/api/frame"} {
		var took []time.Duration
		for range 30 {
			at := time.Now()
			k.list(path)
			took = append(took, time.Since(at))
		}
		slices.Sort(took)
		t.Logf("GET %s, 30 times: median %.1f ms, slowest %.1f ms", path, took[15].Seconds()*1000, took[29].Seconds()*1000)
		if took[15] > 100*time.Millisecond {
			t.Errorf("%s takes %s, over 100 ms", path, took[15])
		}
	}
}
