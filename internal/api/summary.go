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
	if !since.IsZero() && !since.Add(time.Second).Before(at) {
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

// waitingCount is how many things wait for the user in the inbox: tasks that ask them something or need them,
// Strange's proposals, the open pull requests and the releases to ship.
func (s *Server) waitingCount(ctx context.Context) int {
	if s.Tools == nil {
		return 0
	}
	out, err := s.Tools.Call(ctx, "status", json.RawMessage(`{}`))
	if err != nil {
		log.Printf("summary: %v", err)
		return 0
	}
	raw, _ := json.Marshal(out)
	var v struct {
		Waiting []struct{} `json:"waiting_for_user"`
		Ended   []struct {
			State string `json:"state"`
		} `json:"ended_last_day"`
		Proposals []struct{} `json:"proposals_waiting"`
		Pending   struct {
			Open int `json:"open"`
		} `json:"pending_merge"`
		Repos []struct {
			Repo string `json:"repo"`
		} `json:"repos"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		log.Printf("summary: %v", err)
		return 0
	}
	n := len(v.Waiting) + len(v.Proposals) + v.Pending.Open
	for _, t := range v.Ended {
		if t.State == string(store.NeedsHuman) {
			n++
		}
	}
	for _, r := range v.Repos {
		if s.releaseWaits(r.Repo) {
			n++
		}
	}
	return n
}

// releaseWaits says whether a repository's next release waits: a pull request merged after its latest release and
// went in none.
func (s *Server) releaseWaits(name string) bool {
	rels, err := s.Store.Releases(name, 1000)
	if err != nil || len(rels) == 0 {
		return false
	}
	shipped := map[int]bool{}
	for _, r := range rels {
		for _, n := range r.Pulls {
			shipped[n] = true
		}
	}
	pulls, err := s.Store.Pulls(name, false, 200)
	if err != nil {
		return false
	}
	for _, p := range pulls {
		if p.Pull.Merged != nil && p.Pull.Merged.After(rels[0].At) && !shipped[p.Pull.Number] {
			return true
		}
	}
	return false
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
