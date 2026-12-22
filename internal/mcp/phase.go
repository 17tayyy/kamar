package mcp

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/agent"
)

// phases are what a running task's round goes through, in order: getting ready (its worktree and, when it has one,
// its plan), the agent at work, the gates, the agent trying its change, and the review.
var phases = []string{"setup", "work", "gates", "try", "review"}

// phaseOf says what a running task does now, and on which round, from the newest run in its log folder: plan-*,
// implement-<round>[-<n>], verify-<round>, review-<round>, and learn and notes after the last review. An implementing
// run that already has its result means the gates run.
func phaseOf(data, id string) (phase string, round int) {
	files, _ := filepath.Glob(filepath.Join(data, "runs", id, "*.jsonl"))
	var newest string
	var mod int64
	for _, f := range files {
		if info, err := os.Stat(f); err == nil && (newest == "" || info.ModTime().UnixNano() >= mod) {
			newest, mod = f, info.ModTime().UnixNano()
		}
	}
	if newest == "" {
		return "setup", 0
	}
	parts := strings.Split(strings.TrimSuffix(filepath.Base(newest), ".jsonl"), "-")
	if len(parts) > 1 {
		round, _ = strconv.Atoi(parts[1])
	}
	switch parts[0] {
	case "implement":
		if ended(newest) {
			return "gates", round
		}
		return "work", round
	case "verify":
		return "try", round
	case "review", "learn", "notes":
		return "review", round
	}
	return "setup", 0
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
