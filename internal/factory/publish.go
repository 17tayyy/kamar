package factory

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/address"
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

// PushFailed is the push of a task's branch that failed: its pull request lacks what the branch has now, so the task
// is not done until a person sees to it.
type PushFailed struct {
	Branch string
	Err    error
}

func (e PushFailed) Error() string {
	return fmt.Sprintf("pushing %s: %v", e.Branch, e.Err)
}

func (e PushFailed) Unwrap() error {
	return e.Err
}

// Unpushed is whether a report needed a person, and why, before kamar could not push its branch.
type Unpushed struct {
	NeedsHuman bool   `json:",omitempty"`
	Why        string `json:",omitempty"`
}

// MarkUnpushed has the report need a person because kamar could not push its branch, which why says, keeping what it
// said before for Pushed.
func (r *Report) MarkUnpushed(why string) {
	if r.Unpushed == nil {
		r.Unpushed = &Unpushed{NeedsHuman: r.NeedsHuman, Why: r.Why}
	}
	r.NeedsHuman, r.Why = true, joinWhy(r.Unpushed.Why, why)
}

// Pushed takes back from the report the person its branch's failed push asked for, once kamar pushed it: the report
// says again what it said before. It says whether there was any to take back.
func (r *Report) Pushed() bool {
	if r.Unpushed == nil {
		return false
	}
	r.NeedsHuman, r.Why, r.Unpushed = r.Unpushed.NeedsHuman, r.Unpushed.Why, nil
	return true
}

func joinWhy(why, more string) string {
	if why == "" {
		return more
	}
	return why + "; " + more
}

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
// as the publisher says it is now, the pull request is written for anyone to read. Before the push, CheckPatch scans
// the branch: one that adds a credential is not pushed, and what it changes in CI, dependencies and URLs goes in the
// pull request.
func (f Factory) Publish(ctx context.Context, r Report, t Task, p Publisher) (github.Opened, error) {
	pr, _, err := f.PublishText(ctx, r, t, p)
	return pr, err
}

// PublishText is Publish, and says too what kamar wrote in the pull request outside its sections, for the report to
// keep as PRText.
func (f Factory) PublishText(ctx context.Context, r Report, t Task, p Publisher) (github.Opened, string, error) {
	if !r.Publishable() {
		return github.Opened{}, "", ErrNotDone
	}
	public := PublicOn(ctx, p, t.MarkedPublic)
	if public && !r.Public {
		return github.Opened{}, "", ErrMadePrivate
	}
	if pushed(ctx, r, p) {
		// The branch went out already, as when only opening its pull request failed: the scan only says what the pull
		// request has to, and a worktree that is not here leaves the report's as it was.
		_ = ScanBranch(ctx, &r)
	} else {
		if err := CheckPatch(ctx, &r); err != nil {
			return github.Opened{}, "", PushFailed{Branch: r.Worktree.Branch, Err: err}
		}
		if err := p.Push(ctx, r.Worktree); err != nil {
			return github.Opened{}, "", PushFailed{Branch: r.Worktree.Branch, Err: err}
		}
	}
	pr := f.PullRequest(r, t, public)
	opened, err := p.OpenPR(ctx, pr)
	written, _ := kamarParts(pr.Body)
	return opened, written, err
}

// PublicOn says whether anyone may read what kamar writes through p, as WritesPublic does with what p's repository's
// GitHub says now: a p that cannot tell counts as public.
func PublicOn(ctx context.Context, p Publisher, marked bool) bool {
	return WritesPublic(marked, func() (bool, error) {
		v, ok := p.(interface {
			Public(ctx context.Context) (bool, error)
		})
		if !ok {
			return true, nil
		}
		return v.Public(ctx)
	})
}

