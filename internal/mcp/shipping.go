package mcp

import (
	"context"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// How far a merged pull request got.
const (
	// ShippedProduction is in production: a release carries it or came after it, or each merge into its branch gets there.
	ShippedProduction = "production"
	// ShippedToRelease waits for the next release of its repository.
	ShippedToRelease = "to_release"
	// ShippedMerged is only merged: its repository has no releases, or it went into a branch none is made from.
	ShippedMerged = "merged"
)

// Shipping says how far the merged pull requests of kamar's repositories got.
type Shipping struct {
	// Releases are the releases of all repositories, the newest first.
	Releases []store.Release
	// carried has when the first release that carries each pull request was made.
	carried map[store.PullRef]time.Time
	repos   map[string]shipsFrom
	waiting map[store.PullRef]bool
	next    map[string][]store.Pull
}

// shipsFrom is how a repository reaches production.
type shipsFrom struct {
	// branch is its main one, empty when kamar cannot tell, and publishes the one whose merges are each a release.
	branch, publishes string
	onMerge, releases bool
	// latest is when its newest release was made.
	latest time.Time
}

// Shipping reads how the repositories reach production and what waits for a release. Its lists are those of
// ReleaseDigests.
func (s *Server) Shipping(ctx context.Context) (*Shipping, error) {
	sh := &Shipping{carried: map[store.PullRef]time.Time{}, repos: map[string]shipsFrom{}, waiting: map[store.PullRef]bool{}, next: map[string][]store.Pull{}}
	var err error
	if sh.Releases, err = s.Store.AllReleases(); err != nil {
		return nil, err
	}
	of := map[string][]store.Release{}
	for _, r := range sh.Releases {
		of[r.Repo] = append(of[r.Repo], r)
		for _, n := range r.Pulls {
			sh.carried[store.PullRef{Repo: r.Repo, Number: n}] = r.At
		}
	}
	var c config.Config
	if s.Config != nil {
		c = s.Config.Get()
	}
	for _, r := range c.Repos {
		name := s.repoOf(ctx, r.Source)
		f := shipsFrom{branch: s.branchOf(ctx, r), publishes: r.Release.Branch, onMerge: c.ShipsOnMerge(r, name), releases: len(of[name]) > 0}
		if f.releases {
			f.latest = of[name][0].At
		}
		sh.repos[strings.ToLower(name)] = f
		if f.onMerge || !f.releases {
			continue
		}
		next, err := s.sinceRelease(name, f.branch, of[name], false)
		if err != nil {
			return nil, err
		}
		sh.next[strings.ToLower(name)] = next
		for _, p := range next {
			sh.waiting[store.PullRef{Repo: p.Repo, Number: p.Pull.Number}] = true
		}
	}
	return sh, nil
}

// Of says how far a merged pull request got.
func (sh *Shipping) Of(p store.Pull) string {
	ref := store.PullRef{Repo: p.Repo, Number: p.Pull.Number}
	f, ours := sh.repos[strings.ToLower(p.Repo)]
	main := f.branch == "" || p.Pull.Base == f.branch
	_, carried := sh.carried[ref]
	switch {
	case carried:
		return ShippedProduction
	case !ours:
		return ShippedMerged
	case f.publishes != "" && p.Pull.Base == f.publishes:
		return ShippedProduction
	case !main:
		return ShippedMerged
	case f.onMerge:
		return ShippedProduction
	case !f.releases:
		return ShippedMerged
	case sh.waiting[ref], p.Pull.Merged != nil && p.Pull.Merged.After(f.latest):
		// One just merged may not be kept as such yet, and no release was made since.
		return ShippedToRelease
	}
	return ShippedProduction
}

// Since is when a merged pull request got to production, and whether kamar knows: as it merged where each merge gets there,
// or else with the first release that carries it. One of a repository that publishes from a branch only carries the pull
// request that went into that branch, so it is the first after the merge.
func (sh *Shipping) Since(p store.Pull) (time.Time, bool) {
	if p.Pull.Merged == nil || sh.Of(p) != ShippedProduction {
		return time.Time{}, false
	}
	merged := *p.Pull.Merged
	f := sh.repos[strings.ToLower(p.Repo)]
	switch {
	case f.publishes != "" && p.Pull.Base == f.publishes, f.onMerge && (f.branch == "" || p.Pull.Base == f.branch):
		return merged, true
	case f.publishes != "":
		var first time.Time
		for _, r := range sh.Releases {
			if strings.EqualFold(r.Repo, p.Repo) && !r.At.Before(merged) {
				first = r.At
			}
		}
		return first, !first.IsZero()
	}
	at, ok := sh.carried[store.PullRef{Repo: p.Repo, Number: p.Pull.Number}]
	if at.Before(merged) {
		// The release was cut from a commit made before GitHub says it merged.
		at = merged
	}
	return at, ok
}

// Next are the pull requests that wait for the next release of the repository called name, the latest merged first.
func (sh *Shipping) Next(name string) []store.Pull { return sh.next[strings.ToLower(name)] }
