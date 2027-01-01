package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"text/template"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/repo"
)

// A release gets notes of its own: what it changes as a whole, written from what kamar knows of each pull request it
// carries, for someone who wants to know what reached production without reading each one.

// ReleaseInput is what kamar knows of a release: its repository and name, the one before it, when it went out, and
// its pull requests.
type ReleaseInput struct {
	Repo     string
	Name     string
	Previous string
	At       time.Time
	Pulls    []ReleasePull
	// Commits are the release's commits, for a release that carries no pull requests, as when the repository takes
	// its changes straight on its branch.
	Commits []repo.Commit
}

// ReleasePull is a pull request of a release, with what its brief says, when it has one. Approved says kamar's reviewer
// approved it, so there is nothing of it to watch.
type ReleasePull struct {
	Number   int
	Title    string
	Author   string
	Body     string
	Summary  string
	Why      string
	Areas    []string
	Risks    []string
	Approved bool
}

// ReleaseNotes are the notes of a release: a headline, what it changes, its changes by theme and what to watch now
// that it runs in production. Error says why kamar could not write them.
type ReleaseNotes struct {
	Headline string         `json:"headline"`
	Summary  string         `json:"summary"`
	Groups   []ReleaseGroup `json:"groups"`
	Risks    []ReleaseRisk  `json:"risks"`
	Language string         `json:"language,omitempty"`
	Written  time.Time      `json:"written"`
	Error    string         `json:"error,omitempty"`
}

// ReleaseRisk is something to watch in a release, of the pull request with the number Pull; without one, of its commits.
type ReleaseRisk struct {
	Level string `json:"level"`
	What  string `json:"what"`
	Pull  int    `json:"pull,omitempty"`
}

// ReleaseGroup is a theme of a release's changes, such as security, with what changed in it.
type ReleaseGroup struct {
	Title string   `json:"title"`
	Items []string `json:"items"`
}

const releaseSchema = `{"type":"object","additionalProperties":false,"required":["headline","summary","groups","risks"],"properties":{` +
	`"headline":{"type":"string"},"summary":{"type":"string"},` +
	`"groups":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["title","items"],"properties":{` +
	`"title":{"type":"string"},"items":{"type":"array","items":{"type":"string"}}}}},` +
	`"risks":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["level","what","pull"],"properties":{` +
	`"level":{"type":"string","enum":["high","medium","low"]},"what":{"type":"string"},"pull":{"type":"integer"}}}}}}`

var releaseTemplate = template.Must(template.New("release").Parse(`{{if .Pulls}}These pull requests went out together{{else}}These commits went out together, with no pull requests,{{end}} in release {{.Name}} of {{.Repo}}{{if .Previous}}, the one after {{.Previous}}{{end}}, on {{.At.Format "2006-01-02"}}.{{if .Pulls}} For each, what it is and what kamar's brief of it says:
{{range .Pulls}}
#{{.Number}} "{{.Title}}", by {{.Author}}
{{if .Summary}}{{.Summary}}{{else if .Body}}Its description: {{.Body}}{{else}}(nothing more is known of it){{end}}
{{if .Why}}Why: {{.Why}}
{{end}}{{if .Areas}}Areas: {{range $i, $a := .Areas}}{{if $i}}; {{end}}{{$a}}{{end}}
{{end}}{{if .Risks}}Risks: {{range $i, $r := .Risks}}{{if $i}}; {{end}}{{$r}}{{end}}
{{end}}{{if .Approved}}Risks: settled, its reviewer approved it.
{{end}}{{end}}{{else}} Newest first, each with its message:
{{range .Commits}}
{{.SHA}} {{.Subject}} ({{.Author}}){{if .Body}}
{{.Body}}{{end}}
{{end}}{{end}}
Write notes on the release as a whole, for someone who wants to know in a minute what changed in production, without reading each {{if .Pulls}}pull request{{else}}commit{{end}}:
- headline: what this release is about, in at most 12 words.
- summary: what changes for the product's users and for the team, in two or three sentences and at most 60 words.
- groups: the changes by theme, as whoever uses the product would see them, such as security, the panel or the AI agent, never one group per {{if .Pulls}}pull request{{else}}commit{{end}}: two to five groups, each with a title of one to three words and one to four items. Each item is one sentence of at most 20 words{{if .Pulls}} that names its pull requests as #123{{else}}, with no commit ids{{end}}. Fold dependency bumps and chores into one item, or leave them out when they change nothing for anyone.
- risks: what is worth watching in production now, at most three, each one sentence, high, medium or low{{if .Pulls}}, each with the number of its pull request in pull: from its risks above or, when it has none there, from what is written of it, as its description. One whose risks are settled gives none{{else}}, with pull 0{{end}}. None is a fine answer.
How to write it: plain words and short sentences, the shortest text that says it. Say what changes for people, not how the code does it. Do not repeat the headline in the summary, nor the same change in two groups; no introductions and no closing remarks. Use only what is written above: do not guess what is not there. Give it as the structured answer.
`))

// ErrNoPulls is how ReleaseNotes says a release carries neither pull requests nor commits to write of.
var ErrNoPulls = errors.New("the release carries no pull requests nor commits")

// ReleaseNotes writes the notes of a release from what kamar knows of its pull requests. The run reads no code and
// has no tools: what it reads is written by the pull requests' authors and kamar's briefs.
func (f Factory) ReleaseNotes(ctx context.Context, in ReleaseInput) (ReleaseNotes, error) {
	if len(in.Pulls) == 0 && len(in.Commits) == 0 {
		return ReleaseNotes{}, ErrNoPulls
	}
	for k := range in.Pulls {
		in.Pulls[k].Body = clip(strings.TrimSpace(in.Pulls[k].Body), 1500)
	}
	for k := range in.Commits {
		in.Commits[k].Body = clip(in.Commits[k].Body, 400)
	}
	var b strings.Builder
	if err := releaseTemplate.Execute(&b, in); err != nil {
		return ReleaseNotes{}, err
	}
	prompt := b.String() + f.writeIn("Write every text of the notes in %s, keeping the names of code, files and functions as they are.")
	dir, err := os.MkdirTemp("", "kamar-release-")
	if err != nil {
		return ReleaseNotes{}, err
	}
	defer os.RemoveAll(dir)
	ran := f.agentRun(config.AgentStrange)
	res, err := f.Runner.Run(ctx, agent.Spec{Dir: dir, Prompt: prompt, Schema: releaseSchema, Model: ran.Model, Effort: ran.Effort, MaxTurns: 3,
		Settings: untrustedSettings})
	if err != nil {
		return ReleaseNotes{}, err
	}
	if res.IsError || len(res.Structured) == 0 {
		return ReleaseNotes{}, fmt.Errorf("the notes run ended without notes: %s", strings.TrimSpace(res.Subtype+" "+clip(res.Text, 300)))
	}
	var n ReleaseNotes
	if err := json.Unmarshal(res.Structured, &n); err != nil {
		return ReleaseNotes{}, fmt.Errorf("the notes run gave notes kamar cannot read: %w", err)
	}
	// Each risk is of a pull request of the release, and one kamar's reviewer approved gives none.
	n.Risks = slices.DeleteFunc(n.Risks, func(k ReleaseRisk) bool {
		return len(in.Pulls) > 0 && !slices.ContainsFunc(in.Pulls, func(p ReleasePull) bool { return p.Number == k.Pull && !p.Approved })
	})
	n.Language, n.Written = f.language(), time.Now().UTC()
	return n, nil
}
