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
	carried  map[store.PullRef]bool
	repos    map[string]shipsFrom
	waiting  map[store.PullRef]bool
	next     map[string][]store.Pull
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
	sh := &Shipping{carried: map[store.PullRef]bool{}, repos: map[string]shipsFrom{}, waiting: map[store.PullRef]bool{}, next: map[string][]store.Pull{}}
	var err error
	if sh.Releases, err = s.Store.AllReleases(); err != nil {
		return nil, err
	}
	of := map[string][]store.Release{}
	for _, r := range sh.Releases {
		of[r.Repo] = append(of[r.Repo], r)
		for _, n := range r.Pulls {
			sh.carried[store.PullRef{Repo: r.Repo, Number: n}] = true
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
	switch {
	case sh.carried[ref]:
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

// Next are the pull requests that wait for the next release of the repository called name, the latest merged first.
func (sh *Shipping) Next(name string) []store.Pull { return sh.next[strings.ToLower(name)] }
