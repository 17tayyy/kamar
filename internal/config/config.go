// Package config reads kamar's settings and secrets from its folder in the user's config folder.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/secretproxy"
)

// Config is kamar.yaml: the repositories kamar works on, how it takes work from Linear, how Strange talks and the
// digests it writes on its own.
type Config struct {
	Linear Linear `yaml:"linear,omitempty" json:"linear"`
	// GitHub is where GitHub is, when it is not github.com, and how kamar takes the issues of the repositories whose
	// issues are there, as Linear is for those of its teams.
	GitHub  OnGitHub `yaml:"github,omitempty" json:"github"`
	Repos   []Repo   `yaml:"repos,omitempty" json:"repos"`
	Strange Strange  `yaml:"strange,omitempty" json:"strange"`
	Digests []Digest `yaml:"digests,omitempty" json:"digests"`
	Voice   Voice    `yaml:"voice,omitempty" json:"voice"`
	Notify  Notify   `yaml:"notify,omitempty" json:"notify"`
	// Projects holds what a project says beyond its repositories, which name it themselves.
	Projects []Project `yaml:"projects,omitempty" json:"projects"`
	// Machine is where new tasks run unless someone says otherwise: on kamar's server when empty, or on the user's
	// computer of that name.
	Machine string `yaml:"machine,omitempty" json:"machine"`
	// ClaudeConfig is the folder of the Claude Code configuration and login the tasks of kamar's server run with, or
	// auto for whichever of its accounts has the most room left in its plan; empty for the one kamar serve started with.
	ClaudeConfig string `yaml:"claude_config,omitempty" json:"claude_config"`
	// Learn says whether the agent of a task says at the end what it learned, as notes for the user's brain that the
	// user approves; it does unless this is false.
	Learn *bool `yaml:"learn,omitempty" json:"learn"`
	// LearnNotes is the most notes a task proposes from what it learned: DefaultLearnNotes unless set, up to
	// MaxLearnNotes.
	LearnNotes int `yaml:"learn_notes,omitempty" json:"learn_notes"`
	// ReviewNotes, when false, leaves every note kamar proposes waiting for the user; otherwise a reviewer checks each
	// one against the code and the brain, and kamar keeps on its own those it approves.
	ReviewNotes *bool `yaml:"review_notes,omitempty" json:"review_notes"`
	// CIFix, when false, keeps kamar from having a task's agent fix the CI of its pull request when it fails, or bring it
	// up to date when it conflicts with its base.
	CIFix *bool `yaml:"ci_fix,omitempty" json:"ci_fix"`
	// Brain is how kamar keeps the user's brain true.
	Brain BrainUpkeep `yaml:"brain,omitempty" json:"brain"`
	// Librarian is how kamar's librarian keeps the brain each day.
	Librarian Librarian `yaml:"librarian,omitempty" json:"librarian"`
	// Address is where the user opens kamar from anywhere, such as https://kamar.example.com, which pull requests
	// link their tasks' pages with.
	Address string `yaml:"address,omitempty" json:"address"`
	// Update is whether kamar serve installs the builds of kamar that CI makes on its own.
	Update Update `yaml:"update,omitempty" json:"update"`
	// follows says what kamar updates itself from, as Live.Follow was told.
	follows func(Update) string
	// Chat is how the user's conversations with Claude Code run.
	Chat Chat `yaml:"chat,omitempty" json:"chat"`
	// OOMScore is the oom_score_adj the agents, gates and conversations kamar serve starts run with, from 1 to 1000,
	// for the kernel to kill them before kamar serve when memory runs out; 500 unless set, and 0 leaves them as is.
	OOMScore *int `yaml:"oom_score_adj,omitempty" json:"oom_score_adj"`
	// Memory, such as 4G, is the most memory the agents, setups and gates of the tasks kamar serve runs take together,
	// out of kamar serve's own; empty for no limit. It needs systemd's user manager, kept running with linger.
	Memory string `yaml:"memory,omitempty" json:"memory,omitempty"`
	// Rounds is the most rounds of implementing, checking and reviewing before a task needs a person, from 1 to
	// MaxRounds; DefaultRounds unless set. kamar's --rounds flag goes over it.
	Rounds int `yaml:"rounds,omitempty" json:"rounds,omitempty"`
	// BriefWait is how many minutes a pull request no task of kamar's made has to go without a push before kamar
	// briefs it on its own, from 1 to MaxBriefWait; DefaultBriefWait unless set.
	BriefWait int `yaml:"brief_wait,omitempty" json:"brief_wait,omitempty"`
	// BriefsPerDay is how many briefs kamar writes on its own of each such pull request a day, from 1 to
	// MaxBriefsPerDay; DefaultBriefsPerDay unless set.
	BriefsPerDay int `yaml:"briefs_per_day,omitempty" json:"briefs_per_day,omitempty"`
	// GitHubTokenNotice is how many days before a GitHub token of kamar's ends kamar raises an alert, from 1 to
	// MaxTokenNotice; DefaultTokenNotice unless set.
	GitHubTokenNotice int `yaml:"github_token_notice,omitempty" json:"github_token_notice,omitempty"`
	// Diff is how the web shows the changes of a task or a pull request.
	Diff Diff `yaml:"diff,omitempty" json:"diff"`
	// Live is how the Changes of a running task follow what its agent changes as it works.
	Live LiveChanges `yaml:"live_changes,omitempty" json:"live_changes"`
	// ReadyEvery is how often a free computer brings up to date the worktrees it keeps ready, such as 10m;
	// DefaultReadyEvery when empty.
	ReadyEvery string `yaml:"ready_every,omitempty" json:"ready_every,omitempty"`
	// Review is how an agent prepares the review of the inbox.
	Review InboxReview `yaml:"inbox_review,omitempty" json:"inbox_review"`
	// PullDecisions is which decisions of pull requests kamar asks the user about.
	PullDecisions PullDecisions `yaml:"pull_decisions,omitempty" json:"pull_decisions"`
	// Autostart is whether the factory works alone: which tasks of the backlog start on their own, and where.
	Autostart Autostart `yaml:"autostart,omitempty" json:"autostart"`
	// Errors are the error trackers the guards of new errors read.
	Errors []ErrorTracker `yaml:"error_trackers,omitempty" json:"error_trackers"`
	// PromptNotes is how many notes of the brain each message of the user brings to a Claude Code session.
	PromptNotes PromptNotes `yaml:"prompt_notes,omitempty" json:"prompt_notes"`
	// NoteUse is how Trust measures whether the notes of the brain serve.
	NoteUse NoteUse `yaml:"note_use,omitempty" json:"note_use"`
	// Agents are the model and effort of each of kamar's agents; what it leaves out, the agent's default.
	Agents Agents `yaml:"agents,omitempty" json:"agents"`
}

// ErrorTracker is where kamar reads the errors of the user's software, for a guard to act on each new one. Kind is
// its API: TrackerSentry, the issues API trackers compatible with Sentry have, unless set, or TrackerOther, the same API
// on a tracker that does not take Sentry's search. Token is the name of a secret of kamar's, of the repository a guard's
// tasks work on, that holds its token. Project and Environment narrow what it reads, and Query is the search, the
// kind's own unless set (see Search). Every is how often kamar asks, DefaultTrackerEvery
// unless set: a tracker's webhooks may not reach a server behind a login.
type ErrorTracker struct {
	Name        string `yaml:"name" json:"name"`
	Kind        string `yaml:"kind,omitempty" json:"kind,omitempty"`
	URL         string `yaml:"url" json:"url"`
	Token       string `yaml:"token" json:"token"`
	Project     string `yaml:"project,omitempty" json:"project,omitempty"`
	Environment string `yaml:"environment,omitempty" json:"environment,omitempty"`
	Query       string `yaml:"query,omitempty" json:"query,omitempty"`
	Every       string `yaml:"every,omitempty" json:"every,omitempty"`
}

// The kinds of error tracker kamar reads: Sentry, and any other tracker with Sentry's issues API that does not take
// Sentry's search, which kamar asks for its latest issues with no search unless one is set.
const (
	TrackerSentry = "sentry"
	TrackerOther  = "other"
)

// TrackerKinds are the kinds of error tracker kamar reads.
var TrackerKinds = []string{TrackerSentry, TrackerOther}

// SentrySearch is what kamar asks Sentry for unless the tracker says: the errors nobody resolved.
const SentrySearch = "is:unresolved"

// How often kamar asks an error tracker for new errors unless kamar.yaml says, and how often at most.
const (
	DefaultTrackerEvery = 5 * time.Minute
	MinTrackerEvery     = time.Minute
)

// Interval is how often kamar asks the tracker for new errors.
func (e ErrorTracker) Interval() time.Duration {
	if d, err := time.ParseDuration(e.Every); err == nil && d >= MinTrackerEvery {
		return d
	}
	return DefaultTrackerEvery
}

// Search is what kamar asks the tracker for: its Query, or else its kind's own, Sentry's SentrySearch or no search at
// all for another tracker, whose search may read Sentry's as words to look for and find nothing.
func (e ErrorTracker) Search() string {
	if q := strings.TrimSpace(e.Query); q != "" {
		return q
	}
	if e.Kind == TrackerOther {
		return ""
	}
	return SentrySearch
}

var secretNameRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

// TrackerError is what is wrong with an error tracker: which, counting from 1, and which of its fields. Repeats is the
// one before it with the same name, when that is what is wrong.
type TrackerError struct {
	Number  int
	Field   string
	Repeats int
	err     error
}

func (e *TrackerError) Error() string {
	if e.Repeats > 0 {
		return e.err.Error()
	}
	return fmt.Sprintf("error_trackers %d: %v", e.Number, e.err)
}

func (e *TrackerError) Unwrap() error { return e.err }

// check says which field of the tracker is wrong, and why.
func (e ErrorTracker) check() (field string, err error) {
	switch {
	case strings.TrimSpace(e.Name) == "":
		return "name", errors.New("give it a name")
	case e.Kind != "" && !slices.Contains(TrackerKinds, e.Kind):
		return "kind", fmt.Errorf("kind %q: kamar reads %s", e.Kind, strings.Join(TrackerKinds, ", "))
	case !strings.HasPrefix(e.URL, "https://") && !strings.HasPrefix(e.URL, "http://"):
		return "url", fmt.Errorf("url %q: give its address, starting with https://", e.URL)
	case !secretNameRE.MatchString(e.Token):
		return "token", fmt.Errorf("token %q: give the name of the secret that holds it, such as ERRORS_TOKEN", e.Token)
	}
	if e.Every != "" {
		if d, err := time.ParseDuration(e.Every); err != nil || d < MinTrackerEvery {
			return "every", fmt.Errorf("every %q: give a duration of at least 1m, such as 5m", e.Every)
		}
	}
	return "", nil
}

