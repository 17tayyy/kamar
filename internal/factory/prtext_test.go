package factory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
)

// repoTemplate is a repository's template for pull requests, which asks for sections of its own.
const repoTemplate = `## Qué cambia

<!-- Qué hace el cambio y por qué. -->

## Cómo se probó

<!-- Qué probaste y qué viste. -->

## Textos que cambian

<!-- Qué textos cambian, o «Ninguno». -->`

func TestATaskStartsItsPullRequestFromTheRepositorysTemplate(t *testing.T) {
	src := source(t)
	if err := os.MkdirAll(filepath.Join(src, ".github"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".github", "pull_request_template.md"), []byte(repoTemplate+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "template")
	fk := newFake(t)
	filled := `## Qué cambia\n\nAñade work.txt.\n\n## Cómo se probó\n\nNo aplica: no hay nada que abrir.\n\n## Textos que cambian\n\nNinguno.`
	fk.set(t, "description", filled)
	f := fk.factory(t, false)
	f.Visibility = func(context.Context, string) (bool, error) { return false, nil }
	task := Task{ID: "c0ffee12", Issue: "ENG-7", Source: src, Text: "Add work.txt", Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if !r.Template || r.Describe == nil {
		t.Fatalf("report: template %v, describe %+v", r.Template, r.Describe)
	}
	var asked string
	for n := 1; ; n++ {
		data, err := os.ReadFile(filepath.Join(fk.state, "prompt-"+itoa(n)))
		if err != nil {
			break
		}
		if p := promptText(data); strings.Contains(p, "starting from the repository's template") {
			asked = p
		}
	}
	if !strings.Contains(asked, "## Cómo se probó") || strings.Contains(asked, "public repository") {
		t.Errorf("the agent was asked:\n%s", asked)
	}
	p := &fakePublisher{}
	if _, err := f.Publish(context.Background(), r, task, p); err != nil {
		t.Fatal(err)
	}
	t.Logf("the pull request's description:\n%s", p.pr.Body)
	for _, want := range []string{"## Qué cambia\n\nAñade work.txt.", "## Cómo se probó\n\nNo aplica: no hay nada que abrir.",
		"## Textos que cambian\n\nNinguno.", "Fixes ENG-7", "- file: `test -f work.txt` passed", "kamar task c0ffee12"} {
		if !strings.Contains(p.pr.Body, want) {
			t.Errorf("the body lacks %q:\n%s", want, p.pr.Body)
		}
	}
	if !strings.HasPrefix(p.pr.Body, "## Qué cambia") || strings.Contains(p.pr.Body, "<!--") {
		t.Errorf("the body does not start from the filled template:\n%s", p.pr.Body)
	}
}

// TestThisRepositorysTemplateGoesWithWhatKamarWrites runs a task on a public repository with kamar's own template, twice.
func TestThisRepositorysTemplateGoesWithWhatKamarWrites(t *testing.T) {
	own, err := os.ReadFile(filepath.Join("..", "..", ".github", "pull_request_template.md"))
	if err != nil {
		t.Fatal(err)
	}
	src := templateRepo(t)
	if err := os.WriteFile(filepath.Join(src, ".github", "pull_request_template.md"), own, 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, src, "commit", "--quiet", "-am", "kamar's template")
	var headings []string
	for _, line := range strings.Split(string(own), "\n") {
		if strings.HasPrefix(line, "## ") {
			headings = append(headings, line)
		}
	}
	filled := func(round string) string {
		return headings[0] + `\n\nAdds work.txt, which the build reads.\n\n` + headings[1] + `\n\n` + round + `\n\n` + headings[2] + `\n\nNothing.`
	}
	fk := newFake(t)
	fk.set(t, "title", "feat: add work.txt")
	fk.set(t, "description", filled("Ran the build once."))
	f := fk.factory(t, false)
	f.Visibility = func(context.Context, string) (bool, error) { return true, nil }
	task := Task{ID: "c0ffee12", Source: src, Text: "Add work.txt", Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	opened := &fakePublisher{public: true}
	_, text, err := f.PublishText(context.Background(), r, task, opened)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s\n\n%s", opened.pr.Title, opened.pr.Body)
	want := strings.ReplaceAll(filled("Ran the build once."), `\n`, "\n") + "\n\n## Checks\n\n- file: passed\n"
	if opened.pr.Body != want || opened.pr.Title != "feat: add work.txt" {
		t.Errorf("the pull request is %q:\n%s\nwant\n%s", opened.pr.Title, opened.pr.Body, want)
	}

	r.PRText, r.Description = text, strings.ReplaceAll(filled("Ran the build twice."), `\n`, "\n")
	p := &editingPublisher{body: opened.pr.Body}
	if _, err := f.UpdatePR(context.Background(), r, task, 9, true, p); err != nil {
		t.Fatal(err)
	}
	if again := strings.Replace(want, "once", "twice", 1); p.edited.Body != again {
		t.Errorf("after another round the pull request says:\n%s\nwant\n%s", p.edited.Body, again)
	}
}

func TestATemplateTheAgentDidNotFillStillStartsThePullRequest(t *testing.T) {
	r := doneReport()
	r.Template, r.Description = true, repoTemplate
	body := Factory{}.PullRequest(r, Task{ID: "ab12", Text: "Add x"}, false).Body
	if !strings.HasPrefix(body, repoTemplate) || strings.Contains(body, "Add x\n") {
		t.Errorf("the body:\n%s", body)
	}
	if prTemplate(t.TempDir()) != "" || describePromptFor(true, "", "") != describePrompt || describePromptFor(false, "", "") != privatePrompt {
		t.Error("a repository without a template has one")
	}
	if p := describePromptFor(true, repoTemplate, ""); !strings.Contains(p, "public repository") || !strings.Contains(p, "## Cómo se probó") {
		t.Errorf("on a public repository with a template the agent is asked:\n%s", p)
	}
}

func TestARepositoryWithoutFixesKeepsItOutOfThePullRequest(t *testing.T) {
	for _, issue := range []string{"ENG-12", "acme/api#3"} {
		on := Factory{}.PullRequest(doneReport(), Task{ID: "ab12", Issue: issue, Text: "Add x"}, false).Body
		if !strings.Contains(on, "Fixes "+issue) {
			t.Errorf("with fixes on, the body lacks it:\n%s", on)
		}
		off := Factory{}.PullRequest(doneReport(), Task{ID: "ab12", Issue: issue, Text: "Add x", NoFixes: true}, false).Body
		t.Logf("with fixes off, %s:\n%s", issue, off)
		if strings.Contains(off, "Fixes") || !strings.Contains(off, "Add x") || !strings.Contains(off, "kamar task ab12") {
			t.Errorf("with fixes off, the body:\n%s", off)
		}
	}
}

// editingPublisher is a publisher of a pull request whose text someone else may have edited on GitHub.
type editingPublisher struct {
	fakePublisher
	body   string
	edited *github.PR
	fail   bool
}

func (p *editingPublisher) PRBody(context.Context, int) (string, error) {
	if p.fail {
		return "", errors.New("github: 502")
	}
	return p.body, nil
}

func (p *editingPublisher) EditPR(_ context.Context, _ int, pr github.PR) error {
	p.edited = &pr
	return nil
}

func TestUpdatingAPullRequestKeepsWhatItsAgentWrote(t *testing.T) {
	r := doneReport()
	task := Task{ID: "ab12", Text: "Add x", Issue: "ENG-9"}
	f := Factory{Language: func() string { return "español" }, Address: func() string { return "https://kamar.example.com" }}
	opened := f.PullRequest(r, task, false).Body
	// The agent rewrites the text by GitHub's API, in the middle of the next round, from what kamar opened.
	_, ours := kamarParts(opened)
	agent := "## Qué cambia\n\nAñade x al README.\n\n## Cómo se probó\n\nLo abrí y sale x.\n\n## Textos que cambian\n\nNinguno.\n\n" + ours + "\n"
	r.Rounds = append(r.Rounds, Round{Number: 2, Agent: r.Rounds[0].Agent,
		Gates:  []gates.Outcome{{Gate: gates.Gate{Name: "test", Command: "go test ./..."}, OK: true}, {Gate: gates.Gate{Name: "lint", Command: "make lint"}, OK: true}},
		Review: &Review{Summary: "Ahora sí."}})
	p := &editingPublisher{body: agent}
	if _, err := f.UpdatePR(context.Background(), r, task, 9, false, p); err != nil {
		t.Fatal(err)
	}
	body := p.edited.Body
	t.Logf("opened:\n%s\nedited by the agent:\n%s\nafter the round:\n%s", opened, agent, body)
	for _, want := range []string{"## Qué cambia\n\nAñade x al README.", "## Cómo se probó\n\nLo abrí y sale x.", "## Textos que cambian\n\nNinguno.",
		"## Revisión\n\nAhora sí.\n\nSin hallazgos.", "- lint: `make lint` pasa", "en 2 rondas.", "https://kamar.example.com/tasks/ab12"} {
		if !strings.Contains(body, want) {
			t.Errorf("the body lacks %q:\n%s", want, body)
		}
	}
	for _, gone := range []string{"Does what it says.", "a typo", "en 1 ronda."} {
		if strings.Contains(body, gone) {
			t.Errorf("the body still says %q:\n%s", gone, body)
		}
	}
	if n := strings.Count(body, "## Revisión"); n != 1 || strings.Count(body, "## Comprobaciones") != 1 || strings.Count(body, "Trabajo de kamar") != 1 {
		t.Errorf("kamar's sections are there %d times:\n%s", n, body)
	}
	if !strings.HasSuffix(body, "https://kamar.example.com/tasks/ab12\n") {
		t.Errorf("kamar's sections are not at its end:\n%s", body)
	}

	// What kamar wrote in another language goes too, and a text with nothing else is written anew.
	p = &editingPublisher{body: "Mine.\n\n## Review\n\nOld.\n\n## Checks\n\n- test: failed\n\nkamar task ab12, branch kamar/ab12 from main, in 1 round.\n"}
	if _, err := f.UpdatePR(context.Background(), r, task, 9, false, p); err != nil {
		t.Fatal(err)
	}
	if b := p.edited.Body; !strings.HasPrefix(b, "Mine.\n\n## Lo que dice el agente") || strings.Contains(b, "Old.") || strings.Contains(b, "kamar task") {
		t.Errorf("over English sections:\n%s", b)
	}

	// What kamar wrote of a round that needed a person goes once the task is done, wherever it was.
	p = &editingPublisher{body: "Mine.\n\n## Necesita a una persona\n\nLos gates siguen fallando.\n\n## Verificado\n\nnot run\n"}
	if _, err := f.UpdatePR(context.Background(), r, task, 9, false, p); err != nil {
		t.Fatal(err)
	}
	if b := p.edited.Body; !strings.HasPrefix(b, "Mine.\n\n## Lo que dice el agente") || strings.Contains(b, "Necesita a una persona") || strings.Contains(b, "not run") {
		t.Errorf("over a round that needed a person:\n%s", b)
	}
	p = &editingPublisher{body: ""}
	if _, err := f.UpdatePR(context.Background(), r, task, 9, false, p); err != nil || p.edited.Body != f.PullRequest(r, task, false).Body {
		t.Errorf("an empty text: %v\n%s", err, p.edited.Body)
	}
	p = &editingPublisher{body: agent, fail: true}
	if _, err := f.UpdatePR(context.Background(), r, task, 9, false, p); err == nil || p.edited != nil {
		t.Errorf("a text kamar cannot read was edited: %v, %+v", err, p.edited)
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func TestASummaryWithHeadingsIsBroughtUpToDateWhole(t *testing.T) {
	summary := func(what string) string {
		return "Did it.\n\n## Changes\n\n- " + what + "\n\n```sh\n# run it\nsh greet.sh\n```\n\n# More\n\nThe end of " + what + "."
	}
	r := doneReport()
	r.Rounds[0].Agent.Text = summary("the first round")
	r.Rounds[0].Review.Summary = "## Verdict\n\nAlmost."
	task := Task{ID: "ab12", Text: "Add x"}
	opened := Factory{}.PullRequest(r, task, false).Body
	if strings.Contains(opened, "\n## Changes") || !strings.Contains(opened, "\n#### Changes") || !strings.Contains(opened, "\n### More") ||
		!strings.Contains(opened, "```sh\n# run it\n") || !strings.Contains(opened, "#### Verdict") {
		t.Errorf("the headings inside kamar's sections:\n%s", opened)
	}
	if kept, _ := kamarParts(opened); kept != "Add x" {
		t.Errorf("of what kamar wrote, %q is taken for somebody else's", kept)
	}
	r.Rounds = append(r.Rounds, Round{Number: 2, Agent: agent.Result{Text: summary("the second round")}, Gates: r.Rounds[0].Gates,
		Review: &Review{Summary: "## Verdict\n\nDone."}})
	p := &editingPublisher{body: "Mine.\n\n" + opened}
	if _, err := (Factory{}).UpdatePR(context.Background(), r, task, 9, false, p); err != nil {
		t.Fatal(err)
	}
	body := p.edited.Body
	t.Logf("opened:\n%s\nafter the second round:\n%s", opened, body)
	for _, gone := range []string{"the first round", "Almost."} {
		if strings.Contains(body, gone) {
			t.Errorf("the text still says %q:\n%s", gone, body)
		}
	}
	for _, want := range []string{"Mine.\n\nAdd x\n\n## What the agent says", "- the second round", "The end of the second round.", "Done.", "```sh\n# run it\nsh greet.sh\n```"} {
		if !strings.Contains(body, want) {
			t.Errorf("the text lacks %q:\n%s", want, body)
		}
	}
}

func TestACodeBlockLeftOpenAboveKamarsSectionsDoesNotHideThem(t *testing.T) {
	r := doneReport()
	task := Task{ID: "ab12", Text: "Add x\n\n```sh\nsh greet.sh"}
	opened := Factory{}.PullRequest(r, task, false).Body
	r.Rounds = append(r.Rounds, Round{Number: 2, Agent: r.Rounds[0].Agent, Gates: r.Rounds[0].Gates, Review: &Review{Summary: "Done."}})
	p := &editingPublisher{body: opened}
	if _, err := (Factory{}).UpdatePR(context.Background(), r, task, 9, false, p); err != nil {
		t.Fatal(err)
	}
	body := p.edited.Body
	t.Logf("opened:\n%s\nafter the second round:\n%s", opened, body)
	if strings.Count(body, "## Review") != 1 || strings.Count(body, "## Checks") != 1 || strings.Count(body, "kamar task ab12") != 1 ||
		strings.Contains(body, "Does what it says.") || !strings.Contains(body, "Done.") || !strings.Contains(body, "```sh\nsh greet.sh") {
		t.Errorf("kamar's sections below a block left open:\n%s", body)
	}
}

// templated is a report of a task whose agent filled the repository's template as described.
func templated(described string) Report {
	r := doneReport()
	r.Template = true
	r.Description = "## Qué cambia\n\nAñade x.\n\n## Cómo se probó\n\n" + described + "\n\n## Textos que cambian\n\nNinguno."
	return r
}

func TestATemplateNobodyEditedIsWrittenAnewWithEachRound(t *testing.T) {
	task := Task{ID: "ab12", Text: "Add x", Issue: "ENG-9"}
	f := Factory{}
	first := &fakePublisher{}
	_, text, err := f.PublishText(context.Background(), templated("Ronda 1: probado A."), task, first)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text, "## Qué cambia") || !strings.Contains(text, "Ronda 1: probado A.") || strings.Contains(text, "## Checks") {
		t.Fatalf("kamar keeps as its own text:\n%s", text)
	}
	r := templated("Ronda 2 desde describe.")
	r.PRText = text
	r.Rounds = append(r.Rounds, Round{Number: 2, Agent: r.Rounds[0].Agent, Gates: r.Rounds[0].Gates, Review: &Review{Summary: "Done."}})

	// Nobody touched it: the description of the new round replaces that of the first.
	p := &editingPublisher{body: first.pr.Body}
	again, err := f.UpdatePR(context.Background(), r, task, 9, false, p)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("opened:\n%s\nafter the second round, untouched:\n%s", first.pr.Body, p.edited.Body)
	if strings.Contains(p.edited.Body, "Ronda 1") || !strings.Contains(p.edited.Body, "## Cómo se probó\n\nRonda 2 desde describe.") ||
		strings.Count(p.edited.Body, "## Qué cambia") != 1 || !strings.Contains(p.edited.Body, "Fixes ENG-9") || !strings.Contains(p.edited.Body, "Done.") {
		t.Errorf("an untouched description after the second round:\n%s", p.edited.Body)
	}
	if !strings.Contains(again, "Ronda 2 desde describe.") || strings.Contains(again, "Ronda 1") {
		t.Errorf("kamar keeps as its own text after the second round:\n%s", again)
	}

	// Somebody edited it: what they wrote stays, and so does what kamar keeps as its own.
	edited := strings.Replace(first.pr.Body, "Ronda 1: probado A.", "Probado a mano en el móvil.", 1)
	p = &editingPublisher{body: edited}
	kept, err := f.UpdatePR(context.Background(), r, task, 9, false, p)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("edited on GitHub:\n%s\nafter the second round:\n%s", edited, p.edited.Body)
	if !strings.Contains(p.edited.Body, "## Cómo se probó\n\nProbado a mano en el móvil.") || strings.Contains(p.edited.Body, "Ronda 2") || !strings.Contains(p.edited.Body, "Done.") {
		t.Errorf("an edited description after the second round:\n%s", p.edited.Body)
	}
	if kept != text {
		t.Errorf("after an edit kamar keeps as its own text:\n%s\nwant what it wrote before:\n%s", kept, text)
	}
}

func TestARoundWhoseAgentWritesNoDescriptionKeepsTheOneBefore(t *testing.T) {
	t.Parallel()
	src := source(t)
	if err := os.MkdirAll(filepath.Join(src, ".github"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".github", "pull_request_template.md"), []byte(repoTemplate+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "template")
	fk := newFake(t)
	fk.set(t, "description", `## Qué cambia\n\nAñade work.txt.\n\n## Cómo se probó\n\nRonda 1.`)
	f := fk.factory(t, false)
	f.Visibility = func(context.Context, string) (bool, error) { return false, nil }
	task := Task{ID: "c0ffee12", Source: src, Text: "Add work.txt", Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || r.Description != "## Qué cambia\n\nAñade work.txt.\n\n## Cómo se probó\n\nRonda 1." {
		t.Fatalf("the first round: %q, %v", r.Description, err)
	}
	// The agent of the next round writes none: the description of the first stays, not the template as it is.
	fk.set(t, "description", "")
	task.Prior, task.Reply = &r, "Go on"
	again, err := f.Run(context.Background(), task)
	if err != nil || len(again.Rounds) != 2 {
		t.Fatalf("the second round: %+v, %v", again.Rounds, err)
	}
	if again.Description != r.Description || !again.Template {
		t.Errorf("after a round with no description: %q", again.Description)
	}

	// A first round with none starts from the template as it is.
	fk.set(t, "description", "")
	first, err := f.Run(context.Background(), Task{ID: "c0ffee13", Source: src, Text: "Add work.txt", Gates: task.Gates})
	if err != nil || first.Description != repoTemplate {
		t.Errorf("a first round with no description: %q, %v", first.Description, err)
	}
}

// templateRepo is a source repository with a template for pull requests.
func templateRepo(t *testing.T) string {
	t.Helper()
	src := source(t)
	if err := os.MkdirAll(filepath.Join(src, ".github"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".github", "pull_request_template.md"), []byte(repoTemplate+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, src, "add", ".")
	git(t, src, "commit", "--quiet", "-m", "template")
	return src
}

func TestThePullRequestSaysWhatTheLastRoundLeft(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", `echo hello > greet.txt && git add greet.txt && git commit --quiet -m "Greet in greet.txt"`)
	fk.set(t, "title", "Greet in greet.txt")
	fk.set(t, "description", `## Qué cambia\n\nAñade un saludo en greet.txt.\n\n## Cómo se probó\n\nRonda 1.\n\n## Textos que cambian\n\nNinguno.`)
	f := fk.factory(t, false)
	f.Visibility = func(context.Context, string) (bool, error) { return false, nil }
	task := Task{ID: "c0ffee12", Issue: "ENG-7", Source: templateRepo(t), Text: "Add a greeting", Gates: []gates.Gate{{Name: "file", Command: "test -f greet.txt"}}}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || r.Title != "Greet in greet.txt" {
		t.Fatalf("the first round: title %q, %+v, %v", r.Title, r, err)
	}
	opened := &fakePublisher{}
	_, text, err := f.PublishText(context.Background(), r, task, opened)
	if err != nil {
		t.Fatal(err)
	}
	r.PRText = text

	// The second round changes what the branch does: the greeting becomes a farewell, in another file.
	fk.set(t, "implementer", `git rm --quiet greet.txt && echo bye > farewell.txt && git add farewell.txt && git commit --quiet -m "Address the review"`)
	fk.set(t, "title", "Say farewell in farewell.txt")
	fk.set(t, "description", `## Qué cambia\n\nAñade una despedida en farewell.txt, en lugar del saludo.\n\n## Cómo se probó\n\nRonda 2.\n\n## Textos que cambian\n\nNinguno.`)
	task.Gates = []gates.Gate{{Name: "file", Command: "test -f farewell.txt"}}
	task.Prior, task.Reply = &r, "No greeting: say farewell instead, in farewell.txt."
	again, err := f.Run(context.Background(), task)
	if err != nil || !again.Done() || len(again.Rounds) != 2 {
		t.Fatalf("the second round: %+v, %v", again, err)
	}

	// The agent was asked for both from the branch as it ended up, with every commit and the diff of the two rounds.
	var asked string
	for n := 1; ; n++ {
		data, err := os.ReadFile(filepath.Join(fk.state, "prompt-"+itoa(n)))
		if err != nil {
			break
		}
		if p := promptText(data); strings.Contains(p, "write the pull request's description") {
			asked = p
		}
	}
	t.Logf("the second round's agent was asked:\n%s", asked)
	for _, want := range []string{titleMark, "as it stands now, after all its rounds", "- Greet in greet.txt\n- Address the review",
		"- added farewell.txt, +1 -0", "+bye"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	if strings.Contains(asked, "+hello") {
		t.Error("the prompt shows the greeting the second round took out as part of the branch")
	}

	p := &editingPublisher{body: opened.pr.Body}
	if _, err := f.UpdatePR(context.Background(), again, task, 9, false, p); err != nil {
		t.Fatal(err)
	}
	t.Logf("opened as %q:\n%s\nafter the second round, as %q:\n%s", opened.pr.Title, opened.pr.Body, p.edited.Title, p.edited.Body)
	if opened.pr.Title != "Greet in greet.txt" || p.edited.Title != "Say farewell in farewell.txt" {
		t.Errorf("the title went from %q to %q", opened.pr.Title, p.edited.Title)
	}
	if !strings.HasPrefix(p.edited.Body, "## Qué cambia\n\nAñade una despedida en farewell.txt") || strings.Contains(p.edited.Body, "saludo en greet.txt") ||
		strings.Contains(p.edited.Body, "Ronda 1") || !strings.Contains(p.edited.Body, "Fixes ENG-7") {
		t.Errorf("the description after the second round:\n%s", p.edited.Body)
	}
}

func TestATitleIsWhatTheAgentMarked(t *testing.T) {
	for in, want := range map[string]string{
		"Here.\nTITLE: Say farewell\nDESCRIPTION\nIt says farewell.\nEND DESCRIPTION": "Say farewell",
		"**TITLE:** `fix(pager): skip no page`\nDESCRIPTION\nx\nEND DESCRIPTION":      "fix(pager): skip no page",
		"DESCRIPTION\nTITLE: inside it\nEND DESCRIPTION":                              "",
		"No title at all.": "",
	} {
		if got := titleIn(in); got != want {
			t.Errorf("titleIn(%q) = %q, want %q", in, got, want)
		}
	}

	// A title from the agent goes before the branch's first commit, on a private repository and on a public one, and
	// a report without one, as one made before kamar asked for it, keeps its title from that commit.
	r := doneReport()
	r.Commits = []string{"Greet the reader", "Address the review"}
	if got := (Factory{}).PullRequest(r, Task{Text: "Greet"}, false).Title; got != "Greet the reader" {
		t.Errorf("with no title from the agent: %q", got)
	}
	r.Title = "Say farewell to the reader"
	for _, public := range []bool{false, true} {
		if got := (Factory{}).PullRequest(r, Task{Text: "Greet"}, public).Title; got != "Say farewell to the reader" {
			t.Errorf("public %v: the title is %q", public, got)
		}
	}
	r.NeedsHuman = true
	if got := (Factory{}).PullRequest(r, Task{Text: "Greet"}, false).Title; got != "[needs human] Say farewell to the reader" {
		t.Errorf("needing a person: %q", got)
	}
}

func TestOnAPrivateRepositoryWithoutTemplateThePullRequestSaysWhatTheLastRoundLeft(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", `echo hello > greet.txt && git add greet.txt && git commit --quiet -m "Greet in greet.txt"`)
	fk.set(t, "title", "Greet in greet.txt")
	fk.set(t, "description", "Adds a greeting in greet.txt.")
	f := fk.factory(t, false)
	f.Visibility = func(context.Context, string) (bool, error) { return false, nil }
	task := Task{ID: "c0ffee12", Issue: "ENG-7", Source: source(t), Text: "Add a greeting", Gates: []gates.Gate{{Name: "file", Command: "test -f greet.txt"}}}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || r.Template || r.Title != "Greet in greet.txt" {
		t.Fatalf("the first round: title %q, %+v, %v", r.Title, r, err)
	}
	opened := &fakePublisher{}
	_, text, err := f.PublishText(context.Background(), r, task, opened)
	if err != nil {
		t.Fatal(err)
	}
	r.PRText = text

	fk.set(t, "implementer", `git rm --quiet greet.txt && echo bye > farewell.txt && git add farewell.txt && git commit --quiet -m "Address the review"`)
	fk.set(t, "title", "Say farewell in farewell.txt")
	fk.set(t, "description", "Adds a farewell in farewell.txt, in place of the greeting.")
	task.Gates = []gates.Gate{{Name: "file", Command: "test -f farewell.txt"}}
	task.Prior, task.Reply = &r, "No greeting: say farewell instead, in farewell.txt."
	again, err := f.Run(context.Background(), task)
	if err != nil || !again.Done() || len(again.Rounds) != 2 {
		t.Fatalf("the second round: %+v, %v", again, err)
	}
	var asked string
	for n := 1; ; n++ {
		data, err := os.ReadFile(filepath.Join(fk.state, "prompt-"+itoa(n)))
		if err != nil {
			break
		}
		if p := promptText(data); strings.Contains(p, "write the pull request's description") {
			asked = p
		}
	}
	if !strings.Contains(asked, "in the language the task is in") || strings.Contains(asked, "public repository") ||
		!strings.Contains(asked, "- Greet in greet.txt\n- Address the review") || !strings.Contains(asked, "+bye") {
		t.Errorf("the second round's agent was asked:\n%s", asked)
	}

	p := &editingPublisher{body: opened.pr.Body}
	if _, err := f.UpdatePR(context.Background(), again, task, 9, false, p); err != nil {
		t.Fatal(err)
	}
	t.Logf("opened as %q:\n%s\nafter the second round, as %q:\n%s", opened.pr.Title, opened.pr.Body, p.edited.Title, p.edited.Body)
	if opened.pr.Title != "Greet in greet.txt" || p.edited.Title != "Say farewell in farewell.txt" {
		t.Errorf("the title went from %q to %q", opened.pr.Title, p.edited.Title)
	}
	want := "Adds a farewell in farewell.txt, in place of the greeting.\n\nFixes ENG-7\n\n## The task, as it was asked\n\nAdd a greeting\n"
	if !strings.HasPrefix(p.edited.Body, want) || strings.Contains(p.edited.Body, "Adds a greeting in greet.txt") || strings.Count(p.edited.Body, "## The task, as it was asked") != 1 {
		t.Errorf("the description after the second round:\n%s", p.edited.Body)
	}
}

func TestATaskThatEndsWithItsIssuesLineDoesNotHaveItTwice(t *testing.T) {
	r := doneReport()
	r.Description = "Adds x."
	body := Factory{}.PullRequest(r, Task{ID: "ab12", Issue: "ENG-9", Text: "Add x\n\nFixes ENG-9"}, false).Body
	if strings.Count(body, "Fixes ENG-9") != 1 || !strings.HasPrefix(body, "Adds x.\n\n## The task, as it was asked\n\nAdd x\n\nFixes ENG-9\n") {
		t.Errorf("the body:\n%s", body)
	}
}

func TestATemplatesOwnTaskSectionStaysWhereItIs(t *testing.T) {
	r := doneReport()
	r.Template = true
	r.Description = "## La tarea\n\nAñadir x.\n\n## Qué cambia\n\nAñade x."
	task := Task{ID: "ab12", Text: "Add x"}
	f := Factory{Language: func() string { return "español" }}
	opened := &fakePublisher{}
	_, text, err := f.PublishText(context.Background(), r, task, opened)
	if err != nil {
		t.Fatal(err)
	}
	r.PRText = text
	r.Rounds = append(r.Rounds, Round{Number: 2, Agent: r.Rounds[0].Agent, Gates: r.Rounds[0].Gates, Review: &Review{Summary: "Hecho."}})
	p := &editingPublisher{body: opened.pr.Body}
	kept, err := f.UpdatePR(context.Background(), r, task, 9, false, p)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("after the second round:\n%s", p.edited.Body)
	if !strings.HasPrefix(p.edited.Body, r.Description+"\n") || !strings.HasPrefix(kept, "## La tarea\n\nAñadir x.") || strings.Count(p.edited.Body, "## La tarea") != 1 {
		t.Errorf("the template's own section moved, or is taken for kamar's:\n%s\nkept: %q", p.edited.Body, kept)
	}
}
