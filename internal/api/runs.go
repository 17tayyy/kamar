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
// A delta is a piece of text as it is written, which the apps show until the whole text comes.
type part struct {
	Task         string         `json:"task,omitempty"`
	Conversation string         `json:"conversation,omitempty"`
	Kind         string         `json:"kind"`
	Text         string         `json:"text,omitempty"`
	Tool         string         `json:"tool,omitempty"`
	Detail       string         `json:"detail,omitempty"`
	Input        map[string]any `json:"input,omitempty"`
}

func parts(e agent.Event) []part {
	var out []part
	for _, p := range strange.Parts(e) {
		switch {
		case p.Delta != "":
			out = append(out, part{Kind: "delta", Text: p.Delta})
		case p.Tool == "StructuredOutput":
			// How a reviewer or the learning step hands in its answer, which the apps show as a verdict or notes.
		case p.Tool != "":
			out = append(out, toolPart(p.Tool, p.Input))
		default:
			out = append(out, part{Kind: "text", Text: p.Text})
		}
	}
	return out
}

// toolPart is a tool an agent or Strange used, with what it worked on: in a line, and the short arguments it gave,
// for the apps to name it.
func toolPart(tool string, input map[string]any) part {
	p := part{Kind: "tool", Tool: tool, Detail: detail(input)}
	for k, v := range input {
		switch val := v.(type) {
		case string:
			if len(val) <= 120 && k != "task" {
				if p.Input == nil {
					p.Input = map[string]any{}
				}
				p.Input[k] = val
			}
		case float64, bool:
			if p.Input == nil {
				p.Input = map[string]any{}
			}
			p.Input[k] = val
		}
	}
	return p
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
		switch v := input[k].(type) {
		case string, float64, bool:
			kv = append(kv, fmt.Sprintf("%s=%v", k, v))
		}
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
				Text string `json:"text"`
			}
			if json.Unmarshal(line, &head) != nil {
				continue
			}
			switch head.Type {
			case "assistant":
				st.Parts = append(st.Parts, parts(agent.Event{Type: head.Type, Raw: line})...)
			case "kamar_user":
				st.Parts = append(st.Parts, part{Kind: "user", Text: head.Text})
			}
		}
		f.Close()
		steps = append(steps, st)
	}
	reply(w, http.StatusOK, map[string]any{"task": t.ID, "steps": steps})
}
