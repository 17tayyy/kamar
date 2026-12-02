package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

// crowd is a kamar that has worked for months: old tasks, pull requests and releases, and some of each of the last
// days, with times right at the edges of a week ago and in more than one time zone.
func crowd(tb testing.TB, now time.Time, old int) *Server {
	tb.Helper()
	s, err := store.Open(filepath.Join(tb.TempDir(), "kamar.db"))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { s.Close() })
	week := now.AddDate(0, 0, -7)
	madrid := time.FixedZone("CET", 3600)
	report, _ := json.Marshal(factory.Report{Commits: []string{"feat: a change"}, Rounds: []factory.Round{{Number: 1,
		Agent: agent.Result{Text: strings.Repeat("What the agent did and why. ", 80), Turns: 12}}}})
	brief, _ := json.Marshal(factory.Brief{Summary: "Changes a thing.", Why: "It was asked.", SHA: "h"})
	body := strings.Repeat("The pull request's description. ", 60)
	files, _ := json.Marshal([]github.File{{Path: "a.go"}, {Path: "b.go"}, {Path: "c/d.go"}})
	at := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }

	tx, err := s.DB().Begin()
	if err != nil {
		tb.Fatal(err)
	}
	task := func(id string, state store.State, created, finished time.Time) {
		f := ""
		if !finished.IsZero() {
			f = at(finished)
		}
		if _, err := tx.Exec(`INSERT INTO tasks (id, source, text, state, report, created_at, started_at, finished_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, src, "Do "+id+"\nwith detail", state, string(report), at(created), at(created), f); err != nil {
			tb.Fatal(err)
		}
	}
	pull := func(repo string, n int, p github.Pull) {
		p.Number, p.Title, p.Author, p.Body, p.HeadSHA = n, fmt.Sprint("Pull ", n), "ann", body, "h"
		data, _ := json.Marshal(p)
		if _, err := tx.Exec(`INSERT INTO pulls (repo, number, pull, files, brief, brief_sha, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			repo, n, string(data), string(files), string(brief), "h", at(p.Updated)); err != nil {
			tb.Fatal(err)
		}
	}
	release := func(repo, name string, when time.Time, pulls ...int) {
		ps, _ := json.Marshal(append([]int{}, pulls...))
		if _, err := tx.Exec(`INSERT INTO releases (repo, name, sha, at, pulls) VALUES (?, ?, ?, ?, ?)`, repo, name, "s"+name, at(when), string(ps)); err != nil {
			tb.Fatal(err)
		}
	}
	for i := range old {
		created := week.Add(-time.Duration(i+1) * 3 * time.Hour)
		task(fmt.Sprint("old", i), []store.State{store.Done, store.Failed, store.Cancelled}[i%3], created, created.Add(20*time.Minute))
		merged := created.Add(time.Hour)
		p := github.Pull{State: "closed", Created: created, Updated: merged}
		if i%4 != 0 {
			p.Merged = &merged
		}
		pull("acme/api", 10000+i, p)
		if i%10 == 0 {
			release("acme/api", fmt.Sprint("v0.", i), merged, 10000+i)
		}
	}
	for i := range 40 {
		created := now.Add(-time.Duration(i) * 4 * time.Hour)
		task(fmt.Sprint("new", i), []store.State{store.Done, store.Failed, store.NeedsHuman}[i%3], created, created.Add(30*time.Minute))
		merged := created.Add(time.Hour).In(madrid)
		p := github.Pull{State: "closed", Created: created.In(madrid), Updated: merged}
		switch i % 4 {
		case 0:
			p.State, p.Updated = "open", created
		case 1:
			p.Merged = &merged
		}
		pull([]string{"acme/api", "acme/web"}[i%2], 20000+i, p)
		if i%8 == 1 {
			release("acme/api", fmt.Sprint("v1.", i), merged, 20000+i)
		}
	}
	task("running", store.Running, week.AddDate(0, -1, 0), time.Time{})
	task("queued", store.Queued, week.AddDate(0, -2, 0), time.Time{})
	task("edge-in", store.Done, week.Add(-time.Hour), week)
	task("edge-out", store.Done, week.Add(-time.Hour), week.Add(-time.Second))
	edge := week
	pull("acme/api", 30001, github.Pull{State: "open", Created: week.AddDate(0, -3, 0), Updated: week.AddDate(0, -3, 0)})
	pull("acme/api", 30002, github.Pull{State: "closed", Created: week.Add(-time.Hour), Updated: week, Merged: &edge})
	pull("acme/api", 30003, github.Pull{State: "closed", Created: week.Add(-time.Hour), Updated: week.Add(-time.Second)})
	pull("acme/api", 30004, github.Pull{State: "closed", Created: week.In(madrid), Updated: week.In(madrid)})
	pull("acme/api", 30005, github.Pull{State: "closed", Created: week.Add(-time.Hour), Updated: week})
	release("acme/api", "edge-in", week, 30002)
	release("acme/api", "edge-out", week.Add(-time.Second))
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
	s.SetUsage(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.31}})
	cfg := config.Config{Repos: []config.Repo{{Source: src, Base: "main"}}}
	return &Server{Store: s, Config: config.Fixed(cfg), Version: "test", now: func() time.Time { return now }}
}

