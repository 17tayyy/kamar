package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/repo"
)

// Brief is what a person needs to know of a pull request to decide on merging it, or to understand it after: what
// it does and why, by area, the choices nobody asked for, its risks, what to look at, and what it does beyond what it
// was asked or mixes in. SHA is the commit it read, and Agent the run that wrote it.
type Brief struct {
	Summary   string        `json:"summary"`
	Why       string        `json:"why"`
	Changes   []BriefChange `json:"changes"`
	Decisions []string      `json:"decisions"`
	Risks     []BriefRisk   `json:"risks"`
	Check     []string      `json:"check"`
	Beyond    string        `json:"beyond"`
	Mixed     string        `json:"mixed"`
	SHA       string        `json:"sha"`
	Agent     agent.Result  `json:"agent"`
	Tampered  bool          `json:"tampered,omitempty"`
	Error     string        `json:"error,omitempty"`
}

// BriefChange is what a change does in one area of the code.
type BriefChange struct {
	Area string `json:"area"`
	What string `json:"what"`
}

// BriefRisk is something that could go wrong once a change is merged, high, medium or low.
type BriefRisk struct {
	Level string `json:"level"`
	What  string `json:"what"`
}

// PullRequest is what the briefer reads of a pull request: where its commits are, what it says, and what kamar
// knows of why it was made, such as its task, its issue and its review.
type PullRequest struct {
	Source   string
	FetchURL string
	Token    string
	Number   int
	Title    string
	Body     string
	Author   string
	Head     string
	HeadSHA  string
	Base     string
	BaseSHA  string
	Context  string
}

const briefSchema = `{"type":"object","additionalProperties":false,"required":["summary","why","changes","decisions","risks","check","beyond","mixed"],"properties":{` +
	`"summary":{"type":"string"},"why":{"type":"string"},` +
	`"changes":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["area","what"],"properties":{"area":{"type":"string"},"what":{"type":"string"}}}},` +
	`"decisions":{"type":"array","items":{"type":"string"}},` +
	`"risks":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["level","what"],"properties":{"level":{"type":"string","enum":["high","medium","low"]},"what":{"type":"string"}}}},` +
	`"check":{"type":"array","items":{"type":"string"}},"beyond":{"type":"string"},"mixed":{"type":"string"}}}`

// Brief has an agent that only reads write a brief of a pull request, in a worktree of kamar's clone at the pull
// request's head, made for it and removed after. Whatever the agent changes there is dropped with it.
func (f Factory) Brief(ctx context.Context, pr PullRequest) (Brief, error) {
	dir := repo.CloneDir(f.Data, pr.Source)
	name := fmt.Sprintf("pull-%s-%d-%s", repo.Name(pr.Source), pr.Number, short(pr.HeadSHA))
	clone, w, base, err := f.readAt(ctx, dir, pr, name)
	if err != nil {
		return Brief{}, err
	}
	defer repo.Locked(dir, func() { _ = clone.RemoveWorktree(context.WithoutCancel(ctx), w) })
	prompt, err := briefPrompt(pr, base)
	if err != nil {
		return Brief{}, err
	}
	b := Brief{SHA: pr.HeadSHA}
	b.Agent, _, err = f.run(ctx, Task{}, name, "brief", agent.Spec{
		Prompt: prompt, Tools: reviewTools, Allowed: reviewAllowed, Denied: noPush, Schema: briefSchema,
	}, w)
	if err != nil {
		return b, err
	}
	if dirty, derr := w.Dirty(ctx); derr == nil && dirty {
		b.Tampered = true
	}
	switch {
	case b.Agent.IsError:
		return b, fmt.Errorf("the briefer stopped: %s", b.Agent.Subtype)
	case len(b.Agent.Structured) == 0:
		return b, fmt.Errorf("the briefer ended without a brief")
	}
	if err := json.Unmarshal(b.Agent.Structured, &b); err != nil {
		return b, fmt.Errorf("the briefer's brief: %w", err)
	}
	b.SHA = pr.HeadSHA
	return b, nil
}

// readAt brings the pull request's head and base into the clone and makes a worktree at its head, under the clone's
// lock, and says which commit to diff against.
func (f Factory) readAt(ctx context.Context, dir string, pr PullRequest, name string) (repo.Clone, repo.Worktree, string, error) {
	var clone repo.Clone
	var w repo.Worktree
	base := pr.BaseSHA
	var err error
	repo.Locked(dir, func() {
		if clone, err = repo.Sync(ctx, pr.Source, dir); err != nil {
			return
		}
		url := pr.FetchURL
		if url == "" {
			url = "origin"
		}
		head := fmt.Sprintf("refs/kamar/pull/%d", pr.Number)
		baseRef := "refs/kamar/base/" + pr.Base
		if err = clone.Fetch(ctx, url, pr.Token, fmt.Sprintf("+refs/pull/%d/head:%s", pr.Number, head), "+refs/heads/"+pr.Base+":"+baseRef); err != nil {
			return
		}
		if base == "" || !clone.Has(ctx, base) {
			base = baseRef
		}
		commit := pr.HeadSHA
		if commit == "" || !clone.Has(ctx, commit) {
			commit = head
		}
		w, err = clone.AddDetached(ctx, filepath.Join(f.Data, "worktrees", name), commit)
	})
	return clone, w, base, err
}

var briefTemplate = template.Must(template.New("brief").Parse(`You are briefing a person on a pull request, so they know what they would merge, or understand it once merged. You only read: you change nothing.

Pull request #{{.Number}}, "{{.Title}}", by {{.Author}}, from {{.Head}} into {{.Base}}.

Its description:
{{if .Body}}{{.Body}}{{else}}(none){{end}}
{{if .Context}}
What kamar knows of why it was made:
{{.Context}}
{{end}}
Read the change with git diff {{.BaseRev}}...HEAD and git log {{.BaseRev}}..HEAD, and the code around it as you need.

Write for someone busy who has to decide whether to merge this:
- summary: what the change does, in plain words, in two or three sentences.
- why: the reason for it, from the description, the issue or what kamar knows. If nothing says why, say that: do not guess a reason.
- changes: the change grouped by area of the code, each with what it does there.
- decisions: choices the change makes that nobody asked for, such as a behaviour picked where the task left it open.
- risks: what could go wrong once this is merged, each high, medium or low. None is a fine answer.
- check: the few things a person should look at closely before merging.
- beyond: what it does beyond what it was asked to do; empty when nothing.
- mixed: unrelated changes it mixes into one pull request; empty when none.
Be concrete and short: name the files, functions and behaviours. Give it as the structured answer.
`))

func briefPrompt(pr PullRequest, base string) (string, error) {
	var b strings.Builder
	err := briefTemplate.Execute(&b, struct {
		PullRequest
		BaseRev string
	}{pr, base})
	return b.String(), err
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
