// Package strange is kamar's orchestrator: conversations in which Strange reads everything kamar knows and proposes
// work, which runs only once the user approves it, and the digests it writes of what happened.
package strange

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// Strange settles what kamar proposes to the user, the notes each task learned and the fixes to the brain among them,
// and keeps the brain true with agents of its own, in Data/strange. Publish, when set, opens a done task's pull
// request once the user approves it.
type Strange struct {
	Store   *store.Store
	Config  *config.Live
	Data    string
	Runner  agent.Runner
	Publish func(ctx context.Context, t store.Task) (github.Opened, error)
	// LinearKey, when set, is the key to read Linear with, for checking the notes that cite its issues.
	LinearKey func() (string, error)
	// GitHub, when set, reaches the repository a source stands for on GitHub, for creating issues in it.
	GitHub func(ctx context.Context, source string) (github.Repo, github.Client, error)
	// Held, when set, says why the plan keeps agents from starting now, or "".
	Held func() string

	now         func() time.Time
	brainMu     sync.Mutex
	librarianMu sync.Mutex
	reviewMu    sync.Mutex
	// failed are the failures of the reviewer with each change that waits.
	failed   map[string]failures
	rest     rest
	soonOnce sync.Once
	soonC    chan struct{}
	marks    noteMarks
}

// settings are Claude Code's for Strange's agents: no memory of the user's own.
const settings = `{"autoMemoryEnabled":false}`

// release, by its kind and reference, with its title and what kamar knows of it for Strange to read.
type Attached struct {
	Kind  string `json:"kind"`
	Ref   string `json:"ref"`
	Title string `json:"title"`
	Text  string `json:"-"`
}

func (s *Strange) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// local is the time now where the user is: in the time zone kamar.yaml names, or the server's.
func (s *Strange) local() time.Time {
	now := s.clock()
	if s.Config != nil {
		if z := s.Config.Get().Strange.Zone; z != "" {
			if loc, err := time.LoadLocation(z); err == nil {
				return now.In(loc)
			}
		}
	}
	return now.Local()
}

// Decide settles a proposal as the user decided it: the items numbered in keep, counting from 1, run, and the rest
// do not; with none kept, it is rejected.
func (s *Strange) Decide(ctx context.Context, id string, keep []int, start bool) (store.Proposal, error) {
	p, err := s.Store.GetProposal(id)
	if err != nil {
		return p, err
	}
	if p.State == store.Superseded && p.ReplacedBy == "" {
		return p, fmt.Errorf("proposal %s was settled without you, by the reviewer of the notes or by newer work: %w", p.ID, store.ErrDecided)
	}
	if p.State == store.Superseded {
		return p, fmt.Errorf("proposal %s was replaced by %s, which carries its items: %w", p.ID, p.ReplacedBy, store.ErrDecided)
	}
	for _, n := range keep {
		if n < 1 || n > len(p.Items) {
			return p, fmt.Errorf("proposal %s has items 1 to %d, not %d", p.ID, len(p.Items), n)
		}
	}
	left := map[int]bool{}
	for i, it := range p.Items {
		left[i] = ForReviewer(s.Config.Get(), p, it)
	}
	if len(keep) > 0 && !slices.ContainsFunc(keep, func(n int) bool { return !left[n-1] }) {
		return p, fmt.Errorf("item %d of proposal %s is a note its reviewer settles, not the user: approve others, or reject the proposal, which leaves the note to that reviewer", keep[0], p.ID)
	}
	state := store.Rejected
	if len(keep) > 0 {
		state = store.Approved
	}
	if err := s.Store.Decide(p.ID, state); err != nil {
		return p, err
	}
	p.State = state
	written := map[string]bool{}
	withIssue := map[int]withNote{}
	var unjudged []store.Item
	for i := range p.Items {
		it := &p.Items[i]
		if left[i] {
			unjudged = append(unjudged, *it)
			it.Outcome = "left to the reviewer of the notes"
			continue
		}
		if it.Kept = slices.Contains(keep, i+1); !it.Kept {
			continue
		}
		if it.Archive && it.After != "" && !written[it.After] {
			it.Outcome = "not archived: " + it.After + ", which takes its place, was not written"
			continue
		}
		if it.Kind == store.ItemIssue {
			var issue string
			if it.Outcome, it.URL, issue = s.createIssue(ctx, *it); issue == "" {
				continue
			}
			withIssue[i] = withNote{issue: issue}
			if it.Note != "" {
				var said string
				withIssue[i], said = s.keepWithIssue(ctx, *it, issue)
				it.Outcome += "; " + said
			}
			continue
		}
		if it.Kind == store.ItemNote && s.proposedAgain(ctx, p, it, withIssue) {
			continue
		}
		it.Outcome, it.TaskID = s.do(ctx, p.ID, *it, start)
		if it.Kind == store.ItemNote && it.Path != "" && strings.HasPrefix(it.Outcome, "rewrote ") {
			written[it.Path] = true
		}
	}
	if err := s.Store.SetItems(p.ID, p.Items); err != nil {
		return p, err
	}
	if len(unjudged) == 0 {
		s.decidedLearned(p)
	}
	s.decidedIssues(p.Items, withIssue)
	s.notesOfIssues(ctx, p, withIssue, unjudged)
	return p, nil
}

