package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// seedRuns writes the logs of the agents of the done task, as Claude Code writes them, for its Session tab: two rounds,
// each with the reviewer after, with reasoning, commands and their output, reads, edits, a tool of an MCP server and
// something the user said while it ran.
func seedRuns(data, id string, now time.Time) error {
	dir := filepath.Join(data, "runs", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	type line = map[string]any
	assistant := func(blocks ...line) line {
		return line{"type": "assistant", "message": line{"role": "assistant", "content": blocks}}
	}
	text := func(s string) line { return line{"type": "text", "text": s} }
	thinking := func(s string) line { return line{"type": "thinking", "thinking": s} }
	use := func(id, name string, input line) line {
		return line{"type": "tool_use", "id": id, "name": name, "input": input}
	}
	result := func(id, out string, failed bool) line {
		return line{"type": "user", "message": line{"role": "user", "content": []line{{"type": "tool_result", "tool_use_id": id, "content": out, "is_error": failed}}}}
	}
	end := func(usd float64) line { return line{"type": "result", "subtype": "success", "total_cost_usd": usd} }
	runs := []struct {
		name  string
		lines []line
	}{
		{"implement-1", []line{
			{"type": "system", "subtype": "init", "session_id": "seed-done"},
			assistant(thinking("The greeting lives in greet.sh. I should read it and the test before changing anything.")),
			assistant(use("r1", "Read", line{"file_path": "greet.sh"})),
			result("r1", "1\techo hello\n2\techo\n3\techo hello again\n", false),
			assistant(use("b1", "Bash", line{"command": "sh test.sh", "description": "Run the checks"})),
			result("b1", "FAIL: greet() says \"hello\", want \"hola\"", true),
			assistant(use("m1", "mcp__docs__search", line{"query": "greeting language"})),
			result("m1", "README.md: the greeting is the first thing users read.", false),
			assistant(use("e1", "Edit", line{"file_path": "greet.sh", "old_string": "echo hello", "new_string": "echo hola"})),
			result("e1", "The file greet.sh has been updated.", false),
			{"type": "kamar_user", "text": "Keep the blank line between the two greetings.", "at": now.Add(-55 * time.Minute).Format(time.RFC3339)},
			assistant(text("I kept the blank line. The first greeting now says **hola**:\n\n```sh\necho hola\necho\n```")),
			end(1.84),
		}},
		{"review-1", []line{
			assistant(use("g1", "Grep", line{"pattern": "hello", "path": "."})),
			result("g1", "greet.sh:3:echo hello again", false),
			assistant(use("s1", "StructuredOutput", line{"approved": false})),
			result("s1", "ok", false),
			end(0.38),
		}},
		{"implement-2", []line{
			assistant(thinking("The reviewer found the second greeting. One more edit and the checks again.")),
			assistant(use("e2", "Edit", line{"file_path": "greet.sh", "old_string": "echo hello again", "new_string": "echo hola otra vez"})),
			result("e2", "The file greet.sh has been updated.", false),
			assistant(use("b2", "Bash", line{"command": "sh test.sh && sh greet.sh", "description": "Run the checks and the script"})),
			result("b2", "ok: 3 checks\nhola\n\nhola otra vez", false),
			assistant(text("Both greetings say hola now, and `sh test.sh` passes.\n\nVerified: ran sh greet.sh and saw hola twice.")),
			end(0.62),
		}},
		{"review-2", []line{
			assistant(use("r2", "Read", line{"file_path": "greet.sh"})),
			result("r2", "1\techo hola\n2\techo\n3\techo hola otra vez\n", false),
			assistant(use("s2", "StructuredOutput", line{"approved": true})),
			result("s2", "ok", false),
			end(0.38),
		}},
	}
	for i, r := range runs {
		var out []byte
		for _, l := range r.lines {
			b, err := json.Marshal(l)
			if err != nil {
				return err
			}
			out = append(append(out, b...), '\n')
		}
		path := filepath.Join(dir, r.name+".jsonl")
		if err := os.WriteFile(path, out, 0o600); err != nil {
			return err
		}
		// The page orders the runs by when they were written last.
		at := now.Add(time.Duration(i-len(runs)) * 10 * time.Minute)
		if err := os.Chtimes(path, at, at); err != nil {
			return err
		}
	}
	return nil
}
