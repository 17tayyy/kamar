package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/address"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/agent/chattest"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/push"
	"github.com/17tayyy/kamar/internal/store"
)

// subscribed has the kit's device take notifications in Spanish from a push service the test reads.
func (k *kit) subscribed() *pushService {
	k.t.Helper()
	keys, err := push.LoadKeys(filepath.Join(k.t.TempDir(), "push.key"))
	if err != nil {
		k.t.Fatal(err)
	}
	ps := newPushService(k.t)
	k.s.PushKeys, k.s.PushClient = keys, ps.srv.Client()
	sub := `{"endpoint":"` + ps.srv.URL + `/d1","keys":{"p256dh":"` + devicePub + `","auth":"` + deviceAuth + `"},"lang":"es-ES"}`
	if code, body := k.do("POST", "/api/push/subscribe", sub); code != http.StatusCreated {
		k.t.Fatalf("subscribing: %d %s", code, body)
	}
	return ps
}

func (k *kit) listed(id string) chatItem {
	k.t.Helper()
	_, out := k.do("GET", "/api/chats", "")
	var all []chatItem
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		k.t.Fatalf("%v: %s", err, out)
	}
	for _, c := range all {
		if c.ID == id {
			return c
		}
	}
	k.t.Fatalf("conversation %s is not listed: %s", id, out)
	return chatItem{}
}

func waitingNotice(t *testing.T, ps *pushService) notice {
	t.Helper()
	var got []notice
	chattest.Eventually(t, "the notification", func() bool {
		got = append(got, ps.take()...)
		return len(got) > 0
	})
	if len(got) != 1 {
		t.Fatalf("notifications = %+v", got)
	}
	return got[0]
}

func TestAQuestionOfClaudesIsAskedAndAnsweredThroughKamar(t *testing.T) {
	for _, how := range []string{"option", "own words", "declined"} {
		t.Run(how, func(t *testing.T) {
			k := setup(t)
			k.pair()
			dir := k.chats()
			t.Setenv("HOME", t.TempDir())
			ps := k.subscribed()
			c := k.newChat(`{"where":"server","text":"QUESTION about the way"}`)
			evs := k.waitChat(c.ID, "the question", func(c store.ClaudeChat, _ []chat.Event) bool { return c.State == store.ChatWaiting })
			q := evs[len(evs)-1]
			if q.Kind != chat.Permission || q.Tool != chat.AskTool || q.Request != "q-1" {
				t.Fatalf("the question = %+v", q)
			}

			n := waitingNotice(t, ps)
			if n.Title != "Which way?" || n.Body != "QUESTION about the way\nRecomendada: Left" || n.URL != address.Board() || n.Kind != "chats" {
				t.Errorf("the notification = %+v", n)
			}
			item := k.listed(c.ID)
			if item.Asks == nil || item.Asks.Request != "q-1" || item.Asks.Permission == nil {
				t.Errorf("the list says it asks %+v", item.Asks)
			}
			if _, out := k.do("GET", "/api/chats?state=waiting", ""); !strings.Contains(out, `"id":"`+c.ID+`"`) {
				t.Errorf("the waiting ones = %s", out)
			}
			if keys := (inboxReads{Chats: k.s.chatsWaiting()}).keys(); !slices.Equal(keys, []string{"chat:" + c.ID + ":q-1"}) {
				t.Errorf("the summary counts %v", keys)
			}

			path := "/api/chats/" + c.ID + "/permissions/q-1"
			if code, _ := k.do("POST", path, `{"decision":"allow"}`); code != http.StatusBadRequest {
				t.Errorf("allowing a question = %d", code)
			}
			if code, _ := k.do("POST", path, `{"decision":"answer","answers":{"Which way?":"  "}}`); code != http.StatusBadRequest {
				t.Errorf("an empty answer = %d", code)
			}
			body := map[string]string{
				"option":    `{"decision":"answer","answers":{"Which way?":"Left (Recommended)"}}`,
				"own words": `{"decision":"answer","answers":{"Which way?":"Up the hill"}}`,
				"declined":  `{"decision":"deny"}`,
			}[how]
			if code, out := k.do("POST", path, body); code != http.StatusOK {
				t.Fatalf("answering = %d %s", code, out)
			}
			if code, _ := k.do("POST", path, body); code != http.StatusConflict {
				t.Errorf("answering twice = %d", code)
			}
			evs = k.waitChat(c.ID, "the turn's end", turns(1))
			said := map[string]string{"option": "Going Left (Recommended).", "own words": "Going Up the hill.", "declined": "Not asked then."}[how]
			if !slices.ContainsFunc(evs, func(e chat.Event) bool { return e.Kind == chat.Text && e.Text == said }) {
				t.Errorf("Claude did not say %q: %+v", said, evs)
			}
			i := slices.IndexFunc(evs, func(e chat.Event) bool { return e.Kind == chat.PermissionAnswer })
			if i < 0 || evs[i].Request != "q-1" || (how != "declined") != (evs[i].Decision == "answer" && len(evs[i].Answers) == 1) {
				t.Errorf("the answer kept = %+v", evs)
			}
			stdin := chattest.Read(t, dir, "stdin")
			if answered := strings.Contains(stdin, `"answers":{"Which way?":`) && strings.Contains(stdin, `"questions":[`); answered != (how != "declined") {
				t.Errorf("claude read:\n%s", stdin)
			}
			if _, out := k.do("GET", "/api/chats?state=waiting", ""); strings.TrimSpace(out) != "[]" {
				t.Errorf("the waiting ones after the answer = %s", out)
			}
			if item := k.listed(c.ID); item.Asks != nil || (inboxReads{Chats: k.s.chatsWaiting()}).keys() != nil {
				t.Errorf("still waits after the answer: %+v %v", item.Asks, (inboxReads{Chats: k.s.chatsWaiting()}).keys())
			}
		})
	}
}