// proposedAgain has the user decide on the defect a note they approve works around, when the issue it was to be kept until
// closed while it waited, and says whether it did: the note goes then with the issue it proposes. Otherwise it is one to
// write, kept until another issue of that defect closes when one is open, such as that of one of made, the issues of the
// same proposal created by their index, or on its own. When Linear cannot say, the note is written as the user approved it.
func (s *Strange) proposedAgain(ctx context.Context, p store.Proposal, it *store.Item, made map[int]withNote) bool {
	closed, err := s.notOpen(ctx, s.toBeUntil(p, *it, p.Items))
	if err != nil {
		log.Printf("asking Linear whether the issue the note at %s is kept until is open: %v", notePath(*it), err)
	}
	if len(closed) == 0 {
		return false
	}
	was := *it
	*it = s.without(*it, closed)
	v := verdict{Issue: s.approvedAs(p.Task, closed[0])}
	issue, open := s.reviewedDefect(ctx, p, []store.Item{*it}, *it, v)
	// One the same proposal has an issue for, as when the task learned or reported it again, is decided with it.
	if t, err := s.Store.Get(p.Task); err == nil {
		found := s.defectIn(s.issueOf(t, *it, *it, v))
		for i, o := range p.Items {
			if o.Kind != store.ItemIssue || o.Source != t.Source || !s.defectIn(o).same(found) {
				continue
			}
			issue = nil
			if n, ok := made[i]; ok {
				open = n.issue
			}
		}
	}
	if issue != nil {
		j := judged{items: []store.Item{*it}, was: was, judged: true, reason: memory.Defect, issue: issue}
		if s.withIssue(ctx, &j, p.Task) {
			why := cmp.Or(j.why, "its defect is proposed again, with it, on proposal "+j.proposal)
			it.Outcome = "not written: " + closed[0] + " closed while it waited, and " + why
			s.reviewedLearned(p.Task, []judged{j})
			return true
		}
	}
	if open != "" {
		if content, err := s.linked(*it, open); err == nil {
			it.Note, it.Issue = content, open
		}
	}
	return false
}

