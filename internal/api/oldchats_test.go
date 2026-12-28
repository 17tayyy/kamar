package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// oldChats leaves in the store what the conversations of kamar's app and the marks of its inbox left before they went: a
// conversation that waits and runs, its page page0091, and everything of keys marked read and gone.
func (k *kit) oldChats(keys []string) {
	k.t.Helper()
	at := time.Now().UTC().Format(time.RFC3339)
	k.exec(`INSERT INTO chats (id, title, repo, permission, state, machine, running, created_at, updated_at) VALUES ('c1', 'The pager', ?, 'auto', 'waiting', 'desk', 1, ?, ?)`,
		listSource, at, at)
	k.exec(`INSERT INTO chat_events (chat, seq, kind, data, at) VALUES ('c1', 1, 'permission', '{"kind":"permission","request":"r1","permission":{}}', ?)`, at)
	k.exec(`INSERT INTO chat_queue (chat, text, created_at) VALUES ('c1', 'and one more', ?)`, at)
	k.exec(`INSERT INTO pages (id, title, task, chat, version, created_at, updated_at) VALUES ('page0091', 'The plan', '', 'c1', 1, ?, ?)`, at, at)
	for _, key := range keys {
		k.exec(`INSERT INTO inbox_marks (key, read, gone, at) VALUES (?, 1, 1, ?)`, key, at)
	}
}

func TestWhatTheConversationsLeftChangesNothingElse(t *testing.T) {
	k := setupLists(t)
	k.seedLists()
	k.exec(`DELETE FROM chats`)
	waiting := func() (keys []string) {
		for _, w := range k.board("").Waiting {
			keys = append(keys, w.Key)
		}
		return keys
	}
	board, frame, counted := waiting(), k.frame(), k.s.waitingCount(t.Context())
	if len(board) == 0 {
		t.Fatal("nothing waits on the board to hide")
	}
	k.oldChats(board)

	if got := waiting(); !slices.Equal(got, board) {
		t.Errorf("with old marks the board has %v, want %v", got, board)
	}
	if got := k.frame(); mustJSON(t, got) != mustJSON(t, frame) {
		t.Errorf("the frame is\n%s\nwant\n%s", mustJSON(t, got), mustJSON(t, frame))
	}
	if got := k.s.waitingCount(t.Context()); got != counted {
		t.Errorf("the summary counts %d, want %d", got, counted)
	}
	for _, path := range []string{"/api/status", "/api/tasks", "/api/machines", "/api/settings", "/api/pages", "/api/pages/page0091"} {
		if code, body := k.do("GET", path, ""); code != http.StatusOK {
			t.Errorf("%s = %d %s", path, code, body)
		}
	}
	for _, path := range []string{"/api/chats", "/api/chats/c1", "/api/inbox/marks"} {
		if code, _ := k.do("GET", path, ""); code != http.StatusNotFound {
			t.Errorf("%s = %d, want it gone", path, code)
		}
	}
	var left int
	if err := k.s.Store.DB().QueryRow(`SELECT (SELECT count(*) FROM chats) + (SELECT count(*) FROM chat_events) + (SELECT count(*) FROM chat_queue)`).Scan(&left); err != nil || left != 3 {
		t.Errorf("of the conversation there are %d rows left, %v", left, err)
	}
}

func TestACommentOnThePageOfAConversationIsKeptAndSaysNobodyGetsIt(t *testing.T) {
	k := setupLists(t)
	k.oldChats(nil)
	code, body := k.do("POST", "/api/pages/page0091/comments", `{"version":1,"text":"bigger"}`)
	if code != http.StatusCreated || !strings.Contains(body, "nobody receives the comment") {
		t.Errorf("commenting = %d %s", code, body)
	}
	if cs, err := k.s.Store.PageComments("page0091"); err != nil || len(cs) != 1 || cs[0].Text != "bigger" {
		t.Errorf("the comments = %+v, %v", cs, err)
	}
}

func TestAWorkerOfBeforeClosesItsConversationsAndStillGetsItsAccounts(t *testing.T) {
	k := setup(t)
	k.pair()
	desk := k.worker("desk", 1)
	now := time.Now()
	k.s.Now = func() time.Time { return now }
	poll := func(running string) (closes []chatClose, tasks string) {
		t.Helper()
		code, body := desk.do("POST", "/api/worker/chats/poll", fmt.Sprintf(`{"running":%s,"takes":["say","account","tasks"],"tasks_folder":""}`, running))
		var got struct {
			Commands []chatClose
			Tasks    string `json:"tasks_folder"`
		}
		if code != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil {
			t.Fatalf("poll = %d %s", code, body)
		}
		return got.Commands, got.Tasks
	}
	if got, _ := poll(`["c1","c2"]`); !slices.Equal(got, []chatClose{{"c1", "close"}, {"c2", "close"}}) {
		t.Errorf("a worker with two conversations open is told %+v", got)
	}
	if got, _ := poll(`["c1","c2"]`); len(got) != 0 {
		t.Errorf("while it closes them it is told again: %+v", got)
	}
	now = now.Add(closeAgain)
	if got, _ := poll(`["c2"]`); !slices.Equal(got, []chatClose{{"c2", "close"}}) {
		t.Errorf("with one still open it is told %+v", got)
	}
	desk.tell("~/.claude", signedIn("~/.claude", "me@example.com", nil), signedIn("~/.claude-work", "work@example.com", nil))
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "x", Machine: "desk"})
	if body := desk.claim("desk", 1, nil); !strings.Contains(body, task.ID) {
		t.Errorf("with a conversation of before open, its claim is %s", body)
	}
	for path, body := range map[string]string{"/api/machines/chats": `{"name":"desk","folder":"~/.claude-mine"}`, "/api/machines/accounts": `{"name":"desk","tasks":"~/.claude-work"}`} {
		if code, out := k.do("POST", path, body); code != http.StatusOK && code != http.StatusNoContent {
			t.Fatalf("%s = %d %s", path, code, out)
		}
	}
	if _, tasks := poll(`["c2"]`); tasks != "~/.claude-work" {
		t.Errorf("with a conversation open, its tasks go to %q", tasks)
	}
	if n := len(k.s.closing); n != 1 {
		t.Errorf("it keeps %d computers with something to close", n)
	}
	if poll(`[]`); len(k.s.closing) != 0 {
		t.Error("with its conversations closed, the computer is still kept")
	}
}
