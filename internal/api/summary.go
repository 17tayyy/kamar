package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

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
	loc := time.Local
	if z := c.Strange.Zone; z != "" {
		if l, err := time.LoadLocation(z); err == nil {
			loc = l
		}
	}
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
	if t, err := s.Store.Get(f.Name); err == nil {
		return short + " · " + firstLine(t.Text, 100)
	}
	return short
}

// waitingCount is how many things wait for the user in the inbox, counted as the inbox counts them: tasks that ask
// them something or need them, or wait for their OK to start, Strange's proposals, the decisions of pull requests to settle, the setups ready to apply,
// the conversations that ask them something, the open pull requests and the releases to ship, of the repositories in
// kamar's configuration, less those the user took off it.
func (s *Server) waitingCount(ctx context.Context) int {
	if s.Tools == nil {
		return 0
	}
	var v struct {
		Waiting []struct {
			ID       string `json:"id"`
			Repo     string `json:"repo"`
			Question string `json:"question"`
			Secret   string `json:"secret"`
		} `json:"waiting_for_user"`
		Ended []struct {
			ID    string `json:"id"`
			Repo  string `json:"repo"`
			State string `json:"state"`
			Ended string `json:"ended"`
		} `json:"ended_last_day"`
		Proposals []struct {
			ID string `json:"id"`
		} `json:"proposals_waiting"`
		Asking []struct {
			ID   string `json:"id"`
			Repo string `json:"repo"`
		} `json:"asking_ok"`
		Repos []struct {
			Repo string `json:"repo"`
		} `json:"repos"`
	}
	var open []struct {
		Pull      string `json:"pull"`
		State     string `json:"state"`
		Additions int    `json:"additions"`
		Deletions int    `json:"deletions"`
	}
	if err := s.callInto(ctx, "status", `{}`, &v); err != nil {
		log.Printf("summary: %v", err)
		return 0
	}
	if err := s.callInto(ctx, "list_pulls", `{"state":"open","limit":500}`, &open); err != nil {
		log.Printf("summary: %v", err)
		return 0
	}
	marks, err := s.Store.Marks()
	if err != nil {
		log.Printf("summary: %v", err)
	}
	gone := map[string]bool{}
	for _, k := range marks.Gone {
		gone[k] = true
	}
	known := map[string]bool{}
	for _, r := range v.Repos {
		known[strings.ToLower(r.Repo)] = true
	}
	kept := func(name string) bool { return name == "" || known[strings.ToLower(name)] }

	var keys []string
	for _, t := range v.Waiting {
		if kept(t.Repo) {
			what := t.Question
			if what == "" {
				what = t.Secret
			}
			keys = append(keys, "ask:"+t.ID+":"+what)
		}
	}
	for _, t := range v.Ended {
		if t.State == string(store.NeedsHuman) && kept(t.Repo) {
			keys = append(keys, "task:"+t.ID+":"+t.Ended)
		}
	}
	for _, p := range v.Proposals {
		keys = append(keys, "proposal:"+p.ID)
	}
	for _, t := range v.Asking {
		if kept(t.Repo) {
			keys = append(keys, "scheduled:"+t.ID)
		}
	}
	if s.Config != nil {
		for _, rp := range s.Config.Get().Repos {
			sg, ok := s.suggestionOf(rp.Source)
			if !ok || sg.State != "ready" || !kept(s.Tools.RepoOf(ctx, rp.Source)) {
				continue
			}
			at, _ := json.Marshal(sg.At)
			keys = append(keys, "setup:"+rp.Source+":"+strings.Trim(string(at), `"`))
		}
	}
	for _, p := range open {
		name, _, _ := strings.Cut(p.Pull, "#")
		if kept(name) {
			keys = append(keys, fmt.Sprintf("pull:%s:%d:%d:%s", p.Pull, p.Additions, p.Deletions, p.State))
		}
	}
	keys = append(keys, s.chatWaitKeys()...)
	if decided, err := s.decisionsWaiting(ctx); err == nil {
		for _, pq := range decided {
			if kept(pq.Repo) {
				keys = append(keys, decisionsKey(pq))
			}
		}
	}
	for _, r := range v.Repos {
		if n := s.releaseWaits(r.Repo); n > 0 {
			keys = append(keys, fmt.Sprintf("release:%s:%d", r.Repo, n))
		}
	}
	n := 0
	for _, k := range keys {
		if !gone[k] {
			n++
		}
	}
	return n
}

// chatWaitKeys are the inbox's keys of the conversations that wait for the user, each by the first thing it asks.
func (s *Server) chatWaitKeys() []string {
	cs, err := s.Store.Chats(500)
	if err != nil {
		return nil
	}
	var keys []string
	for _, c := range cs {
		if c.State != store.ChatWaiting {
			continue
		}
		if pending, err := s.pendingAsks(c.ID); err == nil && len(pending) > 0 {
			keys = append(keys, "chat:"+c.ID+":"+pending[0].Request)
		}
	}
	return keys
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

// releaseWaits is how many pull requests a repository's next release waits with: those merged after its latest
// release that went in none.
func (s *Server) releaseWaits(name string) int {
	rels, err := s.Store.Releases(name, 1000)
	if err != nil || len(rels) == 0 {
		return 0
	}
	shipped := map[int]bool{}
	for _, r := range rels {
		for _, n := range r.Pulls {
			shipped[n] = true
		}
	}
	pulls, err := s.Store.Pulls(name, false, 200)
	if err != nil {
		return 0
	}
	n := 0
	for _, p := range pulls {
		if p.Pull.Merged != nil && p.Pull.Merged.After(rels[0].At) && !shipped[p.Pull.Number] {
			n++
		}
	}
	return n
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
