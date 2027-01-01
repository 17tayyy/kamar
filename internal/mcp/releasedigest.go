package mcp

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/address"
	"github.com/17tayyy/kamar/internal/config"
)

// ReleaseDigest is the next release of a repository in short: how many pull requests wait for it since its latest
// release, the medium and high risks of those kamar's reviewer did not approve, what is left to do on deploying, and where its page is.
type ReleaseDigest struct {
	Repo    string     `json:"repo"`
	After   string     `json:"after"`
	AfterAt *time.Time `json:"after_at"`
	Pulls   int        `json:"pulls"`
	// Numbers are the pull requests it carries, newest first.
	Numbers []int `json:"numbers"`
	// Waiting is when the oldest of them merged.
	Waiting *time.Time   `json:"waiting_since,omitempty"`
	Risks   []DigestRisk `json:"risks"`
	// Pending is what is left to do on deploying, as the checklist of get_next_release says it.
	Pending []string `json:"pending"`
	// Left is the same with the item each is checked by.
	Left []LeftToDo `json:"-"`
	// Page is where kamar's app shows the next release, and URL the same from anywhere, when kamar knows its address.
	Page string `json:"page"`
	URL  string `json:"url,omitempty"`
	// Notify says kamar tells the user about it on its own, as the repository's release.notify says.
	Notify bool        `json:"notify"`
	Holder *holderView `json:"holder,omitempty"`
}

// LeftToDo is something left to do on deploying, and the item check_release_item takes for it.
type LeftToDo struct {
	Item string `json:"item"`
	What string `json:"what"`
}

// DigestRisk is a medium or high risk of a pull request of the next release.
type DigestRisk struct {
	Pull  int    `json:"pull"`
	Title string `json:"title"`
	Level string `json:"level"`
	What  string `json:"what"`
}

// High says the risk is a high one.
func (r DigestRisk) High() bool { return strings.EqualFold(r.Level, "high") }

// ReleaseDigests are the digests of the next releases of kamar's repositories that have releases and do not ship on
// each merge, of the one repo names, or of all when it is empty. A repository kamar cannot read goes in the log and
// is left out, with the others still there.
func (s *Server) ReleaseDigests(ctx context.Context, repoRef string) ([]ReleaseDigest, error) {
	out := []ReleaseDigest{}
	c := s.Config.Get()
	for _, r := range s.repos() {
		name := s.repoOf(ctx, r.Source)
		if (repoRef != "" && !refers(repoRef, r.Source, name)) || c.ShipsOnMerge(r, name) {
			continue
		}
		if latest, err := s.Store.LatestRelease(name); err != nil {
			return nil, err
		} else if latest == "" {
			continue
		}
		v, err := s.nextRelease(ctx, r.Source)
		if err != nil {
			log.Printf("next release of %s: %v", name, err)
			continue
		}
		if v.After == "" || v.OnMerge {
			continue
		}
		out = append(out, s.digestOf(v, r))
	}
	return out, nil
}

func (s *Server) digestOf(v nextReleaseView, r config.Repo) ReleaseDigest {
	d := ReleaseDigest{Repo: v.Repo, After: v.After, AfterAt: v.AfterAt, Pulls: len(v.Pulls), Numbers: []int{}, Risks: []DigestRisk{},
		Pending: []string{}, Left: []LeftToDo{}, Page: address.NextRelease(), Notify: r.Release.Notifies(), Holder: v.Holder}
	if s.Address != nil {
		d.URL = address.Of(s.Address(), d.Page)
	}
	for _, p := range v.Pulls {
		d.Numbers = append(d.Numbers, p.Number)
		if p.Merged != nil && (d.Waiting == nil || p.Merged.Before(*d.Waiting)) {
			d.Waiting = p.Merged
		}
		for _, rk := range p.Risks {
			if l := strings.ToLower(rk.Level); l == "high" || l == "medium" {
				d.Risks = append(d.Risks, DigestRisk{Pull: p.Number, Title: p.Title, Level: l, What: rk.What})
			}
		}
	}
	// High risks first, each level in the order of its pull requests.
	var high, medium []DigestRisk
	for _, rk := range d.Risks {
		if rk.High() {
			high = append(high, rk)
		} else {
			medium = append(medium, rk)
		}
	}
	d.Risks = append(append([]DigestRisk{}, high...), medium...)
	for _, c := range v.Checklist {
		if c.Done == nil {
			d.Pending = append(d.Pending, c.What)
			d.Left = append(d.Left, LeftToDo{Item: c.Item, What: c.What})
		}
	}
	return d
}