// BenchmarkWhatHappenedOfAWeek is what the web asks on every page, with since=7d, of a kamar that has worked for
// months.
func BenchmarkWhatHappenedOfAWeek(b *testing.B) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	s := crowd(b, now, 3000)
	since := now.AddDate(0, 0, -7)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.Happened(context.Background(), since, ""); err != nil {
			b.Fatal(err)
		}
	}
}

// everything is what Happened read before it filtered in the store: the latest tasks, pull requests and releases,
// whatever since.
func everything(t *testing.T, s *Server) happenedRows {
	t.Helper()
	var rows happenedRows
	var err error
	if rows.tasks, err = s.Store.List(2000); err != nil {
		t.Fatal(err)
	}
	if rows.pulls, err = s.Store.Pulls("", false, 5000); err != nil {
		t.Fatal(err)
	}
	if rows.releases, err = s.Store.Releases("", 5000); err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestWhatHappenedReadsOnlyWhatCountsAndSaysTheSame(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	s := crowd(t, now, 300)
	all := everything(t, s)
	week := now.AddDate(0, 0, -7)
	for _, c := range []struct {
		since time.Time
		repo  string
	}{
		{week, ""}, {week, "web"}, {week, "acme/api"}, {week.Add(500 * time.Millisecond), ""}, {week.Add(-time.Second), ""},
		{week.In(time.FixedZone("CET", 3600)), ""}, {now.Add(-24 * time.Hour), ""}, {now.Add(time.Hour), ""}, {now.AddDate(-1, 0, 0), ""},
	} {
		name := fmt.Sprintf("since %s of %q", c.since.Format(time.RFC3339Nano), c.repo)
		want, err := s.happened(context.Background(), c.since, c.repo, all)
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.Happened(context.Background(), c.since, c.repo)
		if err != nil {
			t.Fatal(err)
		}
		w, _ := json.Marshal(want)
		g, _ := json.Marshal(got)
		if string(w) != string(g) {
			t.Errorf("%s:\n got %s\nwant %s", name, g, w)
		}
	}
	got, err := s.Happened(context.Background(), week, "")
	if err != nil {
		t.Fatal(err)
	}
	v := got.(happenedView)
	if len(v.Ended) == 0 || len(v.Running) != 1 || v.Queued != 1 || !hasState(v.Pulls, "merged") || !hasState(v.Pulls, "closed") || len(v.Releases) == 0 || v.Waiting.Open == 0 {
		t.Errorf("a week of the crowd says little: %+v", v)
	}
	if !strings.Contains(fmt.Sprint(v.Ended), "edge-in") {
		t.Errorf("edge-in ended right at since and is not among the ended: %+v", v.Ended)
	}
	if strings.Contains(fmt.Sprint(v.Ended), "edge-out") {
		t.Errorf("edge-out ended before since: %+v", v.Ended)
	}

	var rows happenedRows
	if rows.tasks, err = s.Store.Happening(week, 2000); err != nil {
		t.Fatal(err)
	}
	if rows.pulls, err = s.Store.PullsSince(week, 5000); err != nil {
		t.Fatal(err)
	}
	if rows.releases, err = s.Store.ReleasesSince(week, 5000); err != nil {
		t.Fatal(err)
	}
	if len(rows.tasks) > 50 || len(rows.pulls) > 50 || len(rows.releases) > 10 {
		t.Errorf("read %d tasks, %d pulls and %d releases of %d, %d and %d for a week", len(rows.tasks), len(rows.pulls), len(rows.releases),
			len(all.tasks), len(all.pulls), len(all.releases))
	}
}

func hasState(pulls []pullLine, state string) bool {
	return slices.ContainsFunc(pulls, func(p pullLine) bool { return p.State == state })
}
