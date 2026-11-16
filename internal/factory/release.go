package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"text/template"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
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
}

// ReleasePull is a pull request of a release, with what its brief says, when it has one.
type ReleasePull struct {
	Number  int
	Title   string
	Author  string
	Body    string
	Summary string
	Why     string
	Areas   []string
	Risks   []string
}

// ReleaseNotes are the notes of a release: a headline, what it changes, its changes by theme and what to watch now
// that it runs in production. Error says why kamar could not write them.
type ReleaseNotes struct {
	Headline string         `json:"headline"`
	Summary  string         `json:"summary"`
	Groups   []ReleaseGroup `json:"groups"`
	Risks    []BriefRisk    `json:"risks"`
	Language string         `json:"language,omitempty"`
	Written  time.Time      `json:"written"`
	Error    string         `json:"error,omitempty"`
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
	`"risks":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["level","what"],"properties":{` +
	`"level":{"type":"string","enum":["high","medium","low"]},"what":{"type":"string"}}}}}}`

var releaseTemplate = template.Must(template.New("release").Parse(`These pull requests went out together in release {{.Name}} of {{.Repo}}{{if .Previous}}, the one after {{.Previous}}{{end}}, on {{.At.Format "2006-01-02"}}. For each, what it is and what kamar's brief of it says:
{{range .Pulls}}
#{{.Number}} "{{.Title}}", by {{.Author}}
{{if .Summary}}{{.Summary}}{{else if .Body}}Its description: {{.Body}}{{else}}(nothing more is known of it){{end}}
{{if .Why}}Why: {{.Why}}
{{end}}{{if .Areas}}Areas: {{range $i, $a := .Areas}}{{if $i}}; {{end}}{{$a}}{{end}}
{{end}}{{if .Risks}}Risks: {{range $i, $r := .Risks}}{{if $i}}; {{end}}{{$r}}{{end}}
{{end}}{{end}}
Write notes on the release as a whole, for someone who wants to know what changed in production without reading each pull request:
- headline: what this release is about, in one sentence.
- summary: what changes for the product's users and for the team, in three to five sentences, in plain words.
- groups: the changes grouped by theme, such as security, the panel or the AI agent, not one group per pull request; each with a short title and a few items, each a sentence, which may name pull requests as #123.
- risks: what to watch in production now, each high, medium or low. None is a fine answer.
Use only what is written above: do not guess what is not there. Give it as the structured answer.
`))

// ErrNoPulls is how ReleaseNotes says a release carries no pull requests to write of.
var ErrNoPulls = errors.New("the release carries no pull requests")

// ReleaseNotes writes the notes of a release from what kamar knows of its pull requests. The run reads no code and
// has no tools: what it reads is written by the pull requests' authors and kamar's briefs.
func (f Factory) ReleaseNotes(ctx context.Context, in ReleaseInput) (ReleaseNotes, error) {
	if len(in.Pulls) == 0 {
		return ReleaseNotes{}, ErrNoPulls
	}
	for k := range in.Pulls {
		in.Pulls[k].Body = clip(strings.TrimSpace(in.Pulls[k].Body), 1500)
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
	res, err := f.Runner.Run(ctx, agent.Spec{Dir: dir, Prompt: prompt, Schema: releaseSchema, Model: f.Model, Effort: f.Effort, MaxTurns: 3,
		Settings: untrustedSettings, Untrusted: true})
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
	n.Language, n.Written = f.language(), time.Now().UTC()
	return n, nil
}
