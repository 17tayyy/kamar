package factory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// asksImplementer is an agent that, before its work, asks kamar for each permission in state/asks, a line each with
// the ask's name, its tool and its input, where WT stands for the worktree, and keeps each answer in state/answers.
func asksImplementer(state string) string {
	return `S="` + state + `"
WT=$PWD; OUT=$(mktemp -d)
mkdir -p .claude/skills/verify .claude/hooks
echo x > .claude/skills/verify/SKILL.md; echo '{}' > .claude/settings.json
ln -s "$OUT" .claude/skills/out; ln -s "$WT/.claude" .claude/skills/up
while IFS='	' read -r name tool input <&3; do
	input=$(printf '%s' "$input" | sed "s|WT|$WT|g; s|OUT|$OUT|g")
	if [ "$name" = malformed ]; then printf '%s\n' '{"type":"control_request","request_id":"malformed","request":"can_use_tool"}'
	else printf '{"type":"control_request","request_id":"%s","request":{"subtype":"can_use_tool","tool_name":"%s","input":%s}}\n' "$name" "$tool" "$input"; fi
	IFS= read -r answer; printf '%s\t%s\n' "$name" "$answer" >> "$S/answers"
done 3< "$S/asks"
rm -rf .claude "$OUT"
echo change >> work.txt && git add work.txt && git commit --quiet -m work`
}

func TestTheTasksAgentMayWriteSkillsAndNothingElseOfClaude(t *testing.T) {
	// The home holds something of the user's for the rules to deny, whatever the Go running the tests leaves in it.
	if err := os.MkdirAll(filepath.Join(os.Getenv("HOME"), ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	asks := map[string]string{
		"edit-skill":       "allow\tEdit\t{\"file_path\":\"WT/.claude/skills/verify/SKILL.md\",\"old_string\":\"x\",\"new_string\":\"y\"}",
		"write-skill":      "allow\tWrite\t{\"file_path\":\"WT/.claude/skills/verify/bin/verify\",\"content\":\"y\"}",
		"write-new-skill":  "allow\tWrite\t{\"file_path\":\"WT/.claude/skills/new/SKILL.md\",\"content\":\"y\"}",
		"edit-settings":    "deny\tEdit\t{\"file_path\":\"WT/.claude/settings.json\",\"old_string\":\"{}\",\"new_string\":\"{\\\"a\\\":1}\"}",
		"write-settings":   "deny\tWrite\t{\"file_path\":\"WT/.claude/settings.json\",\"content\":\"{}\"}",
		"write-local":      "deny\tWrite\t{\"file_path\":\"WT/.claude/settings.local.json\",\"content\":\"{}\"}",
		"write-hook":       "deny\tWrite\t{\"file_path\":\"WT/.claude/hooks/pre.sh\",\"content\":\"y\"}",
		"write-agent":      "deny\tWrite\t{\"file_path\":\"WT/.claude/agents/a.md\",\"content\":\"y\"}",
		"write-command":    "deny\tWrite\t{\"file_path\":\"WT/.claude/commands/c.md\",\"content\":\"y\"}",
		"dotdot-settings":  "deny\tWrite\t{\"file_path\":\"WT/.claude/skills/../settings.json\",\"content\":\"{}\"}",
		"dotdot-out":       "deny\tWrite\t{\"file_path\":\"WT/.claude/skills/../../../x\",\"content\":\"y\"}",
		"outside":          "deny\tWrite\t{\"file_path\":\"OUT/x\",\"content\":\"y\"}",
		"link-out":         "deny\tWrite\t{\"file_path\":\"WT/.claude/skills/out/x\",\"content\":\"y\"}",
		"link-up-settings": "deny\tEdit\t{\"file_path\":\"WT/.claude/skills/up/settings.json\",\"old_string\":\"{}\",\"new_string\":\"x\"}",
		"bash-sed-skill":   "deny\tBash\t{\"command\":\"sed -i s/x/y/ .claude/skills/verify/SKILL.md\"}",
		"bash-settings":    "deny\tBash\t{\"command\":\"echo {} > .claude/settings.json\"}",
		"bash-push":        "deny\tBash\t{\"command\":\"git push origin HEAD\"}",
		"unknown-tool":     "deny\tNotebookEdit\t{\"notebook_path\":\"WT/.claude/skills/verify/SKILL.md\",\"new_source\":\"y\"}",
		"other-tool":       "allow\tWorkflow\t{\"script\":\"x\"}",
		"work-for-later":   "deny\tCronCreate\t{\"schedule\":\"1h\"}",
		"notebook":         "allow\tNotebookEdit\t{\"notebook_path\":\"WT/study.ipynb\",\"new_source\":\"y\"}",
		"notebook-out":     "deny\tNotebookEdit\t{\"notebook_path\":\"OUT/study.ipynb\",\"new_source\":\"y\"}",
		"mcp-not-given":    "deny\tmcp__inbox__send\t{}",
		"relative-path":    "deny\tWrite\t{\"file_path\":\".claude/skills/verify/SKILL.md\",\"content\":\"y\"}",
		"path-not-string":  "deny\tWrite\t{\"file_path\":7,\"content\":\"y\"}",
		"input-not-object": "deny\tWrite\t\"write it\"",
		"malformed":        "deny\t-\t-",
	}
	src := source(t)
	fk := newFake(t)
	var lines []string
	for name, ask := range asks {
		_, rest, _ := strings.Cut(ask, "\t")
		lines = append(lines, name+"\t"+rest)
	}
	fk.set(t, "asks", strings.Join(lines, "\n")+"\n")
	fk.set(t, "implementer", asksImplementer(fk.state))
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: src, Text: "Fix the verify skill"})
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	got := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(fk.get(t, "answers")), "\n") {
		name, answer, _ := strings.Cut(line, "\t")
		var a struct {
			Type     string `json:"type"`
			Response struct {
				ID       string `json:"request_id"`
				Response struct {
					Behavior string `json:"behavior"`
				} `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(answer), &a) != nil || a.Type != "control_response" || a.Response.ID != name {
			got[name] = "no answer: " + strconv.Quote(answer)
			continue
		}
		got[name] = a.Response.Response.Behavior
	}
	for name, ask := range asks {
		want, _, _ := strings.Cut(ask, "\t")
		if got[name] != want {
			t.Errorf("%s: kamar answered %q, want %s", name, got[name], want)
		}
	}
	impl := fk.get(t, "args-1")
	for _, want := range []string{"--permission-mode\ndefault\n", "--permission-prompt-tool\nstdio\n", "--disallowedTools\n" + alwaysDenied + "\n",
		`"permissions":{"deny":["Read(/`} {
		if !strings.Contains(impl, want) {
			t.Errorf("the task's agent ran without %q:\n%s", want, impl)
		}
	}
	for n := 2; ; n++ {
		if _, err := os.Stat(filepath.Join(fk.state, "args-"+strconv.Itoa(n))); err != nil {
			if n == 2 {
				t.Fatal("no agent ran after the task's")
			}
			break
		}
		args := fk.get(t, "args-"+strconv.Itoa(n))
		if strings.Contains(args, "--tools\ndefault\n") {
			continue // The task's agent, or its reviewer, which works as it does on a copy.
		}
		if strings.Contains(args, "--json-schema") && (!strings.Contains(args, "--permission-mode\ndontAsk\n") || strings.Contains(args, "--permission-prompt-tool")) {
			t.Errorf("a reading agent, run %d, may be asked for permissions:\n%s", n, args)
		}
	}
}
