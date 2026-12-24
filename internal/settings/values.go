// Package settings is kamar's own settings, those of kamar.yaml that are not a repository's or a project's: how
// Settings and the MCP tools read them, the checks every change of them passes, and what each one does.
package settings

import (
	"slices"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/push"
)

// Values are kamar's own settings as they run now, defaults filled in, as /api/settings shows them.
type Values struct {
	Strange config.Strange `json:"strange"`
	Linear  LinearView     `json:"linear"`
	GitHub  GitHubView     `json:"github"`
	Notify  NotifyView     `json:"notify"`
	// Machine is where new tasks run: "" for kamar's server, or one of the user's computers.
	Machine string `json:"machine"`
	// Learn says whether the agents of tasks say at the end what they learned, and LearnNotes how many notes at most.
	Learn      bool `json:"learn"`
	LearnNotes int  `json:"learn_notes"`
	// ReviewNotes says whether a reviewer judges what tasks learned, and kamar keeps on its own the notes it approves.
	ReviewNotes bool `json:"review_notes"`
	// CIFix says whether a task's agent fixes its pull request's failing CI on its own.
	CIFix bool `json:"ci_fix"`
	// Rounds is the most rounds of a task before it needs a person.
	Rounds int `json:"rounds"`
	// BriefWait is how many minutes a pull request of someone else's goes without a push before kamar briefs it.
	BriefWait int `json:"brief_wait"`
	// BriefsPerDay is how many briefs of each pull request of someone else's kamar writes on its own a day.
	BriefsPerDay int `json:"briefs_per_day"`
	// GitHubTokenNotice is how many days before a GitHub token of kamar's ends kamar raises an alert.
	GitHubTokenNotice int `json:"github_token_notice"`
	// Brain is how kamar keeps the brain true: on its own unless off, with at most so many fixes a day.
	Brain BrainView `json:"brain"`
	// ReadyEvery is how often, in minutes, a free computer brings up to date the worktrees it keeps ready.
	ReadyEvery int `json:"ready_every"`
	// Chat is how the conversations with Claude Code run.
	Chat ChatView `json:"chat"`
	// OOMScore is the oom_score_adj of the agents and conversations kamar serve starts.
	OOMScore int `json:"oom_score_adj"`
	// Memory, such as 4G, is the most memory the tasks kamar's server runs take together, empty for no limit.
	Memory string `json:"memory"`
	// ClaudeConfig is the folder of the Claude account the tasks of kamar's server run with, auto for the one with the
	// most room, empty for the one it started with.
	ClaudeConfig string `json:"claude_config"`
	// FoldLines is how many lines a file's diff may have before the web folds it, 0 for no limit.
	FoldLines int `json:"fold_lines"`
	// Generated are the globs of the files the web closes by default.
	Generated []string `json:"generated"`
	// Live is how the Changes of a running task follow its worktree.
	Live LiveView `json:"live_changes"`
	// PromptNotes is how many notes each message of the user brings to a Claude Code session.
	PromptNotes PromptNotesView `json:"prompt_notes"`
	// NoteUse is how Trust measures whether the notes of the brain serve.
	NoteUse NoteUseView `json:"note_use"`
	// Librarian is how the librarian keeps the brain each day.
	Librarian LibrarianView `json:"librarian"`
	// InboxReview is how the review of the inbox puts alike things together.
	InboxReview config.InboxReview `json:"inbox_review"`
	// PullDecisions is what kamar does with the decisions of pull requests, and of which kinds, of all there are.
	PullDecisions PullDecisionsView `json:"pull_decisions"`
	// Autostart is whether the factory works alone, which tasks it starts on its own and where while their computer is off.
	Autostart config.Autostart `json:"autostart"`
	// ErrorTrackers are where the guards of new errors read them, with the kinds of tracker kamar reads.
	ErrorTrackers []config.ErrorTracker `json:"error_trackers"`
	TrackerKinds  []string              `json:"tracker_kinds"`
	// Agents are the model and effort each of kamar's agents runs with, defaults filled in.
	Agents config.Agents `json:"agents"`
}

// LinearView is the label of the issues kamar takes from Linear, or from GitHub, how often it looks and whether a planner makes their
// tasks.
type LinearView struct {
	Label string `json:"label"`
	Every string `json:"every"`
	Plan  bool   `json:"plan"`
}

