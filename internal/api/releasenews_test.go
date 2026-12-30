package api

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

// releaseKit is a kamar in Madrid with a phone in Spanish, following acme/api, whose latest release is v1.0.0 of
// November 10 with #1, and which says what each pull request leaves to do on deploying under a Deploy heading.
func releaseKit(t *testing.T, change func(*config.Config)) (*kit, *pushService) {
	t.Helper()
	k, ps := summaryKit(t)
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "https://github.com/acme/api", Base: "main", Release: config.Release{Sections: []string{"Deploy"}}}}
		if change != nil {
			change(c)
		}
		return nil
	})
	merge(t, k, 1, inMadrid(9, 12, 0), "", nil)
	k.s.Store.SaveRelease(storeRelease("v1.0.0", inMadrid(10, 10, 0), 1))
	return k, ps
}

// merge keeps a pull request merged into main at a time, with a description and the risks of its brief.
func merge(t *testing.T, k *kit, n int, when time.Time, body string, risks []factory.BriefRisk) {
	t.Helper()
	at := when
	title := "Change " + string(rune('A'+n-1))
	if err := k.s.Store.SavePull(storePull(n, title, body, &at)); err != nil {
		t.Fatal(err)
	}
	brief, _ := json.Marshal(factory.Brief{Summary: title + ".", SHA: "h", Risks: risks})
	if err := k.s.Store.SetBrief("acme/api", n, "h", brief); err != nil {
		t.Fatal(err)
	}
}

func TestTheNextReleaseInShort(t *testing.T) {
	k, _ := releaseKit(t, nil)
	merge(t, k, 2, inMadrid(18, 9, 0), "## Deploy\nRun the migration.", []factory.BriefRisk{{Level: "medium", What: "Slower search"}, {Level: "low", What: "A typo"}})
	merge(t, k, 3, inMadrid(19, 9, 0), "", []factory.BriefRisk{{Level: "high", What: "Prices may go wrong"}})
	merge(t, k, 4, inMadrid(20, 9, 0), "", []factory.BriefRisk{{Level: "low", What: "Logs grow"}})

	var v struct {
		Next []mcp.ReleaseDigest `json:"next_releases"`
	}
	if err := k.s.callInto(context.Background(), "what_happened", `{"since":"7d"}`, &v); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.MarshalIndent(v.Next, "", "  ")
	t.Logf("what_happened says of the next release:\n%s", raw)
	if len(v.Next) != 1 {
		t.Fatalf("next releases: %s", raw)
	}
	d := v.Next[0]
	if d.Repo != "acme/api" || d.After != "v1.0.0" || d.Pulls != 3 || len(d.Numbers) != 3 || d.Numbers[0] != 4 || d.Numbers[2] != 2 ||
		!d.Waiting.Equal(inMadrid(18, 9, 0)) || d.Page != "/tasks?filter=to_release" || !d.Notify {
		t.Errorf("the release in short: %s", raw)
	}
	if len(d.Risks) != 2 || d.Risks[0].Pull != 3 || d.Risks[0].Level != "high" || d.Risks[1].Pull != 2 || d.Risks[1].What != "Slower search" {
		t.Errorf("only the medium and high risks, the high first: %+v", d.Risks)
	}
	if len(d.Pending) != 1 || !strings.Contains(d.Pending[0], "#2 Deploy: Run the migration.") {
		t.Errorf("what is left to do on deploying: %q", d.Pending)
	}

	n := happening{Kind: hRelease, URL: d.Page, Subject: releaseWeekly, release: &releaseNotice{d, inMadrid(24, 9, 0), madrid}}
	es, en := n.notice("es-ES"), n.notice("en")
	t.Logf("the notice in Spanish: %s\n%s", es.Title, es.Body)
	if es.Title != "Próxima release · api" || es.URL != "/tasks?filter=to_release" || es.Kind != config.NotifyReleases ||
		es.Body != "3 PRs desde v1.0.0 (10 nov)\nAlto · #3 Prices may go wrong\nMedio · #2 Slower search\n1 cosa pendiente para el despliegue" {
		t.Errorf("in Spanish: %+v", es)
	}
	if en.Title != "Next release · api" || !strings.HasPrefix(en.Body, "3 pull requests since v1.0.0 (Nov 10)\nHigh · #3") {
		t.Errorf("in English: %+v", en)
	}
}

