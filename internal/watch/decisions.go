package watch

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

// The options of the question about a decision of a pull request, by number.
const (
	OptionKeep   = 1
	OptionChange = 2
	OptionTalk   = 3
)

// Question is a decision of a pull request's brief put to the user: leave it, change it to its alternative, or talk
// it over. Ask is the question with its options, the recommended one by the decisions of the user's brain: changing
// it when it goes against one, which Cites names, and leaving it otherwise; Cites names the one it keeps to then, if
// any. Answer is what the user answered, if they did.
type Question struct {
	ID       string                `json:"id"`
	Decision factory.BriefDecision `json:"decision"`
	Ask      factory.Decision      `json:"ask"`
	Cites    *memory.DecisionNote  `json:"cites,omitempty"`
	Against  bool                  `json:"against,omitempty"`
	Answer   *store.PullAnswer     `json:"answer,omitempty"`
	// Stuck is why the pull request's task cannot change it, when no waiting fixes it, as mcp.NewTaskWhy says it:
	// changing it takes a new task.
	Stuck string `json:"stuck,omitempty"`
}

// Open says whether the question waits for the user: unanswered, left to talk over, or with a review comment that
// waits for their OK.
func (q Question) Open() bool {
	return q.Answer == nil || q.Answer.Choice == store.AnswerTalk || q.Answer.Drafted()
}

// Questions are the questions about the decisions of a brief of the kinds asked about, with what the brain's decision
// notes recommend and what the user answered, by decision id. ours says the pull request is one of kamar's tasks, whose
// agent changes what the user wants changed. Of two notes of one name, the first is the one cited.
func Questions(b factory.Brief, kinds []string, notes []memory.DecisionNote, answers map[string]store.PullAnswer, ours bool) []Question {
	byName := map[string]memory.DecisionNote{}
	for _, n := range notes {
		if name := strings.ToLower(n.Name); byName[name].Path == "" {
			byName[name] = n
		}
	}
	var out []Question
	seen := map[string]bool{}
	for _, d := range b.Decisions {
		id := d.ID()
		if !d.Askable(kinds) || seen[id] {
			continue
		}
		seen[id] = true
		q := Question{ID: id, Decision: d}
		if n, ok := byName[strings.ToLower(d.Against)]; ok && d.Against != "" {
			q.Cites, q.Against = &n, true
		} else if n, ok := byName[strings.ToLower(d.Follows)]; ok && d.Follows != "" {
			q.Cites = &n
		}
		q.Ask = ask(d, q.Cites, q.Against, ours)
		if a, ok := answers[id]; ok {
			q.Answer = &a
		}
		out = append(out, q)
	}
	// A review comment that waits for the user's OK stays, though a later brief no longer has its decision as it was
	// worded then: it goes to GitHub, or not, only as the user says.
	var left []store.PullAnswer
	for id, a := range answers {
		if !seen[id] && a.Drafted() {
			left = append(left, a)
		}
	}
	slices.SortFunc(left, func(a, b store.PullAnswer) int { return a.At.Compare(b.At) })
	for _, a := range left {
		d := factory.BriefDecision{What: a.What, Instead: a.Instead, Kind: a.Kind}
		out = append(out, Question{ID: a.ID, Decision: d, Ask: ask(d, nil, false, ours), Answer: &a})
	}
	return out
}

// What each option of a question about a decision does, for whoever shows it in their own words.
const (
	DoKeep   = "keep"
	DoChange = "change"
	DoTalk   = "talk"
)

func ask(d factory.BriefDecision, cites *memory.DecisionNote, against, ours bool) factory.Decision {
	change := "kamar drafts a review comment with your decision, which goes to GitHub only once you say so, and proposes the note."
	if ours {
		change = "The task's agent changes it in another round, and kamar proposes the note for your brain."
	}
	q := factory.Decision{
		Question: clipRunes(d.What, 200),
		Options: []factory.Option{
			{Label: "Leave it as it is", Effect: "kamar proposes a note for your brain that keeps this decision for the project.", Do: DoKeep},
			{Label: clipRunes("Change it to "+d.Instead, 60), Effect: change, Do: DoChange},
			{Label: "Talk it over", Effect: "It stays open on the board, and nothing is proposed yet.", Do: DoTalk},
		},
		Recommended: OptionKeep,
	}
	switch {
	case against:
		q.Recommended = OptionChange
		q.Context = clipRunes(fmt.Sprintf("It goes against your decision %s: %s", cites.Name, cites.Description), 400)
	case cites != nil:
		q.Context = clipRunes(fmt.Sprintf("It keeps to your decision %s: %s", cites.Name, cites.Description), 400)
	}
	return q
}

// DraftComment is the review comment that tells the author of someone else's pull request the user wants a decision
// changed, and why: in what they say, or else, on a private repository, in the decision of their brain it goes
// against. On a public one nothing of the brain goes in it.
func DraftComment(d factory.BriefDecision, why string, cites *memory.DecisionNote, public, spanish bool) string {
	why = strings.TrimSpace(why)
	if why == "" && !public && cites != nil {
		why = cites.Description
	}
	var b strings.Builder
	if spanish {
		fmt.Fprintf(&b, "Sobre esta decisión: %s\n\nPrefiero cambiarlo a: %s.", d.What, strings.TrimSuffix(d.Instead, "."))
		if why != "" {
			b.WriteString("\n\nPor qué: " + why)
		}
		return b.String()
	}
	fmt.Fprintf(&b, "On this decision: %s\n\nI'd rather change it to: %s.", d.What, strings.TrimSuffix(d.Instead, "."))
	if why != "" {
		b.WriteString("\n\nWhy: " + why)
	}
	return b.String()
}

func clipRunes(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
