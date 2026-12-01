package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/push"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/upgrade"
)

// Key is a key kamar keeps in its config folder, such as its GitHub token: the file it lives in, and Who, which
// proves a key works by saying whose it is.
type Key struct {
	File func() (string, error)
	Who  func(ctx context.Context, key string) (string, error)
}

type keyView struct {
	State   string `json:"state"`
	Who     string `json:"who,omitempty"`
	Problem string `json:"problem,omitempty"`
}

type repoSetting struct {
	config.Repo
	Shown   string   `json:"shown"`
	Name    string   `json:"name"`
	GitHub  string   `json:"github,omitempty"`
	Local   bool     `json:"local"`
	Missing bool     `json:"missing,omitempty"`
	Branch  string   `json:"branch,omitempty"`
	Suggest []string `json:"suggest,omitempty"`
	// Visibility is "public" or "private" once kamar has read it from GitHub.
	Visibility string `json:"visibility,omitempty"`
	// Suggestion is what an agent proposed for its setup and gates, while it is not decided.
	Suggestion *suggestion `json:"suggestion,omitempty"`
	// Last is how each of its gates went, by name, the last time a task of the repository ran it.
	Last map[string]gateLast `json:"last,omitempty"`
	// ShipsOnMerge says each merge reaches production on its own, as release.on_merge says or by default.
	ShipsOnMerge bool `json:"ships_on_merge"`
}

type gateLast struct {
	OK    bool      `json:"ok"`
	Flaky bool      `json:"flaky,omitempty"`
	At    time.Time `json:"at"`
	Task  string    `json:"task"`
}

// automergeDefaults are the paths and the lines a repository's pull requests merged on their own keep to when its
// settings leave them out.
type automergeDefaults struct {
	Protected []string `json:"protected"`
	Lines     int      `json:"lines"`
}

type projectView struct {
	Name   string   `json:"name"`
	Author string   `json:"author"`
	Repos  []string `json:"repos"`
}

type settingsView struct {
	File     string             `json:"file"`
	Problem  string             `json:"problem,omitempty"`
	Projects []projectView      `json:"projects"`
	Repos    []repoSetting      `json:"repos"`
	Strange  config.Strange     `json:"strange"`
	Linear   config.Linear      `json:"linear"`
	Notify   notifyView         `json:"notify"`
	Keys     map[string]keyView `json:"keys"`
	// Machine is where new tasks run: "" for kamar's server, or one of the user's computers.
	Machine string `json:"machine"`
	// Learn says whether the agents of tasks say at the end what they learned, and LearnNotes how many notes at most.
	Learn      bool `json:"learn"`
	LearnNotes int  `json:"learn_notes"`
	// ReviewNotes says whether a reviewer judges what tasks learned, and kamar keeps on its own the notes it approves.
	ReviewNotes bool `json:"review_notes"`
	// CIFix says whether a task's agent fixes its pull request's failing CI on its own.
	CIFix bool `json:"ci_fix"`
	// Brain is how kamar keeps the brain true: on its own unless off, with at most so many fixes a day.
	Brain brainUpkeepView `json:"brain"`
	// Update is the version that runs, and how kamar's updates of itself went.
	Update *upgrade.Status `json:"update,omitempty"`
	// AutoMerge is what a repository's automerge keeps to when it says nothing else.
	AutoMerge automergeDefaults `json:"automerge"`
	// Deps are the dependency files a repository's ready worktree runs its setup again for, when it says none.
	Deps []string `json:"deps"`
	// ReadyEvery is how often, in minutes, a free computer brings up to date the worktrees it keeps ready.
	ReadyEvery int `json:"ready_every"`
	// Chat is how the conversations with Claude Code run, as they run now, defaults filled in.
	Chat chatView `json:"chat"`
	// OOMScore is the oom_score_adj of the agents and conversations kamar serve starts.
	OOMScore int `json:"oom_score_adj"`
	// FoldLines is how many lines a file's diff may have before the web folds it, 0 for no limit.
	FoldLines int `json:"fold_lines"`
	// Generated are the globs of the files the web closes by default.
	Generated []string `json:"generated"`
	// Live is how the Changes of a running task follow its worktree, as it runs now, defaults filled in.
	Live liveView `json:"live_changes"`
	// PromptNotes is how many notes each message of the user brings to a Claude Code session, defaults filled in.
	PromptNotes promptNotesView `json:"prompt_notes"`
	// NoteUse is how Trust measures whether the notes of the brain serve, defaults filled in.
	NoteUse config.NoteUse `json:"note_use"`
	// Librarian is how the librarian keeps the brain each day, defaults filled in.
	Librarian librarianSettings `json:"librarian"`
	// InboxReview is how the review of the inbox puts alike things together, defaults filled in.
	InboxReview config.InboxReview `json:"inbox_review"`
	// PullDecisions is which decisions of pull requests kamar asks about, of all the kinds there are.
	PullDecisions pullDecisionsView `json:"pull_decisions"`
	// Autostart is whether the factory works alone, which tasks it starts on its own and where while their computer is off.
	Autostart config.Autostart `json:"autostart"`
	// ErrorTrackers are where the guards of new errors read them, with the kinds of tracker kamar reads.
	ErrorTrackers []config.ErrorTracker `json:"error_trackers"`
	TrackerKinds  []string              `json:"tracker_kinds"`
}

// pullDecisionsView is whether kamar asks about the decisions of pull requests, and of which kinds, of All.
type pullDecisionsView struct {
	On    bool     `json:"on"`
	Kinds []string `json:"kinds"`
	All   []string `json:"all,omitempty"`
}

// liveView is how often, in seconds, the worktree of a running task is read for its Changes, and the most megabytes
// of diffs they carry; none when off.
type liveView struct {
	On    bool `json:"on"`
	Every int  `json:"every"`
	MaxMB int  `json:"max_mb"`
}

// promptNotesView is how many notes of the brain a message of the user brings at most, and from what score; none
// when off.
type promptNotesView struct {
	On        bool    `json:"on"`
	Max       int     `json:"max"`
	MinScore  float64 `json:"min_score"`
	BestShare float64 `json:"best_share"`
}

type chatView struct {
	ServerSlots int      `json:"server_slots"`
	Permission  string   `json:"permission"`
	Idle        string   `json:"idle"`
	AttachMB    int      `json:"attach_mb"`
	Dictation   *bool    `json:"dictation"`
	Modes       []string `json:"modes"`
}

// librarianSettings is how the librarian keeps the brain each day, defaults filled in.
type librarianSettings struct {
	On          bool   `json:"on"`
	At          string `json:"at"`
	NotesPerDay int    `json:"notes_per_day"`
	IdleWeeks   int    `json:"idle_weeks"`
}

type brainUpkeepView struct {
	On          bool `json:"on"`
	FixesPerDay int  `json:"fixes_per_day"`
	IndexKB     int  `json:"index_kb"`
	MostRead    int  `json:"most_read"`
}

