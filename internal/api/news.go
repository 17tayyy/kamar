package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/address"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
)

// news is what kamar told the user about and who looks at it now.
type news struct {
	mu      sync.Mutex
	looking map[string]time.Time
	// out are the webhooks still on their way.
	out sync.WaitGroup

	// pass is held while kamar looks for news, and guards what follows.
	pass   sync.Mutex
	kept   *newsKept
	looked time.Time
	// yours is since when each pull request nobody was told of waits for the user, by its key.
	yours map[string]time.Time
	// unread are the tasks whose pull request kamar has yet to read from GitHub, by id, since they ended.
	unread map[string]time.Time
	// unkept says that kept could not be written, as on a full disk: the next look tries again, with nothing new too.
	unkept bool
}

// newsFlag keeps newsKept. Any flag moves Store.Version, which has the apps read again and kamar look for news again, so
// it is written only when there is something to keep.
const newsFlag = "notify-told"

// newsKept is what kamar keeps of its notices for when it restarts: what it told, by its key and when, up to when it had
// looked, and which repositories merged on their own then. It looks for nothing from before From, when it first kept it.
type newsKept struct {
	From   time.Time            `json:"from"`
	Looked time.Time            `json:"looked"`
	Told   map[string]time.Time `json:"told"`
	Alone  []string             `json:"alone,omitempty"`
}

const (
	// newsWindow is how far back kamar looks for news each time: long enough for a task's pull request to open after it
	// finished.
	newsWindow = 3 * time.Minute
	// newsBack is how far back it looks at most, as after a restart, and toldKept how long it keeps what it told.
	newsBack = 24 * time.Hour
	toldKept = newsBack + time.Hour
	// pullLimit is how long a pull request waits for what kamar has left to do on it before the user hears of it anyway.
	pullLimit = time.Hour
	// decideTime is how long kamar takes at most to answer the decisions of a new brief alone.
	decideTime = 2 * time.Minute
)

// newsPass is one look for news.
type newsPass struct {
	*Server
	ctx  context.Context
	now  time.Time
	kept *newsKept
	// first says kamar never kept what it told: what waits already counts as told. started says it is the first look since
	// kamar started.
	first, started bool
	changed        bool
	// stays are the keys to keep for as long as what they name is there, and all says to forget none.
	stays map[string]bool
	all   bool
	// tell are the notices to give.
	tell []happening
}

// lookForNews tells the user what happened since kamar last looked, once each thing.
func (s *Server) lookForNews(ctx context.Context) {
	s.news.pass.Lock()
	defer s.news.pass.Unlock()
	n := &newsPass{Server: s, ctx: ctx, now: s.now(), stays: map[string]bool{}}
	if err := n.load(); err != nil {
		log.Printf("notifications: %v", err)
		return
	}
	since := n.since()
	n.tasks(since)
	n.backlog(since)
	n.guards(since)
	n.proposals(since)
	n.leaks()
	n.rooms()
	n.pulls()
	s.news.looked = n.now
	// Kept before it is told, so that a restart in between tells nothing twice.
	if err := n.keep(); err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, h := range n.tell {
		s.tell(ctx, h)
	}
}

func (n *newsPass) load() error {
	if n.news.kept == nil {
		raw, _, err := n.Store.Flag(newsFlag)
		if err != nil {
			return err
		}
		k := &newsKept{}
		if raw == "" || json.Unmarshal([]byte(raw), k) != nil || k.From.IsZero() {
			at := n.now.Add(-2 * time.Second)
			k = &newsKept{From: at, Looked: at}
			n.first, n.changed = true, true
		}
		if k.Told == nil {
			k.Told = map[string]time.Time{}
		}
		n.started = true
		n.news.kept, n.news.looked = k, k.Looked
		n.news.yours, n.news.unread = map[string]time.Time{}, map[string]time.Time{}
	}
	n.kept = n.news.kept
	return nil
}

