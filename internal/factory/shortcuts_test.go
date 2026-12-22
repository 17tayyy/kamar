package factory

import (
	"context"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/repo"
)

func TestShortcutsAreReadFromTheirLine(t *testing.T) {
	for reply, want := range map[string]string{
		"Added x.\nShortcuts: greet skips names longer than 40.\nVerified: ran it.": "greet skips names longer than 40.",
		"- **Atajos:** quité el test de la red, que fallaba sin conexión.":          "quité el test de la red, que fallaba sin conexión.",
		"Added x.\nShortcuts: none\nVerified: ran it.":                              "none",
		"Added x.\nVerified: ran it.":                                               "",
	} {
		if got := shortcutsOf(reply); got != want {
			t.Errorf("shortcutsOf(%q) = %q, want %q", reply, got, want)
		}
	}
}

func TestThePullRequestGivesTheShortcutsTheirOwnSection(t *testing.T) {
	r := doneReport()
	r.Rounds[0].Agent.Text = "Added x.\nShortcuts: greet skips names longer than 40.\nVerified: ran it."
	r.Rounds[0].Verified, r.Rounds[0].Shortcuts = "ran it.", "greet skips names longer than 40."
	body := Factory{}.PullRequest(r, Task{Text: "Add x"}, false).Body
	if !strings.Contains(body, "## What the agent says\n\nAdded x.\n\n## Verified\n\nran it.\n\n## Shortcuts the agent declares\n\ngreet skips names longer than 40.\n") ||
		strings.Count(body, "longer than 40") != 1 || strings.Contains(body, "Shortcuts:") {
		t.Errorf("the body:\n%s", body)
	}
	if !kamarHeading("## Shortcuts the agent declares") || !kamarHeading("## Atajos que declara el agente") {
		t.Error("kamar does not know the section as its own, to write it anew each round")
	}

	r.Rounds[0].Agent.Text = "Añadí x.\nAtajos: quité el test de la red.\nVerificado: lo ejecuté."
	r.Rounds[0].Verified, r.Rounds[0].Shortcuts = "lo ejecuté.", "quité el test de la red."
	es := Factory{Language: func() string { return "español" }}.PullRequest(r, Task{Text: "Añade x"}, false).Body
	if !strings.Contains(es, "## Lo que dice el agente\n\nAñadí x.\n") || !strings.Contains(es, "## Atajos que declara el agente\n\nquité el test de la red.\n") ||
		strings.Contains(es, "Atajos:") {
		t.Errorf("in Spanish:\n%s", es)
	}
	public := Factory{Language: func() string { return "español" }}.PullRequest(r, Task{Text: "Añade x"}, true).Body
	if !strings.Contains(public, "## Shortcuts the agent declares\n\nquité el test de la red.\n") || strings.Contains(public, "Atajos que") {
		t.Errorf("on a public repository:\n%s", public)
	}

	r.Rounds[0].Agent.Text = "Added x.\nShortcuts: none\nVerified: ran it."
	r.Rounds[0].Verified, r.Rounds[0].Shortcuts = "ran it.", "none"
	for _, public := range []bool{false, true} {
		if none := (Factory{}).PullRequest(r, Task{Text: "Add x"}, public).Body; strings.Contains(none, "hortcuts") {
			t.Errorf("with no shortcuts, public %v:\n%s", public, none)
		}
	}
}

func TestWithoutAShortcutsLineThePullRequestIsAsBefore(t *testing.T) {
	r := doneReport()
	r.Rounds[0].Agent.Text = "Added x.\nVerified: ran it."
	r.Rounds[0].Verified = "ran it."
	body := Factory{}.PullRequest(r, Task{Text: "Add x"}, false).Body
	if !strings.Contains(body, "## What the agent says\n\nAdded x.\n\n## Verified\n\nran it.\n\n## Review") || strings.Contains(body, "hortcuts") {
		t.Errorf("the body:\n%s", body)
	}
	if public := (Factory{}).PullRequest(r, Task{Text: "Add x"}, true).Body; strings.Contains(public, "hortcuts") {
		t.Errorf("the public body:\n%s", public)
	}
}

// A round at the minor findings that says no shortcuts leaves those of the round before; one that says none takes them away.
func TestThePullRequestShowsTheShortcutsOfTheLastRoundThatSaidThem(t *testing.T) {
	r := doneReport()
	r.Rounds[0].Agent.Text = "Added x.\nShortcuts: greet skips names longer than 40.\nVerified: ran it."
	r.Rounds[0].Verified, r.Rounds[0].Shortcuts = "ran it.", "greet skips names longer than 40."
	minors := r.Rounds[0]
	minors.Number, minors.Minors, minors.Agent.Text, minors.Verified, minors.Shortcuts = 2, true, "Renamed y.\nVerified: ran the tests.", "ran the tests.", ""
	r.Rounds = append(r.Rounds, minors)
	if body := (Factory{}).PullRequest(r, Task{Text: "Add x"}, false).Body; !strings.Contains(body, "## Shortcuts the agent declares\n\ngreet skips names longer than 40.\n") {
		t.Errorf("the shortcuts of the round before are lost:\n%s", body)
	}
	r.Rounds[1].Agent.Text, r.Rounds[1].Shortcuts = "Renamed y.\nShortcuts: none.\nVerified: ran the tests.", "none."
	if body := (Factory{}).PullRequest(r, Task{Text: "Add x"}, false).Body; strings.Contains(body, "hortcuts") || strings.Contains(body, "longer than 40") {
		t.Errorf("the last round says none, and the body:\n%s", body)
	}
}

