// Command kamar-seed fills an empty kamar data folder with tasks, pull requests and a release to try kamar on: a done
// task with two rounds, its gates, reviews, evidence and pull request, one that asks the user something, one that needs
// a person, one that failed and one in the backlog, two pull requests merged since the release with what they leave to
// do on deploying, a note of the brain left for the next release, and a device the browser signs in with.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// Seeded is what the seed made, printed as JSON for the scripts that drive kamar.
type Seeded struct {
	Token   string            `json:"token"`
	Tasks   map[string]string `json:"tasks"`
	Repo    string            `json:"repo"`
	Pulls   []int             `json:"pulls"`
	Release string            `json:"release"`
	// Next are the pull requests merged since the release, which wait for the next one, and Note the brain's note
	// left for it.
	Next []int  `json:"next"`
	Note string `json:"note"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "kamar-seed:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("kamar-seed", flag.ContinueOnError)
	data := fs.String("data", "", "the data folder to fill, which must hold no kamar.db yet")
	source := fs.String("repo", "", "the repository the tasks are of: a path or a URL git can clone")
	name := fs.String("name", "verify-kamar-seed/demo", "the GitHub repository, owner/name, the pull requests and the release are of")
	machine := fs.String("machine", "", "the computer the task that asks something ran on, empty for kamar's server")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *data == "" || *source == "" {
		return errors.New("give --data and --repo")
	}
	db := filepath.Join(*data, "kamar.db")
	if _, err := os.Stat(db); err == nil {
		return fmt.Errorf("%s exists: kamar-seed fills only an empty data folder", db)
	}
	if err := os.MkdirAll(*data, 0o700); err != nil {
		return err
	}
	s, err := store.Open(db)
	if err != nil {
		return err
	}
	defer s.Close()
	got, err := seed(s, *data, *source, *name, *machine, time.Now().UTC().Truncate(time.Second))
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(got)
}

func seed(s *store.Store, data, source, name, machine string, now time.Time) (Seeded, error) {
	got := Seeded{Tasks: map[string]string{}, Repo: name}
	_, token, err := s.AddDevice("verify-kamar browser")
	if err != nil {
		return got, err
	}
	got.Token = token
	test := gates.Gate{Name: "test", Command: "sh test.sh"}
	pr := func(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", name, n) }

	ended := func(key, text, on string, state store.State, r factory.Report, failure string) error {
		t, err := s.Add(store.Task{Source: source, Text: text, Gates: []gates.Gate{test}, WantsPR: true, Machine: on})
		if err != nil {
			return err
		}
		if err := s.Start(t.ID); err != nil {
			return err
		}
		if n := len(r.Rounds); n > 0 && r.Rounds[n-1].Tried {
			last := &r.Rounds[n-1]
			if last.Evidence, err = writeEvidence(factory.EvidenceDir(data, t.ID, last.Number), firstLine(text)); err != nil {
				return err
			}
		}
		r.ID = t.ID
		r.Worktree = repo.Worktree{Dir: filepath.Join(data, "worktrees", t.ID), Branch: "kamar/" + t.ID, Base: "main"}
		report, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if err := s.Finish(t.ID, state, report, failure); err != nil {
			return err
		}
		got.Tasks[key] = t.ID
		return nil
	}

	passed := gates.Outcome{Gate: test, OK: true, Output: "ok: 3 checks", Duration: 2 * time.Second}
	failed := gates.Outcome{Gate: test, ExitCode: 1, Output: "FAIL: greet() says \"hello\", want \"hola\"", Duration: 2 * time.Second}
	done := factory.Report{
		Rounds: []factory.Round{
			{Number: 1, Agent: agent.Result{Text: "Changed the greeting to Spanish.", Turns: 6, SessionID: "seed-done"},
				Gates: []gates.Outcome{failed},
				Review: &factory.Review{Summary: "The greeting still says hello in one place.",
					Findings: []factory.Finding{{File: "greet.sh", Line: 3, Severity: "major", Problem: "the second greeting still says hello", Fix: "say hola there too"}}}},
			{Number: 2, Agent: agent.Result{Text: "Fixed the second greeting.\n\nVerified: ran sh greet.sh and saw hola twice.", Turns: 3, SessionID: "seed-done"},
				Gates:    []gates.Outcome{passed},
				Review:   &factory.Review{Summary: "Both greetings say hola now.", Findings: []factory.Finding{{File: "greet.sh", Line: 1, Severity: "minor", Problem: "the comment still says hello"}}},
				Verified: "ran sh greet.sh and saw hola twice.", Tried: true},
		},
		Commits:  []string{"feat: greet in Spanish", "fix: the second greeting too"},
		DiffStat: " greet.sh | 4 ++--\n 1 file changed, 2 insertions(+), 2 deletions(-)",
		Log: []repo.Made{{SHA: "a1b2c3d", Subject: "feat: greet in Spanish", Author: "Kamar Verify", Date: now.Add(-50 * time.Minute)},
			{SHA: "d4e5f6a", Subject: "fix: the second greeting too", Author: "Kamar Verify", Date: now.Add(-40 * time.Minute)}},
		Changes: []repo.Change{{Path: "greet.sh", Status: "modified", Additions: 2, Deletions: 2,
			Patch: "@@ -1,3 +1,3 @@\n-echo hello\n+echo hola\n echo\n-echo hello again\n+echo hola otra vez\n"}},
	}
	if err := ended("done", "Greet in Spanish\n\nThe greeting says hello; it should say hola.", "", store.Done, done, ""); err != nil {
		return got, err
	}
	doneID := got.Tasks["done"]
	if err := s.SetPR(doneID, 7, pr(7)); err != nil {
		return got, err
	}

	question := "Should the farewell say adiós or hasta luego? I would pick adiós."
	asks := factory.Report{Question: question, Rounds: []factory.Round{{Number: 1, Asked: question,
		Agent: agent.Result{Text: "Two ways to say goodbye fit.\n\nQUESTION FOR THE USER\n" + question, Turns: 4, SessionID: "seed-asks"}}}}
	if err := ended("asks", "Say goodbye in Spanish too", machine, store.Waiting, asks, ""); err != nil {
		return got, err
	}

	human := factory.Report{NeedsHuman: true, Why: "the reviewer still blocks it after 2 rounds", Rounds: []factory.Round{
		{Number: 1, Agent: agent.Result{Text: "Added the date to the greeting.", Turns: 5, SessionID: "seed-needs-human"}, Gates: []gates.Outcome{passed},
			Review: &factory.Review{Summary: "It prints the date in the server's zone.",
				Findings: []factory.Finding{{File: "greet.sh", Line: 2, Severity: "blocker", Problem: "the date ignores the user's time zone"}}}},
		{Number: 2, Agent: agent.Result{Text: "Used UTC.", Turns: 3, SessionID: "seed-needs-human"}, Gates: []gates.Outcome{passed},
			Review: &factory.Review{Summary: "UTC is not the user's zone either.",
				Findings: []factory.Finding{{File: "greet.sh", Line: 2, Severity: "blocker", Problem: "UTC is not the user's time zone", Fix: "read TZ"}}}},
	}}
	if err := ended("needs_human", "Greet with today's date", "", store.NeedsHuman, human, "the reviewer still blocks it after 2 rounds"); err != nil {
		return got, err
	}

	if err := ended("failed", "Greet by name", "", store.Failed, factory.Report{}, "the computer running it stopped answering"); err != nil {
		return got, err
	}

	backlog, err := s.Add(store.Task{Source: source, Text: "Greet in French\n\nAdd a --fr flag that says bonjour.", Gates: []gates.Gate{test}, WantsPR: true, State: store.Backlog})
	if err != nil {
		return got, err
	}
	got.Tasks["backlog"] = backlog.ID

	merged := now.Add(-26 * time.Hour)
	brief, err := json.Marshal(factory.Brief{SHA: "h7",
		Summary: "Greets in Spanish: both greetings say hola.", Why: "The users speak Spanish.",
		Changes: []factory.BriefChange{{Area: "greeting", What: "hello becomes hola, twice", Files: []string{"greet.sh"}}},
		Risks:   []factory.BriefRisk{{Level: "medium", Area: "greeting", What: "scripts that read the greeting expect hello"}, {Level: "low", What: "a comment still says hello"}},
		Check:   []string{"Run sh greet.sh and read both lines."}})
	if err != nil {
		return got, err
	}
	six, err := json.Marshal(factory.Brief{SHA: "h6", Summary: "Adds the test script the gates run.", Why: "Kamar needs a check to judge changes."})
	if err != nil {
		return got, err
	}
	for _, p := range []store.Pull{
		{Repo: name, TaskID: doneID, Pull: github.Pull{Number: 7, Title: "Greet in Spanish", Author: "kamar-bot", State: "open", Draft: true,
			Head: "kamar/" + doneID, HeadSHA: "h7", Base: "main", URL: pr(7), Created: now.Add(-30 * time.Minute), Updated: now.Add(-30 * time.Minute)},
			Files: []github.File{{Path: "greet.sh", Status: "modified", Additions: 2, Deletions: 2}}},
		{Repo: name, Pull: github.Pull{Number: 8, Title: "Greet in uppercase", Author: "teammate", State: "open",
			Head: "upper", HeadSHA: "h8", Base: "main", URL: pr(8), Created: now.Add(-3 * time.Hour), Updated: now.Add(-2 * time.Hour)},
			Files: []github.File{{Path: "greet.sh", Status: "modified", Additions: 1, Deletions: 1}}},
		{Repo: name, Pull: github.Pull{Number: 6, Title: "Add the test script", Author: "teammate", State: "closed",
			Head: "tests", HeadSHA: "h6", Base: "main", URL: pr(6), MergeCommit: "m6", Created: now.Add(-48 * time.Hour), Updated: merged, Merged: &merged},
			Files: []github.File{{Path: "test.sh", Status: "added", Additions: 3}}},
	} {
		if err := s.SavePull(p); err != nil {
			return got, err
		}
		got.Pulls = append(got.Pulls, p.Pull.Number)
	}
	if err := s.SetBrief(name, 7, "h7", brief); err != nil {
		return got, err
	}
	if err := s.SetBrief(name, 6, "h6", six); err != nil {
		return got, err
	}
	if err := s.SetVisibility(name, false); err != nil {
		return got, err
	}
	got.Release = "v0.2.0"
	if err := s.SaveRelease(store.Release{Repo: name, Name: got.Release, SHA: "m6", At: merged.Add(time.Hour), Pulls: []int{6}}); err != nil {
		return got, err
	}
	notes, err := json.Marshal(factory.ReleaseNotes{Headline: "The greeting gets checked", Summary: "Kamar can now judge changes to the greeting.",
		Groups: []factory.ReleaseGroup{{Title: "Checks", Items: []string{"A test script for the greeting (#6)"}}}, Written: now})
	if err != nil {
		return got, err
	}
	if err := s.SetReleaseNotes(name, got.Release, notes); err != nil {
		return got, err
	}
	if err := seedNext(s, &got, source, now); err != nil {
		return got, err
	}
	return got, s.SetSynced(name, now)
}

// fillBody is the description of a pull request that leaves work for the deploy, in sections that the demo's
// kamar.yaml asks the page of the next release to show.
const fillBody = `Fills the table of greetings the script reads.

## Tested in the app
Ran sh greet.sh against a filled table: it printed hola and bonjour.

## Steps to deploy
Run the script once on production, after the deploy:

` + "```sh\nsh scripts/fill-greetings.sh\n```" + `

## Review
Fine.
`

// seedNext merges two pull requests after the release, #9 with sections and a script to run on deploying and #10
// with neither, and leaves a note on the repository's shelf of the brain for the next release.
func seedNext(s *store.Store, got *Seeded, source string, now time.Time) error {
	name := got.Repo
	pr := func(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", name, n) }
	nine, ten := now.Add(-2*time.Hour), now.Add(-time.Hour)
	for _, p := range []store.Pull{
		{Repo: name, Pull: github.Pull{Number: 9, Title: "Fill the greetings table", Author: "teammate", State: "closed", Body: fillBody,
			Head: "fill", HeadSHA: "h9", Base: "main", URL: pr(9), MergeCommit: "m9", Created: nine.Add(-time.Hour), Updated: nine, Merged: &nine},
			Files: []github.File{{Path: "scripts/fill-greetings.sh", Status: "added", Additions: 4}, {Path: "greet.sh", Status: "modified", Additions: 1, Deletions: 1}}},
		{Repo: name, Pull: github.Pull{Number: 10, Title: "Greet louder", Author: "teammate", State: "closed", Body: "Says the greeting with an exclamation mark.",
			Head: "louder", HeadSHA: "h10", Base: "main", URL: pr(10), MergeCommit: "m10", Created: ten.Add(-time.Hour), Updated: ten, Merged: &ten},
			Files: []github.File{{Path: "greet.sh", Status: "modified", Additions: 1, Deletions: 1}}},
	} {
		if err := s.SavePull(p); err != nil {
			return err
		}
		got.Pulls = append(got.Pulls, p.Pull.Number)
	}
	got.Next = []int{10, 9}
	brief, err := json.Marshal(factory.Brief{SHA: "h9", Summary: "Reads the greetings from a table, which a script fills.", Why: "The greetings grow past two.",
		Risks: []factory.BriefRisk{{Level: "high", Area: "deploy", What: "until the script runs on production, greet.sh prints nothing"}}})
	if err != nil {
		return err
	}
	if err := s.SetBrief(name, 9, "h9", brief); err != nil {
		return err
	}
	got.Note = "projects/" + repo.Name(source) + "/greetings-on-production.md"
	note := "---\nname: greetings-on-production\ndescription: Tell the support team the greetings changed once the next release is out\n" +
		"kind: project\npending: release\n---\nOnce the next release is out, tell the support team that the greeting now ends with an exclamation mark.\n"
	_, err = s.PutBrain(got.Note, []byte(note), "", "kamar-seed", "seed")
	return err
}

// writeEvidence leaves in dir what a round's agent leaves when it tries its change: a screenshot and a log.
func writeEvidence(dir, what string) ([]factory.EvidenceFile, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := range 180 {
		for x := range 320 {
			c := color.RGBA{R: 30, G: 32, B: 40, A: 255}
			if y > 40 && y < 70 && x > 20 && x < 300 {
				c = color.RGBA{R: 94, G: 106, B: 210, A: 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	log := "# " + what + "\n\n- Ran `sh greet.sh`: it printed `hola` and `hola otra vez`.\n"
	var files []factory.EvidenceFile
	for _, f := range []struct {
		name string
		data []byte
	}{{"greeting.png", buf.Bytes()}, {"log.md", []byte(log)}} {
		if err := os.WriteFile(filepath.Join(dir, f.name), f.data, 0o600); err != nil {
			return nil, err
		}
		files = append(files, factory.EvidenceFile{Name: f.name, Kind: factory.EvidenceKind(f.name), Size: int64(len(f.data))})
	}
	return files, nil
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}
