package factory

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/repo"
)

const learnPrompt = `The work is over. Before kamar closes it, say what is worth keeping beyond this task, for the next agent that works on this repository or for the user: at most three notes for the user's brain, or none, which is the usual answer.

Worth a note:
- A pitfall: what you tried that failed, or what is fragile, that the next agent touching these files would hit again.
- A convention of the repository that its code, CLAUDE.md and docs do not make plain.
- A decision this task made, and why, when the code alone does not say it.

Not worth one: what the code, its tests, git, CLAUDE.md or the task already say; what only mattered for this task; what the notes you were given already say; anything you are not sure of.

Each note:
- name: a short kebab-case slug.
- description: one line that says what the note holds, for deciding whether it is relevant.
- kind: pitfall, decision, preference or reference.
- body: short, saying why, and how to apply it.
- everywhere: true only for a preference of the user's that holds in all their projects, which this task showed; false for what holds in this project.
- sources: the files it is about, as file:{{repo}}/<path from the repository's root>.
- applies_to: globs from the repository's root, such as internal/billing/** or *.sql, when it holds for a folder or a kind of file.
- tags: one to three, lowercase, words joined by -.

Answer from what you already know, without using any tool: run, read and change nothing. End your reply with one JSON block, fenced as ` + "```json" + `, of this JSON schema, with an empty list of notes when there are none:
` + learnSchema

const learnSchema = `{"type":"object","properties":{"notes":{"type":"array","maxItems":3,"items":{"type":"object","properties":{` +
	`"name":{"type":"string"},"description":{"type":"string"},"kind":{"type":"string","enum":["pitfall","decision","preference","reference"]},` +
	`"body":{"type":"string"},"everywhere":{"type":"boolean"},"sources":{"type":"array","items":{"type":"string"}},` +
	`"applies_to":{"type":"array","items":{"type":"string"}},"tags":{"type":"array","items":{"type":"string"}}},` +
	`"required":["name","description","kind","body"]}}},"required":["notes"]}`

// learnTurns caps the learn run, whose agent keeps its tools but is told not to use them.
const learnTurns = 3

// learn has the task's agent, in its own session, say what it learned that is worth keeping. A run that fails
// proposes nothing: learning is never why a task fails.
func (f Factory) learn(ctx context.Context, t Task, id, session, evidence string, inbox bool, w repo.Worktree) ([]memory.Lesson, *agent.Result) {
	prompt := strings.ReplaceAll(learnPrompt, "{{repo}}", repo.Name(t.Source))
	prompt += f.writeIn("Write each description and body in %s.")
	res, _, err := f.run(ctx, t, id, "learn", learnSpec(t, session, evidence, prompt, inbox), w)
	if err != nil || res.IsError {
		return nil, &res
	}
	return lessonsIn(res.Text), &res
}

// learnSpec is the learn run: what the session's last run had, evidence being its round's folder and inbox whether
// it took its prompt as stream-json, so that Claude Code reads the session from its prompt cache instead of writing
// all of it again. Only the prompt and the turns differ; what the user says meanwhile is left for the agent's next run.
func learnSpec(t Task, session, evidence, prompt string, inbox bool) agent.Spec {
	s := workSpec(t, session, evidence)
	s.Prompt, s.MaxTurns = prompt, learnTurns
	if inbox {
		s.Inbox = func() []string { return nil }
	}
	return s
}

var jsonBlock = regexp.MustCompile("(?s)```(?:json)?[ \\t]*\\n(.*?)```")

var lessonKinds = []string{"pitfall", "decision", "preference", "reference"}

// lessonsIn reads the notes of a learn run's reply from its last JSON block, or from all of it when it has none: at
// most three, without those learnSchema does not allow, and none when it cannot be read.
func lessonsIn(text string) []memory.Lesson {
	raw := text
	if blocks := jsonBlock.FindAllStringSubmatch(text, -1); len(blocks) > 0 {
		raw = blocks[len(blocks)-1][1]
	}
	var out struct {
		Notes *[]memory.Lesson `json:"notes"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &out) != nil || out.Notes == nil {
		return nil
	}
	var notes []memory.Lesson
	for _, n := range *out.Notes {
		if n.Name == "" || n.Description == "" || n.Body == "" || !slices.Contains(lessonKinds, n.Kind) {
			continue
		}
		if notes = append(notes, n); len(notes) == 3 {
			break
		}
	}
	return notes
}