// do carries out an approved item and says what came of it, with the task it made: in the backlog, or queued when
// the user chose to start it.
func (s *Strange) do(ctx context.Context, proposal string, it store.Item, start bool) (string, string) {
	switch it.Kind {
	case store.ItemTask:
		repos := s.Config.Get().Repos
		i := slices.IndexFunc(repos, func(r config.Repo) bool { return r.Source == it.Source })
		if i < 0 {
			return "not queued: " + it.Repo + " is no longer one of kamar's repositories", ""
		}
		r := repos[i]
		base := it.Base
		if base == "" {
			base = r.Base
		}
		text := it.Task
		state := store.Backlog
		if start {
			state = store.Queued
		}
		t, err := s.Store.Add(store.Task{Source: r.Source, Base: base, Text: text, Issue: it.Issue, Gates: gates.Parse(r.Gates), WantsPR: it.PR, Proposal: proposal,
			Machine: s.Store.HomeOf(s.Config.Get().Machine, r.Source), Placed: true, State: state})
		if err != nil {
			return "not made: " + err.Error(), ""
		}
		if start {
			said := "queued as task " + t.ID
			if overlaps, err := watch.Overlapping(ctx, s.Store, t.ID, watch.OverlapsAtStart); err == nil && len(overlaps) > 0 {
				lines := make([]string, len(overlaps))
				for i, o := range overlaps {
					lines[i] = o.String()
				}
				said += "; other work touches the files it names: " + strings.Join(lines, "; ")
			}
			return said, t.ID
		}
		return "put in the backlog as task " + t.ID + ", which the user starts when they want", t.ID
	case store.ItemStop:
		by, ok := store.StopperOf(ctx)
		if !ok {
			by = store.Stop{By: store.StopByUser}
		}
		by.Reason, by.Proposal = "", proposal
		stopping, err := s.Store.Cancel(it.Target, by)
		switch {
		case err != nil:
			return "not stopped: " + err.Error(), ""
		case stopping:
			return "stopping task " + it.Target, ""
		}
		return "cancelled task " + it.Target, ""
	case store.ItemPublish:
		if s.Publish == nil {
			return "not published: this kamar cannot reach GitHub", ""
		}
		t, err := s.Store.Get(it.Target)
		if err != nil {
			return "not published: " + err.Error(), ""
		}
		pr, err := s.Publish(ctx, t)
		var away store.Elsewhere
		if errors.As(err, &away) {
			return "handed to " + away.Machine + ", which has its branch: it opens the pull request once it is on", ""
		}
		if err != nil {
			return "not published: " + err.Error(), ""
		}
		return "opened " + pr.URL, ""
	case store.ItemNote:
		b := memory.Brain{Store: s.Store}
		if it.Path != "" {
			f, err := s.Store.BrainFile(it.Path)
			if err != nil {
				return "not written: " + err.Error(), ""
			}
			base := f.Sha
			if it.Sha != "" {
				if it.Sha != f.Sha {
					return "not written: the note changed since this was proposed", ""
				}
				base = it.Sha
			}
			if it.Archive {
				to, _, err := b.ArchiveNote("Strange", it.Path, false)
				if err != nil {
					return "not archived: " + err.Error(), ""
				}
				return "archived the note " + it.Path + " as " + to, ""
			}
			if _, err := b.Save(it.Path, []byte(it.Note), base, "Strange"); err != nil {
				return "not written: " + err.Error(), ""
			}
			s.tied(it.Path, it.Note)
			if it.Rename != "" {
				to, _, err := b.RenameNote("Strange", it.Path, it.Rename)
				if err != nil {
					return "rewrote the note " + it.Path + ", not renamed to " + it.Rename + ": " + err.Error(), ""
				}
				return "rewrote the note " + it.Path + " as " + to, ""
			}
			return "rewrote the note " + it.Path, ""
		}
		p, err := b.Create(it.Shelf, []byte(it.Note), "Strange")
		if err != nil {
			return "not written: " + err.Error(), ""
		}
		s.tied(p, it.Note)
		return "wrote the note " + p, ""
	}
	return "not done: kamar does not know " + it.Kind, ""
}

// Part is one block of what Strange says in an event: a text, or a tool it uses with its input.
type Part struct {
	Text  string
	Tool  string
	Input map[string]any
	// Delta is a piece of text as it is written, before the message it belongs to is whole.
	Delta string
}

// Parts are the blocks of an assistant event, or the piece of text a stream event carries; none for other events.
func Parts(e agent.Event) []Part {
	if e.Type == "stream_event" {
		var se struct {
			Event struct {
				Type  string `json:"type"`
				Delta struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"delta"`
			} `json:"event"`
		}
		if json.Unmarshal(e.Raw, &se) == nil && se.Event.Type == "content_block_delta" && se.Event.Delta.Type == "text_delta" && se.Event.Delta.Text != "" {
			return []Part{{Delta: se.Event.Delta.Text}}
		}
		return nil
	}
	if e.Type != "assistant" {
		return nil
	}
	var m struct {
		Message struct {
			Content []struct {
				Type  string         `json:"type"`
				Text  string         `json:"text"`
				Name  string         `json:"name"`
				Input map[string]any `json:"input"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(e.Raw, &m) != nil {
		return nil
	}
	var parts []Part
	for _, c := range m.Message.Content {
		switch c.Type {
		case "text":
			if strings.TrimSpace(c.Text) != "" {
				parts = append(parts, Part{Text: strings.TrimSpace(c.Text)})
			}
		case "tool_use":
			parts = append(parts, Part{Tool: strings.TrimPrefix(c.Name, "mcp__kamar__"), Input: c.Input})
		}
	}
	return parts
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
