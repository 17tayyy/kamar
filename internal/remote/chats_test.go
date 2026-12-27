package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// call asks kamar's server at url something as the paired device of token.
func call(t *testing.T, url, token, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url+path, bytes.NewReader([]byte(body)))
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(data)
}

func TestAComputerRunsTheConversationsMeantForIt(t *testing.T) {
	s, st, url, token := server(t)
	s.Config = config.Fixed(config.Config{})
	d, err := st.DeviceByToken(token)
	if err != nil {
		t.Fatal(err)
	}
	st.SetMachine(d.ID, "desk", 2)
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.WriteFile(filepath.Join(home, "notes.md"), []byte("x"), 0o644)
	bin, dir := chattest.Claude(t)

	account := ""
	run := func() (stop func()) {
		folder := account
		c := &Chats{Client: Client{Server: url, Token: token}, Host: &chat.Host{Binary: bin, Data: t.TempDir(),
			Account: func() (string, error) { return folder, nil }}, Every: 10 * time.Millisecond}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			(&Listener{Client: c.Client, Chats: c, Wait: time.Second}).Run(ctx)
		}()
		return func() { cancel(); <-done }
	}
	stop := run()
	defer func() { stop() }()

	code, body := call(t, url, token, "POST", "/api/chats", `{"text":"LIST the files"}`)
	var c store.ClaudeChat
	if code != http.StatusCreated || json.Unmarshal([]byte(body), &c) != nil || c.Machine != "desk" {
		t.Fatalf("create = %d %s", code, body)
	}
	events := func() []chat.Event {
		_, body := call(t, url, token, "GET", "/api/chats/"+c.ID, "")
		var out struct{ Events []chat.Event }
		json.Unmarshal([]byte(body), &out)
		return out.Events
	}
	state := func() store.ClaudeChat {
		got, _ := st.GetChat(c.ID)
		return got
	}
	ended := func(n int) func() bool {
		return func() bool {
			ends := 0
			for _, e := range events() {
				if e.Kind == chat.TurnEnd {
					ends++
				}
			}
			return ends == n && state().State == store.ChatIdle
		}
	}
	chattest.Eventually(t, "the files listed", ended(1))
	evs := events()
	i := slices.IndexFunc(evs, func(e chat.Event) bool { return e.Kind == chat.ToolResult })
	if i < 0 || !strings.Contains(evs[i].Text, "notes.md") || evs[i-1].Tool != "Bash" {
		t.Fatalf("events = %+v", evs)
	}

	call(t, url, token, "POST", "/api/chats/"+c.ID+"/messages", `{"text":"ASK for it"}`)
	chattest.Eventually(t, "the permission", func() bool { return state().State == store.ChatWaiting })
	if code, body := call(t, url, token, "POST", "/api/chats/"+c.ID+"/permissions/p-1", `{"decision":"allow"}`); code != http.StatusOK {
		t.Fatalf("answer = %d %s", code, body)
	}
	chattest.Eventually(t, "the allowed turn", ended(2))
	if _, err := os.Stat(filepath.Join(home, "made.txt")); err != nil {
		t.Errorf("the permission allowed did not let it make the file: %v", err)
	}

	call(t, url, token, "POST", "/api/chats/"+c.ID+"/messages", `{"text":"SLOW now"}`)
	chattest.Eventually(t, "the slow turn", func() bool { return strings.Contains(chattest.Read(t, dir, "stdin"), "SLOW") })
	if code, body := call(t, url, token, "POST", "/api/chats/"+c.ID+"/interrupt", `{}`); code != http.StatusAccepted {
		t.Fatalf("interrupt = %d %s", code, body)
	}
	chattest.Eventually(t, "the stopped turn", ended(3))

	stop()
	chattest.Eventually(t, "the server to hear it ended", func() bool { return !state().Running })
	if runs := chattest.Runs(t, dir); len(runs) != 1 {
		t.Fatalf("claude ran %d times before the restart", len(runs))
	}
	if got := state().ClaudeConfig; got != "" {
		t.Errorf("with Claude Code's own configuration, the conversation names %q", got)
	}
	account = t.TempDir()
	stop = run()
	call(t, url, token, "POST", "/api/chats/"+c.ID+"/messages", `{"text":"hi again"}`)
	chattest.Eventually(t, "the turn after the restart", ended(4))
	if got := state().ClaudeConfig; got != account {
		t.Errorf("the conversation names the configuration %q, not the %q it runs with now", got, account)
	}
	runs := chattest.Runs(t, dir)
	if len(runs) != 2 || !slices.Contains(runs[1], "--resume") || runs[1][slices.Index(runs[1], "--resume")+1] != "s-new" {
		t.Errorf("after the restart claude ran with %v", runs)
	}
	if got := strings.TrimSpace(chattest.Read(t, dir, "pwd")); got != home {
		t.Errorf("ran in %s, not the home folder", got)
	}
	// A file attached reaches this computer with its message, in the conversation's folder of files here.
	call(t, url, token, "POST", "/api/chats/"+c.ID+"/messages", `{"text":"read it","files":[{"name":"todo.txt","type":"text/plain","data":"ZG8gaXQ="}]}`)
	chattest.Eventually(t, "the turn with a file", ended(5))
	stdin := chattest.Read(t, dir, "stdin")
	at := strings.Index(stdin, "todo.txt (text/plain")
	if at < 0 {
		t.Fatalf("claude was not told of the file:\n%s", stdin)
	}
	path := stdin[strings.LastIndex(stdin[:at], "- ")+2:at] + "todo.txt"
	if data, err := os.ReadFile(path); err != nil || string(data) != "do it" || !strings.Contains(path, filepath.Join("chat-files", c.ID)) {
		t.Errorf("%s = %q, %v", path, data, err)
	}
}

