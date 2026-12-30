package main

import (
	"context"
	"path/filepath"
	"time"

	"github.com/17tayyy/kamar/internal/address"
	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
	"github.com/17tayyy/kamar/internal/vault"
	"github.com/17tayyy/kamar/internal/watch"
)

// exec is how every command runs and publishes the tasks of this kamar: with f, as kamar.yaml says now of each
// repository, and with the secrets and the pages this kamar keeps.
func (k *kamar) exec(cfg *config.Live, f factory.Factory) queue.Exec {
	k.store.Writes = func() store.Writing {
		c := cfg.Get().Strange
		w := store.Writing{Spanish: factory.Spanish(c.Language), Zone: time.Local}
		if zone, err := time.LoadLocation(c.Zone); err == nil && c.Zone != "" {
			w.Zone = zone
		}
		return w
	}
	f.Data = k.data
	f.Address = func() string { return api.PublicAddress(cfg, k.data) }
	f.Pages = func(id string) []factory.PageLink {
		app := f.Address()
		ps, err := k.store.Pages(id)
		if err != nil || app == "" {
			return nil
		}
		links := make([]factory.PageLink, len(ps))
		for i, p := range ps {
			links[i] = factory.PageLink{Title: p.Title, URL: address.Of(app, address.Page(p.ID))}
		}
		return links
	}
	f.Overlaps = func(id string, public bool) []factory.Overlap {
		if public {
			return k.overlaps(id, watch.OverlapsOpen)
		}
		return k.overlaps(id, watch.OverlapsOf)
	}
	e := queue.Exec{Store: k.store, Factory: f, Publisher: publishers(),
		SecretsFor: func(source string) map[string]string {
			plain, _ := secretproxy.Split(k.secretsFor(source), cfg.Get().SecretUses(source))
			return plain
		},
		HostedFor: func(source string) []secretproxy.Secret {
			_, hosted := secretproxy.Split(k.secretsFor(source), cfg.Get().SecretUses(source))
			return hosted
		},
		GatesFor:        func(source string) ([]gates.Gate, bool) { return cfg.Get().GatesOf(source) },
		GitHubIssuesFor: func(source string) bool { return github.IssuesFor(cfg.Get().Repos, source) }}
	e.Configure(func(source string) config.TaskSettings { return cfg.Get().TaskSettings(source) }, authorIdentity)
	return e
}

// overlaps is the other work on the files the task called id touches, as of gives it. The task and its pull request go
// on all the same when it cannot be read.
func (k *kamar) overlaps(id string, of func(*store.Store, string, store.Task) ([]factory.Overlap, error)) []factory.Overlap {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	overlaps, _ := watch.Overlapping(ctx, k.store, id, of)
	return overlaps
}

// authorIdentity is who the commits of an author, as kamar.yaml or kamar's server names it, are by.
func authorIdentity(author string) (repo.Identity, bool) {
	id, err := identity(author)
	return id, err == nil
}

func (k *kamar) vault() *vault.Vault {
	return &vault.Vault{DB: k.store.DB(), KeyFile: filepath.Join(k.data, "vault.key")}
}

// secretsFor is all the secrets of the repository at source, those with hosts too, which no task gets as they are.
func (k *kamar) secretsFor(source string) map[string]string {
	env, err := k.vault().Env(source)
	if err != nil && k.say != nil {
		k.say("opening the secrets of " + source + ": " + err.Error())
	}
	return env
}

// apps is kamar's API on this kamar, with the MCP server in its Tools given all its tools take, for kamar serve and for
// the commands that use them with no server alike. Only what a running kamar serve alone has is left for it to add: its
// updates, and an agent to propose the setup of a new repository.
func (k *kamar) apps(cfg *config.Live, e queue.Exec, st *strange.Strange) *api.Server {
	s := &api.Server{Store: k.store, Strange: st, Data: k.data, Sources: sources(cfg, k.data), Config: cfg, Keys: keys(), Version: release,
		Vault: k.vault()}
	s.Tools = &mcp.Server{Store: k.store, Config: cfg, Version: release, Data: k.data, Address: e.Factory.Address,
		Decide: st.Decide, Publish: e.Publish, GitHub: github.Connected, Errors: k.errorTrackers(cfg),
		Pause:  func() plan.Limits { return queue.KeptLimits(k.store) },
		Issues: s.Issues, Own: s, Reach: s.ReachRepo, Accounts: s.ChooseAccounts,
		PullQuestions: s.PullQuestions, AnswerPull: s.AnswerPull, DecideAllAlone: s.DecideAllAlone,
		WakeWatcher: func() {
			if s.WakeWatcher != nil {
				s.WakeWatcher()
			}
		}}
	return s
}

// local is apps for a command that runs no task: what it chooses goes to the store and kamar.yaml, which kamar serve
// reads.
func (k *kamar) local(cfg *config.Live) (*api.Server, error) {
	st, err := k.strange(cfg, "")
	if err != nil {
		return nil, err
	}
	return k.apps(cfg, k.exec(cfg, factory.Factory{}), st), nil
}
