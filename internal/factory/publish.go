package factory

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
)

// Publisher pushes a task's branch and opens its pull request.
type Publisher interface {
	Push(ctx context.Context, w repo.Worktree) error
	OpenPR(ctx context.Context, pr github.PR) (github.Opened, error)
}

// ErrNotDone refuses to publish a task that is neither done nor waiting for a person.
var ErrNotDone = errors.New("the task is not done: its branch stays here")

// ErrMadePrivate refuses to push the branch of a task made for a private repository to one that is public now, or
// whose visibility GitHub does not say: its name and kamar's commits on it would show the task.
var ErrMadePrivate = errors.New("the repository is public now, or GitHub does not say, but the task's branch and kamar's " +
	"commits were made for a private one, with the task in them: kamar does not push them, and a person has to take it")

// Publishable reports whether a task's branch is worth a pull request: it is done, or it needs a person and has
// commits for them to look at. A task that ends with its report never is.
func (r Report) Publishable() bool {
	if r.ReportOnly {
		return false
	}
	return r.Done() || r.NeedsHuman && len(r.Commits) > 0
}

// Publish pushes the branch of a done task, or of one that needs a person, and opens a draft pull request for it. Its
// title is the subject of the branch's first commit, marked when a person has to take over. On a public repository,
// as the publisher says it is now, the pull request is written for anyone to read.
func (f Factory) Publish(ctx context.Context, r Report, t Task, p Publisher) (github.Opened, error) {
	if !r.Publishable() {
		return github.Opened{}, ErrNotDone
	}
	public := PublicOn(ctx, p)
	if public && !r.Public {
		return github.Opened{}, ErrMadePrivate
	}
	if !pushed(ctx, r, p) {
		if err := p.Push(ctx, r.Worktree); err != nil {
			return github.Opened{}, fmt.Errorf("pushing %s: %w", r.Worktree.Branch, err)
		}
	}
	return p.OpenPR(ctx, f.PullRequest(r, t, public))
}

// PublicOn says whether anyone may read what kamar writes through p: when its repository is public, as GitHub says
// now, or when p cannot tell.
func PublicOn(ctx context.Context, p Publisher) bool {
	v, ok := p.(interface {
		Public(ctx context.Context) (bool, error)
	})
	if !ok {
		return true
	}
	public, err := v.Public(ctx)
	return err != nil || public
}

// pushed says whether the repository's branch already has the last commit of the report, as when publishing again
// where the worktree is not.
func pushed(ctx context.Context, r Report, p Publisher) bool {
	ps, ok := p.(interface {
		Pushed(ctx context.Context, branch, sha string) (bool, error)
	})
	if !ok || len(r.Log) == 0 || r.Worktree.Branch == "" {
		return false
	}
	done, err := ps.Pushed(ctx, r.Worktree.Branch, r.Log[len(r.Log)-1].SHA)
	return err == nil && done
}

// PullRequest is the draft pull request of a task's branch as its report stands. On a public repository it says only
// what the agent wrote for anyone to read and how the checks went: neither the task, nor its issue, nor kamar.
func (f Factory) PullRequest(r Report, t Task, public bool) github.PR {
	if public {
		return github.PR{
			Title: publicTitle(r),
			Head:  r.Worktree.Branch,
			Base:  strings.TrimPrefix(r.Worktree.Base, "origin/"),
			Body:  publicBody(r),
			Draft: true,
		}
	}
	title := prTitle(r, t)
	if r.NeedsHuman {
		title = "[needs human] " + title
	}
	return github.PR{
		Title: title,
		Head:  r.Worktree.Branch,
		Base:  strings.TrimPrefix(r.Worktree.Base, "origin/"),
		Body:  prBody(r, t, f.language(), f.address()),
		Draft: true,
	}
}

// prTitle is the subject of the branch's first commit, the one of its main change, whole: the next ones tend to be
// fixes. Commits kamar made of what an agent left uncommitted do not count; with no other, it is the first line of the
// task.
func prTitle(r Report, t Task) string {
	if c := mainCommit(r, false); c != "" {
		return c
	}
	return clip(firstLine(t.Text), 72)
}