// WritesPublic is the one place that says whether anyone may read what kamar writes on GitHub in a repository: its
// tasks' branches, commits and pull requests, the pull requests that revert them and the drafts of the comments on
// decisions. It is when kamar.yaml marks the repository public (marked), whatever GitHub says, as for one about to be
// opened; or else when GitHub says it is public now, or cannot tell. onGitHub asks GitHub, only when marked does not
// settle it; nil when kamar has no way to ask, which counts as private. What depends on who may really read the
// repository or open pull requests in it, such as briefing them on its own, asks GitHub instead.
func WritesPublic(marked bool, onGitHub func() (bool, error)) bool {
	if marked {
		return true
	}
	if onGitHub == nil {
		return false
	}
	public, err := onGitHub()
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

// NeedsHuman starts the title of the pull request of a task that needs a person.
const NeedsHuman = "[needs human] "

// PullRequest is the draft pull request of a task's branch as its report stands. On a public repository it says only
// what the agent wrote for anyone to read, how the checks went and which open pull requests touch the same files, as
// anyone can see there: neither the task, nor other work kamar has not published, nor kamar, nor its issue unless it is one
// of the repository itself, which anyone reads too.
func (f Factory) PullRequest(r Report, t Task, public bool) github.PR {
	if public {
		return github.PR{
			Title: publicTitle(r),
			Head:  r.Worktree.Branch,
			Base:  strings.TrimPrefix(r.Worktree.Base, "origin/"),
			Body:  publicBody(r, t, f.overlaps(r.ID, true)...),
			Draft: true,
		}
	}
	title := prTitle(r, t)
	if r.NeedsHuman {
		title = NeedsHuman + title
	}
	return github.PR{
		Title: title,
		Head:  r.Worktree.Branch,
		Base:  strings.TrimPrefix(r.Worktree.Base, "origin/"),
		Body:  prBody(r, t, f.language(), f.address(), f.pages(r.ID), f.overlaps(r.ID, false)...),
		Draft: true,
	}
}

// UpdatePR brings the open pull request number of a task up to date once a round of it ends: its title, as the report
// now calls for, and its text. Of the text, kamar's sections, those it writes from the report, and its footer are
// written anew. The rest, too, when it is still what kamar wrote there last, as r.PRText says, such as the
// repository's template as the agent filled it in the round before; but when somebody edited it since, as the task's
// agent through GitHub's API, it stays as they left it. UpdatePR returns what kamar has written outside its sections
// now, for the report to keep as PRText. A publisher that cannot read the text has it written anew; one that cannot
// edit leaves the pull request as it is.
func (f Factory) UpdatePR(ctx context.Context, r Report, t Task, number int, public bool, p Publisher) (string, error) {
	ed, ok := p.(interface {
		EditPR(ctx context.Context, number int, pr github.PR) error
	})
	if !ok || number == 0 {
		return r.PRText, nil
	}
	pr := f.PullRequest(r, t, public)
	written, _ := kamarParts(pr.Body)
	if rd, ok := p.(interface {
		PRBody(ctx context.Context, number int) (string, error)
	}); ok {
		now, err := rd.PRBody(ctx, number)
		if err != nil {
			return r.PRText, fmt.Errorf("reading the text of pull request #%d: %w", number, err)
		}
		pr.Body, written = keepWritten(now, pr.Body, r.PRText)
	}
	if err := ed.EditPR(ctx, number, pr); err != nil {
		return r.PRText, err
	}
	return written, nil
}

// keepWritten is the text a pull request should have, from the one it has now and fresh, the one kamar would write:
// kamar's sections are those of fresh, at its end, where kamar writes them. The rest is fresh's when nobody touched
// what kamar wrote there last, written, and otherwise the one it has now. It returns too what kamar wrote outside its
// sections, which stays written once somebody edited it. A text with nothing besides kamar's sections, as one somebody
// emptied, is fresh whole. With written unknown, as for a pull request opened before kamar kept it, the text it has
// counts as edited.
func keepWritten(now, fresh, written string) (string, string) {
	kept, _ := kamarParts(now)
	others, ours := kamarParts(fresh)
	switch {
	case kept == "":
		return fresh, others
	case written != "" && kept == written:
		kept, written = others, others
	}
	if kept == "" {
		return ours + "\n", written
	}
	if ours == "" {
		return kept + "\n", written
	}
	return kept + "\n\n" + ours + "\n", written
}

// kamarParts splits a pull request's text into what is not kamar's, and kamar's own sections, each from its heading to
// the next one, and the lines of its footer, in either language kamar writes in.
func kamarParts(body string) (others, ours string) {
	var kept, mine []string
	var block []string
	flush := func() {
		if b := strings.TrimSpace(strings.Join(block, "\n")); b != "" {
			mine = append(mine, b)
		}
		block = nil
	}
	in, fenced := false, false
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		fence := strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")
		switch {
		case in && (fenced || fence):
			// A code block in one of kamar's sections is whole in it: what looks like a heading in it is not one. Only
			// those are followed, so that a block somebody else left open does not hide kamar's sections below it.
			fenced = fenced != fence
			block = append(block, line)
		case kamarHeading(trimmed):
			flush()
			in = true
			block = append(block, line)
		case strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "## "):
			flush()
			in = false
			kept = append(kept, line)
		case kamarFooter(trimmed):
			flush()
			in = false
			mine = append(mine, trimmed)
		case in:
			block = append(block, line)
		default:
			kept = append(kept, line)
		}
	}
	flush()
	return strings.TrimSpace(blankRuns.ReplaceAllString(strings.Join(kept, "\n"), "\n\n")), strings.Join(mine, "\n\n")
}