func TestTheNextReleaseTellsOnceAtEachThreshold(t *testing.T) {
	k, ps := releaseKit(t, func(c *config.Config) {
		c.Notify.Release = config.ReleaseNotify{Day: config.ReleaseWeeklyOff, Pulls: new(2), Days: new(7)}
	})
	ctx := context.Background()
	merge(t, k, 2, inMadrid(20, 9, 0), "", nil)
	merge(t, k, 3, inMadrid(21, 9, 0), "", nil)
	if k.s.releaseNews(ctx, inMadrid(21, 10, 0)) != 0 || len(ps.take()) != 0 {
		t.Fatal("told at the threshold, not past it")
	}
	merge(t, k, 4, inMadrid(22, 9, 0), "", nil)
	if k.s.releaseNews(ctx, inMadrid(22, 10, 0)) != 1 {
		t.Fatal("not told past the pull requests")
	}
	got := ps.take()
	if len(got) != 1 || got[0].Title != "3 PRs sin desplegar · api" || got[0].URL != "/tasks?filter=to_release" || !strings.HasPrefix(got[0].Body, "3 PRs desde v1.0.0 (10 nov)") {
		t.Fatalf("past the pull requests, the phone got %+v", got)
	}
	t.Logf("past the pull requests, the phone got: %+v", got[0])
	merge(t, k, 5, inMadrid(23, 9, 0), "", nil)
	const before = "2026-01-02T10:00:00Z"
	k.exec(`UPDATE flags SET updated_at = ? WHERE name LIKE 'notify-release:%'`, before)
	if k.s.releaseNews(ctx, inMadrid(23, 10, 0)) != 0 || k.s.releaseNews(ctx, inMadrid(24, 10, 0)) != 0 || len(ps.take()) != 0 {
		t.Fatal("told twice past the pull requests")
	}
	var written int
	if err := k.s.Store.DB().QueryRow(`SELECT COUNT(*) FROM flags WHERE name LIKE 'notify-release:%' AND updated_at != ?`, before).Scan(&written); err != nil || written != 0 {
		t.Errorf("looking with nothing new wrote %d flags, %v: the open apps would read again", written, err)
	}
	if k.s.releaseNews(ctx, inMadrid(28, 10, 0)) != 1 {
		t.Fatal("not told past the days")
	}
	got = ps.take()
	if len(got) != 1 || got[0].Title != "8 días sin desplegar · api" {
		t.Fatalf("past the days, the phone got %+v", got)
	}
	t.Logf("past the days, the phone got: %+v", got[0])
	if k.s.releaseNews(ctx, inMadrid(29, 10, 0)) != 0 || len(ps.take()) != 0 {
		t.Fatal("told twice past the days")
	}

	k.s.Store.SaveRelease(storeRelease("v1.1.0", inMadrid(29, 12, 0), 2, 3, 4, 5))
	merge(t, k, 6, inMadrid(30, 9, 0), "", nil)
	merge(t, k, 7, inMadrid(30, 9, 1), "", nil)
	merge(t, k, 8, inMadrid(30, 9, 2), "", nil)
	if k.s.releaseNews(ctx, inMadrid(30, 10, 0)) != 1 {
		t.Fatal("not told again after a new release")
	}
	got = ps.take()
	if len(got) != 1 || got[0].Title != "3 PRs sin desplegar · api" || !strings.HasPrefix(got[0].Body, "3 PRs desde v1.1.0 (29 nov)") {
		t.Fatalf("after the new release, the phone got %+v", got)
	}
	t.Logf("after a new release, the phone got: %+v", got[0])
}

func TestAPullWithAHighRiskTellsAsItComesIn(t *testing.T) {
	k, ps := releaseKit(t, func(c *config.Config) { c.Notify.Release.Day = config.ReleaseWeeklyOff })
	ctx := context.Background()
	merge(t, k, 2, inMadrid(20, 9, 0), "", []factory.BriefRisk{{Level: "medium", What: "Slower search"}})
	if k.s.releaseNews(ctx, inMadrid(20, 9, 1)) != 0 || len(ps.take()) != 0 {
		t.Fatal("a medium risk told on its own")
	}
	merge(t, k, 3, inMadrid(20, 10, 0), "", []factory.BriefRisk{{Level: "high", What: "Prices may go wrong"}})
	if k.s.releaseNews(ctx, inMadrid(20, 10, 1)) != 1 {
		t.Fatal("a high risk not told as it came in")
	}
	got := ps.take()
	if len(got) != 1 || got[0].Title != "Riesgo alto en main · api" || got[0].URL != "/tasks?filter=to_release" ||
		got[0].Body != "2 PRs desde v1.0.0 (10 nov)\nAlto · #3 Prices may go wrong\nMedio · #2 Slower search" {
		t.Fatalf("the phone got %+v", got)
	}
	t.Logf("as the high risk came in, the phone got: %+v", got[0])
	if k.s.releaseNews(ctx, inMadrid(20, 11, 0)) != 0 || len(ps.take()) != 0 {
		t.Fatal("the same high risk told twice")
	}
	merge(t, k, 4, inMadrid(21, 10, 0), "", []factory.BriefRisk{{Level: "high", What: "Logins may fail"}})
	if k.s.releaseNews(ctx, inMadrid(21, 10, 1)) != 1 || len(ps.take()) != 1 {
		t.Fatal("another pull request with a high risk not told")
	}
}