// mainCommit is the subject of the branch's first commit that is not one kamar made, on a public repository when
// public says so, or "" when it has none.
func mainCommit(r Report, public bool) string {
	for _, c := range r.Commits {
		if !strings.HasPrefix(c, leftoversSubject) && !(public && c == publicLeftoversSubject) {
			return c
		}
	}
	return ""
}

// publicTitle is prTitle for a public repository: with only kamar's commits, the first line of the agent's description.
func publicTitle(r Report) string {
	if c := mainCommit(r, true); c != "" {
		return c
	}
	if d := firstLine(r.Description); d != "" {
		return clip(strings.TrimRight(d, "."), 72)
	}
	return publicLeftoversSubject
}

// publicBody is the text of a task's pull request on a public repository: the description its agent wrote for anyone
// to read and, below it, each check by its name and whether it passed.
func publicBody(r Report) string {
	var b strings.Builder
	d := strings.TrimSpace(r.Description)
	if c := mainCommit(r, true); d == "" && c != "" {
		// With no description from the agent, as for a pull request opened before its repository was public, its
		// main commit says what it changes.
		d = c
	}
	if d != "" {
		b.WriteString(d + "\n")
	}
	if gs := r.Last().Gates; len(gs) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("## " + english.checks + "\n\n")
		for _, g := range gs {
			state := english.passed
			if !g.OK {
				state = english.failed
			} else if g.Skipped != "" {
				state = fmt.Sprintf(english.skipped, strings.Join(g.Gate.Paths, ", "))
			}
			fmt.Fprintf(&b, "- %s: %s\n", g.Gate.Name, state)
		}
	}
	return b.String()
}

// prWords are the words of the text kamar adds to a pull request, in one language.
type prWords struct {
	needsHuman, agentSays, review, noFindings, checks, passed, failed, round, rounds, footer string
	flaky, verified, page, notFixed, skipped                                                 string
}

var english = prWords{"Needs a human", "What the agent says", "Review", "No findings.", "Checks", "passed", "failed",
	"1 round", "%d rounds", "kamar task %s, branch %s from %s, in %s.", "flaky: it failed once and passed when run again",
	"Verified", "The evidence of the trial and the whole task, in kamar: %s", "What the agent chose not to fix",
	"skipped: the change touches none of %s"}

var spanish = prWords{"Necesita a una persona", "Lo que dice el agente", "Revisión", "Sin hallazgos.", "Comprobaciones", "pasa", "falla",
	"1 ronda", "%d rondas", "Trabajo de kamar %s, rama %s desde %s, en %s.", "inestable: falló una vez y pasó al repetirla",
	"Verificado", "La evidencia de la prueba y la tarea entera, en kamar: %s", "Lo que el agente decidió no arreglar",
	"no se pasa: el cambio no toca %s"}

// wordsFor are the words of a pull request in the user's language, when kamar has them, or else in English.
func wordsFor(language string) prWords {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "es", "español", "espanol", "spanish", "castellano":
		return spanish
	}
	return english
}

// githubIssue is an issue on GitHub as kamar names it, such as acme/api#12.
var githubIssue = regexp.MustCompile(`^[\w.-]+/[\w.-]+#[0-9]+$`)

