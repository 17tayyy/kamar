package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	wongmemory "github.com/17tayyy/wong/memory"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// The next release of a repository: what its main branch has since its latest release, what each of its pull
// requests leaves to do on deploying, as the repository's release settings in kamar.yaml pick it, the notes of the
// brain left for the release, who prepares it, and what is done.

func init() {
	repoProp := map[string]any{"repo": str(repoArg + " It may be left out when kamar follows one repository.")}
	tools = append(tools,
		tool{
			Name:  "get_next_release",
			Title: "Read what the next release carries",
			Description: "The next release of a repository: the pull requests merged into its main branch since its latest release, " +
				"each with its brief, the risks of those kamar's reviewer did not approve, the sections of its description and the files it touches that the repository " +
				"says matter on deploying (such as steps to deploy or scripts to run); the notes of the user's brain left for " +
				"the release (pending: release); a checklist of each of those with who checked it as done and when; and who " +
				"holds the release; and how GitHub Actions last went on the main branch (ci), as kamar last read it. Prepare a release only after taking it with take_release. " +
				"after_deploy is what the reviewer of a merged pull request left to do once it is deployed, whatever carried it: each stays, release after release, until it is checked, " +
				"and is in the checklist too. " +
				"A repository that ships on each merge (on_merge) has no next release: it lists no pull requests and says what runs in production instead (running, says), with its after_deploy.",
			InputSchema: object(nil, repoProp),
			Annotations: readOnly,
			run:         getNextRelease,
		},
		tool{
			Name:  "take_release",
			Title: "Take the next release",
			Description: "Hold the next release of a repository while you prepare it: a release is prepared only after taking " +
				"it, and by one session at a time. When another session or the user holds it, this fails and says who and " +
				"since when: then do not prepare it, and tell the user. It is let go with drop_release, or on its own when " +
				"the new release's tag appears. kamar never tags nor deploys. A repository that ships on each merge has no release to take.",
			InputSchema: object(nil, repoProp),
			Annotations: idempotent,
			run:         takeRelease,
		},
		tool{
			Name:        "drop_release",
			Title:       "Let go of the next release",
			Description: "Let go of the next release of a repository this session holds, such as when it gives up preparing it.",
			InputSchema: object(nil, repoProp),
			Annotations: idempotent,
			run:         dropRelease,
		},
		tool{
			Name:  "check_release_item",
			Title: "Check a thing to do on deploying",
			Description: "Mark one item of the next release's checklist, as get_next_release lists it, as done, or as not done " +
				"with done false; kamar records who and when. Check only what was really done. Only the session that holds the " +
				"release may check its items: take it first; when another holds it, this fails and says who. Those of after_deploy " +
				"are of no release: any session checks them, once done in production, without taking one, and they leave the list.",
			InputSchema: object([]string{"item"}, map[string]any{
				"repo": repoProp["repo"],
				"item": str("The item, as the checklist of get_next_release names it."),
				"done": boolean("Whether it is done; true when left out."),
			}),
			Annotations: idempotent,
			run:         checkReleaseItem,
		},
	)
}

type userKey struct{}
type machineKey struct{}
type kamarKey struct{}

// AsUser marks a request as the user's own, from kamar's app, on the device named, rather than a session's.
func AsUser(ctx context.Context, device string) context.Context {
	return context.WithValue(WithMachine(ctx, device), userKey{}, true)
}

// AsKamar marks a request as kamar's own, with nobody asking for it: a task it has go on is not one the user did.
func AsKamar(ctx context.Context) context.Context {
	return context.WithValue(ctx, kamarKey{}, true)
}

func byKamar(ctx context.Context) bool {
	alone, _ := ctx.Value(kamarKey{}).(bool)
	return alone
}

// WithMachine names the computer a request comes from.
func WithMachine(ctx context.Context, machine string) context.Context {
	return context.WithValue(ctx, machineKey{}, machine)
}

// stopper is who a request that stops a task comes from, as the task keeps it, with why: the user from the device
// named, or a Claude Code session from the computer it is on.
func (s *Server) stopper(ctx context.Context, reason string) store.Stop {
	machine, _ := ctx.Value(machineKey{}).(string)
	if user, _ := ctx.Value(userKey{}).(bool); user {
		return store.Stop{By: store.StopByUser, Name: machine, Reason: reason}
	}
	return store.Stop{By: store.StopBySession, Name: s.session(ctx), Machine: machine, Reason: reason}
}

