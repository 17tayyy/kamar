package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

const (
	// daySettles is how long after a day is over its text is written: GitHub is still read of what merged at its end.
	daySettles = 30 * time.Minute
	// dayBack is how many of the days before today get their text on their own, for one the plan had no room for.
	dayBack = 2
	// dayTries is how many times the text of a day is tried on its own, dayRest apart.
	dayTries = 3
	dayRest  = time.Hour
	dayTime  = 10 * time.Minute
)

// historyText is what an agent wrote of a day. Writing says it is at it now, Error why it could not, and Why, as in
// drawnLogos, what kept every agent from running.
type historyText struct {
	Summary string         `json:"summary,omitempty"`
	Topics  []historyTopic `json:"topics,omitempty"`
	Writing bool           `json:"writing,omitempty"`
	Error   string         `json:"error,omitempty"`
	Why     string         `json:"why,omitempty"`
}

// historyTopic is what some rows of a day have in common, by their keys.
type historyTopic struct {
	Name string   `json:"name"`
	Rows []string `json:"rows"`
}

// dayTexts are what was written of some days, by day.
type dayTexts map[string]factory.DayText

// dayTexts are what was written of the days from from until to, with the day to, which may name what ended in the night
// before it.
func (s *Server) dayTexts(from, to time.Time) (dayTexts, error) {
	kept, err := s.Store.DayTexts(from.Format(time.DateOnly), to.Format(time.DateOnly))
	out := dayTexts{}
	for day, text := range kept {
		var t factory.DayText
		if json.Unmarshal(text, &t) == nil {
			out[day] = t
		}
	}
	return out, err
}

// said is what was written of the first of keys that the text of a day names, for what ended at, and which day that text
// is of. It is the day of work at is of or, for what ended in the night and was written of while days went from midnight
// to midnight, its date.
func (ts dayTexts) said(at time.Time, loc *time.Location, keys ...string) (factory.DaySaid, string) {
	for _, date := range []time.Time{workdayOf(at, loc), dateOf(at, loc)} {
		day := date.Format(time.DateOnly)
		for _, w := range ts[day].Works {
			if slices.Contains(keys, w.Key) {
				return w, day
			}
		}
	}
	return factory.DaySaid{}, ""
}

// say has the rows of a day go by the titles and the sentences an agent wrote of them, and gives the topics of the day,
// with those that came with a row from the text of another.
func (h *historyReads) say(day string, rows []historyRow, texts dayTexts) []factory.DayTopic {
	topics, came := slices.Clone(texts[day].Topics), map[string]string{}
	project := map[string]string{}
	for i := range rows {
		r := &rows[i]
		project[r.Key] = r.Project
		w, of := texts.said(r.At, h.loc, r.Key)
		if of == "" {
			continue
		}
		if r.Short, r.says = w.Title, w.Says; of != day {
			came[r.Key] = of
		}
	}
	for _, of := range slices.Compact(slices.Sorted(maps.Values(came))) {
		for _, topic := range texts[of].Topics {
			keys := slices.DeleteFunc(slices.Clone(topic.Works), func(key string) bool { return came[key] != of })
			if len(keys) == 0 {
				continue
			}
			// Two projects may have a topic of the same name.
			i := slices.IndexFunc(topics, func(t factory.DayTopic) bool {
				return t.Name == topic.Name && slices.ContainsFunc(t.Works, func(key string) bool { return project[key] == project[keys[0]] })
			})
			if i < 0 {
				topics = append(topics, factory.DayTopic{Name: topic.Name, Works: keys})
			} else {
				topics[i].Works = slices.Concat(topics[i].Works, keys)
			}
		}
	}
	return topics
}

