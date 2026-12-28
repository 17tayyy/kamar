package strange

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	wongmemory "github.com/17tayyy/wong/memory"
	"github.com/17tayyy/wong/memory/note"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/lead"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// The user's brain around kamar's tasks: what it says for each, which its agents read, and what each learned, which
// kamar keeps on its own once a reviewer approves it, or the user when kamar.yaml leaves it to them.

// shelvesOf are the brain's shelves for the projects of the repositories at these sources, as its remotes.yaml maps
// them by owner/name.
func (s *Strange) shelvesOf(ctx context.Context, sources ...string) []string {
	var repos []string
	for _, src := range sources {
		if gr, ok := upstream(ctx, src); ok {
			repos = append(repos, gr.String())
		}
	}
	return memory.Brain{Store: s.Store}.ShelvesOf(repos)
}

func upstream(ctx context.Context, source string) (github.Repo, bool) {
	if gr, ok := github.ParseRemote(source); ok {
		return gr, true
	}
	gr, err := github.Upstream(ctx, source)
	return gr, err == nil
}

// NotesFor is what the user's brain says for a task: their preferences, and what its project's shelves say, those
// that have to do with its text first, with the paths of the notes it names and the name the notes cite its
// repository's files by. A note one of whose sources changed in kamar's clone since it was last confirmed is marked
// to review.
func (s *Strange) NotesFor(ctx context.Context, t store.Task) memory.Work {
	// Before it reads any note: what the user says of one from here on, the task may not know. An agent that goes on
	// where it was reads no note again: it knows what it was given at first.
	if !factory.GoesOn(t) {
		if err := s.Store.GiveBrain(t.ID); err != nil {
			log.Printf("keeping when task %s was given the brain: %v", t.ID, err)
		}
	}
	b := memory.Brain{Store: s.Store}
	name := s.notesRepo(ctx, t.Source)
	if s.Config != nil {
		use := s.Config.Get().NoteUse
		b.Use = &use
		dirs := map[string]string{}
		for _, ds := range s.brainRepos(ctx) {
			for _, d := range ds {
				dirs[filepath.Base(d)] = d
			}
		}
		mark, done := s.marks.at(ctx, dirs, s.statePath(changedState))
		defer done()
		b.Doubts = mark
	}
	w := b.ForTask(s.shelvesOf(ctx, t.Source), name, t.Text)
	w.Repo = name
	return w
}

// changedState is where kamar keeps when each file its notes cite last changed in its clones.
const changedState = "notes-changed.json"

// statePath is the path of a file of kamar's state in its data folder; empty when it has none.
func (s *Strange) statePath(name string) string {
	if s.Data == "" {
		return ""
	}
	return filepath.Join(s.Data, name)
}