// actor is who a request comes from, or errNoSession when it is neither the user nor a session the agent names: one
// of a connection's own ends with it, and could hold a release nobody can drop again.
func (s *Server) actor(ctx context.Context) (store.Actor, error) {
	machine, _ := ctx.Value(machineKey{}).(string)
	if user, _ := ctx.Value(userKey{}).(bool); user {
		return store.Actor{User: true, Machine: machine}, nil
	}
	session := s.session(ctx)
	if session == "" || ofConnection(session) {
		return store.Actor{}, errNoSession
	}
	return store.Actor{Session: session, Machine: machine}, nil
}

type holderView struct {
	Who   string      `json:"who"`
	By    store.Actor `json:"by"`
	Since *time.Time  `json:"since"`
	After string      `json:"after,omitempty"`
	// You says the release is held by whoever asks.
	You bool `json:"you,omitempty"`
}

func (s *Server) holderView(ctx context.Context, h store.ReleaseHold) *holderView {
	v := &holderView{Who: h.By.String(), By: h.By, Since: at(h.Since), After: h.Base}
	if me, err := s.actor(ctx); err == nil {
		v.You = me.Same(h.By)
	}
	return v
}

type checkView struct {
	Item string              `json:"item"`
	What string              `json:"what"`
	Done *store.ReleaseCheck `json:"done,omitempty"`
}

type sectionView struct {
	Item    string              `json:"item"`
	Heading string              `json:"heading"`
	Text    string              `json:"text"`
	Done    *store.ReleaseCheck `json:"done,omitempty"`
}

type fileView struct {
	Item   string              `json:"item"`
	Path   string              `json:"path"`
	Status string              `json:"status,omitempty"`
	Done   *store.ReleaseCheck `json:"done,omitempty"`
}

type nextPull struct {
	Number   int                 `json:"number"`
	Title    string              `json:"title"`
	Author   string              `json:"author"`
	URL      string              `json:"url,omitempty"`
	Task     string              `json:"task,omitempty"`
	Issue    string              `json:"issue,omitempty"`
	Merged   *time.Time          `json:"merged"`
	Summary  string              `json:"summary,omitempty"`
	Why      string              `json:"why,omitempty"`
	Risks    []factory.BriefRisk `json:"risks,omitempty"`
	Areas    []string            `json:"areas,omitempty"`
	Check    []string            `json:"check,omitempty"`
	Sections []sectionView       `json:"sections,omitempty"`
	Files    []fileView          `json:"files,omitempty"`
}

