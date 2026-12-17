package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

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

func TestChangesWithoutDiffsKeepTheirLines(t *testing.T) {
	c := changesOf([]repo.Change{{Path: "a", Status: "added", Additions: 2, Patch: "@@"}})
	if got := c.WithoutDiffs(); got.Files[0].Patch != "" || got.Files[0].Additions != 2 || got.Additions != 2 || c.Files[0].Patch != "@@" {
		t.Errorf("%+v, from %+v", got, c)
	}
	if data, _ := json.Marshal(changesOf(nil)); !strings.Contains(string(data), `"files":[]`) {
		t.Errorf("no changes = %s", data)
	}
}