// since is from when kamar looks: a few minutes ago, or when it last looked if that was before, a day ago at most.
func (n *newsPass) since() time.Time {
	at := n.now.Add(-newsWindow)
	if last := n.news.looked.Add(-2 * time.Second); last.Before(at) {
		at = last
	}
	for _, floor := range []time.Time{n.now.Add(-newsBack), n.kept.From} {
		if at.Before(floor) {
			at = floor
		}
	}
	return at
}

// fresh says whether key was not told yet, and has it told from now on.
func (n *newsPass) fresh(key string) bool {
	if _, ok := n.kept.Told[key]; ok {
		return false
	}
	n.kept.Told[key] = n.now
	n.changed = true
	return true
}

func (n *newsPass) found(h happening) {
	if n.fresh(h.Key) && !n.first {
		n.tell = append(n.tell, h)
	}
}

// keep writes what was told, when there is something new to keep or the last could not be written.
func (n *newsPass) keep() error {
	if !n.changed && !n.news.unkept {
		return nil
	}
	if !n.all {
		maps.DeleteFunc(n.kept.Told, func(key string, at time.Time) bool { return !n.stays[key] && n.now.Sub(at) > toldKept })
	}
	n.kept.Looked = n.now
	data, err := json.Marshal(n.kept)
	if err != nil {
		return err
	}
	err = n.Store.SetFlag(newsFlag, string(data))
	n.news.unkept = err != nil
	return err
}

// tasks finds the tasks that stopped. The user hears only of those that need them or left something to read, as the pull request of one that ended well is told on its own.
func (n *newsPass) tasks(since time.Time) {
	tasks, err := n.Store.FinishedSince(since)
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, t := range tasks {
		h, ok := taskNews(t, n.now)
		// One that needs the user is told at once, without waiting for its pull request.
		if (ok || t.State == store.NeedsHuman) && n.fresh(h.Key) && !n.first {
			if h, ok := n.stopNews(t, h); ok {
				n.tell = append(n.tell, h)
			}
		}
		if ok && h.Kind == hPull && n.fresh("heard:"+h.Key) && !n.first {
			n.news.unread[t.ID] = n.now
		}
	}
	if !n.started || n.first {
		return
	}
	// Those whose pull request kamar had yet to read as it stopped.
	if tasks, err = n.Store.FinishedSince(n.now.Add(-newsBack)); err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, t := range tasks {
		if t.State == store.Done && t.PRURL != "" {
			n.news.unread[t.ID] = t.Finished
		}
	}
}

// isIn says whether a task that ended short went in with its own pull request, for all kamar keeps of that.
func (s *Server) isIn(t store.Task) (bool, error) {
	ref, ok := pullAt(t.PRURL)
	if !ok {
		return false, nil
	}
	p, err := s.Store.GetPull(ref.Repo, ref.Number)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	of, err := s.pairOf(t, p)
	return of.in, err
}

// stopNews is what the user is told of a task that stopped, h as taskNews says it, if anything.
func (s *Server) stopNews(t store.Task, h happening) (happening, bool) {
	h.Project, h.Outcome, h.Why = s.projectOf(t.Source), string(t.State), t.Error
	h.loc = s.zone()
	r := outlineOf(t)
	switch t.State {
	case store.Waiting:
		h.Secret = r.Secret
	case store.Failed, store.NotDone, store.NeedsHuman:
		if in, err := s.isIn(t); err != nil {
			log.Printf("notifications: %v", err)
		} else if in {
			return h, false
		}
		h.URL = address.Task(t.ID)
		if h.Why == "" {
			h.Why = r.Why
		}
		if t.State != store.NeedsHuman {
			// Its report may still have the question the user answered before it failed.
			break
		}
		h.Kind = hNeedsHuman
		if d := r.Decision; d != nil && d.Recommended >= 1 && d.Recommended <= len(d.Options) {
			o := d.Options[d.Recommended-1]
			h.Recommended, h.Do = o.Label, o.Do
		}
	case store.Done:
		if unpublished(t) {
			h.Kind, h.URL = hFailed, address.Task(t.ID)
			return h, true
		}
		by, ok := s.reportOf(t)
		h.Detail = by
		return h, ok
	}
	return h, true
}

