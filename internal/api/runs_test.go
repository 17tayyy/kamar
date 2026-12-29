package api

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/sessionlog"
)

func TestASkillsInstructionsGoWithItsCallWhenTheLogIsReadInParts(t *testing.T) {
	head := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"s-1","name":"Skill","input":{"skill":"greet"}}]}}` + "\n" +
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"s-1","content":"Launching skill: greet"}]}}` + "\n"
	tail := `{"type":"user","isSynthetic":true,"message":{"content":[{"type":"text","text":"# Greet"}]}}` + "\n" +
		`{"type":"user","isMeta":true,"message":{"content":"<system-reminder>x</system-reminder>"}}` + "\n"
	path := filepath.Join(t.TempDir(), "implement-1.jsonl")
	if err := os.WriteFile(path, []byte(head+tail), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := sessionEvents(path, int64(len(head)))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Events) != 1 || st.Events[0].Kind != sessionlog.ToolDetail || st.Events[0].ToolID != "s-1" || st.Events[0].Text != "# Greet" {
		t.Errorf("read from the instructions on: %+v", st.Events)
	}
}

func TestALogSaysWhenEachEventCameAndWhatTheAgentIsWriting(t *testing.T) {
	line := func(second int, rest string) string {
		return fmt.Sprintf(`{"kamar_at":"2026-12-22T09:00:%02d.000Z",%s}`, second, rest) + "\n"
	}
	delta := func(second int, text string) string {
		return line(second, `"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"`+text+`"}}`)
	}
	message := func(text string) string {
		return `"type":"assistant","message":{"content":[{"type":"text","text":"` + text + `"}]}`
	}
	path := filepath.Join(t.TempDir(), "implement-1.jsonl")
	write := func(s string) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	old := "{" + message("An old line") + "}\n"
	first := old + line(1, message("Reading it"))
	write(first + delta(2, "The gree"))
	st, err := sessionEvents(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Events) != 2 || !st.Events[0].At.IsZero() || st.Events[1].At.Format(time.TimeOnly) != "09:00:01" {
		t.Errorf("events = %+v", st.Events)
	}
	if st.Size != int64(len(first)) || len(st.Draft) != 1 || st.Draft[0].Text != "The gree" || st.Draft[0].Block != sessionlog.Text {
		t.Errorf("read up to %d of %d, with the draft %+v", st.Size, len(first), st.Draft)
	}
	write(delta(3, "ting says "))
	if st, _ = sessionEvents(path, st.Size); len(st.Events) != 0 || len(st.Draft) != 1 || st.Draft[0].Text != "The greeting says " || st.Size != int64(len(first)) {
		t.Errorf("as it grows: %+v", st)
	}
	write(line(4, message("The greeting says hola")))
	if st, _ = sessionEvents(path, st.Size); len(st.Events) != 1 || st.Events[0].Text != "The greeting says hola" || st.Draft != nil {
		t.Errorf("once whole: %+v", st)
	}
	if info, _ := os.Stat(path); st.Size != info.Size() {
		t.Errorf("read up to %d of %d", st.Size, info.Size())
	}
}

func TestWhatTheUserSaysWhileTheAgentWritesIsGivenOnce(t *testing.T) {
	delta := func(text string) string {
		return `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"` + text + `"}}}` + "\n"
	}
	said := `{"type":"kamar_user","text":"In Spanish","at":"2026-12-22T09:00:03Z"}` + "\n"
	path := filepath.Join(t.TempDir(), "implement-1.jsonl")
	log := delta("The gree") + said + delta("ting ")
	// read is what a read of the log gives, from where the last one read up to.
	var from int64
	read := func() (events, draft string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(log), 0o600); err != nil {
			t.Fatal(err)
		}
		st, err := sessionEvents(path, from)
		if err != nil {
			t.Fatal(err)
		}
		from = st.Size
		texts := func(es []sessionlog.Event) (s string) {
			for _, e := range es {
				s += e.Kind + ":" + e.Text + "|"
			}
			return s
		}
		return texts(st.Events), texts(st.Draft)
	}
	for range 2 {
		if events, draft := read(); events != "" || draft != "user:In Spanish|delta:The greeting |" || from != 0 {
			t.Errorf("while it writes: events %q, draft %q, up to %d", events, draft, from)
		}
	}
	log += `{"type":"assistant","message":{"content":[{"type":"text","text":"The greeting says hola"}]}}` + "\n"
	if events, draft := read(); events != "user:In Spanish|text:The greeting says hola|" || draft != "" || from != int64(len(log)) {
		t.Errorf("once whole: events %q, draft %q, up to %d of %d", events, draft, from, len(log))
	}
	if events, draft := read(); events != "" || draft != "" {
		t.Errorf("read again: events %q, draft %q", events, draft)
	}
}
