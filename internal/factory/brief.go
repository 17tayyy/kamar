package factory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/repo"
)

// Brief is what a person needs to know of a pull request to decide on merging it, or to understand it after: what
// it does and why, by area, the choices nobody asked for, its risks, what to look at, and what it does beyond what it
// was asked or mixes in. SHA is the commit it read, and Agent the run that wrote it. A brief that follows an earlier
// one, Before, says what changed Since, which risks are new, and which of the earlier ones are Resolved. Review is how
// the reviewer of the task that made the pull request had left the commit, BriefApproved or BriefUnapproved: a brief of
// one it approved has no risks and nothing to look at, which the review settled. It is empty when no task made it, and
// in the briefs of before kamar kept it.
type Brief struct {
	Summary   string          `json:"summary"`
	Why       string          `json:"why"`
	Changes   []BriefChange   `json:"changes"`
	Decisions []BriefDecision `json:"decisions"`
	Risks     []BriefRisk     `json:"risks"`
	Check     []string        `json:"check"`
	Beyond    string          `json:"beyond"`
	Mixed     string          `json:"mixed"`
	Before    string          `json:"before,omitempty"`
	Since     string          `json:"since,omitempty"`
	Resolved  []BriefResolved `json:"resolved,omitempty"`
	SHA       string          `json:"sha"`
	Review    string          `json:"review,omitempty"`
	// AcceptedSince is what the reviewer accepted once the change had gone out, as Report.AcceptedSince says it: with some,
	// the pull request does not merge by itself.
	AcceptedSince []Settled `json:"accepted_since,omitempty"`

	Agent    agent.Result `json:"agent"`
	Tampered bool         `json:"tampered,omitempty"`
	Error    string       `json:"error,omitempty"`
}

// How the reviewer of kamar's task had left the commit a brief read.
const (
	BriefApproved   = "approved"
	BriefUnapproved = "unapproved"
)

// Approved says the brief is of a commit kamar's reviewer had approved, so nobody looked for risks in it.
func (b Brief) Approved() bool { return b.Review == BriefApproved }

// Settle leaves the brief as one of an approved commit: with no risks nor anything to look at.
func (b *Brief) Settle() {
	b.Review, b.Risks, b.Check, b.Resolved = BriefApproved, nil, nil, nil
}

// BriefChange is what a change does in one area of the code, and the files it touches there.
type BriefChange struct {
	Area  string   `json:"area"`
	What  string   `json:"what"`
	Files []string `json:"files,omitempty"`
}

// BriefDecision is a choice a change makes that nobody asked for: what it decided, the reasonable alternative, whether
// it is about the product, the design or only technical, and the files it lives in. Against and Follows name the
// decision of the user's brain it goes against or keeps to, when one does. A brief written before decisions had this
// shape has them as text: What alone.
type BriefDecision struct {
	What    string   `json:"what"`
	Instead string   `json:"instead,omitempty"`
	Kind    string   `json:"kind,omitempty"`
	Files   []string `json:"files,omitempty"`
	Against string   `json:"against,omitempty"`
	Follows string   `json:"follows,omitempty"`
}

// The kinds of a decision of a change.
const (
	DecisionProduct   = "product"
	DecisionDesign    = "design"
	DecisionTechnical = "technical"
)

// UnmarshalJSON reads a decision as an object, or as the text earlier briefs wrote.
func (d *BriefDecision) UnmarshalJSON(raw []byte) error {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		*d = BriefDecision{What: text}
		return nil
	}
	type plain BriefDecision
	var p plain
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	*d = BriefDecision(p)
	return nil
}

// ID names a decision among those of its pull request, by what it decided, whichever brief of it says so.
func (d BriefDecision) ID() string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.Join(strings.Fields(d.What), " "))))
	return hex.EncodeToString(sum[:])[:12]
}

