// Package reason has the codes of why kamar leaves a task short and of what it tells a task's agent on its own, with the
// text of each. reasons.json is their only list: kamar writes and reads the texts by it, and the app reads a copy.
package reason

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Code names a reason, whatever its text says.
type Code string

const (
	NoChanges            Code = "noChanges"
	NoReport             Code = "noReport"
	AgentStoppedRound    Code = "agentStoppedRound"
	AgentStopped         Code = "agentStopped"
	AgentFailed          Code = "agentFailed"
	TrialFailed          Code = "trialFailed"
	PlannerFailed        Code = "plannerFailed"
	PlannerAnswer        Code = "plannerAnswer"
	SetupFailed          Code = "setupFailed"
	WorktreeGone         Code = "worktreeGone"
	NoWorktree           Code = "noWorktree"
	NoSession            Code = "noSession"
	Gates                Code = "gates"
	GatesUnchanged       Code = "gatesUnchanged"
	Proofs               Code = "proofs"
	ProofsUnchanged      Code = "proofsUnchanged"
	WorkMap              Code = "workMap"
	WorkMapUnchanged     Code = "workMapUnchanged"
	Reviewer             Code = "reviewer"
	ReviewerUnchanged    Code = "reviewerUnchanged"
	ReviewerAgain        Code = "reviewerAgain"
	ReviewerChanged      Code = "reviewerChanged"
	ReviewerChangedFiles Code = "reviewerChangedFiles"
	NoVerdict            Code = "noVerdict"
	ReviewerFailed       Code = "reviewerFailed"
	ComputerGoneSince    Code = "computerGoneSince"
	ComputerGone         Code = "computerGone"
	WorkerStopped        Code = "workerStopped"
	WorkerStoppedByHand  Code = "workerStoppedByHand"
	ComputerPaused       Code = "computerPaused"
	ComputerNoRoom       Code = "computerNoRoom"
	ServerNoRoom         Code = "serverNoRoom"
	AnyNoRoom            Code = "anyNoRoom"
	Updated              Code = "updated"
	Restarted            Code = "restarted"
	Stopped              Code = "stopped"
	Conflicts            Code = "conflicts"
	ConflictsStill       Code = "conflictsStill"
	FailsMerged          Code = "failsMerged"
	BaseBroken           Code = "baseBroken"
	NoClaude             Code = "noClaude"
	SignedOut            Code = "signedOut"
	MCPSecret            Code = "mcpSecret"
	Publishing           Code = "publishing"
	UpdatingPull         Code = "updatingPull"
)

// What kamar tells a task's agent to have it go on, each by how it starts.
const (
	CIFailed      Code = "ciFailed"
	BaseConflicts Code = "baseConflicts"
	BaseBroke     Code = "baseBroke"
	SecretStored  Code = "secretStored"
	// DecisionsAgainst is what it decided on its own of its pull request: to change what goes against the project's decisions.
	DecisionsAgainst Code = "decisionsAgainst"
)

// PartPublish is the part of the reasons that say kamar could not publish what a task did.
const PartPublish = "publish"

// what is the argument with what is particular to one task: a check, a finding, an error.
const what = "what"

// entry is a reason of reasons.json. As is the code it counts as, when it is another way to say that one; Part the part
// of kamar the task ended in; Text has its arguments as {name}; Es is its Spanish, for the notices and the app, and En its
// English there when Text is not it; Detail says ": " and what is particular to the task may
// follow; Joins that it may come after another reason and "; ". Was are the texts it had before, which the tasks that
// ended with them, and the computers with an older kamar, still say.
type entry struct {
	Code   Code     `json:"code"`
	As     Code     `json:"as"`
	Part   string   `json:"part"`
	Text   string   `json:"text"`
	Es     string   `json:"es"`
	En     string   `json:"en"`
	Detail bool     `json:"detail"`
	Joins  bool     `json:"joins"`
	Was    []string `json:"was"`
	forms  []*regexp.Regexp
}

type catalogue struct {
	Reasons []entry `json:"reasons"`
	Told    []entry `json:"told"`
}

//go:embed reasons.json
var file []byte

var known = must(read(file))

func must(c catalogue, err error) catalogue {
	if err != nil {
		panic("reasons.json: " + err.Error())
	}
	return c
}

var arg = regexp.MustCompile(`\{(\w+)\}`)

func read(data []byte) (catalogue, error) {
	var c catalogue
	if err := json.Unmarshal(data, &c); err != nil {
		return c, err
	}
	for i := range c.Reasons {
		e := &c.Reasons[i]
		for _, text := range append([]string{e.Text}, e.Was...) {
			form := ""
			for at := 0; at < len(text); {
				m := arg.FindStringSubmatchIndex(text[at:])
				if m == nil {
					form += regexp.QuoteMeta(text[at:])
					break
				}
				name := text[at+m[2] : at+m[3]]
				form += regexp.QuoteMeta(text[at:at+m[0]]) + "(?P<" + name + ">" + formOf(name) + ")"
				at += m[1]
			}
			if e.Detail {
				form += `(?:: (?P<` + what + `>.+))?`
			}
			re, err := regexp.Compile(`(?s)^` + form + `$`)
			if err != nil {
				return c, fmt.Errorf("%s: %w", e.Code, err)
			}
			e.forms = append(e.forms, re)
		}
	}
	return c, nil
}

