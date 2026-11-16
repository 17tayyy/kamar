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
// was asked or mixes in. SHA is the commit it read, and Agent the run that wrote it. A brief that follows an earlier
// one, Before, says what changed Since, which risks are new, and which of the earlier ones are Resolved.
type Brief struct {
	Summary   string          `json:"summary"`
	Why       string          `json:"why"`
	Changes   []BriefChange   `json:"changes"`
	Decisions []string        `json:"decisions"`
	Risks     []BriefRisk     `json:"risks"`
	Check     []string        `json:"check"`
	Beyond    string          `json:"beyond"`
	Mixed     string          `json:"mixed"`
	Before    string          `json:"before,omitempty"`
	Since     string          `json:"since,omitempty"`
	Resolved  []BriefResolved `json:"resolved,omitempty"`
	SHA       string          `json:"sha"`
	Agent     agent.Result    `json:"agent"`
	Tampered  bool            `json:"tampered,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// BriefChange is what a change does in one area of the code, and the files it touches there.
type BriefChange struct {
	Area  string   `json:"area"`
	What  string   `json:"what"`
	Files []string `json:"files,omitempty"`
}

// BriefRisk is something that could go wrong once a change is merged, high, medium or low, in one of the areas of
// the change or in none. New says the brief before did not have it.
type BriefRisk struct {
	Level string `json:"level"`
	Area  string `json:"area,omitempty"`
	What  string `json:"what"`
	New   bool   `json:"new,omitempty"`
}

// BriefResolved is a risk of the brief before that the commits since took away, and how.
type BriefResolved struct {
	BriefRisk
	How string `json:"how,omitempty"`
}

// Good reports whether the brief has something to read, though a later attempt may have failed.
func (b Brief) Good() bool { return b.Summary != "" }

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
	Before   *Brief
}

const briefSchema = `{"type":"object","additionalProperties":false,"required":["summary","why","changes","decisions","risks","check","beyond","mixed","since","gone"],"properties":{` +
	`"summary":{"type":"string"},"why":{"type":"string"},` +
	`"changes":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["area","what","files"],"properties":{"area":{"type":"string"},"what":{"type":"string"},"files":{"type":"array","items":{"type":"string"}}}}},` +
	`"decisions":{"type":"array","items":{"type":"string"}},` +
	`"risks":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["level","area","what","before"],"properties":{"level":{"type":"string","enum":["high","medium","low"]},"area":{"type":"string"},"what":{"type":"string"},"before":{"type":"integer"}}}},` +
	`"check":{"type":"array","items":{"type":"string"}},"beyond":{"type":"string"},"mixed":{"type":"string"},` +
	`"since":{"type":"string"},` +
	`"gone":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["risk","how"],"properties":{"risk":{"type":"integer"},"how":{"type":"string"}}}}}}`

// answer is what the briefer answers beyond the brief itself: for each risk, the number of the earlier brief's risk
// it carries on, and the earlier risks that are gone.
type answer struct {
	Risks []struct {
		Before int `json:"before"`
	} `json:"risks"`
	Gone []struct {
		Risk int    `json:"risk"`
		How  string `json:"how"`
	} `json:"gone"`
}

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
	if pr.Before != nil && !pr.Before.Good() {
		pr.Before = nil
	}
	since := ""
	if pr.Before != nil && pr.Before.SHA != "" && clone.Has(ctx, pr.Before.SHA) {
		since = pr.Before.SHA
	}
	prompt, err := briefPrompt(pr, base, since)
	if err != nil {
		return Brief{}, err
	}
	prompt += f.writeIn("Write every text of the brief in %s, keeping the names of code, files and functions as they are.")
	b := Brief{SHA: pr.HeadSHA}
	b.Agent, _, err = f.run(ctx, Task{}, name, "brief", agent.Spec{
		Prompt: prompt, Tools: reviewTools, Allowed: reviewAllowed, Denied: readDenied, Schema: briefSchema, Untrusted: true,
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
	var a answer
	if err := json.Unmarshal(b.Agent.Structured, &b); err != nil {
		return b, fmt.Errorf("the briefer's brief: %w", err)
	}
	if err := json.Unmarshal(b.Agent.Structured, &a); err != nil {
		return b, fmt.Errorf("the briefer's brief: %w", err)
	}
	b.SHA = pr.HeadSHA
	b.tidy(pr.Before, a)
	return b, nil
}

// tidy keeps each risk in an area the brief has, and, after an earlier brief, marks the risks it did not have and
// lists those it had and this one does not, with how the briefer says they went away.
func (b *Brief) tidy(before *Brief, a answer) {
	areas := map[string]string{}
	for _, c := range b.Changes {
		areas[strings.ToLower(strings.TrimSpace(c.Area))] = c.Area
	}
	for i := range b.Risks {
		b.Risks[i].Area = areas[strings.ToLower(strings.TrimSpace(b.Risks[i].Area))]
		b.Risks[i].New = false
	}
	b.Since, b.Before, b.Resolved = strings.TrimSpace(b.Since), "", nil
	if before == nil || !before.Good() {
		b.Since = ""
		return
	}
	b.Before = before.SHA
	kept := map[int]bool{}
	for i := range b.Risks {
		n := 0
		if i < len(a.Risks) {
			n = a.Risks[i].Before
		}
		if n >= 1 && n <= len(before.Risks) {
			kept[n] = true
		} else {
			b.Risks[i].New = true
		}
	}
	how := map[int]string{}
	for _, g := range a.Gone {
		how[g.Risk] = strings.TrimSpace(g.How)
	}
	for i, r := range before.Risks {
		if !kept[i+1] {
			r.New = false
			b.Resolved = append(b.Resolved, BriefResolved{BriefRisk: r, How: how[i+1]})
		}
	}
}

// readAt brings the pull request's head and base into the clone and makes a worktree at its head, under the clone's
// lock, and says which commit to diff against.
func (f Factory) readAt(ctx context.Context, dir string, pr PullRequest, name string) (repo.Clone, repo.Worktree, string, error) {
	var clone repo.Clone
	var w repo.Worktree
	base := pr.BaseSHA
	var err error
	repo.Locked(dir, func() {
		if clone, err = repo.Sync(ctx, pr.Source, dir, pr.Token); err != nil {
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

var briefTemplate = template.Must(template.New("brief").Funcs(template.FuncMap{"inc": func(i int) int { return i + 1 }}).Parse(`You are briefing a person on a pull request, so they know what they would merge, or understand it once merged. You only read: you change nothing.