type noteView struct {
	Item        string              `json:"item"`
	Path        string              `json:"path"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Done        *store.ReleaseCheck `json:"done,omitempty"`
}

// afterDeployView is something left to do once a merged pull request is deployed.
type afterDeployView struct {
	Item   string     `json:"item"`
	What   string     `json:"what"`
	Why    string     `json:"why,omitempty"`
	Pull   int        `json:"pull"`
	Title  string     `json:"title"`
	URL    string     `json:"url,omitempty"`
	Task   string     `json:"task"`
	Merged *time.Time `json:"merged"`
}

// afterDeployItem starts the item of something left to do after deploying, before its number.
const afterDeployItem = "deploy:"

// LeftAfterDeploy is what is left to do after deploying the merged pull requests of the repository called name, each with
// the item check_release_item takes for it, the latest merged first.
func (s *Server) LeftAfterDeploy(name string) ([]LeftToDo, error) {
	all, err := s.Store.AfterDeploys(name)
	out := make([]LeftToDo, 0, len(all))
	for _, d := range all {
		out = append(out, leftOf(d))
	}
	return out, err
}

func leftOf(d store.AfterDeploy) LeftToDo {
	return LeftToDo{Item: fmt.Sprintf("%s%d", afterDeployItem, d.ID), What: fmt.Sprintf("#%d %s", d.Pull.Number, d.What)}
}

type nextReleaseView struct {
	Repo    string     `json:"repo"`
	After   string     `json:"after,omitempty"`
	AfterAt *time.Time `json:"after_at,omitempty"`
	Branch  string     `json:"branch,omitempty"`
	// Deploys is how the repository reaches production: "tag", or "merge" when each merge into a branch does.
	Deploys string          `json:"deploys"`
	CI      *store.BranchCI `json:"ci,omitempty"`
	Holder  *holderView     `json:"holder,omitempty"`
	Pulls   []nextPull      `json:"pulls"`
	Notes   []noteView      `json:"notes"`
	// Sections and Files are what the repository's release settings pick from each pull request.
	Sections []string `json:"sections,omitempty"`
	Files    []string `json:"files,omitempty"`
	// AfterDeploy is what is left to do once what merged is deployed, whatever release carried it.
	AfterDeploy []afterDeployView `json:"after_deploy,omitempty"`
	Checklist   []checkView       `json:"checklist"`
	Left        int               `json:"left_to_do"`
	// OnMerge says each merge reaches production on its own: the repository has no next release, and Running says
	// what runs instead.
	OnMerge bool         `json:"on_merge,omitempty"`
	Running *runningView `json:"running,omitempty"`
	Says    string       `json:"says,omitempty"`
}

// runningView is the version of a repository that ships on each merge that runs in production, and since when.
type runningView struct {
	Commit string     `json:"commit,omitempty"`
	Since  *time.Time `json:"since,omitempty"`
	// From is how kamar knows it: "update", what kamar's update of itself installed and runs, or "ci", the newest
	// commit of the main branch whose CI passed, as kamar last read it.
	From string `json:"from"`
	// Installed says kamar's update of itself installed it; otherwise Since is when this kamar started.
	Installed bool `json:"installed,omitempty"`
	// Workers are the computers that run tasks, on now, with another version of kamar.
	Workers []workerVersion `json:"workers,omitempty"`
}

type workerVersion struct {
	Machine string `json:"machine"`
	Version string `json:"version"`
}

// releaseRepo is the one of kamar's repositories a reference names, with its owner/name.
func (s *Server) releaseRepo(ctx context.Context, ref string) (config.Repo, string, error) {
	repos := s.repos()
	if strings.TrimSpace(ref) == "" {
		if len(repos) == 1 {
			return repos[0], s.repoOf(ctx, repos[0].Source), nil
		}
		return config.Repo{}, "", errors.New("say which repository in repo")
	}
	for _, r := range repos {
		if name := s.repoOf(ctx, r.Source); refers(ref, r.Source, name) {
			return r, name, nil
		}
	}
	return config.Repo{}, "", fmt.Errorf("%q is not one of kamar's repositories", ref)
}

// branchOf is the main branch of a repository, where its next release gathers, or empty when kamar cannot tell.
func (s *Server) branchOf(ctx context.Context, r config.Repo) string {
	if r.Base != "" {
		return r.Base
	}
	if s.Data == "" {
		return ""
	}
	dir := repo.CloneDir(s.Data, r.Source)
	if _, err := os.Stat(dir); err != nil {
		// kamar clones a repository on its first task there: until then, one on this computer says it itself.
		if !repo.IsCheckout(r.Source) {
			return ""
		}
		dir = r.Source
	}
	s.mu.Lock()
	b, ok := s.branches[dir]
	s.mu.Unlock()
	if ok && s.clock().Sub(b.read) < branchKept {
		return b.name
	}
	b = mainBranch{name: repo.DefaultBranchOf(ctx, dir), read: s.clock()}
	if ctx.Err() != nil {
		return b.name
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.branches == nil {
		s.branches = map[string]mainBranch{}
	}
	s.branches[dir] = b
	return b.name
}

// mainBranch is the main branch of a clone, as git said it when it was read.
type mainBranch struct {
	name string
	read time.Time
}

// branchKept is how long the main branch of a clone is taken from the last time git said it.
const branchKept = 10 * time.Minute

// sinceRelease are the pull requests of a repository that no release of rels, its releases with the newest first, carries
// yet, as NextPulls picks them, with their texts if whole. It reads only those merged since the newest.
func (s *Server) sinceRelease(name, branch string, rels []store.Release, whole bool) ([]store.Pull, error) {
	if len(rels) == 0 {
		pulls, err := s.Store.Pulls(name, false, 5000)
		return NextPulls(pulls, rels, branch), err
	}
	refs := make([]store.PullRef, len(rels[0].Pulls))
	for i, n := range rels[0].Pulls {
		refs[i] = store.PullRef{Repo: name, Number: n}
	}
	last, err := s.Store.PullsNamed(refs)
	if err != nil {
		return nil, err
	}
	pulls, err := s.Store.PullsMergedSince(name, carriedUpTo(last, rels[0]), whole)
	if err != nil {
		return nil, err
	}
	// Those of the newest release tell NextPulls what came after it, and are in no next one.
	return NextPulls(append(last, pulls...), rels, branch), nil
}

// carriedUpTo is when the last pull request a release carried merged, of pulls, or when the release was made when it
// carried none of them.
func carriedUpTo(pulls []store.Pull, r store.Release) time.Time {
	var last time.Time
	for _, p := range pulls {
		if slices.Contains(r.Pulls, p.Pull.Number) && p.Pull.Merged != nil && p.Pull.Merged.After(last) {
			last = *p.Pull.Merged
		}
	}
	if last.IsZero() {
		return r.At
	}
	return last
}

// NextPulls are the pull requests merged into branch, any branch when empty, that no release carries yet and that
// came after the latest release, newest first. A pull request came after it when it merged later than the last one
// the latest release carried, or than the release itself when it carried none.
func NextPulls(pulls []store.Pull, releases []store.Release, branch string) []store.Pull {
	released := map[int]bool{}
	for _, r := range releases {
		for _, n := range r.Pulls {
			released[n] = true
		}
	}
	var after time.Time
	if len(releases) > 0 {
		after = carriedUpTo(pulls, releases[0])
	}
	var out []store.Pull
	for _, p := range pulls {
		if p.Pull.Merged == nil || released[p.Pull.Number] || (branch != "" && p.Pull.Base != branch) || !p.Pull.Merged.After(after) {
			continue
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Pull.Merged.After(*out[j].Pull.Merged) })
	return out
}

// Section is a section of a pull request's description: the heading it was asked for, the heading as written, and
// what it says.
type Section struct {
	Asked, Heading, Text string
}

var (
	commentRE     = regexp.MustCompile(`(?s)<!--.*?-->`)
	headingRE     = regexp.MustCompile(`^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$`)
	boldHeadingRE = regexp.MustCompile(`^\s*\*\*([^*]+?):?\*\*:?\s*$`)
	foldAccents   = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n", "à", "a", "è", "e", "ò", "o", "ç", "c")
)

func foldText(s string) string {
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(foldAccents.Replace(strings.ToLower(s))), ":"))
}

// heading reads a line as a heading of markdown, # to ######, or a line all in bold, which goes under any heading.
func heading(line string) (level int, text string, ok bool) {
	if m := headingRE.FindStringSubmatch(line); m != nil {
		return len(m[1]), m[2], true
	}
	if m := boldHeadingRE.FindStringSubmatch(line); m != nil {
		return 7, m[1], true
	}
	return 0, "", false
}

// Sections are the sections of a description whose headings start with those asked, accents and capitals aside, in
// the order asked; the first of each, and none that says nothing.
func Sections(body string, asked []string) []Section {
	lines := strings.Split(strings.ReplaceAll(commentRE.ReplaceAllString(body, ""), "\r\n", "\n"), "\n")
	var out []Section
	for _, a := range asked {
		want := foldText(a)
		if want == "" {
			continue
		}
		fence := false
		for i := 0; i < len(lines); i++ {
			if strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				fence = !fence
			}
			level, text, ok := heading(lines[i])
			if fence || !ok || !strings.HasPrefix(foldText(text), want) {
				continue
			}
			var body []string
			inner := false
			for _, l := range lines[i+1:] {
				if strings.HasPrefix(strings.TrimSpace(l), "```") {
					inner = !inner
				}
				if lv, _, ok := heading(l); ok && !inner && lv <= level {
					break
				}
				body = append(body, l)
			}
			if t := strings.TrimSpace(strings.Join(body, "\n")); t != "" {
				out = append(out, Section{Asked: a, Heading: strings.TrimSpace(text), Text: t})
			}
			break
		}
	}
	return out
}

