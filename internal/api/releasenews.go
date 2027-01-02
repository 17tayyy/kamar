package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
)

// Why kamar tells about a repository's next release, the strongest first.
const (
	releaseHigh   = "high"
	releasePulls  = "pulls"
	releaseDays   = "days"
	releaseWeekly = "weekly"
)

// releaseWeeklyFlag keeps when kamar last looked whether the weekly notice of the next releases came due.
const releaseWeeklyFlag = "notify-release-weekly"

// releaseToldFlag is the flag of a repository that keeps what kamar told of its next release, after which release.
const releaseToldFlag = "notify-release:"

// releaseTold is what kamar told of a repository's next release: whether it passed each threshold, and each pull
// request with a high risk; all of it starts again with a new release.
type releaseTold struct {
	After string   `json:"after"`
	Told  []string `json:"told"`
}

// releaseLines is how many risks a notice of the next release names; it counts the rest.
const releaseLines = 3

// releaseNews tells the user about the next release of each repository that has releases, unless it is off for it:
// on the day and time of the week kamar.yaml says, when it passes the pull requests or the days it may wait, and when
// a pull request with a high risk comes into it. Each threshold and each such pull request is told once until there is
// a new release. It says how many notices it sent.
func (s *Server) releaseNews(ctx context.Context, now time.Time) int {
	if s.Config == nil || s.Tools == nil {
		return 0
	}
	c := s.Config.Get()
	rn := c.Notify.Release
	digests, err := s.Tools.ReleaseDigests(ctx, "")
	if err != nil {
		log.Printf("next release: %v", err)
		return 0
	}
	loc := zoneOf(c)
	weekly := s.weeklyDue(now, rn, loc)
	sent := 0
	for _, d := range digests {
		// What a repository with its notices off would have told is kept as told all the same, so that turning them on
		// again does not tell of old pull requests as if they had just come in.
		reason, ok := s.releaseReason(d, rn, now, weekly)
		if !ok || !d.Notify {
			continue
		}
		h := happening{Kind: hRelease, Key: "release:" + d.Repo + "@" + now.UTC().Format(time.RFC3339), URL: d.Page, Repo: d.Repo,
			Subject: reason, release: &releaseNotice{d, now, loc}}
		s.tell(ctx, h)
		sent++
	}
	return sent
}

// zoneOf is the user's time zone, as the settings say it, or the server's.
func zoneOf(c config.Config) *time.Location {
	if z := c.Strange.Zone; z != "" {
		if l, err := time.LoadLocation(z); err == nil {
			return l
		}
	}
	return time.Local
}

// zoneName is the name of a time zone, such as Europe/Madrid, which Go does not say of the one of the computer; empty when
// the computer does not either.
func zoneName(loc *time.Location) string {
	if name := loc.String(); name != "Local" {
		return name
	}
	file, _ := filepath.EvalSymlinks("/etc/localtime")
	_, name, _ := strings.Cut(file, "/zoneinfo/")
	return name
}

// weeklyDue says whether the weekly notice of the next releases came due since kamar last looked, by the same
// calendar scheduled tasks keep; the first time it only starts counting.
func (s *Server) weeklyDue(now time.Time, rn config.ReleaseNotify, loc *time.Location) bool {
	w, on := rn.Weekly()
	kept, _, err := s.Store.Flag(releaseWeeklyFlag)
	if err != nil {
		log.Printf("next release: %v", err)
		return false
	}
	last, perr := time.Parse(time.RFC3339, kept)
	stamp := func() {
		if err := s.Store.SetFlag(releaseWeeklyFlag, now.UTC().Format(time.RFC3339)); err != nil {
			log.Printf("next release: %v", err)
		}
	}
	if perr != nil {
		stamp()
		return false
	}
	if !on {
		stamp()
		return false
	}
	due, err := w.Next(last, last, loc)
	if err != nil || now.Before(due) {
		return false
	}
	stamp()
	return true
}