// Askable says whether the user settles the decision with a question: one of the kinds asked about, with an alternative
// to change it to. A decision of a brief from before decisions had kinds stays as text.
func (d BriefDecision) Askable(kinds []string) bool {
	return d.Kind != "" && slices.Contains(kinds, d.Kind) && strings.TrimSpace(d.What) != "" && strings.TrimSpace(d.Instead) != ""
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
	// Review is how the reviewer of its task left its head, as in Brief.
	Review string
	// Decisions are the decisions the user's brain keeps for the pull request's project, which the briefer compares
	// the change's own with.
	Decisions []memory.DecisionNote
}

// approvedSchema is what the briefer answers of a commit kamar's reviewer approved, and briefSchema of any other, whose
// risks it looks for too.
const approvedSchema = `{"type":"object","additionalProperties":false,"required":["summary","why","changes","decisions","beyond","mixed","since"],"properties":{` +
	`"summary":{"type":"string"},"why":{"type":"string"},` +
	`"changes":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["area","what","files"],"properties":{"area":{"type":"string"},"what":{"type":"string"},"files":{"type":"array","items":{"type":"string"}}}}},` +
	`"decisions":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["what","instead","kind","files","against","follows"],"properties":{"what":{"type":"string"},"instead":{"type":"string"},"kind":{"type":"string","enum":["product","design","technical"]},"files":{"type":"array","items":{"type":"string"}},"against":{"type":"string"},"follows":{"type":"string"}}}},` +
	`"beyond":{"type":"string"},"mixed":{"type":"string"},"since":{"type":"string"}}}`

