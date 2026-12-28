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
	"github.com/17tayyy/kamar/internal/memory"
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

func TestATaskStartedFromAProposalSaysTheOtherWorkOnItsFiles(t *testing.T) {
	s, _ := setup(t)
	p, _ := s.Store.Propose(store.Proposal{Why: "w", Items: []store.Item{
		{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Fix internal/pager.go"},
		{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Split internal/pager.go"},
	}})
	got, err := s.Decide(context.Background(), p.ID, []int{1, 2}, true)
	if err != nil {
		t.Fatal(err)
	}
	first, second := got.Items[0], got.Items[1]
	if first.Outcome != "queued as task "+first.TaskID {
		t.Errorf("the first = %q", first.Outcome)
	}
	if want := "queued as task " + second.TaskID + "; other work touches the files it names: task " + first.TaskID + " (queued) Fix internal/pager.go: internal/pager.go"; second.Outcome != want {
		t.Errorf("the second = %q, want %q", second.Outcome, want)
	}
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
	got, err := s.Decide(store.WithStopper(context.Background(), store.Stop{By: store.StopByUser, Name: "phone"}), p.ID[:5], []int{1, 2, 3, 4, 6, 7}, true)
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
	if t7, _ := s.Store.Get(got.Items[6].TaskID); t7.Issue != "ENG-10" || t7.Text != "Make retries safe" {
		t.Errorf("a task for a Linear issue = %+v", t7)
	}
	if len(published) != 1 || published[0] != done.ID {
		t.Errorf("published = %v", published)
	}
	if stop, _ := s.Store.StopAsked(running.ID); !stop {
		t.Error("the running task was not asked to stop")
	}
	if r, _ := s.Store.Get(running.ID); r.Stopped == nil || r.Stopped.By != store.StopByUser || r.Stopped.Name != "phone" || r.Stopped.Proposal != p.ID || r.Stopped.Reason != "" {
		t.Errorf("the task stopped in the proposal keeps %+v", r.Stopped)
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

func TestATaskProposedForAnIssueOfKamarsOwnSaysItDoesNotNameIt(t *testing.T) {
	s, _ := setup(t)
	own, err := s.Store.AddOwnIssue(store.OwnIssue{Title: "x", Project: "api", Source: "/code/api"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, start := range []bool{true, false} {
		p, _ := s.Store.Propose(store.Proposal{Why: "w", Items: []store.Item{{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Fix the pager", Issue: own.Ref}}})
		got, err := s.Decide(t.Context(), p.ID, []int{1}, start)
		if err != nil {
			t.Fatal(err)
		}
		if task, err := s.Store.Get(got.Items[0].TaskID); err != nil || task.Issue != "" || !strings.Contains(got.Items[0].Outcome, "does not name "+own.Ref) {
			t.Errorf("started %v, the task is %+v, %v, and the outcome %q", start, task, err, got.Items[0].Outcome)
		}
	}
}

func TestWhatATaskLearnedWaitsForTheUser(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: "https://github.com/acme/api.git", Project: "acme"}},
		Strange: config.Strange{Language: "español"}})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte("---\nname: deploy\ndescription: Deploys on tags\nkind: decision\nscope: project:api\n---\n\nTags.\n"), "", "pc", "push")
	task, _ := s.Store.Add(store.Task{Source: "https://github.com/acme/api.git", Text: "Retry webhooks"})
	if notes := s.NotesFor(context.Background(), task).Text; !strings.Contains(notes, "Deploys on tags") {
		t.Errorf("the task's agents would not read the project's notes: %q", notes)
	}
	report := `{"Learned":[` +
		`{"name":"retry-budget","description":"Retries share one budget","kind":"pitfall","body":"No loops.","sources":["file:api/retry.go"]},` +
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

func lessons(t *testing.T, ls ...string) json.RawMessage {
	t.Helper()
	var parts []string
	for _, l := range ls {
		name, body, _ := strings.Cut(l, "=")
		parts = append(parts, fmt.Sprintf(`{"name":%q,"description":"About %s","kind":"pitfall","body":%q,"everywhere":true,"sources":["file:api/x.go"]}`, name, name, body))
	}
	return json.RawMessage(`{"Learned":[` + strings.Join(parts, ",") + `]}`)
}

func noteText(p store.Proposal) map[string]string {
	out := map[string]string{}
	for _, it := range p.Items {
		name, _ := NoteHead(it)
		out[name] = it.Note
	}
	return out
}

func TestATaskThatEndsTwiceLeavesOneProposal(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	task, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Retry webhooks"})
	s.Store.Finish(task.ID, store.Done, lessons(t, "retry-budget=First text.", "old-only=Only the first time."), "")
	s.Learned(ctx, task.ID)
	first, _ := s.Store.Proposals("", true, 10)
	if len(first) != 1 || first[0].Task != task.ID {
		t.Fatalf("first proposals: %+v", first)
	}

	s.Store.Finish(task.ID, store.Done, lessons(t, "retry-budget=Second text.", "new-only=Only on the next run."), "")
	s.Learned(ctx, task.ID)
	ps, _ := s.Store.Proposals("", true, 10)
	if len(ps) != 1 || ps[0].ID == first[0].ID || ps[0].Task != task.ID {
		t.Fatalf("pending after the second end: %+v", ps)
	}
	notes := noteText(ps[0])
	if len(notes) != 3 || !strings.Contains(notes["retry-budget"], "Second text.") || strings.Contains(notes["retry-budget"], "First text.") ||
		!strings.Contains(notes["old-only"], "Only the first time.") || !strings.Contains(notes["new-only"], "Only on the next run.") {
		t.Errorf("the notes of the proposal that waits: %+v", notes)
	}

	old, _ := s.Store.GetProposal(first[0].ID)
	if old.State != store.Superseded || old.State == store.Rejected || old.ReplacedBy != ps[0].ID || old.Decided.IsZero() {
		t.Errorf("the replaced proposal: %+v", old)
	}
	if _, err := s.Decide(ctx, old.ID, []int{1}, false); !errors.Is(err, store.ErrDecided) || !strings.Contains(err.Error(), "replaced by "+ps[0].ID) {
		t.Errorf("deciding the replaced proposal: %v", err)
	}

	if _, err := s.Decide(ctx, ps[0].ID, []int{1}, false); err != nil {
		t.Fatal(err)
	}
	s.Learned(ctx, task.ID)
	if again, _ := s.Store.Proposals("", true, 10); len(again) != 1 || len(again[0].Items) != 1 || noteText(again[0])["new-only"] == "" {
		t.Errorf("once decided, the task's next proposal stands alone, without the note now in the brain: %+v", again)
	}
}

func TestJoiningTheProposalsThatWait(t *testing.T) {
	s, _ := setup(t)
	s.Config = config.Fixed(config.Config{Strange: config.Strange{Language: "español"}})
	one, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "One"})
	two, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Two"})
	note := func(name, body string) store.Item {
		_, content, err := memory.Lesson{Name: name, Description: "About " + name, Kind: "pitfall", Body: body, Everywhere: true}.Note("")
		if err != nil {
			t.Fatal(err)
		}
		return store.Item{Kind: store.ItemNote, Shelf: "me", Note: string(content), Task: name + ": About " + name}
	}
	var made []store.Proposal
	for _, p := range []store.Proposal{
		{Why: "Lo que aprendió el trabajo " + one.ID + " (One), para guardarlo en tu cerebro.", Items: []store.Item{note("a", "A1."), note("b", "B1.")}},
		{Why: "What task " + one.ID + " (One) learned, to keep in your brain.", Items: []store.Item{note("a", "A2.")}},
		{Why: "Lo que aprendió el trabajo " + two.ID + " (Two), para guardarlo en tu cerebro.", Items: []store.Item{note("c", "C1.")}},
		{Why: "Lo que aprendió el trabajo " + one.ID + " (One), para guardarlo en tu cerebro.", Items: []store.Item{note("a", "A3."), note("d", "D3.")}},
		{Conversation: "chat", Why: "Lo que aprendió el trabajo " + one.ID + " (One)", Items: []store.Item{note("e", "E.")}},
	} {
		got, err := s.Store.Propose(p)
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, got)
	}
	decided, _ := s.Store.Propose(store.Proposal{Why: "What task " + one.ID + " (One) learned", Items: []store.Item{note("z", "Z.")}})
	s.Store.Decide(decided.ID, store.Rejected)

	n, err := s.JoinPending()
	if err != nil || n != 2 {
		t.Fatalf("joined %d, %v", n, err)
	}
	ps, _ := s.Store.Proposals("", true, 20)
	if len(ps) != 3 {
		t.Fatalf("pending: %+v", ps)
	}
	byID := map[string]store.Proposal{}
	for _, p := range ps {
		byID[p.ID] = p
	}
	newest, ok := byID[made[3].ID]
	if !ok || newest.Task != one.ID {
		t.Fatalf("the newest of the task does not wait: %+v", ps)
	}
	notes := noteText(newest)
	if len(notes) != 3 || !strings.Contains(notes["a"], "A3.") || !strings.Contains(notes["b"], "B1.") || !strings.Contains(notes["d"], "D3.") {
		t.Errorf("the joined notes: %+v", notes)
	}
	if p, ok := byID[made[2].ID]; !ok || p.Task != two.ID || len(p.Items) != 1 {
		t.Errorf("the only proposal of another task: %+v", ps)
	}
	if p, ok := byID[made[4].ID]; !ok || p.Task != "" {
		t.Errorf("a proposal of a conversation: %+v", ps)
	}
	for _, i := range []int{0, 1} {
		if p, _ := s.Store.GetProposal(made[i].ID); p.State != store.Superseded || p.ReplacedBy != made[3].ID {
			t.Errorf("proposal %d: %+v", i, p)
		}
	}
	if p, _ := s.Store.GetProposal(decided.ID); p.State != store.Rejected || p.Task != "" {
		t.Errorf("a decided proposal changed: %+v", p)
	}

	if n, err := s.JoinPending(); err != nil || n != 0 {
		t.Errorf("joining again: %d, %v", n, err)
	}
	again, _ := s.Store.Proposals("", true, 20)
	if len(again) != len(ps) {
		t.Fatalf("joining again changed the pending ones: %+v", again)
	}
	for _, p := range again {
		if b := byID[p.ID]; b.State != p.State || len(b.Items) != len(p.Items) || fmt.Sprint(noteText(b)) != fmt.Sprint(noteText(p)) {
			t.Errorf("joining again changed %s: %+v", p.ID, p)
		}
	}
}
