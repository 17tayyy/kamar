package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestConversationsKeepTheirMessagesAndSession(t *testing.T) {
	s, _ := open(t)
	c, err := s.AddConversation(Conversation{Title: "Webhooks"})
	if err != nil || c.Kind != Chat || len(c.ID) != 8 {
		t.Fatalf("AddConversation = %+v, %v", c, err)
	}
	for _, m := range []struct{ role, text string }{{User, "What is going on?"}, {Strange, "Two tasks run."}, {Kamar, "Task a1 is done."}} {
		if _, err := s.Say(c.ID, m.role, m.text); err != nil {
			t.Fatal(err)
		}
	}
	msgs, err := s.Messages(c.ID, 2)
	if err != nil || len(msgs) != 2 || msgs[0].Seq != 2 || msgs[0].Role != Strange || msgs[1].Text != "Task a1 is done." {
		t.Fatalf("Messages = %+v, %v", msgs, err)
	}
	if err := s.SetSession(c.ID, "sess-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetModel(c.ID, "opus", "high"); err != nil {
		t.Fatal(err)
	}
	m, err := s.AddMessage(c.ID, Message{Role: User, Text: "This one", Context: []byte(`[{"kind":"pull","ref":"acme/api#7"}]`)})
	if err != nil {
		t.Fatal(err)
	}
	s.AddMessage(c.ID, Message{Role: Strange, Text: "Fine.", Model: "claude-opus-5-5"})
	if last, _ := s.Messages(c.ID, 2); string(last[0].Context) != `[{"kind":"pull","ref":"acme/api#7"}]` || last[0].Seq != m.Seq || last[1].Model != "claude-opus-5-5" {
		t.Errorf("messages with context and model = %+v", last)
	}
	if err := s.SetTitle(c.ID[:4], "x"); err == nil {
		t.Error("a title was set by the start of an id")
	}
	got, err := s.GetConversation(c.ID[:5])
	if err != nil || got.Session != "sess-1" || got.Title != "Webhooks" || got.Model != "opus" || got.Effort != "high" {
		t.Fatalf("GetConversation = %+v, %v", got, err)
	}
	if _, err := s.GetConversation("zz"); err == nil {
		t.Error("an unknown conversation was found")
	}
	if last, err := s.LastDigest(""); err != nil || !last.IsZero() {
		t.Errorf("LastDigest before any = %v, %v", last, err)
	}
	d, _ := s.AddConversation(Conversation{Kind: Digest, Digest: "morning"})
	if last, err := s.LastDigest("morning"); err != nil || !last.Equal(d.Created) {
		t.Errorf("LastDigest(morning) = %v, %v; want %v", last, err, d.Created)
	}
	if last, _ := s.LastDigest("pulse"); !last.IsZero() {
		t.Errorf("LastDigest(pulse) = %v", last)
	}
	if last, _ := s.LastDigest(""); last.IsZero() {
		t.Error("LastDigest of any name found none")
	}
	all, err := s.Conversations(10)
	if err != nil || len(all) != 2 {
		t.Errorf("Conversations = %+v, %v", all, err)
	}
}

func TestAProposalIsDecidedOnce(t *testing.T) {
	s, _ := open(t)
	c, _ := s.AddConversation(Conversation{})
	p, err := s.Propose(Proposal{Conversation: c.ID, Why: "The user asked for both.", Items: []Item{
		{Kind: ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Fix the pager", PR: true},
		{Kind: ItemStop, Target: "a1b2c3d4"},
	}})
	if err != nil || p.State != Pending {
		t.Fatalf("Propose = %+v, %v", p, err)
	}
	pending, err := s.Proposals(c.ID, true, 10)
	if err != nil || len(pending) != 1 || len(pending[0].Items) != 2 || pending[0].Items[0].Source != "/code/api" {
		t.Fatalf("Proposals = %+v, %v", pending, err)
	}
	if err := s.Decide(p.ID, Approved); err != nil {
		t.Fatal(err)
	}
	if err := s.Decide(p.ID, Rejected); !errors.Is(err, ErrDecided) {
		t.Errorf("a second decision = %v", err)
	}
	p.Items[0].Kept, p.Items[0].TaskID = true, "e5f6a7b8"
	if err := s.SetItems(p.ID, p.Items); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetProposal(p.ID[:6])
	if err != nil || got.State != Approved || got.Decided.IsZero() || !got.Items[0].Kept || got.Items[0].TaskID != "e5f6a7b8" || got.Items[1].Kept {
		t.Errorf("GetProposal = %+v, %v", got, err)
	}
	if pending, _ := s.Proposals("", true, 10); len(pending) != 0 {
		t.Errorf("still pending: %+v", pending)
	}
	task, _ := s.Add(Task{Source: "/code/api", Text: "Fix the pager", Proposal: p.ID})
	if got, _ := s.Get(task.ID); got.Proposal != p.ID {
		t.Errorf("the task's proposal = %q", got.Proposal)
	}
}

func TestMessagesNeedTheirConversation(t *testing.T) {
	s, _ := open(t)
	if _, err := s.Say("nope", User, "hi"); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Errorf("a message without a conversation: %v", err)
	}
}