type notifyView struct {
	config.Notify
	Kinds          []string `json:"kinds"`
	DefaultContact string   `json:"default_contact"`
	Ready          bool     `json:"ready"`
	// Release is when kamar tells about the next releases, defaults filled in.
	Release releaseNotifyView `json:"release"`
}

// releaseNotifyView is when kamar tells about the next releases: on Day at At each week, none when Day is off, and
// past Pulls pull requests or Days days, never when 0.
type releaseNotifyView struct {
	Day   string `json:"day"`
	At    string `json:"at"`
	Pulls int    `json:"pulls"`
	Days  int    `json:"days"`
}

func releaseNotifyOf(r config.ReleaseNotify) releaseNotifyView {
	v := releaseNotifyView{Day: config.ReleaseWeeklyOff, At: config.DefaultReleaseAt, Pulls: r.PullsOver(), Days: r.DaysOver()}
	if w, on := r.Weekly(); on {
		v.Day, v.At = w.Days[0], w.At
	} else if r.At != "" {
		v.At = r.At
	}
	return v
}

// notifyIn is what the apps send of the notifications; a release left out keeps the one kamar.yaml has.
type notifyIn struct {
	config.Notify
	Release *config.ReleaseNotify `json:"release"`
}

// whoCache keeps whose each key is for a while, so that opening the settings does not ask GitHub and Linear each time.
type whoCache struct {
	mu   sync.Mutex
	seen map[string]whoSeen
}

type whoSeen struct {
	stamp string
	at    time.Time
	who   string
	err   error
}

func (s *Server) settingsNow(ctx context.Context) settingsView {
	c := s.Config.Get()
	v := settingsView{File: shown(s.Config.Path()), Repos: make([]repoSetting, len(c.Repos)), Strange: c.Strange, Machine: c.Machine, Learn: c.Learns(), LearnNotes: c.LearnsNotes(), ReviewNotes: c.ReviewsNotes(), CIFix: c.FixesCI(),
		Brain:  brainUpkeepView{On: !c.Brain.Off, FixesPerDay: max(c.Brain.FixesPerDay, 0), IndexKB: c.Brain.IndexBytes() >> 10, MostRead: c.Brain.MostReadNotes()},
		Linear: c.Linear, Keys: map[string]keyView{}, AutoMerge: automergeDefaults{Protected: config.DefaultProtected, Lines: config.DefaultAutoMergeLines},
		Deps: config.DefaultDeps, ReadyEvery: int(c.ReadyInterval() / time.Minute),
		Notify: notifyView{Notify: c.Notify, Kinds: config.NotifyKinds, DefaultContact: push.DefaultContact, Ready: s.PushKeys != nil,
			Release: releaseNotifyOf(c.Notify.Release)},
		Chat: chatView{ServerSlots: c.Chat.Slots(), Permission: c.Chat.Mode(), Idle: c.Chat.Quiet().String(), AttachMB: c.Chat.AttachLimit() >> 20,
			Dictation: new(c.Chat.Dictates()), Modes: config.PermissionModes},
		OOMScore: c.OOMScoreAdj(), FoldLines: c.Diff.Folds(), Generated: c.Diff.Closed(),
		PromptNotes: promptNotesView{On: !c.PromptNotes.Off, Max: config.PromptNotes{Max: c.PromptNotes.Max}.Most(), MinScore: c.PromptNotes.Score(),
			BestShare: c.PromptNotes.Share()},
		NoteUse: config.NoteUse{UnusedWeeks: c.NoteUse.Weeks(), RepeatScore: c.NoteUse.Score(), HalfLifeWeeks: c.NoteUse.HalfLife(),
			SearchWeight: config.NoteUse{SearchWeight: c.NoteUse.SearchWeight}.Weight(), SearchOff: c.NoteUse.SearchOff, IgnoredAfter: c.NoteUse.Ignored()},
		Live:        liveView{On: !c.Live.Off, Every: int(config.LiveChanges{Every: c.Live.Every}.Interval() / time.Second), MaxMB: c.Live.Limit() >> 20},
		Librarian:   librarianSettings{On: !c.Librarian.Off, At: c.Librarian.Time(), NotesPerDay: c.Librarian.Notes(), IdleWeeks: c.Librarian.Idle()},
		InboxReview: c.Review.Filled(), Autostart: c.Autostart, ErrorTrackers: slices.Clone(c.Errors), TrackerKinds: config.TrackerKinds,
		PullDecisions: pullDecisionsView{On: !c.PullDecisions.Off, Kinds: config.PullDecisions{Kinds: c.PullDecisions.Kinds}.Asked(), All: config.DecisionKinds}}
	if v.Notify.Off == nil {
		v.Notify.Off = []string{}
	}
	if v.ErrorTrackers == nil {
		v.ErrorTrackers = []config.ErrorTracker{}
	}
	v.Projects = []projectView{}
	for _, name := range c.ProjectNames() {
		pv := projectView{Name: name, Author: c.ProjectNamed(name).Author, Repos: []string{}}
		for _, r := range c.ReposOf(name) {
			pv.Repos = append(pv.Repos, repo.Name(r.Source))
		}
		v.Projects = append(v.Projects, pv)
	}
	if err := s.Config.Err(); err != nil {
		v.Problem = err.Error()
	}
	if s.Update != nil {
		u := s.Update()
		v.Update = &u
	}
	seen, _ := s.Store.Visibilities()
	last := s.gatesLast()
	var wg sync.WaitGroup
	for i, r := range c.Repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v.Repos[i] = describe(ctx, r, s.Data)
			v.Repos[i].Visibility = seen[v.Repos[i].GitHub]
			v.Repos[i].Last = last[r.Source]
			v.Repos[i].ShipsOnMerge = c.ShipsOnMerge(r, v.Repos[i].GitHub)
			if sg, ok := s.suggestionOf(r.Source); ok && (sg.State == "ready" || sg.State == "detecting" || sg.State == "failed") {
				v.Repos[i].Suggestion = &sg
			}
		}()
	}
	var mu sync.Mutex
	for name, k := range s.allKeys() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			kv := s.keyNow(ctx, name, k)
			mu.Lock()
			v.Keys[name] = kv
			mu.Unlock()
		}()
	}
	wg.Wait()
	return v
}