// written has a day say what an agent wrote of it, of the project asked for, with its topics, and whether the user can ask
// for it.
func (h *historyReads) written(d *historyDay, t factory.DayText, topics []factory.DayTopic) {
	head, summary := t.Headline, t.Summary
	if h.project != "" {
		head, summary = "", ""
		if i := slices.IndexFunc(t.Projects, func(p factory.DayProject) bool { return p.Name == h.project }); i >= 0 {
			head, summary = t.Projects[i].Headline, t.Projects[i].Summary
		}
	}
	d.About = head
	text := &historyText{Summary: summary, Error: t.Error, Why: t.Why, Writing: h.writingDays.is(d.Day)}
	here := map[string]bool{}
	for _, r := range d.Rows {
		here[r.Key] = true
	}
	for _, topic := range topics {
		if rows := slices.DeleteFunc(slices.Clone(topic.Works), func(key string) bool { return !here[key] }); len(rows) > 0 {
			text.Topics = append(text.Topics, historyTopic{Name: topic.Name, Rows: rows})
		}
	}
	if text.Summary != "" || text.Error != "" || text.Writing || len(text.Topics) > 0 {
		d.Text = text
	}
	d.Asks = h.DayWriter != nil && !text.Writing && t.Summary == "" && d.Works > 0 && d.Day < workdayOf(h.now, h.loc).Format(time.DateOnly)
}

// dayInput is what an agent is told of a day for its text.
func (s *Server) dayInput(ctx context.Context, date time.Time) (factory.DayInput, error) {
	in := factory.DayInput{Day: date.Format(time.DateOnly)}
	shipping, err := s.Tools.Shipping(ctx)
	if err != nil {
		return in, err
	}
	h, err := s.historyReads(ctx, "", shipping)
	if err != nil {
		return in, err
	}
	if err := h.more(); err != nil {
		return in, err
	}
	days, err := h.days(date, date.AddDate(0, 0, 1))
	if err != nil {
		return in, err
	}
	rows := days[0].Rows
	for i := range rows {
		// It writes them anew, and never from what one before it wrote.
		rows[i].Short, rows[i].says = "", ""
	}
	if err := h.tell(rows); err != nil {
		return in, err
	}
	ended := map[string]string{historyProduction: "merged and in production", historyToRelease: "merged", historyMerged: "merged", historyFailed: "did not work out",
		historyReport: "report", historyDone: "done"}
	for _, r := range rows {
		switch {
		case r.isWork():
			says := r.Gist
			if says == "" {
				says = r.Why
			}
			in.Works = append(in.Works, factory.DayWork{Key: r.Key, Project: r.Project, Ended: ended[r.Kind], Title: r.name(), Says: says})
		case r.Type == rowRelease:
			in.Else = append(in.Else, fmt.Sprintf("Released %s of %s", r.Title, r.Repo))
		case r.Type == rowReview:
			in.Else = append(in.Else, fmt.Sprintf("Reviewed the pull request %q of %s in %s: %s", r.Title, r.Author, r.Repo, r.Gist))
		case r.Type == rowBots && r.Kind != historyCancelled:
			in.Else = append(in.Else, fmt.Sprintf("%d updates of dependencies in %s", len(r.Pulls), r.Project))
		}
	}
	return in, nil
}

// name is what a row goes by before anybody wrote of it: its scheduled task, or else its title.
func (r historyRow) name() string {
	if r.Schedule != "" {
		return r.Schedule
	}
	return r.Title
}

// writeDay has an agent write the text of a day and keeps it, or why it could not. A day with no works gets an empty one.
func (s *Server) writeDay(ctx context.Context, date time.Time, tried int) error {
	in, err := s.dayInput(ctx, date)
	if err != nil {
		return err
	}
	t := factory.DayText{Written: s.now().UTC()}
	if len(in.Works) > 0 {
		run, cancel := context.WithTimeout(ctx, dayTime)
		defer cancel()
		if t, err = s.DayWriter(run, in); ctx.Err() != nil {
			// kamar is stopping: the next start takes it up.
			return ctx.Err()
		} else if err != nil {
			t = factory.DayText{Error: err.Error(), Why: whyNoAgent(err), Tries: tried + 1}
			if t.Why != "" {
				t.Tries = tried
			}
		}
		t.Written = s.now().UTC()
	}
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return s.Store.SetDayText(in.Day, data, s.now())
}

// KeepDays writes the text of each day once it is over and the plan lets agents start, until ctx ends.
func (s *Server) KeepDays(ctx context.Context, every time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		if err := s.writeDue(ctx); err != nil && ctx.Err() == nil {
			log.Printf("the text of a day: %v", err)
		}
	}
}