func TestTheVersionChangesWithWhatClientsShow(t *testing.T) {
	s, _ := open(t)
	v0, err := s.Version()
	if err != nil {
		t.Fatal(err)
	}
	task, _ := s.Add(Task{Source: "/code/api", Text: "x"})
	v1, _ := s.Version()
	s.Start(task.ID)
	v2, _ := s.Version()
	c, _ := s.AddConversation(Conversation{})
	s.Say(c.ID, User, "hi")
	v3, _ := s.Version()
	if v0 == v1 || v1 == v2 || v2 == v3 {
		t.Errorf("versions = %q %q %q %q", v0, v1, v2, v3)
	}
	if again, _ := s.Version(); again != v3 {
		t.Errorf("the version changed with nothing new: %q, %q", v3, again)
	}
	// What the user says to a task's agent shows as on its way until the agent reads it.
	if _, err := s.SayToTask(task.ID, "In Spanish"); err != nil {
		t.Fatal(err)
	}
	v4, _ := s.Version()
	if texts, err := s.TakeMessages(task.ID); err != nil || len(texts) != 1 {
		t.Fatalf("TakeMessages = %v, %v", texts, err)
	}
	if v5, _ := s.Version(); v3 == v4 || v4 == v5 {
		t.Errorf("versions as the agent is told something and reads it = %q %q %q", v3, v4, v5)
	}
}