var briefSchema = strings.NewReplacer(`"beyond","mixed","since"]`, `"risks","check","beyond","mixed","since","gone"]`,
	`"beyond":{`, `"risks":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["level","area","what","before"],"properties":{"level":{"type":"string","enum":["high","medium","low"]},"area":{"type":"string"},"what":{"type":"string"},"before":{"type":"integer"}}}},`+
		`"check":{"type":"array","items":{"type":"string"}},"beyond":{`,
	`"since":{"type":"string"}`, `"since":{"type":"string"},`+
		`"gone":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["risk","how"],"properties":{"risk":{"type":"integer"},"how":{"type":"string"}}}}`,
).Replace(approvedSchema)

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
	// One of this very commit, which its reviewer approved then, tells nothing of an earlier one.
	if pr.Before != nil && (!pr.Before.Good() || pr.Before.SHA == pr.HeadSHA) {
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
	b := Brief{SHA: pr.HeadSHA, Review: pr.Review}
	schema := briefSchema
	if b.Approved() {
		schema = approvedSchema
	}
	b.Agent, _, err = f.run(ctx, Task{}, name, RunBrief, agent.Spec{
		Prompt: prompt, Tools: reviewTools, Allowed: reviewAllowed, Denied: readDenied, Schema: schema,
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
	b.SHA, b.Review = pr.HeadSHA, pr.Review
	b.tidy(pr.Before, a)
	b.tidyDecisions(pr.Decisions)
	return b, nil
}

// tidy keeps each risk in an area the brief has, and, after an earlier brief, marks the risks it did not have and
// lists those it had and this one does not, with how the briefer says they went away. A brief of an approved commit has
// no risks, and says nothing of those it had before, which nobody looked at again; after it, no risk is new either.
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
		if b.Approved() {
			b.Settle()
		}
		return
	}
	b.Before = before.SHA
	if b.Approved() {
		b.Settle()
		return
	}
	if before.Approved() {
		return
	}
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

// tidyDecisions keeps to the kinds a decision may have, and names in Against and Follows only decisions the brain has.
func (b *Brief) tidyDecisions(notes []memory.DecisionNote) {
	known := map[string]string{}
	for _, n := range notes {
		known[strings.ToLower(n.Name)] = n.Name
	}
	for i := range b.Decisions {
		d := &b.Decisions[i]
		d.What, d.Instead = strings.TrimSpace(d.What), strings.TrimSpace(d.Instead)
		switch d.Kind {
		case DecisionProduct, DecisionDesign, DecisionTechnical:
		default:
			d.Kind = ""
		}
		d.Against = known[strings.ToLower(strings.TrimSpace(d.Against))]
		d.Follows = known[strings.ToLower(strings.TrimSpace(d.Follows))]
		if d.Against != "" {
			d.Follows = ""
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

var briefTemplate = template.Must(template.New("brief").Funcs(template.FuncMap{"inc": func(i int) int { return i + 1 }, "join": func(s []string) string { return strings.Join(s, ", ") }}).Parse(`You are briefing a person on a pull request, so they know what they would merge, or understand it once merged. You only read: you change nothing.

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
- why: what happened, or what was missing, that made it needed, in one sentence of at most 30 words, from the description, the issue or what kamar knows. Whoever reads it does not remember the issue: tell what happened, and leave its reference out, which goes beside it. If nothing says why, leave it empty: do not guess a reason. It is read right before summary, as one text.
- changes: one item per area of the code, at most five, folding small ones together; each with what it does there in one sentence of at most 20 words, and the files it touches there, as git names them.
- decisions: choices the change makes that nobody asked for and someone might disagree with, at most three; empty when none. Each with what: the choice, in one sentence; instead: the reasonable alternative it did not take, in a few words that read after "change it to"; kind: product when it changes what users get or how the product behaves, design when it changes how it looks or feels to use, technical when users would not notice it; files: the files it lives in, as git names them.{{if .Decisions}} Compare each with the decisions the user already made for this project, below: against, the name of the one it goes against, or empty; follows, the name of the one it keeps to, or empty. Name one only when it really is about the same thing.{{else}} Give against and follows empty.{{end}}{{if not .Approved}}
- risks: what could really go wrong once this is merged, at most four, each one sentence that names what fails and when, with the area of changes it falls in, or empty when it is not one. High: it could break production, lose data or open a security hole; medium: a bug some users would hit; low: worth knowing. None is a fine answer.
- check: what a person should look at closely before merging, at most three, each concrete: a file, a function or a case to try.{{end}}
- beyond: what it does beyond what it was asked to do, in one sentence; empty when nothing.
- mixed: unrelated changes it mixes into one pull request, in one sentence; empty when none.
{{if .Approved}}A reviewer already judged this commit and approved it, and settled what could go wrong: do not look for risks nor give things to look at, in any field.
{{end}}How to write it: plain words and short sentences, the shortest text that says it. Say what changes and why it matters, not how the code does it, unless that is the point. Do not repeat the title, nor the same thing in two fields; no introductions such as "This pull request…" and no closing remarks. Name code, files and functions in backticks, only where it helps to find them. An empty field is better than a filled one with nothing to say. Give it as the structured answer.
{{if .Decisions}}
The decisions the user already made for this project, kept in their notes, by name:
{{range .Decisions}}- {{.Name}}: {{.Description}}{{if .AppliesTo}} (for {{join .AppliesTo}}){{end}}
{{end}}{{end}}{{if .Before}}
You briefed this pull request before, at {{.Before.SHA}}. That brief said:
{{.Before.Summary}}
{{if .Approved}}{{else if .Before.Approved}}It did not look for risks.
{{else if .Before.Risks}}Its risks, by number:
{{range $i, $r := .Before.Risks}}{{inc $i}}. [{{$r.Level}}] {{$r.What}}
{{end}}{{else}}It saw no risks.
{{end}}{{if .Since}}Read what changed since with git diff {{.Since}}..HEAD and git log {{.Since}}..HEAD.{{else}}That commit is gone, as when the branch's history is rewritten, so tell what changed by comparing the change with that brief.{{end}}
Brief the change as it is now, as above, and then:
- since: what the commits after that brief changed, in one sentence.{{if not .Approved}}
- before, on each risk: the number of the earlier risk it carries on, even if reworded; 0 when it is new.
- gone: each earlier risk this change no longer has, by number, with how it went away.{{end}}
{{else}}
This is the first brief of this pull request: give since empty{{if not .Approved}}, before 0 on each risk, and gone empty{{end}}.
{{end}}`))

func briefPrompt(pr PullRequest, base, since string) (string, error) {
	var b strings.Builder
	err := briefTemplate.Execute(&b, struct {
		PullRequest
		BaseRev  string
		Since    string
		Approved bool
	}{pr, base, since, pr.Review == BriefApproved})
	return b.String(), err
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
