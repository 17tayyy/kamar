package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

// feedAs runs kamar feed as a session until its first look at the tasks, and returns its lines, whether it would have
// ended on its own then, and whether the session had a watch running while it looked.
func feedAs(t *testing.T, session string, args ...string) (out []feedLine, ended, watching bool) {
	t.Helper()
	t.Setenv("CLAUDE_CODE_SESSION_ID", session)
	defer os.Setenv("CLAUDE_CODE_SESSION_ID", "")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ctx = context.WithValue(ctx, watchChecked{}, func(over bool) {
		ended, watching = over, watchRunning(session, time.Now())
		cancel()
	})
	cmd := newRootCmd()
	cmd.SetContext(ctx)
	var stdout, errs bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&errs)
	cmd.SetArgs(append([]string{"feed", "--local"}, args...))
	if err := cmd.Execute(); err != nil {
		t.Fatalf("feed: %v\n%s", err, errs.String())
	}
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatal("feed never looked at the tasks")
	}
	for _, l := range lines(stdout.String()) {
		var f feedLine
		if err := json.Unmarshal([]byte(l), &f); err != nil {
			t.Fatalf("a line that is not JSON: %q", l)
		}
		out = append(out, f)
	}
	return out, ended, watching
}

func TestFeedTellsTheSessionItsNewsAndCountsWhatWaitsAndRuns(t *testing.T) {
	st := watchWorld(t)
	asks := addAs(t, "s", "api", "Fix the pager")
	runs := addAs(t, "other", "web", "Fix the page")
	addAs(t, "other", "web", "Fix the footer")
	finish(t, st, asks, store.Waiting, factory.Report{Question: "Which pager?"}, "")
	if err := st.Start(runs); err != nil {
		t.Fatal(err)
	}

	got, ended, watching := feedAs(t, "s")
	if len(got) != 2 {
		t.Fatalf("lines = %+v", got)
	}
	if n := got[0]; n.Kind != "news" || n.Line != "kamar task "+asks+" asks the user (api): Which pager?" || n.Task == nil || n.Task.ID != asks || n.Task.State != "waiting" {
		t.Errorf("the news = %+v", n)
	}
	if c := got[1]; c.Kind != "counts" || c.Waiting == nil || *c.Waiting != 1 || c.Running == nil || *c.Running != 1 {
		t.Errorf("the counts = %+v", c)
	}
	if ended {
		t.Errorf("the feed ends once nothing the session follows can change, instead of waiting for new tasks")
	}
	if !watching {
		t.Errorf("while the feed runs, kamar mcp would still remind the session to start kamar watch")
	}

	// Started again, it tells nothing twice, kamar watch included, and counts again.
	got, _, _ = feedAs(t, "s")
	if len(got) != 1 || got[0].Kind != "counts" {
		t.Errorf("started again: %+v", got)
	}
	if out, _ := watchAs(t, "s"); out != "" {
		t.Errorf("kamar watch tells again what the feed told: %q", out)
	}
}

func TestFeedSaysHowManyNewsOfTheSameLookAreLeft(t *testing.T) {
	st := watchWorld(t)
	for _, task := range []string{"One", "Two", "Three"} {
		finish(t, st, addAs(t, "s", "api", task), store.Failed, factory.Report{}, "it broke")
	}
	got, _, _ := feedAs(t, "s")
	if len(got) != 4 || got[0].More != 2 || got[1].More != 1 || got[2].More != 0 || got[3].Kind != "counts" {
		t.Errorf("lines = %+v", got)
	}
}

func TestFeedOfASessionThatFollowsNothingOnlyCounts(t *testing.T) {
	watchWorld(t)
	addAs(t, "other", "api", "Fix the pager")
	got, ended, _ := feedAs(t, "quiet")
	if len(got) != 1 || got[0].Kind != "counts" || *got[0].Waiting != 0 || *got[0].Running != 0 || ended {
		t.Errorf("lines = %+v, ended %v", got, ended)
	}
	if _, err := execute(t, "feed", "--local"); err == nil || !strings.Contains(err.Error(), "CLAUDE_CODE_SESSION_ID") {
		t.Errorf("feed outside a session = %v", err)
	}
}

func TestFeedOfCountsAloneLeavesTheSessionsNewsToKamarWatch(t *testing.T) {
	st := watchWorld(t)
	asks := addAs(t, "s", "api", "Fix the pager")
	finish(t, st, asks, store.Waiting, factory.Report{Question: "Which pager?"}, "")
	got, _, watching := feedAs(t, "s", "--counts")
	if len(got) != 1 || got[0].Kind != "counts" || *got[0].Waiting != 1 {
		t.Errorf("lines = %+v", got)
	}
	if watching {
		t.Errorf("a feed of counts alone keeps kamar mcp from reminding the session to start kamar watch")
	}
	if out, _ := watchAs(t, "s"); out != "kamar task "+asks+" asks the user (api): Which pager?\n" {
		t.Errorf("kamar watch then tells %q", out)
	}
}