// nested is text kamar puts inside one of its sections of a pull request, with its headings of the first two levels
// taken two levels down, outside code blocks: one of them would end kamar's section there, and what is below it would
// stay in the pull request as somebody else's text, round after round.
func nested(text string) string {
	lines := strings.Split(text, "\n")
	fenced := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~"):
			fenced = !fenced
		case !fenced && (strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "## ")):
			lines[i] = "##" + trimmed
		}
	}
	return strings.Join(lines, "\n")
}

// blankRuns are two or more blank lines in a row, which taking kamar's sections out of a text may leave.
var blankRuns = regexp.MustCompile(`\n(?:[ \t]*\n){2,}`)

// kamarHeading says whether a line is the heading of one of the sections of a pull request kamar writes from the
// task's report, which change from one round to the next: the task, below the agent's description, under a heading no
// template for pull requests would have, whether it needs a person, what its agent says and verified, what it chose
// not to fix, the shortcuts it declares, its review, its checks, what kamar found in the branch before pushing it and in
// its tests, and the other work on the same files.
func kamarHeading(line string) bool {
	for _, w := range []prWords{english, spanish} {
		for _, h := range []string{w.task, w.needsHuman, w.agentSays, w.verified, w.notFixed, w.review, w.checks, w.lookAt, w.shortcuts,
			w.weakened, w.overlaps} {
			if line == "## "+h {
				return true
			}
		}
	}
	return false
}

// kamarFooter says whether a line is one of kamar's footer of a pull request: the task, its branch and its rounds, or
// the links to its page and to the pages it published in kamar.
func kamarFooter(line string) bool {
	for _, w := range []prWords{english, spanish} {
		for _, format := range []string{w.footer, w.page, w.pages} {
			if prefix, _, _ := strings.Cut(format, "%"); strings.HasPrefix(line, prefix) {
				return true
			}
		}
	}
	return false
}

// prTitle is the title the agent wrote at the end of its last round, of the branch as it stands. Without one, as for a
// task done before kamar asked for it, it is the subject of the branch's first commit, the one of its main change,
// whole: the next ones tend to be fixes. Commits kamar made of what an agent left uncommitted do not count; with no
// other, it is the first line of the task.
func prTitle(r Report, t Task) string {
	if title := strings.TrimSpace(r.Title); title != "" {
		return title
	}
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
	if title := strings.TrimSpace(r.Title); title != "" {
		return title
	}
	if c := mainCommit(r, true); c != "" {
		return c
	}
	if d := firstLine(r.Description); d != "" {
		return clip(strings.TrimRight(d, "."), 72)
	}
	return publicLeftoversSubject
}

