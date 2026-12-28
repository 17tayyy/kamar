package settings

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/proc"
)

// PullDecisionsChange is a change of what kamar does with the decisions of pull requests: the mode, or, for an app
// that only knows whether kamar asks, On, which wins when the two disagree.
type PullDecisionsChange struct {
	On    *bool    `json:"on"`
	Kinds []string `json:"kinds"`
	Mode  string   `json:"mode"`
}

// Change is a change of kamar's own settings, as POST /api/settings takes it: each block or setting it carries
// replaces the one kamar.yaml has, and what it leaves out stays.
type Change struct {
	Strange *config.Strange        `json:"strange"`
	Linear  *LinearIn              `json:"linear"`
	GitHub  *GitHubIn              `json:"github"`
	Notify  *NotifyIn              `json:"notify"`
	Machine *string                `json:"machine"`
	Learn   *bool                  `json:"learn"`
	LearnN  *int                   `json:"learn_notes"`
	Review  *bool                  `json:"review_notes"`
	CIFix   *bool                  `json:"ci_fix"`
	Rounds  *int                   `json:"rounds"`
	BWait   *int                   `json:"brief_wait"`
	BPerDay *int                   `json:"briefs_per_day"`
	TokenN  *int                   `json:"github_token_notice"`
	Brain   *BrainView             `json:"brain"`
	Chat    *ChatView              `json:"chat"`
	OOM     *int                   `json:"oom_score_adj"`
	Memory  *string                `json:"memory"`
	Claude  *string                `json:"claude_config"`
	Fold    *int                   `json:"fold_lines"`
	Gen     *[]string              `json:"generated"`
	Live    *LiveView              `json:"live_changes"`
	Prompt  *PromptNotesView       `json:"prompt_notes"`
	Use     *config.NoteUse        `json:"note_use"`
	Library *LibrarianView         `json:"librarian"`
	Ready   *int                   `json:"ready_every"`
	Decide  *PullDecisionsChange   `json:"pull_decisions"`
	Inbox   *config.InboxReview    `json:"inbox_review"`
	Alone   *config.Autostart      `json:"autostart"`
	Errors  *[]config.ErrorTracker `json:"error_trackers"`
	Update  *UpdateIn              `json:"update"`
	Agents  *config.Agents         `json:"agents"`
}

// LinearIn is the label and the time of the issues of Linear, or of GitHub; a plan left out keeps the one kamar.yaml has.
type LinearIn struct {
	Label string `json:"label"`
	Every string `json:"every"`
	Plan  *bool  `json:"plan"`
}

// GitHubIn is where GitHub is and how kamar takes the issues that are there; what is left out stays as kamar.yaml has it.
type GitHubIn struct {
	Web   *string `json:"web"`
	API   *string `json:"api"`
	Label *string `json:"label"`
	Every *string `json:"every"`
	Plan  *bool   `json:"plan"`
}

// over is what the change makes of what kamar.yaml says of GitHub now, with an address in it only when it is not the one
// that goes without saying.
func (in GitHubIn) over(now config.OnGitHub) config.OnGitHub {
	or := func(v *string, now string) string {
		if v == nil {
			return now
		}
		return *v
	}
	at := in.at(now.GitHub).Filled()
	out := config.OnGitHub{Linear: LinearIn{Label: or(in.Label, now.Label), Every: or(in.Every, now.Every), Plan: in.Plan}.over(now.Linear)}
	if !at.Public() {
		out.Web = at.Web
	}
	if at != (config.GitHub{Web: at.Web}).Filled() {
		out.API = at.API
	}
	return out
}

// at is where the change says GitHub is, over where it is now.
func (in GitHubIn) at(now config.GitHub) config.GitHub {
	if in.Web != nil {
		now.Web = *in.Web
	}
	if in.API != nil {
		now.API = *in.API
	}
	return now
}

// over is what the change makes of how kamar takes issues now.
func (in LinearIn) over(now config.Linear) config.Linear {
	plan := now.Plan
	if in.Plan != nil {
		plan = nil
		if !*in.Plan {
			plan = in.Plan
		}
	}
	return config.Linear{Label: strings.TrimSpace(in.Label), Every: strings.TrimSpace(in.Every), Plan: plan}
}

