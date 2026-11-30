package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory/search"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

func TestANoteThatConfusedATaskIsToReviewInKamarCheck(t *testing.T) {
	repo, brain := shelfWorld(t, "")
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	conf := config.Fixed(config.Config{})
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir(), Config: conf, Strange: &strange.Strange{Store: st, Config: conf}}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	if err := os.WriteFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "worker.yaml"),
		[]byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	task, err := st.Add(store.Task{Source: repo, Text: "Bill the plan", State: store.Queued})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	report, _ := json.Marshal(map[string]any{
		"Received": map[string]any{"block": []string{"projects/shop/billing-migrations.md", "projects/shop/weekly-review.md"}},
		"Served": []map[string]string{
			{"path": "projects/shop/billing-migrations.md", "verdict": "confused", "why": "it says migrations run by hand, but a job runs them"},
			{"path": "projects/shop/weekly-review.md", "verdict": "helped"},
		},
	})
	if err := st.Finish(task.ID, store.Done, report, ""); err != nil {
		t.Fatal(err)
	}

	if out, err := run(t, "--brain", brain, "check", "--local"); err != nil || strings.Contains(out, "confused") {
		t.Fatalf("before the session ended, the check knew already: %v\n%s", err, out)
	}
	if out, err := executeIn(t, `{"session_id": "s1", "cwd": "`+repo+`"}`, "hook", "session-end"); err != nil {
		t.Fatalf("session end: %v\n%s", err, out)
	}
	if u := search.LoadUtilities(brain); u.Weight != config.DefaultSearchWeight || u.Notes["projects/shop/weekly-review.md"] <= 0 {
		t.Errorf("the utilities this computer kept: %+v", u)
	}
	out, err := run(t, "--brain", brain, "check", "--local")
	if err != nil {
		t.Fatalf("check: %v\n%s", err, out)
	}
	for _, want := range []string{
		"projects/shop/billing-migrations.md\n  review  confused  a task of kamar's said this note confused it: it says migrations run by hand, but a job runs them\n",
		"1 to review",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the check lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "weekly-review.md\n") {
		t.Errorf("a note that helped is to review:\n%s", out)
	}
}