// gatesLast is how each gate of each repository went the last time one of its recent tasks ran it, by source and
// gate name.
func (s *Server) gatesLast() map[string]map[string]gateLast {
	out := map[string]map[string]gateLast{}
	tasks, err := s.Store.List(200)
	if err != nil {
		return out
	}
	for _, t := range tasks {
		if len(t.Report) == 0 {
			continue
		}
		var rep struct {
			Rounds []struct {
				Gates []struct {
					Gate    struct{ Name string }
					OK      bool
					Flaky   bool
					Skipped string
				}
			}
		}
		if json.Unmarshal(t.Report, &rep) != nil {
			continue
		}
		at := t.Finished
		if at.IsZero() {
			at = t.Started
		}
		for i := len(rep.Rounds) - 1; i >= 0; i-- {
			if len(rep.Rounds[i].Gates) == 0 {
				continue
			}
			for _, g := range rep.Rounds[i].Gates {
				if g.Skipped != "" {
					// A gate the change did not touch says nothing of how it goes: an older task may.
					continue
				}
				byName := out[t.Source]
				if byName == nil {
					byName = map[string]gateLast{}
					out[t.Source] = byName
				}
				if _, ok := byName[g.Gate.Name]; !ok {
					byName[g.Gate.Name] = gateLast{OK: g.OK, Flaky: g.Flaky, At: at, Task: t.ID}
				}
			}
			break
		}
	}
	return out
}

// describe says what kamar knows of a repository for its settings: where it is, its default branch and the checks
// its files suggest, read from its checkout or, for one on GitHub, from kamar's clone once kamar has made it.
func describe(ctx context.Context, r config.Repo, data string) repoSetting {
	rs := repoSetting{Repo: r, Shown: shown(r.Source), Name: repo.Name(r.Source)}
	rs.Project = r.InProject()
	if rs.Gates == nil {
		rs.Gates = []string{}
	}
	dir := r.Source
	if gr, ok := github.ParseRemote(r.Source); ok {
		rs.GitHub, rs.Shown = gr.String(), gr.String()
		if dir = repo.CloneDir(data, r.Source); data == "" || !repo.IsCheckout(dir) {
			return rs
		}
	} else if !repo.IsCheckout(r.Source) {
		rs.Missing = filepath.IsAbs(r.Source)
		return rs
	} else {
		rs.Local = true
		if gr, ok := github.ParseRemote(repo.Origin(r.Source)); ok {
			rs.GitHub = gr.String()
		}
	}
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rs.Branch = repo.DefaultBranchOf(c, dir)
	have := gates.Parse(r.Gates)
	for _, g := range repo.Gates(dir) {
		// A gate the user gave paths to is still the one suggested.
		s := gates.Parse([]string{g})[0]
		if !slices.ContainsFunc(have, func(h gates.Gate) bool { return h.Name == s.Name && h.Command == s.Command }) {
			rs.Suggest = append(rs.Suggest, g)
		}
	}
	return rs
}

// shown writes a path in the home folder from ~/.
func shown(path string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
			return "~/" + filepath.ToSlash(rest)
		}
	}
	return path
}

func (s *Server) keyNow(ctx context.Context, name string, k Key) keyView {
	path, err := k.File()
	if err != nil {
		return keyView{State: "broken", Problem: err.Error()}
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return keyView{State: "missing"}
	case err != nil:
		return keyView{State: "broken", Problem: err.Error()}
	case info.Mode().Perm()&0o077 != 0:
		return keyView{State: "open", Problem: fmt.Sprintf("%s can be read by others: chmod 600 %s", shown(path), shown(path))}
	}
	key, err := config.ReadSecret(path, "")
	if err != nil {
		return keyView{State: "broken", Problem: err.Error()}
	}
	stamp := info.ModTime().String() + fmt.Sprint(info.Size())
	s.whos.mu.Lock()
	seen, ok := s.whos.seen[name]
	s.whos.mu.Unlock()
	if !ok || seen.stamp != stamp || time.Since(seen.at) > 10*time.Minute {
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		who, err := k.Who(c, key)
		cancel()
		seen = whoSeen{stamp: stamp, at: time.Now(), who: who, err: err}
		if ctx.Err() == nil {
			s.whos.mu.Lock()
			if s.whos.seen == nil {
				s.whos.seen = map[string]whoSeen{}
			}
			s.whos.seen[name] = seen
			s.whos.mu.Unlock()
		}
	}
	if seen.err != nil {
		return keyView{State: "broken", Problem: seen.err.Error()}
	}
	return keyView{State: "saved", Who: seen.who}
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, s.settingsNow(r.Context()))
}

