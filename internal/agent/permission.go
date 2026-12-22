package agent

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// asks says kamar answers the permissions the run asks for, instead of Claude Code denying them all as dontAsk does.
func (s Spec) asks() bool { return (len(s.Writable) > 0 || s.AllowRest) && !s.Bypass }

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
	case readable && (s.mayWrite(req.Request.Tool, req.Request.Input) || s.allowsRest(req.Request.Tool, req.Request.Input)):
		resp = map[string]any{"subtype": "success", "request_id": head.ID,
			"response": map[string]any{"behavior": "allow", "updatedInput": req.Request.Input}}
	default:
		resp = map[string]any{"subtype": "success", "request_id": head.ID,
			"response": map[string]any{"behavior": "deny", "message": "kamar denies this: nobody is there to allow it"}}
	}
	out, _ := json.Marshal(map[string]any{"type": "control_response", "response": resp})
	return out
}

// ruled are the tools whose uses Allowed settles, those of files by folder and those of a terminal whole: what Claude
// Code still asks for of them is a file out of the run's folders or one it protects, such as .claude/settings.json.
var ruled = []string{"Read", "Edit", "Write", "Glob", "Grep", "Bash", "PowerShell"}

// pathFields are the inputs in which Claude Code's tools name a file.
var pathFields = []string{"file_path", "notebook_path", "filePath", "path"}

// unanswered are what Claude Code asks for as a tool and nobody is there to settle: a question to the user, and the way
// out to a host that the sandbox's settings, the repository's or the user's, do not allow.
var unanswered = []string{"AskUserQuestion", "SandboxNetworkAccess"}

// allowsRest says AllowRest opens the use of a tool that is in no list. The ruled tools stay closed, and so do the
// denied ones, those of MCP servers, which only Allowed opens, and the unanswered. A use that names a file is allowed
// only for one works takes.
func (s Spec) allowsRest(tool string, input json.RawMessage) bool {
	if !s.AllowRest || tool == "" || strings.HasPrefix(tool, "mcp__") ||
		slices.Contains(unanswered, tool) || slices.Contains(ruled, tool) || slices.Contains(s.Denied, tool) {
		return false
	}
	var in map[string]json.RawMessage
	if json.Unmarshal(input, &in) != nil {
		return false
	}
	for _, field := range pathFields {
		raw, ok := in[field]
		if !ok {
			continue
		}
		var path string
		if json.Unmarshal(raw, &path) != nil || !s.works(path) {
			return false
		}
	}
	return true
}

// roots are the worktrees the run works in, with their links followed: Dir and each one its subagents have in Worktrees.
func (s Spec) roots() []string {
	if s.Dir == "" {
		return nil
	}
	dirs := []string{s.Dir}
	if s.Worktrees != "" {
		entries, _ := os.ReadDir(s.Worktrees)
		for _, e := range entries {
			if e.IsDir() {
				dirs = append(dirs, filepath.Join(s.Worktrees, e.Name()))
			}
		}
	}
	var out []string
	for _, d := range dirs {
		if root, err := filepath.EvalSymlinks(d); err == nil {
			out = append(out, root)
		}
	}
	return out
}

// works says path is a file of one of the run's worktrees, once its links are followed, out of its hidden folders, such
// as .claude and .git.
func (s Spec) works(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	real, err := resolve(path)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(s.roots(), func(root string) bool {
		rel, err := filepath.Rel(root, real)
		return err == nil && filepath.IsLocal(rel) && !slices.ContainsFunc(strings.Split(rel, string(filepath.Separator)),
			func(part string) bool { return part != "." && strings.HasPrefix(part, ".") })
	})
}

// mayWrite says the use is Edit or Write of a file that is, once its links are followed, inside one of the Writable
// folders of Dir or of a subagent's worktree. Anything it cannot tell for sure is denied.
func (s Spec) mayWrite(tool string, input json.RawMessage) bool {
	if tool != "Edit" && tool != "Write" {
		return false
	}
	var in struct {
		Path *string `json:"file_path"`
	}
	if json.Unmarshal(input, &in) != nil || in.Path == nil || !filepath.IsAbs(*in.Path) {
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
		for _, root := range s.roots() {
			if rel, err := filepath.Rel(filepath.Join(root, w), path); err == nil && rel != "." && filepath.IsLocal(rel) {
				return true
			}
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