// What the server writes to a conversation that stopped here a moment before does not leave it answering for ever.
func TestAServerThatWritesToAConversationThatStoppedHearsIt(t *testing.T) {
	c, st, _, _, _, _ := deskWithShop(t)
	d, err := st.Machines()
	if err != nil || len(d) == 0 {
		t.Fatal(d, err)
	}
	got, err := st.AddChat(store.ClaudeChat{Machine: "desk", Device: d[0].Device})
	if err != nil {
		t.Fatal(err)
	}
	_ = st.SetChatRunning(got.ID, true)
	if _, err := st.SetChatState(got.ID, store.ChatAnswering); err != nil {
		t.Fatal(err)
	}
	c.Do(store.ChatCommand{Chat: got.ID, Kind: "write", Data: agent.UserLine("hi")})
	chattest.Eventually(t, "the server to hear it does not run", func() bool {
		is, _ := st.GetChat(got.ID)
		return !is.Running && is.State == store.ChatIdle
	})
}

// deskWithShop is a server whose repository shop is a folder of the user's, and the conversations of a computer, desk,
// connected to it, which run until the test ends with the claude in dir.
func deskWithShop(t *testing.T) (c *Chats, st *store.Store, url, token, dir, folder string) {
	t.Helper()
	s, st, url, token := server(t)
	folder = filepath.Join(t.TempDir(), "shop")
	for _, args := range [][]string{{"init", "-q", "-b", "main", folder}, {"-C", folder, "commit", "-q", "--allow-empty", "-m", "first"}} {
		if out, err := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: folder}}})
	d, err := st.DeviceByToken(token)
	if err != nil {
		t.Fatal(err)
	}
	st.SetMachine(d.ID, "desk", 2)
	bin, dir := chattest.Claude(t)
	c = &Chats{Client: Client{Server: url, Token: token}, Host: &chat.Host{Binary: bin, Data: t.TempDir()}, Every: 10 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		(&Listener{Client: c.Client, Chats: c, Wait: time.Second}).Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })
	return c, st, url, token, dir, folder
}