// Tracker is the error tracker called name, and whether there is one.
func (c Config) Tracker(name string) (ErrorTracker, bool) {
	for _, e := range c.Errors {
		if e.Name == name {
			return e, true
		}
	}
	return ErrorTracker{}, false
}

// PromptNotes is how many notes of its project's shelf a message of the user brings to a Claude Code session, Max
// at most, 5 unless set, those that score MinScore for the message, 6 unless set, and BestShare of the best one, 0.8
// unless set; none when Off.
type PromptNotes struct {
	Off       bool    `yaml:"off,omitempty" json:"off,omitempty"`
	Max       int     `yaml:"max,omitempty" json:"max,omitempty"`
	MinScore  float64 `yaml:"min_score,omitempty" json:"min_score,omitempty"`
	BestShare float64 `yaml:"best_share,omitempty" json:"best_share,omitempty"`
}

// What a message of the user brings unless kamar.yaml says otherwise, and the bounds. Below MinPromptScore a note
// scores for a single common word.
const (
	DefaultPromptNotes = 5
	MaxPromptNotes     = 10
	DefaultPromptScore = 6
	MinPromptScore     = 2
	MaxPromptScore     = 50
	DefaultPromptShare = 0.8
	MinPromptShare     = 0.1
	MaxPromptShare     = 1
)

// Most is how many notes a message brings at most, 0 when off.
func (p PromptNotes) Most() int {
	switch {
	case p.Off:
		return 0
	case p.Max > 0:
		return min(p.Max, MaxPromptNotes)
	}
	return DefaultPromptNotes
}

// Score is the score from which a note has to do with a message.
func (p PromptNotes) Score() float64 {
	if p.MinScore <= 0 {
		return DefaultPromptScore
	}
	return min(max(p.MinScore, MinPromptScore), MaxPromptScore)
}

// Share is how close to the best note of a message another has to score, as a share of the best one's score.
func (p PromptNotes) Share() float64 {
	if p.BestShare <= 0 {
		return DefaultPromptShare
	}
	return min(max(p.BestShare, MinPromptShare), MaxPromptShare)
}

// NoteUse is how Trust measures whether the notes of the brain serve, and how much that moves the search: a note no
// task received in UnusedWeeks weeks, 4 unless set, counts as unused, and a finding of the reviewer repeats a note the
// task received when it scores RepeatScore for the finding's file and words, 100 unless set. A note's utility counts what
// tasks and sessions did with it, each mark weighing half every HalfLifeWeeks weeks, 8 unless set; the search moves a
// note's score by its utility, at most SearchWeight of it, 0.2 unless set, or not at all when SearchOff. A note given
// to IgnoredAfter tasks or more, 3 unless set, that it helped none of them counts as ignored, though a session read it.
type NoteUse struct {
	UnusedWeeks   int     `yaml:"unused_weeks,omitempty" json:"unused_weeks,omitempty"`
	RepeatScore   float64 `yaml:"repeat_score,omitempty" json:"repeat_score,omitempty"`
	HalfLifeWeeks int     `yaml:"half_life_weeks,omitempty" json:"half_life_weeks,omitempty"`
	SearchWeight  float64 `yaml:"search_weight,omitempty" json:"search_weight,omitempty"`
	SearchOff     bool    `yaml:"search_off,omitempty" json:"search_off,omitempty"`
	IgnoredAfter  int     `yaml:"ignored_after,omitempty" json:"ignored_after,omitempty"`
}

// What NoteUse is unless kamar.yaml says otherwise, and its bounds.
const (
	DefaultUnusedWeeks   = 4
	MaxUnusedWeeks       = 52
	DefaultRepeatScore   = 100
	MinRepeatScore       = 10
	MaxRepeatScore       = 500
	DefaultHalfLifeWeeks = 8
	MaxHalfLifeWeeks     = 104
	DefaultSearchWeight  = 0.2
	MinSearchWeight      = 0.01
	MaxSearchWeight      = 0.5
	DefaultIgnoredAfter  = 3
	MaxIgnoredAfter      = 100
)

// Weeks is how many weeks without a task that received it leave a note unused.
func (n NoteUse) Weeks() int {
	if n.UnusedWeeks <= 0 {
		return DefaultUnusedWeeks
	}
	return min(n.UnusedWeeks, MaxUnusedWeeks)
}

// Score is the score from which a finding repeats a note. One under MinRepeatScore was set on the scale of the search
// before BM25, where it would make nearly every finding a repeat: it counts as unset.
func (n NoteUse) Score() float64 {
	if n.RepeatScore < MinRepeatScore {
		return DefaultRepeatScore
	}
	return min(max(n.RepeatScore, MinRepeatScore), MaxRepeatScore)
}

// HalfLife is how many weeks a mark of a note takes to weigh half.
func (n NoteUse) HalfLife() int {
	if n.HalfLifeWeeks <= 0 {
		return DefaultHalfLifeWeeks
	}
	return min(n.HalfLifeWeeks, MaxHalfLifeWeeks)
}

// Weight is the most share of its score the search moves a note by for its utility: 0 when SearchOff.
func (n NoteUse) Weight() float64 {
	switch {
	case n.SearchOff:
		return 0
	case n.SearchWeight <= 0:
		return DefaultSearchWeight
	}
	return min(max(n.SearchWeight, MinSearchWeight), MaxSearchWeight)
}

// Ignored is how many tasks a note has to be given to, none using it, to count as ignored.
func (n NoteUse) Ignored() int {
	if n.IgnoredAfter <= 0 {
		return DefaultIgnoredAfter
	}
	return min(n.IgnoredAfter, MaxIgnoredAfter)
}

// Autostart is whether the factory works alone: when On, each automatic task of the backlog starts on its own, in the
// backlog's order, once the tasks it goes after are in, its computer has a free slot and the plan allows it; and the
// manual ones too when Manual. Linear has the issues kamar takes from Linear come in automatic, and GitHub those it
// takes from GitHub. Fallback is where an automatic task runs while the computer it is for is off: "server" for kamar's
// server, the name of another computer,
// or, left empty, nowhere: it waits for its computer.
type Autostart struct {
	On       bool   `yaml:"on,omitempty" json:"on"`
	Manual   bool   `yaml:"manual,omitempty" json:"manual"`
	Linear   bool   `yaml:"linear,omitempty" json:"linear"`
	GitHub   bool   `yaml:"github,omitempty" json:"github"`
	Fallback string `yaml:"fallback,omitempty" json:"fallback"`
}

// FallbackServer is the fallback that runs an automatic task on kamar's server while its computer is off.
const FallbackServer = "server"

// InboxReview is how the review of the inbox puts alike things together and how much of the inbox it reads: Batch is
// the fewest alike things that go in one decision, Small the most lines a pull request in one changes, Max the most
// things it reads, and Notices the most notices not yet read it sums up, the newest; the defaults below unless set.
type InboxReview struct {
	Batch int `yaml:"batch,omitempty" json:"batch,omitempty"`
	Small int `yaml:"small_lines,omitempty" json:"small_lines,omitempty"`
	Max   int `yaml:"max,omitempty" json:"max,omitempty"`
	// Notices is the most notices not yet read the review sums up, the newest of them.
	Notices int `yaml:"notices,omitempty" json:"notices,omitempty"`
}

// What the review of the inbox keeps to unless kamar.yaml says otherwise, and its bounds.
const (
	DefaultReviewBatch = 3
	DefaultReviewSmall = 200
	DefaultReviewMax   = 40
	DefaultReviewNotes = 20
	MaxReviewBatch     = 20
	MaxReviewSmall     = 5000
	MaxReviewMax       = 150
	MaxReviewNotes     = 100
)

// Filled is the review's settings with the defaults where kamar.yaml says nothing, within their bounds.
func (r InboxReview) Filled() InboxReview {
	fill := func(n, def, lo, hi int) int {
		if n == 0 {
			return def
		}
		return min(max(n, lo), hi)
	}
	return InboxReview{Batch: fill(r.Batch, DefaultReviewBatch, 2, MaxReviewBatch), Small: fill(r.Small, DefaultReviewSmall, 1, MaxReviewSmall),
		Max: fill(r.Max, DefaultReviewMax, 1, MaxReviewMax), Notices: fill(r.Notices, DefaultReviewNotes, 1, MaxReviewNotes)}
}

// PullDecisions is what kamar does with the decisions a pull request's brief finds, of the kinds in Kinds, product and
// design unless set: Mode says whether it asks the user, answers each alone with its recommended option, or leaves them.
// Off, from before there were modes, is DecideOff.
type PullDecisions struct {
	Mode  string   `yaml:"mode,omitempty" json:"mode,omitempty"`
	Off   bool     `yaml:"off,omitempty" json:"off,omitempty"`
	Kinds []string `yaml:"kinds,omitempty" json:"kinds,omitempty"`
}

// The modes of PullDecisions: kamar asks the user, answers alone with the recommended option, or does nothing.
const (
	DecideAsk         = "ask"
	DecideRecommended = "recommended"
	DecideOff         = "off"
)

// DecideModes are the modes PullDecisions may have.
var DecideModes = []string{DecideRecommended, DecideAsk, DecideOff}

// Decide is the mode of PullDecisions: DecideRecommended unless set, and DecideOff when Off.
func (p PullDecisions) Decide() string {
	switch {
	case p.Off || p.Mode == DecideOff:
		return DecideOff
	case p.Mode == DecideAsk:
		return DecideAsk
	}
	return DecideRecommended
}

// DecisionKinds are the kinds a decision of a pull request may have, and DefaultDecisionKinds those kamar asks about
// unless kamar.yaml says otherwise.
var (
	DecisionKinds        = []string{"product", "design", "technical"}
	DefaultDecisionKinds = []string{"product", "design"}
)

