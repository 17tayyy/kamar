package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/attach"
)

// maxCaptures is the most bytes the captures of a call take in all.
const maxCaptures = 10 << 20

// captureTools are the tools that take captures by their paths on the agent's computer.
var captureTools = []string{"add_idea", "edit_idea", "create_issue", "edit_issue"}

const capturesArg = "Captures the user gave of it, by their absolute paths on this computer: PNG, JPEG, GIF or WebP images, up to 10 MB in all. " +
	"kamar keeps a copy, and the agent that carries it out sees them."

// captureArgs are the captures of a call: Read is what kamar mcp read of them on the agent's computer, in their order, when
// kamar's server is another.
type captureArgs struct {
	Captures []string      `json:"captures"`
	Read     []captureRead `json:"captures_read"`
}

type captureRead struct {
	Data []byte `json:"data,omitempty"`
	// Unread is why it could not be read there.
	Unread string `json:"unread,omitempty"`
}

// WithCaptures has a call to one of captureTools carry the captures it names, read on this computer, for a kamar's server
// that runs on another.
func WithCaptures(line []byte) []byte {
	return withArguments(line, captureTools, func(args map[string]json.RawMessage) bool {
		var paths []string
		if json.Unmarshal(args["captures"], &paths) != nil || len(paths) == 0 {
			return false
		}
		total := 0
		read := make([]captureRead, len(paths))
		for i, path := range paths {
			a, err := readCapture(path)
			if total += len(a.Data); err == nil && total > maxCaptures {
				err = errTooManyCaptures
			}
			if err != nil {
				read[i].Unread = err.Error()
				continue
			}
			read[i].Data = a.Data
		}
		args["captures_read"], _ = json.Marshal(read)
		return true
	})
}

// withArguments is a line with the arguments of its call changed by change, when it calls one of names and change says it did.
func withArguments(line []byte, names []string, change func(args map[string]json.RawMessage) bool) []byte {
	var msg message
	var p params
	if json.Unmarshal(line, &msg) != nil || msg.Method != "tools/call" || json.Unmarshal(msg.Params, &p) != nil || !slices.Contains(names, p.Name) {
		return line
	}
	var whole, ps, args map[string]json.RawMessage
	if json.Unmarshal(line, &whole) != nil || json.Unmarshal(whole["params"], &ps) != nil || json.Unmarshal(ps["arguments"], &args) != nil || args == nil || !change(args) {
		return line
	}
	ps["arguments"], _ = json.Marshal(args)
	whole["params"], _ = json.Marshal(ps)
	out, err := json.Marshal(whole)
	if err != nil {
		return line
	}
	return out
}

var errTooManyCaptures = fmt.Errorf("the captures take more than %d MB in all", maxCaptures>>20)

func readCapture(path string) (attach.Attachment, error) {
	path = strings.TrimSpace(path)
	data, err := readFile(path)
	if err != nil {
		return attach.Attachment{}, err
	}
	return asCapture(path, data)
}

func readFile(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("give the file's absolute path")
	}
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return nil, fmt.Errorf("reading %s: %v", path, err)
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("%s is no file", path)
	case info.Size() > maxCaptures:
		return nil, fmt.Errorf("%s takes more than %d MB", path, maxCaptures>>20)
	case info.Size() == 0:
		return nil, fmt.Errorf("%s is empty", path)
	}
	return os.ReadFile(path)
}

// asCapture is a file as a capture, which only an image is.
func asCapture(path string, data []byte) (attach.Attachment, error) {
	kind, _, _ := strings.Cut(http.DetectContentType(data), ";")
	if !slices.Contains([]string{"image/png", "image/jpeg", "image/gif", "image/webp"}, kind) {
		return attach.Attachment{}, fmt.Errorf("%s is no capture: it has to be a PNG, JPEG, GIF or WebP image", path)
	}
	return attach.Attachment{Name: filepath.Base(path), Type: kind, Data: data}, nil
}

// files are the captures a call names, or why one of them cannot be kept: then none is.
func (a captureArgs) files(ctx context.Context) ([]attach.Attachment, error) {
	machine, _ := ctx.Value(machineKey{}).(string)
	// A path of another computer names another file here, so only its bytes, read there, are it.
	if machine != "" && len(a.Captures) > 0 && len(a.Read) != len(a.Captures) {
		return nil, fmt.Errorf("the captures did not come from %s: its kamar is from before kamar took them, so update it there", machine)
	}
	var out []attach.Attachment
	total := 0
	for i, path := range a.Captures {
		var f attach.Attachment
		var err error
		switch {
		case len(a.Read) != len(a.Captures):
			f, err = readCapture(path)
		case a.Read[i].Unread != "":
			err = fmt.Errorf("on %s: %s", cmp.Or(machine, "this computer"), a.Read[i].Unread)
		default:
			f, err = asCapture(strings.TrimSpace(path), a.Read[i].Data)
		}
		if total += len(f.Data); err == nil && total > maxCaptures {
			err = errTooManyCaptures
		}
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}
