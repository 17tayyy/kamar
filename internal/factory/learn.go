package factory

import (
	"context"
	"encoding/json"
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

Give them as the structured answer.`

var learnSchema = `{"type":"object","properties":{"notes":{"type":"array","maxItems":3,"items":{"type":"object","properties":{` +
	`"name":{"type":"string"},"description":{"type":"string"},"kind":{"type":"string","enum":["pitfall","decision","preference","reference"]},` +
	`"body":{"type":"string"},"everywhere":{"type":"boolean"},"sources":{"type":"array","items":{"type":"string"}},` +
	`"applies_to":{"type":"array","items":{"type":"string"}},"tags":{"type":"array","items":{"type":"string"}}},` +
	`"required":["name","description","kind","body"]}}},"required":["notes"]}`

// learn has the task's agent, in its own session and with no tools, say what it learned that is worth keeping. A
// run that fails proposes nothing: learning is never why a task fails.
func (f Factory) learn(ctx context.Context, t Task, id, session string, w repo.Worktree) ([]memory.Lesson, *agent.Result) {
	prompt := strings.ReplaceAll(learnPrompt, "{{repo}}", repo.Name(t.Source))
	prompt += f.writeIn("Write each description and body in %s.")
	res, _, err := f.run(ctx, t, id, "learn", agent.Spec{Prompt: prompt, Resume: session, Schema: learnSchema}, w)
	if err != nil || res.IsError || len(res.Structured) == 0 {
		return nil, &res
	}
	var out struct {
		Notes []memory.Lesson `json:"notes"`
	}
	if json.Unmarshal(res.Structured, &out) != nil {
		return nil, &res
	}
	if len(out.Notes) > 3 {
		out.Notes = out.Notes[:3]
	}
	return out.Notes, &res
}
