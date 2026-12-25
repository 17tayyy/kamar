package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// lists fills a brain whose notes served some tasks and failed others, with one written today and one only for sessions.
func (k brainKit) lists() {
	k.note("me/short.md", "preference", "Keep it short.", "", 60)
	k.note("me/talk.md", "preference", "Talk plainly.", "audience: sessions\n", 60)
	k.note("projects/backend/limit.md", "pitfall", "The store reads 100 rows an hour.", "", 60)
	k.note("projects/backend/cents.md", "decision", "Prices go in cents.", "", 60)
	k.note("projects/backend/idle.md", "decision", "Nobody was told.", "", 60)
	k.note("projects/frontend/cache.md", "pitfall", "The cache lasts a day.", "", 60)
	k.note("projects/manual/words.md", "reference", "Words to avoid.", "", 60)
	k.note("projects/manual/today.md", "pitfall", "Written today.", "", 0)
	mark := func(path string, kinds ...string) []store.NoteMark {
		out := []store.NoteMark{{Path: path, Kind: "shown"}}
		for _, kind := range kinds {
			out = append(out, store.NoteMark{Path: path, Kind: kind, Why: "why " + kind})
		}
		return out
	}
	limit, cents, cache, short := "projects/backend/limit.md", "projects/backend/cents.md", "projects/frontend/cache.md", "me/short.md"
	for i := range 4 {
		k.addRaw(fmt.Sprintf("cccc000%d", i+1), store.Done, "", historyNow.AddDate(0, 0, i-10), nil)
	}
	// Their reports leave no marks: those of the test come after kamar has read them.
	k.brain("")
	for i, marks := range [][]store.NoteMark{
		append(mark(limit, "helped"), append(mark(cents, "helped"), mark(cache, "unused")...)...),
		append(mark(limit, "helped"), mark(cache, "unused")...),
		append(mark(limit, "confused"), append(mark(cache), mark(short, "helped", "repeated")...)...),
		mark(limit, "repeated"),
	} {
		k.shown(fmt.Sprintf("cccc000%d", i+1), historyNow.AddDate(0, 0, i-10), marks...)
	}
	if err := k.s.Store.AddNoteReads([]store.NoteRead{{At: historyNow.AddDate(0, 0, -50), Path: "projects/backend/idle.md", Via: "file"}, {At: historyNow.AddDate(0, 0, -5), Path: "projects/backend/idle.md", Via: "index"}}); err != nil {
		k.t.Fatal(err)
	}
}

