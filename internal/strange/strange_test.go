package strange

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

// fake is a claude that keeps its arguments and prompt in dir, one file of each per run, and answers after looking
// at kamar's status; resuming the session "gone" fails as when Claude Code no longer has it.
const fake = `#!/bin/sh
dir=%q
n=$(( $(ls "$dir" | grep -c '^args') + 1 ))
printf '%%s\n' "$@" > "$dir/args.$n"
cat > "$dir/prompt.$n"
case " $* " in *" --resume gone "*)
	echo '{"type":"result","subtype":"error_during_execution","is_error":true,"num_turns":0,"session_id":"gone","result":""}'
	exit 1;;
esac
echo '{"type":"system","subtype":"init","model":"claude-opus-5-5"}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Looking."},{"type":"tool_use","name":"mcp__kamar__status","input":{}}]}}'
echo '{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.4,"resetsAt":4102444800}}}}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Two tasks run."}]}}'
echo '{"type":"result","subtype":"success","is_error":false,"num_turns":2,"session_id":"sess-'$n'","result":"Two tasks run."}'
`

func setup(t *testing.T) (*Strange, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	runs := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte(fmt.Sprintf(fake, runs)), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Strange{Store: st, Data: t.TempDir(), Runner: agent.Runner{Binary: bin},
		Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: "/code/api", Base: "main", Gates: []string{"test=go test ./..."}}}})}
	return s, runs
}

func TestDecidingAProposal(t *testing.T) {
	s, _ := setup(t)
	running, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Old run"})
	s.Store.Start(running.ID)
	done, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Done one"})
	var published []string
	s.Publish = func(_ context.Context, t store.Task) (github.Opened, error) {
		published = append(published, t.ID)
		return github.Opened{Number: 3, URL: "https://github.com/acme/api/pull/3"}, nil
	}
	p, _ := s.Store.Propose(store.Proposal{Why: "w", Items: []store.Item{
		{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Fix the pager", PR: true},
		{Kind: store.ItemTask, Repo: "acme/old", Source: "/code/old", Task: "Gone"},
		{Kind: store.ItemStop, Target: running.ID},
		{Kind: store.ItemPublish, Target: done.ID},
		{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Not this", Base: "next"},
		{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Fix the pager of ENG-9", Issue: "ENG-9"},
		{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Make retries safe", Issue: "ENG-10"},
	}})
	if _, err := s.Decide(context.Background(), p.ID, []int{1, 8}, true); err == nil || !strings.Contains(err.Error(), "items 1 to 7") {
		t.Errorf("deciding an item it has not: %v", err)
	}
	got, err := s.Decide(context.Background(), p.ID[:5], []int{1, 2, 3, 4, 6, 7}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != store.Approved || !got.Items[0].Kept || got.Items[4].Kept || got.Items[4].Outcome != "" {
		t.Fatalf("decided = %+v", got)
	}
	task, err := s.Store.Get(got.Items[0].TaskID)
	if err != nil || task.Proposal != p.ID || task.Base != "main" || !task.WantsPR || len(task.Gates) != 1 || task.Text != "Fix the pager" {
		t.Errorf("the queued task = %+v, %v", task, err)
	}
	for i, want := range []string{"queued as task " + task.ID, "no longer one of kamar's repositories", "stopping task " + running.ID, "opened https://github.com/acme/api/pull/3"} {
		if !strings.Contains(got.Items[i].Outcome, want) {
			t.Errorf("item %d: %q, want %q", i+1, got.Items[i].Outcome, want)
		}
	}
	if t6, _ := s.Store.Get(got.Items[5].TaskID); t6.Issue != "ENG-9" || t6.Text != "Fix the pager of ENG-9" {
		t.Errorf("a task for a Linear issue already named = %+v", t6)
	}
	if t7, _ := s.Store.Get(got.Items[6].TaskID); t7.Issue != "ENG-10" || t7.Text != "Make retries safe\n\nFixes ENG-10" {
		t.Errorf("a task for a Linear issue = %+v", t7)
	}
	if len(published) != 1 || published[0] != done.ID {
		t.Errorf("published = %v", published)
	}
	if stop, _ := s.Store.StopAsked(running.ID); !stop {
		t.Error("the running task was not asked to stop")
	}
	if kept, _ := s.Store.GetProposal(p.ID); !kept.Items[0].Kept || kept.Items[0].TaskID != task.ID {
		t.Errorf("what came of the items was not kept: %+v", kept.Items)
	}
	if _, err := s.Decide(context.Background(), p.ID, nil, true); !errors.Is(err, store.ErrDecided) {
		t.Errorf("deciding twice = %v", err)
	}
	other, _ := s.Store.Propose(store.Proposal{Why: "w", Items: []store.Item{{Kind: store.ItemStop, Target: running.ID}}})
	if got, err := s.Decide(context.Background(), other.ID, nil, true); err != nil || got.State != store.Rejected || got.Items[0].Kept {
		t.Errorf("rejecting = %+v, %v", got, err)
	}
}

func TestWhatATaskLearnedWaitsForTheUser(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: "https://github.com/acme/api.git", Project: "acme"}},
		Strange: config.Strange{Language: "español"}})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte("---\nname: deploy\ndescription: Deploys on tags\nkind: decision\nscope: project:api\n---\n\nTags.\n"), "", "pc", "push")
	task, _ := s.Store.Add(store.Task{Source: "https://github.com/acme/api.git", Text: "Retry webhooks"})
	if notes := s.NotesFor(context.Background(), task); !strings.Contains(notes, "Deploys on tags") {
		t.Errorf("the task's agents would not read the project's notes: %q", notes)
	}
	report := `{"Learned":[` +
		`{"name":"retry-budget","description":"Retries share one budget","kind":"pitfall","body":"No loops."},` +
		`{"name":"deploy","description":"Deploys on tags","kind":"decision","body":"Again."},` +
		`{"name":"no-mocks","description":"The user wants no mocks","kind":"preference","body":"Real services.","everywhere":true},` +
		`{"name":"bad","description":"x","kind":"gossip","body":"y"}]}`
	s.Store.Finish(task.ID, store.Done, json.RawMessage(report), "")
	s.Learned(context.Background(), task.ID)
	ps, _ := s.Store.Proposals("", true, 10)
	if len(ps) != 1 {
		t.Fatalf("proposals: %+v", ps)
	}
	p := ps[0]
	if p.Conversation != "" || !strings.Contains(p.Why, "Lo que aprendió el trabajo "+task.ID) || len(p.Items) != 2 {
		t.Fatalf("proposal: %+v", p)
	}
	if it := p.Items[0]; it.Kind != store.ItemNote || it.Shelf != "api" || !strings.Contains(it.Note, "scope: project:api") {
		t.Errorf("first: %+v", it)
	}
	if it := p.Items[1]; it.Shelf != "me" || !strings.Contains(it.Note, "scope: global") {
		t.Errorf("second: %+v", it)
	}
	if _, err := s.Decide(context.Background(), p.ID, []int{1}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.BrainFile("projects/api/retry-budget.md"); err != nil {
		t.Errorf("the approved note is not in the brain: %v", err)
	}

	quiet, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Nothing learned"})
	s.Store.Finish(quiet.ID, store.Done, json.RawMessage(`{"Learned":null}`), "")
	s.Learned(context.Background(), quiet.ID)
	if ps, _ := s.Store.Proposals("", true, 10); len(ps) != 0 {
		t.Errorf("a task that learned nothing proposed: %+v", ps)
	}
}