// reportOf is what a task wrote its report for, the name of the scheduled task or the guard that made it or else its own
// title, and false for one that wrote none, that the user had a scheduled task make by hand, or that investigates an error
// they asked about, whose question told them already.
func (s *Server) reportOf(t store.Task) (string, bool) {
	switch {
	case !t.ReportOnly:
		return "", false
	case t.Guard != "":
		if g, err := s.Store.GetGuard(t.Guard); err == nil {
			return g.Name, true
		}
		return titleLine(t.Text, 80), true
	case t.Schedule != "":
		if by, err := s.Store.ScheduledBy(t.ID); err != nil || by == store.ByHand {
			return "", false
		}
		if sc, err := s.Store.GetSchedule(t.Schedule); err == nil {
			return sc.Name, true
		}
		return titleLine(t.Text, 80), true
	case t.Investigates != nil:
		return "", false
	}
	return "«" + titleLine(t.Text, 80) + "»", true
}

// backlog finds the tasks that went back to manual and those that wait for the user's OK to start.
func (n *newsPass) backlog(since time.Time) {
	demoted, err := n.Store.DemotedSince(since)
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, t := range demoted {
		before := t.Demoted.After
		if b, err := n.Store.Glance(before); err == nil {
			before = titleLine(b.Text, 80)
		}
		// Recommended carries how the task it went after ended, which the notice says in the device's language.
		n.found(happening{Kind: hDemoted, Key: "demoted:" + t.ID + "@" + t.Demoted.At.UTC().Format(time.RFC3339), URL: address.Task(t.ID), Task: t.ID,
			Repo: repo.Name(t.Source), Project: n.projectOf(t.Source), Subject: titleLine(t.Text, 120), Detail: before, Recommended: string(t.Demoted.State)})
	}
	asking, err := n.Store.Asking()
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, t := range asking {
		// The guard that made one tells of it.
		if t.Created.Before(since.Truncate(time.Second)) || t.Guard != "" {
			continue
		}
		name := t.Schedule
		if sc, err := n.Store.GetSchedule(t.Schedule); err == nil {
			name = sc.Name
		}
		n.found(happening{Kind: hScheduled, Key: "scheduled:" + t.ID, URL: address.Task(t.ID), Task: t.ID,
			Repo: repo.Name(t.Source), Project: n.projectOf(t.Source), Subject: titleLine(t.Text, 120), Detail: name})
	}
}

func (n *newsPass) guards(since time.Time) {
	fired, err := n.Store.GuardNewsSince(since)
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, r := range fired {
		if h, ok := n.guardNews(r); ok {
			n.found(h)
		}
	}
}

func (n *newsPass) proposals(since time.Time) {
	props, err := n.Store.ProposedSince(since)
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, p := range props {
		if p.State == store.Pending && n.waitsForUser(p) {
			h := proposalNews(n.forUser(p))
			for _, it := range p.Items {
				if name := firstOf(it.Source, it.Repo); name != "" {
					h.Project = n.projectOf(name)
					break
				}
			}
			n.found(h)
		}
	}
}

const leakNews = "leak:"

// leaks finds the secrets kamar cut on their way elsewhere. An alert changes with each new try, so its key says which one
// it is, until the user takes it off: another try after that is news again.
func (n *newsPass) leaks() {
	alerts, err := n.Store.Alerts()
	if err != nil {
		log.Printf("notifications: %v", err)
		n.all = true
		return
	}
	for _, a := range alerts {
		if a.Kind != store.AlertSecretLeak {
			continue
		}
		h := happening{Kind: hLeak, Key: leakNews + a.Key, URL: address.Task(a.Ref), Task: a.Ref, Repo: repo.Name(a.Source), Project: n.projectOf(a.Source),
			Detail: strings.ReplaceAll(a.Why, " to ", " → ")}
		if a.Ref == "" {
			h.URL = address.Keys(a.Source)
		} else if t, err := n.Store.Glance(a.Ref); err == nil {
			h.Subject = titleLine(t.Text, 120)
		}
		n.stays[h.Key] = true
		n.found(h)
	}
	for key := range n.kept.Told {
		if strings.HasPrefix(key, leakNews) && !n.stays[key] {
			delete(n.kept.Told, key)
			n.changed = true
		}
	}
}