// releaseReason is why to tell the user about a next release now, if at all, and keeps that it was told.
func (s *Server) releaseReason(d mcp.ReleaseDigest, rn config.ReleaseNotify, now time.Time, weekly bool) (string, bool) {
	key := releaseToldFlag + strings.ToLower(d.Repo)
	var st releaseTold
	kept, _, err := s.Store.Flag(key)
	if err == nil && kept != "" {
		_ = json.Unmarshal([]byte(kept), &st)
	}
	if st.After != d.After {
		st = releaseTold{After: d.After}
	}
	var reasons []string
	tell := func(what, reason string) {
		if !slices.Contains(st.Told, what) {
			st.Told = append(st.Told, what)
			reasons = append(reasons, reason)
		}
	}
	for _, r := range d.Risks {
		if r.High() {
			tell("high:"+strconv.Itoa(r.Pull), releaseHigh)
		}
	}
	if n := rn.PullsOver(); n > 0 && d.Pulls > n {
		tell(releasePulls, releasePulls)
	}
	if n := rn.DaysOver(); n > 0 && d.Waiting != nil && now.Sub(*d.Waiting) > time.Duration(n)*24*time.Hour {
		tell(releaseDays, releaseDays)
	}
	if weekly && d.Pulls > 0 {
		reasons = append(reasons, releaseWeekly)
	}
	// Written only when it changes, as each write has the open apps read again.
	if data, err := json.Marshal(st); err == nil && string(data) != kept {
		if err := s.Store.SetFlag(key, string(data)); err != nil {
			log.Printf("next release: %v", err)
		}
	}
	if len(reasons) == 0 {
		return "", false
	}
	for _, r := range []string{releaseHigh, releasePulls, releaseDays} {
		if slices.Contains(reasons, r) {
			return r, true
		}
	}
	return releaseWeekly, true
}

// releaseNotice is the next release a notice tells about, as it stood when, where the user is.
type releaseNotice struct {
	d   mcp.ReleaseDigest
	now time.Time
	loc *time.Location
}

var releaseTexts = map[string]map[string]string{
	"en": {
		releaseHigh: "High risk in main · %s", releasePulls: "%d pull requests not deployed · %s", releaseDays: "%d days not deployed · %s",
		releaseWeekly: "Next release · %s", "since": "%d pull requests since %s (%s)", "since1": "1 pull request since %s (%s)",
		"level:high": "High", "level:medium": "Medium", "more": "and %d more risks", "more1": "and 1 more risk",
		"pending": "%d things left to do on deploying", "pending1": "1 thing left to do on deploying",
	},
	"es": {
		releaseHigh: "Riesgo alto en main · %s", releasePulls: "%d PRs sin desplegar · %s", releaseDays: "%d días sin desplegar · %s",
		releaseWeekly: "Próxima release · %s", "since": "%d PRs desde %s (%s)", "since1": "1 PR desde %s (%s)",
		"level:high": "Alto", "level:medium": "Medio", "more": "y %d riesgos más", "more1": "y 1 riesgo más",
		"pending": "%d cosas pendientes para el despliegue", "pending1": "1 cosa pendiente para el despliegue",
	},
}

var monthsEs = []string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}

// text is the next release as a notice says it in lang: why it tells, and the release in short.
func (r releaseNotice) text(lang, reason string) (title, body string) {
	t := releaseTexts[lang]
	d := r.d
	name := d.Repo[strings.LastIndex(d.Repo, "/")+1:]
	switch reason {
	case releasePulls:
		title = fmt.Sprintf(t[reason], d.Pulls, name)
	case releaseDays:
		days := 0
		if d.Waiting != nil {
			days = int(r.now.Sub(*d.Waiting) / (24 * time.Hour))
		}
		title = fmt.Sprintf(t[reason], days, name)
	default:
		title = fmt.Sprintf(t[reason], name)
	}
	when := ""
	if d.AfterAt != nil {
		at := d.AfterAt.In(r.loc)
		when = at.Format("Jan 2")
		if lang == "es" {
			when = fmt.Sprintf("%d %s", at.Day(), monthsEs[at.Month()-1])
		}
	}
	lines := []string{fmt.Sprintf(t["since"], d.Pulls, d.After, when)}
	if d.Pulls == 1 {
		lines[0] = fmt.Sprintf(t["since1"], d.After, when)
	}
	for i, rk := range d.Risks {
		if i == releaseLines {
			rest := len(d.Risks) - releaseLines
			if rest == 1 {
				lines = append(lines, t["more1"])
			} else {
				lines = append(lines, fmt.Sprintf(t["more"], rest))
			}
			break
		}
		lines = append(lines, fmt.Sprintf("%s · #%d %s", t["level:"+rk.Level], rk.Pull, plain(rk.What, 100)))
	}
	switch n := len(d.Pending); {
	case n == 1:
		lines = append(lines, t["pending1"])
	case n > 1:
		lines = append(lines, fmt.Sprintf(t["pending"], n))
	}
	return title, strings.Join(lines, "\n")
}
