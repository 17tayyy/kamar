package factory

import (
	"context"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/noteuse"
	"github.com/17tayyy/kamar/internal/repo"
)

const learnPrompt = `The work is over, whether it went well or not. Before kamar closes it, say what is worth keeping beyond this task, for the next agent that works on this repository or for the user, or nothing, which is the usual answer. A task that failed teaches as much as one that went well: what made it fail is often what to keep.

A note only reminds the next agent of a mistake; a fix keeps it from happening. So for each thing you learned, take the first of these that fits:
1. A mistake agents repeat, which a machine or the reviewer can catch: a check, in checks, at most {{checks}}. It is a task that adds a lint whose message says the remedy, a test, a hook or a rule of REVIEW.md, whichever is the simplest that catches it. Say it as a check only when it happened more than once in this task, when a note you were given already warned of it, or when any agent would make it again in this repository's own code. A limit of something outside it that this task met for the first time is no such mistake, even when a test could watch for it: it goes in a note, which says why. A check has a title, one line that says what to add; a body, short, for the agent that will do it: the mistake, with the file where it showed, what the check looks at and what its message says, and, last, when it is done; and note, the name of the note you were given that it takes over, if there is one. Write no note for it.
2. A defect of this repository's own code: data that says what is not so, an endpoint that accepts what it then drops, a read that writes. It is a bug, and a note would only teach how to step around it. Write the note, for until it is fixed, with the issue that fixes it in the note's defect: a title and a short body, with what is wrong, where, and what would be right.
3. A note, for what fits neither: at most {{max}}, those with a defect among them. Here go a limit of something outside this repository, such as a library or a service, and what was decided on purpose: they are never a defect.

The user decides on the checks and the issues: create none yourself.

Worth a note:
- A pitfall: what you tried that failed, or what is fragile, that the next agent touching these files would hit again.
- A convention of the repository that its code, CLAUDE.md and docs do not make plain.
- A decision this task made, and why, when the code alone does not say it.

Not worth one: what the code, its tests, git, CLAUDE.md or the task already say; what only mattered for this task; what the notes you were given already say; anything you are not sure of; and state, how work stands (what is under way, not deployed or merged yet, the next steps, a plan for a date), which lives in the issue tracker, git and kamar, never in the brain.

Each note:
- name: a short kebab-case slug.
- description: one line that says what the note holds, for deciding whether it is relevant.
- kind: pitfall, decision, preference or reference.
- body: short, saying why, and how to apply it.
- everywhere: true only for a preference of the user's that holds in all their projects, which this task showed; false for what holds in this project.
- sources: the files it is about, as file:{{repo}}/<path from the repository's root>; a pitfall, a decision or a reference without them is not kept.
- applies_to: globs from the repository's root, such as internal/billing/** or *.sql, when it holds for a folder or a kind of file.
- tags: one to three, lowercase, words joined by -.
- defect: only on a note that steps around a defect of this repository's own code, the issue that fixes it, with its title and body.

Answer from what you already know, without using any tool: run, read and change nothing. End your reply with one JSON block, fenced as ` + "```json" + `, of this JSON schema, with an empty list of notes when there are none, and of checks too:
`

// servedPrompt asks the learn run how each note of the brain the task was given served it.
const servedPrompt = `

In the same JSON block, say in notes_used how each note of the user's brain you were given served this task, every one of those listed below, by its path as listed: verdict helped when it guided what you did or kept you from a mistake, unused when you did not need it, or confused when it was wrong, out of date or misled you; and why, in one line. The notes you were given:
`

// issueSchema is the issue that fixes the defect a note works around.
const issueSchema = `{"type":"object","additionalProperties":false,"required":["title","body"],"properties":{"title":{"type":"string"},"body":{"type":"string"}}}`

// lessonSchema is a note the learn run proposes.
const lessonSchema = `{"type":"object","properties":{` +
	`"name":{"type":"string"},"description":{"type":"string"},"kind":{"type":"string","enum":["pitfall","decision","preference","reference"]},` +
	`"body":{"type":"string"},"everywhere":{"type":"boolean"},"sources":{"type":"array","items":{"type":"string"}},` +
	`"applies_to":{"type":"array","items":{"type":"string"}},"tags":{"type":"array","items":{"type":"string"}},"defect":` + issueSchema + `},` +
	`"required":["name","description","kind","body"]}`

// mostChecks is the most checks a task proposes from what it learned, each a task the user decides on.
const mostChecks = 2

// learnSchema is the learn run's answer, with at most max notes.
func learnSchema(max int) string {
	return `{"type":"object","properties":{"checks":{"type":"array","maxItems":` + strconv.Itoa(mostChecks) + `,"items":{"type":"object","properties":{` +
		`"title":{"type":"string"},"body":{"type":"string"},"note":{"type":"string"}},"required":["title","body"]}},` +
		`"notes":{"type":"array","maxItems":` + strconv.Itoa(max) + `,"items":` + lessonSchema + `},` +
		`"notes_used":{"type":"array","items":{"type":"object","properties":{` +
		`"path":{"type":"string"},"verdict":{"type":"string","enum":["helped","unused","confused"]},"why":{"type":"string"}},` +
		`"required":["path","verdict"]}}},"required":["notes"]}`
}