func TestTheWeeklyNoticeOfTheNextRelease(t *testing.T) {
	k, ps := releaseKit(t, func(c *config.Config) {
		c.Notify.Release = config.ReleaseNotify{Day: "wed", At: "18:30", Pulls: new(0), Days: new(0)}
	})
	ctx := context.Background()
	merge(t, k, 2, inMadrid(20, 9, 0), "", nil)
	// November 23, 2026 is a Monday.
	if k.s.releaseNews(ctx, inMadrid(23, 10, 0)) != 0 || k.s.releaseNews(ctx, inMadrid(25, 18, 29)) != 0 || len(ps.take()) != 0 {
		t.Fatal("told before its day and time")
	}
	if k.s.releaseNews(ctx, inMadrid(25, 18, 31)) != 1 {
		t.Fatal("not told on its day and time")
	}
	got := ps.take()
	if len(got) != 1 || got[0].Title != "Próxima release · api" || got[0].Body != "1 PR desde v1.0.0 (10 nov)" {
		t.Fatalf("the phone got %+v", got)
	}
	t.Logf("on its day, the phone got: %+v", got[0])
	if k.s.releaseNews(ctx, inMadrid(25, 20, 0)) != 0 || k.s.releaseNews(ctx, inMadrid(30, 9, 0)) != 0 {
		t.Fatal("told twice in a week")
	}
	k.s.Store.SaveRelease(storeRelease("v1.1.0", inMadrid(30, 12, 0), 2))
	if k.s.releaseNews(ctx, time.Date(2026, 12, 2, 19, 0, 0, 0, madrid)) != 0 || len(ps.take()) != 0 {
		t.Fatal("told of a next release with nothing in it")
	}
}

func TestTheNextReleaseTurnedOff(t *testing.T) {
	k, ps := releaseKit(t, func(c *config.Config) {
		c.Notify.Release = config.ReleaseNotify{Pulls: new(1), Days: new(1)}
	})
	ctx := context.Background()
	code, body := k.do("POST", "/api/settings/repos/update", `{"source":"https://github.com/acme/api","base":"main","release":{"sections":["Deploy"],"notify":false}}`)
	if code != 200 {
		t.Fatalf("turning it off: %d %s", code, body)
	}
	if yaml, _ := os.ReadFile(k.s.Config.Path()); !strings.Contains(string(yaml), "notify: false") {
		t.Fatalf("kamar.yaml:\n%s", yaml)
	}
	k.s.releaseNews(ctx, inMadrid(22, 10, 0))
	merge(t, k, 2, inMadrid(20, 9, 0), "", []factory.BriefRisk{{Level: "high", What: "Prices may go wrong"}})
	merge(t, k, 3, inMadrid(21, 9, 0), "", nil)
	for _, now := range []time.Time{inMadrid(23, 10, 0), inMadrid(30, 10, 0)} {
		if k.s.releaseNews(ctx, now) != 0 {
			t.Fatal("told though it is off for the repository")
		}
	}
	if got := ps.take(); len(got) != 0 {
		t.Fatalf("the phone got %+v", got)
	}
	var v struct {
		Next []mcp.ReleaseDigest `json:"next_releases"`
	}
	if err := k.s.callInto(ctx, "what_happened", `{"since":"7d"}`, &v); err != nil || len(v.Next) != 1 || v.Next[0].Notify || v.Next[0].Pulls != 2 {
		t.Errorf("asked for, it is still there: %+v %v", v.Next, err)
	}

	code, body = k.do("POST", "/api/settings/repos/update", `{"source":"https://github.com/acme/api","base":"main","release":{"sections":["Deploy"],"notify":true}}`)
	if code != 200 || strings.Contains(body, `"notify":false`) {
		t.Fatalf("turning it on: %d %s", code, body)
	}
	if k.s.releaseNews(ctx, inMadrid(30, 10, 30)) != 0 || len(ps.take()) != 0 {
		t.Fatal("turned on again, it told of what came in while it was off")
	}
	merge(t, k, 4, inMadrid(30, 10, 40), "", []factory.BriefRisk{{Level: "high", What: "Logins may fail"}})
	if k.s.releaseNews(ctx, inMadrid(30, 10, 41)) != 1 || len(ps.take()) != 1 {
		t.Fatal("turned on again, a new high risk is not told")
	}
	if code, body := k.do("POST", "/api/settings", `{"notify":{"off":["releases"]}}`); code != 200 {
		t.Fatalf("turning the notices of releases off: %d %s", code, body)
	}
	merge(t, k, 5, inMadrid(30, 10, 50), "", []factory.BriefRisk{{Level: "high", What: "Sessions may end"}})
	if k.s.releaseNews(ctx, inMadrid(30, 11, 0)); len(ps.take()) != 0 {
		t.Fatal("a notice reached the phone though the user turned them off")
	}
}