// rooms finds the computers whose disks have no room for new work, once each time, as the key of the alert says it. The key
// is kept while the alert is up, however long that is.
func (n *newsPass) rooms() {
	alerts, err := n.Store.Alerts()
	if err != nil {
		log.Printf("notifications: %v", err)
		n.all = true
		return
	}
	for _, a := range alerts {
		if a.Kind != store.AlertNoRoom || a.Disk == nil {
			continue
		}
		n.stays[a.Key] = true
		n.found(happening{Kind: hNoRoom, Key: a.Key, URL: address.Computers(), Computers: append([]string{store.MachineKey(a.Machine)}, a.Also...), Disk: a.Disk})
	}
}

// pullNews is the key of the notice of a pull request, told again only once the user had its task go on again: gone is
// how many times they did.
func pullNews(repo string, number, gone int) string {
	return "pull:" + strings.ToLower(pullKeyOf(repo, number)) + ":" + strconv.Itoa(gone)
}

// pulls finds the pull requests of kamar's tasks, and those that undo another, that wait for the user with nothing left
// for kamar to do on them.
func (n *newsPass) pulls() {
	if n.Config == nil || n.Tools == nil {
		return
	}
	if err := n.lookAtPulls(); err != nil {
		log.Printf("notifications: %v", err)
		n.all = true
	}
}

func (n *newsPass) lookAtPulls() error {
	pulls, err := n.Store.EveryOpenPull()
	if err != nil {
		return err
	}
	undo, err := n.Store.FlagsWith(watch.Undoing)
	if err != nil {
		return err
	}
	gone, err := n.Store.WentOnByUser()
	if err != nil {
		return err
	}
	cfg := n.Config.Get()
	repos := map[string]config.Repo{}
	var alone []string
	for _, rp := range cfg.Repos {
		name := strings.ToLower(n.Tools.RepoOf(n.ctx, rp.Source))
		if repos[name] = rp; rp.MergesSafe() {
			alone = append(alone, name)
		}
	}
	slices.Sort(alone)
	keyOf := func(p store.Pull) string { return pullNews(p.Repo, p.Pull.Number, gone[p.TaskID]) }
	var untold []store.Pull
	for _, p := range pulls {
		if p.TaskID == "" && undo[pullKeyOf(p.Repo, p.Pull.Number)] == "" {
			continue
		}
		n.stays[keyOf(p)] = true
		if _, ok := n.kept.Told[keyOf(p)]; !ok {
			untold = append(untold, p)
		}
	}
	yours := map[string]time.Time{}
	if len(untold) > 0 {
		b, err := n.prReads(n.ctx, "", prFilter{})
		if err != nil {
			return err
		}
		b.counting = true
		if err := b.know(untold); err != nil {
			return err
		}
		seen, err := n.Store.Visibilities()
		if err != nil {
			return err
		}
		for _, p := range b.left(untold) {
			name := strings.ToLower(p.Repo)
			rp, ours := repos[name]
			row, t := b.row(p)
			if !ours || groupOf(row, t) != groupYours {
				continue
			}
			key := keyOf(p)
			// What its repository merged on its own until now was there before it stopped, and a task that stopped short was
			// told with its pull request.
			if n.first || row.Stopped != "" || slices.Contains(n.kept.Alone, name) && !slices.Contains(alone, name) {
				n.fresh(key)
				continue
			}
			ended := p.Pull.Created
			if t != nil && t.Finished.After(ended) {
				ended = t.Finished
			}
			since, ok := n.news.yours[key]
			if !ok {
				if since = n.now; n.started {
					since = ended
				}
			}
			yours[key] = since
			left := watch.Left(n.Store, cfg, rp, p, t, seen[p.Repo], ended, n.now)
			if left != watch.LeftNothing && n.now.Sub(since) < pullLimit {
				continue
			}
			h := happening{Kind: hPull, Key: key, URL: address.Pull(p.Repo, p.Pull.Number), Repo: repo.Name(p.Repo), Project: rp.InProject(),
				Subject: fmt.Sprintf("#%d %s", p.Pull.Number, titleLine(p.Pull.Title, 120)), Task: p.TaskID, Pull: p.Pull.URL, Outcome: left}
			switch {
			case row.Red:
				h.Outcome = watch.LeftFix
			case left == watch.LeftNothing && (row.Stayed == watch.StayedConflicts || row.Stayed == watch.StayedStale):
				h.Outcome = watch.LeftConflict
			}
			deciding, err := n.decisions(cfg, p, &h)
			if err != nil {
				return err
			}
			if deciding {
				at, ok := n.news.yours[key+" decisions"]
				if !ok {
					at = n.now
				}
				if yours[key+" decisions"] = at; n.now.Sub(at) < decideTime {
					continue
				}
			}
			n.found(h)
		}
	}
	n.news.yours = yours
	if !slices.Equal(n.kept.Alone, alone) {
		n.kept.Alone, n.changed = alone, true
	}
	n.unreadPulls(gone)
	return nil
}