// changeSettings applies a change to the config, tells every app, and answers with the settings as they are now.
func (s *Server) changeSettings(w http.ResponseWriter, r *http.Request, change func(*config.Config) error) {
	if err := s.Config.Update(change); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.settingsNow(r.Context()))
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Strange *config.Strange        `json:"strange"`
		Linear  *config.Linear         `json:"linear"`
		Notify  *notifyIn              `json:"notify"`
		Machine *string                `json:"machine"`
		Learn   *bool                  `json:"learn"`
		LearnN  *int                   `json:"learn_notes"`
		Review  *bool                  `json:"review_notes"`
		CIFix   *bool                  `json:"ci_fix"`
		Brain   *brainUpkeepView       `json:"brain"`
		Chat    *chatView              `json:"chat"`
		OOM     *int                   `json:"oom_score_adj"`
		Fold    *int                   `json:"fold_lines"`
		Gen     *[]string              `json:"generated"`
		Live    *liveView              `json:"live_changes"`
		Prompt  *promptNotesView       `json:"prompt_notes"`
		Use     *config.NoteUse        `json:"note_use"`
		Library *librarianSettings     `json:"librarian"`
		Ready   *int                   `json:"ready_every"`
		Decide  *pullDecisionsView     `json:"pull_decisions"`
		Inbox   *config.InboxReview    `json:"inbox_review"`
		Alone   *config.Autostart      `json:"autostart"`
		Errors  *[]config.ErrorTracker `json:"error_trackers"`
		Update  *struct {
			MaxHold     *string `json:"max_hold"`
			MachineHold *string `json:"machine_hold"`
		} `json:"update"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Machine != nil {
		m, err := s.Tools.Machine(*in.Machine)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		in.Machine = &m
	}
	if a := in.Alone; a != nil && a.Fallback != "" && a.Fallback != config.FallbackServer {
		m, err := s.Tools.Machine(a.Fallback)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		if a.Fallback = m; m == "" {
			a.Fallback = config.FallbackServer
		}
	}
	if in.Strange != nil {
		in.Strange.Language = clip(strings.TrimSpace(in.Strange.Language), 40)
		in.Strange.Zone = strings.TrimSpace(in.Strange.Zone)
		if _, err := time.LoadLocation(in.Strange.Zone); err != nil {
			fail(w, http.StatusBadRequest, fmt.Errorf("%q is not a time zone, such as Europe/Madrid", in.Strange.Zone))
			return
		}
	}
	if in.Chat != nil {
		if in.Chat.Permission != "" && !slices.Contains(config.PermissionModes, in.Chat.Permission) {
			fail(w, http.StatusBadRequest, fmt.Errorf("%q is no permission mode: say one of %s", in.Chat.Permission, strings.Join(config.PermissionModes, ", ")))
			return
		}
		if d, err := time.ParseDuration(in.Chat.Idle); in.Chat.Idle != "" && (err != nil || d < time.Minute) {
			fail(w, http.StatusBadRequest, fmt.Errorf("%q is no time of a minute or more, such as 30m", in.Chat.Idle))
			return
		}
		if in.Chat.AttachMB < 0 || in.Chat.AttachMB > config.MaxChatAttachMB {
			fail(w, http.StatusBadRequest, fmt.Errorf("a message carries 1 to %d MB of files", config.MaxChatAttachMB))
			return
		}
	}
	if l := in.Live; l != nil && (time.Duration(l.Every)*time.Second < config.MinLiveEvery || time.Duration(l.Every)*time.Second > config.MaxLiveEvery || l.MaxMB < 1 || l.MaxMB > config.MaxLiveMB) {
		fail(w, http.StatusBadRequest, fmt.Errorf("live changes go every %d to %d seconds, with 1 to %d MB of diffs",
			int(config.MinLiveEvery/time.Second), int(config.MaxLiveEvery/time.Second), config.MaxLiveMB))
		return
	}
	if p := in.Prompt; p != nil && (p.Max < 1 || p.Max > config.MaxPromptNotes || p.MinScore < config.MinPromptScore || p.MinScore > config.MaxPromptScore ||
		p.BestShare != 0 && (p.BestShare < config.MinPromptShare || p.BestShare > config.MaxPromptShare)) {
		fail(w, http.StatusBadRequest, fmt.Errorf("a message brings 1 to %d notes, from a score of %d to %d and %g to %g of the best one's",
			config.MaxPromptNotes, config.MinPromptScore, config.MaxPromptScore, float64(config.MinPromptShare), float64(config.MaxPromptShare)))
		return
	}
	if u := in.Use; u != nil && (u.UnusedWeeks < 1 || u.UnusedWeeks > config.MaxUnusedWeeks || u.RepeatScore < 0 || u.RepeatScore > config.MaxRepeatScore ||
		u.HalfLifeWeeks < 0 || u.HalfLifeWeeks > config.MaxHalfLifeWeeks || u.IgnoredAfter < 0 || u.IgnoredAfter > config.MaxIgnoredAfter ||
		u.SearchWeight != 0 && (u.SearchWeight < config.MinSearchWeight || u.SearchWeight > config.MaxSearchWeight)) {
		fail(w, http.StatusBadRequest, fmt.Errorf("a note is unused after 1 to %d weeks, a finding repeats it from a score of %d to %d, "+
			"its marks weigh half after 1 to %d weeks, the search moves it by %g to %g of its score, and it is ignored after 1 to %d tasks",
			config.MaxUnusedWeeks, config.MinRepeatScore, config.MaxRepeatScore, config.MaxHalfLifeWeeks, config.MinSearchWeight,
			config.MaxSearchWeight, config.MaxIgnoredAfter))
		return
	}
	if n := in.Ready; n != nil && (time.Duration(*n)*time.Minute < config.MinReadyEvery || time.Duration(*n)*time.Minute > config.MaxReadyEvery) {
		fail(w, http.StatusBadRequest, fmt.Errorf("worktrees kept ready are looked at every %d to %d minutes",
			int(config.MinReadyEvery/time.Minute), int(config.MaxReadyEvery/time.Minute)))
		return
	}
	if rv := in.Inbox; rv != nil && (rv.Batch < 2 || rv.Batch > config.MaxReviewBatch || rv.Small < 1 || rv.Small > config.MaxReviewSmall || rv.Max < 1 || rv.Max > config.MaxReviewMax || rv.Notices < 1 || rv.Notices > config.MaxReviewNotes) {
		fail(w, http.StatusBadRequest, fmt.Errorf("the inbox review puts 2 to %d things in a batch, of pull requests of 1 to %d lines, reads 1 to %d things and sums up 1 to %d notices",
			config.MaxReviewBatch, config.MaxReviewSmall, config.MaxReviewMax, config.MaxReviewNotes))
		return
	}
	if d := in.Decide; d != nil {
		for _, k := range d.Kinds {
			if !slices.Contains(config.DecisionKinds, k) {
				fail(w, http.StatusBadRequest, fmt.Errorf("%q is no kind of decision: say %s", k, strings.Join(config.DecisionKinds, ", ")))
				return
			}
		}
		if d.On && len(d.Kinds) == 0 {
			fail(w, http.StatusBadRequest, errors.New("say at least one kind of decision to ask about, or turn it off"))
			return
		}
	}
	if u := in.Update; u != nil {
		for _, hold := range []*string{u.MaxHold, u.MachineHold} {
			if hold == nil {
				continue
			}
			*hold = strings.TrimSpace(*hold)
			if d, err := time.ParseDuration(*hold); *hold != "" && (err != nil || d < 0 || d > 24*time.Hour) {
				fail(w, http.StatusBadRequest, fmt.Errorf("%q is no time from 0 to 24h, such as 15m", *hold))
				return
			}
		}
	}
	if in.OOM != nil && (*in.OOM < 0 || *in.OOM > 1000) {
		fail(w, http.StatusBadRequest, errors.New("oom_score_adj goes from 0, for none, to 1000"))
		return
	}
	if in.LearnN != nil && (*in.LearnN < 0 || *in.LearnN > config.MaxLearnNotes) {
		fail(w, http.StatusBadRequest, fmt.Errorf("learn_notes goes from 1 to %d, or 0 for the default", config.MaxLearnNotes))
		return
	}
	if in.Fold != nil && (*in.Fold < 0 || *in.Fold > 100000) {
		fail(w, http.StatusBadRequest, errors.New("fold_lines goes from 0, for no limit, to 100000"))
		return
	}
	var gen []string
	if in.Gen != nil {
		for _, g := range *in.Gen {
			if g = strings.TrimSpace(g); g != "" {
				gen = append(gen, clip(g, 200))
			}
		}
		if len(gen) > 200 {
			fail(w, http.StatusBadRequest, errors.New("generated takes up to 200 globs"))
			return
		}
		if slices.Equal(gen, config.DefaultGenerated) {
			gen = nil
		}
	}
	if l := in.Library; l != nil {
		l.At = strings.TrimSpace(l.At)
		if _, err := time.Parse("15:04", l.At); l.At != "" && err != nil {
			fail(w, http.StatusBadRequest, fmt.Errorf("the librarian's time %q: write a time of day as 04:00", l.At))
			return
		}
		if l.NotesPerDay < 0 || l.NotesPerDay > config.MaxLibrarianNotes {
			fail(w, http.StatusBadRequest, fmt.Errorf("the librarian looks at 1 to %d notes a day, or 0 for the default", config.MaxLibrarianNotes))
			return
		}
		if l.IdleWeeks != 0 && (l.IdleWeeks < config.MinIdleWeeks || l.IdleWeeks > config.MaxIdleWeeks) {
			fail(w, http.StatusBadRequest, fmt.Errorf("the librarian archives after %d to %d weeks unused, or 0 for the default", config.MinIdleWeeks, config.MaxIdleWeeks))
			return
		}
	}
	if b := in.Brain; b != nil && b.IndexKB != 0 && (b.IndexKB < config.MinIndexKB || b.IndexKB > config.MaxIndexKB) {
		fail(w, http.StatusBadRequest, fmt.Errorf("each shelf's index takes %d to %d KB", config.MinIndexKB, config.MaxIndexKB))
		return
	}
	if b := in.Brain; b != nil && (b.MostRead < 0 || b.MostRead > config.MaxMostRead) {
		fail(w, http.StatusBadRequest, fmt.Errorf("each shelf's index lists 1 to %d of the notes read most, or 0 for the default", config.MaxMostRead))
		return
	}
	indexWas := s.Config.Get().Brain.IndexBytes()
	s.changeSettings(w, r, func(c *config.Config) error {
		if in.Gen != nil {
			c.Diff.Generated = gen
		}
		if in.Fold != nil {
			c.Diff.FoldLines = *in.Fold
			switch *in.Fold {
			case 0:
				c.Diff.FoldLines = -1
			case config.DefaultFoldLines:
				c.Diff.FoldLines = 0
			}
		}
		if in.Chat != nil {
			was := c.Chat
			slots := in.Chat.ServerSlots
			if slots == 0 {
				slots = -1
			}
			if slots == config.DefaultChatSlots {
				slots = 0
			}
			c.Chat = config.Chat{ServerSlots: min(slots, 32), Permission: in.Chat.Permission, Idle: strings.TrimSpace(in.Chat.Idle)}
			switch in.Chat.AttachMB {
			case 0:
				c.Chat.AttachMB = was.AttachMB
			case config.DefaultChatAttachMB:
			default:
				c.Chat.AttachMB = in.Chat.AttachMB
			}
			switch {
			case in.Chat.Dictation == nil:
				c.Chat.Dictation = was.Dictation
			case !*in.Chat.Dictation:
				c.Chat.Dictation = in.Chat.Dictation
			}
		}
		if u := in.Update; u != nil && u.MaxHold != nil {
			c.Update.MaxHold = *u.MaxHold
			if d, err := time.ParseDuration(*u.MaxHold); err == nil && d == config.DefaultUpdateHold {
				c.Update.MaxHold = ""
			}
		}
		if u := in.Update; u != nil && u.MachineHold != nil {
			c.Update.MachineHold = *u.MachineHold
			if d, err := time.ParseDuration(*u.MachineHold); err == nil && d == config.DefaultMachineHold {
				c.Update.MachineHold = ""
			}
		}
		if in.OOM != nil {
			c.OOMScore = in.OOM
			if *in.OOM == config.DefaultOOMScore {
				c.OOMScore = nil
			}
		}
		if rv := in.Inbox; rv != nil {
			def := config.InboxReview{}.Filled()
			c.Review = config.InboxReview{}
			if rv.Batch != def.Batch {
				c.Review.Batch = rv.Batch
			}
			if rv.Small != def.Small {
				c.Review.Small = rv.Small
			}
			if rv.Max != def.Max {
				c.Review.Max = rv.Max
			}
			if rv.Notices != def.Notices {
				c.Review.Notices = rv.Notices
			}
		}
		if n := in.Ready; n != nil {
			c.ReadyEvery = ""
			if every := time.Duration(*n) * time.Minute; every != config.DefaultReadyEvery {
				c.ReadyEvery = fmt.Sprintf("%dm", *n)
			}
		}
		if l := in.Live; l != nil {
			c.Live = config.LiveChanges{Off: !l.On}
			if every := time.Duration(l.Every) * time.Second; every != config.DefaultLiveEvery {
				c.Live.Every = every.String()
			}
			if l.MaxMB != config.DefaultLiveMB {
				c.Live.MaxMB = l.MaxMB
			}
		}
		if p := in.Prompt; p != nil {
			c.PromptNotes = config.PromptNotes{Off: !p.On}
			if p.Max != config.DefaultPromptNotes {
				c.PromptNotes.Max = p.Max
			}
			if p.MinScore != config.DefaultPromptScore {
				c.PromptNotes.MinScore = p.MinScore
			}
			if p.BestShare != 0 && p.BestShare != config.DefaultPromptShare {
				c.PromptNotes.BestShare = p.BestShare
			}
		}
		if u := in.Use; u != nil {
			c.NoteUse = config.NoteUse{}
			if u.UnusedWeeks != config.DefaultUnusedWeeks {
				c.NoteUse.UnusedWeeks = u.UnusedWeeks
			}
			if u.RepeatScore >= config.MinRepeatScore && u.RepeatScore != config.DefaultRepeatScore {
				c.NoteUse.RepeatScore = u.RepeatScore
			}
			if u.HalfLifeWeeks != config.DefaultHalfLifeWeeks {
				c.NoteUse.HalfLifeWeeks = u.HalfLifeWeeks
			}
			if u.SearchWeight != config.DefaultSearchWeight {
				c.NoteUse.SearchWeight = u.SearchWeight
			}
			if u.IgnoredAfter != config.DefaultIgnoredAfter {
				c.NoteUse.IgnoredAfter = u.IgnoredAfter
			}
			c.NoteUse.SearchOff = u.SearchOff
		}
		if l := in.Library; l != nil {
			c.Librarian = config.Librarian{Off: !l.On}
			if l.At != config.DefaultLibrarianAt {
				c.Librarian.At = l.At
			}
			if l.NotesPerDay != config.DefaultLibrarianNotes {
				c.Librarian.NotesPerDay = l.NotesPerDay
			}
			if l.IdleWeeks != config.DefaultIdleWeeks {
				c.Librarian.IdleWeeks = l.IdleWeeks
			}
		}
		if d := in.Decide; d != nil {
			c.PullDecisions = config.PullDecisions{Off: !d.On}
			if kinds := slices.Compact(slices.Sorted(slices.Values(d.Kinds))); len(kinds) > 0 && !slices.Equal(kinds, slices.Sorted(slices.Values(config.DefaultDecisionKinds))) {
				c.PullDecisions.Kinds = kinds
			}
		}
		if in.Alone != nil {
			c.Autostart = *in.Alone
		}
		if in.Errors != nil {
			c.Errors = nil
			for _, e := range *in.Errors {
				e.Name, e.URL, e.Token = strings.TrimSpace(e.Name), strings.TrimRight(strings.TrimSpace(e.URL), "/"), strings.TrimSpace(e.Token)
				e.Project, e.Environment, e.Query, e.Every = strings.TrimSpace(e.Project), strings.TrimSpace(e.Environment), strings.TrimSpace(e.Query), strings.TrimSpace(e.Every)
				if e.Kind == config.TrackerSentry {
					e.Kind = ""
				}
				c.Errors = append(c.Errors, e)
			}
		}
		if in.Strange != nil {
			c.Strange = *in.Strange
		}
		if in.Linear != nil {
			c.Linear = config.Linear{Label: strings.TrimSpace(in.Linear.Label), Every: strings.TrimSpace(in.Linear.Every)}
		}
		if in.Notify != nil {
			release := c.Notify.Release
			// The next release's notices change only when they come, as from an app older than them.
			if in.Notify.Release != nil {
				release = config.ReleaseNotify{Day: strings.TrimSpace(in.Notify.Release.Day), At: strings.TrimSpace(in.Notify.Release.At)}
				if p := in.Notify.Release.Pulls; p != nil && *p != config.DefaultReleasePulls {
					release.Pulls = p
				}
				if d := in.Notify.Release.Days; d != nil && *d != config.DefaultReleaseDays {
					release.Days = d
				}
				if release.Day == config.DefaultReleaseDay {
					release.Day = ""
				}
				if release.At == config.DefaultReleaseAt {
					release.At = ""
				}
			}
			c.Notify = config.Notify{Off: in.Notify.Off, Contact: strings.TrimSpace(in.Notify.Contact), Summary: strings.TrimSpace(in.Notify.Summary),
				Release: release}
		}
		if in.Machine != nil {
			c.Machine = *in.Machine
		}
		if in.Learn != nil {
			c.Learn = nil
			if !*in.Learn {
				c.Learn = in.Learn
			}
		}
		if in.LearnN != nil {
			c.LearnNotes = 0
			if *in.LearnN != 0 && *in.LearnN != config.DefaultLearnNotes {
				c.LearnNotes = *in.LearnN
			}
		}
		if in.Review != nil {
			c.ReviewNotes = nil
			if !*in.Review {
				c.ReviewNotes = in.Review
			}
		}
		if in.CIFix != nil {
			c.CIFix = nil
			if !*in.CIFix {
				c.CIFix = in.CIFix
			}
		}
		if in.Brain != nil {
			kb := c.Brain.IndexKB
			switch {
			case in.Brain.IndexKB == config.DefaultIndexKB:
				kb = 0
			case in.Brain.IndexKB > 0:
				kb = in.Brain.IndexKB
			}
			most := c.Brain.MostRead
			switch {
			case in.Brain.MostRead == config.DefaultMostRead:
				most = 0
			case in.Brain.MostRead > 0:
				most = in.Brain.MostRead
			}
			c.Brain = config.BrainUpkeep{Off: !in.Brain.On, FixesPerDay: min(max(in.Brain.FixesPerDay, 0), 50), IndexKB: kb, MostRead: most}
		}
		return nil
	})
	if size := s.Config.Get().Brain.IndexBytes(); size != indexWas {
		if _, err := s.brain().Reindex(writer(r), size); err != nil {
			log.Printf("writing the shelves' indexes again: %v", err)
		}
	}
}

type foundView struct {
	Source  string     `json:"source"`
	Shown   string     `json:"shown"`
	Name    string     `json:"name"`
	Kind    string     `json:"kind"`
	GitHub  string     `json:"github,omitempty"`
	Private bool       `json:"private,omitempty"`
	About   string     `json:"about,omitempty"`
	Last    *time.Time `json:"last,omitempty"`
	Added   bool       `json:"added"`
}

// found lists what the user may add as repositories: the git checkouts in the home folder of the machine kamar runs
// on, and the repositories on GitHub its token reaches that are not checked out there, such as on a server.
func (s *Server) found(w http.ResponseWriter, r *http.Request) {
	home, err := os.UserHomeDir()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	added, onGitHub := map[string]bool{}, map[string]bool{}
	for _, rp := range s.Config.Get().Repos {
		added[rp.Source] = true
		if gr, ok := github.ParseRemote(rp.Source); ok {
			onGitHub[gr.String()] = true
		} else if gr, ok := github.ParseRemote(repo.Origin(rp.Source)); ok {
			onGitHub[gr.String()] = true
		}
	}
	out := []foundView{}
	checkedOut := map[string]bool{}
	for _, f := range repo.Find(ctx, home, 3) {
		v := foundView{Source: f.Path, Shown: shown(f.Path), Name: filepath.Base(f.Path), Kind: "folder", Added: added[f.Path]}
		if gr, ok := github.ParseRemote(f.Origin); ok {
			v.GitHub = gr.String()
			checkedOut[v.GitHub] = true
		}
		if !f.Last.IsZero() {
			last := f.Last
			v.Last = &last
		}
		out = append(out, v)
	}
	gh := map[string]string{"state": "none"}
	listedOnce := map[string]bool{}
	for _, token := range s.githubTokens() {
		listed, err := github.Client{Token: token, API: s.GitHubAPI}.Repos(ctx, 300)
		if err != nil {
			if gh["state"] != "ok" {
				gh = map[string]string{"state": "error", "problem": err.Error()}
			}
		} else {
			gh = map[string]string{"state": "ok"}
		}
		for _, l := range listed {
			name := l.Repo.String()
			if checkedOut[name] || listedOnce[name] {
				continue
			}
			listedOnce[name] = true
			pushed := l.Pushed
			out = append(out, foundView{Source: l.Repo.CloneURL(), Shown: name, Name: l.Repo.Name, Kind: "github", GitHub: name,
				Private: l.Private, About: l.About, Last: &pushed, Added: onGitHub[name]})
		}
	}
	if token, err := github.AppToken(ctx); err == nil {
		list, err := github.Client{Token: token, API: s.GitHubAPI}.Installations(ctx)
		if err != nil && gh["state"] != "ok" {
			gh = map[string]string{"state": "error", "problem": err.Error()}
		}
		for _, i := range list {
			listed, err := github.Client{Token: token, API: s.GitHubAPI}.InstalledRepos(ctx, i.ID, 300)
			if err != nil {
				if gh["state"] != "ok" {
					gh = map[string]string{"state": "error", "problem": err.Error()}
				}
				continue
			}
			gh = map[string]string{"state": "ok"}
			for _, l := range listed {
				name := l.Repo.String()
				if checkedOut[name] || listedOnce[name] {
					continue
				}
				listedOnce[name] = true
				pushed := l.Pushed
				out = append(out, foundView{Source: l.Repo.CloneURL(), Shown: name, Name: l.Repo.Name, Kind: "github", GitHub: name,
					Private: l.Private, About: l.About, Last: &pushed, Added: onGitHub[name]})
			}
		}
	}
	reply(w, http.StatusOK, map[string]any{"root": shown(home), "repos": out, "github": gh})
}

// allKeys are the keys kamar keeps: its own, and a GitHub token for each owner it keeps one for, named github:<owner>,
// as for an organization the user's own token does not reach.
func (s *Server) allKeys() map[string]Key {
	out := map[string]Key{}
	for name, k := range s.Keys {
		out[name] = k
	}
	if _, ok := s.Keys["github"]; ok {
		for _, owner := range github.Owners() {
			if k, ok := s.ownerKey(owner); ok {
				out["github:"+owner] = k
			}
		}
	}
	return out
}

// ownerKey is the key of the GitHub token for one owner's repositories, checked as kamar's own token is.
func (s *Server) ownerKey(owner string) (Key, bool) {
	gh, ok := s.Keys["github"]
	if !ok {
		return Key{}, false
	}
	if _, err := github.TokenFileFor(owner); err != nil {
		return Key{}, false
	}
	return Key{File: func() (string, error) { return github.TokenFileFor(owner) }, Who: gh.Who}, true
}

// githubToken is the GitHub token saved for kamar, or empty when there is none.
func (s *Server) githubToken() string {
	return s.readKey("github")
}

// githubTokens are the GitHub tokens kamar keeps, its own first.
func (s *Server) githubTokens() []string {
	var out []string
	for _, name := range append([]string{"github"}, ownerKeyNames(s.allKeys())...) {
		if t := s.readKey(name); t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func ownerKeyNames(keys map[string]Key) []string {
	var out []string
	for name := range keys {
		if strings.HasPrefix(name, "github:") {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (s *Server) readKey(name string) string {
	k, ok := s.allKeys()[name]
	if !ok || k.File == nil {
		return ""
	}
	path, err := k.File()
	if err != nil {
		return ""
	}
	token, err := github.ReadToken(path)
	if err != nil {
		return ""
	}
	return token
}

// source reads a repository the user typed or picked: a GitHub URL, or a checkout on this machine.
func source(in string) (string, error) {
	in = strings.TrimSpace(in)
	if in == "" {
		return "", errors.New("say which repository: a folder on this machine or a GitHub URL")
	}
	if gr, ok := github.ParseRemote(in); ok {
		return gr.CloneURL(), nil
	}
	if strings.Contains(in, "://") || strings.HasPrefix(in, "git@") {
		return "", fmt.Errorf("%s is not a GitHub repository: add the folder of its checkout instead", in)
	}
	if rest, ok := strings.CutPrefix(in, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		in = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(in) {
		return "", fmt.Errorf("%s: write the folder's full path, or start it with ~/", in)
	}
	in = filepath.Clean(in)
	if !repo.IsCheckout(in) {
		return "", fmt.Errorf("%s is not a git checkout", shown(in))
	}
	return in, nil
}

func (s *Server) addRepos(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Sources []string `json:"sources"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var sources []string
	for _, raw := range in.Sources {
		src, err := source(raw)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		sources = append(sources, src)
	}
	login := ""
	for _, src := range sources {
		if _, ok := github.ParseRemote(src); ok {
			if token := s.githubToken(); token != "" {
				login, _ = github.Client{Token: token, API: s.GitHubAPI}.User(r.Context())
			}
			break
		}
	}
	var added []config.Repo
	s.changeSettings(w, r, func(c *config.Config) error {
		added = nil
		for _, src := range sources {
			if !slices.ContainsFunc(c.Repos, func(rp config.Repo) bool { return rp.Source == src }) {
				rp := config.Repo{Source: src, Project: projectFor(c, src, login)}
				c.Repos = append(c.Repos, rp)
				added = append(added, rp)
			}
		}
		return nil
	})
	// A new repository gets a proposal of how to ready its worktrees and check its changes, for the user to accept.
	for _, rp := range added {
		s.detectLater(rp)
	}
}