// UpdateIn is how long kamar's updates of itself may hold its server and the user's computers.
type UpdateIn struct {
	MaxHold     *string `json:"max_hold"`
	MachineHold *string `json:"machine_hold"`
}

// NotifyIn is what the apps send of the notifications; a release left out keeps the one kamar.yaml has. On turns types
// of notice on and off by their name, over what Off says of the kinds.
type NotifyIn struct {
	config.Notify
	On      map[string]bool       `json:"on"`
	Release *config.ReleaseNotify `json:"release"`
	// Webhook and Desktop left out keep the ones kamar.yaml has; so does a webhook's empty secret.
	Webhook *WebhookIn      `json:"webhook"`
	Desktop *config.Desktop `json:"desktop"`
}

// WebhookIn is the webhook as the apps send it: RemoveSecret takes its secret away, which an empty Secret keeps.
type WebhookIn struct {
	URL          string `json:"url"`
	Secret       string `json:"secret"`
	RemoveSecret bool   `json:"remove_secret,omitempty"`
}

// Machines says which of the user's computers takes tasks by a name the user gave, "" for kamar's server.
type Machines func(name string) (string, error)

// The most kamar keeps of the settings that have no limit of their own in config.
const (
	maxLanguage  = 40
	maxFoldLines = 100000
	maxGenerated = 200
)

// Save checks the change as Settings does and keeps it in live, refusing it whole when any of it is wrong.
func Save(live *config.Live, in Change, machine Machines) error {
	if err := in.check(live.Get(), machine); err != nil {
		return err
	}
	return live.Update(func(c *config.Config) error {
		in.apply(c)
		return nil
	})
}