func TestARepositoryKamarCannotReadLeavesTheOthers(t *testing.T) {
	k, ps := releaseKit(t, func(c *config.Config) {
		c.Notify.Release.Day = config.ReleaseWeeklyOff
		c.Repos = append(c.Repos, config.Repo{Source: "https://github.com/acme/web", Base: "main"})
	})
	ctx := context.Background()
	old := inMadrid(1, 9, 0)
	k.s.Store.SaveRelease(store.Release{Repo: "acme/web", Name: "v2.0.0", At: old})
	k.s.Store.SavePull(store.Pull{Repo: "acme/web", Pull: github.Pull{Number: 1, Title: "Broken", Base: "main", State: "closed", Merged: &old, Updated: old}})
	if _, err := k.s.Store.DB().Exec(`UPDATE pulls SET files = 'not json' WHERE repo = 'acme/web'`); err != nil {
		t.Fatal(err)
	}
	merge(t, k, 2, inMadrid(20, 9, 0), "", []factory.BriefRisk{{Level: "high", What: "Prices may go wrong"}})
	if k.s.releaseNews(ctx, inMadrid(20, 10, 0)) != 1 || len(ps.take()) != 1 {
		t.Fatal("a repository kamar cannot read left the others without notices")
	}
	var v struct {
		Next []mcp.ReleaseDigest `json:"next_releases"`
	}
	if err := k.s.callInto(ctx, "what_happened", `{"since":"7d"}`, &v); err != nil || len(v.Next) != 1 || v.Next[0].Repo != "acme/api" {
		t.Errorf("what_happened with a repository kamar cannot read: %+v %v", v.Next, err)
	}
}

func TestTheSettingsOfTheNextReleaseNotices(t *testing.T) {
	k, _ := releaseKit(t, nil)
	var v settingsView
	_, body := k.do("GET", "/api/settings", "")
	json.Unmarshal([]byte(body), &v)
	if r := v.Notify.Release; r.Day != "mon" || r.At != "09:00" || r.Pulls != 10 || r.Days != 7 {
		t.Errorf("the defaults: %+v", r)
	}
	if code, body := k.do("POST", "/api/settings", `{"notify":{"off":[],"release":{"day":"fri","at":"08:15","pulls":0,"days":7}}}`); code != 200 {
		t.Fatalf("saving: %d %s", code, body)
	}
	yaml, _ := os.ReadFile(k.s.Config.Path())
	if !strings.Contains(string(yaml), "day: fri") || !strings.Contains(string(yaml), "pulls: 0") || strings.Contains(string(yaml), "days:") {
		t.Errorf("kamar.yaml:\n%s", yaml)
	}
	if code, _ := k.do("POST", "/api/settings", `{"notify":{"off":[],"summary":"10:00"}}`); code != 200 {
		t.Fatal("saving the summary")
	}
	if yaml, _ := os.ReadFile(k.s.Config.Path()); !strings.Contains(string(yaml), "day: fri") {
		t.Errorf("an app that does not send them lost them:\n%s", yaml)
	}
	if code, body := k.do("POST", "/api/settings", `{"notify":{"off":[],"release":{"day":"someday"}}}`); code != 400 {
		t.Errorf("a day that is not one: %d %s", code, body)
	}
}

func storePull(n int, title, body string, merged *time.Time) store.Pull {
	return store.Pull{Repo: "acme/api", Pull: github.Pull{Number: n, Title: title, Body: body, Base: "main", State: "closed", Merged: merged}}
}

func storeRelease(name string, at time.Time, pulls ...int) store.Release {
	return store.Release{Repo: "acme/api", Name: name, At: at, Pulls: pulls}
}