// prBody is the text of a task's pull request, which links its issue, of Linear or GitHub, when it has one. Its evidence stays in kamar, which address links to: the pull request
// carries only what the agent says it verified.
func prBody(r Report, t Task, language, address string) string {
	w := wordsFor(language)
	var b strings.Builder
	b.WriteString(strings.TrimSpace(t.Text) + "\n")
	if issue := strings.TrimSpace(t.Issue); (linearIssue.MatchString(issue) || githubIssue.MatchString(issue)) && trailerOf(t.Text) == "" {
		b.WriteString("\nFixes " + issue + "\n")
	}
	last := r.Last()
	if r.NeedsHuman {
		b.WriteString("\n## " + w.needsHuman + "\n\n" + upper(r.Why) + ".\n")
	}
	summary := strings.TrimSpace(last.Agent.Text)
	if last.Verified != "" {
		summary = withoutVerified(summary)
	}
	if slices.ContainsFunc(r.Rounds, func(rd Round) bool { return rd.Minors }) {
		summary = withoutNotFixed(summary)
	}
	if summary != "" {
		b.WriteString("\n## " + w.agentSays + "\n\n" + summary + "\n")
	}
	if last.Verified != "" {
		b.WriteString("\n## " + w.verified + "\n\n" + last.Verified + "\n")
	}
	if left := stillLeft(r.Rounds); len(left) > 0 {
		b.WriteString("\n## " + w.notFixed + "\n\n")
		for _, l := range left {
			b.WriteString("- " + l + "\n")
		}
	}
	if v := last.Review; v != nil && v.Invalid == "" {
		b.WriteString("\n## " + w.review + "\n\n")
		if v.Summary != "" {
			b.WriteString(v.Summary + "\n\n")
		}
		if len(v.Findings) > 0 {
			b.WriteString(listFindings(v.Findings))
		} else {
			b.WriteString(w.noFindings + "\n")
		}
	}
	if len(last.Gates) > 0 {
		b.WriteString("\n## " + w.checks + "\n\n")
		for _, g := range last.Gates {
			state := w.passed
			if !g.OK {
				state = w.failed
			} else if g.Skipped != "" {
				state = fmt.Sprintf(w.skipped, strings.Join(g.Gate.Paths, ", "))
			} else if g.Flaky {
				state = w.passed + " (" + w.flaky + ")"
			}
			fmt.Fprintf(&b, "- %s: `%s` %s\n", g.Gate.Name, g.Gate.Command, state)
		}
	}
	rounds := w.round
	if len(r.Rounds) != 1 {
		rounds = fmt.Sprintf(w.rounds, len(r.Rounds))
	}
	fmt.Fprintf(&b, "\n"+w.footer+"\n", r.ID, r.Worktree.Branch, strings.TrimPrefix(r.Worktree.Base, "origin/"), rounds)
	if address != "" {
		fmt.Fprintf(&b, "\n"+w.page+"\n", address+"/tasks/"+r.ID)
	}
	return b.String()
}

// Undone is a pull request kamar merged by itself that the user undoes: its number, its title, its task and why the
// user undoes it, if they said.
type Undone struct {
	Number int
	Title  string
	Task   string
	Reason string
}

type revertWords struct{ undoes, why, task string }

var revertEnglish = revertWords{"Undoes #%d, \"%s\", which kamar merged by itself.", "Why", "kamar task %s"}

var revertSpanish = revertWords{"Deshace #%d, «%s», que kamar mergeó solo.", "Motivo", "Tarea de kamar %s"}

// RevertPR is the pull request that undoes u from branch head onto base, ready for the user to merge: never a draft,
// and never one kamar merges by itself. It says what it undoes and why, in the user's language and with a link to the
// task, or, on a public repository, only what it undoes and the user's reason, in English, without the task or kamar.
func (f Factory) RevertPR(u Undone, head, base string, public bool) github.PR {
	title := clip(`Revert "`+u.Title+`"`, 120)
	reason := strings.TrimSpace(u.Reason)
	var b strings.Builder
	if public {
		fmt.Fprintf(&b, "Reverts #%d, \"%s\".\n", u.Number, u.Title)
		if reason != "" {
			b.WriteString("\n## " + revertEnglish.why + "\n\n" + reason + "\n")
		}
		return github.PR{Title: title, Head: head, Base: base, Body: b.String()}
	}
	w := revertEnglish
	if wordsFor(f.language()) == spanish {
		w = revertSpanish
	}
	fmt.Fprintf(&b, w.undoes+"\n", u.Number, u.Title)
	if reason != "" {
		b.WriteString("\n## " + w.why + "\n\n" + reason + "\n")
	}
	if u.Task != "" {
		task := fmt.Sprintf(w.task, u.Task)
		if address := f.address(); address != "" {
			task += ": " + address + "/tasks/" + u.Task
		}
		b.WriteString("\n" + task + "\n")
	}
	return github.PR{Title: title, Head: head, Base: base, Body: b.String()}
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// withoutNotFixed is an agent's summary without the lines that say what it chose not to fix, which the pull request
// says on their own.
func withoutNotFixed(summary string) string {
	var kept []string
	for _, line := range strings.Split(summary, "\n") {
		if notFixedLine(line) == "" {
			kept = append(kept, line)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// withoutVerified is an agent's summary without its "Verified:" lines, which the pull request says on their own.
func withoutVerified(summary string) string {
	var kept []string
	for _, line := range strings.Split(summary, "\n") {
		if verifiedOf(line) == "" {
			kept = append(kept, line)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}