// projectFor is the project a new repository goes to: for one on GitHub, its own when it is the user's and its
// owner's otherwise, as an organization's; for a checkout, the folder it is in under the home folder. A project of
// that name with other capitals keeps its own.
func projectFor(c *config.Config, src, login string) string {
	name := defaultProject(src)
	if gr, ok := github.ParseRemote(src); ok && login != "" && !strings.EqualFold(gr.Owner, login) {
		name = gr.Owner
	}
	for _, rp := range c.Repos {
		if p := rp.InProject(); strings.EqualFold(p, name) {
			return p
		}
	}
	return name
}

func (s *Server) updateRepo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		config.Repo
		// The automerge settings change only when they come, as from an app older than them.
		AutoMerge          *string   `json:"automerge"`
		AutoMergeProtected *[]string `json:"automerge_protected"`
		AutoMergeLines     *int      `json:"automerge_lines"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.changeSettings(w, r, func(c *config.Config) error {
		i := slices.IndexFunc(c.Repos, func(rp config.Repo) bool { return rp.Source == in.Source })
		if i < 0 {
			return fmt.Errorf("%s is not one of kamar's repositories", shown(in.Source))
		}
		var gates []string
		for _, g := range in.Gates {
			if g = strings.TrimSpace(g); g != "" {
				gates = append(gates, g)
			}
		}
		trim := strings.TrimSpace
		if p := trim(in.Project); p != "" {
			c.Repos[i].Project = p
		}
		c.Repos[i].Base = trim(in.Base)
		c.Repos[i].Briefs = trim(in.Briefs)
		c.Repos[i].Gates = gates
		c.Repos[i].Setup = strings.TrimSpace(in.Setup)
		// Keeping a worktree ready and its dependency files change only when they come, as from an app older than them.
		if in.Ready != nil {
			c.Repos[i].Ready = nil
			if !*in.Ready {
				c.Repos[i].Ready = in.Ready
			}
		}
		if in.Deps != nil {
			c.Repos[i].Deps = nonEmpty(in.Deps)
			if slices.Equal(c.Repos[i].Deps, config.DefaultDeps) {
				c.Repos[i].Deps = nil
			}
		}
		c.Repos[i].Verify = strings.TrimSpace(in.Verify)
		// The MCP servers change only when they come, as from an app older than them.
		if in.MCP != nil {
			c.Repos[i].MCP = mcpServers(in.MCP)
		}
		c.Repos[i].Linear = config.LinearRepo{Team: trim(in.Linear.Team), Project: trim(in.Linear.Project),
			Started: trim(in.Linear.Started), Review: trim(in.Linear.Review)}
		rel := config.Release{Tags: trim(in.Release.Tags), Branch: trim(in.Release.Branch), Sections: c.Repos[i].Release.Sections, Files: c.Repos[i].Release.Files,
			OnMerge: in.Release.OnMerge, Notify: c.Repos[i].Release.Notify}
		// Telling about the next release changes only when it comes, as from an app older than it.
		if in.Release.Notify != nil {
			rel.Notify = nil
			if !*in.Release.Notify {
				rel.Notify = in.Release.Notify
			}
		}
		if in.Release.Sections != nil {
			rel.Sections = nonEmpty(in.Release.Sections)
		}
		if in.Release.Files != nil {
			rel.Files = nonEmpty(in.Release.Files)
		}
		c.Repos[i].Release = rel
		if in.AutoMerge != nil {
			c.Repos[i].AutoMerge = ""
			if mode := trim(*in.AutoMerge); mode != "" && mode != config.AutoMergeOff {
				c.Repos[i].AutoMerge = mode
			}
		}
		if in.AutoMergeProtected != nil {
			c.Repos[i].AutoMergeProtected = nonEmpty(*in.AutoMergeProtected)
			if slices.Equal(c.Repos[i].AutoMergeProtected, config.DefaultProtected) {
				c.Repos[i].AutoMergeProtected = nil
			}
		}
		if in.AutoMergeLines != nil {
			c.Repos[i].AutoMergeLines = *in.AutoMergeLines
			if *in.AutoMergeLines == config.DefaultAutoMergeLines {
				c.Repos[i].AutoMergeLines = 0
			}
		}
		return nil
	})
}

// mcpServers are the MCP servers given, trimmed, nil when there are none.
func mcpServers(in []config.MCPServer) []config.MCPServer {
	var out []config.MCPServer
	trimmed := func(m map[string]string) map[string]string {
		var t map[string]string
		for k, v := range m {
			if k = strings.TrimSpace(k); k != "" {
				if t == nil {
					t = map[string]string{}
				}
				t[k] = strings.TrimSpace(v)
			}
		}
		return t
	}
	for _, m := range in {
		out = append(out, config.MCPServer{Name: strings.TrimSpace(m.Name), Type: strings.TrimSpace(m.Type), URL: strings.TrimSpace(m.URL),
			Command: strings.TrimSpace(m.Command), Args: nonEmpty(m.Args), Headers: trimmed(m.Headers), Env: trimmed(m.Env)})
	}
	return out
}

// nonEmpty is the lines given, trimmed, without the empty ones.
func nonEmpty(lines []string) []string {
	var out []string
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// defaultProject names the project of a new repository after the folder it lives in under the home folder, such as
// Acme for ~/Acme/api, or after the repository itself, such as kamar for ~/kamar.
func defaultProject(src string) string {
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(src) {
		if rel, err := filepath.Rel(home, src); err == nil && !strings.HasPrefix(rel, "..") {
			if parts := strings.Split(filepath.ToSlash(rel), "/"); len(parts) > 1 {
				return parts[0]
			}
		}
	}
	return repo.Name(src)
}

// saveProject renames a project, moving its repositories, digests and conversations, or sets who its commits are by.
func (s *Server) saveProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string  `json:"name"`
		Rename string  `json:"rename"`
		Author *string `json:"author"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	rename := strings.TrimSpace(in.Rename)
	if !slices.Contains(s.Config.Get().ProjectNames(), in.Name) {
		fail(w, http.StatusNotFound, fmt.Errorf("kamar has no project named %q", in.Name))
		return
	}
	if rename != "" && rename != in.Name && slices.Contains(s.Config.Get().ProjectNames(), rename) {
		fail(w, http.StatusBadRequest, fmt.Errorf("there is a project named %q already: move its repositories one by one", rename))
		return
	}
	err := s.Config.Update(func(c *config.Config) error {
		name := in.Name
		if rename != "" && rename != name {
			for i, rp := range c.Repos {
				if rp.InProject() == name {
					c.Repos[i].Project = rename
				}
			}
			for i := range c.Projects {
				if c.Projects[i].Name == name {
					c.Projects[i].Name = rename
				}
			}
			for i := range c.Digests {
				if c.Digests[i].Project == name {
					c.Digests[i].Project = rename
				}
			}
			name = rename
		}
		if in.Author != nil {
			author := strings.TrimSpace(*in.Author)
			i := slices.IndexFunc(c.Projects, func(p config.Project) bool { return p.Name == name })
			switch {
			case i < 0 && author != "":
				c.Projects = append(c.Projects, config.Project{Name: name, Author: author})
			case i >= 0 && author == "":
				c.Projects = slices.Delete(c.Projects, i, i+1)
			case i >= 0:
				c.Projects[i].Author = author
			}
		}
		return nil
	})
	if err == nil && rename != "" && rename != in.Name {
		err = s.Store.RenameProject(in.Name, rename)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.settingsNow(r.Context()))
}

