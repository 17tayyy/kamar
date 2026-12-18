package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/store"
)

func TestShowFileKeepsTheFileWithTheConversation(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	c, err := st.AddChat(store.ClaudeChat{Repo: "/x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetChatSession(c.ID, "sess-1", ""); err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st, Data: t.TempDir(), Session: "sess-1"}
	made := filepath.Join(t.TempDir(), "chart.html")
	if err := os.WriteFile(made, []byte("<!doctype html><p>hi</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := showFile(context.Background(), s, json.RawMessage(`{"path":"`+made+`","title":"The chart"}`))
	if err != nil {
		t.Fatal(err)
	}
	shown := got.(ShownFile)
	if shown.Name != "chart.html" || shown.Type != "text/html" || shown.Size != 24 || shown.Title != "The chart" || !strings.HasSuffix(shown.File, "-chart.html") || !shown.Opens {
		t.Errorf("shown = %+v", shown)
	}
	if kept, err := os.ReadFile(filepath.Join(s.Data, "chat-attachments", c.ID, shown.File)); err != nil || string(kept) != "<!doctype html><p>hi</p>" {
		t.Errorf("kept = %q, %v", kept, err)
	}
	for _, args := range []string{`{}`, `{"path":"chart.html"}`, `{"path":"/no/such/file"}`} {
		if _, err := showFile(context.Background(), s, json.RawMessage(args)); err == nil {
			t.Errorf("show_file(%s) took it", args)
		}
	}
	if _, err := showFile(context.Background(), &Server{Store: st, Data: s.Data}, json.RawMessage(`{"path":"`+made+`"}`)); err == nil {
		t.Error("show_file took a file outside a conversation")
	}
	// A file the browser cannot show beside the thread only downloads, as kamar's server serves it.
	svg := filepath.Join(t.TempDir(), "chart.svg")
	if err := os.WriteFile(svg, []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := showFile(context.Background(), s, json.RawMessage(`{"path":"`+svg+`"}`)); err != nil || got.(ShownFile).Opens {
		t.Errorf("show_file of an SVG = %+v, %v", got, err)
	}
	// From another computer, a path without its file is that computer's: this one's file of the same path is not shown.
	remote := WithMachine(context.Background(), "laptop")
	if got, err := showFile(remote, s, json.RawMessage(`{"path":"`+made+`"}`)); err == nil || !strings.Contains(err.Error(), "laptop") {
		t.Errorf("show_file from another computer without the file = %v, %v", got, err)
	}
	// It tells the agent why that computer could not read it, as its kamar mcp said.
	if _, err := showFile(remote, s, json.RawMessage(`{"path":"`+made+`","unread":"`+made+` is empty"}`)); err == nil || err.Error() != "on laptop: "+made+" is empty" {
		t.Errorf("show_file from another computer that could not read the file = %v", err)
	}
	if got, err := showFile(remote, s, json.RawMessage(`{"path":"/far/away/chart.html","data":"PHA+ZmFyPC9wPg=="}`)); err != nil || got.(ShownFile).Size != 10 {
		t.Errorf("show_file from another computer with the file = %v, %v", got, err)
	}
}

func TestWithFileCarriesTheFileToAnotherComputer(t *testing.T) {
	made := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(made, []byte("\x89PNG\r\n\x1a\nrest"), 0o600); err != nil {
		t.Fatal(err)
	}
	line := []byte(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"show_file","arguments":{"path":"` + made + `"}}}`)
	got := WithFile(line)
	var msg struct {
		ID     int `json:"id"`
		Params struct {
			Arguments fileArgs `json:"arguments"`
		} `json:"params"`
	}
	if err := json.Unmarshal(got, &msg); err != nil || msg.ID != 3 || msg.Params.Arguments.Path != made || !bytes.HasPrefix(msg.Params.Arguments.Data, []byte("\x89PNG")) {
		t.Errorf("WithFile = %s (%v)", got, err)
	}
	// A file it cannot read goes with why, for the server to tell the agent what to put right.
	empty := filepath.Join(t.TempDir(), "empty.txt")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, why := range map[string]string{"shot.png": "give the file's absolute path", empty: empty + " is empty", "/no/such/file": "reading /no/such/file"} {
		line := []byte(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"show_file","arguments":{"path":"` + path + `"}}}`)
		var sent struct {
			Params struct {
				Arguments fileArgs `json:"arguments"`
			} `json:"params"`
		}
		if err := json.Unmarshal(WithFile(line), &sent); err != nil || len(sent.Params.Arguments.Data) > 0 || !strings.HasPrefix(sent.Params.Arguments.Unread, why) {
			t.Errorf("WithFile of %s = %+v (%v), want it unread as %q", path, sent.Params.Arguments, err, why)
		}
	}
	other := []byte(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"status","arguments":{}}}`)
	if got := WithFile(other); !bytes.Equal(got, other) {
		t.Errorf("another call became %s", got)
	}
}