// formOf is what an argument may be, by its name.
func formOf(name string) string {
	switch name {
	case "n", "times":
		return `\d+`
	case "at", "version", "server":
		return `\S+`
	}
	return `.+`
}

func (c catalogue) entry(code Code) entry {
	for _, e := range append(c.Reasons[:len(c.Reasons):len(c.Reasons)], c.Told...) {
		if e.Code == code {
			return e
		}
	}
	panic("reasons.json has no reason " + string(code))
}

// Text says a reason, with its arguments as pairs of a name and its value.
func (c Code) Text(args ...any) string { return known.text(c, args...) }

func (c catalogue) text(code Code, args ...any) string {
	text := c.entry(code).Text
	pairs := make([]string, 0, len(args))
	for i := 0; i+1 < len(args); i += 2 {
		pairs = append(pairs, fmt.Sprintf("{%v}", args[i]), fmt.Sprint(args[i+1]))
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// With says a reason and, after it, what is particular to the task, when there is any.
func (c Code) With(detail string, args ...any) string {
	if detail == "" {
		return c.Text(args...)
	}
	return c.Text(args...) + ": " + detail
}

// Reason is one kamar gave, by its code, with its arguments.
type Reason struct {
	Code Code
	Args map[string]string
	entry
}

// Of are the reasons a text gives, in order: one, or one and why publishing failed after it. What kamar did not write
// has no code.
func Of(text string) []Reason { return known.of(text) }

func (c catalogue) of(text string) []Reason {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if r, ok := c.one(text); ok && r.Joins {
		return []Reason{r}
	}
	for _, e := range c.Reasons {
		if !e.Joins {
			continue
		}
		for _, start := range append([]string{e.Text}, e.Was...) {
			if before, _, ok := strings.Cut(text, "; "+start+": "); ok {
				return append(c.of(before), c.of(text[len(before)+len("; "):])...)
			}
		}
	}
	r, _ := c.one(text)
	return []Reason{r}
}

func (c catalogue) one(text string) (Reason, bool) {
	for _, e := range c.Reasons {
		for _, re := range e.forms {
			m := re.FindStringSubmatch(text)
			if m == nil {
				continue
			}
			args := map[string]string{}
			for i, name := range re.SubexpNames() {
				if name != "" && m[i] != "" {
					args[name] = m[i]
				}
			}
			return Reason{Code: e.Code, Args: args, entry: e}, true
		}
	}
	return Reason{Args: map[string]string{what: text}}, false
}

// Is says whether a text gives a reason, on its own or with another.
func Is(text string, code Code) bool { return known.is(text, code) }

func (c catalogue) is(text string, code Code) bool {
	for _, r := range c.of(text) {
		if r.Code == code {
			return true
		}
	}
	return false
}

// CodeOf is the code of the first reason a text gives, the one it counts as; empty for what kamar did not write.
func CodeOf(text string) Code { return known.codeOf(text) }

func (c catalogue) codeOf(text string) Code {
	rs := c.of(text)
	if len(rs) == 0 {
		return ""
	}
	if rs[0].As != "" {
		return rs[0].As
	}
	return rs[0].Code
}

// PartOf is the part of kamar a task that ended for a text ended in: publishing when that failed, whatever came before;
// empty for what kamar did not write.
func PartOf(text string) string { return known.partOf(text) }

func (c catalogue) partOf(text string) string {
	part := ""
	for i, r := range c.of(text) {
		if i == 0 || r.Part == PartPublish {
			part = r.Part
		}
	}
	return part
}

// Common is a reason's text without what is particular to a task: its numbers as N and the rest of its arguments as "…",
// up to what comes after its first ": ".
func (c Code) Common() string {
	text, _, _ := strings.Cut(c.Text("n", "N", "times", "N"), ": ")
	return arg.ReplaceAllString(text, "…")
}

// Tells says whether what a task was told is what kamar tells it for a code.
func Tells(told string, code Code) bool { return known.tells(told, code) }

func (c catalogue) tells(told string, code Code) bool {
	e := c.entry(code)
	for _, start := range append([]string{e.Text}, e.Was...) {
		if strings.HasPrefix(told, start) {
			return true
		}
	}
	return false
}

// Words says the reasons of a text to a person, in Spanish or English, leaving out what may be a program's error: what
// follows a reason, but for the names of the checks that fail, and what kamar did not write. at says a time in it. Empty
// when nothing is left.
func Words(text string, spanish bool, at func(string) string) string {
	return known.words(text, spanish, at)
}

func (c catalogue) words(text string, spanish bool, at func(string) string) string {
	var out []string
	for _, r := range c.of(text) {
		if r.Code == "" {
			continue
		}
		e := c.entry(r.Code)
		said := e.En
		if spanish {
			said = e.Es
		}
		if said == "" {
			said = strings.ReplaceAll(e.Text, ": {"+what+"}", "")
		}
		for name, v := range r.Args {
			if name == "at" && at != nil {
				v = at(v)
			}
			said = strings.ReplaceAll(said, "{"+name+"}", v)
		}
		if names := r.Args[what]; names != "" && (r.Code == Gates || r.Code == GatesUnchanged) {
			said += ": " + names
		}
		out = append(out, said)
	}
	return strings.Join(out, "; ")
}