// decisions puts in h the open decisions of the brief of its pull request, and says whether kamar is about to answer
// some alone.
func (n *newsPass) decisions(cfg config.Config, p store.Pull, h *happening) (bool, error) {
	open, err := n.decisionsOf(n.ctx, []store.Pull{p}, false)
	if err != nil || len(open) == 0 {
		return false, err
	}
	qs := open[0].Questions
	ask := qs[0].Ask
	h.Count, h.Detail = len(qs), titleLine(ask.Question, 160)
	if ask.Recommended >= 1 && ask.Recommended <= len(ask.Options) {
		o := ask.Options[ask.Recommended-1]
		h.Recommended, h.Do, h.Instead = unmarked(o.Label), o.Do, qs[0].Decision.Instead
	}
	return cfg.PullDecisions.Decide() == config.DecideRecommended && slices.ContainsFunc(qs, func(q watch.Question) bool {
		return q.Answer == nil && q.Stuck == "" && q.Ask.Recommended != watch.OptionTalk
	}), nil
}

// unreadPulls finds the pull requests kamar opened and could not read from GitHub in pullLimit.
func (n *newsPass) unreadPulls(gone map[string]int) {
	for id, at := range n.news.unread {
		t, err := n.Store.Glance(id)
		name, _, ok := pullOn(t.PRURL)
		if err != nil || t.State != store.Done || !ok {
			delete(n.news.unread, id)
			continue
		}
		if _, err := n.Store.GetPull(name, t.PRNumber); err == nil {
			delete(n.news.unread, id)
			continue
		}
		if n.now.Sub(at) < pullLimit {
			continue
		}
		delete(n.news.unread, id)
		n.found(happening{Kind: hPull, Key: pullNews(name, t.PRNumber, gone[id]), URL: pullPath(t.PRURL), Repo: repo.Name(t.Source), Project: n.projectOf(t.Source),
			Subject: fmt.Sprintf("#%d %s", t.PRNumber, titleLine(t.Text, 120)), Task: id, Pull: t.PRURL, Outcome: watch.LeftChecks})
	}
}

// projectOf is the project of a repository of kamar's, given as its source or by its name, or its short name when kamar
// has it no more.
func (s *Server) projectOf(ref string) string {
	if ref == "" {
		return ""
	}
	if s.Config != nil {
		for _, rp := range s.Config.Get().Repos {
			if rp.Source == ref || strings.EqualFold(repo.Name(rp.Source), ref) || s.Tools != nil && strings.EqualFold(s.Tools.RepoOf(context.Background(), rp.Source), ref) {
				return rp.InProject()
			}
		}
	}
	return repo.Name(ref)
}

func (s *Server) zone() *time.Location {
	if s.Config == nil {
		return time.Local
	}
	return zoneOf(s.Config.Get())
}