func (s *Server) removeRepo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string `json:"source"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.changeSettings(w, r, func(c *config.Config) error {
		i := slices.IndexFunc(c.Repos, func(rp config.Repo) bool { return rp.Source == in.Source })
		if i < 0 {
			return fmt.Errorf("%s is not one of kamar's repositories", shown(in.Source))
		}
		c.Repos = slices.Delete(c.Repos, i, i+1)
		return nil
	})
}

// saveKey keeps a key once it proves to work, or forgets it. kamar never gives a key back.
func (s *Server) saveKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string `json:"name"`
		Key    string `json:"key"`
		Remove bool   `json:"remove"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	k, ok := s.allKeys()[in.Name]
	if owner, isOwner := strings.CutPrefix(in.Name, "github:"); !ok && isOwner {
		k, ok = s.ownerKey(owner)
	}
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("kamar keeps no key named %q", in.Name))
		return
	}
	path, err := k.File()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if in.Remove {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	} else {
		key := strings.TrimSpace(in.Key)
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		_, err := k.Who(ctx, key)
		cancel()
		if err != nil {
			fail(w, http.StatusBadRequest, fmt.Errorf("the key did not work: %v", err))
			return
		}
		if err := config.WriteSecret(path, key); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	// What kamar kept from Linear or GitHub was read with the old key.
	_ = s.Store.ForgetCached("issues")
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, s.settingsNow(r.Context()))
}