// check says what is wrong with the change over what kamar.yaml has, was, and writes what it carries as kamar keeps it.
func (in *Change) check(was config.Config, machine Machines) error {
	if in.Machine != nil {
		m, err := machine(*in.Machine)
		if err != nil {
			return &Refusal{Code: RefusedComputer, err: err}
		}
		in.Machine = &m
	}
	if a := in.Alone; a != nil && a.Fallback != "" && a.Fallback != config.FallbackServer {
		m, err := machine(a.Fallback)
		if err != nil {
			return &Refusal{Code: RefusedComputer, err: err}
		}
		if a.Fallback = m; m == "" {
			a.Fallback = config.FallbackServer
		}
	}
	if in.Strange != nil {
		in.Strange.Language = clip(strings.TrimSpace(in.Strange.Language), maxLanguage)
		in.Strange.Zone = strings.TrimSpace(in.Strange.Zone)
		if _, err := time.LoadLocation(in.Strange.Zone); err != nil {
			return fmt.Errorf("%q is not a time zone, such as Europe/Madrid", in.Strange.Zone)
		}
	}
	if in.Chat != nil {
		if in.Chat.Permission != "" && !slices.Contains(config.PermissionModes, in.Chat.Permission) {
			return fmt.Errorf("%q is no permission mode: say one of %s", in.Chat.Permission, strings.Join(config.PermissionModes, ", "))
		}
		if d, err := time.ParseDuration(in.Chat.Idle); in.Chat.Idle != "" && (err != nil || d < time.Minute) {
			return fmt.Errorf("%q is no time of a minute or more, such as 30m", in.Chat.Idle)
		}
		if in.Chat.AttachMB < 0 || in.Chat.AttachMB > config.MaxChatAttachMB {
			return fmt.Errorf("a message carries 1 to %d MB of files", config.MaxChatAttachMB)
		}
		if f := in.Chat.ClaudeConfig; f != nil && strings.TrimSpace(*f) != "" {
			if _, err := account.Dir(*f); err != nil {
				return err
			}
		}
	}
	if l := in.Live; l != nil && (time.Duration(l.Every)*time.Second < config.MinLiveEvery || time.Duration(l.Every)*time.Second > config.MaxLiveEvery || l.MaxMB < 1 || l.MaxMB > config.MaxLiveMB) {
		return fmt.Errorf("live changes go every %d to %d seconds, with 1 to %d MB of diffs",
			int(config.MinLiveEvery/time.Second), int(config.MaxLiveEvery/time.Second), config.MaxLiveMB)
	}
	if p := in.Prompt; p != nil && (p.Max < 1 || p.Max > config.MaxPromptNotes || p.MinScore < config.MinPromptScore || p.MinScore > config.MaxPromptScore ||
		p.BestShare != 0 && (p.BestShare < config.MinPromptShare || p.BestShare > config.MaxPromptShare)) {
		return fmt.Errorf("a message brings 1 to %d notes, from a score of %d to %d and %g to %g of the best one's",
			config.MaxPromptNotes, config.MinPromptScore, config.MaxPromptScore, float64(config.MinPromptShare), float64(config.MaxPromptShare))
	}
	if u := in.Use; u != nil && (u.UnusedWeeks < 1 || u.UnusedWeeks > config.MaxUnusedWeeks || u.RepeatScore < 0 || u.RepeatScore > config.MaxRepeatScore ||
		u.HalfLifeWeeks < 0 || u.HalfLifeWeeks > config.MaxHalfLifeWeeks || u.IgnoredAfter < 0 || u.IgnoredAfter > config.MaxIgnoredAfter ||
		u.SearchWeight != 0 && (u.SearchWeight < config.MinSearchWeight || u.SearchWeight > config.MaxSearchWeight)) {
		return fmt.Errorf("a note is unused after 1 to %d weeks, a finding repeats it from a score of %d to %d, "+
			"its marks weigh half after 1 to %d weeks, the search moves it by %g to %g of its score, and it is ignored after 1 to %d tasks",
			config.MaxUnusedWeeks, config.MinRepeatScore, config.MaxRepeatScore, config.MaxHalfLifeWeeks, config.MinSearchWeight,
			config.MaxSearchWeight, config.MaxIgnoredAfter)
	}
	if f := in.Claude; f != nil {
		*f = strings.TrimSpace(*f)
		if *f != "" && *f != account.MostRoom {
			if _, err := account.Dir(*f); err != nil {
				return err
			}
		}
	}
	if m := in.Memory; m != nil {
		*m = strings.ToUpper(strings.TrimSpace(*m))
		if *m != "" {
			n, err := proc.ParseSize(*m)
			if err != nil {
				return err
			}
			if n < config.MinMemory {
				return errors.New("give the tasks at least 512M of memory")
			}
		}
	}
	if n := in.Ready; n != nil && (time.Duration(*n)*time.Minute < config.MinReadyEvery || time.Duration(*n)*time.Minute > config.MaxReadyEvery) {
		return fmt.Errorf("worktrees kept ready are looked at every %d to %d minutes",
			int(config.MinReadyEvery/time.Minute), int(config.MaxReadyEvery/time.Minute))
	}
	if rv := in.Inbox; rv != nil && (rv.Batch < 2 || rv.Batch > config.MaxReviewBatch || rv.Small < 1 || rv.Small > config.MaxReviewSmall || rv.Max < 1 || rv.Max > config.MaxReviewMax || rv.Notices < 1 || rv.Notices > config.MaxReviewNotes) {
		return fmt.Errorf("the inbox review puts 2 to %d things in a batch, of pull requests of 1 to %d lines, reads 1 to %d things and sums up 1 to %d notices",
			config.MaxReviewBatch, config.MaxReviewSmall, config.MaxReviewMax, config.MaxReviewNotes)
	}
	if d := in.Decide; d != nil {
		for _, k := range d.Kinds {
			if !slices.Contains(config.DecisionKinds, k) {
				return fmt.Errorf("%q is no kind of decision: say %s", k, strings.Join(config.DecisionKinds, ", "))
			}
		}
		if d.Mode != "" && !slices.Contains(config.DecideModes, d.Mode) {
			return fmt.Errorf("%q is no mode of the decisions of pull requests: say %s", d.Mode, strings.Join(config.DecideModes, ", "))
		}
		if (d.On != nil && *d.On || d.Mode != "" && d.Mode != config.DecideOff) && len(d.Kinds) == 0 {
			return &Refusal{Code: RefusedEmpty, err: errors.New("say at least one kind of decision to ask about, or turn it off")}
		}
	}
	if in.GitHub != nil {
		g := in.GitHub.at(was.GitHub.GitHub)
		if err := g.Check(); err != nil {
			return err
		}
		if now := was.GitHub.Filled(); g.Filled() != now && github.Connected() {
			return &Refusal{Code: RefusedConnected, Data: map[string]any{"address": now.Web},
				err: fmt.Errorf("kamar is connected to %s, and its token would go to the new address: disconnect GitHub and remove its tokens in Settings › Connections › GitHub first", now.Web)}
		}
	}
	if n := in.Notify; n != nil {
		if _, err := was.Notify.Switched(n.Off, n.On); err != nil {
			return err
		}
	}
	if u := in.Update; u != nil {
		for _, hold := range []*string{u.MaxHold, u.MachineHold} {
			if hold == nil {
				continue
			}
			*hold = strings.TrimSpace(*hold)
			if d, err := time.ParseDuration(*hold); *hold != "" && (err != nil || d < 0 || d > 24*time.Hour) {
				return fmt.Errorf("%q is no time from 0 to 24h, such as 15m", *hold)
			}
		}
	}
	if a := in.Agents; a != nil {
		for _, name := range config.AgentNames {
			r := a.Run(name)
			r.Model, r.Effort = strings.TrimSpace(r.Model), strings.TrimSpace(r.Effort)
			a.Set(name, r)
		}
		if err := a.Check(); err != nil {
			return err
		}
	}
	if in.Rounds != nil && (*in.Rounds < 1 || *in.Rounds > config.MaxRounds) {
		return fmt.Errorf("rounds goes from 1 to %d", config.MaxRounds)
	}
	if in.BWait != nil && (*in.BWait < 1 || *in.BWait > config.MaxBriefWait) {
		return fmt.Errorf("brief_wait goes from 1 to %d minutes", config.MaxBriefWait)
	}
	if in.BPerDay != nil && (*in.BPerDay < 1 || *in.BPerDay > config.MaxBriefsPerDay) {
		return fmt.Errorf("briefs_per_day goes from 1 to %d", config.MaxBriefsPerDay)
	}
	if in.TokenN != nil && (*in.TokenN < 1 || *in.TokenN > config.MaxTokenNotice) {
		return fmt.Errorf("github_token_notice goes from 1 to %d days", config.MaxTokenNotice)
	}
	if in.OOM != nil && (*in.OOM < 0 || *in.OOM > 1000) {
		return errors.New("oom_score_adj goes from 0, for none, to 1000")
	}
	if in.LearnN != nil && (*in.LearnN < 0 || *in.LearnN > config.MaxLearnNotes) {
		return fmt.Errorf("learn_notes goes from 1 to %d, or 0 for the default", config.MaxLearnNotes)
	}
	if in.Fold != nil && (*in.Fold < 0 || *in.Fold > maxFoldLines) {
		return errors.New("fold_lines goes from 0, for no limit, to 100000")
	}
	if in.Gen != nil {
		var gen []string
		for _, g := range *in.Gen {
			if g = strings.TrimSpace(g); g != "" {
				gen = append(gen, clip(g, 200))
			}
		}
		if len(gen) > maxGenerated {
			return errors.New("generated takes up to 200 globs")
		}
		if slices.Equal(gen, config.DefaultGenerated) {
			gen = nil
		}
		in.Gen = &gen
	}
	if l := in.Library; l != nil {
		l.At = strings.TrimSpace(l.At)
		if _, err := time.Parse("15:04", l.At); l.At != "" && err != nil {
			return fmt.Errorf("the librarian's time %q: write a time of day as 04:00", l.At)
		}
		if l.IdleWeeks != 0 && (l.IdleWeeks < config.MinIdleWeeks || l.IdleWeeks > config.MaxIdleWeeks) {
			return fmt.Errorf("the librarian archives after %d to %d weeks unused, or 0 for the default", config.MinIdleWeeks, config.MaxIdleWeeks)
		}
	}
	if b := in.Brain; b != nil && b.IndexKB != 0 && (b.IndexKB < config.MinIndexKB || b.IndexKB > config.MaxIndexKB) {
		return fmt.Errorf("each shelf's index takes %d to %d KB", config.MinIndexKB, config.MaxIndexKB)
	}
	if b := in.Brain; b != nil && (b.MostRead < 0 || b.MostRead > config.MaxMostRead) {
		return fmt.Errorf("each shelf's index lists 1 to %d of the notes read most, or 0 for the default", config.MaxMostRead)
	}
	return nil
}

