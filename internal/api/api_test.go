package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/access"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/sessionlog"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

const fake = `#!/bin/sh
case " $* " in *" --input-format stream-json "*) IFS= read -r line; printf '%s\n' "$line" > /dev/null ;; *) cat > /dev/null ;; esac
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
	// stop stops kamar's server, as its context ending does.
	stop context.CancelFunc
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
		Strange: &strange.Strange{Store: st, Config: cfg, Data: data, Runner: agent.Runner{Binary: bin}}}
	s.Tools.DecideAllAlone = s.DecideAllAlone
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s.ctx = ctx
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &kit{t: t, s: s, url: srv.URL, client: srv.Client(), stop: cancel}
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
	f, _ := os.OpenFile(filepath.Join(runs, "implement-1.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b1","content":"ok"}]}}
{"type":"kamar_user","text":"Use the new pager","at":"2026-01-01T10:00:00Z"}
{"type":"result","subtype":"success"}
{"type":"assistant","message":{"content":[{"type":"text","text":"half a li`)
	f.Close()
	var events struct {
		Steps []sessionStep
	}
	code, body = k.do("GET", "/api/tasks/"+added.ID+"/log?events=1", "")
	json.Unmarshal([]byte(body), &events)
	if code != http.StatusOK || len(events.Steps) != 1 {
		t.Fatalf("events = %d %s", code, body)
	}
	kinds := func(es []sessionlog.Event) string {
		var out []string
		for _, e := range es {
			out = append(out, e.Kind)
		}
		return strings.Join(out, " ")
	}
	st := events.Steps[0]
	if got := kinds(st.Events); got != "text tool_use tool_result user cost turn_end" || st.Events[3].Text != "Use the new pager" ||
		st.Events[2].Text != "ok" || st.From != 0 {
		t.Errorf("events = %s %s", got, body)
	}
	read := st.Size
	f, _ = os.OpenFile(filepath.Join(runs, "implement-1.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString("ne\"}]}}\n")
	f.Close()
	code, body = k.do("GET", fmt.Sprintf("/api/tasks/%s/log?events=1&after=implement-1:%d", added.ID, read), "")
	json.Unmarshal([]byte(body), &events)
	if code != http.StatusOK || len(events.Steps) != 1 || events.Steps[0].From != read || kinds(events.Steps[0].Events) != "text" ||
		events.Steps[0].Events[0].Text != "half a line" {
		t.Errorf("events after %d = %d %s", read, code, body)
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
	return k.openStream(path)(want)
}

// openStream connects to the event stream at path and returns once kamar streams it, so that what happens after it
// returns reaches the stream; reading from it gives the events up to the first that want takes.
func (k *kit) openStream(path string) func(want func(Event) bool) []Event {
	k.t.Helper()
	req, _ := http.NewRequest("GET", k.url+path, nil)
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	k.t.Cleanup(cancel)
	// The response comes with the stream's first event, which kamar sends once it listens to what happens.
	res, err := k.client.Do(req.WithContext(ctx))
	if err != nil {
		k.t.Fatal(err)
	}
	k.t.Cleanup(func() { res.Body.Close() })
	sc := bufio.NewScanner(res.Body)
	return func(want func(Event) bool) []Event {
		k.t.Helper()
		var got []Event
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
		k.t.Errorf("the stream ended before the event wanted: %+v", got)
		return nil
	}
}

func TestDecidingAProposalThroughTheAPI(t *testing.T) {
	k := setup(t)
	k.pair()
	p, _ := k.s.Store.Propose(store.Proposal{Why: "w", Items: []store.Item{{Kind: store.ItemTask, Repo: "acme/api", Source: "/code/api", Task: "Fix it", PR: true}}})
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
}

func TestClientsHearWhenSomethingChanges(t *testing.T) {
	k := setup(t)
	k.pair()
	go k.s.watch(k.s.ctx, 20*time.Millisecond)
	next := k.openStream("/api/events")
	k.s.Store.Add(store.Task{Source: "/code/api", Text: "x"})
	k.s.Agent("a1", agent.Event{Type: "assistant", Raw: json.RawMessage(`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"/x/main.go"}}]}}`)})
	var changed bool
	var step map[string]any
	next(func(e Event) bool {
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

func TestClientsHearThatAnAgentWritesAndNotWhat(t *testing.T) {
	k := setup(t)
	k.pair()
	next := k.openStream("/api/events")
	started := time.Now()
	for range 20 {
		for _, task := range []string{"a1", "b2"} {
			k.s.Agent(task, agent.Event{Type: "stream_event", Raw: json.RawMessage(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"The greeting "}}}`)})
		}
	}
	k.s.Agent("a1", agent.Event{Type: "assistant", Raw: json.RawMessage(`{"type":"assistant","message":{"content":[{"type":"text","text":"The greeting is done"}]}}`)})
	most := 1 + int(time.Since(started)/time.Second)
	writes := map[any]int{}
	next(func(e Event) bool {
		if e.Type != "agent" {
			return false
		}
		step := e.Data.(map[string]any)
		if step["kind"] == "delta" {
			writes[step["task"]]++
			if step["text"] != nil {
				t.Errorf("a client hears what the agent is writing: %+v", step)
			}
		}
		return step["text"] == "The greeting is done"
	})
	for _, task := range []string{"a1", "b2"} {
		if n := writes[task]; n < 1 || n > most {
			t.Errorf("clients hear %d times that the agent of %s writes, want 1 to %d", n, task, most)
		}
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

	if code, body = k.do("POST", "/api/settings", `{"strange":{"zone":"Mars/Olympus"}}`); code != 400 {
		t.Errorf("a time zone that is not one: %d %s", code, body)
	}
	code, body = k.do("POST", "/api/settings", `{"strange":{"language":"Spanish","zone":"Europe/Madrid"}}`)
	json.Unmarshal([]byte(body), &v)
	if code != 200 || v.Strange.Zone != "Europe/Madrid" || k.s.Strange.Config.Get().Strange.Language != "Spanish" {
		t.Errorf("saving: %d %s", code, body)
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

func TestProjectsThroughTheAPI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	k := setup(t)
	k.pair()
	for _, dir := range []string{"Acme/api", "Acme/web", "kamar"} {
		os.MkdirAll(filepath.Join(home, dir), 0o755)
		gitIn(t, filepath.Join(home, dir))("init", "--quiet")
	}
	code, body := k.do("POST", "/api/settings/repos", `{"sources":["~/Acme/api","~/Acme/web","~/kamar"]}`)
	var v settingsView
	json.Unmarshal([]byte(body), &v)
	names := []string{}
	for _, p := range v.Projects {
		names = append(names, p.Name+":"+strings.Join(p.Repos, ","))
	}
	if code != 200 || strings.Join(names, " ") != "api:api Acme:api,web kamar:kamar" {
		t.Fatalf("projects after adding: %d %v", code, names)
	}
	if code, body = k.do("POST", "/api/settings/projects", `{"name":"Acme","author":"Ada"}`); code != 400 {
		t.Errorf("an author without an email: %d %s", code, body)
	}
	code, body = k.do("POST", "/api/settings/projects", `{"name":"Acme","rename":"Work","author":"Ada Lovelace <ada@work.example>"}`)
	json.Unmarshal([]byte(body), &v)
	if code != 200 || v.Projects[1].Name != "Work" || v.Projects[1].Author != "Ada Lovelace <ada@work.example>" || len(v.Projects[1].Repos) != 2 {
		t.Fatalf("renaming: %d %s", code, body)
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
				{"name":"blog","owner":{"login":"me"},"pushed_at":"2026-11-13T10:00:00Z"}]`))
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
		!r[1].Private || r[1].About != "The API" || r[2].Shown != "me/blog" {
		t.Errorf("found: %+v", r)
	}

	code, body = k.do("POST", "/api/settings/repos", `{"sources":["https://github.com/acme/api.git","https://github.com/me/blog.git"]}`)
	var v settingsView
	json.Unmarshal([]byte(body), &v)
	if code != 200 || len(v.Repos) != 2 || v.Repos[0].Project != "acme" || v.Repos[1].Project != "blog" || v.Repos[0].Shown != "acme/api" {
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
	k.do("POST", "/api/settings/repos/update", `{"source":"https://github.com/acme/api.git","gates":["test[backend/**]=go test ./..."]}`)
	_, body = k.do("GET", "/api/settings", "")
	var after settingsView
	json.Unmarshal([]byte(body), &after)
	if slices.Contains(after.Repos[0].Suggest, "test=go test ./...") || !slices.Equal(after.Repos[0].Gates, []string{"test[backend/**]=go test ./..."}) {
		t.Errorf("a suggested gate given paths is suggested again: %+v", after.Repos[0])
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

func TestAskingForAReview(t *testing.T) {
	k := setup(t)
	k.pair()
	woken := 0
	k.s.WakeWatcher = func() { woken++ }
	k.s.Tools.WakeWatcher = k.s.WakeWatcher
	k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: "https://github.com/acme/web.git", Project: "Acme"}}
		return nil
	})
	k.s.Store.SavePull(store.Pull{Repo: "acme/web", Pull: github.Pull{Number: 4, Title: "Typo", Author: "bob", State: "open", HeadSHA: "abc123", Base: "main"}})
	if code, body := k.do("POST", "/api/pulls/acme/web/4/review", "{}"); code != 400 || !strings.Contains(body, "bob") {
		t.Errorf("the review of someone nobody chose: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings/projects", `{"name":"Acme","reviews_of":["bob"]}`); code != 200 {
		t.Fatalf("choosing them: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/pulls/acme/web/4/review", "{}"); code != 200 || !strings.Contains(body, `"state":"queued"`) || woken != 1 {
		t.Errorf("asking: %d %s, woken %d", code, body, woken)
	}
	if _, body := k.do("GET", "/api/pulls/acme/web/4", ""); !strings.Contains(body, `"asked":true`) {
		t.Errorf("once asked: %s", body)
	}
	if code, _ := k.do("POST", "/api/pulls/acme/web/9/review", "{}"); code == 200 {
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
	older, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Older\nmore", Machine: "desk"})
	k.s.Store.Start(older.ID)
	k.s.Store.Finish(older.ID, store.Done, nil, "")
	ended, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Ended last\nmore", Machine: "desk"})
	k.s.Store.Start(ended.ID)
	time.Sleep(10 * time.Millisecond)
	k.s.Store.Finish(ended.ID, store.Failed, nil, "it broke")
	_, body = k.do("GET", "/api/machines", "")
	var ms []machineView
	json.Unmarshal([]byte(body), &ms)
	if len(ms) != 1 || ms[0].Last == nil || ms[0].Last.ID != ended.ID || ms[0].Last.Task != "Ended last" || ms[0].Last.State != "failed" {
		t.Errorf("machines = %s", body)
	}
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
			w.Write([]byte(`[{"name":"blog","owner":{"login":"me"}}]`))
		case r.URL.Path == "/user/repos" && r.Header.Get("Authorization") == "Bearer ghp_work":
			w.Write([]byte(`[{"name":"api","owner":{"login":"Acme"},"private":true},{"name":"blog","owner":{"login":"me"}}]`))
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
	code, body := k.do("POST", "/api/settings/keys", `{"name":"github:Acme","key":"ghp_work"}`)
	if code != 200 || !strings.Contains(body, `"github:acme":{"state":"saved","who":"me"}`) {
		t.Fatalf("saving Acme's token: %d %s", code, body)
	}
	_, body = k.do("GET", "/api/settings/found", "")
	if strings.Count(body, `"shown":"me/blog"`) != 1 || !strings.Contains(body, `"shown":"Acme/api"`) {
		t.Errorf("found with two tokens: %s", body)
	}
	k.do("POST", "/api/settings/repos", `{"sources":["https://github.com/Acme/api.git"]}`)
	task, _ := k.s.Store.Add(store.Task{Source: "https://github.com/Acme/api.git", Text: "x", Machine: "desk"})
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
	if code, body := k.do("POST", "/api/settings/keys", `{"name":"github:acme","remove":true}`); code != 200 || strings.Contains(body, "github:acme") {
		t.Errorf("removing Acme's token: %d %s", code, body)
	}
}

func TestStoppingATaskFromTheAppKeepsTheDeviceAndTheReason(t *testing.T) {
	k := setup(t)
	k.pair()
	with, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "with a reason"})
	if code, body := k.do("POST", "/api/tasks/"+with.ID+"/cancel", `{"reason":"no longer needed"}`); code != http.StatusOK || !strings.Contains(body, `"cancelled"`) {
		t.Fatalf("cancel = %d %s", code, body)
	}
	code, body := k.do("GET", "/api/tasks/"+with.ID, "")
	var got struct{ Stopped *store.Stop }
	json.Unmarshal([]byte(body), &got)
	if code != http.StatusOK || got.Stopped == nil || got.Stopped.By != store.StopByUser || got.Stopped.Name != "test" || got.Stopped.Reason != "no longer needed" ||
		time.Since(got.Stopped.At) > time.Minute {
		t.Errorf("the task = %d %s", code, body)
	}
	without, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "without a body"})
	if code, body := k.do("POST", "/api/tasks/"+without.ID+"/cancel", "", "Content-Type", "application/json"); code != http.StatusOK {
		t.Fatalf("cancel without a body = %d %s", code, body)
	}
	if task, _ := k.s.Store.Get(without.ID); task.Stopped == nil || task.Stopped.By != store.StopByUser || task.Stopped.Reason != "" {
		t.Errorf("a task stopped without a reason keeps %+v", task.Stopped)
	}
}

func TestAStopApprovedInTheAppKeepsTheDevice(t *testing.T) {
	k := setup(t)
	k.pair()
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Old run"})
	p, _ := k.s.Store.Propose(store.Proposal{Why: "w", Items: []store.Item{{Kind: store.ItemStop, Target: task.ID}}})
	if code, body := k.do("POST", "/api/proposals/"+p.ID+"/decide", `{"keep":[1]}`); code != http.StatusOK {
		t.Fatalf("decide = %d %s", code, body)
	}
	if got, _ := k.s.Store.Get(task.ID); got.Stopped == nil || got.Stopped.By != store.StopByUser || got.Stopped.Name != "test" || got.Stopped.Proposal != p.ID {
		t.Errorf("the task stopped in the proposal keeps %+v", got.Stopped)
	}
}

func TestADuplicatedTaskOfReportStillEndsWithItsReport(t *testing.T) {
	k := setup(t)
	k.pair()
	tracked := &store.TrackedError{Tracker: "prod", ID: "17", Linear: "ENG-3"}
	report, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Review production", ReportOnly: true, Investigates: tracked})
	code, body := k.do("POST", "/api/tasks/"+report.ID+"/duplicate", `{}`)
	var out struct{ ID string }
	json.Unmarshal([]byte(body), &out)
	if code != http.StatusCreated || out.ID == "" {
		t.Fatalf("duplicate = %d %s", code, body)
	}
	copied, err := k.s.Store.Get(out.ID)
	if err != nil || !copied.ReportOnly || copied.WantsPR || len(copied.Gates) != 0 {
		t.Errorf("the copy = %+v, %v", copied, err)
	}
	if copied.Investigates == nil || !reflect.DeepEqual(*copied.Investigates, *tracked) {
		t.Errorf("the copy of an error's investigation looks into %+v, not %+v", copied.Investigates, tracked)
	}
}

func TestACopyOfATaskKeepsWhetherItsGatesAreItsOwn(t *testing.T) {
	k := setup(t)
	k.pair()
	for _, own := range []bool{false, true} {
		task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Add it", Gates: gates.Parse([]string{"mine= true"}), OwnGates: own})
		code, body := k.do("POST", "/api/tasks/"+task.ID+"/duplicate", `{}`)
		var out struct{ ID string }
		json.Unmarshal([]byte(body), &out)
		if copied, err := k.s.Store.Get(out.ID); code != http.StatusCreated || err != nil || copied.OwnGates != own || len(copied.Gates) != 1 {
			t.Errorf("the copy of a task with gates of its own %v = %d %+v, %v", own, code, copied, err)
		}
	}
}

func TestACopyOfATaskGoesWhereItsRepositoryIsTaken(t *testing.T) {
	k := setup(t)
	k.pair()
	for _, name := range []string{"desk", "laptop"} {
		d, _, err := k.s.Store.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.SetMachine(d.ID, name, 1); err != nil {
			t.Fatal(err)
		}
	}
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Try it", Machine: "desk"})
	duplicate := func(body string) (int, store.Task) {
		t.Helper()
		code, out := k.do("POST", "/api/tasks/"+task.ID+"/duplicate", body)
		var added struct{ ID string }
		json.Unmarshal([]byte(out), &added)
		got, _ := k.s.Store.Get(added.ID)
		return code, got
	}
	if code, got := duplicate(`{"start":true}`); code != http.StatusCreated || got.Machine != "desk" || got.State != store.Queued {
		t.Errorf("the copy = %d on %q, %s", code, got.Machine, got.State)
	}
	if err := k.s.Store.SetMachineRepos("desk", []string{"/code/web"}); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"start":true}`, `{}`} {
		if code, got := duplicate(body); code != http.StatusCreated || got.Machine != store.AnyMachine {
			t.Errorf("once desk does not take its repository, the copy of %s = %d on %q", body, code, got.Machine)
		}
	}
	if code, got := duplicate(`{"start":true,"on":"laptop"}`); code != http.StatusCreated || got.Machine != "laptop" {
		t.Errorf("sent to laptop, the copy = %d on %q", code, got.Machine)
	}
	// One the user moved goes where they moved it, not where it ran.
	k.s.Store.Start(task.ID)
	if err := k.s.Store.Finish(task.ID, store.Failed, nil, "it broke"); err != nil {
		t.Fatal(err)
	}
	for machine, want := range map[string]string{"laptop": "laptop", "": ""} {
		if _, err := k.s.Store.ChangeMachine(task.ID, machine); err != nil {
			t.Fatal(err)
		}
		if _, got := duplicate(`{"start":true}`); got.Machine != want {
			t.Errorf("moved to %q, its copy is on %q", machine, got.Machine)
		}
	}
	for _, on := range []string{"desk", "nowhere"} {
		if code, _ := duplicate(`{"start":true,"on":"` + on + `"}`); code != http.StatusBadRequest {
			t.Errorf("sent to %s, the copy = %d", on, code)
		}
	}
}

func TestTheAppReadsTheStatusWhole(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/status?project=Web", nil)
	in, err := whole(query("project"))(r)
	if err != nil || in["whole"] != true || in["project"] != "Web" {
		t.Errorf("the status the app asks for: %v, %v", in, err)
	}
}

// TestARouteToAToolActsAsTheUserWithoutSayingSo has a route made with tool, and nothing else, stop a task: the task
// keeps that the user stopped it from the device that asked, not a Claude Code session.
func TestARouteToAToolActsAsTheUserWithoutSayingSo(t *testing.T) {
	k := setup(t)
	k.pair()
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "stop me"})
	h := k.s.paired(k.s.tool("cancel_task", pathAndMaybe("id")))
	req := httptest.NewRequest(http.MethodPost, "/any/route", strings.NewReader(`{"reason":"r"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	req.SetPathValue("id", task.ID)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body)
	}
	if got, _ := k.s.Store.Get(task.ID); got.Stopped == nil || got.Stopped.By != store.StopByUser || got.Stopped.Name != "test" {
		t.Errorf("the task stopped by an unmarked route keeps %+v", got.Stopped)
	}
}

