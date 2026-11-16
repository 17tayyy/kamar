package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// server is kamar's server with one paired device, the computer's, and its token.
func server(t *testing.T) (*api.Server, *store.Store, string, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := &api.Server{Store: st, Data: t.TempDir(), DeepgramKey: func() (string, error) { return "", errors.New("none") }}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	p, err := st.StartPairing("desk")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApprovePairing(p.Code); err != nil {
		t.Fatal(err)
	}
	token, err := st.ClaimPairing(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	return s, st, srv.URL, token
}

func TestAComputerRunsTheTasksMeantForIt(t *testing.T) {
	s, st, url, token := server(t)
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	os.WriteFile(filepath.Join(src, "README.md"), []byte("hi\n"), 0o644)
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "init")

	bin := filepath.Join(t.TempDir(), "claude")
	prompts := t.TempDir()
	os.WriteFile(bin, []byte(`#!/bin/sh
cat > "`+prompts+`/$$"
if grep -q "The work is over" "`+prompts+`/$$"; then
	echo '{"type":"result","subtype":"success","is_error":false,"result":"","session_id":"s1","structured_output":{"notes":[{"name":"made","description":"made.txt is made here","kind":"pitfall","body":"Keep it."}]}}'
	exit 0
fi
echo made here > made.txt
echo '{"type":"system","subtype":"init","session_id":"s1"}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Writing made.txt"}]},"session_id":"s1"}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"s1","num_turns":1}'
`), 0o755)
	s.Config = config.Fixed(config.Config{})
	s.NotesFor = func(context.Context, store.Task) string { return "BRAIN NOTES for the desk" }

	server, _ := st.Add(store.Task{Source: src, Text: "Stay on the server"})
	desk, _ := st.Add(store.Task{Source: src, Text: "Make a file\n\nOn the desk.", Machine: "desk"})

	var lines []string
	w := &Worker{
		Client:  Client{Server: url, Token: token},
		Machine: "desk",
		Slots:   2,
		Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin},
			Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
		Say:      func(l string) { lines = append(lines, l) },
		LogEvery: 50 * time.Millisecond,
		Wait:     time.Second,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	deadline := time.Now().Add(20 * time.Second)
	var got store.Task
	for time.Now().Before(deadline) {
		got, _ = st.Get(desk.ID)
		if got.State != store.Queued && got.State != store.Running {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done

	if got.State != store.Done || got.Worker == "" || len(got.Report) == 0 {
		t.Fatalf("the desk's task = %+v\nworker said %v", got, lines)
	}
	if other, _ := st.Get(server.ID); other.State != store.Queued {
		t.Errorf("the computer ran the server's task: %+v", other)
	}
	logs, _ := filepath.Glob(filepath.Join(s.Data, "runs", desk.ID, "*.jsonl"))
	if len(logs) == 0 {
		t.Fatalf("no log reached the server")
	}
	data, _ := os.ReadFile(logs[0])
	if !strings.Contains(string(data), "Writing made.txt") || !strings.HasSuffix(string(data), "\n") {
		t.Errorf("the server's log of the run:\n%s", data)
	}
	ms, _ := st.Machines()
	if len(ms) != 1 || ms[0].Name != "desk" || ms[0].Slots != 2 {
		t.Errorf("machines = %+v", ms)
	}
	if !strings.Contains(strings.Join(lines, "\n"), desk.ID+" started: Make a file") {
		t.Errorf("the worker said %v", lines)
	}
	var said []string
	files, _ := os.ReadDir(prompts)
	for _, f := range files {
		data, _ := os.ReadFile(filepath.Join(prompts, f.Name()))
		said = append(said, string(data))
	}
	if all := strings.Join(said, "\n"); !strings.Contains(all, "BRAIN NOTES for the desk") || !strings.Contains(all, "The work is over") {
		t.Errorf("the desk's agent did not read the brain's notes or say what it learned:\n%s", all)
	}
	if !strings.Contains(string(got.Report), `"name":"made"`) {
		t.Errorf("what the desk's agent learned did not reach the server: %s", got.Report)
	}
}

func TestAComputerStopsWhatItIsAskedTo(t *testing.T) {
	_, st, url, token := server(t)
	src := t.TempDir()
	git(t, src, "init", "--quiet", "--initial-branch=main")
	git(t, src, "commit", "--quiet", "--allow-empty", "-m", "init")
	bin := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(bin, []byte("#!/bin/sh\ncat > /dev/null\necho '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"s\"}'\nexec sleep 30\n"), 0o755)
	task, _ := st.Add(store.Task{Source: src, Text: "Take long", Machine: "desk"})
	w := &Worker{Client: Client{Server: url, Token: token}, Machine: "desk", Slots: 1,
		Exec: queue.Exec{Factory: factory.Factory{Data: t.TempDir(), Runner: agent.Runner{Binary: bin, Grace: 200 * time.Millisecond},
			Identity: repo.Identity{Name: "Kamar", Email: "kamar@example.com"}}},
		LogEvery: 50 * time.Millisecond, Wait: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	for i := 0; i < 200; i++ {
		if got, _ := st.Get(task.ID); got.State == store.Running {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if _, err := st.Cancel(task.ID); err != nil {
		t.Fatal(err)
	}
	var got store.Task
	for i := 0; i < 400; i++ {
		if got, _ = st.Get(task.ID); got.State != store.Running {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if got.State != store.Cancelled {
		t.Errorf("after asking to stop it, the task is %s: %s", got.State, got.Error)
	}
	cancel()
	<-done
}

func TestAComputerRunsTheServersKamar(t *testing.T) {
	s, _, url, token := server(t)
	s.Version = "v2"
	c := Client{Server: url, Token: token}
	path := filepath.Join(t.TempDir(), "kamar")
	version, err := c.Download(context.Background(), path)
	self, _ := os.Executable()
	want, _ := os.ReadFile(self)
	got, _ := os.ReadFile(path)
	if err != nil || version != "v2" || len(got) != len(want) {
		t.Fatalf("downloading the server's kamar: %q, %d bytes of %d, %v", version, len(got), len(want), err)
	}

	asked := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &Worker{Client: c, Machine: "desk", Slots: 1, Wait: 100 * time.Millisecond,
		Version: "v1", Platform: runtime.GOOS + "/" + runtime.GOARCH,
		Update: func(_ context.Context, v string) error { asked <- v; cancel(); return nil }}
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case v := <-asked:
		if v != "v2" {
			t.Errorf("updated to %q", v)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the computer kept its own kamar")
	}
	<-done

	w.Platform, w.Update = "darwin/arm64", func(context.Context, string) error { t.Error("updated to another platform's kamar"); return nil }
	ctx2, cancel2 := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel2()
	w.Run(ctx2)
}

func TestAComputerWritesDownWhatIsSaidAsItIsSaid(t *testing.T) {
	s, _, url, token := server(t)
	s.Config = config.Fixed(config.Config{})
	events, stop := s.Hub.Subscribe()
	defer stop()
	c := Client{Server: url, Token: token}
	w := &Worker{Client: c, Machine: "desk", Slots: 1, Wait: time.Second, LiveEvery: 50 * time.Millisecond,
		Transcribe: func(_ context.Context, audio []byte, kind, _ string) (string, error) {
			return fmt.Sprintf("heard %d bytes of %s", len(audio), kind), nil
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go w.Run(ctx)

	call := func(path, ctype, body string) (int, string) {
		req, _ := http.NewRequest("POST", url+path, strings.NewReader(body))
		req.Header.Set("Content-Type", ctype)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(data)
	}
	var session struct{ Session string }
	for i := 0; i < 100 && session.Session == ""; i++ {
		_, body := call("/api/voice/live", "application/json", `{"type":"audio/webm"}`)
		json.Unmarshal([]byte(body), &session)
		time.Sleep(30 * time.Millisecond)
	}
	if session.Session == "" {
		t.Fatal("no recording could start with a computer that transcribes")
	}
	call("/api/voice/live/"+session.Session+"/audio", "audio/webm", "1234")
	var partial string
	deadline := time.After(5 * time.Second)
	for partial == "" {
		select {
		case e := <-events:
			if e.Type == "voice" {
				partial = e.Data.(map[string]string)["text"]
			}
		case <-deadline:
			t.Fatal("nothing was written down while the user talked")
		}
	}
	if partial != "heard 4 bytes of audio/webm" {
		t.Errorf("what was said so far: %q", partial)
	}
	call("/api/voice/live/"+session.Session+"/audio", "audio/webm", "5678")
	code, body := call("/api/voice/live/"+session.Session+"/end", "application/json", `{}`)
	if code != 200 || !strings.Contains(body, `"text":"heard 8 bytes of audio/webm"`) {
		t.Errorf("what was said in the end: %d %s", code, body)
	}
	if code, _ := call("/api/voice/live/"+session.Session+"/audio", "audio/webm", "9"); code != 410 {
		t.Errorf("a piece of a recording that ended: %d", code)
	}
}