// learnTurns caps the learn run, whose agent keeps its tools but is told not to use them.
const learnTurns = 3

// learnNotes is the most notes a task proposes from what it learned.
func (f Factory) learnNotes() int {
	if f.LearnNotes != nil {
		if n := f.LearnNotes(); n > 0 {
			return n
		}
	}
	return config.DefaultLearnNotes
}

// learned is what the learn run says a task taught: the notes for the brain, the checks that would catch a mistake
// agents repeat, and how each note the task received served it.
type learned struct {
	notes  []memory.Lesson
	checks []memory.Fix
	served []noteuse.Served
}

// learn has the task's agent, in its own session, say what it learned that is worth keeping, and how each note of
// the brain it received, by path, served it. A run that fails proposes nothing: learning is never why a task fails.
func (f Factory) learn(ctx context.Context, t Task, id, session, evidence string, inbox bool, w repo.Worktree, received []string) (learned, *agent.Result) {
	most := f.learnNotes()
	prompt := strings.NewReplacer("{{repo}}", repo.Name(t.Source), "{{max}}", strconv.Itoa(most), "{{checks}}", strconv.Itoa(mostChecks)).Replace(learnPrompt) + learnSchema(most)
	if len(received) > 0 {
		prompt += servedPrompt
		for _, p := range received {
			prompt += "- " + strings.TrimSuffix(path.Base(p), ".md") + " (" + p + ")\n"
		}
	}
	prompt += f.writeIn("Write each title, description and body in %s.")
	res, _, err := f.run(ctx, t, id, RunLearn, learnSpec(t, session, evidence, prompt, inbox), w)
	if err != nil || res.IsError {
		return learned{}, &res
	}
	out := learned{notes: lessonsIn(res.Text, most), checks: checksIn(res.Text), served: servedIn(res.Text, received)}
	if ctx.Err() == nil {
		out.notes = f.consolidate(ctx, t, id, res.SessionID, evidence, inbox, w, out.notes, &res)
	}
	return out, &res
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

// replyJSON is the last JSON block of a learn run's reply, or all of it when it has none.
func replyJSON(text string) []byte {
	raw := text
	if blocks := jsonBlock.FindAllStringSubmatch(text, -1); len(blocks) > 0 {
		raw = blocks[len(blocks)-1][1]
	}
	return []byte(strings.TrimSpace(raw))
}

// servedIn reads what a learn run's reply said of the notes the task received: one verdict for each, by its path or
// its file's name, those of notes it did not receive and those with no verdict it may give left out.
func servedIn(text string, received []string) []noteuse.Served {
	var out struct {
		Used []noteuse.Served `json:"notes_used"`
	}
	if len(received) == 0 || json.Unmarshal(replyJSON(text), &out) != nil {
		return nil
	}
	var served []noteuse.Served
	for _, u := range out.Used {
		i := slices.IndexFunc(received, func(p string) bool {
			return p == u.Path || strings.TrimSuffix(path.Base(p), ".md") == strings.TrimSuffix(path.Base(u.Path), ".md")
		})
		if i < 0 || !slices.Contains(noteuse.Verdicts, u.Verdict) || slices.ContainsFunc(served, func(s noteuse.Served) bool { return s.Path == received[i] }) {
			continue
		}
		served = append(served, noteuse.Served{Path: received[i], Verdict: u.Verdict, Why: strings.TrimSpace(u.Why)})
	}
	return served
}

// lessonsIn reads the notes of a learn run's reply from its last JSON block, or from all of it when it has none: at
// most max, without those learnSchema does not allow, and none when it cannot be read.
func lessonsIn(text string, max int) []memory.Lesson {
	var out struct {
		Notes *[]memory.Lesson `json:"notes"`
	}
	if json.Unmarshal(replyJSON(text), &out) != nil || out.Notes == nil {
		return nil
	}
	var notes []memory.Lesson
	for _, n := range *out.Notes {
		if n.Name == "" || n.Description == "" || n.Body == "" || !slices.Contains(lessonKinds, n.Kind) {
			continue
		}
		n.Action, n.Target, n.Supersedes, n.Why = "", "", nil, ""
		if n.Defect = n.Defect.Clean(); n.Everywhere {
			n.Defect = nil
		}
		if notes = append(notes, n); len(notes) == max {
			break
		}
	}
	return notes
}

// checksIn reads the checks of a learn run's reply: at most mostChecks, without those with no title or nothing to do.
func checksIn(text string) []memory.Fix {
	var out struct {
		Checks []*memory.Fix `json:"checks"`
	}
	if json.Unmarshal(replyJSON(text), &out) != nil {
		return nil
	}
	var checks []memory.Fix
	for _, c := range out.Checks {
		if c = c.Clean(); c != nil && c.Body != "" && len(checks) < mostChecks {
			checks = append(checks, *c)
		}
	}
	return checks
}
