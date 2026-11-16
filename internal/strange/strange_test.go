package strange

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
		Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: "/code/api", Base: "main", Gates: []string{"test=go test ./..."}}}}),
		MCP:    func(c string) (string, error) { return `{"mcpServers":{"kamar":{"args":["` + c + `"]}}}`, nil }}
	return s, runs
}

func read(t *testing.T, runs, name string, n int) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(runs, fmt.Sprintf("%s.%d", name, n)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAConversationGoesOnInItsSession(t *testing.T) {
	s, runs := setup(t)
	c, err := s.Start("", "")
	if err != nil {
		t.Fatal(err)
	}
	var tools []string
	turn, err := s.Say(context.Background(), c.ID[:5], "What is going on?\nAnd why?", func(e agent.Event) {
		for _, p := range Parts(e) {
			if p.Tool != "" {
				tools = append(tools, p.Tool)
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if turn.Reply != "Looking.\n\nTwo tasks run." || turn.Conversation.Session != "sess-1" || turn.Conversation.Title != "What is going on?" {
		t.Errorf("turn = %+v", turn)
	}
	if len(tools) != 1 || tools[0] != "status" {
		t.Errorf("tools used = %v", tools)
	}
	args := read(t, runs, "args", 1)
	for _, want := range []string{"--system-prompt\nYou are Strange", "--tools\n\n", "--allowedTools\nmcp__kamar\n", `"args":["` + c.ID + `"]`, "--max-turns\n40\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("the first run's arguments lack %q:\n%s", want, args)
		}
	}
	if strings.Contains(args, "--resume") {
		t.Errorf("a new conversation resumed a session:\n%s", args)
	}
	if p := read(t, runs, "prompt", 1); !strings.HasPrefix(p, "<kamar>\nNow: ") || !strings.HasSuffix(p, "</kamar>\n\nWhat is going on?\nAnd why?") ||
		strings.Contains(p, "Since your last reply") {
		t.Errorf("the first prompt:\n%s", p)
	}
	if u, _, _ := s.Store.Usage(); u.FiveHour.Utilization != 0.4 {
		t.Errorf("the plan's usage was not kept: %+v", u)
	}
	s.note(c.ID, "Task a1b2c3d4 (Fix the pager) is done: https://github.com/acme/api/pull/9.")
	if _, err := s.Say(context.Background(), c.ID, "And now?", nil); err != nil {
		t.Fatal(err)
	}
	if args := read(t, runs, "args", 2); !strings.Contains(args, "--resume\nsess-1\n") {
		t.Errorf("the second run did not resume the session:\n%s", args)
	}
	if p := read(t, runs, "prompt", 2); !strings.Contains(p, "Since your last reply:\n- Task a1b2c3d4 (Fix the pager) is done") {
		t.Errorf("the second prompt lacks kamar's news:\n%s", p)
	}
	msgs, _ := s.Store.Messages(c.ID, 10)
	if len(msgs) < 2 || string(msgs[1].Tools) != `[{"tool":"status"}]` {
		t.Errorf("the tools of Strange's reply = %s", msgs[1].Tools)
	}
	var roles []string
	for _, m := range msgs {
		roles = append(roles, m.Role)
	}
	if strings.Join(roles, " ") != "user strange kamar user strange" {
		t.Errorf("the conversation = %v", roles)
	}
	if _, err := os.Stat(filepath.Join(s.Data, "runs", "strange", c.ID, "1.jsonl")); err != nil {
		t.Errorf("the run was not logged: %v", err)
	}
	if _, err := s.Say(context.Background(), c.ID, "  ", nil); err == nil {
		t.Error("an empty message was sent")
	}
}

func TestAttachedThingsAndTheModelOfAConversation(t *testing.T) {
	s, runs := setup(t)
	c, _ := s.Start("", "")
	s.Store.SetModel(c.ID, "sonnet", "low")
	attached := []Attached{{Kind: "pull", Ref: "acme/api#7", Title: "Retry webhooks", Text: `{"pull":"acme/api#7","state":"open"}`},
		{Kind: "linear", Ref: "ENG-4", Title: "Pager skips", Text: "ENG-4: the pager skips a page"}}
	if _, err := s.SayWith(context.Background(), c.ID, "How is this going?", attached, nil); err != nil {
		t.Fatal(err)
	}
	p := read(t, runs, "prompt", 1)
	for _, want := range []string{`<attached kind="pull" ref="acme/api#7" title="Retry webhooks">`, `{"pull":"acme/api#7","state":"open"}`, `<attached kind="linear" ref="ENG-4"`, "</kamar>\n\nHow is this going?"} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, p)
		}
	}
	if args := read(t, runs, "args", 1); !strings.Contains(args, "--model\nsonnet\n") || !strings.Contains(args, "--effort\nlow\n") {
		t.Errorf("the conversation's model was not used:\n%s", args)
	}
	msgs, _ := s.Store.Messages(c.ID, 5)
	if string(msgs[0].Context) != `[{"kind":"pull","ref":"acme/api#7","title":"Retry webhooks"},{"kind":"linear","ref":"ENG-4","title":"Pager skips"}]` || msgs[1].Model != "claude-opus-5-5" {
		t.Errorf("messages = %+v", msgs)
	}
	s.Config.Update(func(c *config.Config) error { c.Strange.Model = "opus"; return nil })
	d, _ := s.Start("", "")
	s.Say(context.Background(), d.ID, "And here?", nil)
	if args := read(t, runs, "args", 2); !strings.Contains(args, "--model\nopus\n") || strings.Contains(args, "--effort") {
		t.Errorf("kamar.yaml's model was not used:\n%s", args)
	}
}

func TestAGoneSessionStartsAgainWithTheHistory(t *testing.T) {
	s, runs := setup(t)
	c, _ := s.Start("Pager", "")
	s.Store.Say(c.ID, store.User, "Fix the pager?")
	s.Store.Say(c.ID, store.Strange, "Proposed it.")
	s.Store.SetSession(c.ID, "gone")
	turn, err := s.Say(context.Background(), c.ID, "How did it go?", nil)
	if err != nil {
		t.Fatal(err)
	}
	if turn.Conversation.Session != "sess-2" || turn.Reply == "" {
		t.Errorf("turn = %+v", turn)
	}
	p := read(t, runs, "prompt", 2)
	if !strings.Contains(p, "could not be resumed") || !strings.Contains(p, "[user] Fix the pager?\n[strange] Proposed it.\n") || strings.Contains(p, "[user] How did it go?") {
		t.Errorf("the prompt after the session was gone:\n%s", p)
	}
	if args := read(t, runs, "args", 2); strings.Contains(args, "--resume") {
		t.Errorf("it resumed again:\n%s", args)
	}
}

func TestOneTurnAtATimeInAConversation(t *testing.T) {
	s, _ := setup(t)
	c, _ := s.Start("", "")
	s.take(c.ID)
	if _, err := s.Say(context.Background(), c.ID, "hi", nil); !errors.Is(err, ErrBusy) {
		t.Errorf("a second turn at once = %v", err)
	}
}

func TestDecidingAProposal(t *testing.T) {
	s, _ := setup(t)
	c, _ := s.Start("", "")
	running, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Old run"})
	s.Store.Start(running.ID)
	done, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Done one"})
	var published []string
	s.Publish = func(_ context.Context, t store.Task) (github.Opened, error) {
		published = append(published, t.ID)
		return github.Opened{Number: 3, URL: "https://github.com/acme/api/pull/3"}, nil
	}
	p, _ := s.Store.Propose(store.Proposal{Conversation: c.ID, Why: "w", Items: []store.Item{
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
	other, _ := s.Store.Propose(store.Proposal{Conversation: c.ID, Why: "w", Items: []store.Item{{Kind: store.ItemStop, Target: running.ID}}})
	if got, err := s.Decide(context.Background(), other.ID, nil, true); err != nil || got.State != store.Rejected || got.Items[0].Kept {
		t.Errorf("rejecting = %+v, %v", got, err)
	}
	s.Store.Start(task.ID)
	s.Store.Finish(task.ID, store.Done, nil, "")
	s.Store.SetPR(task.ID, 9, "https://github.com/acme/api/pull/9")
	s.Finished(context.Background(), task.ID)
	s.Finished(context.Background(), done.ID)
	msgs, _ := s.Store.Messages(c.ID, 10)
	if len(msgs) != 3 {
		t.Fatalf("the conversation = %+v", msgs)
	}
	if m := msgs[0].Text; msgs[0].Role != store.Kamar || !strings.Contains(m, "approved your proposal "+p.ID) ||
		!strings.Contains(m, "item 1: queued as task "+task.ID) || !strings.Contains(m, "dropped item 5") {
		t.Errorf("the approval note = %q", m)
	}
	if !strings.Contains(msgs[1].Text, "rejected your proposal "+other.ID) {
		t.Errorf("the rejection note = %q", msgs[1].Text)
	}
	if want := "Task " + task.ID + " (Fix the pager) is done: https://github.com/acme/api/pull/9."; msgs[2].Text != want {
		t.Errorf("the ending note = %q, want %q", msgs[2].Text, want)
	}
}

func TestADigestTellsWhatHappened(t *testing.T) {
	s, runs := setup(t)
	since := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	var asked time.Time
	s.Facts = func(_ context.Context, from time.Time, _ string) (any, error) {
		asked = from
		return map[string]any{"tasks_ended": []string{"a1b2c3d4"}}, nil
	}
	s.Config.Update(func(c *config.Config) error { c.Strange.Language = "Spanish"; return nil })
	turn, err := s.Digest(context.Background(), "morning", "", since, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := turn.Conversation
	if c.Kind != store.Digest || c.Digest != "morning" || !strings.HasPrefix(c.Title, "Digest morning, ") || !asked.Equal(since) {
		t.Errorf("conversation = %+v, facts from %v", c, asked)
	}
	p := read(t, runs, "prompt", 1)
	for _, want := range []string{`{"tasks_ended":["a1b2c3d4"]}`, `the digest "morning" of the user's settings`, "\nA digest of everything since "} {
		if !strings.Contains(p, want) {
			t.Errorf("the digest's prompt lacks %q:\n%s", want, p)
		}
	}
	if !strings.HasSuffix(p, "</kamar>") {
		t.Errorf("a digest nobody asked for in words has words of the user's:\n%s", p)
	}
	if msgs, _ := s.Store.Messages(c.ID, 5); len(msgs) != 2 || msgs[0].Role != store.Kamar || msgs[1].Role != store.Strange {
		t.Errorf("the digest's conversation = %+v", msgs)
	}
	if args := read(t, runs, "args", 1); !strings.Contains(args, "Answer in Spanish, unless") {
		t.Errorf("the language was not given:\n%s", args)
	}
	if last, _ := s.Store.LastDigest("morning"); last.IsZero() {
		t.Error("the digest was not kept")
	}
	if _, err := s.Digest(context.Background(), "", "Solo producción, por favor", since, nil); err != nil {
		t.Fatal(err)
	}
	if p := read(t, runs, "prompt", 2); !strings.HasSuffix(p, "</kamar>\n\nSolo producción, por favor") || !strings.Contains(p, "the user asked for it now") {
		t.Errorf("a digest asked for in words:\n%s", p)
	}
	s.Facts = func(context.Context, time.Time, string) (any, error) { return nil, errors.New("the disk is gone") }
	turn, err = s.Digest(context.Background(), "", "Only production, please", since, nil)
	if err == nil || turn.Conversation.ID == "" {
		t.Fatalf("a digest without facts = %+v, %v", turn, err)
	}
	if msgs, _ := s.Store.Messages(turn.Conversation.ID, 5); len(msgs) != 1 || !strings.Contains(msgs[0].Text, "the disk is gone") {
		t.Errorf("why it failed = %+v", msgs)
	}
}

func TestWhenADigestIsDue(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	at := func(day, hour, min int) time.Time { return time.Date(2026, 11, day, hour, min, 0, 0, loc) }
	weekdays := config.Digest{Name: "morning", At: "09:00", Days: []string{"mon", "tue", "wed", "thu", "fri"}}
	friday, saturday, monday, tuesday := 13, 14, 16, 17
	for _, c := range []struct {
		name               string
		d                  config.Digest
		last, started, now time.Time
		due                bool
	}{
		{"its time came", weekdays, at(friday, 9, 0).Add(10 * time.Second), at(friday, 8, 0), at(monday, 9, 30), true},
		{"before its time", weekdays, at(friday, 9, 0).Add(10 * time.Second), at(friday, 8, 0), at(monday, 8, 59), false},
		{"not on a weekend", weekdays, at(friday, 9, 0).Add(10 * time.Second), at(friday, 8, 0), at(saturday, 10, 0), false},
		{"already made", weekdays, at(monday, 9, 0).Add(10 * time.Second), at(friday, 8, 0), at(monday, 15, 0), false},
		{"too late", weekdays, at(friday, 9, 0), at(friday, 8, 0), at(monday, 21, 30), false},
		{"started after it", weekdays, time.Time{}, at(monday, 9, 10), at(monday, 9, 30), false},
		{"the next one after starting", weekdays, time.Time{}, at(monday, 9, 10), at(tuesday, 9, 0), true},
		{"every day", config.Digest{At: "18:00"}, at(friday, 18, 0), at(friday, 8, 0), at(saturday, 18, 1), true},
		{"every 4h, not yet", config.Digest{Every: "4h"}, time.Time{}, at(monday, 9, 0), at(monday, 12, 59), false},
		{"every 4h", config.Digest{Every: "4h"}, time.Time{}, at(monday, 9, 0), at(monday, 13, 0), true},
		{"every 4h since the last", config.Digest{Every: "4h"}, at(monday, 11, 0), at(monday, 9, 0), at(monday, 13, 0), false},
	} {
		if got := Due(c.d, c.last, c.started, c.now); got != c.due {
			t.Errorf("%s: Due = %v", c.name, got)
		}
	}
	now := at(monday, 9, 0)
	if got := Window(weekdays, time.Time{}, now); !got.Equal(now.Add(-24 * time.Hour)) {
		t.Errorf("the first window = %v", got)
	}
	if got := Window(config.Digest{Every: "4h"}, time.Time{}, now); !got.Equal(now.Add(-4 * time.Hour)) {
		t.Errorf("the first window every 4h = %v", got)
	}
	if got := Window(weekdays, at(friday, 9, 0), now); !got.Equal(at(friday, 9, 0)) {
		t.Errorf("the window since the last = %v", got)
	}
	if got := Window(weekdays, now.AddDate(0, -1, 0), now); !got.Equal(now.AddDate(0, 0, -14)) {
		t.Errorf("a window a month long = %v", got)
	}
}

func TestDigestsComeOnTheirOwn(t *testing.T) {
	s, _ := setup(t)
	s.Facts = func(context.Context, time.Time, string) (any, error) { return map[string]any{}, nil }
	var calls atomic.Int32
	s.now = func() time.Time {
		if calls.Add(1) == 1 {
			return time.Now().Add(-16 * time.Minute)
		}
		return time.Now()
	}
	var said []string
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	farOff := time.Now().Add(12 * time.Hour).Format("15:04")
	s.Config.Update(func(c *config.Config) error {
		c.Digests = []config.Digest{{Name: "pulse", Every: "15m"}, {Name: "far off", At: farOff}}
		return nil
	})
	s.RunDigests(ctx, 50*time.Millisecond, func(line string) { said = append(said, line) })
	convs, _ := s.Store.Conversations(10)
	if len(convs) != 1 || convs[0].Digest != "pulse" {
		t.Fatalf("conversations = %+v", convs)
	}
	if len(said) != 1 || said[0] != "digest pulse is ready: kamar strange "+convs[0].ID {
		t.Errorf("said = %q", said)
	}
}

func TestStrangeKnowsTheUsersBrain(t *testing.T) {
	s, _ := setup(t)
	if got := s.system(store.Conversation{}); strings.Contains(got, "Your memory") {
		t.Error("Strange was told of a brain that holds nothing")
	}
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: "https://github.com/acme/api.git", Project: "acme"}}})
	s.Store.PutBrain("me/MEMORY.md", []byte("- [commits](commits.md) — Commits in English\n"), "", "pc", "push")
	s.Store.PutBrain("me/commits.md", []byte("---\nname: commits\ndescription: Commits in English\nkind: preference\nscope: global\n---\n\nAlways.\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/MEMORY.md", []byte("- [deploy](deploy.md) — How the API deploys\n"), "", "pc", "push")
	s.Store.PutBrain("projects/other/MEMORY.md", []byte("- [x](x.md) — Another project\n"), "", "pc", "push")
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	got := s.system(store.Conversation{Project: "acme"})
	for _, want := range []string{"Your memory is the user's brain", "Commits in English", "projects/api/MEMORY.md", "How the API deploys", "propose it as a note"} {
		if !strings.Contains(got, want) {
			t.Errorf("Strange's instructions lack %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Another project") {
		t.Error("a conversation about one project got another's notes")
	}
	if outside := s.system(store.Conversation{}); strings.Contains(outside, "How the API deploys") || !strings.Contains(outside, "Commits in English") {
		t.Errorf("outside a project: %s", outside)
	}
}

func TestStrangeInATerminal(t *testing.T) {
	s, _ := setup(t)
	app := s.system(store.Conversation{Kind: store.Chat})
	c, err := s.StartTerminal("PC", "")
	if err != nil {
		t.Fatal(err)
	}
	term := s.System(c)
	for _, got := range []string{app, term} {
		if strings.ContainsAny(got, "{}") {
			t.Errorf("a part of Strange's instructions was left unfilled:\n%s", got)
		}
	}
	if !strings.Contains(app, "conversations like this one") || !strings.Contains(app, "attach") {
		t.Errorf("in the app: %s", app)
	}
	if !strings.Contains(term, "in a terminal of their computer") || !strings.Contains(term, "waits for them in kamar's app") || strings.Contains(term, "attach") {
		t.Errorf("in a terminal: %s", term)
	}

	p, _ := s.Store.Propose(store.Proposal{Conversation: c.ID, Why: "w", Items: []store.Item{{Kind: store.ItemTask, Repo: "api", Task: "Fix it"}}})
	s.note(c.ID, "Task t-1 (Fix it) is done.")
	news, last, err := s.TerminalNews(c.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<kamar>", "Now: ", "Task t-1 (Fix it) is done.", "Your proposal " + p.ID + " still waits"} {
		if !strings.Contains(news, want) {
			t.Errorf("Strange did not hear %q: %s", want, news)
		}
	}
	again, _, _ := s.TerminalNews(c.ID, last)
	if strings.Contains(again, "is done") || !strings.Contains(again, "still waits") {
		t.Errorf("the next message: %s", again)
	}
}

func TestStrangeTellsTimesWhereTheUserIs(t *testing.T) {
	s, _ := setup(t)
	s.now = func() time.Time { return time.Date(2026, 11, 16, 17, 41, 0, 0, time.UTC) }
	s.Config = config.Fixed(config.Config{Strange: config.Strange{Zone: "Europe/Madrid"}})
	if got := s.prompt(nil, "", ""); !strings.Contains(got, "Now: Monday 2026-11-16 18:41 CET.") {
		t.Errorf("Strange heard the time as %q", got)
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

func TestStrangeHearsWhatATaskAsks(t *testing.T) {
	s, _ := setup(t)
	c, _ := s.Start("", "")
	p, _ := s.Store.Propose(store.Proposal{Conversation: c.ID, Why: "w", Items: []store.Item{{Kind: store.ItemTask, Task: "Add a flag"}}})
	task, _ := s.Store.Add(store.Task{Source: "/code/api", Text: "Add a flag", Proposal: p.ID})
	s.Store.Start(task.ID)
	s.Store.Finish(task.ID, store.Waiting, json.RawMessage(`{"Question":"A or B?"}`), "")
	s.Finished(context.Background(), task.ID)
	msgs, _ := s.Store.Messages(c.ID, 10)
	if want := "Task " + task.ID + " (Add a flag) asks the user, and waits for the answer: A or B?"; len(msgs) != 1 || msgs[0].Text != want {
		t.Errorf("the conversation = %+v, want %q", msgs, want)
	}
	if !strings.Contains(s.System(c), "answer_task") {
		t.Error("Strange is not told how to pass on the user's answer")
	}
	if sys := s.System(c); !strings.Contains(sys, "Delegate only work that is ready for an agent") || !strings.Contains(sys, "Done when") {
		t.Error("Strange is not told to delegate only work that is ready, written whole")
	}
}

// TestStrangeIsToldWhenItSaysItProposedWithoutACard: a reply that speaks of a card it never made gets a second run
// in the same session, telling it so, and the reply is the one that proposed.
func TestStrangeIsToldWhenItSaysItProposedWithoutACard(t *testing.T) {
	s, runs := setup(t)
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
dir=` + runs + `
n=$(( $(ls "$dir" | grep -c '^args') + 1 ))
printf '%s\n' "$@" > "$dir/args.$n"
cat > "$dir/prompt.$n"
case " $* " in *" --resume sess-1 "*)
	echo '{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__kamar__propose","input":{}},{"type":"text","text":"Ahora sí: te he propuesto la tarea."}]}}'
	echo '{"type":"result","subtype":"success","is_error":false,"num_turns":2,"session_id":"sess-1","result":"ok"}'
	exit 0;;
esac
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Te he propuesto una tarea; lo que supone sale en la tarjeta."}]}}'
echo '{"type":"result","subtype":"success","is_error":false,"num_turns":1,"session_id":"sess-1","result":"ok"}'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s.Runner.Binary = bin
	c, _ := s.Start("", "")
	turn, err := s.Say(context.Background(), c.ID, "Arregla el aviso de la sincronización", nil)
	if err != nil {
		t.Fatal(err)
	}
	if turn.Reply != "Ahora sí: te he propuesto la tarea." {
		t.Errorf("the reply = %q", turn.Reply)
	}
	if p := read(t, runs, "prompt", 2); !strings.Contains(p, "you did not call propose") {
		t.Errorf("Strange was told:\n%s", p)
	}
	if _, err := os.Stat(filepath.Join(s.Data, "runs", "strange", c.ID, "1.2.jsonl")); err != nil {
		t.Errorf("the second run's log: %v", err)
	}
	if _, err := s.Say(context.Background(), c.ID, "¿Qué tal va?", nil); err != nil {
		t.Fatal(err)
	}
	if n, _ := os.ReadDir(runs); len(n) != 6 {
		t.Errorf("a reply that proposed nothing and claimed nothing was run again: %d files", len(n))
	}
}