// writeDue writes the text of the latest day that is over and has none, if any and unless kamar is paused.
func (s *Server) writeDue(ctx context.Context) error {
	if s.DayWriter == nil {
		return nil
	}
	over := workdayOf(s.now().Add(-daySettles), zoneOf(s.Config.Get()))
	texts, err := s.dayTexts(over.AddDate(0, 0, -dayBack), over)
	if err != nil {
		return err
	}
	for back := 1; back <= dayBack; back++ {
		date := over.AddDate(0, 0, -back)
		day := date.Format(time.DateOnly)
		t, ok := texts[day]
		if ok && (t.Error == "" || t.Tries >= dayTries || s.now().Sub(t.Written) < dayRest) {
			continue
		}
		if paused, _, err := s.Store.Paused(); paused || err != nil || s.OwnHeld() != "" || !s.writingDays.start(day) {
			return err
		}
		defer s.Work.Start(busy.Summary)()
		s.Hub.Publish(Event{Type: "changed"})
		err := s.writeDay(ctx, date, t.Tries)
		s.writingDays.done(day)
		s.Hub.Publish(Event{Type: "changed"})
		return err
	}
	return nil
}

// askDay has an agent write the text of a day before today away from the request, which the page hears of once it is kept.
func (s *Server) askDay(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Day string `json:"day"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	date, err := time.Parse(time.DateOnly, in.Day)
	switch {
	case s.DayWriter == nil:
		fail(w, http.StatusNotImplemented, errors.New("this kamar cannot write the summary of a day"))
		return
	case err != nil:
		fail(w, http.StatusBadRequest, fmt.Errorf("%w: day is one such as 2026-01-31, not %q", errHistory, in.Day))
		return
	case !date.Before(workdayOf(s.now(), zoneOf(s.Config.Get()))):
		fail(w, http.StatusConflict, errors.New("that day is not over yet"))
		return
	}
	if s.writingDays.start(in.Day) {
		base := s.ctx
		if base == nil {
			base = context.Background()
		}
		done := s.Work.Start(busy.Summary)
		go func() {
			defer done()
			err := s.writeDay(base, date, 0)
			s.writingDays.done(in.Day)
			if err != nil && base.Err() == nil {
				log.Printf("the text of %s: %v", in.Day, err)
			}
			s.Hub.Publish(Event{Type: "changed"})
		}()
		s.Hub.Publish(Event{Type: "changed"})
	}
	reply(w, http.StatusOK, map[string]any{"writing": true})
}

// reviewed are the reviews of other people's pull requests that ended from from until to: of those of one in a day, the
// last.
func (h *historyReads) reviewed(from, to time.Time) ([]historyRow, error) {
	done, err := h.Store.PullReviewsDone(from, to)
	if err != nil || len(done) == 0 {
		return nil, err
	}
	var refs []store.PullRef
	for _, r := range done {
		refs = append(refs, store.PullRef{Repo: r.Repo, Number: r.Number})
	}
	named, err := h.Store.PullsNamed(refs)
	if err != nil {
		return nil, err
	}
	pulls := map[string]store.Pull{}
	for _, p := range named {
		pulls[pullKeyOf(p.Repo, p.Pull.Number)] = p
	}
	var out []historyRow
	for _, r := range done {
		project, ours := h.projects[strings.ToLower(r.Repo)]
		var said factory.PullReview
		if !ours || json.Unmarshal(r.Result, &said) != nil || said.Verdict == "" {
			continue
		}
		key := pullKeyOf(r.Repo, r.Number)
		p := pulls[key]
		row := historyRow{Key: fmt.Sprintf("review:%d", r.ID), Type: rowReview, At: r.Ended, Pull: key, URL: p.Pull.URL, Author: p.Pull.Author, Verdict: said.Verdict,
			Findings: len(said.Findings), boardCard: boardCard{Title: p.Pull.Title, Repo: r.Repo, Project: project, Gist: h.texts.of(said.Summary, false).gist(true, nil)}}
		out = slices.DeleteFunc(out, func(o historyRow) bool {
			return o.Pull == key && workdayOf(o.At, h.loc).Equal(workdayOf(row.At, h.loc))
		})
		out = append(out, row)
	}
	return out, nil
}