// notesRepo is the name the notes of the brain cite the files of the repository at source by, as kamar check reads
// them: the folder the brain's remotes.yaml says the user keeps it in, or else the name of its clone.
func (s *Strange) notesRepo(ctx context.Context, source string) string {
	if gr := s.remoteName(ctx, source); gr != "" {
		if rm, ok := (memory.Brain{Store: s.Store}).RemoteOf(gr); ok && rm.Dir != "" && filepath.IsLocal(rm.Dir) && !strings.ContainsAny(rm.Dir, `/\`) {
			return rm.Dir
		}
	}
	return repo.Name(source)
}

// ShelfNotesFor are the notes a task's agent reads on its own, by path, whatever kamar.yaml says of learning: those
// of the shelves of its repository, which reach it on each file they cite or apply to, and the user's preferences, the
// only notes of me/ a task gets, each with when it was last written; nil when its repository has no shelf.
func (s *Strange) ShelfNotesFor(ctx context.Context, t store.Task) map[string]memory.NoteCopy {
	shelves := s.ShelvesFor(ctx, t)
	if len(shelves) == 0 {
		return nil
	}
	files, err := s.Store.BrainFiles()
	if err != nil {
		return nil
	}
	out := map[string]memory.NoteCopy{}
	for _, f := range files {
		shelf, archived := memory.ShelfOf(f.Path)
		if !memory.IsNote(f.Path) || archived || shelf != "me" && !slices.Contains(shelves, shelf) {
			continue
		}
		if shelf == "me" {
			if n, err := note.Parse(f.Content); err != nil || n.Kind != note.Preference {
				continue
			}
		}
		out[f.Path] = memory.NoteCopy{Content: string(f.Content), Written: f.Updated}
	}
	return out
}

// shelfFor is the shelf where what a task on a repository learned goes: its project's in the brain, or one named
// after kamar's project of the repository, or after the repository; known says whether remotes.yaml ties the
// repository to it.
func (s *Strange) shelfFor(ctx context.Context, source string) (shelf string, known bool) {
	return s.shelfOf(source, s.shelvesOf(ctx, source))
}

// shelfOf is shelfFor, once the shelves remotes.yaml ties the repository at source to are known.
func (s *Strange) shelfOf(source string, tied []string) (shelf string, known bool) {
	if len(tied) > 0 {
		return tied[0], true
	}
	for _, name := range []string{s.Config.Get().ProjectOf(source), repo.Name(source)} {
		if id, err := memory.Stem(strings.ToLower(name)); err == nil {
			if _, err := wongmemory.Folder(id); err == nil {
				return id, false
			}
		}
	}
	return "me", false
}

// linkShelf adds a repository to remotes.yaml with the shelf where what its tasks learned goes, so that its next
// tasks read it.
func (s *Strange) linkShelf(ctx context.Context, source, shelf string) {
	gr, ok := upstream(ctx, source)
	if !ok || shelf == "me" {
		return
	}
	added, err := memory.Brain{Store: s.Store}.AddRemote(gr.String(), memory.Remote{Project: shelf, Dir: gr.Name}, "Strange")
	if err != nil {
		log.Printf("tying %s to the shelf %s in remotes.yaml: %v", gr, shelf, err)
	} else if added {
		log.Printf("%s had no project in remotes.yaml: tied to the shelf %s, where what its tasks learn goes", gr, shelf)
	}
}

// noIssueAfter are why a note is dropped that leave its defect without an issue: there is none, the user says otherwise, or
// the note the brain has was seen to already.
var noIssueAfter = []string{"falsa", "obsoleta", store.UserCorrected, inBrainAlready}

// Learned settles the notes a task's agent proposed from what it learned, each checked as the brain checks a note an
// agent writes. One the agent weighed against the brain and found the brain has, one that tells how work stands, and
// one that does not pass the checks are not written, nor is one nobody judged that takes the name of a note the brain
// has. One that rewrites a note of the brain, as learning decided or because it is on the subject of one, is a change to
// that note. When kamar.yaml has a reviewer judge them and it
// judged a new note of the project, or a change learning decided or that adds to a note on its subject, worth keeping,
// kamar writes it in the brain on its own; one it dropped is not written. The rest go on a proposal, which the
// reviewer of the notes settles soon after unless kamar.yaml leaves it to the user: the user's preferences, a note
// judged worth keeping that takes the name of one the brain has, and what nobody reviewed.
// A note that works around a defect of the repository's code goes with the issue that fixes it, which waits for the user.
// A task has one proposal waiting at most: a new one takes the place of the one before, with the items of both, the
// newer text of the notes named the same. What came of each note is kept, for the task's page.
// What the user said holds over all of it: a note they corrected is not rewritten by a task given the brain before, nor
// superseded, and what they had forgotten is not kept again.
func (s *Strange) Learned(ctx context.Context, id string) {
	t, err := s.Store.Get(id)
	if err != nil || len(t.Report) == 0 {
		return
	}
	var r struct {
		Learned      []memory.Lesson
		NoteVerdicts []memory.NoteVerdict
	}
	if json.Unmarshal(t.Report, &r) != nil || len(r.Learned) == 0 {
		return
	}
	project, known := s.shelfFor(ctx, t.Source)
	review := s.Config.Get().ReviewsNotes()
	verdicts := map[string]memory.NoteVerdict{}
	for _, v := range r.NoteVerdicts {
		if stem, err := memory.Stem(strings.TrimSpace(v.Name)); err == nil {
			if _, ok := verdicts[stem]; !ok {
				verdicts[stem] = v
			}
		}
	}
	before, _ := s.Store.LearnedOf(t.ID)
	fixes, _ := s.Store.FixesOf(t.ID)
	team := s.teamOf(t.Source)
	settled, came := map[string]bool{}, map[string]store.LearnedNote{}
	for _, n := range before {
		came[n.Shelf+"/"+n.Name] = n
		settled[n.Shelf+"/"+n.Name] = n.Outcome == store.NoteKept || n.Outcome == store.NoteDropped && !n.Unjudged
	}
	now := s.clock().UTC()
	b := memory.Brain{Store: s.Store}
	corrected := s.corrections()
	last := s.givenTo(t)
	waited, err := s.Store.PendingOf(t.ID)
	if err != nil {
		log.Printf("reading what task %s learned that waits: %v", t.ID, err)
	}
	sn, err := b.Snapshot()
	if err != nil {
		log.Printf("reading the brain for what task %s learned: %v", t.ID, err)
		sn = &memory.Snapshot{}
	}
	trail := b.Trail(sn)
	var items, issues, denials []store.Item
	var issueKeys []string
	// alone propose the issues whose note is dropped, once those that go with one are known.
	var alone []func()
	var outcomes []store.LearnedNote
	wrote := false
	for _, l := range r.Learned {
		// Said again as it waited, a lesson is from the brain the task had then, whatever it was given since.
		again, given := saidAgain(l, waited, last)
		knew := s.knownNotes(given, trail)
		isNews := func(w store.Words) bool { return unawareAt(given, t, w) }
		unaware := func(p string) bool { w, ok := corrected[p]; return ok && isNews(w) }
		news := func(shelf string) []store.Words { return newsOn(corrected, trail, shelf, isNews) }
		// gone is the note the user had forgotten that the lesson would bring back, and denied the one they corrected,
		// without the task knowing, that it would write as it was.
		gone, denied := "", ""
		if l.Rewrites() {
			if w := knew(l.Target); w != nil && w.Kind == store.Forgotten {
				gone = w.Path
			} else if w != nil && isNews(*w) {
				denied = w.Path
			}
			on, _ := memory.ShelfOf(l.Target)
			if gone == "" {
				gone = b.TakesIn(on, l.Supersedes)
			}
			for _, w := range news(on) {
				if names := trail.NamesFor(w, on); denied == "" && slices.ContainsFunc(l.Supersedes, func(name string) bool { return slices.Contains(names, name) }) {
					denied = w.Path
				}
			}
			for _, name := range l.Supersedes {
				// Another note may have the name now that this one had when the task was given the brain.
				switch w := knew(path.Join(path.Dir(l.Target), name+".md")); {
				case w == nil:
				case w.Kind == store.Forgotten && gone == "":
					gone = w.Path
				case w.Kind == store.Corrected && isNews(*w) && denied == "":
					denied = w.Path
				}
			}
		}
		// Superseded, a note the user corrected would no longer be given with those of its shelf.
		l.Supersedes = slices.DeleteFunc(slices.Clone(l.Supersedes), func(name string) bool {
			on, _ := memory.ShelfOf(l.Target)
			for _, w := range corrected {
				if slices.Contains(trail.NamesFor(w, on), name) {
					return true
				}
			}
			return false
		})
		if l.Rewrites() && !s.rewritable(l.Target, l.Everywhere) {
			l.Action, l.Target, l.Supersedes = memory.Add, "", nil
		}
		on := project
		if l.Rewrites() {
			on, _ = memory.ShelfOf(l.Target)
		}
		shelf, content, err := l.Note(on)
		if err != nil {
			continue
		}
		stem, _ := memory.Stem(strings.TrimSpace(l.Name))
		if settled[shelf+"/"+stem] {
			continue
		}
		it := store.Item{Kind: store.ItemNote, Shelf: shelf, Note: string(content), Task: stem + ": " + strings.TrimSpace(l.Description), Given: given}
		ln := store.LearnedNote{Name: stem, Description: strings.TrimSpace(l.Description), Shelf: shelf, Outcome: store.NoteWaiting, At: now}
		v, judged := verdicts[stem]
		judged = judged && review && !l.Everywhere
		fix := l.Defect.Clean()
		switch {
		case l.Everywhere, judged && v.Keep:
			fix = nil
		case judged && v.Reason == memory.Defect:
			if fix == nil || v.Issue.Clean() != nil {
				said := defectOf(v.Issue, v.Why, ln.Description)
				fix = &said
			}
			v.Keep, v.Reason = true, ""
		}
		if proposedBefore(fixes, issueKey(shelf, stem), fix) {
			continue
		}
		var found defect
		if fix != nil {
			found = defect{Path: cmp.Or(l.Target, notePath(it)), Files: filesIn(l.Sources), Title: fix.Title, Body: fix.Body}
			if found = s.on(found, found.Path); l.Target != "" {
				found.Files = brought(found.Files, found.Cited)
			}
		}
		// open is the issue the user approved for the defect with no note, which this one is kept until.
		withIssue, open := false, ""
		decide := func() {
			open = s.openWithoutNote(ctx, t.Source, found)
			withIssue = team != "" && open == "" && !s.decided(t.Source, found)
		}
		if fix != nil {
			decide()
		}
		tie := func() {
			if open == "" {
				return
			}
			if content, err := s.linked(it, open); err == nil {
				it.Note, it.Issue = content, open
			}
		}
		if fix != nil && !withIssue {
			it.Task = s.withFix(it.Task, *fix)
		}
		waiting := ""
		propose := func() bool {
			if waiting = s.issueWaiting(t, found, it.Note != ""); waiting != "" {
				return false
			}
			issue := s.issueWith(t, *fix, it)
			issue.Files = found.Files
			issues, issueKeys = append(issues, issue), append(issueKeys, issueKey(shelf, stem)+fix.Title)
			return true
		}
		wait := func() {
			switch {
			case !withIssue:
				tie()
				items = append(items, it)
			case propose():
				ln.Reason = memory.Defect
			default:
				ln.Outcome, ln.Reason, ln.Why = store.NoteDropped, "repetida", "it waits already with the issue of proposal "+waiting
			}
		}
		n, _ := note.Parse(content)
		says := note.State(n)
		change := false
		if (withIssue || open != "") && judged && !v.Keep && v.Reason == inBrainAlready {
			// The brain has the note, as its reviewer says: the defect still needs its issue, or that note the one it has.
			if _, similar, _ := b.Vet(shelf, content); l.Target == "" && len(similar) > 0 {
				l.Target = similar[0]
			}
			l.Action, l.Why = memory.None, v.Why
			found = s.on(found, l.Target)
			decide()
		}
		if gone == "" && l.Action != memory.None {
			folder, _ := wongmemory.Folder(shelf)
			at := folder + "/" + stem + ".md"
			if l.Rewrites() {
				at = l.Target
			}
			if b.MayWrite(at, content) != nil {
				gone = b.Forgotten(at, n)
			}
			if !l.Rewrites() && denied == "" {
				if w := knew(at); w != nil && w.Kind == store.Corrected && isNews(*w) {
					denied = w.Path
				} else if w := b.OnSubject(news(shelf), at, n); w != nil {
					denied = w.Path
				}
			}
		}
		switch {
		case gone != "":
			ln.Outcome, ln.Reason, ln.Why = store.NoteDropped, store.UserForgot, forgotWhy(gone)
		case l.Action == memory.None:
			ln.Outcome, ln.Reason, ln.Why, ln.Path = store.NoteDropped, inBrainAlready, l.Why, l.Target
			f, err := s.Store.BrainFile(l.Target)
			if !withIssue && open == "" || err == nil && len(s.issuesIn(l.Target)) > 0 {
				break
			}
			if open != "" {
				if err == nil {
					s.rewrite(&it, &ln, l.Target, f.Content)
					ln.Outcome, ln.Reason = store.NoteWaiting, store.WaitsChange
					wait()
				}
				break
			}
			it.Note = ""
			if err == nil {
				s.rewrite(&it, &ln, l.Target, f.Content)
			}
			if propose() && it.Note != "" {
				ln.Outcome, ln.Reason = store.NoteWaiting, memory.Defect
			}
		case says != "":
			ln.Outcome, ln.Reason, ln.Why = store.NoteDropped, memory.Stated, "it reads as how work stands: "+says
		case judged && !v.Keep:
			ln.Outcome, ln.Reason, ln.Why = store.NoteDropped, v.Reason, v.Why
		case denied != "":
			ln.Outcome, ln.Reason, ln.Why, ln.Path = store.NoteDropped, store.UserCorrected, correctedWhy, denied
		case l.Rewrites() && unaware(l.Target):
			ln.Outcome, ln.Reason, ln.Why, ln.Path = store.NoteDropped, store.UserCorrected, correctedWhy, l.Target
		case l.Rewrites() && s.tooLong(l.Target):
			ln.Outcome, ln.Reason, ln.Why, ln.Path = store.NoteDropped, store.NoteTooLong, tooLongWhy(l.Target), l.Target
		case l.Rewrites():
			if w, ok := corrected[l.Target]; ok && outran(given, w) {
				if _, still := lead.Without(n, w.Said); still {
					ln.Outcome, ln.Reason, ln.Why, ln.Path = store.NoteDropped, store.UserCorrected, leadWhy, l.Target
					break
				}
				// Its reviewer read the note as the task did: the change waits for one that reads it as it is now.
				judged = false
			}
			ln.Reason, ln.Why = store.WaitsChange, cmp.Or(v.Why, l.Why)
			if l.Action == memory.Merge {
				ln.Reason = store.WaitsMerge
			}
			s.rewrite(&it, &ln, l.Target, content)
			change = true
		default:
			_, similar, err := b.Vet(shelf, content)
			switch {
			case errors.Is(err, memory.ErrTaken):
				taken := pathNamed(shelf, stem)
				if s.tooLong(taken) {
					ln.Outcome, ln.Reason, ln.Why, ln.Path = store.NoteDropped, store.NoteTooLong, tooLongWhy(taken), taken
					break
				}
				if !judged && !withIssue && open == "" {
					if was, ok := came[shelf+"/"+stem]; ok && (was.Outcome != store.NoteWaiting || was.Path != "") {
						continue
					}
					ln.Outcome, ln.Reason, ln.Why, ln.Path, ln.Unjudged = store.NoteDropped, inBrainAlready, "the brain has a note of that name, "+taken, taken, true
					break
				}
				if unaware(taken) {
					ln.Outcome, ln.Reason, ln.Why, ln.Path = store.NoteDropped, store.UserCorrected, correctedWhy, taken
					break
				}
				ln.Reason, ln.Why = store.WaitsChange, v.Why
				if s.rewrite(&it, &ln, taken, content); withIssue || open != "" {
					if it, err = s.once(it, content); err != nil {
						// It waits as the new note it is, which is not written while the one of its name cannot be read.
						it.Path, it.Sha, ln.Path = "", "", ""
					}
				} else if len(s.issuesIn(taken)) > 0 && !s.changes(it) {
					ln.Outcome, ln.Reason = store.NoteDropped, inBrainAlready
					break
				}
				wait()
			case errors.Is(err, memory.ErrSimilar) && len(similar) > 0 && unaware(similar[0]):
				ln.Outcome, ln.Reason, ln.Why, ln.Path = store.NoteDropped, store.UserCorrected, correctedWhy, similar[0]
			case errors.Is(err, memory.ErrSimilar) && len(similar) > 0:
				f, ferr := s.Store.BrainFile(similar[0])
				folded, merr := memory.Fold(f.Content, content)
				if ferr != nil || merr != nil {
					ln.Outcome, ln.Reason, ln.Why = store.NoteDropped, store.FailsChecks, err.Error()
					break
				}
				ln.Reason, ln.Why = store.WaitsChange, "on the subject of "+similar[0]+", so it is proposed as what it adds to that note"
				if withIssue {
					found = s.on(found, similar[0])
					if decide(); !withIssue {
						it.Task = s.withFix(it.Task, *fix)
					}
				}
				if s.rewrite(&it, &ln, similar[0], folded); withIssue {
					if both, err := s.once(it, content); err == nil {
						it = both
					}
				}
				change = true
			case errors.Is(err, memory.ErrState):
				ln.Outcome, ln.Reason, ln.Why = store.NoteDropped, memory.Stated, err.Error()
			case err != nil:
				ln.Outcome, ln.Reason, ln.Why = store.NoteDropped, store.FailsChecks, err.Error()
			case !judged || withIssue:
				if ln.Reason = store.WaitsUnreviewed; judged {
					ln.Why = v.Why
				}
				if l.Everywhere {
					ln.Reason = store.WaitsPreference
				}
				wait()
			default:
				tie()
				p, err := b.Create(shelf, []byte(it.Note), "kamar")
				if err != nil {
					log.Printf("writing the note %s that task %s learned: %v", stem, t.ID, err)
					ln.Outcome, ln.Reason, ln.Why = store.NoteDropped, store.FailsChecks, err.Error()
					break
				}
				s.tied(p, it.Note)
				ln.Outcome, ln.Why, ln.Path, wrote = store.NoteKept, v.Why, p, true
			}
		}
		if change {
			if judged && !withIssue {
				tie()
				s.keepLearned(it, &ln, v.Why)
			} else {
				wait()
			}
		}
		if withIssue && ln.Outcome == store.NoteDropped && waiting == "" && !slices.Contains(noIssueAfter, ln.Reason) {
			it.Note, it.Path, it.Sha = "", "", ""
			alone = append(alone, func() {
				if !slices.ContainsFunc(issues, func(o store.Item) bool { return s.defectIn(o).same(found) }) {
					propose()
				}
			})
		}
		if fix != nil && !withIssue && ln.Outcome != store.NoteDropped {
			ln.Why = s.withFix(ln.Why, *fix)
		}
		if ln.Outcome == store.NoteDropped && (ln.Reason == store.UserCorrected || ln.Reason == store.UserForgot) {
			denials = append(denials, again...)
		}
		outcomes = append(outcomes, ln)
	}
	if wrote && !known {
		s.linkShelf(ctx, t.Source, project)
	}
	for _, propose := range alone {
		propose()
	}
	proposal := s.proposeLearned(ctx, t, items, issues, denials, project, known || wrote)
	if proposal != "" {
		if err := s.Store.AddFixes(t.ID, issueKeys...); err != nil {
			log.Printf("keeping what task %s proposed: %v", t.ID, err)
		}
	}
	for i := range outcomes {
		if outcomes[i].Outcome == store.NoteWaiting {
			outcomes[i].Proposal = proposal
		}
	}
	if len(outcomes) > 0 {
		before, _ = s.Store.LearnedOf(t.ID)
		if err := s.Store.SetLearned(t.ID, mergeLearned(before, outcomes)); err != nil {
			log.Printf("keeping what came of the notes task %s learned: %v", t.ID, err)
		}
	}
}

// saidAgain are the notes of a task's proposals that wait which say what a lesson does, as when the task goes on with
// another agent that reads them, and the version of the brain the lesson comes from: the oldest of theirs, or else last,
// the one the task was given last. One it says otherwise is of an agent that read what the user said since.
func saidAgain(l memory.Lesson, waited []store.Proposal, last int64) (again []store.Item, given int64) {
	words := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	given = last
	says := words(l.Body)
	if says == "" {
		return nil, given
	}
	for _, p := range waited {
		for _, it := range p.Items {
			if it.Kind != store.ItemNote || !strings.Contains(words(it.Note), says) {
				continue
			}
			again = append(again, it)
			if it.Given != 0 && (given == 0 || it.Given < given) {
				given = it.Given
			}
		}
	}
	return again, given
}

// pathNamed is where a shelf of the brain has the note of a name.
func pathNamed(shelf, stem string) string {
	folder, _ := wongmemory.Folder(shelf)
	return folder + "/" + stem + ".md"
}

// keepLearned writes a change to a note of the brain that the reviewer of a task's notes approved, and keeps what came
// of it.
func (s *Strange) keepLearned(it store.Item, ln *store.LearnedNote, why string) {
	if _, _, err := s.keepChange([]store.Item{it}); err != nil {
		ln.Outcome, ln.Reason, ln.Why = store.NoteDropped, refusal(err), err.Error()
		return
	}
	ln.Outcome, ln.Reason, ln.Why = store.NoteKept, "", cmp.Or(why, ln.Why)
}

// rewritable says whether a note a lesson rewrites is in the brain, on me/ for a preference of the user's and on a
// project's shelf for the rest, as the notes a task weighs what it learned against are.
func (s *Strange) rewritable(p string, everywhere bool) bool {
	shelf, archived := memory.ShelfOf(p)
	if !memory.IsNote(p) || archived || (shelf == "me") != everywhere {
		return false
	}
	_, err := s.Store.BrainFile(p)
	return err == nil
}

// tooLong says whether the note at p is one the agents that learn are not shown whole, so that none writes it again.
func (s *Strange) tooLong(p string) bool {
	f, err := s.Store.BrainFile(p)
	return err == nil && len(f.Content) > memory.WholeNote
}

func tooLongWhy(p string) string {
	return fmt.Sprintf("%s has over %d bytes, more than an agent is shown of a note, so none writes it again", p, memory.WholeNote)
}

// rewrite makes an item, and what came of its lesson, a change to the note of the brain at p, to read as content,
// over the version it has now, still kept until the issues that one is kept until close.
func (s *Strange) rewrite(it *store.Item, ln *store.LearnedNote, p string, content []byte) {
	it.Path, it.Note, ln.Path = p, string(content), p
	it.Shelf, _ = memory.ShelfOf(p)
	if f, err := s.Store.BrainFile(p); err == nil {
		it.Sha, it.Note = f.Sha, stillUntil(f.Content, content)
	}
}

// proposeLearned proposes the notes a task learned that wait and the issues of the defects it ran into, on the task's
// one proposal, and returns its id, empty when it proposed none. Those that waited and are denied now wait no more. Unless
// linked, the notes tie the task's repository to project in remotes.yaml.
func (s *Strange) proposeLearned(ctx context.Context, t store.Task, notes, issues, denied []store.Item, project string, linked bool) string {
	isDenied := func(it store.Item) bool {
		return slices.ContainsFunc(denied, func(d store.Item) bool { return reflect.DeepEqual(d, it) })
	}
	if len(notes)+len(issues) == 0 {
		s.dropWaiting(t.ID, func(it store.Item) bool { return s.inBrain(it) || isDenied(it) })
		return ""
	}
	made := s.proposeFor(ctx, t, slices.Concat(issues, notes), isDenied)
	if made != "" && len(notes) > 0 && !linked {
		s.linkShelf(ctx, t.Source, project)
	}
	return made
}

// proposeFor puts items on the one proposal of a task that waits, with what waits on it already, and returns its id, ""
// when it could not. It is a new proposal, which supersedes the one before: nobody approves by its number an item they
// did not see. The notes go last, so that no other item changes its number when the reviewer of the notes settles them.
// An issue of what the task learned takes the place, and the words, of the one that waits for the same defect with no note,
// on the task's proposal or on that of another task.
func (s *Strange) proposeFor(ctx context.Context, t store.Task, items []store.Item, over func(store.Item) bool) string {
	ps, err := s.Store.Proposals("", true, 1000)
	if err != nil {
		log.Printf("proposing what task %s leaves: %v", t.ID, err)
		return ""
	}
	leaves := func(it store.Item) bool {
		return slices.ContainsFunc(items, func(n store.Item) bool { return s.leavesFor(n, t, it) })
	}
	all := slices.Clone(items)
	said := map[int]bool{}
	var others []store.Proposal
	for _, p := range ps {
		if p.Task != t.ID && slices.ContainsFunc(p.Items, leaves) {
			others = append(others, p)
		}
		for _, it := range p.Items {
			i := slices.IndexFunc(items, func(n store.Item) bool { return s.leavesFor(n, t, it) })
			if i >= 0 && !said[i] {
				all[i], said[i] = inWordsOf(items[i], it), true
			}
		}
	}
	made := s.replaceOn(ctx, t, all, func(it store.Item) bool { return leaves(it) || over(it) })
	for _, p := range others {
		if made != "" {
			s.leaveFor(ctx, p, leaves, made)
		}
	}
	return made
}

// leaveFor takes the issues that leaves says out of a proposal that waits, as another, made, has them now: what is left
// goes on a new one, for the user to approve nothing by the number of another item.
func (s *Strange) leaveFor(ctx context.Context, p store.Proposal, leaves func(store.Item) bool, made string) {
	t, err := s.Store.Get(p.Task)
	if err == nil && slices.ContainsFunc(p.Items, func(it store.Item) bool { return !leaves(it) }) {
		s.replaceOn(ctx, t, nil, leaves)
		return
	}
	if _, err := s.Store.Prune(func(o store.Proposal, i int) (string, bool) { return made, o.ID == p.ID && leaves(o.Items[i]) }); err != nil {
		log.Printf("taking out of proposal %s the issues that wait on %s: %v", p.ID, made, err)
	}
}

// replaceOn is proposeFor, with items in the place of those that wait and gone says leave.
func (s *Strange) replaceOn(ctx context.Context, t store.Task, items []store.Item, gone func(store.Item) bool) string {
	var err error
	for range 3 {
		var pending []store.Proposal
		if pending, err = s.Store.PendingOf(t.ID); err != nil {
			break
		}
		leave := false
		for i, p := range pending {
			pending[i].Items = slices.DeleteFunc(slices.Clone(p.Items), gone)
			leave = leave || len(pending[i].Items) < len(p.Items)
		}
		if len(items) == 0 && !leave {
			return ""
		}
		all := onePerNote(carry(items, pending, s.inBrain))
		if len(all) == 0 {
			for _, p := range pending {
				if err = s.Store.Decide(p.ID, store.Superseded); err != nil && !errors.Is(err, store.ErrDecided) {
					log.Printf("superseding proposal %s, with nothing left: %v", p.ID, err)
				}
			}
			return ""
		}
		slices.SortStableFunc(all, func(a, b store.Item) int { return notesLast(a) - notesLast(b) })
		var made store.Proposal
		if made, err = s.Store.ReplacePending(store.Proposal{Task: t.ID, Why: s.whyOf(ctx, t, all), Items: all}, ids(pending)); err == nil {
			s.waitOn(t.ID, ids(pending), made.ID)
			s.supersede(made)
			s.reviewSoon()
			return made.ID
		}
		if !errors.Is(err, store.ErrStale) {
			break
		}
	}
	log.Printf("proposing what task %s leaves: %v", t.ID, err)
	return ""
}

func notesLast(it store.Item) int {
	if it.Kind == store.ItemNote {
		return 1
	}
	return 0
}

// whyOf is the reason of a task's one proposal: what the items on it are, but the notes that wait with others for the
// reviewer of the notes, which are not the user's to decide.
func (s *Strange) whyOf(ctx context.Context, t store.Task, items []store.Item) string {
	var issues, with, reported, checks, notes bool
	var places []string
	onGitHub := ""
	for _, it := range items {
		switch {
		case it.Reported:
			reported = true
			place := "Linear"
			if it.Repo != "" {
				onGitHub, place = it.Repo, "GitHub ("+it.Repo+")"
			}
			if !slices.Contains(places, place) {
				places = append(places, place)
			}
		case it.Kind == store.ItemIssue:
			issues, with = true, with || it.Note != ""
		case it.Kind == store.ItemTask:
			checks = true
		case it.Kind == store.ItemNote:
			notes = !s.Config.Get().ReviewsNotes()
		}
	}
	learned, brain := "What task %s (%s) learned", ", to keep in your brain."
	issue, closes := "an issue for each defect of the code it ran into", ", with the note that works around it until it is closed"
	check, note := "checks so that what happened to it does not happen again", "notes to keep in your brain"
	from, open := strings.Join(places, " and "), ""
	report, only := "the issues of "+from+" its report proposes", "Issues of "+from+" the report of task %s (%s) proposes."
	public := onGitHub != "" && s.readByAnyone(ctx, s.repoAt(t.Source), t.Source)
	if public {
		open = " " + onGitHub + " is public: anyone will be able to read those created there."
	}
	if s.speaksSpanish() {
		learned, brain = "Lo que aprendió el trabajo %s (%s)", ", para guardarlo en tu cerebro."
		issue, closes = "una issue para cada defecto del código con el que se topó", ", con la nota que lo esquiva hasta que se cierre"
		check, note = "checks para que no se repita lo que le pasó", "notas para guardar en tu cerebro"
		from = strings.Join(places, " y ")
		report, only = "las issues de "+from+" que propone su informe", "Issues de "+from+" que propone el informe del trabajo %s (%s)."
		if public {
			open = " " + onGitHub + " es público: cualquiera podrá leer las que se creen ahí."
		}
	}
	text := clip(firstLine(t.Text), 80)
	learned = fmt.Sprintf(learned, t.ID, text)
	switch {
	case reported && !issues && !checks && !notes:
		return fmt.Sprintf(only, t.ID, text) + open
	case !reported && !issues && !checks:
		return learned + brain
	}
	var says []string
	if reported {
		says = append(says, report)
	}
	if issues {
		if with {
			issue += closes
		}
		says = append(says, issue)
	}
	if checks {
		says = append(says, check)
	}
	if notes {
		says = append(says, note)
	}
	return learned + ": " + strings.Join(says, "; ") + "." + open
}

// waitOn has the notes a task learned that wait on one of the proposals before wait on now, which took their place.
func (s *Strange) waitOn(task string, before []string, now string, but ...string) {
	notes, err := s.Store.LearnedOf(task)
	if err != nil {
		return
	}
	changed := false
	for i, n := range notes {
		if n.Outcome == store.NoteWaiting && slices.Contains(before, n.Proposal) && !slices.Contains(but, n.Reason) {
			notes[i].Proposal, changed = now, true
		}
	}
	if !changed {
		return
	}
	if err := s.Store.SetLearned(task, notes); err != nil {
		log.Printf("keeping where the notes task %s learned wait: %v", task, err)
	}
}

// dropWaiting takes out of a task's proposals that wait the items that are over, as a new note kamar kept on its own
// after it waited; a proposal left without items is superseded.
func (s *Strange) dropWaiting(task string, over func(store.Item) bool) {
	pending, err := s.Store.PendingOf(task)
	if err != nil {
		return
	}
	for _, p := range pending {
		left := slices.DeleteFunc(slices.Clone(p.Items), over)
		switch {
		case len(left) == len(p.Items):
		case len(left) == 0:
			err = s.Store.Decide(p.ID, store.Superseded)
		default:
			err = s.Store.SetItems(p.ID, left)
		}
		if err != nil {
			log.Printf("taking what waits no more out of proposal %s: %v", p.ID, err)
		}
	}
}

// decidedLearned keeps what the user decided of the notes a task learned that waited for them on p.
func (s *Strange) decidedLearned(p store.Proposal) {
	if p.Task == "" {
		return
	}
	notes, err := s.Store.LearnedOf(p.Task)
	if err != nil || len(notes) == 0 {
		return
	}
	changed := false
	for _, it := range p.Items {
		if it.Kind != store.ItemNote {
			continue
		}
		name, _ := NoteHead(it)
		stem, err := memory.Stem(name)
		if err != nil {
			continue
		}
		shelf := it.Shelf
		if it.Path != "" {
			shelf, _ = memory.ShelfOf(it.Path)
		}
		for i, n := range notes {
			if n.Outcome != store.NoteWaiting || n.Reason == memory.Defect ||
				!(n.Path != "" && n.Path == it.Path || n.Name == stem && n.Shelf == shelf) {
				continue
			}
			notes[i].Outcome, notes[i].Proposal, changed = store.NoteRejected, p.ID, true
			if leftNote(it) {
				notes[i].Outcome = store.NoteAccepted
				if notes[i].Path == "" {
					notes[i].Path = pathNamed(shelf, stem)
				}
			} else if why := notWritten(it); why != "" {
				notes[i].Outcome, notes[i].Reason, notes[i].Why, notes[i].Unjudged = store.NoteDropped, store.FailsChecks, why, true
			}
		}
	}
	if changed {
		if err := s.Store.SetLearned(p.Task, notes); err != nil {
			log.Printf("keeping what the user decided of the notes task %s learned: %v", p.Task, err)
		}
	}
}

// leftNote says whether a decided item left its note in the brain.
func leftNote(it store.Item) bool {
	return it.Kept && (strings.HasPrefix(it.Outcome, "wrote") || strings.HasPrefix(it.Outcome, "rewrote"))
}

// notWritten is why the brain did not take a note the user kept; "" when it did, or they did not keep it.
func notWritten(it store.Item) string {
	if !it.Kept || leftNote(it) {
		return ""
	}
	return strings.TrimPrefix(it.Outcome, "not written: ")
}

// ProposedNote is what came of a note a task learned as the proposals say it: all there is of one from before kamar wrote
// that down, when each waited for the user, and what was decided of one that a later proposal, often of another task that
// learned the same, took from the one it waited on. n says what is known of it, its name at least, and shelves are those it
// may be of when n does not say, none to look only at what the task proposed. A proposal on the same note that no task
// learned, or that archives it, took its place instead. It is nil when no proposal says it.
func ProposedNote(st *store.Store, task string, n store.LearnedNote, shelves []string) (*store.LearnedNote, error) {
	own, err := st.ProposalsOf(task)
	if err != nil || len(own) == 0 {
		return nil, err
	}
	var paths []string
	if n.Path != "" {
		paths = []string{n.Path}
	} else {
		for _, shelf := range shelves {
			paths = append(paths, pathNamed(shelf, n.Name))
		}
	}
	from := own[0].ID
	if i := slices.IndexFunc(own, func(p store.Proposal) bool { return p.ID == n.Proposal }); i >= 0 {
		// One proposed again waits on a newer proposal than those that say what came of it before.
		own, from = own[:i+1], n.Proposal
	}
	for _, p := range own {
		i := slices.IndexFunc(p.Items, func(it store.Item) bool { return learnedAs(it, n) })
		if i < 0 {
			continue
		}
		if was := cameOf(p, p.Items[i], n); was != nil {
			return was, nil
		}
		from, paths = p.ID, []string{notePath(p.Items[i])}
		break
	}
	// One proposal alone has a note that waits, the last that proposed it: the first of those after that settles it, or has
	// it still, is where it went.
	later, err := st.ProposalsAfter(from)
	if err != nil {
		return nil, err
	}
	for _, p := range later {
		for _, it := range p.Items {
			if !slices.Contains(paths, notePath(it)) {
				continue
			}
			if p.Task == "" || it.Archive {
				n.Outcome, n.Reason, n.Why = store.NoteDropped, store.Replaced, "another proposal on that note took its place"
				n.Path, n.Proposal, n.At = "", "", p.Created
				return &n, nil
			}
			if was := cameOf(p, it, n); was != nil {
				return was, nil
			}
		}
	}
	return nil, nil
}

// learnedAs says whether an item is the note n a task learned: a change to the same note, or its name on its shelf, when it
// is known. The item keeps the name the task gave it, which a note of the brain it goes into does not have.
func learnedAs(it store.Item, n store.LearnedNote) bool {
	if it.Kind != store.ItemNote || it.Archive {
		return false
	}
	if n.Path != "" && n.Path == it.Path {
		return true
	}
	name, _, named := strings.Cut(it.Task, ": ")
	if !named {
		name, _ = NoteHead(it)
	}
	on := it.Shelf
	if it.Path != "" {
		on, _ = memory.ShelfOf(it.Path)
	}
	got, err := memory.Stem(strings.TrimSpace(name))
	return err == nil && got == n.Name && (n.Shelf == "" || on == n.Shelf)
}

// cameOf is what came of the note n by an item of a proposal about it; nil when that says nothing, as one another took the
// place of.
func cameOf(p store.Proposal, it store.Item, n store.LearnedNote) *store.LearnedNote {
	n.Reason, n.Why, n.Path, n.Proposal, n.At = "", "", "", "", p.Decided
	switch {
	case p.State == store.Pending:
		n.Outcome, n.Proposal, n.At = store.NoteWaiting, p.ID, p.Created
	case leftNote(it):
		// The reviewer of the notes writes one some time before it settles its proposal.
		n.At = p.Created
		n.Outcome, n.Path = store.NoteKept, cmp.Or(it.Path, strings.TrimPrefix(it.Outcome, "wrote the note "))
		if p.State == store.Approved {
			n.Outcome = store.NoteAccepted
		}
	case strings.HasPrefix(it.Outcome, droppedBy):
		n.Outcome = store.NoteDropped
		n.Reason, n.Why, _ = strings.Cut(strings.TrimPrefix(it.Outcome, droppedBy), ": ")
	case notWritten(it) != "":
		n.Outcome, n.Reason, n.Why = store.NoteDropped, store.FailsChecks, notWritten(it)
	case !it.Kept && (p.State == store.Approved || p.State == store.Rejected):
		n.Outcome = store.NoteRejected
	default:
		return nil
	}
	return &n
}

// mergeLearned is what came of a task's notes before, with what came of them now in the place of those of the same
// shelf and name.
func mergeLearned(before, now []store.LearnedNote) []store.LearnedNote {
	out := slices.Clone(now)
	for _, n := range before {
		if !slices.ContainsFunc(now, func(o store.LearnedNote) bool { return o.Shelf == n.Shelf && o.Name == n.Name }) {
			out = append(out, n)
		}
	}
	return out
}

// ShelvesFor are the shelves of the brain of a task's repository: those remotes.yaml ties it to, and the one where what
// its tasks learn goes, but me, the user's own.
func (s *Strange) ShelvesFor(ctx context.Context, t store.Task) []string {
	_, files := s.ReachOf(t.Source, s.remoteName(ctx, t.Source))
	return files
}

// ReachOf are the shelves whose notes a task gets on the repository at source, called name, owner/name, on GitHub: start
// are those it may start with the notes of, as NotesFor does, and files those whose notes reach its agent on each file
// they cite or apply to, as ShelvesFor says.
func (s *Strange) ReachOf(source, name string) (start, files []string) {
	start = memory.Brain{Store: s.Store}.ShelvesOf([]string{name})
	return start, slices.DeleteFunc(s.withHome(source, start), func(shelf string) bool { return shelf == "me" })
}

// learnShelves are the shelves what a task learns is judged against: its repository's, and the one where what it learns
// goes, which is me when the repository has no project.
func (s *Strange) learnShelves(ctx context.Context, t store.Task) []string {
	return s.withHome(t.Source, s.shelvesOf(ctx, t.Source))
}

// withHome are the shelves remotes.yaml ties the repository at source to, with the one where what is learned on it goes.
func (s *Strange) withHome(source string, tied []string) []string {
	shelves := slices.Clone(tied)
	if home, _ := s.shelfOf(source, tied); !slices.Contains(shelves, home) {
		shelves = append(shelves, home)
	}
	return shelves
}

// BrainFor is the brain the notes a task learns are weighed and judged against, when kamar.yaml has tasks learn, and
// the one the planner of a task from an issue reads, whatever kamar.yaml says: the notes of the shelves of its project,
// by path, and under waiting/ the new notes for them that wait, those that go with an issue too. The user's own notes, in me/, are never
// in it: the planner and the reviewer of the notes read what an issue or a repository says.
func (s *Strange) BrainFor(ctx context.Context, t store.Task) map[string]string {
	if c := s.Config.Get(); !c.Learns() && !t.Plan {
		return nil
	}
	shelves := s.learnShelves(ctx, t)
	out := map[string]string{}
	if files, err := s.Store.BrainFiles(); err == nil {
		for _, f := range files {
			if shelf, archived := memory.ShelfOf(f.Path); memory.IsNote(f.Path) && !archived && shelf != "me" && slices.Contains(shelves, shelf) {
				out[f.Path] = string(f.Content)
			}
		}
	}
	if ps, err := s.Store.Proposals("", true, 1000); err == nil {
		for _, p := range ps {
			for _, it := range p.Items {
				name, _ := NoteHead(it)
				stem, err := memory.Stem(name)
				if (it.Kind == store.ItemNote || it.Kind == store.ItemIssue && it.Note != "") && it.Path == "" && slices.Contains(shelves, it.Shelf) && err == nil {
					out["waiting/"+stem+".md"] = it.Note
				}
			}
		}
	}
	return out
}

// PreferencesFor are the user's own notes, those of me/ by path, which only the learning of a task weighs a
// preference it learned against, when kamar.yaml has tasks learn; none otherwise.
func (s *Strange) PreferencesFor(ctx context.Context, t store.Task) map[string]string {
	if !s.Config.Get().Learns() {
		return nil
	}
	files, err := s.Store.BrainFiles()
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, f := range files {
		if shelf, archived := memory.ShelfOf(f.Path); memory.IsNote(f.Path) && !archived && shelf == "me" {
			out[f.Path] = string(f.Content)
		}
	}
	return out
}

func ids(ps []store.Proposal) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.ID)
	}
	return out
}

// carry is items with those of the older proposals, the newest first, that none of items or of a newer one names,
// and that are not over.
func carry(items []store.Item, older []store.Proposal, over func(store.Item) bool) []store.Item {
	out := slices.Clone(items)
	seen := map[string]bool{}
	for _, it := range out {
		seen[itemKey(it)] = true
	}
	for i := len(older) - 1; i >= 0; i-- {
		for _, it := range older[i].Items {
			if k := itemKey(it); !seen[k] && !over(it) {
				seen[k] = true
				out = append(out, it)
			}
		}
	}
	return out
}

// itemKey is what makes two items the same: a note's path, or its shelf and name, and an issue's title with its note's.
func itemKey(it store.Item) string {
	if it.Kind == store.ItemIssue {
		return strings.Join([]string{it.Kind, it.Target, it.Repo, it.Title, notePath(noteOf(it))}, "\x00")
	}
	if it.Kind != store.ItemNote {
		return strings.Join([]string{it.Kind, it.Target, it.Repo, it.Task}, "\x00")
	}
	if it.Path != "" {
		return "path\x00" + it.Path
	}
	name, _ := NoteHead(it)
	return "note\x00" + it.Shelf + "\x00" + name
}

// inBrain says whether the new note an item proposes is in the brain already.
func (s *Strange) inBrain(it store.Item) bool {
	p := notePath(it)
	if it.Path != "" || p == "" {
		return false
	}
	_, err := s.Store.BrainFile(p)
	return err == nil
}

// NoteHead is the name and the description of the note an item proposes, from its frontmatter, or from the line the
// item shows when that does not parse.
func NoteHead(it store.Item) (name, description string) {
	if n, err := note.Parse([]byte(it.Note)); err == nil && n.Name != "" {
		return n.Name, n.Description
	}
	name, description, _ = strings.Cut(it.Task, ": ")
	return strings.TrimSpace(name), strings.TrimSpace(description)
}

// learnedWhy finds the task in the reason of a proposal Learned made before proposals named their task.
var learnedWhy = regexp.MustCompile(`^(?:What task|Lo que aprendió el trabajo) ([0-9a-f]+) \(`)

// JoinPending leaves one proposal waiting for each task, as Learned does, for those proposed before it did: each
// proposal of a task's names it, and the newest of each task carries the notes of the others, which it supersedes.
// It returns how many it superseded; a second time, none.
func (s *Strange) JoinPending() (int, error) {
	ps, err := s.Store.Proposals("", true, 100000)
	if err != nil {
		return 0, err
	}
	for _, p := range ps {
		if p.Task != "" || p.Conversation != "" {
			continue
		}
		m := learnedWhy.FindStringSubmatch(p.Why)
		if m == nil {
			continue
		}
		if t, err := s.Store.Glance(m[1]); err == nil && t.ID == m[1] {
			if err := s.Store.SetProposalTask(p.ID, t.ID); err != nil {
				return 0, err
			}
		}
	}
	if ps, err = s.Store.Proposals("", true, 100000); err != nil {
		return 0, err
	}
	n := 0
	seen := map[string]bool{}
	for _, p := range ps {
		if p.Task == "" || seen[p.Task] {
			continue
		}
		seen[p.Task] = true
		pending, err := s.Store.PendingOf(p.Task)
		if err != nil {
			return n, err
		}
		if len(pending) < 2 {
			continue
		}
		newest, older := pending[len(pending)-1], pending[:len(pending)-1]
		newest.Items = carry(newest.Items, older, s.inBrain)
		if _, err := s.Store.ReplacePending(newest, ids(older)); err != nil {
			return n, err
		}
		n += len(older)
	}
	return n, nil
}

// SpeaksSpanish says whether kamar writes in Spanish for the user.
func (s *Strange) SpeaksSpanish() bool { return s.speaksSpanish() }

// speaksSpanish says whether kamar writes in Spanish for the user.
func (s *Strange) speaksSpanish() bool {
	l := strings.ToLower(strings.TrimSpace(s.Config.Get().Strange.Language))
	return strings.HasPrefix(l, "es") || strings.HasPrefix(l, "spanish") || strings.HasPrefix(l, "castellano")
}
