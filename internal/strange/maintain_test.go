package strange

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

const oldNote = `---
name: old-file
description: The pager lives in old.go
kind: pitfall
scope: project:acme
sources:
  - file:api/old.go
---

The pager lives in api/old.go: touch it with care.
`

// keeper is a Strange whose brain has a note citing a file that a commit after it removed from kamar's clone of the
// note's repository, and whose agent answers what state/answer holds.
func keeper(t *testing.T) (*Strange, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	state := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
S="` + state + `"
n=$(( $(cat "$S/count" 2>/dev/null || echo 0) + 1 )); echo $n > "$S/count"
cat > "$S/prompt-$n"; for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "$S/args-$n"
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"k","structured_output":'"$(cat "$S/answer")"'}'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Strange{Store: st, Data: t.TempDir(), Runner: agent.Runner{Binary: bin},
		Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: "https://github.com/acme/api.git"}}, Strange: config.Strange{Language: "español"}})}

	work := t.TempDir()
	future := time.Now().Add(time.Hour).Format(time.RFC3339)
	run := func(dir string, env []string, args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), append([]string{"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"}, env...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run(work, nil, "init", "--quiet", "--initial-branch=main")
	os.WriteFile(filepath.Join(work, "old.go"), []byte("package api\n"), 0o644)
	os.WriteFile(filepath.Join(work, "pager.go"), []byte("package api\n"), 0o644)
	run(work, nil, "add", ".")
	run(work, nil, "commit", "--quiet", "-m", "init")
	run(work, nil, "rm", "--quiet", "old.go")
	run(work, []string{"GIT_COMMITTER_DATE=" + future, "GIT_AUTHOR_DATE=" + future}, "commit", "--quiet", "-m", "Drop old.go")
	run(s.Data, nil, "clone", "--quiet", work, filepath.Join("repos", "api"))

	if _, err := st.PutBrain("remotes.yaml", []byte("acme/api:\n  project: acme\n"), "", "PC", "edit"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutBrain("projects/acme/old-file.md", []byte(oldNote), "", "PC", "edit"); err != nil {
		t.Fatal(err)
	}
	return s, state
}

func answer(t *testing.T, state string, v any) {
	t.Helper()
	data, _ := json.Marshal(v)
	if err := os.WriteFile(filepath.Join(state, "answer"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestKamarFindsANoteThatNoLongerHoldsAndProposesItsFix(t *testing.T) {
	s, state := keeper(t)
	ctx := context.Background()
	bc, err := s.CheckBrain(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(bc.Findings) != 1 || bc.Findings[0].Note != "projects/acme/old-file.md" || bc.Findings[0].Severity != "stale" || bc.Findings[0].Ref != "api/old.go" {
		t.Fatalf("the check found %+v, skipped %v", bc.Findings, bc.Skipped)
	}
	fixed := strings.Replace(oldNote, "The pager lives in api/old.go: touch it with care.", "The pager lived in api/old.go until it was dropped.", 1)
	answer(t, state, map[string]string{"verdict": "fixed", "note": fixed, "summary": "old.go se borró: lo cuento como historia."})
	p, looked, err := s.FixBrain(ctx, 5, "")
	if err != nil || looked != 1 || p.ID == "" {
		t.Fatalf("FixBrain = %+v, %d, %v", p, looked, err)
	}
	file, _ := s.Store.BrainFile("projects/acme/old-file.md")
	if it := p.Items[0]; it.Kind != store.ItemNote || it.Path != "projects/acme/old-file.md" || it.Note != fixed || it.Sha != file.Sha ||
		it.Task != "old.go se borró: lo cuento como historia." || !strings.Contains(p.Why, "revisó una nota") {
		t.Errorf("the card = %+v", p)
	}
	prompt, args := readFile(t, state, "prompt-1"), readFile(t, state, "args-1")
	if !strings.Contains(prompt, "[stale] api/old.go:") || !strings.Contains(prompt, "The history of old.go in api") ||
		!strings.Contains(prompt, "Drop old.go") || !strings.Contains(prompt, "The commit that deleted or moved it") || !strings.Contains(prompt, "in español") {
		t.Errorf("the agent was told:\n%s", prompt)
	}
	if !strings.Contains(args, "--tools\n\n") || !strings.Contains(args, "--json-schema") {
		t.Errorf("the agent ran with %s", args)
	}
	if _, looked, _ := s.FixBrain(ctx, 5, ""); looked != 0 {
		t.Error("an agent looked again at a note it had looked at as it is")
	}
	if got := s.BrainChecked().Fixes["projects/acme/old-file.md"]; got.Outcome != FixProposed || got.Proposal != p.ID {
		t.Errorf("the fix = %+v", got)
	}
	if _, err := s.Decide(ctx, p.ID, []int{1}, false); err != nil {
		t.Fatal(err)
	}
	if now, _ := s.Store.BrainFile("projects/acme/old-file.md"); string(now.Content) != fixed {
		t.Errorf("the approved fix was not written: %s", now.Content)
	}
}

func TestANoteThatHoldsIsMarkedVerifiedAndAFixNeverOverwritesALaterNote(t *testing.T) {
	s, state := keeper(t)
	ctx := context.Background()
	if _, err := s.CheckBrain(ctx); err != nil {
		t.Fatal(err)
	}
	answer(t, state, map[string]string{"verdict": "holds", "summary": "old.go pasó a otro sitio, pero la nota ya no depende de él."})
	p, _, err := s.FixBrain(ctx, 5, "projects/acme/old-file.md")
	if err != nil || len(p.Items) != 1 {
		t.Fatalf("FixBrain = %+v, %v", p, err)
	}
	today := s.local().Format("2006-01-02")
	if it := p.Items[0]; !strings.Contains(it.Note, "verified: "+today) || !strings.HasPrefix(it.Task, "Sigue siendo cierta: se marca verificada.") {
		t.Errorf("a note that holds = %+v", it)
	}
	file, _ := s.Store.BrainFile("projects/acme/old-file.md")
	if _, err := s.Store.PutBrain(file.Path, []byte(oldNote+"\nMore.\n"), file.Sha, "PC", "edit"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Decide(ctx, p.ID, []int{1}, false)
	if err != nil || !strings.Contains(got.Items[0].Outcome, "the note changed since") {
		t.Errorf("approving a fix of a note that changed since = %+v, %v", got.Items, err)
	}

	answer(t, state, map[string]string{"verdict": "unclear", "summary": "No sé si old.go volvió."})
	s.CheckBrain(ctx)
	if p, looked, err := s.FixBrain(ctx, 5, "projects/acme/old-file.md"); err != nil || looked != 1 || p.ID != "" {
		t.Errorf("an unclear fix = %+v, %d, %v", p, looked, err)
	}
	if fix := s.BrainChecked().Fixes["projects/acme/old-file.md"]; fix.Outcome != FixUnclear || fix.Why != "No sé si old.go volvió." {
		t.Errorf("the unclear fix = %+v", fix)
	}
	if _, _, err := s.FixBrain(ctx, 5, "me/none.md"); err != ErrNothingToFix {
		t.Errorf("fixing a note with nothing wrong = %v", err)
	}
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTheNotesCiteAClonesFilesByTheUsersFolderName(t *testing.T) {
	s, state := keeper(t)
	ctx := context.Background()
	remotes, _ := s.Store.BrainFile("remotes.yaml")
	if _, err := s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: acme\n  dir: backend\n"), remotes.Sha, "PC", "edit"); err != nil {
		t.Fatal(err)
	}
	f, _ := s.Store.BrainFile("projects/acme/old-file.md")
	cites := strings.Replace(strings.ReplaceAll(oldNote, "api/old.go", "backend/old.go"), "  - file:backend/old.go\n", "  - file:backend/old.go\n  - file:backend/plan.md\n", 1)
	if _, err := s.Store.PutBrain(f.Path, []byte(cites), f.Sha, "PC", "edit"); err != nil {
		t.Fatal(err)
	}
	bc, err := s.CheckBrain(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range bc.Findings {
		got = append(got, string(x.Severity)+" "+x.Ref)
	}
	if strings.Join(got, ", ") != "stale backend/old.go, review backend/plan.md" {
		t.Fatalf("the check found %v", got)
	}

	answer(t, state, map[string]string{"verdict": "unclear", "summary": "?"})
	if _, err := s.Store.PutBrain("projects/acme/plan.md", []byte(strings.NewReplacer("old-file", "plan", "file:api/old.go", "file:backend/gone.md",
		"The pager lives in api/old.go", "See backend/gone.md").Replace(oldNote)), "", "PC", "edit"); err != nil {
		t.Fatal(err)
	}
	s.CheckBrain(ctx)
	if _, looked, _ := s.FixBrain(ctx, 5, ""); looked != 1 {
		t.Errorf("on its own, an agent looked at %d notes, not only the one that contradicts what it cites", looked)
	}
}

func TestTheServersCheckPutsANoteThatConfusedATaskToReview(t *testing.T) {
	s, _ := keeper(t)
	if _, err := s.Store.PutBrain("projects/acme/pager.md", []byte("---\nname: pager\ndescription: The pager pages once\nkind: pitfall\n---\n\nOnce.\n"), "", "PC", "edit"); err != nil {
		t.Fatal(err)
	}
	task, err := s.Store.Add(store.Task{Source: "acme/api", Text: "Page", State: store.Queued})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.Start(task.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.Finish(task.ID, store.Done, []byte(`{"Received":{"block":["projects/acme/pager.md"]},`+
		`"Served":[{"path":"projects/acme/pager.md","verdict":"confused","why":"it pages twice now"}]}`), ""); err != nil {
		t.Fatal(err)
	}
	bc, err := s.CheckBrain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, f := range bc.Findings {
		if f.Note == "projects/acme/pager.md" {
			found = f.Severity == "review" && f.Ref == "confused" && strings.HasSuffix(f.Message, ": it pages twice now")
		}
	}
	if !found {
		t.Errorf("the check found %+v", bc.Findings)
	}
}