// GitHubView is where GitHub is, its web, and its API when it is not where the web says; and how kamar takes its issues.
type GitHubView struct {
	config.GitHub
	LinearView
}

// PullDecisionsView is what kamar does with the decisions of pull requests, of Modes: asks about them, answers them
// alone with the recommended option, or nothing; and of which kinds, of All. On is whether it does something, for those
// that only know whether it asks.
type PullDecisionsView struct {
	On    bool     `json:"on"`
	Kinds []string `json:"kinds"`
	All   []string `json:"all,omitempty"`
	Mode  string   `json:"mode,omitempty"`
	Modes []string `json:"modes,omitempty"`
}

// LiveView is how often, in seconds, the worktree of a running task is read for its Changes, and the most megabytes
// of diffs they carry; none when off.
type LiveView struct {
	On    bool `json:"on"`
	Every int  `json:"every"`
	MaxMB int  `json:"max_mb"`
}

// PromptNotesView is how many notes of the brain a message of the user brings at most, and from what score; none
// when off.
type PromptNotesView struct {
	On        bool    `json:"on"`
	Max       int     `json:"max"`
	MinScore  float64 `json:"min_score"`
	BestShare float64 `json:"best_share"`
}

// NoteUseView is config.NoteUse with every field shown, defaults filled in.
type NoteUseView struct {
	UnusedWeeks   int     `json:"unused_weeks"`
	RepeatScore   float64 `json:"repeat_score"`
	HalfLifeWeeks int     `json:"half_life_weeks"`
	SearchWeight  float64 `json:"search_weight"`
	SearchOff     bool    `json:"search_off"`
	IgnoredAfter  int     `json:"ignored_after"`
}

// ChatView is how the conversations with Claude Code run, and the permission modes there are.
type ChatView struct {
	ServerSlots int    `json:"server_slots"`
	Permission  string `json:"permission"`
	Idle        string `json:"idle"`
	AttachMB    int    `json:"attach_mb"`
	Dictation   *bool  `json:"dictation"`
	// ClaudeConfig is the folder of the Claude account of the server's conversations, empty for that of its tasks.
	ClaudeConfig *string  `json:"claude_config"`
	Modes        []string `json:"modes"`
}

// LibrarianView is how the librarian keeps the brain each day.
type LibrarianView struct {
	On        bool   `json:"on"`
	At        string `json:"at"`
	IdleWeeks int    `json:"idle_weeks"`
}

// BrainView is whether kamar keeps the brain true on its own and how big each shelf's index is.
type BrainView struct {
	On       bool `json:"on"`
	IndexKB  int  `json:"index_kb"`
	MostRead int  `json:"most_read"`
}

// NotifyView is what kamar notifies of, with the kinds there are and the contact the push services get by default;
// Ready says whether this kamar has the keys to push. On has each type of notice, and Off the kinds with all of theirs off.
type NotifyView struct {
	config.Notify
	On             map[string]bool `json:"on"`
	Kinds          []string        `json:"kinds"`
	DefaultContact string          `json:"default_contact"`
	Ready          bool            `json:"ready"`
	// Release is when kamar tells about the next releases.
	Release ReleaseNotifyView `json:"release"`
	// Webhook is the webhook without its secret, of which it only says whether there is one.
	Webhook WebhookView `json:"webhook"`
}

// WebhookView is the webhook as the apps see it: its address, an empty secret, which saved back keeps the one there
// is, and whether it signs.
type WebhookView struct {
	URL    string `json:"url"`
	Secret string `json:"secret"`
	Signed bool   `json:"signed"`
}

// ReleaseNotifyView is when kamar tells about the next releases: on Day at At each week, none when Day is off, and
// past Pulls pull requests or Days days, never when 0.
type ReleaseNotifyView struct {
	Day   string `json:"day"`
	At    string `json:"at"`
	Pulls int    `json:"pulls"`
	Days  int    `json:"days"`
}