// publicBody is the text of a task's pull request on a public repository: the description its agent wrote for anyone
// to read and, below it, the line that links its issue when ownIssue gives one, the open pull requests on the same files,
// the shortcuts its agent declares and each check by its name and whether it passed.
func publicBody(r Report, t Task, overlaps ...Overlap) string {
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
	if issue := ownIssue(t); issue != "" && trailerOf(d) == "" {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("Fixes " + issue + "\n")
	}
	for _, part := range []string{lookAt(r.Scan, english), weakenedSection(r.Weakened, english),
		overlapsSection(overlaps, english, true), shortcutsSection(r, english)} {
		if part == "" {
			continue
		}
		if b.Len() == 0 {
			part = strings.TrimPrefix(part, "\n")
		}
		b.WriteString(part)
	}
	if gs := r.Judged().Gates; len(gs) > 0 {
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

// Overlap is other work that touches files a task touches too: an open pull request, by its number, a task at work, by
// its id, or both for a task that goes on with its pull request. Queued says that task was started but still waits in
// the queue, and More is how many files Files leaves out.
type Overlap struct {
	Pull   int      `json:"pull,omitempty"`
	Task   string   `json:"task,omitempty"`
	Title  string   `json:"title"`
	Queued bool     `json:"queued,omitempty"`
	Files  []string `json:"files"`
	More   int      `json:"more_files,omitempty"`
}

// String is the overlap in a line, for whoever starts the task.
func (o Overlap) String() string {
	who := fmt.Sprintf("#%d", o.Pull)
	if o.Task != "" {
		who = "task " + o.Task
		var is []string
		if o.Pull != 0 {
			is = append(is, fmt.Sprintf("#%d", o.Pull))
		}
		if o.Queued {
			is = append(is, "queued")
		}
		if len(is) > 0 {
			who += " (" + strings.Join(is, ", ") + ")"
		}
	}
	files := strings.Join(o.Files, ", ")
	if o.More > 0 {
		files += fmt.Sprintf(", %d more", o.More)
	}
	return who + " " + o.Title + ": " + files
}

// overlaps is what Overlaps gives. A public pull request leaves out the work with no pull request whatever that gives.
func (f *Factory) overlaps(id string, public bool) []Overlap {
	if f.Overlaps == nil {
		return nil
	}
	all := f.Overlaps(id, public)
	if public {
		all = slices.DeleteFunc(slices.Clone(all), func(o Overlap) bool { return o.Pull == 0 })
	}
	return all
}

// overlapsSection is the section of a pull request that names the other work on the same files, for whoever merges
// them to know. On a public repository it names the pull requests alone, by their number. It is empty when there is none, and starts with a
// blank line otherwise.
func overlapsSection(overlaps []Overlap, w prWords, public bool) string {
	if len(overlaps) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## " + w.overlaps + "\n\n")
	for _, o := range overlaps {
		what := fmt.Sprintf("#%d", o.Pull)
		switch {
		case public || o.Task == "":
		case o.Pull == 0:
			what = fmt.Sprintf(w.atWork, o.Task, codeSpan(o.Title))
		default:
			what = fmt.Sprintf(w.atWorkOn, o.Pull, o.Task)
		}
		files := make([]string, len(o.Files))
		for i, f := range o.Files {
			files[i] = codeSpan(f)
		}
		if o.More > 0 {
			files = append(files, fmt.Sprintf(w.more, o.More))
		}
		fmt.Fprintf(&b, "- %s: %s\n", what, strings.Join(files, ", "))
	}
	return b.String()
}

// PageLink is a page a task's agent published in kamar, as its pull request links it.
type PageLink struct{ Title, URL string }

// pages are the pages the task published, for its pull request to link them.
func (f *Factory) pages(id string) []PageLink {
	if f.Pages == nil {
		return nil
	}
	return f.Pages(id)
}

// prWords are the words of the text kamar adds to a pull request, in one language.
type prWords struct {
	needsHuman, agentSays, review, noFindings, checks, passed, failed, round, rounds, footer string
	flaky, verified, page, notFixed, skipped, task, afterMinors, pages                       string
	// stillOpen says the minor findings of an approved change that it ends with are still open, and stillOpenAfter
	// after how many rounds at them.
	stillOpen, stillOpenAfter string
	// dropped heads the findings a second reading of the code did not confirm, and unconfirmed says of each the severity
	// it had and why.
	dropped, unconfirmed string
	// lookAt heads what kamar found in the branch before pushing it, and ci, dependencies and urls name each kind.
	lookAt, ci, dependencies, urls string
	// shortcuts heads what the agent says it took as shortcuts.
	shortcuts string
	// weakened heads the tests the change weakens, deleted, removed, fewer and skips name each kind, and andMore says
	// how many of one it leaves out.
	weakened, deleted, removed, fewer, skips, unread, andMore string
	// overlaps heads the other work that touches the same files: atWork is a task that runs, by its id and title,
	// atWorkOn the one that goes on with a pull request, and more how many files it leaves out.
	overlaps, atWork, atWorkOn, more string
	// sinceApproved says the reviewer read only what changed since a commit it had approved, and afterApproved goes
	// before what the agent says of its rounds since, which kept the trial of that commit.
	// triedApart goes before what it says of a trial of only what changed since that commit, after that of the whole.
	sinceApproved, afterApproved, triedApart string
}

var english = prWords{"Needs a human", "What the agent says", "Review", "No findings.", "Checks", "passed", "failed",
	"1 round", "%d rounds", "kamar task %s, branch %s from %s, in %s.", "flaky: it failed once and passed when run again",
	"Verified", "The evidence of the trial and the whole task, in kamar: %s", "What the agent chose not to fix",
	"skipped: the change touches none of %s", "The task, as it was asked", "After the minor findings of the review:",
	"The pages it published, in kamar: %s",
	"Still open: the reviewer approved the change with these minor findings.",
	"Still open after %s at the minor findings: the reviewer approved the change with these.",
	"Not confirmed: a second reading of the code showed that these findings of the reviewer do not hold, and nobody has to fix them.",
	"found as %s; %s",
	"Before merging, look at", "CI it changes", "What it adds to the dependencies", "URLs it adds",
	"Shortcuts the agent declares",
	"Tests it weakens", "Test files it deletes", "Tests it removes", "Tests left with fewer assertions",
	"Skips it adds, or tests it runs alone", "kamar could not read its tests", "and %d more",
	"Other work on the same files", "kamar task %s, at work (%s)", "#%d, which kamar task %s goes on with", "%d more",
	"The reviewer had approved the change at commit %s, and read only what changed since.",
	"Of what changed since, which needed no new trial:",
	"What changed since was tried on its own:"}

var spanish = prWords{"Necesita a una persona", "Lo que dice el agente", "Revisión", "Sin hallazgos.", "Comprobaciones", "pasa", "falla",
	"1 ronda", "%d rondas", "Trabajo de kamar %s, rama %s desde %s, en %s.", "inestable: falló una vez y pasó al repetirla",
	"Verificado", "La evidencia de la prueba y la tarea entera, en kamar: %s", "Lo que el agente decidió no arreglar",
	"no se pasa: el cambio no toca %s", "La tarea, tal como se pidió", "Tras los hallazgos menores de la revisión:",
	"Las páginas que publicó, en kamar: %s",
	"Siguen abiertos: el revisor aprobó el cambio con estos hallazgos menores.",
	"Siguen abiertos tras %s con los hallazgos menores: el revisor aprobó el cambio con estos.",
	"Sin confirmar: una segunda lectura del código vio que estos hallazgos del revisor no se sostienen, y nadie tiene que arreglarlos.",
	"era %s; %s",
	"Antes de mergear, mira", "Lo que cambia del CI", "Lo que añade a las dependencias", "Las URLs que añade",
	"Atajos que declara el agente",
	"Tests que debilita", "Ficheros de test que borra", "Tests que quita", "Tests con menos aserciones",
	"Tests que salta, o que corre solos", "kamar no pudo leer sus tests", "y %d más",
	"Otro trabajo en los mismos ficheros", "la tarea de kamar %s, en marcha (%s)", "#%d, con el que sigue la tarea de kamar %s", "%d más",
	"El revisor ya había aprobado el cambio en el commit %s, y leyó solo lo que cambió desde entonces.",
	"De lo que cambió después, que no hacía falta probar otra vez:",
	"Lo que cambió después se probó aparte:"}

// wordsFor are the words of a pull request in the user's language, when kamar has them, or else in English.
func wordsFor(language string) prWords {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "es", "español", "espanol", "spanish", "castellano":
		return spanish
	}
	return english
}

// ownIssue is the task's issue when it is one of its own repository on GitHub, which whoever reads its pull request
// reads too, unless the repository says its pull requests link none.
func ownIssue(t Task) string {
	issue := strings.TrimSpace(t.Issue)
	if t.NoFixes || !githubIssue.MatchString(issue) {
		return ""
	}
	name, _, _ := strings.Cut(issue, "#")
	if r, err := github.Upstream(context.Background(), t.Source); err != nil || !strings.EqualFold(r.String(), name) {
		return ""
	}
	return issue
}

// githubIssue is an issue on GitHub as kamar names it, such as acme/api#12.
var githubIssue = regexp.MustCompile(`^[\w.-]+/[\w.-]+#[0-9]+$`)

// prBody is the text of a task's pull request: the repository's template for pull requests as its agent filled it, or
// else the description its agent wrote of the branch as it stands, with the task below it, or the task alone when the
// agent wrote none, as for a task done before kamar asked for one; and, unless its repository says not to, the line
// that links its issue, of Linear or GitHub, when it has one. Its evidence stays in kamar, whose address the link to it takes: the
// pull request carries only what the agent says it verified.
func prBody(r Report, t Task, language, kamar string, pages []PageLink, overlaps ...Overlap) string {
	w := wordsFor(language)
	var b strings.Builder
	task := strings.TrimSpace(t.Text)
	head, d := task, strings.TrimSpace(r.Description)
	if d != "" {
		// The repository's template, as the agent filled it, says what the change is in the repository's own words; the
		// agent's description, what it is after its last round, which may no longer be what the task asked at first.
		head = d
	}
	b.WriteString(head + "\n")
	// Below a description that is not the template goes the task, which may end with the line that links its issue, as
	// one saved before kamar wrote that line only here.
	withTask := head == d && !r.Template && task != ""
	if issue := strings.TrimSpace(t.Issue); !t.NoFixes && (linearIssue.MatchString(issue) || githubIssue.MatchString(issue)) && trailerOf(head) == "" &&
		!(withTask && trailerOf(task) != "") {
		b.WriteString("\nFixes " + issue + "\n")
	}
	if t.OwnIssue != "" {
		// Nothing outside kamar closes it.
		b.WriteString("\nIssue: " + t.OwnIssue + "\n")
	}
	if withTask {
		b.WriteString("\n## " + w.task + "\n\n" + nested(task) + "\n")
	}
	b.WriteString(lookAt(r.Scan, w))
	b.WriteString(weakenedSection(r.Weakened, w))
	b.WriteString(overlapsSection(overlaps, w, false))
	last := r.Last()
	if r.NeedsHuman {
		b.WriteString("\n## " + w.needsHuman + "\n\n" + nested(upper(r.Why)) + ".\n")
	}
	summary := strings.TrimSpace(last.Agent.Text)
	if last.Verified != "" {
		summary = withoutVerified(summary)
	}
	if last.Shortcuts != "" {
		summary = withoutShortcuts(summary)
	}
	verified, since := r.Verified()
	if slices.ContainsFunc(r.Rounds, func(rd Round) bool { return rd.Minors }) {
		summary = withoutNotFixed(summary)
	}
	if summary != "" {
		b.WriteString("\n## " + w.agentSays + "\n\n" + nested(summary) + "\n")
	}
	if verified != "" {
		b.WriteString("\n## " + w.verified + "\n\n")
		if before := r.earlierTrials(r.standsOn(r.judgedAt())); len(before) > 0 {
			b.WriteString(nested(strings.Join(before, "\n\n")) + "\n\n" + w.triedApart + " ")
		}
		b.WriteString(nested(verified) + "\n")
		if since != "" {
			after := w.afterMinors
			if i := r.approvedRound(); slices.ContainsFunc(r.Rounds[i+1:], func(rd Round) bool { return rd.Kept > 0 }) {
				after = w.afterApproved
			}
			b.WriteString("\n" + after + " " + nested(since) + "\n")
		}
	}
	b.WriteString(shortcutsSection(r, w))
	if left := stillLeft(r.Rounds); len(left) > 0 {
		b.WriteString("\n## " + w.notFixed + "\n\n")
		for _, l := range left {
			b.WriteString("- " + nested(l) + "\n")
		}
	}
	judged := r.Judged()
	if v := judged.Review; v != nil && v.Invalid == "" {
		b.WriteString("\n## " + w.review + "\n\n")
		if v.Since != "" {
			fmt.Fprintf(&b, w.sinceApproved+"\n\n", short(v.Since))
		}
		if v.Summary != "" {
			b.WriteString(nested(v.Summary) + "\n\n")
		}
		if len(v.Findings) > 0 {
			open := v.Open()
			dropped := slices.DeleteFunc(slices.Clone(v.Findings), Finding.Open)
			if len(open) > 0 {
				if v.Approved() {
					// kamar sent them back to the agent no more: they are still open, for the user to see before merging.
					b.WriteString(stillOpen(w, r.Rounds) + "\n\n")
				}
				b.WriteString(listFindings(open))
			}
			if len(dropped) > 0 {
				if len(open) > 0 {
					b.WriteString("\n")
				}
				b.WriteString(w.dropped + "\n\n" + findingLines(dropped, w.unconfirmed))
			}
		} else {
			b.WriteString(w.noFindings + "\n")
		}
	}
	if len(judged.Gates) > 0 {
		b.WriteString("\n## " + w.checks + "\n\n")
		for _, g := range judged.Gates {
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
	if page := address.Of(kamar, address.Task(r.ID)); page != "" {
		fmt.Fprintf(&b, "\n"+w.page+"\n", page)
	}
	if len(pages) > 0 {
		links := make([]string, len(pages))
		for i, p := range pages {
			links[i] = fmt.Sprintf("[%s](%s)", strings.NewReplacer("[", "", "]", "", "\n", " ").Replace(p.Title), p.URL)
		}
		fmt.Fprintf(&b, "\n"+w.pages+"\n", strings.Join(links, ", "))
	}
	return b.String()
}

// stillOpen says, in the words w, that the minor findings an approved change ends with are still open, and after how
// many of the task's rounds at them, when it had any.
func stillOpen(w prWords, rounds []Round) string {
	n := 0
	for _, rd := range rounds {
		if rd.Minors && !rd.Cut {
			n++
		}
	}
	switch n {
	case 0:
		return w.stillOpen
	case 1:
		return fmt.Sprintf(w.stillOpenAfter, w.round)
	}
	return fmt.Sprintf(w.stillOpenAfter, fmt.Sprintf(w.rounds, n))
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
		if page := address.Of(f.address(), address.Task(u.Task)); page != "" {
			task += ": " + page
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

// withoutShortcuts is an agent's summary without its "Shortcuts:" lines, and the list below one that says nothing else,
// which the pull request says on their own.
func withoutShortcuts(summary string) string {
	var kept []string
	lines := strings.Split(summary, "\n")
	for i := 0; i < len(lines); i++ {
		said, ok := shortcutsLine(lines[i])
		if !ok {
			kept = append(kept, lines[i])
			continue
		}
		if said == "" {
			if items, end := listAfter(lines, i+1); len(items) > 0 {
				i = end - 1
			}
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// shortcutsSection is the section of a pull request with the shortcuts the agent says it took, as of the last round
// that said it, in the words w; it is empty when it says it took none, and starts with a blank line otherwise.
func shortcutsSection(r Report, w prWords) string {
	said := r.Shortcuts()
	if said == "" {
		return ""
	}
	return "\n## " + w.shortcuts + "\n\n" + nested(said) + "\n"
}

// lookAt is the section of a pull request that says, for whoever reviews it, what kamar found in the branch before
// pushing it that runs or reaches beyond the code: the files of CI it changes, what it adds to the dependencies and the
// URLs it adds. It is empty when the branch has none, and starts with a blank line otherwise.
func lookAt(s *PatchScan, w prWords) string {
	if !s.Warns() {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## " + w.lookAt + "\n\n")
	for _, kind := range []struct {
		name  string
		items []string
	}{{w.ci, s.CI}, {w.dependencies, s.Dependencies}, {w.urls, s.URLs}} {
		if len(kind.items) == 0 {
			continue
		}
		b.WriteString("- " + kind.name + ":\n")
		for _, item := range kind.items {
			b.WriteString("  - " + codeSpan(item) + "\n")
		}
	}
	return b.String()
}

// weakenedSection is the section of a pull request that lists the tests the change weakens, which kamar never merges by
// itself. It is empty when it weakens none, and starts with a blank line otherwise.
func weakenedSection(s *Weakened, w prWords) string {
	if !s.Any() {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## " + w.weakened + "\n\n")
	var unread []string
	if s.Unread != "" {
		unread = []string{s.Unread}
	}
	for _, kind := range []struct {
		name  string
		items []string
		more  int
	}{{w.unread, unread, 0}, {w.deleted, s.Deleted, s.More.Deleted}, {w.removed, s.Removed, s.More.Removed},
		{w.fewer, s.Fewer, s.More.Fewer}, {w.skips, s.Skips, s.More.Skips}} {
		if len(kind.items) == 0 {
			continue
		}
		b.WriteString("- " + kind.name + ":\n")
		for _, item := range kind.items {
			b.WriteString("  - " + codeSpan(item) + "\n")
		}
		if kind.more > 0 {
			b.WriteString("  - " + fmt.Sprintf(w.andMore, kind.more) + "\n")
		}
	}
	return b.String()
}

// codeSpan is text as inline code in markdown, fenced with more backticks than it has in a row.
func codeSpan(text string) string {
	longest, run := 0, 0
	for _, c := range text {
		if c == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if longest > 0 {
		return fence + " " + text + " " + fence
	}
	return fence + text + fence
}
