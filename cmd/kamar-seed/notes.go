package main

import (
	"encoding/json"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// seedNotes has the brain's notes serve the seeded tasks as Trust measures it: a few more notes on the repository's
// shelf and a preference, the notes some tasks of the week received, a finding that repeats one of them, and the
// notes the user's sessions read, each with how it reached them.
func seedNotes(s *store.Store, got *Seeded, source string, now time.Time) error {
	shelf := repo.Name(source)
	dir := "projects/" + shelf + "/"
	note := func(name, kind, scope, description, extra string) string {
		return "---\nname: " + name + "\ndescription: " + description + "\nkind: " + kind + "\nscope: " + scope + "\n" + extra + "---\n\nSeeded.\n"
	}
	project := "project:" + shelf
	files := map[string]string{
		dir + "greeting-comments-say-hola.md": note("greeting-comments-say-hola", "pitfall", project,
			"The comments of greet.sh say hola, never hello", "tags: [greeting, comments]\napplies_to: [greet.sh]\n"),
		dir + "tests-run-offline.md": note("tests-run-offline", "pitfall", project, "test.sh runs offline: it reaches no network",
			"sources:\n  - file:"+shelf+"/test.sh\n"),
		dir + "releases-go-by-tags.md":   note("releases-go-by-tags", "decision", project, "A release goes out when a tag is pushed", ""),
		dir + "old-greeting-was-bash.md": note("old-greeting-was-bash", "pitfall", project, "The first greeting was a bash function", ""),
		"me/small-commits.md":            note("small-commits", "preference", "global", "Small commits, one change each", ""),
	}
	for p, content := range files {
		if _, err := s.PutBrain(p, []byte(content), "", "kamar-seed", "seed"); err != nil {
			return err
		}
	}
	block := []string{got.Decision, "me/small-commits.md"}
	for key, received := range map[string]factory.Received{
		"first_pass": {Block: block, Files: []string{dir + "greeting-comments-say-hola.md", got.Decision}},
		"minors":     {Block: block, Files: []string{dir + "greeting-comments-say-hola.md"}},
		"returned":   {Block: block, Files: []string{dir + "greeting-comments-say-hola.md", dir + "tests-run-offline.md"}},
		"answered":   {Block: block},
		"resumed":    {Block: block, Files: []string{dir + "tests-run-offline.md"}},
	} {
		id := got.Tasks[key]
		t, err := s.Get(id)
		if err != nil {
			return err
		}
		var r factory.Report
		if err := json.Unmarshal(t.Report, &r); err != nil {
			return err
		}
		r.Received = &received
		report, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if _, err := s.DB().Exec(`UPDATE tasks SET report = ? WHERE id = ?`, string(report), id); err != nil {
			return err
		}
	}
	var reads []store.NoteRead
	for i, rd := range []struct {
		path, via string
		prompted  bool
	}{
		{got.Decision, "prompt", true},
		{dir + "greeting-comments-say-hola.md", "prompt", true},
		{dir + "releases-go-by-tags.md", "prompt", true},
		{dir + "tests-run-offline.md", "file", false},
		{dir + "greeting-comments-say-hola.md", "file", false},
		{dir + "old-greeting-was-bash.md", "search", false},
		{got.Decision, "index", false},
		{dir + "releases-go-by-tags.md", "index", false},
		{"me/small-commits.md", "index", false},
	} {
		reads = append(reads, store.NoteRead{At: now.Add(-time.Duration(i+1) * time.Hour), Path: rd.path, Via: rd.via, Prompted: rd.prompted})
	}
	return s.AddNoteReads(reads)
}