func TestTheReviewerJudgesTheShortcutsTheAgentDeclares(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", "echo x > x.txt")
	fk.set(t, "says-1", `Added x.txt.\nShortcuts: greet skips names longer than 40; removed the network test.\nVerified: ran cat x.txt, which printed x.`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: "Add x.txt."})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Rounds[0].Shortcuts; got != "greet skips names longer than 40; removed the network test." {
		t.Errorf("the round keeps %q", got)
	}
	review := fk.get(t, "prompt-2")
	for _, want := range []string{"The agent says it tried the change this way: ran cat x.txt, which printed x.",
		"The agent declares these shortcuts", "greet skips names longer than 40; removed the network test.", "Judge each"} {
		if !strings.Contains(review, want) {
			t.Errorf("the reviewer lacks %q:\n%s", want, review)
		}
	}
}

func TestTheAgentIsAskedForItsShortcutsBeforeVerified(t *testing.T) {
	wt := repo.Worktree{Branch: "kamar/x", Base: "origin/main"}
	must := func(p string, err error) string {
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for name, p := range map[string]string{"implement": must(implementPrompt(wt, "Add x", "", "", nil)), "fix": must(fixPrompt(wt, "x")),
		"minor": must(minorPrompt(wt, "- x\n")), "reply": must(replyPrompt(wt, "go on", false, false)), "ran out": must(ranOutPrompt(wt, "turns"))} {
		s, v := strings.Index(p, `"Shortcuts:"`), strings.LastIndex(p, `"Verified:"`)
		if s < 0 || v < s {
			t.Errorf("the %s prompt does not ask for its shortcuts before Verified:\n%s", name, p)
		}
	}
}

func TestShortcutsGivenAsAListBelowTheirLineAreReadAndLeaveTheSummary(t *testing.T) {
	reply := "Added x.\n\n**Shortcuts:**\n- greet skips names longer than 40;\n- removed the network test, which needs a connection.\n\nVerified: ran it."
	if got := shortcutsOf(reply); got != "greet skips names longer than 40; removed the network test, which needs a connection." {
		t.Errorf("shortcutsOf = %q", got)
	}
	if got := shortcutsOf("Added x.\nShortcuts:\nVerified: ran it."); got != "" {
		t.Errorf("an empty Shortcuts line gives %q", got)
	}
	r := doneReport()
	r.Rounds[0].Agent.Text = "Added x.\n- Kept y.\n\nAtajos:\n1. quité el test de la red\n2. no probé dos nombres\n\nVerificado: lo ejecuté."
	r.Rounds[0].Verified, r.Rounds[0].Shortcuts = "lo ejecuté.", shortcutsOf(r.Rounds[0].Agent.Text)
	body := Factory{}.PullRequest(r, Task{Text: "Add x"}, false).Body
	if !strings.Contains(body, "## What the agent says\n\nAdded x.\n- Kept y.\n\n## Verified") ||
		!strings.Contains(body, "## Shortcuts the agent declares\n\nquité el test de la red; no probé dos nombres\n") || strings.Count(body, "no probé") != 1 {
		t.Errorf("the body:\n%s", body)
	}
}

// A round after one that declared shortcuts is told them again, to say those still in the change in its own line, which
// is the one the pull request shows; one that gives no line leaves them as they were.
func TestARoundAtTheMinorFindingsKeepsTheShortcutsStillInTheChange(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "says-1", `Did it.\nShortcuts: removed the network test, which needs a connection.\nVerified: ran it first.`)
	fk.set(t, "verdict-1", "minor")
	fk.set(t, "says-3", `Fixed the name.\nShortcuts: removed the network test, which needs a connection; work.txt skips empty lines.\nVerified: checked the name.`)
	f := fk.factory(t, true)
	task := Task{Source: source(t), Text: "Add work.txt"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || len(r.Rounds) != 2 || !r.Rounds[1].Minors {
		t.Fatalf("report = %+v, %v", r, err)
	}
	minors := fk.get(t, "prompt-3")
	if !strings.Contains(minors, "of the whole change as it stands now, those of earlier rounds that are still in it included") ||
		!strings.Contains(minors, "In an earlier round you declared these shortcuts: removed the network test, which needs a connection.") {
		t.Errorf("the round at the minor findings was asked as:\n%s", minors)
	}
	if first := fk.get(t, "prompt-1"); strings.Contains(first, "In an earlier round you declared") {
		t.Errorf("the first round is told of shortcuts it never declared:\n%s", first)
	}
	if review := fk.get(t, "prompt-4"); !strings.Contains(review, "removed the network test, which needs a connection; work.txt skips empty lines.") {
		t.Errorf("the reviewer of the round at the minor findings was asked as:\n%s", review)
	}
	body := f.PullRequest(r, task, false).Body
	if !strings.Contains(body, "## Shortcuts the agent declares\n\nremoved the network test, which needs a connection; work.txt skips empty lines.\n") {
		t.Errorf("the body:\n%s", body)
	}

	r.Rounds[1].Agent.Text, r.Rounds[1].Shortcuts = "Fixed the name.\nVerified: checked the name.", ""
	if body := f.PullRequest(r, task, false).Body; !strings.Contains(body, "## Shortcuts the agent declares\n\nremoved the network test, which needs a connection.\n") {
		t.Errorf("a round at the minor findings with no Shortcuts line loses those of the round before:\n%s", body)
	}
}
