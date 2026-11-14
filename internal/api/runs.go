package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/strange"
)

// part is one step of what an agent or Strange does: what it says, or a tool it uses and on what.
type part struct {
	Task         string `json:"task,omitempty"`
	Conversation string `json:"conversation,omitempty"`
	Kind         string `json:"kind"`
	Text         string `json:"text,omitempty"`
	Tool         string `json:"tool,omitempty"`
	Detail       string `json:"detail,omitempty"`
}

func parts(e agent.Event) []part {
	var out []part
	for _, p := range strange.Parts(e) {
		if p.Tool != "" {
			out = append(out, part{Kind: "tool", Tool: p.Tool, Detail: detail(p.Input)})
		} else {
			out = append(out, part{Kind: "text", Text: p.Text})
		}
	}
	return out
}

// detail is what a tool works on, in a line: the command, the file, the pattern, or its arguments.
func detail(input map[string]any) string {
	for _, k := range []string{"command", "file_path", "pattern", "path", "url", "description"} {
		if v, ok := input[k].(string); ok {
			line, _, _ := strings.Cut(strings.TrimSpace(v), "\n")
			return clip(line, 200)
		}
	}
	keys := make([]string, 0, len(input))
	for k := range input {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var kv []string
	for _, k := range keys {
		if k == "items" || k == "task" {
			continue
		}
		kv = append(kv, fmt.Sprintf("%s=%v", k, input[k]))
	}
	return clip(strings.Join(kv, " "), 200)
}

type step struct {
	Name  string `json:"name"`
	Parts []part `json:"parts"`
}

// taskLog is what the agents of a task did, step by step, as their runs were logged.
func (s *Server) taskLog(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	files, _ := filepath.Glob(filepath.Join(s.Data, "runs", t.ID, "*.jsonl"))
	type run struct {
		path string
		mod  int64
	}
	var runs []run
	for _, f := range files {
		if info, err := os.Stat(f); err == nil {
			runs = append(runs, run{f, info.ModTime().UnixNano()})
		}
	}
	slices.SortFunc(runs, func(a, b run) int { return int(a.mod - b.mod) })
	steps := []step{}
	for _, rn := range runs {
		st := step{Name: strings.TrimSuffix(filepath.Base(rn.path), ".jsonl"), Parts: []part{}}
		f, err := os.Open(rn.path)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 16<<20)
		for sc.Scan() {
			line := bytes.TrimSpace(sc.Bytes())
			var head struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(line, &head) != nil || head.Type != "assistant" {
				continue
			}
			st.Parts = append(st.Parts, parts(agent.Event{Type: head.Type, Raw: line})...)
		}
		f.Close()
		steps = append(steps, st)
	}
	reply(w, http.StatusOK, map[string]any{"task": t.ID, "steps": steps})
}
