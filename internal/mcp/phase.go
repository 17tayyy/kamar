package mcp

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
)

// newestRun is the log of the newest run in a task's log folder, empty before the first.
func newestRun(data, id string) string {
	files, _ := filepath.Glob(filepath.Join(data, "runs", id, "*.jsonl"))
	var newest string
	var mod int64
	for _, f := range files {
		if info, err := os.Stat(f); err == nil && (newest == "" || info.ModTime().UnixNano() >= mod) {
			newest, mod = f, info.ModTime().UnixNano()
		}
	}
	return newest
}

// phaseOf says what a running task does now, and on which round, from the newest run in its log folder, as
// factory.RunKinds places it. An implementing run that already has its result means the gates run.
func phaseOf(data, id string) (phase string, round int) { return phaseIn(newestRun(data, id)) }

func phaseIn(newest string) (phase string, round int) {
	run, kind, round, ok := factory.RunOf(strings.TrimSuffix(filepath.Base(newest), ".jsonl"))
	switch {
	case !ok || kind.Step == "":
		return factory.StepSetup, 0
	case run == factory.RunImplement && ended(newest):
		return factory.StepGates, round
	}
	return kind.Step, round
}

// Phase is phaseOf for the rest of kamar, such as the board of its app, with the log of the run it says so from.
func Phase(data, id string) (phase string, round int, log string) {
	log = newestRun(data, id)
	phase, round = phaseIn(log)
	return phase, round, log
}

// ended says whether a run's log ends with the agent's result, or with kamar's line that no more comes of it: one that
// waits for a subagent has a line after its result that says so.
func ended(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	const tail = 64 << 10
	if info, err := f.Stat(); err == nil && info.Size() > tail {
		f.Seek(-tail, io.SeekEnd)
	}
	b, _ := io.ReadAll(f)
	b = bytes.TrimSpace(b)
	last := b[bytes.LastIndexByte(b, '\n')+1:]
	return bytes.Contains(last, []byte(`"type":"result"`)) || string(last) == agent.Over
}
