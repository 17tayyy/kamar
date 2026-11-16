package voice

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestHelperWhisper is a transcriber for the tests: it answers kamar whisper's routes, on the port it is given.
func TestHelperWhisper(t *testing.T) {
	port := os.Getenv("KAMAR_HELPER_WHISPER")
	if port == "" {
		t.Skip()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"ok":true}`)) })
	mux.HandleFunc("POST /v1/audio/transcriptions", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"text":"hola"}`)) })
	http.ListenAndServe("127.0.0.1:"+port, mux)
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestTheTranscriberRunsOnlyWhileItIsUsed(t *testing.T) {
	port := freePort(t)
	t.Setenv("KAMAR_HELPER_WHISPER", fmt.Sprint(port))
	l := &Local{Command: []string{os.Args[0], "-test.run=TestHelperWhisper"}, URL: fmt.Sprintf("http://127.0.0.1:%d/v1/audio/transcriptions", port),
		Idle: 400 * time.Millisecond}
	defer l.Stop()
	if l.healthy(context.Background()) {
		t.Fatal("the transcriber ran before any recording")
	}
	text, err := l.Transcribe(context.Background(), []byte("audio"), "audio/webm", "es")
	if err != nil || text != "hola" {
		t.Fatalf("Transcribe = %q, %v", text, err)
	}
	if text, err := l.Transcribe(context.Background(), []byte("audio"), "audio/webm", "es"); err != nil || text != "hola" {
		t.Fatalf("a second recording, with the transcriber running: %q, %v", text, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for l.healthy(context.Background()) {
		if time.Now().After(deadline) {
			t.Fatal("the transcriber kept running once unused")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if text, err := l.Transcribe(context.Background(), []byte("audio"), "audio/webm", ""); err != nil || text != "hola" {
		t.Fatalf("a recording after it stopped: %q, %v", text, err)
	}
}