func releaseNotifyOf(r config.ReleaseNotify) ReleaseNotifyView {
	v := ReleaseNotifyView{Day: config.ReleaseWeeklyOff, At: config.DefaultReleaseAt, Pulls: r.PullsOver(), Days: r.DaysOver()}
	if w, on := r.Weekly(); on {
		v.Day, v.At = w.Days[0], w.At
	} else if r.At != "" {
		v.At = r.At
	}
	return v
}

// Of is kamar's own settings in c, defaults filled in.
func Of(c config.Config) Values {
	v := Values{Strange: c.Strange, Machine: c.Machine, Learn: c.Learns(), LearnNotes: c.LearnsNotes(), ReviewNotes: c.ReviewsNotes(), CIFix: c.FixesCI(), Rounds: c.ReviewRounds(),
		BriefWait: int(c.BriefQuiet() / time.Minute), BriefsPerDay: c.BriefsADay(),
		GitHubTokenNotice: int(c.TokenNotice() / (24 * time.Hour)),
		Brain:             BrainView{On: !c.Brain.Off, IndexKB: c.Brain.IndexBytes() >> 10, MostRead: c.Brain.MostReadNotes()},
		Linear:            LinearView{Label: c.Linear.Label, Every: c.Linear.Every, Plan: c.Linear.Plans()},
		GitHub: GitHubView{GitHub: config.GitHub{Web: c.GitHub.Filled().Web, API: c.GitHub.API},
			LinearView: LinearView{Label: c.GitHub.Label, Every: c.GitHub.Every, Plan: c.GitHub.Plans()}},
		ReadyEvery: int(c.ReadyInterval() / time.Minute),
		Notify: NotifyView{Notify: c.Notify, On: c.Notify.Types(), Kinds: config.NotifyKinds, DefaultContact: push.DefaultContact,
			Release: releaseNotifyOf(c.Notify.Release), Webhook: WebhookView{URL: c.Notify.Webhook.URL, Signed: c.Notify.Webhook.Secret != ""}},
		Chat: ChatView{ServerSlots: c.Chat.Slots(), Permission: c.Chat.Mode(), Idle: short(c.Chat.Quiet().String()), AttachMB: c.Chat.AttachLimit() >> 20,
			Dictation: new(c.Chat.Dictates()), ClaudeConfig: new(c.Chat.ClaudeConfig), Modes: config.PermissionModes},
		OOMScore: c.OOMScoreAdj(), Memory: c.Memory, ClaudeConfig: c.ClaudeConfig, FoldLines: c.Diff.Folds(), Generated: c.Diff.Closed(),
		PromptNotes: PromptNotesView{On: !c.PromptNotes.Off, Max: config.PromptNotes{Max: c.PromptNotes.Max}.Most(), MinScore: c.PromptNotes.Score(),
			BestShare: c.PromptNotes.Share()},
		NoteUse: NoteUseView{UnusedWeeks: c.NoteUse.Weeks(), RepeatScore: c.NoteUse.Score(), HalfLifeWeeks: c.NoteUse.HalfLife(),
			SearchWeight: config.NoteUse{SearchWeight: c.NoteUse.SearchWeight}.Weight(), SearchOff: c.NoteUse.SearchOff, IgnoredAfter: c.NoteUse.Ignored()},
		Live:        LiveView{On: !c.Live.Off, Every: int(config.LiveChanges{Every: c.Live.Every}.Interval() / time.Second), MaxMB: c.Live.Limit() >> 20},
		Librarian:   LibrarianView{On: !c.Librarian.Off, At: c.Librarian.Time(), IdleWeeks: c.Librarian.Idle()},
		InboxReview: c.Review.Filled(), Autostart: c.Autostart, ErrorTrackers: slices.Clone(c.Errors), TrackerKinds: config.TrackerKinds,
		PullDecisions: PullDecisionsView{Mode: c.PullDecisions.Decide(), On: c.PullDecisions.Decide() != config.DecideOff,
			Kinds: config.PullDecisions{Kinds: c.PullDecisions.Kinds}.Asked(), All: config.DecisionKinds, Modes: config.DecideModes},
		Agents: c.AgentRuns()}
	v.Notify.Off = c.Notify.OffKinds()
	if v.Notify.Summary == "" {
		v.Notify.Summary = config.SummaryOff
	}
	if v.ErrorTrackers == nil {
		v.ErrorTrackers = []config.ErrorTracker{}
	}
	return v
}
