package chat

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent/chattest"
)

// png is the head of a PNG, enough for its type to be told by its bytes.
var png = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 40)...)

type sentLine struct {
	Type    string `json:"type"`
	Message struct {
		Role    string `json:"role"`
		Content []struct {
			Type   string `json:"type"`
			Text   string `json:"text"`
			Source struct {
				Type      string `json:"type"`
				MediaType string `json:"media_type"`
				Data      string `json:"data"`
			} `json:"source"`
		} `json:"content"`
	} `json:"message"`
}

func TestAMessageWithFilesShowsTheImagesAndSaysWhereEachFileIs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "files")
	m := Message{Text: "what fails here?", Files: []Attachment{
		{Name: "screen.png", Type: "image/png", Data: png},
		{Name: "../../etc/app.log", Type: "text/plain", Data: []byte("boom\n")},
		{Name: "screen.png", Type: "image/png", Data: png},
	}}
	raw, err := m.Line(dir)
	if err != nil {
		t.Fatal(err)
	}
	var line sentLine
	if err := json.Unmarshal(raw, &line); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	c := line.Message.Content
	if line.Type != "user" || len(c) != 3 || c[0].Type != "image" || c[1].Type != "image" || c[2].Type != "text" {
		t.Fatalf("content = %s", raw)
	}
	if got, _ := base64.StdEncoding.DecodeString(c[0].Source.Data); c[0].Source.MediaType != "image/png" || string(got) != string(png) {
		t.Errorf("the image block = %+v", c[0].Source)
	}
	text := c[2].Text
	for _, want := range []string{
		"what fails here?",
		filepath.Join(dir, "screen.png") + " (image/png",
		filepath.Join(dir, "screen-2.png") + " (image/png",
		filepath.Join(dir, "app.log") + " (text/plain, 5 bytes)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the text lacks %q:\n%s", want, text)
		}
	}
	if data, err := os.ReadFile(filepath.Join(dir, "app.log")); err != nil || string(data) != "boom\n" {
		t.Errorf("app.log = %q, %v", data, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 3 {
		t.Errorf("the folder holds %d files, not 3", len(entries))
	}
}

func TestAMessageWithoutFilesIsItsTextAlone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "files")
	raw, err := Message{Text: "hi"}.Line(dir)
	if err != nil || string(raw) != `{"message":{"content":[{"text":"hi","type":"text"}],"role":"user"},"type":"user"}` {
		t.Errorf("line = %s, %v", raw, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("a message without files made the folder: %v", err)
	}
}

func TestAnImageTooLargeToShowIsOnlyAFile(t *testing.T) {
	big := Attachment{Name: "big.png", Type: "image/png", Data: append(png, make([]byte, maxImage)...)}
	raw, err := Message{Files: []Attachment{big}}.Line(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var line sentLine
	json.Unmarshal(raw, &line)
	if c := line.Message.Content; len(c) != 1 || c[0].Type != "text" || !strings.Contains(c[0].Text, "big.png") || strings.Contains(c[0].Text, "shown above") {
		t.Errorf("content = %+v", c)
	}
}

func TestSafeNamesStayInTheirFolder(t *testing.T) {
	for in, want := range map[string]string{
		"../../.ssh/authorized_keys":      "authorized_keys",
		`C:\Users\x\shot.png`:             "shot.png",
		".env":                            "env",
		"":                                "file",
		"..":                              "file",
		"a\x00b\nc.txt":                   "abc.txt",
		strings.Repeat("x", 200) + ".png": strings.Repeat("x", 96) + ".png",
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAHostGivesClaudeTheFilesInAFolderItMayRead(t *testing.T) {
	h, _, dir := newHost(t)
	data := h.Data
	t.Setenv("HOME", t.TempDir())
	if err := h.Start("c-1", Spec{}); err != nil {
		t.Fatal(err)
	}
	if err := h.Say("c-1", Message{Text: "look", Files: []Attachment{{Name: "notes.txt", Type: "text/plain", Data: []byte("x")}}}); err != nil {
		t.Fatal(err)
	}
	files := FilesDir(data, "c-1")
	chattest.Eventually(t, "claude to read the message", func() bool { return strings.Contains(chattest.Read(t, dir, "stdin"), "notes.txt") })
	if stdin := chattest.Read(t, dir, "stdin"); !strings.Contains(stdin, filepath.Join(files, "notes.txt")) {
		t.Errorf("claude read:\n%s", stdin)
	}
	if args := chattest.Read(t, dir, "args"); !strings.Contains(args, "--add-dir\n"+files+"\n") {
		t.Errorf("claude may not read %s:\n%s", files, args)
	}
	if err := h.Say("c-2", Message{Text: "x"}); err != ErrNotRunning {
		t.Errorf("saying to a conversation not here = %v", err)
	}
	if err := h.End("c-1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(files); !os.IsNotExist(err) {
		t.Errorf("the files stayed once it was closed: %v", err)
	}
}

func TestAFileOpensInTheBrowserOnlyAsWhatItCanShow(t *testing.T) {
	for _, c := range []struct{ name, data, want string }{
		{"shot.png", "\x89PNG\r\n\x1a\nrest", "image/png"},
		{"report.html", "<!doctype html><p>hi</p>", "text/html; charset=utf-8"},
		{"notes.md", "# Notes", "text/plain; charset=utf-8"},
		{"doc.pdf", "%PDF-1.7\n", "application/pdf"},
		{"data.bin", "\x00\x01\x02", ""},
		{"build.zip", "PK\x03\x04rest", ""},
		// An SVG that starts as XML is neither an image the browser is shown as itself nor text.
		{"chart.svg", `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`, ""},
	} {
		sniffed, _, _ := strings.Cut(http.DetectContentType([]byte(c.data)), ";")
		if got := OpensAs(c.name, sniffed); got != c.want {
			t.Errorf("OpensAs(%s, %s) = %q, want %q", c.name, sniffed, got, c.want)
		}
	}
}
