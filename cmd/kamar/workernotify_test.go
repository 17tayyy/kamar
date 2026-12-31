package main

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/remote"
)

func TestTheWorkerShowsEachSystemNotificationOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"changed\"}\n\n")
		for range 2 {
			fmt.Fprint(w, "data: {\"type\":\"desktop\",\"data\":{\"title\":\"Needs you · api\",\"body\":\"Pick one\",\"key\":\"task:1\"}}\n\n")
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	dir := t.TempDir()
	logf := filepath.Join(dir, "shown")
	bin := filepath.Join(dir, "notifier")
	exetest.Write(t, bin, "#!/bin/sh\nprintf '%s|%s\\n' \"$1\" \"$2\" >> "+logf+"\n")
	t.Setenv("KAMAR_NOTIFIER", bin)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go showNotices(ctx, remote.Client{Server: srv.URL}, func(string) {})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, _ := os.ReadFile(logf); len(b) > 0 {
			time.Sleep(200 * time.Millisecond)
			b, _ = os.ReadFile(logf)
			if got := strings.TrimSpace(string(b)); got != "Needs you · api|Pick one" {
				t.Fatalf("the worker showed %q", got)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the worker showed nothing")
}

func TestTheWorkerUsesTheNotifierOfSettings(t *testing.T) {
	dir := t.TempDir()
	logf := filepath.Join(dir, "shown")
	bin := filepath.Join(dir, "notifier")
	exetest.Write(t, bin, "#!/bin/sh\nprintf '%s|%s|%s\\n' \"$1\" \"$2\" \"$3\" >> "+logf+"\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "data: {\"type\":\"desktop\",\"data\":{\"title\":\"Task done · api\",\"body\":\"Fix\",\"key\":\"task:2\",\"command\":%q}}\n\n", bin+" --quiet")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	t.Setenv("KAMAR_NOTIFIER", "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go showNotices(ctx, remote.Client{Server: srv.URL}, func(string) {})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, _ := os.ReadFile(logf); len(b) > 0 {
			if got := strings.TrimSpace(string(b)); got != "--quiet|Task done · api|Fix" {
				t.Fatalf("the worker showed %q", got)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the worker showed nothing")
}

func TestTheWorkerHandsItsNotificationsToTheApp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A server of before does not say where in kamar it is.
		fmt.Fprint(w, "data: {\"type\":\"desktop\",\"data\":{\"title\":\"Vuelve a manual · Añade la opción\",\"body\":\"¿Sí?\",\"key\":\"task:3\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"desktop\",\"data\":{\"title\":\"Kamar proposes\",\"body\":\"\",\"key\":\"proposal:7\",\"path\":\"/?work=wait:proposal:7\"}}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	t.Setenv("KAMAR_NOTIFIER", "")
	t.Setenv("KAMAR_NOTICE_LINES", "1")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = stdout }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go showNotices(ctx, remote.Client{Server: srv.URL}, func(string) {})
	lines := make(chan string)
	go func() {
		out := bufio.NewScanner(r)
		for out.Scan() {
			lines <- out.Text()
		}
	}()
	for _, want := range []string{
		`kamar-notice {"body":"¿Sí?","key":"task:3","title":"Vuelve a manual · Añade la opción"}`,
		`kamar-notice {"body":"","key":"proposal:7","path":"/?work=wait:proposal:7","title":"Kamar proposes"}`,
	} {
		select {
		case line := <-lines:
			if line != want {
				t.Fatalf("the worker wrote %q, not %q", line, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the worker handed the app nothing")
		}
	}
}