func TestConversationsPageSearchPinArchiveAndDelete(t *testing.T) {
	s, _ := open(t)
	var ids []string
	for i := range 5 {
		c, err := s.AddConversation(Conversation{Title: fmt.Sprintf("chat %d", i)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
		if _, err := s.Say(c.ID, User, fmt.Sprintf("about the pager %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	first, err := s.ConversationPage(ConversationQuery{Limit: 2})
	if err != nil || len(first) != 2 {
		t.Fatalf("first page = %d, %v", len(first), err)
	}
	last := first[len(first)-1]
	rest, _ := s.ConversationPage(ConversationQuery{Limit: 10, AfterUpdated: last.Updated, AfterID: last.ID})
	if len(rest) != 3 || slices.ContainsFunc(rest, func(c Conversation) bool { return c.ID == first[0].ID || c.ID == first[1].ID }) {
		t.Errorf("the next page = %d", len(rest))
	}
	if found, _ := s.ConversationPage(ConversationQuery{Words: "pager 3"}); len(found) != 1 || found[0].ID != ids[3] {
		t.Errorf("searching the messages found %d", len(found))
	}
	if err := s.SetPinned(ids[0], true); err != nil {
		t.Fatal(err)
	}
	if pinned, _ := s.ConversationPage(ConversationQuery{Pinned: true}); len(pinned) != 1 {
		t.Errorf("pinned = %d", len(pinned))
	}
	if others, _ := s.ConversationPage(ConversationQuery{}); len(others) != 4 {
		t.Errorf("the others = %d", len(others))
	}
	if err := s.SetArchived(ids[0], true); err != nil {
		t.Fatal(err)
	}
	if hidden, _ := s.ConversationPage(ConversationQuery{Archived: true}); len(hidden) != 1 || hidden[0].Pinned {
		t.Errorf("archived = %+v", hidden)
	}
	if err := s.DeleteConversation(ids[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetConversation(ids[1]); err == nil {
		t.Error("a deleted conversation is still there")
	}
	if msgs, _ := s.Messages(ids[1], 10); len(msgs) != 0 {
		t.Error("a deleted conversation's messages are still there")
	}
}

func TestATaskKeepsOneProposalWaiting(t *testing.T) {
	s, _ := open(t)
	note := []Item{{Kind: ItemNote, Shelf: "me", Note: "n"}}
	first, err := s.ReplacePending(Proposal{Task: "t1", Why: "w", Items: note}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReplacePending(Proposal{Task: "t1", Why: "w", Items: note}, nil); !errors.Is(err, ErrStale) {
		t.Errorf("a second proposal beside the one waiting: %v", err)
	}
	second, err := s.ReplacePending(Proposal{Task: "t1", Why: "w2", Items: note}, []string{first.ID})
	if err != nil {
		t.Fatal(err)
	}
	if ps, _ := s.PendingOf("t1"); len(ps) != 1 || ps[0].ID != second.ID || ps[0].Task != "t1" {
		t.Errorf("pending = %+v", ps)
	}
	if old, _ := s.GetProposal(first.ID); old.State != Superseded || old.ReplacedBy != second.ID {
		t.Errorf("the replaced one = %+v", old)
	}
	if err := s.Decide(first.ID, Rejected); !errors.Is(err, ErrDecided) {
		t.Errorf("rejecting a replaced proposal: %v", err)
	}
	s.Decide(second.ID, Approved)
	if _, err := s.ReplacePending(Proposal{Task: "t1", Why: "w3", Items: note}, []string{second.ID}); !errors.Is(err, ErrStale) {
		t.Errorf("replacing one decided meanwhile: %v", err)
	}
	if got, _ := s.GetProposal(second.ID); got.State != Approved {
		t.Errorf("a decided proposal was replaced: %+v", got)
	}
}

func TestTheVersionChangesWhenATaskOfTheBacklogIsEdited(t *testing.T) {
	s, _ := open(t)
	task, _ := s.Add(Task{Source: "/code/api", Text: "x", State: Backlog})
	before, _ := s.Version()
	if err := s.SetText(task.ID, "y"); err != nil {
		t.Fatal(err)
	}
	once, _ := s.Version()
	if err := s.SetText(task.ID, "z"); err != nil {
		t.Fatal(err)
	}
	twice, _ := s.Version()
	if before == once || once == twice {
		t.Errorf("versions after editing = %q %q %q", before, once, twice)
	}
}

func TestPruningTakesItemsOutOfWhatWaitsAndSupersedesWhatIsLeftEmpty(t *testing.T) {
	s, _ := open(t)
	note := func(p string) Item { return Item{Kind: ItemNote, Path: p, Note: "n"} }
	merge := []Item{note("a.md"), {Kind: ItemNote, Path: "b.md", Archive: true, After: "a.md"}, note("c.md")}
	mixed, _ := s.Propose(Proposal{Why: "merge", Items: merge})
	only, _ := s.Propose(Proposal{Why: "fix", Items: []Item{note("a.md")}})
	decided, _ := s.Propose(Proposal{Why: "old", Items: []Item{note("a.md")}})
	s.Decide(decided.ID, Rejected)
	before, _ := s.Version()
	if n, err := s.Prune(func(p Proposal, i int) (string, bool) { return "", p.ID == mixed.ID && p.Items[i].Path == "c.md" }); err != nil || n != 0 {
		t.Fatalf("Prune = %d, %v", n, err)
	}
	if after, _ := s.Version(); after == before {
		t.Error("the version did not change with what waits")
	}
	n, err := s.Prune(func(p Proposal, i int) (string, bool) { return "new", p.Items[i].Path == "a.md" })
	if err != nil || n != 2 {
		t.Fatalf("Prune = %d, %v", n, err)
	}
	if got, _ := s.GetProposal(mixed.ID); got.State != Superseded || got.ReplacedBy != "new" {
		t.Errorf("a proposal whose note goes takes the archive after it along = %+v", got)
	}
	if got, _ := s.GetProposal(only.ID); got.State != Superseded || got.State == Rejected || got.ReplacedBy != "new" || got.Decided.IsZero() {
		t.Errorf("a proposal left with none = %+v", got)
	}
	if got, _ := s.GetProposal(decided.ID); got.State != Rejected || len(got.Items) != 1 {
		t.Errorf("a decided proposal changed: %+v", got)
	}
}