func (v brainView) whys() string {
	var out []string
	for _, r := range v.Rows {
		s := strings.TrimSuffix(r.Path[strings.LastIndexByte(r.Path, '/')+1:], ".md")
		if r.Helped > 0 {
			s += fmt.Sprintf(":%d", r.Helped)
		}
		if r.Unused != "" {
			s += fmt.Sprintf(":%s/%d/%d", r.Unused, r.Used, r.Read)
		}
		if f := r.Fails; f != nil {
			s += fmt.Sprintf(":%s/%s/%s", f.How, f.Why, f.Task)
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestTheListsOfTheBrain(t *testing.T) {
	k := setupBrain(t)
	k.lists()
	for query, want := range map[string]string{
		"?by=useful":               "limit:2 cents:1 short:1",
		"?by=useful&project=Shop":  "limit:2 cents:1",
		"?by=useful&card=me":       "short:1",
		"?by=useful&kind=decision": "cents:1",
		"?by=useful&project=docs":  "",
		"?by=useful&q=cents":       "cents:1",
		// The one of today and the one only for sessions no task can have been given.
		"?by=unused":                          "cache:ignored/3/0 words:not_given/0/0 idle:not_given/0/2",
		"?by=unused&card=docs":                "words:not_given/0/0",
		"?by=unused&project=Shop":             "cache:ignored/3/0 idle:not_given/0/2",
		"?by=unused&kind=pitfall":             "cache:ignored/3/0",
		"?by=failing":                         "limit:repeated/why repeated/cccc0004 short:repeated/why repeated/cccc0003",
		"?by=failing&project=Shop":            "limit:repeated/why repeated/cccc0004",
		"?by=failing&kind=preference&card=me": "short:repeated/why repeated/cccc0003",
	} {
		v := k.brain(query)
		if v.whys() != want || v.Rows == nil || v.Days != nil || v.Archived != nil || v.Since != historyNow.AddDate(0, 0, -10).Format(time.DateOnly) || (v.Weeks == 4) != strings.Contains(query, "unused") {
			t.Errorf("the brain%s = %s, since %s, %d weeks\nwant %s", query, v.whys(), v.Since, v.Weeks, want)
		}
		if !strings.Contains(query, "kind=") && v.Notes != len(v.Rows) || v.Kinds.Pitfall+v.Kinds.Decision+v.Kinds.Preference+v.Kinds.Other < v.Notes {
			t.Errorf("the brain%s says %d notes, %+v", query, v.Notes, v.Kinds)
		}
	}
	if f := k.brain("?by=failing").Rows[0].Fails; f.Title != "Do number cccc0004" || f.Gone {
		t.Errorf("its task = %+v", f)
	}
	if err := k.s.Store.Delete("cccc0004"); err != nil {
		t.Fatal(err)
	}
	if f := k.brain("?by=failing").Rows[0].Fails; f.Title != "" || !f.Gone {
		t.Errorf("its task, deleted = %+v", f)
	}
	for _, bad := range []string{"?by=worst", "?by=useful&q=a&archived=1", "?by=useful&after=x"} {
		if code, body := k.do("GET", "/api/brain"+bad, ""); code != http.StatusBadRequest {
			t.Errorf("the brain%s = %d %s", bad, code, body)
		}
	}
}

func TestTheListsOfTheBrainGoOnToTheirEnd(t *testing.T) {
	k := setupBrain(t)
	k.lists()
	first := k.brain("?by=useful&limit=2")
	rest := k.brain("?by=useful&limit=2&after=" + first.Next)
	if first.whys() != "limit:2 cents:1" || first.Notes != 3 || rest.whys() != "short:1" || rest.Next != "" {
		t.Errorf("%s (%d, %q), then %s (%q)", first.whys(), first.Notes, first.Next, rest.whys(), rest.Next)
	}
}

func TestTheIgnoredNotesAreThoseTheTasksDidNotUse(t *testing.T) {
	k := setupBrain(t)
	k.note("me/talk.md", "preference", "Talk plainly.", "audience: sessions\n", 60)
	k.note("projects/backend/read.md", "decision", "The sessions read it.", "", 60)
	k.note("projects/backend/before.md", "decision", "It had another name.", "", 60)
	k.note("projects/backend/helped.md", "decision", "It helped one long ago.", "", 90)
	k.note("projects/backend/today.md", "pitfall", "Written today.", "", 0)
	k.note("projects/backend/confused.md", "decision", "It confused one long ago.", "", 90)
	k.note("projects/backend/repeated.md", "decision", "A reviewer has just said it again.", "", 90)
	var tasks []string
	for i := range 3 {
		tasks = append(tasks, fmt.Sprintf("cccc000%d", i+1))
		k.addRaw(tasks[i], store.Done, "", historyNow.AddDate(0, 0, i-24), nil)
	}
	k.brain("")
	for i, task := range tasks {
		var marks []store.NoteMark
		for _, p := range []string{"me/talk.md", "projects/backend/read.md", "projects/backend/before.md", "projects/backend/helped.md", "projects/backend/today.md", "projects/backend/confused.md", "projects/backend/repeated.md"} {
			marks = append(marks, store.NoteMark{Path: p, Kind: "shown"}, store.NoteMark{Path: p, Kind: "unused"})
		}
		if i == 2 {
			marks = append(marks, store.NoteMark{Path: "projects/backend/repeated.md", Kind: "repeated"})
		}
		k.shown(task, historyNow.AddDate(0, 0, i-24), marks...)
	}
	k.shown("cccc0009", historyNow.AddDate(0, 0, -80), store.NoteMark{Path: "projects/backend/helped.md", Kind: "shown"}, store.NoteMark{Path: "projects/backend/helped.md", Kind: "helped"},
		store.NoteMark{Path: "projects/backend/confused.md", Kind: "shown"}, store.NoteMark{Path: "projects/backend/confused.md", Kind: "confused"})
	if err := k.s.Store.AddNoteReads([]store.NoteRead{{At: historyNow.AddDate(0, 0, -2), Path: "projects/backend/read.md", Via: "file"}, {At: historyNow.AddDate(0, 0, -1), Path: "projects/backend/read.md", Via: "index"}}); err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("POST", "/api/wong/notes/rename", `{"path":"projects/backend/before.md","name":"after"}`); code != http.StatusOK {
		t.Fatalf("renaming = %d %s", code, body)
	}
	got := strings.Fields(k.brain("?by=unused").whys())
	slices.Sort(got)
	if want := "after:ignored/3/0 confused:ignored/4/0 read:ignored/3/2 repeated:ignored/3/0"; strings.Join(got, " ") != want {
		t.Errorf("given to three tasks and of use to none: %s\nwant %s", got, want)
	}
}

func TestTheUnusedNotesFollowTheSettingsAndTheTasks(t *testing.T) {
	k := setupBrain(t)
	k.lists()
	set := func(use config.NoteUse) {
		if err := k.s.Config.Update(func(c *config.Config) error { c.NoteUse = use; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	set(config.NoteUse{UnusedWeeks: 1, IgnoredAfter: 4})
	// Only limit was given within the week, and one of so few tasks is not ignored any more.
	if v := k.brain("?by=unused"); v.Weeks != 1 || v.whys() != "words:not_given/0/0 cache:not_given/3/0 idle:not_given/0/2 cents:not_given/1/0 short:not_given/1/0" {
		t.Errorf("in a week, %s", v.whys())
	}
	set(config.NoteUse{})
	// A task that goes on now has one, and one that moved was given where it was.
	k.addRaw("cccc0009", store.Running, `{"Received":{"block":["projects/manual/words.md"]}}`, historyNow.Add(-time.Hour), nil)
	k.shown("cccc0008", historyNow.AddDate(0, 0, -1), store.NoteMark{Path: "projects/backend/idle.md", Kind: "shown"})
	if code, body := k.do("POST", "/api/wong/notes/rename", `{"path":"projects/backend/idle.md","name":"restless"}`); code != http.StatusOK {
		t.Fatalf("renaming = %d %s", code, body)
	}
	if v := k.brain("?by=unused"); v.whys() != "cache:ignored/3/0" {
		t.Errorf("once given, %s", v.whys())
	}
}