// pause pauses the queue or resumes it: while paused, no queued task starts, and the running ones go on.
func (s *Server) pause(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paused bool `json:"paused"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Store.SetPaused(in.Paused); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]bool{"paused": in.Paused})
}

type deviceView struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Paired time.Time `json:"paired"`
	Seen   time.Time `json:"seen"`
	This   bool      `json:"this"`
	// Notified says whether the device takes notifications.
	Notified bool `json:"notified"`
}

func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	me := r.Context().Value(deviceKey{}).(store.Device)
	ds, err := s.Store.Devices()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	subs, err := s.Store.Subscriptions("")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	notified := map[string]bool{}
	for _, sub := range subs {
		notified[sub.Device] = true
	}
	out := make([]deviceView, 0, len(ds))
	for _, d := range ds {
		out = append(out, deviceView{ID: d.ID, Name: d.Name, Paired: d.Created, Seen: d.Seen, This: d.ID == me.ID, Notified: notified[d.ID]})
	}
	reply(w, http.StatusOK, out)
}

func (s *Server) removeDevice(w http.ResponseWriter, r *http.Request) {
	me := r.Context().Value(deviceKey{}).(store.Device)
	id := r.PathValue("id")
	if id == me.ID {
		fail(w, http.StatusBadRequest, errors.New("this is the device you are on: unpair it instead"))
		return
	}
	if err := s.Store.RemoveDevice(id); err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"removed": id})
}
