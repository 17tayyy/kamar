package agent

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// asks says kamar answers the permissions the run asks for, instead of Claude Code denying them all as dontAsk does.
func (s Spec) asks() bool { return len(s.Writable) > 0 && !s.Bypass }

// answer is kamar's reply to a control request in line, or nil when the line is no request with an id to reply to.
// A request for a tool's permission that kamar cannot read is denied.
func (s Spec) answer(line []byte) []byte {
	var head struct {
		Type string `json:"type"`
		ID   string `json:"request_id"`
	}
	if json.Unmarshal(line, &head) != nil || head.Type != "control_request" || head.ID == "" {
		return nil
	}
	var req struct {
		Request struct {
			Subtype string          `json:"subtype"`
			Tool    string          `json:"tool_name"`
			Input   json.RawMessage `json:"input"`
		} `json:"request"`
	}
	readable := json.Unmarshal(line, &req) == nil
	var resp map[string]any
	switch {
	case readable && req.Request.Subtype != "can_use_tool":
		resp = map[string]any{"subtype": "error", "request_id": head.ID, "error": "kamar does not answer " + req.Request.Subtype}
	case readable && s.mayWrite(req.Request.Tool, req.Request.Input):
		resp = map[string]any{"subtype": "success", "request_id": head.ID,
			"response": map[string]any{"behavior": "allow", "updatedInput": req.Request.Input}}
	default:
		resp = map[string]any{"subtype": "success", "request_id": head.ID,
			"response": map[string]any{"behavior": "deny", "message": "kamar denies this: nobody is there to allow it"}}
	}
	out, _ := json.Marshal(map[string]any{"type": "control_response", "response": resp})
	return out
}

// mayWrite says the use is Edit or Write of a file that is, once its links are followed, inside one of the Writable
// folders of Dir. Anything it cannot tell for sure is denied.
func (s Spec) mayWrite(tool string, input json.RawMessage) bool {
	if tool != "Edit" && tool != "Write" {
		return false
	}
	var in struct {
		Path *string `json:"file_path"`
	}
	if json.Unmarshal(input, &in) != nil || in.Path == nil || !filepath.IsAbs(*in.Path) || s.Dir == "" {
		return false
	}
	root, err := filepath.EvalSymlinks(s.Dir)
	if err != nil {
		return false
	}
	path, err := resolve(*in.Path)
	if err != nil {
		return false
	}
	for _, w := range s.Writable {
		w = filepath.Clean(w)
		if filepath.IsAbs(w) || w == "." || w == ".." || strings.HasPrefix(w, ".."+string(filepath.Separator)) {
			continue
		}
		if rel, err := filepath.Rel(filepath.Join(root, w), path); err == nil && rel != "." && filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}

// resolve is path with every link of the part of it that exists followed; the rest, which does not exist yet, is
// kept as it is.
func resolve(path string) (string, error) {
	path = filepath.Clean(path)
	var rest []string
	for {
		real, err := filepath.EvalSymlinks(path)
		if err == nil {
			return filepath.Join(append([]string{real}, rest...)...), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if _, lerr := os.Lstat(path); lerr == nil {
			return "", err
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", err
		}
		rest = append([]string{filepath.Base(path)}, rest...)
		path = parent
	}
}
