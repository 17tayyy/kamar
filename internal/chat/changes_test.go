package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/repo"
)

// changed are what the turns of the conversation id changed, as its lines say, and where each line came among the ends of
// its turns.
func (hd *heard) changed(t *testing.T, id string) (all []TurnChanges, ends []int) {
	t.Helper()
	hd.mu.Lock()
	defer hd.mu.Unlock()
	n := 0
	for _, l := range hd.lines[id] {
		if strings.Contains(l, `"type":"result"`) {
			n++
		}
		if r := ReadLine([]byte(l)); r.Changes != nil {
			all, ends = append(all, *r.Changes), append(ends, n)
		}
	}
	return all, ends
}

// brief is each file with its status and lines, and + when it has its diff.
func brief(c *Changes) string {
	if c == nil {
		return "unknown"
	}
	var out []string
	for _, f := range c.Files {
		s := f.Path + " " + f.Status + " +" + strconv.Itoa(f.Additions) + "-" + strconv.Itoa(f.Deletions)
		if f.Patch == "" {
			s += " no diff"
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEachTurnSaysWhatItChangedInTheWorktree(t *testing.T) {
	h, hd, _ := newHost(t)
	folder := folderWithOrigin(t)
	if err := h.Start("a", Spec{Repo: folder, Worktree: true}); err != nil {
		t.Fatal(err)
	}
	dir := worktreeDir(h.Data, "a")
	turn := func(n int, text string) TurnChanges {
		t.Helper()
		if err := h.Write("a", agent.UserLine(text)); err != nil {
			t.Fatal(err)
		}
		chattest.Eventually(t, text, func() bool { return hd.count("a", `"type":"result"`) == n })
		all, ends := hd.changed(t, "a")
		if len(all) != n || ends[n-1] != n-1 {
			t.Fatalf("after %d turns it said what changed %d times, after the ends %v", n, len(all), ends)
		}
		return all[n-1]
	}
	c := turn(1, "DELEGATE it")
	if got := brief(c.Turn); got != "plan.txt added +1-0, sub.txt added +1-0" {
		t.Errorf("the first turn changed %s", got)
	}
	if c.Turn != nil && (c.Turn.Additions != 2 || !strings.Contains(c.Turn.Files[1].Patch, "+sub")) {
		t.Errorf("the first turn = %+v", c.Turn)
	}

	// What the user does between turns is not the next one's, and what was committed still is the conversation's.
	gitMust(t, dir, "add", "--all")
	gitMust(t, dir, "commit", "-q", "-m", "the first turn")
	write(t, filepath.Join(dir, "año nuevo.txt"), "mine\n")
	c = turn(2, "DELEGATE more")
	if got := brief(c.Turn); got != "plan.txt modified +1-0" {
		t.Errorf("the second turn changed %s", got)
	}
	if got := brief(c.Chat); got != "año nuevo.txt added +1-0, plan.txt added +2-0, sub.txt added +1-0" || c.Chat.Base != "main" {
		t.Errorf("the conversation changed %s over %s", got, c.Chat.Base)
	}
	c = turn(3, "hello")
	if c.Turn == nil || len(c.Turn.Files) != 0 || len(c.Chat.Files) != 3 {
		t.Errorf("a turn that changes nothing said %+v", c)
	}
	if out := gitMust(t, dir, "status", "--porcelain"); strings.Contains(out, "A ") {
		t.Errorf("looking at the worktree touched its index:\n%s", out)
	}
}

// What Claude Code left in the background changes the worktree between turns, and the turn it starts as that ends says so.
func TestATurnClaudeCodeStartsByItselfHasWhatChangedSinceTheOneBefore(t *testing.T) {
	h, hd, dir := newHost(t)
	if err := h.Start("a", Spec{Repo: folderWithOrigin(t), Worktree: true}); err != nil {
		t.Fatal(err)
	}
	_ = h.Write("a", agent.UserLine("BACKGROUND"))
	chattest.Eventually(t, "its first turn", func() bool { return hd.count("a", `"type":"result"`) == 1 })
	write(t, filepath.Join(worktreeDir(h.Data, "a"), "late.txt"), "late\n")
	write(t, filepath.Join(dir, "wake"), "")
	chattest.Eventually(t, "the turn it starts", func() bool { return hd.count("a", "Working") == 1 })
	_ = h.Write("a", agent.UserLine("go on"))
	chattest.Eventually(t, "its end", func() bool { return hd.count("a", `"type":"result"`) == 2 })
	all, _ := hd.changed(t, "a")
	if len(all) != 2 || brief(all[0].Turn) != "" || brief(all[1].Turn) != "late.txt added +1-0" {
		t.Errorf("its turns changed %+v", all)
	}
}

// The turn of what the user says while the conversation stops has what it changed too, in the Claude Code that starts.
func TestATurnSaidWhileItStopsSaysWhatItChanged(t *testing.T) {
	h, hd, _ := newHost(t)
	if err := h.Start("a", Spec{Repo: folderWithOrigin(t), Worktree: true, Idle: time.Hour}); err != nil {
		t.Fatal(err)
	}
	_ = h.Write("a", agent.UserLine("DELEGATE it"))
	chattest.Eventually(t, "its first turn", func() bool { return hd.count("a", `"type":"result"`) == 1 })
	// As the timer leaves it, with its Claude Code yet to end.
	h.mu.Lock()
	was := h.convs["a"]
	was.why = EndIdle
	h.mu.Unlock()
	write(t, filepath.Join(worktreeDir(h.Data, "a"), "mine.txt"), "mine\n")
	if err := h.Write("a", agent.UserLine("DELEGATE more")); err != nil {
		t.Fatal(err)
	}
	was.c.Close()
	chattest.Eventually(t, "the turn said while it stopped", func() bool { return hd.count("a", `"type":"result"`) == 2 })
	all, _ := hd.changed(t, "a")
	if len(all) != 2 || all[1].Turn.Unread || brief(all[1].Turn) != "plan.txt modified +1-0" {
		t.Errorf("its turns changed %+v", all)
	}
}

// What a subagent in the background changed before the user wrote again is of the turn that starts then: no other says it.
func TestATurnOfTheUsersHasWhatASubagentInTheBackgroundChangedBefore(t *testing.T) {
	h, hd, _ := newHost(t)
	if err := h.Start("a", Spec{Repo: folderWithOrigin(t), Worktree: true}); err != nil {
		t.Fatal(err)
	}
	for n, text := range []string{"hello", "APART please", "hello", "hello"} {
		write(t, filepath.Join(worktreeDir(h.Data, "a"), strconv.Itoa(n)+".txt"), "between turns\n")
		if err := h.Write("a", agent.UserLine(text)); err != nil {
			t.Fatal(err)
		}
		chattest.Eventually(t, text, func() bool { return hd.count("a", `"type":"result"`) == n+1 && !h.InTurn("a") })
	}
	all, _ := hd.changed(t, "a")
	var got []string
	for _, c := range all {
		got = append(got, brief(c.Turn))
	}
	if want := []string{"", "", "2.txt added +1-0", "3.txt added +1-0"}; !slices.Equal(got, want) {
		t.Errorf("its turns changed %q, want %q", got, want)
	}
}

// What is written while a message waits for a look at the worktree goes after it.
func TestWhatIsWrittenGoesInOrder(t *testing.T) {
	h, hd, dir := newHost(t)
	if err := h.Start("a", Spec{Repo: folderWithOrigin(t), Worktree: true}); err != nil {
		t.Fatal(err)
	}
	looking, open := chattest.GitGate(t, "add")
	said := make(chan error, 2)
	go func() { said <- h.Write("a", agent.UserLine("SLOW")) }()
	chattest.Eventually(t, "git to look at the worktree", looking)
	go func() { said <- h.Write("a", agent.InterruptLine("stop-1")) }()
	select {
	case err := <-said:
		t.Errorf("a line was written before the look ended: %v", err)
		said <- err
	case <-time.After(200 * time.Millisecond):
	}
	open()
	for range 2 {
		if err := <-said; err != nil {
			t.Error(err)
		}
	}
	chattest.Eventually(t, "the turn's end", func() bool { return hd.count("a", "error_during_execution") == 1 })
	if in := chattest.Read(t, dir, "stdin"); strings.Index(in, "SLOW") > strings.Index(in, "stop-1") {
		t.Errorf("it was told to stop before the message:\n%s", in)
	}
}

func TestATurnCutInTheMiddleSaysWhatItChanged(t *testing.T) {
	h, hd, dir := newHost(t)
	if err := h.Start("a", Spec{Repo: folderWithOrigin(t), Worktree: true}); err != nil {
		t.Fatal(err)
	}
	_ = h.Write("a", agent.UserLine("SLOW"))
	chattest.Eventually(t, "the turn", func() bool { return hd.count("a", "Working") == 1 })
	write(t, filepath.Join(worktreeDir(h.Data, "a"), "half.txt"), "half\n")
	pid, err := strconv.Atoi(strings.TrimSpace(chattest.Read(t, dir, "pids")))
	if err != nil {
		t.Fatal(err)
	}
	claude, _ := os.FindProcess(pid)
	_ = claude.Kill()
	chattest.Eventually(t, "its end", func() bool { _, ok := hd.end("a"); return ok })
	if all, _ := hd.changed(t, "a"); len(all) != 1 || brief(all[0].Turn) != "half.txt added +1-0" {
		t.Errorf("the turn cut changed %+v", all)
	}
}

func TestAConversationWithNoWorktreeOfItsOwnSaysNothingOfWhatItChanges(t *testing.T) {
	h, hd, _ := newHost(t)
	if err := h.Start("a", Spec{Repo: folderWithOrigin(t)}); err != nil {
		t.Fatal(err)
	}
	_ = h.Write("a", agent.UserLine("DELEGATE it"))
	chattest.Eventually(t, "its turn", func() bool { return hd.count("a", `"type":"result"`) == 1 })
	if all, _ := hd.changed(t, "a"); len(all) != 0 {
		t.Errorf("in the user's own folder it said %+v", all)
	}
}

// A turn that installs the dependencies of a repository that does not ignore them changes more than its thread can hold.
func TestATurnThatChangesTooMuchSaysHowMuchMore(t *testing.T) {
	h, hd, _ := newHost(t)
	if err := h.Start("a", Spec{Repo: folderWithOrigin(t), Worktree: true}); err != nil {
		t.Fatal(err)
	}
	dir := worktreeDir(h.Data, "a")
	_ = h.Write("a", agent.UserLine("SLOW"))
	chattest.Eventually(t, "the turn", func() bool { return hd.count("a", "Working") == 1 })
	if err := os.Mkdir(filepath.Join(dir, "deps"), 0o755); err != nil {
		t.Fatal(err)
	}
	for n := range 2*filesSaid + 1 {
		write(t, filepath.Join(dir, "deps", strconv.Itoa(n)+".js"), strings.Repeat("a line of some length\n", 500))
	}
	_ = h.Write("a", agent.UserLine("go on"))
	chattest.Eventually(t, "its end", func() bool { return hd.count("a", `"type":"result"`) == 1 })
	all, _ := hd.changed(t, "a")
	for _, c := range []*Changes{all[0].Turn, all[0].Chat} {
		if c.Unread || len(c.Files) != filesSaid || c.More != filesSaid+1 || c.Additions != 500*filesSaid {
			t.Errorf("it said %d files and %d more, with %d lines, unread %v", len(c.Files), c.More, c.Additions, c.Unread)
		}
	}
	for _, l := range hd.lines["a"] {
		if len(l) > 3*diffBytes {
			t.Errorf("a line of its takes %d bytes", len(l))
		}
	}
}

func TestATurnWhoseWorktreeCannotBeReadSaysSo(t *testing.T) {
	h, hd, _ := newHost(t)
	if err := h.Start("a", Spec{Repo: folderWithOrigin(t), Worktree: true}); err != nil {
		t.Fatal(err)
	}
	git := filepath.Join(worktreeDir(h.Data, "a"), ".git")
	link, err := os.ReadFile(git)
	if err != nil {
		t.Fatal(err)
	}
	turn := func(n int, text string) TurnChanges {
		t.Helper()
		_ = h.Write("a", agent.UserLine(text))
		chattest.Eventually(t, text, func() bool { return hd.count("a", `"type":"result"`) == n && !h.InTurn("a") })
		all, _ := hd.changed(t, "a")
		if len(all) != n {
			t.Fatalf("after %d turns it said what changed %d times", n, len(all))
		}
		return all[n-1]
	}
	write(t, git, "gitdir: nowhere\n")
	if c := turn(1, "hello"); !c.Turn.Unread || !c.Chat.Unread {
		t.Errorf("with its worktree out of reach it said %+v and %+v", c.Turn, c.Chat)
	}
	write(t, git, string(link))
	if c := turn(2, "DELEGATE it"); c.Turn.Unread || c.Chat.Unread || len(c.Turn.Files) != 2 {
		t.Errorf("with its worktree back it said %+v and %+v", c.Turn, c.Chat)
	}
}

func TestChangesWithoutDiffsKeepTheirLines(t *testing.T) {
	c := changesOf([]repo.Change{{Path: "a", Status: "added", Additions: 2, Patch: "@@"}})
	if got := c.WithoutDiffs(); got.Files[0].Patch != "" || got.Files[0].Additions != 2 || got.Additions != 2 || c.Files[0].Patch != "@@" {
		t.Errorf("%+v, from %+v", got, c)
	}
	if data, _ := json.Marshal(changesOf(nil)); !strings.Contains(string(data), `"files":[]`) {
		t.Errorf("no changes = %s", data)
	}
}
