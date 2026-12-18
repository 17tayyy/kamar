package chat

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Attachment is a file the user attached to a message, whole.
type Attachment struct {
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	Data []byte `json:"data"`
}

// File is an attachment as a conversation's events keep it: what the apps show and fetch it by.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	Size int    `json:"size"`
}

// Message is what the user says to a conversation, with the files attached to it.
type Message struct {
	Text  string       `json:"text"`
	Files []Attachment `json:"files,omitempty"`
}

// maxImage is the largest image Claude reads as an image block: the API takes up to 5 MB of base64.
const maxImage = 3_750_000

// imageTypes are the images Claude reads as image blocks; any other file it reads from the conversation's folder.
var imageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// AsImage says whether Claude is shown the attachment as an image, besides reading it from its folder.
func (a Attachment) AsImage() bool { return imageTypes[a.Type] && len(a.Data) <= maxImage }

// OpensAs is the type a file of a conversation opens with in the browser, as its name and the type its first bytes
// sniff as say: an image as itself, a PDF, an HTML page or text; empty for one that only downloads.
func OpensAs(name, sniffed string) string {
	byName, _, _ := strings.Cut(mime.TypeByExtension(strings.ToLower(filepath.Ext(name))), ";")
	switch {
	case imageTypes[sniffed]:
		return sniffed
	case sniffed == "application/pdf" || byName == "application/pdf":
		return "application/pdf"
	case sniffed == "text/html" || byName == "text/html":
		return "text/html; charset=utf-8"
	case sniffed == "text/plain" || strings.HasPrefix(byName, "text/"):
		return "text/plain; charset=utf-8"
	}
	return ""
}

// FilesDir is the folder where the attachments of the conversation id are on the computer that runs it, outside its
// worktree so that they never reach the repository.
func FilesDir(data, id string) string { return filepath.Join(data, "chat-files", id) }

// SafeName is a file's name the user gave as a name of one file in a folder: no folders, nothing hidden, and short.
func SafeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == 0 || unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if r := []rune(name); len(r) > 100 {
		ext := filepath.Ext(name)
		if len([]rune(ext)) > 12 {
			ext = ""
		}
		name = string(r[:100-len([]rune(ext))]) + ext
	}
	if name == "" {
		name = "file"
	}
	return name
}

// Line writes m's files to dir, under names no other file there has, and is m as Claude Code reads it: the images
// as image blocks, and the text with the path of each file.
func (m Message) Line(dir string) ([]byte, error) {
	if len(m.Files) == 0 {
		return userLine([]any{map[string]string{"type": "text", "text": m.Text}}), nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	var blocks []any
	var listed []string
	for _, a := range m.Files {
		path, err := writeNew(dir, SafeName(a.Name), a.Data)
		if err != nil {
			return nil, err
		}
		what := a.Type
		if what == "" {
			what = "file"
		}
		what += ", " + size(len(a.Data))
		if a.AsImage() {
			blocks = append(blocks, map[string]any{"type": "image", "source": map[string]string{"type": "base64", "media_type": a.Type,
				"data": base64.StdEncoding.EncodeToString(a.Data)}})
			what += shownAsImage
		}
		listed = append(listed, fmt.Sprintf("- %s (%s)", path, what))
	}
	text := strings.TrimSpace(m.Text)
	if text != "" {
		text += "\n\n"
	}
	text += "Files the user attached, saved where you can read them:\n" + strings.Join(listed, "\n")
	return userLine(append(blocks, map[string]string{"type": "text", "text": text})), nil
}

// shownAsImage is what the list of the files says of one the user's line shows as an image too.
const shownAsImage = "; also shown above as an image"

func userLine(content []any) []byte {
	line, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
	return line
}

// writeNew writes data to name in dir, or to name with a number when dir has a file called so, and returns its path.
func writeNew(dir, name string, data []byte) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		try := name
		if i > 1 {
			try = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		path := filepath.Join(dir, try)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return path, err
	}
	return "", fmt.Errorf("%s holds too many files called %s", dir, name)
}

func size(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