// glob turns a pattern of paths into a regular expression: * spans a name, ** folders too, and a pattern that ends
// in / takes all that folder holds.
func glob(pattern string) *regexp.Regexp {
	if strings.HasSuffix(pattern, "/") {
		pattern += "**"
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); {
		switch {
		case strings.HasPrefix(pattern[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 3
		case strings.HasPrefix(pattern[i:], "**"):
			b.WriteString(".*")
			i += 2
		case pattern[i] == '*':
			b.WriteString("[^/]*")
			i++
		case pattern[i] == '?':
			b.WriteString("[^/]")
			i++
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
			i++
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// Matching are the files that match any of the patterns, but those removed.
func Matching(files []github.File, patterns []string) []github.File {
	var res []*regexp.Regexp
	for _, p := range patterns {
		if p = strings.TrimSpace(p); p != "" {
			res = append(res, glob(strings.TrimPrefix(p, "/")))
		}
	}
	var out []github.File
	for _, f := range files {
		if f.Status != "removed" && slices.ContainsFunc(res, func(re *regexp.Regexp) bool { return re.MatchString(f.Path) }) {
			out = append(out, f)
		}
	}
	return out
}

// releaseNotes are the notes of the repository's shelves in the brain that leave work for the next release.
func (s *Server) releaseNotes(r config.Repo, name string) ([]memory.Summary, error) {
	b := memory.Brain{Store: s.Store}
	shelves := b.ShelvesOf([]string{name})
	for _, n := range []string{s.Config.Get().ProjectOf(r.Source), repo.Name(r.Source)} {
		if id, err := memory.Stem(strings.ToLower(n)); err == nil && !slices.Contains(shelves, id) {
			if _, err := wongmemory.Folder(id); err == nil {
				shelves = append(shelves, id)
			}
		}
	}
	var out []memory.Summary
	for _, shelf := range shelves {
		notes, err := b.Notes(shelf, false, "")
		if err != nil {
			return nil, err
		}
		for _, n := range notes {
			if n.Pending == "release" {
				out = append(out, n)
			}
		}
	}
	return out, nil
}

func (s *Server) nextRelease(ctx context.Context, ref string) (nextReleaseView, error) {
	r, name, err := s.releaseRepo(ctx, ref)
	if err != nil {
		return nextReleaseView{}, err
	}
	v := nextReleaseView{Repo: name, Pulls: []nextPull{}, Notes: []noteView{}, Checklist: []checkView{},
		Sections: r.Release.Sections, Files: r.Release.Files, Branch: s.branchOf(ctx, r), Deploys: "tag"}
	if r.Release.Branch != "" {
		v.Deploys = "merge"
	}
	if ci, ok, err := s.Store.BranchCIOf(name); err != nil {
		return v, err
	} else if ok {
		v.CI = &ci
	}
	left, err := s.Store.AfterDeploys(name)
	if err != nil {
		return v, err
	}
	for _, d := range left {
		l := leftOf(d)
		v.AfterDeploy = append(v.AfterDeploy, afterDeployView{Item: l.Item, What: d.What, Why: d.Why, Pull: d.Pull.Number, Title: d.Pull.Title, URL: d.Pull.URL, Task: d.Task, Merged: at(d.Merged)})
		v.Checklist = append(v.Checklist, checkView{Item: l.Item, What: l.What})
		v.Left++
	}
	if s.Config.Get().ShipsOnMerge(r, name) {
		return s.shipsOnMerge(v)
	}
	rels, err := s.Store.Releases(name, 5000)
	if err != nil {
		return v, err
	}
	if len(rels) > 0 {
		v.After, v.AfterAt = rels[0].Name, at(rels[0].At)
	}
	if h, held, err := s.Store.ReleaseHolder(name); err != nil {
		return v, err
	} else if held {
		v.Holder = s.holderView(ctx, h)
	}
	checks, err := s.Store.ReleaseChecks(name)
	if err != nil {
		return v, err
	}
	done := func(item string) *store.ReleaseCheck {
		if c, ok := checks[item]; ok {
			return &c
		}
		return nil
	}
	add := func(item, what string) *store.ReleaseCheck {
		d := done(item)
		v.Checklist = append(v.Checklist, checkView{Item: item, What: what, Done: d})
		if d == nil {
			v.Left++
		}
		return d
	}
	pulls, err := s.sinceRelease(name, v.Branch, rels, true)
	if err != nil {
		return v, err
	}
	var ids []string
	for _, p := range pulls {
		if p.TaskID != "" {
			ids = append(ids, p.TaskID)
		}
	}
	tasks, err := s.Store.TasksNamed(ids)
	if err != nil {
		return v, err
	}
	issues := make(map[string]string, len(tasks))
	for _, t := range tasks {
		issues[t.ID] = t.Issue
	}
	for _, p := range pulls {
		np := nextPull{Number: p.Pull.Number, Title: p.Pull.Title, Author: p.Pull.Author, URL: p.Pull.URL, Task: p.TaskID, Issue: issues[p.TaskID], Merged: at(*p.Pull.Merged)}
		if b, ok := brief(p); ok && b.Error == "" {
			np.Summary, np.Why, np.Risks, np.Check = b.Summary, b.Why, b.Risks, b.Check
			for _, c := range b.Changes {
				if a := strings.TrimSpace(c.Area); a != "" && !slices.Contains(np.Areas, a) {
					np.Areas = append(np.Areas, a)
				}
			}
		}
		for _, sec := range Sections(p.Pull.Body, r.Release.Sections) {
			item := fmt.Sprintf("section:%d:%s", p.Pull.Number, sec.Asked)
			d := add(item, fmt.Sprintf("#%d %s: %s", p.Pull.Number, sec.Heading, clip(firstLine(sec.Text), 120)))
			np.Sections = append(np.Sections, sectionView{Item: item, Heading: sec.Heading, Text: sec.Text, Done: d})
		}
		for _, f := range Matching(p.Files, r.Release.Files) {
			item := fmt.Sprintf("file:%d:%s", p.Pull.Number, f.Path)
			d := add(item, fmt.Sprintf("#%d %s", p.Pull.Number, f.Path))
			np.Files = append(np.Files, fileView{Item: item, Path: f.Path, Status: f.Status, Done: d})
		}
		v.Pulls = append(v.Pulls, np)
	}
	notes, err := s.releaseNotes(r, name)
	if err != nil {
		return v, err
	}
	for _, n := range notes {
		item := "note:" + n.Path
		d := add(item, "note "+n.Name+": "+n.Description)
		v.Notes = append(v.Notes, noteView{Item: item, Path: n.Path, Name: n.Name, Description: n.Description, Done: d})
	}
	return v, nil
}

// shipsOnMerge is what runs of a repository that reaches production with each merge, which has no next release.
func (s *Server) shipsOnMerge(v nextReleaseView) (nextReleaseView, error) {
	v.Deploys, v.OnMerge, v.Sections, v.Files = "merge", true, nil, nil
	branch := v.Branch
	if branch == "" {
		branch = "main"
	}
	from, _ := s.Config.Get().Update.From()
	run := &runningView{From: "ci"}
	if strings.EqualFold(v.Repo, from) {
		var err error
		if run, err = s.kamarRunning(); err != nil {
			return v, err
		}
	} else if v.CI != nil && v.CI.Green != "" {
		run.Commit, run.Since = v.CI.Green, at(v.CI.GreenAt)
	}
	v.Running = run
	says := []string{fmt.Sprintf("%s ships on each merge into %s: it has no next release and no pull request waits for one.", v.Repo, branch)}
	switch {
	case run.Commit == "":
		says = append(says, fmt.Sprintf("kamar has not read yet a commit of %s whose CI passed.", branch))
	case run.From == "update" && run.Installed:
		says = append(says, fmt.Sprintf("kamar %s runs%s, as kamar's update of itself installed it.", run.Commit, sinceText(run.Since)))
	case run.From == "update" && run.Since != nil:
		says = append(says, fmt.Sprintf("kamar %s runs%s, when it started.", run.Commit, sinceText(run.Since)))
	case run.From == "update":
		says = append(says, fmt.Sprintf("kamar %s runs.", run.Commit))
	default:
		says = append(says, fmt.Sprintf("In production runs %s, the newest commit of %s whose CI passed%s, as kamar last read it.", short(run.Commit), branch, sinceText(run.Since)))
	}
	for _, w := range run.Workers {
		says = append(says, fmt.Sprintf("The computer %s runs kamar %s.", w.Machine, w.Version))
	}
	v.Says = strings.Join(says, " ")
	return v, nil
}

func sinceText(t *time.Time) string {
	if t == nil {
		return ""
	}
	return " since " + t.Format(time.RFC3339)
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// kamarRunning is the version of kamar that runs here, since when, and the computers on now that run another.
func (s *Server) kamarRunning() (*runningView, error) {
	run := &runningView{From: "update", Commit: s.Version}
	if !s.Started.IsZero() {
		run.Since = at(s.Started)
	}
	if s.Update != nil {
		if st := s.Update(); st.Installed != "" && st.InstalledAt != nil && sameVersion(st.Installed, s.Version) {
			run.Since, run.Installed = at(*st.InstalledAt), true
		}
	}
	machines, err := s.Store.Machines()
	if err != nil {
		return nil, err
	}
	now := s.clock()
	for _, m := range machines {
		if m.Online(now) && m.Version != "" && !sameVersion(m.Version, s.Version) {
			run.Workers = append(run.Workers, workerVersion{Machine: m.Name, Version: m.Version})
		}
	}
	return run, nil
}

// sameVersion says whether two versions of kamar name the same commit, one perhaps longer than the other.
func sameVersion(a, b string) bool {
	a, b = strings.TrimSuffix(a, "-dirty"), strings.TrimSuffix(b, "-dirty")
	if a == "" || b == "" {
		return a == b
	}
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

type repoArgs struct {
	Repo string `json:"repo"`
}

func getNextRelease(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a repoArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	return s.nextRelease(ctx, a.Repo)
}

func takeRelease(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a repoArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	by, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	r, name, err := s.releaseRepo(ctx, a.Repo)
	if err != nil {
		return nil, err
	}
	if s.Config.Get().ShipsOnMerge(r, name) {
		return nil, fmt.Errorf("%s ships on each merge: there is no release to prepare", name)
	}
	h, err := s.Store.TakeRelease(name, by)
	if err != nil {
		return nil, err
	}
	return map[string]any{"repo": name, "holder": s.holderView(ctx, h)}, nil
}

func dropRelease(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a repoArgs
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	by, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	_, name, err := s.releaseRepo(ctx, a.Repo)
	if err != nil {
		return nil, err
	}
	dropped, err := s.Store.DropRelease(name, by)
	if err != nil {
		return nil, err
	}
	return map[string]any{"repo": name, "let_go": dropped}, nil
}

func checkReleaseItem(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo string `json:"repo"`
		Item string `json:"item"`
		Done *bool  `json:"done"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	by, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	done := a.Done == nil || *a.Done
	if n, ok := strings.CutPrefix(a.Item, afterDeployItem); ok {
		_, name, err := s.releaseRepo(ctx, a.Repo)
		if err != nil {
			return nil, err
		}
		id, _ := strconv.ParseInt(n, 10, 64)
		c, there, err := s.Store.CheckAfterDeploy(name, id, by, done)
		if err != nil {
			return nil, err
		}
		if !there {
			return nil, fmt.Errorf("%s has nothing left to do after deploying with the item %q: get_next_release lists it in after_deploy", name, a.Item)
		}
		return checkedView(name, a.Item, done, c), nil
	}
	v, err := s.nextRelease(ctx, a.Repo)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(v.Checklist, func(c checkView) bool { return c.Item == a.Item }) {
		return nil, fmt.Errorf("the next release of %s has no item %q: get_next_release lists its checklist", v.Repo, a.Item)
	}
	if !by.User {
		h, held, err := s.Store.ReleaseHolder(v.Repo)
		switch {
		case err != nil:
			return nil, err
		case !held:
			return nil, fmt.Errorf("nobody holds the next release of %s: take it with take_release before checking what is done", v.Repo)
		case !h.By.Same(by):
			return nil, store.HeldError{Hold: h}
		}
	}
	c, err := s.Store.CheckRelease(v.Repo, a.Item, by, done)
	if err != nil {
		return nil, err
	}
	return checkedView(v.Repo, a.Item, done, c), nil
}

func checkedView(repo, item string, done bool, c store.ReleaseCheck) map[string]any {
	out := map[string]any{"repo": repo, "item": item, "done": done}
	if done {
		out["by"], out["at"] = c.By, c.At
	}
	return out
}
