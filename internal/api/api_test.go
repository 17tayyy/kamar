package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/access"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/repo"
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
	cfg, err := config.Open(filepath.Join(t.TempDir(), "kamar", "kamar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "/code/api", Gates: []string{"go test ./..."}}}
		return nil
	})
	data := t.TempDir()
	s := &Server{Store: st, Data: data, Config: cfg, Tools: &mcp.Server{Store: st, Config: cfg},
		DeepgramKey: func() (string, error) { return "", errors.New("no deepgram key in tests") },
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
		if headers[i] == "Host" {
			req.Host = headers[i+1]
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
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
	code, body := k.do("POST", "/api/tasks", `{"repo":"api","task":"Fix the pager","pr":false,"start":true}`)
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
	return k.listenAt("/api/events", want)
}

func (k *kit) listenAt(path string, want func(Event) bool) []Event {
	k.t.Helper()
	req, _ := http.NewRequest("GET", k.url+path, nil)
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
	if code, body := k.do("POST", "/api/proposals/"+p.ID+"/decide", `{"keep":[1]}`); code != http.StatusOK || !strings.Contains(body, `"state":"approved"`) || !strings.Contains(body, "put in the backlog as task") {
		t.Errorf("decide = %d %s", code, body)
	}
	var made struct {
		Items []struct {
			TaskID string `json:"task_id"`
		}
	}
	_, decided := k.do("GET", "/api/proposals", "")
	if i := strings.Index(decided, `"task_id":"`); i >= 0 {
		json.Unmarshal([]byte(`{"items":[{"task_id":"`+decided[i+11:i+19]+`"}]}`), &made)
	}
	if len(made.Items) == 1 {
		id := made.Items[0].TaskID
		if task, _ := k.s.Store.Get(id); task.State != store.Backlog {
			t.Errorf("an approved task is %s, not in the backlog", task.State)
		}
		if code, body := k.do("POST", "/api/tasks/"+id+"/start", `{}`); code != http.StatusOK || !strings.Contains(body, `"state":"queued"`) {
			t.Errorf("starting it = %d %s", code, body)
		}
		if code, body := k.do("POST", "/api/tasks/"+id+"/start", `{}`); code == http.StatusOK {
			t.Errorf("starting it twice = %d %s", code, body)
		}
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

type stubSource struct{}

func (stubSource) List(_ context.Context, q string) ([]Candidate, error) {
	if q == "fail" {
		return nil, errors.New("linear is down")
	}
	return []Candidate{{Kind: "linear", Ref: "ENG-4", Title: "Pager skips"}}, nil
}

func (stubSource) Read(_ context.Context, ref string) (strange.Attached, error) {
	return strange.Attached{Title: "Pager skips", Text: "Linear issue " + ref + ": the pager skips a page"}, nil
}

func TestAttachingThingsAndChoosingTheModel(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Sources = map[string]Source{"linear": stubSource{}}
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Fix the pager\nwith detail"})
	k.s.Store.SaveRelease(store.Release{Repo: "acme/api", Name: "v1.2.0", At: time.Now()})

	code, body := k.do("GET", "/api/context?kind=all", "")
	var got struct {
		Kinds  []string
		Items  []Candidate
		Errors map[string]string
	}
	json.Unmarshal([]byte(body), &got)
	refs := map[string]bool{}
	for _, c := range got.Items {
		refs[c.Kind+":"+c.Ref] = true
	}
	if code != http.StatusOK || !refs["task:"+task.ID] || !refs["release:acme/api@v1.2.0"] || !refs["linear:ENG-4"] || strings.Join(got.Kinds, ",") != "pull,task,linear,release" {
		t.Errorf("context = %d %s", code, body)
	}
	if _, body := k.do("GET", "/api/context?kind=task&q=pager", ""); !strings.Contains(body, `"title":"Fix the pager"`) {
		t.Errorf("searching tasks = %s", body)
	}
	if _, body := k.do("GET", "/api/context?kind=task&q=nothing-like-it", ""); !strings.Contains(body, `"items":[]`) {
		t.Errorf("a search that matches nothing = %s", body)
	}
	if _, body := k.do("GET", "/api/context?kind=linear&q=fail", ""); !strings.Contains(body, `"linear":"linear is down"`) {
		t.Errorf("a source that fails = %s", body)
	}

	code, body = k.do("POST", "/api/conversations", `{"text":"How is this going?","model":"opus","effort":"high","context":[{"kind":"task","ref":"`+task.ID+`"},{"kind":"linear","ref":"ENG-4"}]}`)
	var c conversationLine
	json.Unmarshal([]byte(body), &c)
	if code != http.StatusCreated || c.Model != "opus" || c.Effort != "high" {
		t.Fatalf("start = %d %s", code, body)
	}
	k.s.turns.Wait()
	_, body = k.do("GET", "/api/conversations/"+c.ID, "")
	if !strings.Contains(body, `"context":[{"kind":"task","ref":"`+task.ID+`","title":"Fix the pager"},{"kind":"linear","ref":"ENG-4","title":"Pager skips"}]`) {
		t.Errorf("the attached things were not kept: %s", body)
	}
	if code, body := k.do("POST", "/api/conversations", `{"text":"x","context":[{"kind":"email","ref":"x"}]}`); code != http.StatusBadRequest || !strings.Contains(body, "cannot attach") {
		t.Errorf("attaching an unknown kind = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/conversations/"+c.ID+"/settings", `{"model":"haiku","effort":""}`); code != http.StatusOK || !strings.Contains(body, `"model":"haiku"`) {
		t.Errorf("settings = %d %s", code, body)
	}
	if code, _ := k.do("POST", "/api/conversations/"+c.ID+"/settings", `{"model":"gpt"}`); code != http.StatusBadRequest {
		t.Errorf("an unknown model = %d", code)
	}
	if conv, _ := k.s.Store.GetConversation(c.ID); conv.Model != "haiku" {
		t.Errorf("the model was not kept: %+v", conv)
	}
}

func TestBranchesToAttach(t *testing.T) {
	src := t.TempDir()
	git := gitIn(t, src)
	git("init", "--quiet", "--initial-branch=main")
	git("commit", "--quiet", "--allow-empty", "-m", "init")
	git("checkout", "--quiet", "-b", "retry")
	os.WriteFile(filepath.Join(src, "retry.go"), []byte("package x\n"), 0o644)
	git("add", ".")
	git("commit", "--quiet", "-m", "Retry webhooks")
	b := &Branches{Config: config.Fixed(config.Config{Repos: []config.Repo{{Source: src, Base: "main"}}}), Data: t.TempDir()}
	list, err := b.List(context.Background(), "retry")
	if err != nil || len(list) != 1 || list[0].Title != "retry" || !strings.HasSuffix(list[0].Ref, ":retry") {
		t.Fatalf("List = %+v, %v", list, err)
	}
	a, err := b.Read(context.Background(), list[0].Ref)
	if err != nil || !strings.Contains(a.Text, "Retry webhooks") || !strings.Contains(a.Text, "compared with main") || !strings.Contains(a.Text, "1 file changed") {
		t.Errorf("Read = %+v, %v", a, err)
	}
}

func gitIn(t *testing.T, src string) func(args ...string) {
	return func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func TestSettingsThroughTheAPI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	k := setup(t)
	k.pair()
	keyFile := filepath.Join(home, ".config", "kamar", "linear-token")
	k.s.Keys = map[string]Key{"linear": {
		File: func() (string, error) { return keyFile, nil },
		Who: func(_ context.Context, key string) (string, error) {
			if key != "lin_good" {
				return "", errors.New("unauthorized")
			}
			return "Ada", nil
		}}}

	code, body := k.do("GET", "/api/settings", "")
	var v settingsView
	json.Unmarshal([]byte(body), &v)
	if code != 200 || len(v.Repos) != 1 || !v.Repos[0].Missing || v.Keys["linear"].State != "missing" {
		t.Fatalf("settings: %d %s", code, body)
	}

	api := filepath.Join(home, "code", "api")
	os.MkdirAll(api, 0o755)
	git := gitIn(t, api)
	git("init", "--quiet", "--initial-branch=trunk")
	git("commit", "--quiet", "--allow-empty", "-m", "init")
	os.WriteFile(filepath.Join(api, "go.mod"), []byte("module x\n"), 0o644)
	os.MkdirAll(filepath.Join(home, "notes"), 0o755)

	code, body = k.do("GET", "/api/settings/found", "")
	if code != 200 || !strings.Contains(body, `"shown":"~/code/api"`) || strings.Contains(body, "notes") {
		t.Errorf("found: %d %s", code, body)
	}
	if code, body = k.do("POST", "/api/settings/repos", `{"sources":["~/notes"]}`); code != 400 || !strings.Contains(body, "not a git checkout") {
		t.Errorf("adding a folder that is no checkout: %d %s", code, body)
	}
	code, body = k.do("POST", "/api/settings/repos", `{"sources":["~/code/api", "https://github.com/acme/web"]}`)
	json.Unmarshal([]byte(body), &v)
	if code != 200 || len(v.Repos) != 3 || v.Repos[1].Shown != "~/code/api" || !v.Repos[1].Local || v.Repos[1].Branch != "trunk" ||
		!slices.Contains(v.Repos[1].Suggest, "test=go test ./...") || v.Repos[2].GitHub != "acme/web" {
		t.Fatalf("adding: %d %s", code, body)
	}
	if got := k.s.Tools.Config.Get().Repos; len(got) != 3 {
		t.Errorf("the tools still see %d repositories", len(got))
	}
	code, body = k.do("POST", "/api/settings/repos/update", `{"source":"`+api+`","base":" main ","gates":["test=go test ./...",""],"linear":{"team":"ENG"}}`)
	json.Unmarshal([]byte(body), &v)
	if code != 200 || v.Repos[1].Base != "main" || len(v.Repos[1].Gates) != 1 || v.Repos[1].Linear.Team != "ENG" || len(v.Repos[1].Suggest) != 1 {
		t.Errorf("updating: %d %s", code, body)
	}
	yaml, _ := os.ReadFile(k.s.Config.Path())
	if !strings.Contains(string(yaml), "source: ~/code/api") || !strings.Contains(string(yaml), "team: ENG") {
		t.Errorf("kamar.yaml =\n%s", yaml)
	}
	if code, body = k.do("POST", "/api/settings/repos/remove", `{"source":"/code/api"}`); code != 200 || strings.Contains(body, `"source":"/code/api"`) {
		t.Errorf("removing: %d %s", code, body)
	}

	if code, body = k.do("POST", "/api/settings", `{"strange":{"model":"gpt"}}`); code != 400 {
		t.Errorf("a model kamar does not know: %d %s", code, body)
	}
	if code, body = k.do("POST", "/api/settings", `{"digests":[{"name":"pulse","every":"5m"}]}`); code != 400 || !strings.Contains(body, "15m") {
		t.Errorf("a digest too often: %d %s", code, body)
	}
	code, body = k.do("POST", "/api/settings", `{"strange":{"model":"opus","effort":"high","language":"Spanish"},"digests":[{"name":"morning","at":"09:00","days":["mon"]}]}`)
	json.Unmarshal([]byte(body), &v)
	if code != 200 || v.Strange.Model != "opus" || len(v.Digests) != 1 || k.s.Strange.Config.Get().Strange.Language != "Spanish" {
		t.Errorf("saving: %d %s", code, body)
	}
	if _, body = k.do("GET", "/api/me", ""); !strings.Contains(body, `"model":"opus"`) {
		t.Errorf("me: %s", body)
	}

	if code, body = k.do("POST", "/api/settings/keys", `{"name":"linear","key":"lin_bad"}`); code != 400 || !strings.Contains(body, "did not work") {
		t.Errorf("a key that does not work: %d %s", code, body)
	}
	if _, err := os.Stat(keyFile); err == nil {
		t.Error("a key that does not work was kept")
	}
	code, body = k.do("POST", "/api/settings/keys", `{"name":"linear","key":"lin_good"}`)
	if code != 200 || !strings.Contains(body, `"linear":{"state":"saved","who":"Ada"}`) || strings.Contains(body, "lin_good") {
		t.Errorf("saving a key: %d %s", code, body)
	}
	if info, err := os.Stat(keyFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the key file: %v, %v", info, err)
	}
	if code, body = k.do("POST", "/api/settings/keys", `{"name":"linear","remove":true}`); code != 200 || !strings.Contains(body, `"linear":{"state":"missing"}`) {
		t.Errorf("forgetting a key: %d %s", code, body)
	}

	code, body = k.do("GET", "/api/devices", "")
	if code != 200 || !strings.Contains(body, `"this":true`) {
		t.Errorf("devices: %d %s", code, body)
	}
}

func TestTranscribingWhatTheUserSays(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("POST", "/api/transcribe", "audio", "Content-Type", "audio/webm"); code != 503 || !strings.Contains(body, `"code":"voice_off"`) {
		t.Errorf("without voice settings nor a computer that transcribes: %d %s", code, body)
	}
	whisper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		data, _ := io.ReadAll(f)
		w.Write([]byte(`{"text":"heard ` + string(data) + ` in ` + r.FormValue("language") + `"}`))
	}))
	defer whisper.Close()
	if code, body := k.do("POST", "/api/settings", `{"voice":{"url":"`+whisper.URL+`","language":"es","send":true}}`); code != 200 {
		t.Fatalf("voice settings: %d %s", code, body)
	}
	if _, body := k.do("GET", "/api/me", ""); !strings.Contains(body, `"voice":{"ready":true,"send":true}`) {
		t.Errorf("me: %s", body)
	}
	if code, body := k.do("POST", "/api/transcribe", "audio"); code != 415 {
		t.Errorf("a recording sent as JSON: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/transcribe", "hola", "Content-Type", "audio/webm;codecs=opus", "Origin", "https://evil.example"); code != 403 {
		t.Errorf("a recording from another site: %d %s", code, body)
	}
	code, body := k.do("POST", "/api/transcribe", "hola", "Content-Type", "audio/webm;codecs=opus")
	if code != 200 || !strings.Contains(body, `"text":"heard hola in es"`) {
		t.Errorf("transcribing: %d %s", code, body)
	}
}

func TestProjectsThroughTheAPI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	k := setup(t)
	k.pair()
	for _, dir := range []string{"Intake/api", "Intake/web", "kamar"} {
		os.MkdirAll(filepath.Join(home, dir), 0o755)
		gitIn(t, filepath.Join(home, dir))("init", "--quiet")
	}
	code, body := k.do("POST", "/api/settings/repos", `{"sources":["~/Intake/api","~/Intake/web","~/kamar"]}`)
	var v settingsView
	json.Unmarshal([]byte(body), &v)
	names := []string{}
	for _, p := range v.Projects {
		names = append(names, p.Name+":"+strings.Join(p.Repos, ","))
	}
	if code != 200 || strings.Join(names, " ") != "api:api Intake:api,web kamar:kamar" {
		t.Fatalf("projects after adding: %d %v", code, names)
	}
	if code, body = k.do("POST", "/api/conversations", `{"text":"How is it going?","project":"Intake"}`); code != 201 {
		t.Fatalf("a conversation in a project: %d %s", code, body)
	}
	if code, body = k.do("POST", "/api/conversations", `{"text":"x","project":"Nope"}`); code != 400 {
		t.Errorf("a conversation in a project kamar does not have: %d %s", code, body)
	}
	if code, body = k.do("POST", "/api/settings/projects", `{"name":"Intake","author":"Ada"}`); code != 400 {
		t.Errorf("an author without an email: %d %s", code, body)
	}
	code, body = k.do("POST", "/api/settings/projects", `{"name":"Intake","rename":"Work","author":"Ada Lovelace <ada@work.example>"}`)
	json.Unmarshal([]byte(body), &v)
	if code != 200 || v.Projects[1].Name != "Work" || v.Projects[1].Author != "Ada Lovelace <ada@work.example>" || len(v.Projects[1].Repos) != 2 {
		t.Fatalf("renaming: %d %s", code, body)
	}
	convs, _ := k.s.Store.Conversations(10)
	if len(convs) == 0 || convs[0].Project != "Work" {
		t.Errorf("the conversation did not move: %+v", convs)
	}
	if code, body = k.do("POST", "/api/settings/projects", `{"name":"Work","rename":"kamar"}`); code != 400 {
		t.Errorf("renaming onto another project: %d %s", code, body)
	}
	code, body = k.do("POST", "/api/settings/repos/update", `{"source":"`+filepath.Join(home, "kamar")+`","project":"Work"}`)
	json.Unmarshal([]byte(body), &v)
	if code != 200 || len(v.Projects) != 2 || len(v.Projects[1].Repos) != 3 {
		t.Errorf("moving a repository: %d %s", code, body)
	}
}

func TestThroughAProxyOnThisMachine(t *testing.T) {
	k := setup(t)
	k.pair()
	const host = "box.tail1234.ts.net"
	if code, body := k.do("POST", "/api/presence", `{"visible":true}`, "Origin", "https://"+host); code != 403 {
		t.Errorf("from another site: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/presence", `{"visible":true}`, "Origin", "https://"+host, "X-Forwarded-Host", host,
		"X-Forwarded-Proto", "https"); code != 200 {
		t.Errorf("through tailscale serve: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/presence", `{"visible":true}`, "Origin", "https://evil.example", "X-Forwarded-Host", host); code != 403 {
		t.Errorf("another site through the proxy: %d %s", code, body)
	}
}

func TestThroughACloudflareTunnel(t *testing.T) {
	k := setup(t)
	const host = "kamar.example.org"
	tunnel := []string{"Host", host, "X-Forwarded-Proto", "https", "Cf-Ray", "8f00-MAD"}
	p, err := k.s.Store.StartPairing("phone")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.s.Store.ApprovePairing(p.Code); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", k.url+"/api/pair/"+p.ID, nil)
	req.Host = host
	req.Header.Set("X-Forwarded-Proto", "https")
	res, err := k.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if c := res.Cookies(); len(c) != 1 || !c[0].Secure || !c[0].HttpOnly || c[0].SameSite != http.SameSiteStrictMode {
		t.Errorf("the device's cookie through the tunnel: %+v", c)
	}
	k.token = res.Cookies()[0].Value
	if code, body := k.do("POST", "/api/presence", `{"visible":true}`, append([]string{"Origin", "https://" + host}, tunnel...)...); code != 200 {
		t.Errorf("kamar's own page through the tunnel: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/presence", `{"visible":true}`, append([]string{"Origin", "https://evil.example"}, tunnel...)...); code != 403 {
		t.Errorf("another site through the tunnel: %d %s", code, body)
	}

	k.s.Access = &access.Verifier{Team: "team.invalid", AUD: "aud"}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- k.s.ServeListener(ctx, ln) }()
	defer func() { cancel(); <-done }()
	for _, path := range []string{"/api/status", "/api/pair", "/", "/sw.js"} {
		res, err := http.Get("http://" + ln.Addr().String() + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 403 || !strings.Contains(string(body), "only through Cloudflare Access") {
			t.Errorf("%s without Access: %d %s", path, res.StatusCode, body)
		}
	}
}

func TestChoosingRepositoriesOnGitHub(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	k := setup(t)
	k.pair()
	k.s.Config.Update(func(c *config.Config) error { c.Repos = nil; return nil })
	if code, body := k.do("GET", "/api/settings/found", ""); code != 200 || !strings.Contains(body, `"github":{"state":"none"}`) {
		t.Errorf("without a token: %d %s", code, body)
	}

	web := filepath.Join(home, "code", "web")
	os.MkdirAll(web, 0o755)
	git := gitIn(t, web)
	git("init", "--quiet")
	git("commit", "--quiet", "--allow-empty", "-m", "init")
	git("remote", "add", "origin", "https://github.com/acme/web.git")
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			w.Write([]byte(`{"login":"Me"}`))
		case "/user/repos":
			w.Write([]byte(`[{"name":"web","owner":{"login":"acme"},"pushed_at":"2026-11-15T10:00:00Z"},
				{"name":"api","owner":{"login":"acme"},"private":true,"description":"The API","pushed_at":"2026-11-14T10:00:00Z"},
				{"name":"ardiq","owner":{"login":"me"},"pushed_at":"2026-11-13T10:00:00Z"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	tokenFile := filepath.Join(home, "github-token")
	os.WriteFile(tokenFile, []byte("ghp_test\n"), 0o600)
	k.s.Keys = map[string]Key{"github": {File: func() (string, error) { return tokenFile, nil },
		Who: func(context.Context, string) (string, error) { return "Me", nil }}}
	k.s.GitHubAPI = gh.URL

	code, body := k.do("GET", "/api/settings/found", "")
	var found struct {
		Repos  []foundView       `json:"repos"`
		GitHub map[string]string `json:"github"`
	}
	json.Unmarshal([]byte(body), &found)
	if code != 200 || found.GitHub["state"] != "ok" || len(found.Repos) != 3 {
		t.Fatalf("found: %d %s", code, body)
	}
	if r := found.Repos; r[0].Kind != "folder" || r[0].GitHub != "acme/web" || r[1].Kind != "github" || r[1].Source != "https://github.com/acme/api.git" ||
		!r[1].Private || r[1].About != "The API" || r[2].Shown != "me/ardiq" {
		t.Errorf("found: %+v", r)
	}

	code, body = k.do("POST", "/api/settings/repos", `{"sources":["https://github.com/acme/api.git","https://github.com/me/ardiq.git"]}`)
	var v settingsView
	json.Unmarshal([]byte(body), &v)
	if code != 200 || len(v.Repos) != 2 || v.Repos[0].Project != "acme" || v.Repos[1].Project != "ardiq" || v.Repos[0].Shown != "acme/api" {
		t.Fatalf("adding from GitHub: %d %s", code, body)
	}
	if _, body := k.do("GET", "/api/settings/found", ""); !strings.Contains(body, `"shown":"acme/api","name":"api","kind":"github","github":"acme/api","private":true,"about":"The API","last":"2026-11-14T10:00:00Z","added":true`) {
		t.Errorf("found after adding: %s", body)
	}

	clone := repo.CloneDir(k.s.Data, "https://github.com/acme/api.git")
	os.MkdirAll(clone, 0o755)
	cg := gitIn(t, clone)
	cg("init", "--quiet", "--initial-branch=develop")
	os.WriteFile(filepath.Join(clone, "go.mod"), []byte("module x\n"), 0o644)
	cg("add", ".")
	cg("commit", "--quiet", "-m", "init")
	_, body = k.do("GET", "/api/settings", "")
	json.Unmarshal([]byte(body), &v)
	if v.Repos[0].Branch != "develop" || !slices.Contains(v.Repos[0].Suggest, "test=go test ./...") || v.Repos[0].Local {
		t.Errorf("a repository on GitHub once cloned: %+v", v.Repos[0])
	}
}

func TestAskingForABrief(t *testing.T) {
	k := setup(t)
	k.pair()
	woken := 0
	k.s.WakeWatcher = func() { woken++ }
	k.s.Store.SavePull(store.Pull{Repo: "acme/web", Pull: github.Pull{Number: 4, Title: "Typo", State: "open", HeadSHA: "abc123"}})
	k.s.Store.SetVisibility("acme/web", true)
	if _, body := k.do("GET", "/api/pulls/acme/web/4", ""); !strings.Contains(body, `"brief_status":"ask"`) {
		t.Errorf("a pull request of a public repository: %s", body)
	}
	if code, body := k.do("POST", "/api/pulls/acme/web/4/brief", "{}"); code != 202 || woken != 1 {
		t.Fatalf("asking: %d %s, woken %d", code, body, woken)
	}
	if _, body := k.do("GET", "/api/pulls/acme/web/4", ""); !strings.Contains(body, `"brief_status":"none","brief_asked":true`) {
		t.Errorf("once asked: %s", body)
	}
	if code, _ := k.do("POST", "/api/pulls/acme/web/9/brief", "{}"); code != 404 {
		t.Errorf("a pull request kamar does not follow: %d", code)
	}
}

func TestADesktopAppOnlyWhenBuiltWithIt(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("GET", "/api/app/windows", ""); code != 404 || !strings.Contains(body, "without the desktop app") {
		t.Errorf("a kamar built without the app: %d %s", code, body)
	}
	k.token = ""
	if code, _ := k.do("GET", "/api/app/windows/download", ""); code != 401 {
		t.Errorf("an unpaired device downloading the app: %d", code)
	}
}

func TestAPairedDeviceConnectsItsComputer(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, _ := k.do("POST", "/api/machines/connect", `{"name":"bad/name"}`); code != 400 {
		t.Errorf("a name with a slash: %d", code)
	}
	code, body := k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var got struct{ Token, Device string }
	json.Unmarshal([]byte(body), &got)
	if code != 200 || !strings.HasPrefix(got.Token, "kamar_") {
		t.Fatalf("connecting: %d %s", code, body)
	}
	app := k.token
	k.token = got.Token
	if code, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":2}`); code != 200 {
		t.Fatalf("the computer asking for work with its token: %d %s", code, body)
	}
	k.token = app
	code, body = k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	json.Unmarshal([]byte(body), &got)
	if code != 200 {
		t.Fatal(body)
	}
	if devices, _ := k.s.Store.Devices(); len(devices) != 2 {
		t.Errorf("connecting the computer again kept its old token: %+v", devices)
	}
	k.token = ""
	if code, _ := k.do("POST", "/api/machines/connect", `{"name":"desk"}`); code != 401 {
		t.Errorf("an unpaired device connecting a computer: %d", code)
	}
}

func TestATokenForEachOwner(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	k := setup(t)
	k.pair()
	k.s.Config.Update(func(c *config.Config) error { c.Repos = nil; return nil })
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/user":
			w.Write([]byte(`{"login":"me"}`))
		case r.URL.Path == "/user/repos" && r.Header.Get("Authorization") == "Bearer ghp_mine":
			w.Write([]byte(`[{"name":"ardiq","owner":{"login":"me"}}]`))
		case r.URL.Path == "/user/repos" && r.Header.Get("Authorization") == "Bearer ghp_work":
			w.Write([]byte(`[{"name":"api","owner":{"login":"Intake"},"private":true},{"name":"ardiq","owner":{"login":"me"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	mine, _ := github.TokenFile()
	os.MkdirAll(filepath.Dir(mine), 0o700)
	os.WriteFile(mine, []byte("ghp_mine\n"), 0o600)
	k.s.Keys = map[string]Key{"github": {File: github.TokenFile, Who: func(_ context.Context, key string) (string, error) {
		if !strings.HasPrefix(key, "ghp_") {
			return "", errors.New("bad")
		}
		return "me", nil
	}}}
	k.s.GitHubAPI = gh.URL

	if code, body := k.do("POST", "/api/settings/keys", `{"name":"github:../etc","key":"ghp_work"}`); code != 404 {
		t.Errorf("a key for an owner that is not one: %d %s", code, body)
	}
	code, body := k.do("POST", "/api/settings/keys", `{"name":"github:Intake","key":"ghp_work"}`)
	if code != 200 || !strings.Contains(body, `"github:intake":{"state":"saved","who":"me"}`) {
		t.Fatalf("saving Intake's token: %d %s", code, body)
	}
	_, body = k.do("GET", "/api/settings/found", "")
	if strings.Count(body, `"shown":"me/ardiq"`) != 1 || !strings.Contains(body, `"shown":"Intake/api"`) {
		t.Errorf("found with two tokens: %s", body)
	}
	k.do("POST", "/api/settings/repos", `{"sources":["https://github.com/Intake/api.git"]}`)
	task, _ := k.s.Store.Add(store.Task{Source: "https://github.com/Intake/api.git", Text: "x", Machine: "desk"})
	app := k.token
	_, body = k.do("POST", "/api/machines/connect", `{"name":"desk"}`)
	var got struct{ Token string }
	json.Unmarshal([]byte(body), &got)
	k.token = got.Token
	_, body = k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1}`)
	if !strings.Contains(body, task.ID) || !strings.Contains(body, `"github":"ghp_work"`) {
		t.Errorf("the computer got %s", body)
	}
	k.token = app
	if code, body := k.do("POST", "/api/settings/keys", `{"name":"github:intake","remove":true}`); code != 200 || strings.Contains(body, "github:intake") {
		t.Errorf("removing Intake's token: %d %s", code, body)
	}
}