// Asked are the kinds of decisions kamar asks about or answers alone, none when off.
func (p PullDecisions) Asked() []string {
	if p.Decide() == DecideOff {
		return nil
	}
	var out []string
	for _, k := range p.Kinds {
		if slices.Contains(DecisionKinds, k) && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		return DefaultDecisionKinds
	}
	return out
}

// Diff is how the web shows a change: a file whose diff has more than FoldLines lines comes folded, behind a button
// that shows it; DefaultFoldLines unless set, and a negative number folds none. A file whose path matches one of
// Generated, globs where * stays within a folder and ** crosses folders, comes closed; DefaultGenerated unless set.
type Diff struct {
	FoldLines int      `yaml:"fold_lines,omitempty" json:"fold_lines"`
	Generated []string `yaml:"generated,omitempty" json:"generated"`
}

// DefaultGenerated are the files the web closes by default: lockfiles, snapshots, minified and built files.
var DefaultGenerated = []string{
	"**/go.sum", "**/go.work.sum", "**/package-lock.json", "**/npm-shrinkwrap.json", "**/pnpm-lock.yaml", "**/yarn.lock",
	"**/bun.lock", "**/bun.lockb", "**/Cargo.lock", "**/poetry.lock", "**/uv.lock", "**/Pipfile.lock", "**/Gemfile.lock",
	"**/composer.lock", "**/flake.lock", "**/mix.lock", "**/Package.resolved",
	"**/dist/**", "**/vendor/**", "**/node_modules/**", "**/build/**", "**/__snapshots__/**",
	"**/*.min.js", "**/*.min.css", "**/*.js.map", "**/*.css.map", "**/*.snap",
}

// Closed are the globs of the files the web closes by default.
func (d Diff) Closed() []string {
	if len(d.Generated) == 0 {
		return DefaultGenerated
	}
	return d.Generated
}

// DefaultFoldLines is how many lines a file's diff may have before the web folds it.
const DefaultFoldLines = 600

// Folds is how many lines a file's diff may have before the web folds it, 0 for no limit.
func (d Diff) Folds() int {
	switch {
	case d.FoldLines < 0:
		return 0
	case d.FoldLines == 0:
		return DefaultFoldLines
	}
	return d.FoldLines
}

// LiveChanges is how the computer that runs a task sends kamar what its worktree changes over its base while it runs:
// every Every, 5s unless set, when it changed, with diffs of at most MaxMB megabytes in all, 2 unless set; not at all
// when Off.
type LiveChanges struct {
	Off   bool   `yaml:"off,omitempty" json:"off,omitempty"`
	Every string `yaml:"every,omitempty" json:"every,omitempty"`
	MaxMB int    `yaml:"max_mb,omitempty" json:"max_mb,omitempty"`
}

// What the live changes of a running task keep to unless kamar.yaml says otherwise, and their bounds.
const (
	DefaultLiveEvery = 5 * time.Second
	DefaultLiveMB    = 2
	MinLiveEvery     = 2 * time.Second
	MaxLiveEvery     = 5 * time.Minute
	MaxLiveMB        = 16
)

// Interval is how often a running task's worktree is read, 0 when it is not.
func (l LiveChanges) Interval() time.Duration {
	if l.Off {
		return 0
	}
	d, err := time.ParseDuration(l.Every)
	if err != nil || d <= 0 {
		return DefaultLiveEvery
	}
	return min(max(d, MinLiveEvery), MaxLiveEvery)
}

// Limit is the most bytes of diffs a running task's live changes carry.
func (l LiveChanges) Limit() int {
	mb := l.MaxMB
	if mb <= 0 {
		mb = DefaultLiveMB
	}
	return min(mb, MaxLiveMB) << 20
}

// How often a free computer brings up to date the worktrees it keeps ready, unless kamar.yaml says otherwise, and its
// bounds.
const (
	DefaultReadyEvery = 5 * time.Minute
	MinReadyEvery     = time.Minute
	MaxReadyEvery     = 24 * time.Hour
)

// ReadyInterval is how often a free computer brings up to date the worktrees it keeps ready.
func (c Config) ReadyInterval() time.Duration {
	d, err := time.ParseDuration(c.ReadyEvery)
	if err != nil || d <= 0 {
		return DefaultReadyEvery
	}
	return min(max(d, MinReadyEvery), MaxReadyEvery)
}

// DefaultRounds is the most rounds of a task before it needs a person unless kamar.yaml says otherwise, and MaxRounds
// the most it may say.
const (
	DefaultRounds = 2
	MaxRounds     = 10
)

// ReviewRounds is the most rounds of implementing, checking and reviewing before a task needs a person.
func (c Config) ReviewRounds() int {
	if c.Rounds <= 0 {
		return DefaultRounds
	}
	return min(c.Rounds, MaxRounds)
}

// DefaultBriefWait is how many minutes a pull request of someone else's goes without a push before kamar briefs it,
// unless kamar.yaml says otherwise, and MaxBriefWait the most it may say. DefaultBriefsPerDay is how many briefs of
// each such pull request kamar writes on its own a day, and MaxBriefsPerDay the most it may say.
const (
	DefaultBriefWait    = 30
	MaxBriefWait        = 24 * 60
	DefaultBriefsPerDay = 3
	MaxBriefsPerDay     = 50
)

// DefaultTokenNotice is how many days before a GitHub token of kamar's ends kamar raises an alert, unless kamar.yaml
// says otherwise, and MaxTokenNotice the most it may say.
const (
	DefaultTokenNotice = 7
	MaxTokenNotice     = 90
)

// TokenNotice is how long before a GitHub token of kamar's ends kamar raises an alert.
func (c Config) TokenNotice() time.Duration {
	days := c.GitHubTokenNotice
	if days <= 0 {
		days = DefaultTokenNotice
	}
	return time.Duration(min(days, MaxTokenNotice)) * 24 * time.Hour
}

// BriefQuiet is how long a pull request no task of kamar's made has to go without a push before kamar briefs it on
// its own, so that a run of pushes gets one brief and not one each.
func (c Config) BriefQuiet() time.Duration {
	if c.BriefWait <= 0 {
		return DefaultBriefWait * time.Minute
	}
	return time.Duration(min(c.BriefWait, MaxBriefWait)) * time.Minute
}

// BriefsADay is how many briefs of each pull request no task of kamar's made kamar writes on its own a day.
func (c Config) BriefsADay() int {
	if c.BriefsPerDay <= 0 {
		return DefaultBriefsPerDay
	}
	return min(c.BriefsPerDay, MaxBriefsPerDay)
}

// MinMemory is the least memory limit kamar takes for the tasks of a computer or of its server: less would kill any
// agent.
const MinMemory = 512 << 20

// DefaultOOMScore is the oom_score_adj of what kamar serve starts unless kamar.yaml says otherwise.
const DefaultOOMScore = 500

// OOMScoreAdj is the oom_score_adj of what kamar serve starts, 0 for none.
func (c Config) OOMScoreAdj() int {
	if c.OOMScore == nil {
		return DefaultOOMScore
	}
	return min(max(*c.OOMScore, 0), 1000)
}

// Chat is how the user's conversations with Claude Code run: on one of the user's computers when one has a free
// slot, or else on kamar's server, in up to ServerSlots at once (2 unless set; 0 is the default too, and a negative
// number runs none there). Permission is the permission mode a new one starts in, auto unless set; Idle how long one
// may wait for the user before its Claude Code stops, to start again on the next message, 30m unless set. AttachMB is
// the most megabytes of files a message may carry, 20 unless set; Dictation off hides the microphone of the box,
// which only shows where the browser turns speech into text on the device itself.
type Chat struct {
	ServerSlots int    `yaml:"server_slots,omitempty" json:"server_slots"`
	Permission  string `yaml:"permission,omitempty" json:"permission"`
	Idle        string `yaml:"idle,omitempty" json:"idle"`
	AttachMB    int    `yaml:"attach_mb,omitempty" json:"attach_mb"`
	Dictation   *bool  `yaml:"dictation,omitempty" json:"dictation"`
	// ClaudeConfig is the folder of the Claude Code configuration and login the conversations of kamar's server run with;
	// empty for those of its tasks.
	ClaudeConfig string `yaml:"claude_config,omitempty" json:"claude_config"`
}

// What conversations keep to unless kamar.yaml says otherwise.
const (
	DefaultChatSlots      = 2
	DefaultChatPermission = "auto"
	DefaultChatIdle       = 30 * time.Minute
	DefaultChatAttachMB   = 20
	// MaxChatAttachMB is the most a message may carry, as a computer takes the files of a message with the message.
	MaxChatAttachMB = 40
	// MaxChatSlots is the most conversations kamar's server runs at once.
	MaxChatSlots = 32
)

// PermissionModes are the permission modes of Claude Code a conversation may run in.
var PermissionModes = []string{"auto", "manual", "acceptEdits", "plan", "dontAsk", "bypassPermissions"}

// Slots is how many conversations kamar's server runs at once.
func (c Chat) Slots() int {
	switch {
	case c.ServerSlots < 0:
		return 0
	case c.ServerSlots == 0:
		return DefaultChatSlots
	}
	return min(c.ServerSlots, MaxChatSlots)
}

// Mode is the permission mode a new conversation starts in.
func (c Chat) Mode() string {
	if slices.Contains(PermissionModes, c.Permission) {
		return c.Permission
	}
	return DefaultChatPermission
}

// Quiet is how long a conversation's Claude Code waits for the user before it stops.
func (c Chat) Quiet() time.Duration {
	if d, err := time.ParseDuration(c.Idle); err == nil && d >= time.Minute {
		return d
	}
	return DefaultChatIdle
}

// AttachLimit is the most bytes of files a message to a conversation may carry.
func (c Chat) AttachLimit() int {
	mb := c.AttachMB
	if mb <= 0 {
		mb = DefaultChatAttachMB
	}
	return min(mb, MaxChatAttachMB) << 20
}

// Dictates says whether the box offers dictation where the browser can.
func (c Chat) Dictates() bool { return c.Dictation == nil || *c.Dictation }

