package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// summaryFlag keeps up to when the last summary told what merged by itself.
const summaryFlag = "notify-summary"

// summaryLines is how many of the pull requests that merged by themselves a summary names; it counts the rest.
const summaryLines = 8

// summarize sends the day's summary once its time came where the user is, if the user has not turned it off and it
// was not sent yet: the pull requests that merged by themselves since the last one, and how many things wait for the
// user. It says whether it sent one; with nothing to tell, it sends nothing.
func (s *Server) summarize(ctx context.Context, now time.Time) bool {
	if s.Config == nil {
		return false
	}
	c := s.Config.Get()
	hour, minute, on := c.Notify.SummaryAt()
	if !on {
		return false
	}
	loc := zoneOf(c)
	local := now.In(loc)
	at := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
	if local.Before(at) {
		return false
	}
	kept, _, err := s.Store.Flag(summaryFlag)
	if err != nil {
		log.Printf("summary: %v", err)
		return false
	}
	since, _ := time.Parse(time.RFC3339, kept)
	// A flag keeps whole seconds: what merged in this second goes in the next summary.
	until := now.Truncate(time.Second).Add(-time.Second)
	// One a day: none once a summary went today, though the user moved its time later.
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	if !since.IsZero() && !since.Add(time.Second).Before(day) {
		return false
	}
	if since.IsZero() {
		since = at.AddDate(0, 0, -1)
	}
	merged, err := s.Store.FlagsBetween(watch.MergedAlone, since, until)
	if err != nil {
		log.Printf("summary: %v", err)
		return false
	}
	waits := s.waitingCount(ctx)
	if err := s.Store.SetFlag(summaryFlag, until.UTC().Format(time.RFC3339)); err != nil {
		log.Printf("summary: %v", err)
		return false
	}
	if len(merged) == 0 && waits == 0 {
		return false
	}
	h := happening{Kind: hSummary, Key: "summary", URL: "/?view=alone", Count: len(merged), Waits: waits}
	for _, f := range merged {
		h.Lines = append(h.Lines, s.mergedLine(f))
	}
	s.tell(ctx, h)
	return true
}

// mergedLine is how a summary names a pull request that merged by itself: its repository, number and title.
func (s *Server) mergedLine(f store.FlagAt) string {
	name, num, _ := strings.Cut(f.Value, "#")
	short := name[strings.LastIndex(name, "/")+1:] + "#" + num
	n, _ := strconv.Atoi(num)
	if p, err := s.Store.GetPull(name, n); err == nil && p.Pull.Title != "" {
		return short + " · " + firstLine(p.Pull.Title, 100)
	}
	if t, err := s.Store.Glance(f.Name); err == nil {
		return short + " · " + firstLine(t.Text, 100)
	}
	return short
}

// waitingCount is how many things wait for the user in the inbox, as inboxReads counts them, less those the user took
// off it.
func (s *Server) waitingCount(ctx context.Context) int {
	if s.Tools == nil {
		return 0
	}
	in, err := s.inboxNow(ctx, s.now())
	if err != nil {
		log.Printf("summary: %v", err)
		return 0
	}
	marks, err := s.Store.Marks()
	if err != nil {
		log.Printf("summary: %v", err)
	}
	return len(in.left(marks.Gone))
}

func (s *Server) inboxNow(ctx context.Context, now time.Time) (inboxReads, error) {
	tasks, err := s.Store.OnBoard(now.Add(-24 * time.Hour))
	if err != nil {
		return inboxReads{}, err
	}
	pulls, err := s.Store.PullsSince(now, 5000)
	if err != nil {
		return inboxReads{}, err
	}
	return s.readInbox(ctx, "", now, tasks, pulls)
}

