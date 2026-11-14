package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

const fake = `#!/bin/sh
cat > /dev/null
echo '{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__kamar__status","input":{}}]}}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Nothing runs."}]}}'
echo '{"type":"result","subtype":"success","is_error":false,"num_turns":2,"session_id":"s-1","result":"Nothing runs."}'
`

type kit struct {
	t      *testing.T
	s      *Server
	url    string
	client *http.Client
	token  string
}

func setup(t *testing.T) *kit {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Repos: []config.Repo{{Source: "/code/api", Gates: []string{"go test ./..."}}}}
	data := t.TempDir()
	s := &Server{Store: st, Data: data, Tools: &mcp.Server{Store: st, Config: cfg},
		Strange: &strange.Strange{Store: st, Config: cfg, Data: data, Runner: agent.Runner{Binary: bin},
			MCP: func(string) (string, error) { return `{"mcpServers":{}}`, nil }}}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s.ctx = ctx
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &kit{t: t, s: s, url: srv.URL, client: srv.Client()}
}

func (k *kit) do(method, path, body string, headers ...string) (int, string) {
	k.t.Helper()
	req, _ := http.NewRequest(method, k.url+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if k.token != "" {
		req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := k.client.Do(req)
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(data)
}

func (k *kit) pair() {
	k.t.Helper()
	p, err := k.s.Store.StartPairing("test")
	if err != nil {
		k.t.Fatal(err)
	}
	k.s.Store.ApprovePairing(p.Code)
	token, err := k.s.Store.ClaimPairing(p.ID)
	if err != nil {
		k.t.Fatal(err)
	}
	k.token = token
}

func TestADevicePairsBeforeItReadsAnything(t *testing.T) {
	k := setup(t)
	if code, _ := k.do("GET", "/api/status", ""); code != http.StatusUnauthorized {
		t.Errorf("status before pairing = %d", code)
	}
	if code, _ := k.do("POST", "/api/pair", "name=x", "Content-Type", "application/x-www-form-urlencoded"); code != http.StatusUnsupportedMediaType {
		t.Errorf("a form post = %d", code)
	}
	code, body := k.do("POST", "/api/pair", `{"name":"Desktop"}`)
	var p struct{ ID, Code, Approve string }
	json.Unmarshal([]byte(body), &p)
	if code != http.StatusOK || p.ID == "" || p.Approve != "kamar pair "+p.Code {
		t.Fatalf("pair = %d %s", code, body)
	}
	if code, _ := k.do("GET", "/api/pair/"+p.ID, ""); code != http.StatusAccepted {
		t.Errorf("claiming before approval = %d", code)
	}
	if _, err := k.s.Store.ApprovePairing(p.Code); err != nil {
		t.Fatal(err)
	}
	res, err := k.client.Get(k.url + "/api/pair/" + p.ID)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	var token string
	for _, c := range res.Cookies() {
		if c.Name == cookie && c.HttpOnly && c.SameSite == http.SameSiteStrictMode {
			token = c.Value
		}
	}
	if res.StatusCode != http.StatusOK || token == "" {
		t.Fatalf("claiming = %d, cookies %v", res.StatusCode, res.Cookies())
	}
	k.token = token
	if code, body := k.do("GET", "/api/status", ""); code != http.StatusOK || !strings.Contains(body, `"running":[]`) {
		t.Errorf("status = %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/me", ""); code != http.StatusOK || !strings.Contains(body, `"name":"Desktop"`) {
		t.Errorf("me = %d %s", code, body)
	}
	if code, _ := k.do("POST", "/api/tasks", `{"repo":"api","task":"x"}`, "Origin", "http://evil.example"); code != http.StatusForbidden {
		t.Errorf("a request from another site = %d", code)
	}
	if code, _ := k.do("POST", "/api/unpair", `{}`); code != http.StatusOK {
		t.Errorf("unpair = %d", code)
	}
	if code, _ := k.do("GET", "/api/status", ""); code != http.StatusUnauthorized {
		t.Errorf("status after unpairing = %d", code)
	}
}

func TestTasksThroughTheAPI(t *testing.T) {
	k := setup(t)
	k.pair()
	code, body := k.do("POST", "/api/tasks", `{"repo":"api","task":"Fix the pager","pr":false}`)
	var added struct{ ID string }
	json.Unmarshal([]byte(body), &added)
	if code != http.StatusOK || added.ID == "" {
		t.Fatalf("add = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/tasks", `{"repo":"web","task":"x"}`); code != http.StatusBadRequest || !strings.Contains(body, "not one of kamar's") {
		t.Errorf("a task for another repository = %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/tasks?state=queued&limit=5", ""); code != http.StatusOK || !strings.Contains(body, added.ID) {
		t.Errorf("list = %d %s", code, body)
	}
	if code, _ := k.do("GET", "/api/tasks?limit=many", ""); code != http.StatusBadRequest {
		t.Errorf("a limit that is not a number = %d", code)
	}
	if code, _ := k.do("GET", "/api/tasks/zzzz", ""); code != http.StatusNotFound {
		t.Errorf("an unknown task = %d", code)
	}
	if code, body := k.do("GET", "/api/tasks/"+added.ID[:4], ""); code != http.StatusOK || !strings.Contains(body, `"asked":"Fix the pager"`) {
		t.Errorf("get = %d %s", code, body)
	}
	runs := filepath.Join(k.s.Data, "runs", added.ID)
	os.MkdirAll(runs, 0o700)
	os.WriteFile(filepath.Join(runs, "implement-1.jsonl"), []byte(`{"type":"system","subtype":"init"}
{"type":"assistant","message":{"content":[{"type":"text","text":"Reading."},{"type":"tool_use","name":"Bash","input":{"command":"go test ./...\nmore"}}]}}
`), 0o600)
	code, body = k.do("GET", "/api/tasks/"+added.ID+"/log", "")
	var log struct {
		Steps []step
	}
	json.Unmarshal([]byte(body), &log)
	if code != http.StatusOK || len(log.Steps) != 1 || log.Steps[0].Name != "implement-1" || len(log.Steps[0].Parts) != 2 ||
		log.Steps[0].Parts[1].Detail != "go test ./..." {
		t.Errorf("log = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/tasks/"+added.ID+"/cancel", `{}`); code != http.StatusOK || !strings.Contains(body, `"cancelled"`) {
		t.Errorf("cancel = %d %s", code, body)
	}
	if code, _ := k.do("GET", "/api/nothing", ""); code != http.StatusNotFound {
		t.Errorf("an unknown endpoint = %d", code)
	}
}

// listen reads the events of the stream until want returns true, or fails after a while.
func (k *kit) listen(want func(Event) bool) []Event {
	k.t.Helper()
	req, _ := http.NewRequest("GET", k.url+"/api/events", nil)
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := k.client.Do(req.WithContext(ctx))
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	var got []Event
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var e Event
		json.Unmarshal([]byte(data), &e)
		got = append(got, e)
		if want(e) {
			return got
		}
	}
	k.t.Fatalf("the stream ended before the event wanted: %+v", got)
	return nil
}

func TestTalkingWithStrangeAndDecidingThroughTheAPI(t *testing.T) {
	k := setup(t)
	k.pair()
	started := make(chan string, 1)
	go func() {
		time.Sleep(200 * time.Millisecond)
		_, body := k.do("POST", "/api/conversations", `{"text":"What is going on?"}`)
		var c conversationLine
		json.Unmarshal([]byte(body), &c)
		started <- c.ID
	}()
	events := k.listen(func(e Event) bool {
		d, _ := e.Data.(map[string]any)
		return e.Type == "turn" && d["state"] == "done"
	})
	id := <-started
	var kinds []string
	for _, e := range events {
		if d, ok := e.Data.(map[string]any); ok && e.Type == "strange" {
			if d["conversation"] != id {
				t.Errorf("an event of another conversation: %+v", e)
			}
			kinds = append(kinds, d["kind"].(string))
		}
	}
	if strings.Join(kinds, " ") != "tool text" || events[0].Type != "hello" {
		t.Errorf("events = %+v", events)
	}
	code, body := k.do("GET", "/api/conversations/"+id, "")
	if code != http.StatusOK || !strings.Contains(body, `"role":"user","text":"What is going on?"`) || !strings.Contains(body, `"role":"strange","text":"Nothing runs."`) {
		t.Errorf("conversation = %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/conversations", ""); code != http.StatusOK || !strings.Contains(body, id) {
		t.Errorf("conversations = %d %s", code, body)
	}

	p, _ := k.s.Store.Propose(store.Proposal{Conversation: id, Why: "w", Items: []store.Item{{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Fix it", PR: true}}})
	if code, body := k.do("GET", "/api/proposals", ""); code != http.StatusOK || !strings.Contains(body, p.ID) {
		t.Errorf("proposals = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/proposals/"+p.ID+"/decide", `{"keep":[1]}`); code != http.StatusOK || !strings.Contains(body, `"state":"approved"`) || !strings.Contains(body, "queued as task") {
		t.Errorf("decide = %d %s", code, body)
	}
	if code, _ := k.do("POST", "/api/proposals/"+p.ID+"/decide", `{"keep":[]}`); code != http.StatusConflict {
		t.Errorf("deciding twice = %d", code)
	}

	if code, body := k.do("GET", "/api/conversations/"+id, ""); !strings.Contains(body, `"tools":[{"kind":"tool","tool":"status"}]`) {
		t.Errorf("the tools Strange used were not kept: %d %s", code, body)
	}
	stopped := false
	k.s.busy = map[string]context.CancelFunc{id: func() { stopped = true }}
	if code, _ := k.do("POST", "/api/conversations/"+id+"/messages", `{"text":"And?"}`); code != http.StatusConflict {
		t.Errorf("a message while Strange answers = %d", code)
	}
	if code, _ := k.do("POST", "/api/conversations/"+id+"/stop", `{}`); code != http.StatusAccepted || !stopped {
		t.Errorf("stopping = %d, %v", code, stopped)
	}
	k.s.busy = nil
	if code, _ := k.do("POST", "/api/conversations/"+id+"/stop", `{}`); code != http.StatusConflict {
		t.Errorf("stopping when nothing runs = %d", code)
	}
	if code, body := k.do("POST", "/api/digests", `{"since":"7d"}`); code != http.StatusCreated || !strings.Contains(body, `"kind":"digest"`) {
		t.Errorf("digest = %d %s", code, body)
	}
	if code, _ := k.do("POST", "/api/digests", `{"since":"yesterday"}`); code != http.StatusBadRequest {
		t.Errorf("a digest since a time it cannot read = %d", code)
	}
	k.s.turns.Wait()
}

func TestClientsHearWhenSomethingChanges(t *testing.T) {
	k := setup(t)
	k.pair()
	go k.s.watch(k.s.ctx, 20*time.Millisecond)
	go func() {
		time.Sleep(200 * time.Millisecond)
		k.s.Store.Add(store.Task{Source: "/code/api", Text: "x"})
		k.s.Agent("a1", agent.Event{Type: "assistant", Raw: json.RawMessage(`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"/x/main.go"}}]}}`)})
	}()
	var changed bool
	var step map[string]any
	k.listen(func(e Event) bool {
		changed = changed || e.Type == "changed"
		if e.Type == "agent" {
			step = e.Data.(map[string]any)
		}
		return changed && step != nil
	})
	if step["task"] != "a1" || step["tool"] != "Read" || step["detail"] != "/x/main.go" {
		t.Errorf("the agent's event = %+v", step)
	}
}
