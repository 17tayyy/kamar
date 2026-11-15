package voice

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
)

func TestTranscribe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, h, err := r.FormFile("file")
		if err != nil {
			http.Error(w, `{"error":"no file"}`, 400)
			return
		}
		data, _ := io.ReadAll(f)
		if string(data) != "audio" || !strings.HasSuffix(h.Filename, ".webm") || r.FormValue("language") != "es" {
			http.Error(w, `{"error":{"message":"bad form"}}`, 400)
			return
		}
		w.Write([]byte(`{"text":" Hola, Strange. "}`))
	}))
	defer srv.Close()
	text, err := Transcribe(context.Background(), srv.URL, []byte("audio"), "audio/webm;codecs=opus", "es")
	if err != nil || text != "Hola, Strange." {
		t.Errorf("Transcribe = %q, %v", text, err)
	}
	if _, err := Transcribe(context.Background(), srv.URL, []byte("other"), "audio/webm", "es"); err == nil || !strings.Contains(err.Error(), "bad form") {
		t.Errorf("a refused recording: %v", err)
	}
	if _, err := Transcribe(context.Background(), "http://127.0.0.1:1/x", []byte("a"), "audio/webm", ""); err == nil || !strings.Contains(err.Error(), "does not answer") {
		t.Errorf("nothing listening: %v", err)
	}
}

type lines struct {
	mu  sync.Mutex
	all []string
}

func (l *lines) say(s string) { l.mu.Lock(); l.all = append(l.all, s); l.mu.Unlock() }
func (l *lines) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, x := range l.all {
		if strings.Contains(x, s) {
			return true
		}
	}
	return false
}

func TestKeepRunsTheCommandAndFollowsTheSettings(t *testing.T) {
	dir := t.TempDir()
	cfg, _ := config.Open(filepath.Join(dir, "kamar.yaml"))
	marker := filepath.Join(dir, "ran")
	cfg.Update(func(c *config.Config) error { c.Voice.Command = "echo one >> " + marker + "; sleep 30"; return nil })
	ctx, cancel := context.WithCancel(context.Background())
	var said lines
	done := make(chan struct{})
	go func() { Keep(ctx, cfg, io.Discard, said.say); close(done) }()
	waitFor(t, func() bool { data, _ := os.ReadFile(marker); return bytes.Count(data, []byte("one")) == 1 })
	cfg.Update(func(c *config.Config) error { c.Voice.Command = "echo two >> " + marker + "; sleep 30"; return nil })
	waitFor(t, func() bool { data, _ := os.ReadFile(marker); return bytes.Contains(data, []byte("two")) })
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Keep did not stop the command")
	}
	if !said.has("serving transcription with echo two") {
		t.Errorf("said %q", said.all)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out")
}
