package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrNoUsage marks a reading of the plan's usage that said nothing of it, as with an API key instead of a plan.
var ErrNoUsage = errors.New("claude said nothing of the plan's usage")

// ErrNotThePlan is ErrNoUsage when Claude Code answered as it does for who pays by use: claude -p did not read the
// subscription, as in its bare mode, which takes only an API key. Its runs would fail, or bill an API key.
var ErrNotThePlan = fmt.Errorf("claude -p does not read the subscription: %w", ErrNoUsage)

// Unread says err, of a reading of the plan of an account that is signed in, is that claude -p does not read its
// subscription: it answered as to who pays by use, or as to nobody.
func Unread(err error) bool { return errors.Is(err, ErrNotThePlan) || errors.Is(err, ErrSignedOut) }

// byUse is how /usage starts its answer to who pays by use: what the session cost, with nothing of a plan.
var byUse = regexp.MustCompile(`(?m)^\s*(Estimated|Total) cost:\s+\$`)

// ReadUsage asks Claude Code where the plan stands, from dir, a folder of no repository, without working on anything:
// first with its /usage command, which spends nothing; when its answer cannot be read, with the smallest run that
// reports a rate limit event, unless Unread says not to. The result is that of the run that said the usage, for what it
// cost.
func (r Runner) ReadUsage(ctx context.Context, dir string) (Usage, Result, error) {
	u, res, err := r.AskUsage(ctx, dir)
	if !errors.Is(err, ErrNoUsage) || errors.Is(err, ErrNotThePlan) {
		return u, res, err
	}
	if r.Unread != nil && !r.Unread(res.Text) {
		return Usage{}, res, ErrNoUsage
	}
	r.OnEvent = nil
	spec := usageSpec(dir)
	spec.Prompt, spec.Model, spec.System = "ok", "haiku", "Answer with the single word ok."
	res, err = r.Run(ctx, spec)
	if err != nil {
		return Usage{}, res, err
	}
	if res.Usage.Status == "" {
		return Usage{}, res, ErrNoUsage
	}
	return res.Usage, res, nil
}

// AskUsage is ReadUsage with the /usage command alone, which spends nothing: ErrNoUsage when its answer cannot be read.
func (r Runner) AskUsage(ctx context.Context, dir string) (Usage, Result, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Usage{}, Result{}, err
	}
	r.OnEvent = nil
	res, err := r.Run(ctx, usageSpec(dir))
	if err != nil {
		return Usage{}, res, err
	}
	if u, ok := parseUsage(res.Text, time.Now()); ok {
		u.Folder = res.folder
		return u, res, nil
	}
	if res.Usage.Status != "" {
		return res.Usage, res, nil
	}
	if byUse.MatchString(res.Text) {
		return Usage{}, res, ErrNotThePlan
	}
	return Usage{}, res, ErrNoUsage
}

func usageSpec(dir string) Spec {
	return Spec{Dir: dir, Prompt: "/usage", Ephemeral: true, Settings: `{"disableAllHooks":true}`, MaxTurns: 1, readsPlan: true}
}

// usageLine is a window in what /usage says, such as "Current week (all models): 9% used · resets Nov 28, 1:59am
// (Europe/Madrid)", or, from Claude Code 2.1.347 on, "Current week (all models): 48% used · day 7 of 7 · resets Dec 19,
// 2am (Europe/Madrid)": what follows the share used is read apart, by usageResets.
var usageLine = regexp.MustCompile(`(?m)^\s*Current (session|week \(all models\)):\s*([0-9]+(?:\.[0-9]+)?)% used(.*)$`)

// usageResets is when a window of /usage starts over, the last part of its line, whatever parts come before it.
var usageResets = regexp.MustCompile(`(?:^|·)\s*resets\s+([^(·\n]+?)\s*(?:\(([^)\n]+)\))?\s*$`)

// parseUsage reads the plan's usage in what /usage says, now being when it said it; false unless both windows are in
// it.
func parseUsage(text string, now time.Time) (Usage, bool) {
	u := Usage{Status: "allowed"}
	var session, week bool
	for _, m := range usageLine.FindAllStringSubmatch(text, -1) {
		pct, err := strconv.ParseFloat(m[2], 64)
		if err != nil {
			return Usage{}, false
		}
		w := Window{Utilization: pct / 100, Status: "allowed"}
		if r := usageResets.FindStringSubmatch(m[3]); r != nil {
			at, ok := resetTime(r[1], r[2], now)
			if !ok {
				return Usage{}, false
			}
			w.ResetsAt = at
		}
		if m[1] == "session" {
			u.FiveHour, session = w, true
		} else {
			u.SevenDay, week = w, true
		}
	}
	return u, session && week
}

// resetTime reads when /usage says a window starts over, such as "Nov 28, 1:59am" or "2pm", in the time zone it names:
// the soonest such time from a day before now on.
func resetTime(when, zone string, now time.Time) (time.Time, bool) {
	loc := time.Local
	if zone != "" {
		if l, err := time.LoadLocation(zone); err == nil {
			loc = l
		}
	}
	now = now.In(loc)
	when = strings.ToLower(strings.TrimSpace(when))
	for _, layout := range []string{"Jan 2, 3:04pm", "Jan 2, 3pm", "Jan 2 3:04pm", "Jan 2 3pm"} {
		if t, err := time.ParseInLocation(layout, when, loc); err == nil {
			t = time.Date(now.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			if t.Before(now.Add(-24 * time.Hour)) {
				t = t.AddDate(1, 0, 0)
			}
			return t, true
		}
	}
	for _, layout := range []string{"3:04pm", "3pm"} {
		if t, err := time.ParseInLocation(layout, when, loc); err == nil {
			t = time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			if t.Before(now) {
				t = t.AddDate(0, 0, 1)
			}
			return t, true
		}
	}
	return time.Time{}, false
}

func (u Usage) String() string {
	return fmt.Sprintf("%.0f%% of the five-hour window, %.0f%% of the week", 100*u.FiveHour.Utilization, 100*u.SevenDay.Utilization)
}