Pull request #{{.Number}}, "{{.Title}}", by {{.Author}}, from {{.Head}} into {{.Base}}.

Its description:
{{if .Body}}{{.Body}}{{else}}(none){{end}}
{{if .Context}}
What kamar knows of why it was made:
{{.Context}}
{{end}}
Read the change with git diff {{.BaseRev}}...HEAD and git log {{.BaseRev}}..HEAD, and the code around it as you need.

Write for someone busy who has to decide whether to merge this, and reads it on a phone between two things:
- summary: what changes, for whoever uses the product or the code, in one or two sentences and at most 40 words.
- why: the reason for it, in one sentence, from the description, the issue or what kamar knows. If nothing says why, say just that: do not guess a reason.
- changes: one item per area of the code, at most five, folding small ones together; each with what it does there in one sentence of at most 20 words, and the files it touches there, as git names them.
- decisions: choices the change makes that nobody asked for and someone might disagree with, at most three, one sentence each; empty when none.
- risks: what could really go wrong once this is merged, at most four, each one sentence that names what fails and when, with the area of changes it falls in, or empty when it is not one. High: it could break production, lose data or open a security hole; medium: a bug some users would hit; low: worth knowing. None is a fine answer.
- check: what a person should look at closely before merging, at most three, each concrete: a file, a function or a case to try.
- beyond: what it does beyond what it was asked to do, in one sentence; empty when nothing.
- mixed: unrelated changes it mixes into one pull request, in one sentence; empty when none.
How to write it: plain words and short sentences, the shortest text that says it. Say what changes and why it matters, not how the code does it, unless that is the point. Do not repeat the title, nor the same thing in two fields; no introductions such as "This pull request…" and no closing remarks. Name code, files and functions in backticks, only where it helps to find them. An empty field is better than a filled one with nothing to say. Give it as the structured answer.
{{if .Before}}
You briefed this pull request before, at {{.Before.SHA}}. That brief said:
{{.Before.Summary}}
{{if .Before.Risks}}Its risks, by number:
{{range $i, $r := .Before.Risks}}{{inc $i}}. [{{$r.Level}}] {{$r.What}}
{{end}}{{else}}It saw no risks.
{{end}}{{if .Since}}Read what changed since with git diff {{.Since}}..HEAD and git log {{.Since}}..HEAD.{{else}}That commit is gone, as when the branch's history is rewritten, so tell what changed by comparing the change with that brief.{{end}}
Brief the change as it is now, as above, and then:
- since: what the commits after that brief changed, in one sentence.
- before, on each risk: the number of the earlier risk it carries on, even if reworded; 0 when it is new.
- gone: each earlier risk this change no longer has, by number, with how it went away.
{{else}}
This is the first brief of this pull request: give since empty, before 0 on each risk, and gone empty.
{{end}}`))

func briefPrompt(pr PullRequest, base, since string) (string, error) {
	var b strings.Builder
	err := briefTemplate.Execute(&b, struct {
		PullRequest
		BaseRev string
		Since   string
	}{pr, base, since})
	return b.String(), err
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