// readInbox is what may wait for the user, of a project when one is named, out of the tasks of Store.OnBoard, the oldest
// first, and the pull requests of Store.PullsSince. It is what the tools and the routes the app's inbox reads give, less
// all that counting does not need.
func (s *Server) readInbox(ctx context.Context, project string, now time.Time, tasks []store.Task, pulls []store.Pull) (inboxReads, error) {
	var in inboxReads
	known := map[string]bool{}
	var cfg config.Config
	if s.Config != nil {
		cfg = s.Config.Get()
	}
	for _, rp := range cfg.ReposOf(project) {
		name := s.Tools.RepoOf(ctx, rp.Source)
		known[strings.ToLower(name)] = true
		in.Status.Repos = append(in.Status.Repos, repoRead{name})
		if sg, ok := s.suggestionOf(rp.Source); ok {
			at, _ := json.Marshal(sg.At)
			in.Suggestions = append(in.Suggestions, setupRead{Repo: name, Source: rp.Source, State: sg.State, Blocked: sg.Blocked, At: strings.Trim(string(at), `"`)})
		}
	}
	for _, t := range slices.Backward(tasks) {
		read := taskRead{ID: t.ID, Repo: s.Tools.RepoOf(ctx, t.Source), State: string(t.State)}
		switch {
		case t.State == store.Waiting:
			r := outlineOf(t)
			read.Question, read.Secret = r.Question, r.Secret
			in.Status.Waiting = append(in.Status.Waiting, read)
		case t.State == store.Backlog && t.Start == store.Ask:
			in.Status.Asking = append(in.Status.Asking, read)
		case t.State == store.NeedsHuman && now.Sub(t.Finished) < 24*time.Hour:
			read.Ended = t.Finished.Local().Format(time.RFC3339)
			in.Status.Ended = append(in.Status.Ended, read)
		}
	}
	proposals, err := s.Tools.ProposalsWaiting(ctx, project)
	if err != nil {
		return in, err
	}
	for _, p := range proposals {
		read := proposalRead{ID: p.ID, why: p.Why, at: p.Created}
		for _, it := range p.Items {
			read.Items = append(read.Items, itemRead{Kind: it.Kind, repo: it.Repo, task: it.Task})
		}
		in.Status.Proposals = append(in.Status.Proposals, read)
	}
	for _, p := range pulls {
		if !p.Pull.Open() || !known[strings.ToLower(p.Repo)] {
			continue
		}
		read := pullRead{Pull: pullKeyOf(p.Repo, p.Pull.Number), State: "open"}
		if p.Pull.Draft {
			read.State = "draft"
		}
		for _, f := range p.Files {
			read.Additions += f.Additions
			read.Deletions += f.Deletions
		}
		in.Open = append(in.Open, read)
	}
	in.Chats = s.chatsWaiting()
	if decided, err := s.decisionsOf(ctx, pulls, true); err == nil {
		in.Decisions = decided
	}
	return in, nil
}

// chatsWaiting are the conversations that ask the user something, each with the first thing it asks.
func (s *Server) chatsWaiting() []chatRead {
	cs, err := s.Store.Chats(500)
	if err != nil {
		return nil
	}
	var out []chatRead
	for _, c := range cs {
		if c.State != store.ChatWaiting {
			continue
		}
		if pending, err := s.pendingAsks(c.ID); err == nil && len(pending) > 0 {
			out = append(out, chatRead{ID: c.ID, State: string(c.State), Asks: &askRead{Request: pending[0].Request}})
		}
	}
	return out
}

// callInto calls one of kamar's tools and reads its answer into out.
func (s *Server) callInto(ctx context.Context, tool, args string, out any) error {
	got, err := s.Tools.Call(ctx, tool, json.RawMessage(args))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(got)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// summaryNotice is the summary as a device shows it, in its language.
func (h happening) summaryNotice(t map[string]string) (title, body string) {
	merged := fmt.Sprintf(t[hSummary+"merged"], h.Count)
	if h.Count == 1 {
		merged = t[hSummary+"merged1"]
	}
	waits := fmt.Sprintf(t[hSummary+"waits"], h.Waits)
	if h.Waits == 1 {
		waits = t[hSummary+"waits1"]
	}
	if h.Count == 0 {
		return waits, ""
	}
	lines := h.Lines
	if len(lines) > summaryLines {
		lines = append(lines[:summaryLines-1:summaryLines-1], fmt.Sprintf(t[hSummary+"more"], len(h.Lines)-summaryLines+1))
	}
	if h.Waits > 0 {
		lines = append(lines[:len(lines):len(lines)], waits)
	}
	return merged, strings.Join(lines, "\n")
}