// worktreeGone waits for the worktree of the conversation id to go from the computer, and for git to be done with its
// repository, folder: its branch goes after its folder, and a test that ended in between would remove the repository
// under git.
func worktreeGone(t *testing.T, c *Chats, st *store.Store, id, folder string) {
	t.Helper()
	chattest.Eventually(t, "its worktree to go", func() bool {
		_, err := os.Stat(filepath.Join(c.Host.Data, "chats", id))
		got, gerr := st.GetChat(id)
		return os.IsNotExist(err) && gerr == nil && !got.Running
	})
	// Tidy runs once at a time for a conversation: this one waits for the one under way, and finds nothing to take.
	c.Host.Tidy(id, folder)
}

func TestAComputerTakesAwayTheWorktreeOfAnArchivedConversation(t *testing.T) {
	c, st, url, token, _, folder := deskWithShop(t)
	for _, changed := range []bool{true, false} {
		var made store.ClaudeChat
		chattest.Eventually(t, "the computer to say it takes worktrees", func() bool {
			code, body := call(t, url, token, "POST", "/api/chats", `{"where":"desk","repo":"shop","worktree":true,"text":"hi"}`)
			return code == http.StatusCreated && json.Unmarshal([]byte(body), &made) == nil
		})
		state := func() store.ClaudeChat {
			got, _ := st.GetChat(made.ID)
			return got
		}
		chattest.Eventually(t, "its turn", func() bool { got := state(); return got.Session != "" && got.State == store.ChatIdle })
		at := filepath.Join(c.Host.Data, "chats", made.ID)
		if changed {
			if err := os.WriteFile(filepath.Join(at, "draft.txt"), []byte("mine"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if code, body := call(t, url, token, "POST", "/api/chats/"+made.ID+"/archive", `{"archived":true}`); code != http.StatusOK {
			t.Fatalf("archive = %d %s", code, body)
		}
		if changed {
			chattest.Eventually(t, "what it holds", func() bool { return strings.Contains(string(state().WorktreeLeft), `"files":1`) })
			if _, err := os.Stat(filepath.Join(at, "draft.txt")); err != nil {
				t.Errorf("what it held went: %v", err)
			}
			continue
		}
		worktreeGone(t, c, st, made.ID, folder)
	}
}

func TestWhatTheUserSaysWhileAComputerEndsAnArchivedConversationGoesOnceItHas(t *testing.T) {
	c, st, url, token, dir, folder := deskWithShop(t)
	chattest.SlowToEnd(t, dir)
	var made store.ClaudeChat
	chattest.Eventually(t, "the computer to say it takes worktrees", func() bool {
		code, body := call(t, url, token, "POST", "/api/chats", `{"where":"desk","repo":"shop","worktree":true,"text":"hi"}`)
		return code == http.StatusCreated && json.Unmarshal([]byte(body), &made) == nil
	})
	state := func() store.ClaudeChat {
		got, _ := st.GetChat(made.ID)
		return got
	}
	chattest.Eventually(t, "its turn", func() bool { got := state(); return got.Session != "" && got.State == store.ChatIdle })
	if code, body := call(t, url, token, "POST", "/api/chats/"+made.ID+"/archive", `{"archived":true}`); code != http.StatusOK {
		t.Fatalf("archive = %d %s", code, body)
	}
	chattest.Eventually(t, "its Claude Code to be ending", func() bool { _, err := os.Stat(filepath.Join(dir, "ending")); return err == nil })
	if code, body := call(t, url, token, "POST", "/api/chats/"+made.ID+"/messages", `{"text":"go on then"}`); code != http.StatusAccepted {
		t.Fatalf("saying something while it ends = %d %s", code, body)
	}
	os.WriteFile(filepath.Join(dir, "end"), nil, 0o644)
	ends := func() int { evs, _ := st.ChatEventsOf(made.ID, chat.TurnEnd); return len(evs) }
	chattest.Eventually(t, "the turn of what was said", func() bool { return ends() == 2 })
	if evs, _ := st.ChatEventsOf(made.ID, chat.Notice); len(evs) != 0 || !strings.Contains(chattest.Read(t, dir, "stdin"), "go on then") {
		t.Errorf("its notices are %+v, and Claude Code read:\n%s", evs, chattest.Read(t, dir, "stdin"))
	}
	worktreeGone(t, c, st, made.ID, folder)
}