// Update is how kamar serve updates itself: when On, it installs the newest version of Repo that Channel says, looking
// every Every, once nothing runs on the server itself; if something still runs there after Wait, the server
// starts nothing of its own for up to MaxHold, while the user's computers go on. API is
// github.com's API, whatever GitHub kamar works with, or another address that stands for it, which gets no token.
type Update struct {
	On bool `yaml:"on,omitempty" json:"on"`
	// Channel is UpdateReleases, for the signed releases v* of Repo, or UpdateMain, for the builds of Branch whose CI
	// passed. Left out, kamar goes on from where the one that runs came, as upgrade.Channel says.
	Channel string `yaml:"channel,omitempty" json:"channel,omitempty"`
	Repo    string `yaml:"repo,omitempty" json:"repo"`
	Branch  string `yaml:"branch,omitempty" json:"branch"`
	Every   string `yaml:"every,omitempty" json:"every"`
	Wait    string `yaml:"wait,omitempty" json:"wait"`
	// MaxHold is the longest kamar keeps its server from starting tasks and conversations while it waits for those
	// that run there to end, to update itself.
	MaxHold string `yaml:"max_hold,omitempty" json:"max_hold"`
	// MachineHold is the longest one of the user's computers that runs an older kamar than the server's takes no new
	// tasks, while it ends those it runs to update itself.
	MachineHold string `yaml:"machine_hold,omitempty" json:"machine_hold"`
	API         string `yaml:"api,omitempty" json:"api,omitempty"`
}

// What update.channel takes.
const (
	UpdateReleases = "releases"
	UpdateMain     = "main"
)

// What kamar serve updates itself from, and how often, unless kamar.yaml says otherwise.
const (
	DefaultUpdateRepo   = "17tayyy/kamar"
	DefaultUpdateBranch = "main"
	DefaultUpdateEvery  = 5 * time.Minute
	DefaultUpdateWait   = 30 * time.Minute
	DefaultUpdateHold   = 15 * time.Minute
	DefaultMachineHold  = time.Hour
)

// From is the repository the builds come from, as owner/name, and their branch.
func (u Update) From() (repo, branch string) {
	repo, branch = u.Repo, u.Branch
	if repo == "" {
		repo = DefaultUpdateRepo
	}
	if branch == "" {
		branch = DefaultUpdateBranch
	}
	return repo, branch
}

// Interval is how often kamar looks for a new build.
func (u Update) Interval() time.Duration {
	if d, err := time.ParseDuration(u.Every); err == nil && d >= time.Minute {
		return d
	}
	return DefaultUpdateEvery
}

// Patience is how long kamar waits for a moment with nothing running on its server before it holds what would start
// there.
func (u Update) Patience() time.Duration {
	if d, err := time.ParseDuration(u.Wait); err == nil && d >= 0 {
		return d
	}
	return DefaultUpdateWait
}

// Hold is the longest kamar holds what would start on its server while it waits to update itself.
func (u Update) Hold() time.Duration {
	if d, err := time.ParseDuration(u.MaxHold); err == nil && d >= 0 {
		return d
	}
	return DefaultUpdateHold
}

// ComputerHold is the longest a computer that runs an older kamar than the server's takes no new tasks, to update.
func (u Update) ComputerHold() time.Duration {
	if d, err := time.ParseDuration(u.MachineHold); err == nil && d >= 0 {
		return d
	}
	return DefaultMachineHold
}

// Learns says whether the agents of tasks say at the end what they learned.
func (c Config) Learns() bool { return c.Learn == nil || *c.Learn }

// How many notes a task may propose from what it learned.
const (
	DefaultLearnNotes = 3
	MaxLearnNotes     = 10
)

// LearnsNotes is the most notes a task proposes from what it learned.
func (c Config) LearnsNotes() int {
	if c.LearnNotes <= 0 {
		return DefaultLearnNotes
	}
	return min(c.LearnNotes, MaxLearnNotes)
}

// ReviewsNotes says whether a reviewer judges what kamar proposes for the brain, the user's own notes included, which
// kamar keeps on its own when it approves it, as it does unless told not to.
func (c Config) ReviewsNotes() bool { return c.ReviewNotes == nil || *c.ReviewNotes }

// FixesCI says whether kamar has a task's agent fix its pull request's failing CI, and its conflicts with its base, on
// its own, as it does unless told not to.
func (c Config) FixesCI() bool { return c.CIFix == nil || *c.CIFix }

// BrainUpkeep is how kamar keeps the user's brain true: whether it checks each note against what it cites on its
// own and has an agent draft the fix of one that no longer holds, which the reviewer of the notes or the user approves;
// how many KB each shelf's MEMORY.md, which kamar writes from the notes, may take; and how many of the notes the
// sessions read most it lists at most. OldFixes is a cap kamar.yaml had before, which kamar reads and drops.
type BrainUpkeep struct {
	Off      bool `yaml:"off,omitempty" json:"off,omitempty"`
	IndexKB  int  `yaml:"index_kb,omitempty" json:"index_kb,omitempty"`
	MostRead int  `yaml:"most_read,omitempty" json:"most_read,omitempty"`
	OldFixes int  `yaml:"fixes_per_day,omitempty" json:"-"`
}

// How many of the notes the sessions read most a shelf's MEMORY.md lists unless kamar.yaml says otherwise, and the
// most it takes.
const (
	DefaultMostRead = 50
	MaxMostRead     = 100
)

// MostReadNotes is how many of the notes the sessions read most each shelf's MEMORY.md lists at most.
func (b BrainUpkeep) MostReadNotes() int {
	if b.MostRead <= 0 {
		return DefaultMostRead
	}
	return min(b.MostRead, MaxMostRead)
}

// The size a shelf's MEMORY.md takes unless kamar.yaml says otherwise, and its bounds: Claude Code reads about 25 KB.
const (
	DefaultIndexKB = 6
	MinIndexKB     = 2
	MaxIndexKB     = 24
)

// IndexBytes is how many bytes each shelf's MEMORY.md may take.
func (b BrainUpkeep) IndexBytes() int {
	if b.IndexKB <= 0 {
		return DefaultIndexKB << 10
	}
	return min(max(b.IndexKB, MinIndexKB), MaxIndexKB) << 10
}

// Librarian is how kamar's librarian keeps each shelf of the brain, once a day at At in the user's time zone: on its own
// it fills the notes' keys, rewrites the descriptions of the notes given often and never used, archives what nobody
// used in IdleWeeks and writes the shelf's map; it proposes merging duplicates, fixing the notes to review and
// rewriting the notes of state, which the reviewer of the notes settles. Its agents go through all there is to do while
// the plan lets them start. OldNotes is a cap kamar.yaml had before, which kamar reads and drops.
type Librarian struct {
	Off       bool   `yaml:"off,omitempty" json:"off,omitempty"`
	At        string `yaml:"at,omitempty" json:"at,omitempty"`
	IdleWeeks int    `yaml:"idle_weeks,omitempty" json:"idle_weeks,omitempty"`
	OldNotes  int    `yaml:"notes_per_day,omitempty" json:"-"`
}

// What Librarian is unless kamar.yaml says otherwise, and its bounds.
const (
	DefaultLibrarianAt = "04:00"
	DefaultIdleWeeks   = 8
	MinIdleWeeks       = 2
	MaxIdleWeeks       = 104
)

// Time is the time of day the librarian comes due, as 04:00.
func (l Librarian) Time() string {
	if checkAt(l.At) != nil {
		return DefaultLibrarianAt
	}
	return l.At
}

// When is the librarian's time as a scheduled task's: every day at Time.
func (l Librarian) When() When {
	return When{Kind: WhenWeek, Days: slices.Clone(Weekdays), At: l.Time()}
}

// Idle is how many weeks nobody has to use a note for the librarian to archive it.
func (l Librarian) Idle() int {
	if l.IdleWeeks <= 0 {
		return DefaultIdleWeeks
	}
	return min(max(l.IdleWeeks, MinIdleWeeks), MaxIdleWeeks)
}

// Project is a group of repositories, such as a product with a backend and a frontend: kamar's apps show one at a
// time, and Strange keeps to one in a conversation about it. Author, when set, is who the commits of its tasks are
// by, as "Name <email>".
type Project struct {
	Name   string `yaml:"name" json:"name"`
	Author string `yaml:"author,omitempty" json:"author"`
}

// IsAuthor says whether author is one git takes for a commit, as "Name <email>".
func IsAuthor(author string) bool { return authorRE.MatchString(author) }

// InProject is the project a repository belongs to: the one it names, or one of its own, named after it.
func (r Repo) InProject() string {
	if r.Project != "" {
		return r.Project
	}
	name := strings.TrimSuffix(filepath.Base(strings.TrimRight(r.Source, "/")), ".git")
	if i := strings.LastIndexAny(name, ":"); i >= 0 {
		name = name[i+1:]
	}
	return name
}

// ProjectOf is the project of the repository at source, empty when kamar does not have it.
func (c Config) ProjectOf(source string) string {
	for _, r := range c.Repos {
		if r.Source == source {
			return r.InProject()
		}
	}
	return ""
}

// ReposOf are the repositories of a project; all of them when project is empty.
func (c Config) ReposOf(project string) []Repo {
	if project == "" {
		return c.Repos
	}
	var out []Repo
	for _, r := range c.Repos {
		if r.InProject() == project {
			out = append(out, r)
		}
	}
	return out
}

