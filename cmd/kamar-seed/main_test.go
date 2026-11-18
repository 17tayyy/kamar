package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

func TestSeedFillsAnEmptyDataFolder(t *testing.T) {
	data := t.TempDir()
	var out bytes.Buffer
	if err := run([]string{"--data", data, "--repo", "/src/demo", "--machine", "laptop"}, &out); err != nil {
		t.Fatal(err)
	}
	var got Seeded
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	s, err := store.Open(filepath.Join(data, "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.DeviceByToken(got.Token); err != nil {
		t.Errorf("the browser's token pairs no device: %v", err)
	}
	want := map[string]store.State{"done": store.Done, "asks": store.Waiting, "needs_human": store.NeedsHuman, "failed": store.Failed, "backlog": store.Backlog}
	for key, state := range want {
		task, err := s.Get(got.Tasks[key])
		if err != nil || task.State != state {
			t.Errorf("%s = %+v, %v; want %s", key, task, err, state)
		}
	}
	for _, key := range []string{"done", "asks", "needs_human"} {
		task, _ := s.Get(got.Tasks[key])
		var r factory.Report
		if err := json.Unmarshal(task.Report, &r); err != nil || len(r.Rounds) == 0 || r.Worktree.Dir == "" {
			t.Fatalf("%s's report = %+v, %v", key, r, err)
		}
		for _, rd := range r.Rounds {
			if rd.Agent.SessionID == "" {
				t.Errorf("round %d of %s has no agent session, so the app offers no way to go on with it", rd.Number, key)
			}
		}
	}
	if asks, _ := s.Get(got.Tasks["asks"]); asks.Machine != "laptop" {
		t.Errorf("the task that asks ran on %q", asks.Machine)
	}
	done, _ := s.Get(got.Tasks["done"])
	var r factory.Report
	if err := json.Unmarshal(done.Report, &r); err != nil || len(r.Rounds) != 2 || r.Rounds[0].Review.Approved() || !r.Rounds[1].Review.Approved() {
		t.Fatalf("the done task's report = %+v, %v", r, err)
	}
	if done.PRNumber != 7 || len(r.Rounds[1].Evidence) != 2 {
		t.Errorf("the done task = PR %d, evidence %+v", done.PRNumber, r.Rounds[1].Evidence)
	}
	for _, f := range r.Rounds[1].Evidence {
		info, err := os.Stat(filepath.Join(factory.EvidenceDir(data, done.ID, 2), f.Name))
		if err != nil || info.Size() != f.Size || f.Kind == "" {
			t.Errorf("evidence %+v on disk: %v", f, err)
		}
	}
	pulls, err := s.Pulls(got.Repo, false, 10)
	if err != nil || len(pulls) != 5 {
		t.Fatalf("pulls = %+v, %v", pulls, err)
	}
	seven, err := s.GetPull(got.Repo, 7)
	if err != nil || seven.TaskID != done.ID || seven.BriefSHA != "h7" {
		t.Errorf("#7 = %+v, %v", seven, err)
	}
	rel, err := s.GetRelease(got.Repo, got.Release)
	if err != nil || len(rel.Pulls) != 1 || rel.Pulls[0] != 6 || len(rel.Notes) == 0 {
		t.Errorf("release = %+v, %v", rel, err)
	}
	rels, _ := s.Releases(got.Repo, 10)
	var next []int
	for _, p := range mcp.NextPulls(pulls, rels, "main") {
		next = append(next, p.Pull.Number)
	}
	if !slices.Equal(next, got.Next) || !slices.Equal(next, []int{10, 9}) {
		t.Errorf("the next release carries %v, the seed says %v", next, got.Next)
	}
	nine, _ := s.GetPull(got.Repo, 9)
	if secs := mcp.Sections(nine.Pull.Body, []string{"Tested in the app", "Steps to deploy"}); len(secs) != 2 || !strings.Contains(secs[1].Text, "fill-greetings.sh") {
		t.Errorf("the sections of #9 = %+v", secs)
	}
	if files := mcp.Matching(nine.Files, []string{"scripts/**"}); len(files) != 1 {
		t.Errorf("the scripts of #9 = %+v", files)
	}
	notes, err := memory.Brain{Store: s}.Notes("demo", false, "")
	if err != nil || len(notes) != 1 || notes[0].Pending != "release" || notes[0].Path != got.Note {
		t.Errorf("the brain's notes = %+v, %v", notes, err)
	}
}

func TestSeedLeavesAnExistingKamarAlone(t *testing.T) {
	data := t.TempDir()
	db := filepath.Join(data, "kamar.db")
	if err := os.WriteFile(db, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"--data", data, "--repo", "/src/demo"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "exists") {
		t.Errorf("seeding over a kamar.db: %v", err)
	}
	if b, _ := os.ReadFile(db); string(b) != "mine" {
		t.Errorf("kamar.db became %q", b)
	}
}
