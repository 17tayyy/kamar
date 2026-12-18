package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/17tayyy/kamar/internal/chat"
)

// maxShownFile is the largest file show_file takes.
const maxShownFile = 10 << 20

var showFileTool = tool{
	Name:  "show_file",
	Title: "Show the user a file of yours",
	Description: "In a conversation of kamar's app, show the user a file you made or found, such as an image, an HTML page, " +
		"a PDF or anything else, as a card in the conversation, which the user opens beside it or downloads. Give its " +
		"absolute path on this computer; kamar keeps a copy with the conversation, as it does with the files the user " +
		"attaches, so show the file once it is as the user should see it. Up to 10 MB. It changes nothing in kamar.",
	InputSchema: object([]string{"path"}, map[string]any{
		"path":  str("The file's absolute path on this computer."),
		"title": str("A short title for the card, when the file's name does not say what it is."),
	}),
	Annotations: readOnly,
	run:         showFile,
}

func init() { tools = append(tools, showFileTool) }

// ShownFile is what show_file hands the app: the file it kept with the conversation, as the conversation's files go.
type ShownFile struct {
	File  string `json:"file"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	Size  int    `json:"size"`
	Title string `json:"title,omitempty"`
	// Opens says the browser shows it beside the thread, as kamar's server serves it; otherwise it only downloads.
	Opens bool `json:"opens"`
}

type fileArgs struct {
	Path  string `json:"path"`
	Title string `json:"title,omitempty"`
	// Data is the file's bytes, which kamar mcp reads on the agent's computer when kamar's server is another.
	Data []byte `json:"data,omitempty"`
	// Unread is why kamar mcp could not read the file there, for the server to tell the agent.
	Unread string `json:"unread,omitempty"`
}

func readShown(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("give the file's absolute path")
	}
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return nil, fmt.Errorf("reading %s: %v", path, err)
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("%s is no file", path)
	case info.Size() > maxShownFile:
		return nil, fmt.Errorf("%s takes more than %d MB", path, maxShownFile>>20)
	case info.Size() == 0:
		return nil, fmt.Errorf("%s is empty", path)
	}
	return os.ReadFile(path)
}

// WithFile has a call to show_file carry the file it names, read on this computer, for a kamar's server that runs on
// another, or why it could not be read, which the server tells the agent; any other line goes as it came.
func WithFile(line []byte) []byte {
	var msg message
	var p params
	if json.Unmarshal(line, &msg) != nil || msg.Method != "tools/call" || json.Unmarshal(msg.Params, &p) != nil || p.Name != showFileTool.Name {
		return line
	}
	var a fileArgs
	if json.Unmarshal(p.Arguments, &a) != nil || len(a.Data) > 0 {
		return line
	}
	data, err := readShown(strings.TrimSpace(a.Path))
	var whole map[string]json.RawMessage
	var ps map[string]json.RawMessage
	if json.Unmarshal(line, &whole) != nil || json.Unmarshal(whole["params"], &ps) != nil {
		return line
	}
	if err != nil {
		a.Unread = err.Error()
	} else {
		a.Data = data
	}
	ps["arguments"], _ = json.Marshal(a)
	whole["params"], _ = json.Marshal(ps)
	out, err := json.Marshal(whole)
	if err != nil {
		return line
	}
	return out
}

func showFile(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a fileArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	a.Path = strings.TrimSpace(a.Path)
	if a.Path == "" {
		return nil, errors.New("path is required")
	}
	id := s.chat(ctx)
	if id == "" || s.Data == "" {
		return nil, errors.New("show_file shows a file only in a conversation of kamar's app")
	}
	data := a.Data
	if len(data) == 0 {
		// A call from another computer names a path of that computer: this one's file of the same path is another, and
		// may be one of kamar's own.
		if machine, _ := ctx.Value(machineKey{}).(string); machine != "" && a.Unread != "" {
			return nil, fmt.Errorf("on %s: %s", machine, a.Unread)
		} else if machine != "" {
			// A kamar mcp from before sends no reason.
			return nil, fmt.Errorf("%s could not be read on %s, or takes more than %d MB there", a.Path, machine, maxShownFile>>20)
		}
		var err error
		if data, err = readShown(a.Path); err != nil {
			return nil, err
		}
	}
	if len(data) > maxShownFile {
		return nil, fmt.Errorf("the file takes more than %d MB", maxShownFile>>20)
	}
	name := chat.SafeName(filepath.Base(a.Path))
	dir := filepath.Join(s.Data, "chat-attachments", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	fid := hex.EncodeToString(b) + "-" + name
	if err := os.WriteFile(filepath.Join(dir, fid), data, 0o600); err != nil {
		return nil, err
	}
	sniffed, _, _ := strings.Cut(http.DetectContentType(data), ";")
	shown := ShownFile{File: fid, Name: name, Type: typeOf(name, data), Size: len(data), Title: strings.TrimSpace(a.Title)}
	shown.Opens = chat.OpensAs(name, sniffed) != ""
	return shown, nil
}

// typeOf is a file's type as its bytes say, or as its name does when they say only that it is text or bytes.
func typeOf(name string, data []byte) string {
	sniffed, _, _ := strings.Cut(http.DetectContentType(data), ";")
	if sniffed != "text/plain" && sniffed != "application/octet-stream" {
		return sniffed
	}
	if byName, _, _ := strings.Cut(mime.TypeByExtension(filepath.Ext(name)), ";"); byName != "" {
		return byName
	}
	return sniffed
}
