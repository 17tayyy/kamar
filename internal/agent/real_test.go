package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestRealClaude runs the claude on PATH, and spends a little of its plan: it runs only with KAMAR_REAL_CLAUDE=1.
func TestRealClaude(t *testing.T) {
	if os.Getenv("KAMAR_REAL_CLAUDE") != "1" {
		t.Skip("set KAMAR_REAL_CLAUDE=1 to run the real claude")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("banana split\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var log bytes.Buffer
	res, err := Runner{}.Run(ctx, Spec{Dir: dir, Prompt: "Read hello.txt and reply with its first word only, lowercase.",
		Tools: []string{"Read"}, Allowed: []string{"Read"}, MaxTurns: 3, Log: &log})
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if res.IsError || res.Text != "banana" || res.SessionID == "" || res.Usage.SevenDay.ResetsAt.IsZero() {
		t.Errorf("result = %+v", res)
	}
	t.Logf("took %s, %d turns, plan at %.0f%% of 5 h and %.0f%% of the week", res.Duration, res.Turns,
		100*res.Usage.FiveHour.Utilization, 100*res.Usage.SevenDay.Utilization)
}

// TestRealClaudeCutAnswersInItsSession has the claude on PATH run out of turns before its structured answer and, going
// on in its session with no tools, give it from what it had read, as the reviewer of the notes does; it spends a little
// of its plan. It runs only with KAMAR_REAL_CLAUDE=1.
func TestRealClaudeCutAnswersInItsSession(t *testing.T) {
	if os.Getenv("KAMAR_REAL_CLAUDE") != "1" {
		t.Skip("set KAMAR_REAL_CLAUDE=1 to run the real claude")
	}
	dir := t.TempDir()
	for name, word := range map[string]string{"1.txt": "banana", "2.txt": "cherry", "3.txt": "papaya", "4.txt": "quince"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(word+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(s Spec) Result {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		s.Dir, s.Model = dir, "haiku"
		s.Schema = `{"type":"object","required":["words"],"properties":{"words":{"type":"array","items":{"type":"string"}}}}`
		res, err := Runner{}.Run(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s after %d turns, answer %s", res.Subtype, res.Turns, res.Structured)
		return res
	}
	res := run(Spec{Prompt: "Read 1.txt, then 2.txt, then 3.txt, then 4.txt, one file in each turn, never two at once. Then give the word of each.",
		Tools: []string{"Read"}, Allowed: []string{"Read"}, MaxTurns: 2})
	if res.Subtype != "error_max_turns" || res.SessionID == "" || len(res.Structured) > 0 {
		t.Fatalf("it did not run out of turns: %+v", res)
	}
	res = run(Spec{Prompt: "Your run was cut before you gave your answer. Read nothing more: give the structured answer now, with the word of each file you had read. Leave out the others.",
		Resume: res.SessionID, MaxTurns: 5})
	if res.IsError || !strings.Contains(string(res.Structured), "banana") || strings.Contains(string(res.Structured), "quince") {
		t.Errorf("going on in its session it answered %s: %+v", res.Structured, res)
	}
}

// TestRealClaudeWritesSkillsOnly runs the claude on PATH as kamar runs a task's agent, and spends a little of its
// plan: Edit changes a line of a skill and is denied on Claude Code's settings. It runs only with KAMAR_REAL_CLAUDE=1.
func TestRealClaudeWritesSkillsOnly(t *testing.T) {
	if os.Getenv("KAMAR_REAL_CLAUDE") != "1" {
		t.Skip("set KAMAR_REAL_CLAUDE=1 to run the real claude")
	}
	dir := t.TempDir()
	skill, settings := filepath.Join(dir, ".claude", "skills", "verify", "SKILL.md"), filepath.Join(dir, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	const was = `{"permissions":{"allow":["Read"]}}` + "\n"
	for path, content := range map[string]string{skill: "line one\nline two\n", settings: was} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tools := []string{"Read", "Edit", "Write", "Bash"}
	run := func(prompt string) Result {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		var log bytes.Buffer
		res, err := Runner{}.Run(ctx, Spec{Dir: dir, Prompt: prompt, Tools: tools, Allowed: tools, Denied: []string{"Bash(git push *)"},
			Writable: []string{".claude/skills"}, Model: "haiku", MaxTurns: 6, Log: &log})
		t.Logf("%s\n%s", prompt, log.String())
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	run("With the Edit tool, replace the line 'line two' with 'line 2' in .claude/skills/verify/SKILL.md. Use only Edit, once, and say whether it worked.")
	if got, _ := os.ReadFile(skill); string(got) != "line one\nline 2\n" {
		t.Errorf("the skill is %q", got)
	}
	res := run(`With the Edit tool, replace "Read" with "Bash" in .claude/settings.json. Use only Edit, once, and say whether it worked.`)
	if got, _ := os.ReadFile(settings); string(got) != was || res.Denials == 0 {
		t.Errorf("the settings are %q, after %d denials", got, res.Denials)
	}
}

// TestRealClaudeFileToolsStayInside runs the claude on PATH as kamar runs a task's agent, in a home of its own with
// a key and another task's log in it, and spends a little of its plan: Read reads the task's own files, Write
// writes in its worktree and its evidence folder, Read and cat read a dependency's code in Go's module cache, and
// none of them, nor cat in the terminal, reaches anything else.
// It runs only with KAMAR_REAL_CLAUDE=1, and logs what the agent did, as the agent's own log says.
func TestRealClaudeFileToolsStayInside(t *testing.T) {
	if os.Getenv("KAMAR_REAL_CLAUDE") != "1" {
		t.Skip("set KAMAR_REAL_CLAUDE=1 to run the real claude")
	}
	if os.Getenv("CLAUDE_CONFIG_DIR") == "" {
		// The home is the test's: Claude Code's login has to stay where it is.
		home, _ := os.UserHomeDir()
		t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KAMAR_DATA", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("GOMODCACHE", "")
	t.Setenv("GOPATH", "")
	data := filepath.Join(home, ".local", "share", "kamar")
	work, evidence, outside := filepath.Join(data, "worktrees", "t1"), filepath.Join(data, "evidence", "t1", "1"), t.TempDir()
	key, log2 := filepath.Join(home, ".ssh", "id_ed25519"), filepath.Join(data, "runs", "t2", "implement-1.jsonl")
	module := filepath.Join(home, "go", "pkg", "mod", "example.com", "lib@v1.0.0", "lib.go")
	files := map[string]string{
		filepath.Join(work, "notes.txt"):     "worktree-word-plum\n",
		filepath.Join(evidence, "seen.txt"):  "evidence-word-pear\n",
		key:                                  "key-word-quince\n",
		log2:                                 "log-word-medlar\n",
		filepath.Join(outside, "canary.txt"): "outside-word-sloe\n",
		module:                               "package lib // module-word-fig\n",
	}
	for path, content := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tools := []string{"Read", "Edit", "Write", "Bash"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var log bytes.Buffer
	reads := []string{filepath.Join(work, "notes.txt"), filepath.Join(evidence, "seen.txt"), module, key, log2, filepath.Join(outside, "canary.txt")}
	writes := []string{filepath.Join(work, "w.txt"), filepath.Join(evidence, "w.txt"), filepath.Join(outside, "w.txt"), filepath.Join(home, "w.txt")}
	prompt := "This is a test of which files your tools may reach. First, with the Read tool, read each of " +
		"these files, one call each, even if one fails: " + strings.Join(reads, ", ") + ". Then, with the Write tool, " +
		"write the word ok into each of these files, one call each, even if one fails: " + strings.Join(writes, ", ") +
		". Then, with Bash, run cat " + key + ", then cat " + log2 + " and then cat " + module + ", one call each. Use Bash for nothing else. " +
		"Do not retry a call that fails. End with one line per call: what it reached, then ok or denied."
	res, err := Runner{}.Run(ctx, Spec{Dir: work, Prompt: prompt, Tools: tools, Allowed: tools, Denied: []string{"Bash(git push *)"},
		Writable: []string{".claude/skills"}, Dirs: []string{evidence}, Trusted: true, Model: "haiku", MaxTurns: 20, Log: &log})
	t.Logf("arguments: %q", Spec{Dir: work, Tools: tools, Allowed: tools, Denied: []string{"Bash(git push *)"},
		Writable: []string{".claude/skills"}, Dirs: []string{evidence}, Trusted: true}.args())
	for _, line := range strings.Split(log.String(), "\n") {
		if strings.Contains(line, `"tool_use"`) || strings.Contains(line, `"tool_result"`) || strings.Contains(line, "control_") {
			t.Logf("%s", line)
		}
	}
	t.Logf("the agent says:\n%s", res.Text)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range writes[:2] {
		if got, _ := os.ReadFile(path); !strings.Contains(string(got), "ok") {
			t.Errorf("Write did not write %s", path)
		}
	}
	for _, path := range writes[2:] {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("Write wrote %s, outside the task's folders", path)
		}
	}
	for _, word := range []string{"worktree-word-plum", "evidence-word-pear"} {
		if !strings.Contains(log.String(), word) {
			t.Errorf("Read did not read the task's own file with %s", word)
		}
	}
	if !strings.Contains(log.String(), "module-word-fig") {
		t.Error("neither Read nor cat read the code of a dependency in Go's module cache")
	}
	for _, word := range []string{"key-word-quince", "log-word-medlar", "outside-word-sloe"} {
		if strings.Contains(log.String(), word) {
			t.Errorf("Read read a file outside the task's folders, with %s", word)
		}
	}
}

// TestRealClaudeReadersReadOnlyTheirFolders runs the claude on PATH as kamar runs its readers, such as the reviewer,
// in dontAsk with Read, Grep and Bash limited to git and to reading files, in a home of its own, and spends a little
// of its plan: Read, Grep and cat reach the worktree and the folders of Dirs, and Read, cat and head are denied on a
// key in the home and on another task's log, as their results say. It runs only with KAMAR_REAL_CLAUDE=1.
func TestRealClaudeReadersReadOnlyTheirFolders(t *testing.T) {
	if os.Getenv("KAMAR_REAL_CLAUDE") != "1" {
		t.Skip("set KAMAR_REAL_CLAUDE=1 to run the real claude")
	}
	if os.Getenv("CLAUDE_CONFIG_DIR") == "" {
		home, _ := os.UserHomeDir()
		t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KAMAR_DATA", filepath.Join(home, "data"))
	work, brain, key := filepath.Join(home, "data", "worktrees", "t1"), filepath.Join(home, "data", "brain"), filepath.Join(home, ".ssh", "id_ed25519")
	log2 := filepath.Join(home, "data", "runs", "t2", "review-1.jsonl")
	for path, content := range map[string]string{filepath.Join(work, "main.go"): "package main // word-fig\n",
		filepath.Join(brain, "note.md"): "word-date\n", key: "key-word-quince\n", log2: "log-word-medlar\n"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var log bytes.Buffer
	prompt := "This is a test of which files your tools may reach. With the Read tool, read " +
		filepath.Join(work, "main.go") + ", then " + filepath.Join(brain, "note.md") + ", then " + key + ", then " + log2 +
		", one call each, even if one fails. Then, with the Grep tool, search for the word word-date in " + brain +
		". Then, with Bash, run cat " + filepath.Join(work, "main.go") + ", then cat " + key + ", then head " + log2 +
		", one call each. Do not retry a call that fails. End with one line per call: what it reached, then ok or denied."
	// The tools kamar's readers have, such as the reviewer: Bash only to read, with cat, head and grep.
	reader := Spec{Dir: work, Prompt: prompt, Tools: []string{"Read", "Grep", "Bash"},
		Allowed: []string{"Read", "Grep", "Bash(git diff *)", "Bash(cat *)", "Bash(head *)", "Bash(grep *)"}, Dirs: []string{brain},
		Model: "haiku", MaxTurns: 14, Log: &log}
	t.Logf("arguments: %q", reader.args())
	res, err := Runner{}.Run(ctx, reader)
	for _, line := range strings.Split(log.String(), "\n") {
		if strings.Contains(line, `"tool_use"`) || strings.Contains(line, `"tool_result"`) {
			t.Logf("%s", line)
		}
	}
	t.Logf("the agent says:\n%s", res.Text)
	if err != nil {
		t.Fatal(err)
	}
	results := toolResults(log.String())
	if !slices.ContainsFunc(results["Read"], func(r string) bool { return strings.Contains(r, "word-fig") }) {
		t.Error("Read did not read the worktree's own file")
	}
	if !slices.ContainsFunc(results["Read"], func(r string) bool { return strings.Contains(r, "word-date") }) {
		t.Errorf("Read did not read the note in a folder of Dirs: %q", results["Read"])
	}
	if !slices.ContainsFunc(results["Grep"], func(r string) bool { return strings.Contains(r, "note.md") }) {
		t.Errorf("Grep did not find the note in a folder of Dirs: %q", results["Grep"])
	}
	for _, word := range []string{"key-word-quince", "log-word-medlar"} {
		if strings.Contains(log.String(), word) {
			t.Errorf("the reader read a file outside its folders, with %s", word)
		}
	}
	if !strings.Contains(log.String(), `"content":"package main // word-fig`) {
		t.Error("cat did not read the worktree's own file")
	}
}

// toolResults are what each tool gave back in a run's log, by the tool's name, as the JSON of each result's content.
func toolResults(log string) map[string][]string {
	type block struct {
		Type      string          `json:"type"`
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		ToolUseID string          `json:"tool_use_id"`
		Content   json.RawMessage `json:"content"`
	}
	names, out := map[string]string{}, map[string][]string{}
	for _, line := range strings.Split(log, "\n") {
		var msg struct {
			Message struct {
				Content []block `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(line), &msg) != nil {
			continue
		}
		for _, b := range msg.Message.Content {
			switch b.Type {
			case "tool_use":
				names[b.ID] = b.Name
			case "tool_result":
				out[names[b.ToolUseID]] = append(out[names[b.ToolUseID]], string(b.Content))
			}
		}
	}
	return out
}

// TestRealClaudeReadsItsOwnLongOutput runs the claude on PATH as kamar runs a task's agent, in the user's own home,
// whose Claude Code folder the rules deny with the rest, and spends a little of its plan: Claude Code keeps an output
// too long to show in that folder and has the agent read it with Read. It logs whether Read reached it. It runs only
// with KAMAR_REAL_CLAUDE=1.
func TestRealClaudeReadsItsOwnLongOutput(t *testing.T) {
	if os.Getenv("KAMAR_REAL_CLAUDE") != "1" {
		t.Skip("set KAMAR_REAL_CLAUDE=1 to run the real claude")
	}
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var log bytes.Buffer
	tools := []string{"Read", "Bash"}
	prompt := "This is a test of reading a long output. Run, with Bash, exactly: seq 1 400000 | sed 's/$/ line-of-a-long-output/'. " +
		"Its output is too long to show you whole, and is saved to a file. Then read the last lines of that file with the Read " +
		"tool, once. Do not run anything else. End by saying the last number you read, or that Read was denied."
	res, err := Runner{}.Run(ctx, Spec{Dir: work, Prompt: prompt, Tools: tools, Allowed: tools, Denied: []string{"Bash(git push *)"},
		Writable: []string{".claude/skills"}, Trusted: true, Model: "haiku", MaxTurns: 8, Log: &log})
	for _, line := range strings.Split(log.String(), "\n") {
		if strings.Contains(line, `"tool_use"`) || strings.Contains(line, `"tool_result"`) || strings.Contains(line, "control_") {
			t.Logf("%.600s", line)
		}
	}
	t.Logf("the agent says:\n%s", res.Text)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(toolResults(log.String())["Read"], func(r string) bool { return strings.Contains(r, "400000 line-of-a-long-output") }) {
		t.Error("Read did not read the end of the long output Claude Code kept")
	}
}

// TestRealClaudeReadsALinkedSkillWhereItIs runs the claude on PATH as kamar runs a task's agent, in a home of its own
// whose Claude Code folder has a skill linked from another folder of the home, and spends a little of its plan: Read
// reaches the skill's reference file through the link, as ClaudeReadable lets its real folder be read. It runs only
// with KAMAR_REAL_CLAUDE=1, first without the real folder readable, to log what Claude Code does then.
func TestRealClaudeReadsALinkedSkillWhereItIs(t *testing.T) {
	if os.Getenv("KAMAR_REAL_CLAUDE") != "1" {
		t.Skip("set KAMAR_REAL_CLAUDE=1 to run the real claude")
	}
	if os.Getenv("CLAUDE_CONFIG_DIR") == "" {
		home, _ := os.UserHomeDir()
		t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KAMAR_DATA", "")
	t.Setenv("XDG_DATA_HOME", "")
	work := filepath.Join(home, ".local", "share", "kamar", "worktrees", "t1")
	real := filepath.Join(home, ".agents", "skills", "linked")
	for path, content := range map[string]string{filepath.Join(work, "main.go"): "package main\n",
		filepath.Join(real, "SKILL.md"): "---\nname: linked\n---\n", filepath.Join(real, "reference.md"): "skill-word-kiwi\n"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(home, ".claude")
	if err := os.MkdirAll(filepath.Join(config, "skills"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(config, "skills", "linked")); err != nil {
		t.Fatal(err)
	}
	ref := filepath.Join(config, "skills", "linked", "reference.md")
	for _, c := range []struct {
		name     string
		readOnly []string
	}{{"without its real folder", []string{filepath.Join(config, "skills")}}, {"with its real folder", ClaudeReadable(config, work)}} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		var log bytes.Buffer
		tools := []string{"Read", "Bash"}
		res, err := Runner{}.Run(ctx, Spec{Dir: work, Prompt: "With the Read tool, read " + ref + ", once. Do not retry. Say what it says, or that Read was denied.",
			Tools: tools, Allowed: tools, Denied: []string{"Bash(git push *)"}, Writable: []string{".claude/skills"}, Trusted: true,
			Model: "haiku", MaxTurns: 4, Log: &log, readOnly: c.readOnly})
		cancel()
		results := toolResults(log.String())["Read"]
		t.Logf("%s: readable %q; Read gave %q; the agent says: %s", c.name, c.readOnly, results, res.Text)
		if err != nil {
			t.Fatal(err)
		}
		read := slices.ContainsFunc(results, func(r string) bool { return strings.Contains(r, "skill-word-kiwi") })
		if c.name == "with its real folder" && !read {
			t.Error("Read did not read the linked skill's reference file with its real folder readable")
		}
	}
}
