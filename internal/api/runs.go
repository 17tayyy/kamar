package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/sessionlog"
	"github.com/17tayyy/kamar/internal/strange"
)

// part is one step of what an agent or Strange does: what it says, or a tool it uses and on what.
// A delta is a piece of text as it is written, which the apps show until the whole text comes; that of a task's agent
// comes without its text, which is in the run's log.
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

// sessionStep is a run of an agent of a task as the events of its session, read from From up to Size of its log. Draft is
// what the agent is writing after them, whole: Size stays before it, for each read to give it whole again. What the user
// said meanwhile goes first in Draft, not in Events, which only give what a later read does not give again.
type sessionStep struct {
	Name   string             `json:"name"`
	From   int64              `json:"from"`
	Size   int64              `json:"size"`
	Events []sessionlog.Event `json:"events"`
	Draft  []sessionlog.Event `json:"draft,omitempty"`
}

// taskLog is what the agents of a task did, step by step, as their runs were logged. With events, it is each run as
// the events of its session, and each after=<step>:<offset> says where the app already read that run up to, to get only
// what came after.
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
	if r.URL.Query().Has("events") {
		read := map[string]int64{}
		for _, a := range r.URL.Query()["after"] {
			name, at, _ := strings.Cut(a, ":")
			if n, err := strconv.ParseInt(at, 10, 64); err == nil && n > 0 {
				read[name] = n
			}
		}
		steps := []sessionStep{}
		for _, rn := range runs {
			if st, err := sessionEvents(rn.path, read[strings.TrimSuffix(filepath.Base(rn.path), ".jsonl")]); err == nil {
				steps = append(steps, st)
			}
		}
		reply(w, http.StatusOK, map[string]any{"task": t.ID, "steps": steps})
		return
	}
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

// doingNow is the last tool the agent of a run used, as an agent event says it, read from the end of the run's log; nil
// before the first, once the run gave its result, or when what came after is longer than any tool's answer.
func doingNow(log string) *part {
	f, err := os.Open(log)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	for _, most := range []int64{64 << 10, 1 << 20} {
		from := max(info.Size()-most, 0)
		b := make([]byte, info.Size()-from)
		n, _ := f.ReadAt(b, from)
		lines := bytes.Split(b[:n], []byte("\n"))
		if from > 0 {
			// It starts halfway through a line.
			lines = lines[1:]
		}
		for _, line := range slices.Backward(lines) {
			if !bytes.Contains(line, []byte(`"tool_use"`)) && !bytes.Contains(line, []byte(`"type":"result"`)) {
				continue
			}
			var head struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(line, &head) != nil {
				continue
			}
			if head.Type == "result" {
				return nil
			}
			for _, p := range slices.Backward(parts(agent.Event{Type: head.Type, Raw: line})) {
				if p.Kind == "tool" {
					return &p
				}
			}
		}
		if from == 0 {
			return nil
		}
	}
	return nil
}

// primeReader has rd read what it needs of the lines of a log before the part read now: the calls to Skill, and the
// latest line, which may be the result of the call whose instructions come first in the part.
func primeReader(rd *sessionlog.Reader, before io.Reader) {
	br := bufio.NewReaderSize(before, 64<<10)
	var prev []byte
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			if prev != nil && bytes.Contains(prev, []byte(`"Skill"`)) {
				rd.Line(prev)
			}
			prev = bytes.TrimSpace(line)
		}
		if err != nil {
			break
		}
	}
	if prev != nil {
		rd.Line(prev)
	}
}

// sessionEvents reads the log of a run from offset on as the events of its session, up to its last whole line. An
// offset past its end reads it again from the start.
func sessionEvents(path string, offset int64) (sessionStep, error) {
	st := sessionStep{Name: strings.TrimSuffix(filepath.Base(path), ".jsonl"), Events: []sessionlog.Event{}}
	f, err := os.Open(path)
	if err != nil {
		return st, err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return st, err
	} else if offset > info.Size() {
		offset = 0
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return st, err
	}
	st.From, st.Size = offset, offset
	var rd sessionlog.Reader
	primeReader(&rd, io.NewSectionReader(f, 0, offset))
	br := bufio.NewReaderSize(f, 64<<10)
	var beforeDraft int64
	// said is what the user said since the draft started.
	var said []sessionlog.Event
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			break
		}
		start := st.Size
		st.Size += int64(len(line))
		line = bytes.TrimSpace(line)
		var head struct {
			Type string    `json:"type"`
			Text string    `json:"text"`
			At   time.Time `json:"at"`
			// Came is when the line came, zero in the logs of before kamar kept it.
			Came time.Time `json:"kamar_at"`
		}
		if json.Unmarshal(line, &head) != nil {
			continue
		}
		if head.Type == "kamar_user" {
			e := sessionlog.Event{Kind: sessionlog.User, Text: head.Text, At: head.At}
			if len(st.Draft) > 0 {
				said = append(said, e)
			} else {
				st.Events = append(st.Events, e)
			}
			continue
		}
		for _, e := range rd.Line(line).Events {
			e.At = head.Came
			n := len(st.Draft)
			switch {
			case e.Kind != sessionlog.Delta:
				st.Events, st.Draft, said = append(append(st.Events, said...), e), nil, nil
			case n > 0 && st.Draft[n-1].Block == e.Block:
				st.Draft[n-1].Text += e.Text
			default:
				if n == 0 {
					beforeDraft = start
				}
				st.Draft = append(st.Draft, e)
			}
		}
	}
	if len(st.Draft) > 0 {
		st.Size, st.Draft = beforeDraft, append(said, st.Draft...)
	}
	return st, nil
}