// An answer Claude Code cannot be given leaves the question asked, for the user to answer again once it can.
func TestAQuestionWhoseAnswerCannotReachClaudeIsAskedStill(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	t.Setenv("HOME", t.TempDir())
	c := k.newChat(`{"where":"server","text":"QUESTION about the way"}`)
	k.waitChat(c.ID, "the question", func(c store.ClaudeChat, _ []chat.Event) bool { return c.State == store.ChatWaiting })

	host := k.s.chatHost()
	k.s.mu.Lock()
	k.s.chats = nil
	k.s.mu.Unlock()
	path := "/api/chats/" + c.ID + "/permissions/q-1"
	body := `{"decision":"answer","answers":{"Which way?":"Left (Recommended)"}}`
	if code, out := k.do("POST", path, body); code == http.StatusOK {
		t.Fatalf("answering with no Claude Code to read it = %d %s", code, out)
	}
	if got := k.chatState(c.ID); got.State != store.ChatWaiting {
		t.Errorf("after the failed answer the conversation is %s", got.State)
	}
	if item := k.listed(c.ID); item.Asks == nil || item.Asks.Request != "q-1" {
		t.Errorf("after the failed answer the list says it asks %+v", item.Asks)
	}
	if keys := (inboxReads{Chats: k.s.chatsWaiting()}).keys(); !slices.Equal(keys, []string{"chat:" + c.ID + ":q-1"}) {
		t.Errorf("after the failed answer the summary counts %v", keys)
	}

	k.s.mu.Lock()
	k.s.chats = host
	k.s.mu.Unlock()
	if code, out := k.do("POST", path, body); code != http.StatusOK {
		t.Fatalf("answering again = %d %s", code, out)
	}
	evs := k.waitChat(c.ID, "the turn's end", turns(1))
	if !slices.ContainsFunc(evs, func(e chat.Event) bool { return e.Kind == chat.Text && e.Text == "Going Left (Recommended)." }) {
		t.Errorf("Claude did not take the second answer: %+v", evs)
	}
	if item := k.listed(c.ID); item.Asks != nil {
		t.Errorf("still asks after the second answer: %+v", item.Asks)
	}
}

func TestAPermissionAskedTellsTheUserWhatItIsFor(t *testing.T) {
	k := setup(t)
	k.pair()
	k.chats()
	t.Setenv("HOME", t.TempDir())
	ps := k.subscribed()
	c := k.newChat(`{"where":"server","text":"ASK to make a file"}`)
	k.waitChat(c.ID, "the permission", func(c store.ClaudeChat, _ []chat.Event) bool { return c.State == store.ChatWaiting })
	n := waitingNotice(t, ps)
	if n.Title != "Claude te pide permiso · ASK to make a file" || n.Body != "Bash: touch made.txt" || n.URL != address.Board() {
		t.Errorf("the notification = %+v", n)
	}
	if item := k.listed(c.ID); item.Asks == nil || item.Asks.Tool != "Bash" {
		t.Errorf("the list says it asks %+v", item.Asks)
	}
	if code, _ := k.do("POST", "/api/chats/"+c.ID+"/permissions/p-1", `{"decision":"answer","answers":{"x":"y"}}`); code != http.StatusBadRequest {
		t.Errorf("answering a permission as a question = %d", code)
	}
	if code, out := k.do("POST", "/api/chats/"+c.ID+"/permissions/p-1", `{"decision":"deny","message":"use the other folder"}`); code != http.StatusOK {
		t.Fatalf("denying = %d %s", code, out)
	}
	k.waitChat(c.ID, "the turn's end", turns(1))
}

func TestAQuestionWithoutARecommendedOptionIsToldWithItsConversation(t *testing.T) {
	p := agent.PermissionAsked{ID: "q", Tool: chat.AskTool, Input: json.RawMessage(`{"questions":[{"question":"Which?","options":[{"label":"A"},{"label":"B"}]}]}`)}
	h := askedNews(store.ClaudeChat{ID: "c1", Title: "Tidy up"}, p)
	if h.group() != "chats" || !h.urgent() || h.Recommended != "" {
		t.Errorf("happening = %+v", h)
	}
	if n := h.notice("en"); n.Title != "Which?" || n.Body != "Tidy up" {
		t.Errorf("a question without a recommended option = %+v", n)
	}
}