// ProjectNames are the projects of the repositories, in the order they first appear.
func (c Config) ProjectNames() []string {
	var out []string
	for _, r := range c.Repos {
		if p := r.InProject(); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// ProjectNamed is what the config says of a project beyond its repositories.
func (c Config) ProjectNamed(name string) Project {
	for _, p := range c.Projects {
		if p.Name == name {
			return p
		}
	}
	return Project{Name: name}
}

// DropEmpty forgets what the config says of a project that has no repository left: there are no empty projects, and who
// signed in it must not sign, without a word, in the next one of that name.
func (c *Config) DropEmpty(name string) {
	if !slices.Contains(c.ProjectNames(), name) {
		c.Projects = slices.DeleteFunc(c.Projects, func(p Project) bool { return p.Name == name })
	}
}

// Voice is how the apps turn speech into text for Strange: an OpenAI-compatible transcription endpoint at URL and,
// when set, the shell command that serves it, which kamar serve keeps running. Language is a hint such as es, empty
// to let the model tell; Send sends what was said as soon as it is written.
type Voice struct {
	URL      string `yaml:"url,omitempty" json:"url"`
	Command  string `yaml:"command,omitempty" json:"command"`
	Language string `yaml:"language,omitempty" json:"language"`
	Send     bool   `yaml:"send,omitempty" json:"send"`
	// Without are the user's computers that do not transcribe for kamar, though they could. With no URL, kamar sends
	// what the user says to one of the others that is on.
	Without []string `yaml:"without,omitempty" json:"without"`
}

// Notify is what kamar tells the user about with a notification, on the devices that take them: everything but
// what is in Off, which has the types of NoticeTypes and, for all the types of one, the kinds of NotifyKinds. Contact is who the push services may write to about kamar's notifications; they ask every server
// for one. Summary is the time of day, such as 09:00 where the user is, of the summary of what merged by itself and
// what waits for the user; none when empty or SummaryOff. Release is when kamar tells
// about each repository's next release.
type Notify struct {
	Off     []string      `yaml:"off,omitempty" json:"off"`
	Contact string        `yaml:"contact,omitempty" json:"contact"`
	Summary string        `yaml:"summary,omitempty" json:"summary"`
	Release ReleaseNotify `yaml:"release,omitempty" json:"release"`
	// Webhook and Desktop are channels kamar tells the same things on besides the devices that take notifications.
	Webhook Webhook `yaml:"webhook,omitempty" json:"webhook"`
	Desktop Desktop `yaml:"desktop,omitempty" json:"desktop"`
}

// Webhook is where kamar posts each notice as JSON, none when URL is empty; with a Secret, the body is signed with
// HMAC-SHA256 in the X-Kamar-Signature header. The apps never see the secret.
type Webhook struct {
	URL    string `yaml:"url,omitempty" json:"url"`
	Secret string `yaml:"secret,omitempty" json:"secret"`
}

// Desktop is a notification of the system on each computer that runs kamar worker, when On: notify-send on Linux,
// osascript on macOS and a toast on Windows, or Command, which gets the title and the body as its two last arguments.
type Desktop struct {
	On      bool   `yaml:"on,omitempty" json:"on"`
	Command string `yaml:"command,omitempty" json:"command"`
}

// ReleaseNotify is when kamar tells the user what the next release of each repository carries: each week on Day at
// At, in the user's time zone, DefaultReleaseDay and DefaultReleaseAt when empty and none with Day off; and once, until
// the next release, when it carries more than Pulls pull requests or its oldest has waited more than Days days,
// DefaultReleasePulls and DefaultReleaseDays when left out and never when 0.
type ReleaseNotify struct {
	Day   string `yaml:"day,omitempty" json:"day"`
	At    string `yaml:"at,omitempty" json:"at"`
	Pulls *int   `yaml:"pulls,omitempty" json:"pulls"`
	Days  *int   `yaml:"days,omitempty" json:"days"`
}

// What kamar tells about the next release when kamar.yaml says nothing else.
const (
	DefaultReleaseDay   = "mon"
	DefaultReleaseAt    = "09:00"
	DefaultReleasePulls = 10
	DefaultReleaseDays  = 7
	ReleaseWeeklyOff    = "off"
)

// Weekly is when the weekly notice of the next releases comes due, and false when the user turned it off.
func (r ReleaseNotify) Weekly() (When, bool) {
	day, at := strings.ToLower(strings.TrimSpace(r.Day)), strings.TrimSpace(r.At)
	if day == ReleaseWeeklyOff {
		return When{}, false
	}
	if day == "" {
		day = DefaultReleaseDay
	}
	if at == "" {
		at = DefaultReleaseAt
	}
	w := When{Kind: WhenWeek, Days: []string{day}, At: at}
	return w, w.Check() == nil
}

// PullsOver is how many pull requests the next release may carry before kamar tells, 0 for never.
func (r ReleaseNotify) PullsOver() int {
	if r.Pulls == nil {
		return DefaultReleasePulls
	}
	return max(*r.Pulls, 0)
}

// DaysOver is how many days the oldest pull request of the next release may wait before kamar tells, 0 for never.
func (r ReleaseNotify) DaysOver() int {
	if r.Days == nil {
		return DefaultReleaseDays
	}
	return max(*r.Days, 0)
}

func (r ReleaseNotify) check() error {
	if d := strings.ToLower(strings.TrimSpace(r.Day)); d != "" && d != ReleaseWeeklyOff && !slices.Contains(Weekdays, d) {
		return fmt.Errorf("notify.release.day %q: say a day of the week, as %s, or %s", r.Day, strings.Join(Weekdays, ", "), ReleaseWeeklyOff)
	}
	if r.At != "" {
		if err := checkAt(r.At); err != nil {
			return fmt.Errorf("notify.release.%w", err)
		}
	}
	if (r.Pulls != nil && *r.Pulls < 0) || (r.Days != nil && *r.Days < 0) {
		return errors.New("notify.release: pulls and days are a number, 0 for never")
	}
	return nil
}

// DefaultSummary is the time the apps give the daily summary as the user turns it on, and SummaryOff says it is off.
const (
	DefaultSummary = "09:00"
	SummaryOff     = "off"
)

// SummaryAt is the hour and minute of the daily summary, and false unless the user gave it a time.
func (n Notify) SummaryAt() (hour, minute int, on bool) {
	t, err := time.Parse("15:04", n.Summary)
	if err != nil {
		return 0, 0, false
	}
	return t.Hour(), t.Minute(), true
}

// What kamar can notify about: tasks that finish, work Strange proposes, conversations that ask the user something,
// guards that went off, digests, and Strange's answers.
const (
	NotifyGuards    = "guards"
	NotifyTasks     = "tasks"
	NotifyProposals = "proposals"
	NotifyChats     = "chats"
	NotifyReleases  = "releases"
	NotifyDigests   = "digests"
	NotifyReplies   = "replies"
)

// NotifyKinds are the kinds of notifications, in the order the apps show them. Digests and Strange's answers were
// kinds too, before kamar's chat moved to Claude Code: a kamar.yaml that turns them off still loads.
var NotifyKinds = []string{NotifyTasks, NotifyProposals, NotifyChats, NotifyReleases, NotifyGuards}

// The types of notice, each with a switch of its own. Those of proposals, conversations and releases are the kinds of
// before under the same name.
const (
	NoticeSerious  = "serious"      // an error in production, or a secret kamar cut on its way elsewhere
	NoticeQuestion = "question"     // a task asks, or leaves a decision
	NoticeSecret   = "secret"       // a task waits for a secret only the user has
	NoticePull     = "pull"         // a pull request waits for the user's OK
	NoticeFailed   = "failed"       // a task did not work out
	NoticeReport   = "report"       // a report is ready, one asked for on its own or of a scheduled task or a guard
	NoticeStart    = "start"        // a task waits for the user's OK to start
	NoticeGuards   = "other_guards" // the guards that are not of errors
)

// NoticeTypes are the types of notice, in the order the apps show them.
var NoticeTypes = []string{NoticeSerious, NoticeQuestion, NoticeSecret, NoticePull, NoticeFailed, NoticeReport, NoticeStart,
	NotifyProposals, NotifyChats, NoticeGuards, NotifyReleases}

// NoticeKind is the kind of notification of before a type of notice goes with.
func NoticeKind(typ string) string {
	switch typ {
	case NoticeSerious, NoticeGuards:
		return NotifyGuards
	case NoticeQuestion, NoticeSecret, NoticePull, NoticeFailed, NoticeReport, NoticeStart:
		return NotifyTasks
	}
	return typ
}

// Wants says whether the user wants notices of a type.
func (n Notify) Wants(typ string) bool {
	return !slices.Contains(n.Off, typ) && !slices.Contains(n.Off, NoticeKind(typ))
}

// Types says of each type of notice whether it is on.
func (n Notify) Types() map[string]bool {
	out := map[string]bool{}
	for _, t := range NoticeTypes {
		out[t] = n.Wants(t)
	}
	return out
}

// OffKinds are the kinds of notification with every type off.
func (n Notify) OffKinds() []string {
	return slices.DeleteFunc(slices.Clone(NotifyKinds), func(kind string) bool {
		return slices.ContainsFunc(NoticeTypes, func(t string) bool { return NoticeKind(t) == kind && n.Wants(t) })
	})
}

// Switched is n.Off once the user leaves off as the kinds that are off, unless it is nil, and turns each type of on on or
// off. A kind that is off already stays so and one that is not changes only by coming in off, so that an app that knows
// the kinds alone, and sends them all each time, turns on no type the user turned off on its own.
func (n Notify) Switched(off []string, on map[string]bool) ([]string, error) {
	types := n.Types()
	if off != nil {
		for _, k := range off {
			if !slices.Contains(NotifyKinds, k) && k != NotifyDigests && k != NotifyReplies {
				return nil, fmt.Errorf("notify.off: %q is not a kind of notification; they are %s", k, strings.Join(NotifyKinds, ", "))
			}
		}
		was := n.OffKinds()
		for t := range types {
			switch kind := NoticeKind(t); {
			case slices.Contains(off, kind):
				types[t] = false
			case slices.Contains(was, kind):
				types[t] = true
			}
		}
	}
	for t, wants := range on {
		if !slices.Contains(NoticeTypes, t) {
			return nil, fmt.Errorf("notify.on: %q is not a type of notice; they are %s", t, strings.Join(NoticeTypes, ", "))
		}
		types[t] = wants
	}
	var out []string
	for _, k := range NotifyKinds {
		its := slices.DeleteFunc(slices.Clone(NoticeTypes), func(t string) bool { return NoticeKind(t) != k })
		quiet := slices.DeleteFunc(slices.Clone(its), func(t string) bool { return types[t] })
		if len(quiet) == len(its) {
			quiet = []string{k}
		}
		out = append(out, quiet...)
	}
	for _, k := range n.Off {
		if k == NotifyDigests || k == NotifyReplies {
			out = append(out, k)
		}
	}
	return out, nil
}

// Strange is how the orchestrator runs: its model and effort, Claude Code's when empty, the language it answers in
// when the user has not written in one, as with a digest nobody asked for in words, and the user's time zone, such
// as Europe/Madrid, which it tells times in and digests keep the hours of; the server's when empty.
type Strange struct {
	Model    string `yaml:"model,omitempty" json:"model"`
	Effort   string `yaml:"effort,omitempty" json:"effort"`
	Language string `yaml:"language,omitempty" json:"language"`
	Zone     string `yaml:"zone,omitempty" json:"zone"`
}

// Digest is one that kamar serve has Strange write on its own: what to tell, in the user's words, and when, either
// at a time of day on some days of the week, every day when Days is empty, or every so often.
type Digest struct {
	Name  string   `yaml:"name,omitempty" json:"name"`
	Ask   string   `yaml:"ask,omitempty" json:"ask"`
	At    string   `yaml:"at,omitempty" json:"at"`
	Days  []string `yaml:"days,omitempty" json:"days"`
	Every string   `yaml:"every,omitempty" json:"every"`
	// Project, when set, keeps the digest to that project's repositories.
	Project string `yaml:"project,omitempty" json:"project"`
}

// Weekdays are the names Days takes.
var Weekdays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// DefaultLabel is the label that hands an issue to kamar unless kamar.yaml says another.
const DefaultLabel = "kamar"

// Linear is how kamar takes issues, from Linear or from GitHub: the label that hands an issue to kamar, and how often it
// looks.
type Linear struct {
	Label string `yaml:"label,omitempty" json:"label"`
	Every string `yaml:"every,omitempty" json:"every"`
	// Plan, when false, has the task of an issue be the issue as it is; otherwise a planner makes it a task ready for
	// an agent before its first round, or has it wait for the user when the issue is not ready.
	Plan *bool `yaml:"plan,omitempty" json:"plan,omitempty"`
}

// Plans says whether a planner makes the task of each issue kamar takes before its first round, as it does unless
// told not to.
func (l Linear) Plans() bool { return l.Plan == nil || *l.Plan }

// DefaultIssuesEvery is how often kamar looks for labeled issues unless kamar.yaml says.
const DefaultIssuesEvery = 2 * time.Minute

// Interval is how often kamar looks for labeled issues.
func (l Linear) Interval() time.Duration {
	if d, err := time.ParseDuration(l.Every); err == nil {
		return d
	}
	return DefaultIssuesEvery
}

func (l Linear) check(name string) error {
	if l.Every == "" {
		return nil
	}
	if d, err := time.ParseDuration(l.Every); err != nil || d < 30*time.Second {
		return fmt.Errorf("%s.every %q: give a duration of at least 30s, such as 2m", name, l.Every)
	}
	return nil
}

// Where the issues of a repository come from, as Repo.Issues says.
const (
	IssuesGitHub = "github"
	IssuesLinear = "linear"
)

// IssuesFrom is where the issues of the repository come from: what Issues says or, left out, Linear when it names a team
// there and GitHub when it does not.
func (r Repo) IssuesFrom() string {
	switch {
	case r.Issues != "":
		return r.Issues
	case r.Linear.Team != "":
		return IssuesLinear
	}
	return IssuesGitHub
}

// AnyFromLinear says whether issues of Linear may be of one of the repositories: they may unless each says GitHub.
func AnyFromLinear(repos []Repo) bool {
	return len(repos) == 0 || slices.ContainsFunc(repos, func(r Repo) bool { return r.Issues != IssuesGitHub })
}

// LinearTeam is the team of Linear whose issues are the repository's, or empty when they come from GitHub.
func (r Repo) LinearTeam() string {
	if r.IssuesFrom() != IssuesLinear {
		return ""
	}
	return r.Linear.Team
}

// Repo is a repository kamar works on: where it is, as a path that may start with ~/ or a URL git can clone, the
// gates that judge its tasks, and the Linear issues that are its tasks. Each gate is NAME=COMMAND, a bare COMMAND, or
// NAME[GLOB,GLOB]=COMMAND for one that runs only when a task touches those paths, such as test[backend/**]=make test.
type Repo struct {
	Source string `yaml:"source,omitempty" json:"source"`
	// GitHub is the repository on GitHub, as owner/name, that a repository whose Source is a folder is of: kamar notes
	// it from the folder's origin when it adds it, and pushes the branches of conversations in the folder only there,
	// whatever an agent sets its origin to.
	GitHub  string   `yaml:"github,omitempty" json:"github,omitempty"`
	Project string   `yaml:"project,omitempty" json:"project"`
	Base    string   `yaml:"base,omitempty" json:"base"`
	Gates   []string `yaml:"gates,omitempty" json:"gates"`
	// Setup is a shell command that readies each new worktree before its agent starts, such as copying a .env and
	// installing dependencies; it gets KAMAR_WORKTREE, KAMAR_CLONE, KAMAR_TASK and a free KAMAR_PORT, but no KAMAR_TASK in
	// a worktree made ready.
	Setup string `yaml:"setup,omitempty" json:"setup"`
	// Ready, unless false, has each computer that has a clone of a repository with a setup keep a worktree of its base
	// ready while it is free, with the setup run, for its next task to start on. Deps are the files whose change makes a
	// ready worktree brought up to date run the setup again, by name or by path from the root, where * matches within a
	// name; DefaultDeps when empty.
	Ready *bool    `yaml:"ready,omitempty" json:"ready,omitempty"`
	Deps  []string `yaml:"deps,omitempty" json:"deps"`
	// Verify says how to try a change end to end in this repository, as a person would, beyond its tests: what to
	// start and what to look at. The agent does it before it finishes, and says what it saw.
	Verify string `yaml:"verify,omitempty" json:"verify"`
	// Issues is where the repository's issues come from: IssuesGitHub or IssuesLinear or, left out, what IssuesFrom says.
	Issues  string     `yaml:"issues,omitempty" json:"issues"`
	Linear  LinearRepo `yaml:"linear,omitempty" json:"linear"`
	Release Release    `yaml:"release,omitempty" json:"release"`
	// Briefs says when kamar briefs the repository's pull requests: on its own (BriefsAuto), only when the user asks
	// (BriefsAsk), or, left empty, on its own if the repository is private and when asked if it is public, where
	// anyone can open a pull request.
	Briefs string `yaml:"briefs,omitempty" json:"briefs"`
	// AutoMerge says whether kamar merges on its own the pull requests of its tasks that meet every safe condition
	// (AutoMergeSafe), or never (AutoMergeOff, or left empty). AutoMergeProtected, when set, replaces the paths such a
	// pull request may not touch, and AutoMergeLines how many lines it may change at most.
	AutoMerge          string   `yaml:"automerge,omitempty" json:"automerge"`
	AutoMergeProtected []string `yaml:"automerge_protected,omitempty" json:"automerge_protected"`
	AutoMergeLines     int      `yaml:"automerge_lines,omitempty" json:"automerge_lines"`
	// MCP are the MCP servers the agents of the repository's tasks may use.
	MCP []MCPServer `yaml:"mcp_servers,omitempty" json:"mcp_servers"`
	// Secrets are where each secret of the repository that has hosts goes: its tasks get a marker instead of its value,
	// which kamar puts in only on requests to those hosts. One that is not here reaches them as it is.
	Secrets []secretproxy.Use `yaml:"secrets,omitempty" json:"secrets,omitempty"`
	// Fixes, unless false, has the pull request of a task with an issue end its description with "Fixes <issue>", for
	// GitHub to close it on merge. Off where the issue is linked otherwise, as Linear does by the branch's name.
	Fixes *bool `yaml:"fixes,omitempty" json:"fixes,omitempty"`
	// Public has kamar write on GitHub for anyone to read in the repository, whatever GitHub says of it: its tasks'
	// branches, commits and pull requests, its reverts and the drafts of its decisions, as on a public repository. It is
	// for a repository about to be opened, so that nothing it is not meant to show stays in it. What depends on who may
	// read it or open pull requests in it, such as briefing them on its own, still goes by what GitHub says.
	Public bool `yaml:"public,omitempty" json:"public,omitempty"`
}

// SecretUses are where the secrets with hosts of the repository at source go.
func (c Config) SecretUses(source string) []secretproxy.Use {
	for _, r := range c.Repos {
		if r.Source == source {
			return r.Secrets
		}
	}
	return nil
}

// MCPServer is an MCP server the agents of a repository's tasks may use: one reached by HTTP at URL (MCPHTTP), or one
// they start with Command and Args (MCPStdio). The values of Headers, for HTTP, and of Env, for stdio, may name
// secrets of kamar's of the repository as ${NAME}, which kamar puts in only when the agent runs.
type MCPServer struct {
	Name    string            `yaml:"name" json:"name"`
	Type    string            `yaml:"type" json:"type"`
	URL     string            `yaml:"url,omitempty" json:"url,omitempty"`
	Command string            `yaml:"command,omitempty" json:"command,omitempty"`
	Args    []string          `yaml:"args,omitempty" json:"args,omitempty"`
	Headers map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	Env     map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
}

// The types of MCP server kamar gives its agents.
const (
	MCPHTTP  = "http"
	MCPStdio = "stdio"
)

var (
	mcpNameRE   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	mcpSecretRE = regexp.MustCompile(`\$\{([^}]*)\}`)
	headerRE    = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
	envNameRE   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Secrets are the names of the secrets the server's headers and env name, in order and once each.
func (m MCPServer) Secrets() []string {
	var out []string
	for _, vals := range []map[string]string{m.Headers, m.Env} {
		for _, k := range sortedKeys(vals) {
			for _, sm := range mcpSecretRE.FindAllStringSubmatch(vals[k], -1) {
				if !slices.Contains(out, sm[1]) {
					out = append(out, sm[1])
				}
			}
		}
	}
	return out
}

// Resolved is the server as Claude Code's --mcp-config takes it, with the secrets it names put in from secrets; it
// fails on the first one secrets lacks, naming it.
func (m MCPServer) Resolved(secrets map[string]string) (map[string]any, error) {
	var missing string
	fill := func(vals map[string]string) map[string]string {
		if len(vals) == 0 {
			return nil
		}
		out := make(map[string]string, len(vals))
		for k, v := range vals {
			out[k] = mcpSecretRE.ReplaceAllStringFunc(v, func(ref string) string {
				name := ref[2 : len(ref)-1]
				val := secrets[name]
				if val == "" && missing == "" {
					missing = name
				}
				return val
			})
		}
		return out
	}
	s := map[string]any{"type": m.Type}
	if m.Type == MCPHTTP {
		s["url"] = m.URL
		if h := fill(m.Headers); h != nil {
			s["headers"] = h
		}
	} else {
		s["command"] = m.Command
		s["args"] = append([]string{}, m.Args...)
		if e := fill(m.Env); e != nil {
			s["env"] = e
		}
	}
	if missing != "" {
		return nil, &MissingSecret{Server: m.Name, Name: missing}
	}
	return s, nil
}

// MissingSecret is a secret an MCP server names that the repository does not have.
type MissingSecret struct{ Server, Name string }

func (e *MissingSecret) Error() string {
	return fmt.Sprintf("the MCP server %s needs the secret %s, which the repository does not have", e.Server, e.Name)
}

func (m MCPServer) check() error {
	switch {
	case !mcpNameRE.MatchString(m.Name):
		return fmt.Errorf("name %q: give it a name of letters, digits, - and _, such as errors", m.Name)
	case m.Type != MCPHTTP && m.Type != MCPStdio:
		return fmt.Errorf("%s: type %q: say %s or %s", m.Name, m.Type, MCPHTTP, MCPStdio)
	case m.Type == MCPHTTP && !strings.HasPrefix(m.URL, "https://") && !strings.HasPrefix(m.URL, "http://"):
		return fmt.Errorf("%s: url %q: give its address, starting with https://", m.Name, m.URL)
	case m.Type == MCPHTTP && (m.Command != "" || len(m.Args) > 0 || len(m.Env) > 0):
		return fmt.Errorf("%s: an http server has a url and headers, not a command, args or env", m.Name)
	case m.Type == MCPStdio && strings.TrimSpace(m.Command) == "":
		return fmt.Errorf("%s: give the command that starts it", m.Name)
	case m.Type == MCPStdio && (m.URL != "" || len(m.Headers) > 0):
		return fmt.Errorf("%s: a stdio server has a command, args and env, not a url or headers", m.Name)
	}
	for k, v := range m.Headers {
		if !headerRE.MatchString(k) {
			return fmt.Errorf("%s: %q is not the name of a header", m.Name, k)
		}
		if strings.ContainsAny(v, "\r\n") {
			return fmt.Errorf("%s: header %s: its value is one line", m.Name, k)
		}
	}
	for k := range m.Env {
		if !envNameRE.MatchString(k) {
			return fmt.Errorf("%s: %q is not the name of an environment variable", m.Name, k)
		}
	}
	for _, vals := range []map[string]string{m.Headers, m.Env} {
		for _, v := range vals {
			for _, sm := range mcpSecretRE.FindAllStringSubmatch(v, -1) {
				if !secretNameRE.MatchString(sm[1]) {
					return fmt.Errorf("%s: ${%s}: name a secret of the repository, such as ${ERRORS_TOKEN}", m.Name, sm[1])
				}
			}
		}
	}
	return nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// The ways a repository's pull requests get briefed.
const (
	BriefsAuto = "auto"
	BriefsAsk  = "ask"
)

// The ways kamar merges the pull requests of its tasks on its own.
const (
	AutoMergeOff  = "off"
	AutoMergeSafe = "safe"
)

// DefaultProtected are the paths a pull request merged on its own may not touch, unless the repository says others:
// the files of its CI and of its deploy, whatever the repository is. The paths that matter to one repository only, such
// as where it keeps its secrets, go in its automerge_protected in kamar.yaml.
var DefaultProtected = []string{".github/**", ".gitlab-ci.yml", ".circleci/**", "scripts/deploy*"}

// DefaultAutoMergeLines is how many lines, added and removed, a pull request merged on its own may change at most.
const DefaultAutoMergeLines = 400

// DefaultDeps are the files whose change makes a ready worktree run its setup again, unless the repository says others:
// the lock files and lists of dependencies of the usual package managers.
var DefaultDeps = []string{"uv.lock", "poetry.lock", "Pipfile.lock", "requirements*.txt", "package-lock.json", "pnpm-lock.yaml",
	"yarn.lock", "bun.lockb", "go.sum", "Cargo.lock", "Gemfile.lock", "composer.lock"}

// GatesOf are the gates of the repository at source, and whether kamar.yaml has it.
func (c Config) GatesOf(source string) ([]gates.Gate, bool) {
	for _, r := range c.Repos {
		if r.Source == source {
			return gates.Parse(r.Gates), true
		}
	}
	return nil, false
}

// KeepsReady says whether computers keep a worktree of the repository ready for its next task: it has a setup, and
// ready is not off.
func (r Repo) KeepsReady() bool { return r.Setup != "" && (r.Ready == nil || *r.Ready) }

// LinksFixes says whether the pull request of a task of the repository with an issue says "Fixes <issue>": unless
// fixes is off.
func (r Repo) LinksFixes() bool { return r.Fixes == nil || *r.Fixes }

// DepFiles are the files whose change makes a ready worktree of the repository run its setup again.
func (r Repo) DepFiles() []string {
	if len(r.Deps) > 0 {
		return r.Deps
	}
	return DefaultDeps
}

// MergesSafe says whether kamar merges on its own the pull requests of its tasks that meet every safe condition.
func (r Repo) MergesSafe() bool { return r.AutoMerge == AutoMergeSafe }

// Protected are the paths a pull request of the repository merged on its own may not touch.
func (r Repo) Protected() []string {
	if len(r.AutoMergeProtected) > 0 {
		return r.AutoMergeProtected
	}
	return DefaultProtected
}

// MaxLines is how many lines a pull request of the repository merged on its own may change at most.
func (r Repo) MaxLines() int {
	if r.AutoMergeLines > 0 {
		return r.AutoMergeLines
	}
	return DefaultAutoMergeLines
}

// Release says how a repository reaches production: with a tag that matches Tags, "v*" when neither is set, or with
// every merge into Branch. Sections and Files say what the page of the next release shows of each pull request: the
// sections of its description with these headings, such as the steps to deploy, and the files it touches that match
// these patterns, where ** spans folders, such as scripts to run.
type Release struct {
	Tags     string   `yaml:"tags,omitempty" json:"tags"`
	Branch   string   `yaml:"branch,omitempty" json:"branch"`
	Sections []string `yaml:"sections,omitempty" json:"sections"`
	Files    []string `yaml:"files,omitempty" json:"files"`
	// OnMerge says each merge into the main branch reaches production on its own once its CI passes, so the repository
	// has no next release; left out, it is on only for the repository kamar updates itself from.
	OnMerge *bool `yaml:"on_merge,omitempty" json:"on_merge,omitempty"`
	// Notify, when false, keeps kamar from telling the user on its own about the repository's next release.
	Notify *bool `yaml:"notify,omitempty" json:"notify,omitempty"`
}

// TagPattern is the pattern of the tags of the repository's releases, "v*" unless Tags says another.
func (r Release) TagPattern() string {
	if r.Tags == "" {
		return "v*"
	}
	return r.Tags
}

// Notifies says whether kamar tells the user on its own about the repository's next release, as it does unless off.
func (r Release) Notifies() bool { return r.Notify == nil || *r.Notify }

// ShipsOnMerge says whether the repository r, named owner/name, reaches production with each merge, as its
// release.on_merge says or, left out, when it is the repository kamar updates itself from, unless it takes only its
// releases.
func (c Config) ShipsOnMerge(r Repo, name string) bool {
	if r.Release.OnMerge != nil {
		return *r.Release.OnMerge
	}
	from, _ := c.Update.From()
	if name == "" || !strings.EqualFold(name, from) {
		return false
	}
	channel := c.Update.Channel
	if c.follows != nil {
		channel = c.follows(c.Update)
	}
	return channel != UpdateReleases
}

// LinearRepo picks a repository's issues: those of a team, and of one project when Project is set. Started and Review
// name the states an issue moves to when kamar takes it and when its pull request is open; empty, it stays where it is.
type LinearRepo struct {
	Team    string `yaml:"team,omitempty" json:"team"`
	Project string `yaml:"project,omitempty" json:"project"`
	Started string `yaml:"started,omitempty" json:"started"`
	Review  string `yaml:"review,omitempty" json:"review"`
}

// Dir is kamar's config folder: kamar in the user's config folder.
func Dir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "kamar"), nil
}

// Load reads kamar.yaml from the config folder; a missing file is an empty config.
func Load() (Config, error) {
	dir, err := Dir()
	if err != nil {
		return Config{}, err
	}
	return LoadFile(filepath.Join(dir, "kamar.yaml"))
}

// LoadFile reads a config file; a missing file is an empty config.
func LoadFile(path string) (Config, error) {
	c := Config{Linear: Linear{Label: DefaultLabel}, GitHub: OnGitHub{Linear: Linear{Label: DefaultLabel}}}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.normalize(); err != nil {
		return c, err
	}
	if err := c.check(); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// normalize writes a source in the home folder as a full path, gives the label its default and drops the caps on
// keeping the brain that kamar.yaml no longer has.
func (c *Config) normalize() error {
	c.Brain.OldFixes, c.Librarian.OldNotes = 0, 0
	for i, r := range c.Repos {
		c.Repos[i].Source = strings.TrimSpace(r.Source)
		if rest, ok := strings.CutPrefix(c.Repos[i].Source, "~/"); ok {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			c.Repos[i].Source = filepath.Join(home, rest)
		}
	}
	for _, l := range []*Linear{&c.Linear, &c.GitHub.Linear} {
		if strings.TrimSpace(l.Label) == "" {
			l.Label = DefaultLabel
		}
	}
	return nil
}

// check says what makes a config one kamar cannot work with.
func (c *Config) check() error {
	if err := c.GitHub.Check(); err != nil {
		return err
	}
	if err := c.Agents.Check(); err != nil {
		return err
	}
	if p := c.PromptNotes; p.Max < 0 || p.Max > MaxPromptNotes || p.MinScore != 0 && (p.MinScore < MinPromptScore || p.MinScore > MaxPromptScore) ||
		p.BestShare != 0 && (p.BestShare < MinPromptShare || p.BestShare > MaxPromptShare) {
		return fmt.Errorf("prompt_notes: max goes from 1 to %d, min_score from %d to %d and best_share from %g to %g",
			MaxPromptNotes, MinPromptScore, MaxPromptScore, float64(MinPromptShare), float64(MaxPromptShare))
	}
	if d, err := time.ParseDuration(c.ReadyEvery); c.ReadyEvery != "" && (err != nil || d < MinReadyEvery || d > MaxReadyEvery) {
		return fmt.Errorf("ready_every %q: say a time from 1m to 24h, such as 10m", c.ReadyEvery)
	}
	if c.Rounds < 0 || c.Rounds > MaxRounds {
		return fmt.Errorf("rounds goes from 1 to %d", MaxRounds)
	}
	if c.BriefWait < 0 || c.BriefWait > MaxBriefWait {
		return fmt.Errorf("brief_wait goes from 1 to %d minutes", MaxBriefWait)
	}
	if c.BriefsPerDay < 0 || c.BriefsPerDay > MaxBriefsPerDay {
		return fmt.Errorf("briefs_per_day goes from 1 to %d", MaxBriefsPerDay)
	}
	if c.GitHubTokenNotice < 0 || c.GitHubTokenNotice > MaxTokenNotice {
		return fmt.Errorf("github_token_notice goes from 1 to %d days", MaxTokenNotice)
	}
	seen := map[string]bool{}
	for i, r := range c.Repos {
		if r.Source == "" {
			return fmt.Errorf("repo %d has no source", i+1)
		}
		if r.Briefs != "" && r.Briefs != BriefsAuto && r.Briefs != BriefsAsk {
			return fmt.Errorf("%s: briefs %q: say auto, ask, or leave it out", r.Source, r.Briefs)
		}
		if r.AutoMerge != "" && r.AutoMerge != AutoMergeOff && r.AutoMerge != AutoMergeSafe {
			return fmt.Errorf("%s: automerge %q: say off or safe", r.Source, r.AutoMerge)
		}
		if r.Issues != "" && r.Issues != IssuesGitHub && r.Issues != IssuesLinear {
			return fmt.Errorf("%s: issues %q: say github, linear, or leave it out", r.Source, r.Issues)
		}
		if r.AutoMergeLines < 0 {
			return fmt.Errorf("%s: automerge_lines %d: give how many lines at most, or leave it out", r.Source, r.AutoMergeLines)
		}
		for _, g := range gates.Parse(r.Gates) {
			if bad := g.BadPath(); bad != "" {
				return fmt.Errorf("%s: gate %s: %q is not a path or a glob such as backend/**", r.Source, g.Name, bad)
			}
		}
		servers := map[string]bool{}
		for _, m := range r.MCP {
			if err := m.check(); err != nil {
				return fmt.Errorf("%s: mcp_servers: %w", r.Source, err)
			}
			if servers[m.Name] {
				return fmt.Errorf("%s: two MCP servers are named %q", r.Source, m.Name)
			}
			servers[m.Name] = true
		}
		hosted := map[string]bool{}
		for i, u := range r.Secrets {
			if u.Name == "" {
				return fmt.Errorf("%s: secrets: number %d has no name", r.Source, i+1)
			}
			if err := u.Check(); err != nil {
				return fmt.Errorf("%s: secrets: %s: %w", r.Source, u.Name, err)
			}
			if hosted[u.Name] {
				return fmt.Errorf("%s: secrets: %s is listed twice", r.Source, u.Name)
			}
			hosted[u.Name] = true
		}
		if seen[r.Source] {
			return fmt.Errorf("%s is listed twice", r.Source)
		}
		seen[r.Source] = true
	}
	projects := map[string]bool{}
	for i, p := range c.Projects {
		switch {
		case strings.TrimSpace(p.Name) == "":
			return fmt.Errorf("project %d has no name", i+1)
		case projects[p.Name]:
			return fmt.Errorf("two projects are named %q", p.Name)
		case p.Author != "" && !IsAuthor(p.Author):
			return fmt.Errorf("project %s: author %q: write it as \"Name <email>\"", p.Name, p.Author)
		}
		projects[p.Name] = true
	}
	if err := c.Linear.check("linear"); err != nil {
		return err
	}
	if err := c.GitHub.check("github"); err != nil {
		return err
	}
	if a := c.Address; a != "" {
		if u, err := url.Parse(a); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || strings.Trim(u.Path, "/") != "" {
			return fmt.Errorf("address %q: give where kamar is opened, such as https://kamar.example.com", a)
		}
	}
	if f := c.Autostart.Fallback; f != "" && f != FallbackServer && !machineRE.MatchString(f) {
		return fmt.Errorf("autostart.fallback %q: say %s or the name of one of your computers", f, FallbackServer)
	}
	if r := c.Update.Repo; r != "" && !updateRepoRE.MatchString(r) {
		return fmt.Errorf("update.repo %q: give a repository on GitHub as owner/name, such as %s", r, DefaultUpdateRepo)
	}
	if ch := c.Update.Channel; ch != "" && ch != UpdateReleases && ch != UpdateMain {
		return fmt.Errorf("update.channel %q: say %s, for the signed releases, or %s, for each build of main", ch, UpdateReleases, UpdateMain)
	}
	if c.Update.Channel == UpdateReleases && c.Update.Branch != "" {
		return fmt.Errorf("update.branch %q: only update.channel %s follows a branch; leave one of the two out", c.Update.Branch, UpdateMain)
	}
	if e := c.Update.Every; e != "" {
		if d, err := time.ParseDuration(e); err != nil || d < time.Minute {
			return fmt.Errorf("update.every %q: give a duration of at least 1m, such as 5m", e)
		}
	}
	if w := c.Update.Wait; w != "" {
		if d, err := time.ParseDuration(w); err != nil || d < 0 {
			return fmt.Errorf("update.wait %q: give a duration, such as 30m", w)
		}
	}
	if a := c.Update.API; a != "" && !strings.HasPrefix(a, "http://") && !strings.HasPrefix(a, "https://") {
		return fmt.Errorf("update.api %q: give an address starting with http:// or https://", a)
	}
	if u := c.Voice.URL; u != "" && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return fmt.Errorf("voice.url %q: give the address of a transcription endpoint, starting with http:// or https://", u)
	}
	for _, k := range c.Notify.Off {
		if !slices.Contains(NotifyKinds, k) && !slices.Contains(NoticeTypes, k) && k != NotifyDigests && k != NotifyReplies {
			return fmt.Errorf("notify.off: %q is not a kind of notification; they are %s", k, strings.Join(slices.Concat(NotifyKinds, NoticeTypes), ", "))
		}
	}
	if ct := c.Notify.Contact; ct != "" && !strings.HasPrefix(ct, "mailto:") && !strings.HasPrefix(ct, "https://") {
		return fmt.Errorf("notify.contact %q: give a mailto: or https:// address", ct)
	}
	if at := c.Notify.Summary; at != "" && at != SummaryOff {
		if _, err := time.Parse("15:04", at); err != nil {
			return fmt.Errorf("notify.summary %q: give a time of day such as %s, or %s", at, DefaultSummary, SummaryOff)
		}
	}
	trackers := map[string]int{}
	for i, e := range c.Errors {
		if field, err := e.check(); err != nil {
			return &TrackerError{Number: i + 1, Field: field, err: err}
		}
		if n := trackers[e.Name]; n > 0 {
			return &TrackerError{Number: i + 1, Field: "name", Repeats: n, err: fmt.Errorf("two error trackers are named %q", e.Name)}
		}
		trackers[e.Name] = i + 1
	}
	if u := c.Notify.Webhook.URL; u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return fmt.Errorf("notify.webhook.url %q: give an http or https address", u)
	}
	if err := c.Notify.Release.check(); err != nil {
		return err
	}
	names := map[string]bool{}
	for i, d := range c.Digests {
		if err := d.check(); err != nil {
			return fmt.Errorf("digest %d: %w", i+1, err)
		}
		if names[d.Name] {
			return fmt.Errorf("two digests are named %q", d.Name)
		}
		names[d.Name] = true
	}
	return nil
}

var updateRepoRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_.-]+$`)

var machineRE = regexp.MustCompile(`^[\pL\pN][\pL\pN ._-]{0,39}$`)

var authorRE = regexp.MustCompile(`^[^<>]+ <[^<>@\s]+@[^<>\s]+>$`)

func (c Config) clone() Config {
	c.Repos = slices.Clone(c.Repos)
	for i := range c.Repos {
		c.Repos[i].Gates = slices.Clone(c.Repos[i].Gates)
		c.Repos[i].AutoMergeProtected = slices.Clone(c.Repos[i].AutoMergeProtected)
		c.Repos[i].Secrets = slices.Clone(c.Repos[i].Secrets)
		c.Repos[i].MCP = slices.Clone(c.Repos[i].MCP)
		for j, m := range c.Repos[i].MCP {
			c.Repos[i].MCP[j].Args = slices.Clone(m.Args)
			c.Repos[i].MCP[j].Headers = maps.Clone(m.Headers)
			c.Repos[i].MCP[j].Env = maps.Clone(m.Env)
		}
	}
	c.Projects = slices.Clone(c.Projects)
	c.Notify.Off = slices.Clone(c.Notify.Off)
	c.Errors = slices.Clone(c.Errors)
	c.Digests = slices.Clone(c.Digests)
	for i := range c.Digests {
		c.Digests[i].Days = slices.Clone(c.Digests[i].Days)
	}
	return c
}

func (d Digest) check() error {
	switch {
	case strings.TrimSpace(d.Name) == "":
		return errors.New("it has no name")
	case (d.At == "") == (d.Every == ""):
		return errors.New(`give it either "at", a time of day such as "09:00", or "every", such as "4h"`)
	case d.Every != "" && len(d.Days) > 0:
		return errors.New(`"days" goes with "at", not with "every"`)
	}
	if d.At != "" {
		if err := checkAt(d.At); err != nil {
			return err
		}
	}
	if err := checkDays(d.Days); err != nil {
		return err
	}
	if d.Every != "" {
		every, err := time.ParseDuration(d.Every)
		if err != nil || every < 15*time.Minute {
			return fmt.Errorf("every %q: write a duration of at least 15m, such as 4h", d.Every)
		}
	}
	return nil
}

// ReadSecret reads a secret kept in a file only its owner can read, saying how to make one when there is none.
func ReadSecret(path, howTo string) (string, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("no %s at %s: %s, and save it there, readable only by you (chmod 600)", filepath.Base(path), path, howTo)
	}
	if err != nil {
		return "", err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s can be read by others: chmod 600 %s", path, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	secret := strings.TrimSpace(string(data))
	if secret == "" {
		return "", fmt.Errorf("%s is empty", path)
	}
	return secret, nil
}