// TestPairingIsLimitedByOrigin has one origin ask for pairings past the limit, which kamar refuses with 429, while
// another origin still pairs, and the first pairs again once the while has passed.
func TestPairingIsLimitedByOrigin(t *testing.T) {
	k := setup(t)
	at := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	k.s.Now = func() time.Time { return at }
	ask := func(from string) int {
		t.Helper()
		code, _ := k.do("POST", "/api/pair", `{"name":"x"}`, "X-Forwarded-For", "198.51.100.9, "+from)
		return code
	}
	for i := range pairsPerOrigin {
		if code := ask("203.0.113.7"); code != http.StatusOK {
			t.Fatalf("pairing %d = %d", i+1, code)
		}
	}
	if code := ask("203.0.113.7"); code != http.StatusTooManyRequests {
		t.Errorf("past the limit, pairing = %d, want 429", code)
	}
	if code := ask("203.0.113.8"); code != http.StatusOK {
		t.Errorf("another origin pairs with %d", code)
	}
	at = at.Add(store.PairingLife + time.Second)
	if code := ask("203.0.113.7"); code != http.StatusOK {
		t.Errorf("once the while has passed, pairing = %d", code)
	}
}

func TestClientOfTrustsOnlyAProxyOnThisMachine(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/pair", nil)
	r.RemoteAddr = "192.0.2.4:5000"
	r.Header.Set("X-Forwarded-For", "203.0.113.7")
	r.Header.Set("CF-Connecting-IP", "203.0.113.8")
	if got := clientOf(r); got != "192.0.2.4" {
		t.Errorf("a request from afar is from %s", got)
	}
	r.RemoteAddr = "127.0.0.1:5000"
	if got := clientOf(r); got != "203.0.113.7" {
		t.Errorf("through a proxy that is not Cloudflare's, a request that says CF-Connecting-IP is from %s", got)
	}
	through := r.WithContext(access.WithIdentity(r.Context(), access.Identity{Email: "someone@example.com"}))
	if got := clientOf(through); got != "203.0.113.8" {
		t.Errorf("through Cloudflare Access, a request is from %s", got)
	}
	r.Header.Del("CF-Connecting-IP")
	r.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.7")
	if got := clientOf(r); got != "203.0.113.7" {
		t.Errorf("through a proxy, a request is from %s", got)
	}
	r.Header.Set("X-Forwarded-For", "2001:db8:1:2:aaaa::1")
	a := clientOf(r)
	r.Header.Set("X-Forwarded-For", "2001:db8:1:2:bbbb::9")
	if b := clientOf(r); a != b || a != "2001:db8:1:2::/64" {
		t.Errorf("two addresses of one IPv6 /64 are %s and %s", a, b)
	}
	r.Header.Set("X-Forwarded-For", "2001:db8:1:3::1")
	if c := clientOf(r); c == a {
		t.Errorf("another /64 counts as the same origin, %s", c)
	}
}

// callInto calls one of kamar's tools and reads its answer into out.
func (s *Server) callInto(ctx context.Context, tool, args string, out any) error {
	got, err := s.Tools.Call(ctx, tool, json.RawMessage(args))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(got)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