// apply writes the change, once checked, over c.
func (in Change) apply(c *config.Config) {
	if in.Gen != nil {
		c.Diff.Generated = *in.Gen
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
		if c.Chat.ClaudeConfig = was.ClaudeConfig; in.Chat.ClaudeConfig != nil {
			c.Chat.ClaudeConfig = strings.TrimSpace(*in.Chat.ClaudeConfig)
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
	if in.Rounds != nil {
		c.Rounds = *in.Rounds
		if *in.Rounds == config.DefaultRounds {
			c.Rounds = 0
		}
	}
	if in.BWait != nil {
		c.BriefWait = *in.BWait
		if *in.BWait == config.DefaultBriefWait {
			c.BriefWait = 0
		}
	}
	if in.BPerDay != nil {
		c.BriefsPerDay = *in.BPerDay
		if *in.BPerDay == config.DefaultBriefsPerDay {
			c.BriefsPerDay = 0
		}
	}
	if in.TokenN != nil {
		c.GitHubTokenNotice = *in.TokenN
		if *in.TokenN == config.DefaultTokenNotice {
			c.GitHubTokenNotice = 0
		}
	}
	if in.Claude != nil {
		c.ClaudeConfig = *in.Claude
	}
	if in.Memory != nil {
		c.Memory = *in.Memory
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
		if l.IdleWeeks != config.DefaultIdleWeeks {
			c.Librarian.IdleWeeks = l.IdleWeeks
		}
	}
	if d := in.Decide; d != nil {
		mode := d.Mode
		if mode == "" {
			mode = c.PullDecisions.Decide()
		}
		// An app that only knows whether kamar asks sends the mode it read with the switch it changed: the
		// switch wins.
		if on := d.On; on != nil && (d.Mode == "" || (mode == config.DecideOff) == *on) {
			switch {
			case !*on:
				mode = config.DecideOff
			case mode == config.DecideOff:
				mode = config.DecideRecommended
			}
		}
		c.PullDecisions = config.PullDecisions{Off: mode == config.DecideOff}
		if mode == config.DecideAsk {
			c.PullDecisions.Mode = mode
		}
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
	if in.Agents != nil {
		c.Agents = c.TrimAgents(*in.Agents)
	}
	if in.Linear != nil {
		c.Linear = in.Linear.over(c.Linear)
	}
	if in.GitHub != nil {
		c.GitHub = in.GitHub.over(c.GitHub)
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
		webhook, desktop := c.Notify.Webhook, c.Notify.Desktop
		if w := in.Notify.Webhook; w != nil {
			// The apps never see the secret: an empty one keeps the one there is, unless the webhook goes or
			// RemoveSecret takes it away.
			secret := strings.TrimSpace(w.Secret)
			switch {
			case w.RemoveSecret || strings.TrimSpace(w.URL) == "":
				secret = ""
			case secret == "":
				secret = webhook.Secret
			}
			webhook = config.Webhook{URL: strings.TrimSpace(w.URL), Secret: secret}
		}
		if d := in.Notify.Desktop; d != nil {
			desktop = config.Desktop{On: d.On, Command: strings.TrimSpace(d.Command)}
		}
		// Only a name that is no kind nor type is an error, which check has refused.
		off, _ := c.Notify.Switched(in.Notify.Off, in.Notify.On)
		// An app from before the summary was off by default sends it empty, which says nothing of it.
		summary := strings.TrimSpace(in.Notify.Summary)
		if summary == "" || summary == config.SummaryOff && c.Notify.Summary == "" {
			summary = c.Notify.Summary
		}
		c.Notify = config.Notify{Off: off, Contact: strings.TrimSpace(in.Notify.Contact), Summary: summary,
			Release: release, Webhook: webhook, Desktop: desktop}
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
		c.Brain = config.BrainUpkeep{Off: !in.Brain.On, IndexKB: kb, MostRead: most}
	}
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
