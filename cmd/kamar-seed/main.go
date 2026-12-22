// Command kamar-seed fills an empty kamar data folder with tasks, pull requests and a release to try kamar on: a done
// task with two rounds, its gates, reviews, evidence and pull request, one that asks the user something, one that needs
// a person, one that failed and one in the backlog, two pull requests merged since the release with what they leave to
// do on deploying, a note of the brain left for the next release, the tasks the page of trust measures, a pull request
// kamar merges by itself, a task with a change of 5000 lines, and a device the browser signs in with.
package main

import (
	"bytes"
	_ "embed"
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
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/watch"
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
	// Small are the small pull requests of one author the review of the inbox puts in a batch, and Proposal the
	// proposal to keep a note in the brain that waits for the user.
	Small    []int  `json:"small"`
	Proposal string `json:"proposal"`
	// Decision is the brain's decision note that someone else's pull request, #8, goes against.
	Decision string `json:"decision"`
	// Guards are the guards, by kind: the CI of main in red, a new error, and someone else's pull request sitting idle.
	Guards map[string]string `json:"guards"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "kamar-seed:", err)
		os.Exit(1)
	}
}

// web is the address of the GitHub the seeded pull requests and runs are on.
var web = config.PublicGitHubWeb

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("kamar-seed", flag.ContinueOnError)
	data := fs.String("data", "", "the data folder to fill, which must hold no kamar.db yet")
	source := fs.String("repo", "", "the repository the tasks are of: a path or a URL git can clone")
	name := fs.String("name", "verify-kamar-seed/demo", "the GitHub repository, owner/name, the pull requests and the release are of")
	machine := fs.String("machine", "", "the computer the task that asks something ran on, empty for kamar's server")
	fs.StringVar(&web, "github", config.PublicGitHubWeb, "the address of the GitHub the repository is on")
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
	pr := func(n int) string { return fmt.Sprintf(web+"/%s/pull/%d", name, n) }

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
		stamp(&r, now)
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
			{Number: 1, Agent: paid(agent.Result{Subtype: "success", Text: "Changed the greeting to Spanish.", Turns: 6, SessionID: "seed-done"}, 1.84),
				Gates: []gates.Outcome{failed},
				Review: &factory.Review{Summary: "The greeting still says hello in one place.",
					Findings: []factory.Finding{{File: "greet.sh", Line: 3, Severity: "major", Problem: "the second greeting still says hello", Fix: "say hola there too"}}}},
			{Number: 2, Agent: after(paid(agent.Result{Subtype: "success", Text: "Fixed the second greeting.\n\nVerified: ran sh greet.sh and saw hola twice.", Turns: 3, SessionID: "seed-done"}, 0.62), 1.84),
				Gates: []gates.Outcome{passed},
				Review: &factory.Review{Summary: "Both greetings say hola now.", Findings: []factory.Finding{{File: "greet.sh", Line: 1, Severity: "minor", Problem: "the comment still says hello"}},
					Agent: paid(agent.Result{Subtype: "success", Turns: 5}, 0.38)},
				Verified: "ran sh greet.sh and saw hola twice.", Tried: true, Trial: ptr(after(paid(agent.Result{Subtype: "success", Turns: 4, SessionID: "seed-done"}, 0.53), 2.46))},
		},
		Learn: ptr(after(paid(agent.Result{Subtype: "success", Turns: 1, SessionID: "seed-done"}, 0.06), 2.99)),
		Learned: []memory.Lesson{
			{Name: "greeting-in-two-places", Description: "greet.sh prints the greeting twice: a change to it goes in both lines", Kind: "pitfall",
				Body: "greet.sh echoes the greeting on its first and third lines; test.sh checks both."},
			{Name: "test-checks-three-things", Description: "sh test.sh runs three checks", Kind: "pitfall", Body: "sh test.sh prints ok: 3 checks when it passes."},
		},
		NoteVerdicts: []memory.NoteVerdict{{Name: "greeting-in-two-places", Keep: true},
			{Name: "test-checks-three-things", Reason: "trivial", Why: "test.sh says it when it runs."}},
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
	if err := seedRuns(data, doneID, now); err != nil {
		return got, err
	}
	if err := s.SetPR(doneID, 7, pr(7)); err != nil {
		return got, err
	}

	farewell := factory.Decision{Question: "Should the farewell say adiós or hasta luego?",
		Context: "Both fit the greeting; the README shows the farewell in its example.",
		Options: []factory.Option{
			{Label: "adiós", Effect: "Short and as formal as the greeting; I would pick it for that."},
			{Label: "hasta luego", Effect: "Friendlier; the README example changes with it."},
			{Label: "Both, by an option", Effect: "greet.sh takes --casual; more to test."},
		}, Recommended: 1}
	question := farewell.Text()
	asks := factory.Report{Question: question, Decision: &farewell, Rounds: []factory.Round{{Number: 1, Asked: question,
		Agent: agent.Result{Text: "Two ways to say goodbye fit.\n\nQUESTION FOR THE USER\n" + question, Turns: 4, SessionID: "seed-asks"}}}}
	if err := ended("asks", "Say goodbye in Spanish too", machine, store.Waiting, asks, ""); err != nil {
		return got, err
	}

	human := factory.Report{NeedsHuman: true, Why: "the reviewer still blocks it after 2 rounds", Rounds: []factory.Round{
		{Number: 1, Agent: paid(agent.Result{Subtype: "success", Text: "Added the date to the greeting.", Turns: 5, SessionID: "seed-needs-human"}, 2.35), Gates: []gates.Outcome{passed},
			Review: &factory.Review{Summary: "It prints the date in the server's zone.", Agent: paid(agent.Result{Subtype: "success", Turns: 6}, 0.47),
				Findings: []factory.Finding{{File: "greet.sh", Line: 2, Severity: "blocker", Problem: "the date ignores the user's time zone"}}}},
		{Number: 2, Agent: after(paid(agent.Result{Subtype: "success", Text: "Used UTC.", Turns: 3, SessionID: "seed-needs-human"}, 1.41), 2.35), Gates: []gates.Outcome{passed},
			Review: &factory.Review{Summary: "UTC is not the user's zone either.", Agent: paid(agent.Result{Subtype: "success", Turns: 5}, 0.44),
				Findings: []factory.Finding{{File: "greet.sh", Line: 2, Severity: "blocker", Problem: "UTC is not the user's time zone", Fix: "read TZ"}}}},
	}}
	human.Decision = factory.ReviewerStop(2, "A reviewer who read your change found these problems:\n- [blocker] greet.sh:2: UTC is not the user's time zone Fix: read TZ\n")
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
	// #8, someone else's, made two choices nobody asked for, the first against a decision the brain keeps.
	eight, err := json.Marshal(factory.Brief{SHA: "h8", Summary: "Shouts the greeting: HELLO instead of hello.", Why: "Nothing says why.",
		Changes: []factory.BriefChange{{Area: "greeting", What: "the greeting goes through tr to uppercase", Files: []string{"greet.sh"}}},
		Decisions: []factory.BriefDecision{
			{What: "The greeting is written in uppercase.", Instead: "lowercase, as now", Kind: factory.DecisionProduct, Files: []string{"greet.sh"}, Against: "greetings-stay-lowercase"},
			{What: "The greeting ends with three exclamation marks.", Instead: "a single exclamation mark", Kind: factory.DecisionDesign, Files: []string{"greet.sh"}},
			{What: "It changes the case with tr.", Instead: "awk", Kind: factory.DecisionTechnical, Files: []string{"greet.sh"}},
		},
		Risks: []factory.BriefRisk{{Level: "low", Area: "greeting", What: "scripts that read the greeting expect lowercase"}}})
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
	if err := s.SetBrief(name, 8, "h8", eight); err != nil {
		return got, err
	}
	got.Decision = "projects/" + repo.Name(source) + "/greetings-stay-lowercase.md"
	decision := "---\nname: greetings-stay-lowercase\ndescription: The greetings are written in lowercase, as every text of the product\n" +
		"kind: decision\nscope: project:" + repo.Name(source) + "\napplies_to: [greet.sh]\n---\nDecided when the greeting was first written.\n"
	if _, err := s.PutBrain(got.Decision, []byte(decision), "", "kamar-seed", "seed"); err != nil {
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
	if err := seedTrust(s, &got, data, source, now); err != nil {
		return got, err
	}
	if err := seedAlone(s, &got, data, source, now); err != nil {
		return got, err
	}
	if err := seedNotes(s, &got, source, now); err != nil {
		return got, err
	}
	if err := seedGone(s, now); err != nil {
		return got, err
	}
	if err := seedBig(s, &got, data, source, now); err != nil {
		return got, err
	}
	if err := seedReview(s, &got, now); err != nil {
		return got, err
	}
	if err := seedGuards(s, &got, source, now); err != nil {
		return got, err
	}
	if err := s.SetUsage(agent.Usage{Status: "allowed", FiveHour: agent.Window{Utilization: 0.12, ResetsAt: now.Add(3 * time.Hour)},
		SevenDay: agent.Window{Utilization: 0.88, ResetsAt: now.Add(72 * time.Hour)}}); err != nil {
		return got, err
	}
	return got, s.SetSynced(name, now)
}

// seedReview adds what the review of the inbox puts together and decides besides the rest: three small pull requests
// of one author, with briefs and no high risks, and a proposal to keep a note in the brain.
func seedReview(s *store.Store, got *Seeded, now time.Time) error {
	name := got.Repo
	for i, p := range []struct{ title, summary, file string }{
		{"fix: Trim the trailing space of the greeting", "The greeting no longer ends with a space.", "greet.sh"},
		{"docs: Say how to run the test script", "The README says to run sh test.sh before a pull request.", "README.md"},
		{"fix: Quote the name in test.sh", "test.sh quotes the name it passes, so a name with a space works.", "test.sh"},
	} {
		n := 21 + i
		at := now.Add(-time.Duration(5-i) * time.Hour)
		pull := store.Pull{Repo: name, Pull: github.Pull{Number: n, Title: p.title, Author: "contributor", State: "open",
			Head: fmt.Sprintf("small-%d", n), HeadSHA: fmt.Sprintf("h%d", n), Base: "main", URL: fmt.Sprintf(web+"/%s/pull/%d", name, n), Created: at, Updated: at},
			Files: []github.File{{Path: p.file, Status: "modified", Additions: 2 + i, Deletions: 1}}}
		if err := s.SavePull(pull); err != nil {
			return err
		}
		brief, err := json.Marshal(factory.Brief{SHA: pull.Pull.HeadSHA, Summary: p.summary, Why: "A small fix the author found.",
			Changes: []factory.BriefChange{{Area: "greeting", What: p.summary, Files: []string{p.file}}},
			Risks:   []factory.BriefRisk{{Level: "low", What: "nothing beyond the line it changes"}}})
		if err != nil {
			return err
		}
		if err := s.SetBrief(name, n, pull.Pull.HeadSHA, brief); err != nil {
			return err
		}
		got.Pulls = append(got.Pulls, n)
		got.Small = append(got.Small, n)
	}
	note := "---\nname: greet-reads-its-name\ndescription: greet.sh greets the name it is given as its first argument\n---\n\nThe tests pass the name as the first argument.\n"
	p, err := s.Propose(store.Proposal{Why: "Keep in the brain how greet.sh takes its name", Items: []store.Item{{Kind: "note", Repo: name, Shelf: "projects/demo",
		Note: note}}})
	if err != nil {
		return err
	}
	got.Proposal = p.ID
	return nil
}

// GoneRepo is a repository kamar followed and that is no longer in its configuration, as one archived: its pull
// requests stay in the store, still open, and the inbox must not show them.
const GoneRepo = "verify-kamar-seed/archived"

func seedGone(s *store.Store, now time.Time) error {
	for _, n := range []int{35, 36, 37} {
		if err := s.SavePull(store.Pull{Repo: GoneRepo, Pull: github.Pull{Number: n, Title: fmt.Sprintf("fix: an old change of the archived repository (#%d)", n),
			Author: "teammate", State: "open", Head: fmt.Sprintf("old-%d", n), HeadSHA: fmt.Sprintf("g%d", n), Base: "main",
			URL: fmt.Sprintf(web+"/%s/pull/%d", GoneRepo, n), Created: now.Add(-20 * 24 * time.Hour), Updated: now.Add(-20 * 24 * time.Hour)},
			Files: []github.File{{Path: "old.sh", Status: "modified", Additions: 1, Deletions: 1}}}); err != nil {
			return err
		}
	}
	return nil
}

// aloneText is the task of the pull request that meets every condition to be merged on its own.
const aloneText = `Greet in Galician

Add a --gl flag that says bos días.

Done when:
- sh greet.sh --gl prints bos días.
- sh test.sh passes.`

// seedAlone adds #17, the pull request of a done task that meets every condition for kamar to merge it by itself
// in a repository with automerge: safe: approved with nothing left, its evidence map complete, its gates passed at the
// commit it is at, a green check there that stands for what kamar read of GitHub, a small change outside the
// protected paths and a brief of that commit with no new risk. #7 lacks several. It also has #11 merged by kamar by
// itself, for the page of trust to count.
func seedAlone(s *store.Store, got *Seeded, data, source string, now time.Time) error {
	name := got.Repo
	test := gates.Gate{Name: "test", Command: "sh test.sh"}
	t, err := s.Add(store.Task{Source: source, Text: aloneText, Issue: "DEMO-17", Gates: []gates.Gate{test}, WantsPR: true})
	if err != nil {
		return err
	}
	if err := s.Start(t.ID); err != nil {
		return err
	}
	media, err := writeMedia(factory.EvidenceDir(data, t.ID, 1))
	if err != nil {
		return err
	}
	evidence, err := writeEvidence(factory.EvidenceDir(data, t.ID, 1), "Greet in Galician")
	if err != nil {
		return err
	}
	evidence = append(media, evidence...)
	r := factory.Report{ID: t.ID, Worktree: repo.Worktree{Dir: filepath.Join(data, "worktrees", t.ID), Branch: "kamar/" + t.ID, Base: "main"},
		Rounds: []factory.Round{{Number: 1, Agent: paid(agent.Result{Subtype: "success", Text: "Added --gl.\n\nVerified: ran sh greet.sh --gl and saw bos días.", Turns: 4, SessionID: "seed-alone"}, 0.77),
			Gates:    []gates.Outcome{{Gate: test, OK: true, Output: "ok: 4 checks", Duration: 2 * time.Second}},
			Review:   &factory.Review{Summary: "Adds the flag as asked, with its test.", Agent: paid(agent.Result{Subtype: "success", Turns: 4}, 0.26)},
			Verified: "ran sh greet.sh --gl and saw bos días.", Tried: true, Trial: ptr(paid(agent.Result{Subtype: "success", Turns: 3}, 0.34)), Evidence: evidence,
			Proofs: []factory.Proof{{Point: "sh greet.sh --gl prints bos días.", Files: []string{"greeting-2-gl.png", "greeting-3-run.webm"}}, {Point: "sh test.sh passes.", Files: []string{"log.md"}}}}},
		Commits: []string{"feat: greet in Galician"},
		Log:     []repo.Made{{SHA: "h17", Subject: "feat: greet in Galician", Author: "Kamar Verify", Date: now.Add(-20 * time.Minute)}},
	}
	stamp(&r, now)
	report, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := s.Finish(t.ID, store.Done, report, ""); err != nil {
		return err
	}
	got.Tasks["alone"] = t.ID
	pr := fmt.Sprintf(web+"/%s/pull/17", name)
	if err := s.SetPR(t.ID, 17, pr); err != nil {
		return err
	}
	if err := s.SavePull(store.Pull{Repo: name, TaskID: t.ID, Pull: github.Pull{Number: 17, Title: "Greet in Galician", Author: "kamar-bot", State: "open",
		Head: "kamar/" + t.ID, HeadSHA: "h17", Base: "main", URL: pr, Created: now.Add(-15 * time.Minute), Updated: now.Add(-15 * time.Minute)},
		Files: []github.File{{Path: "greet.sh", Status: "modified", Additions: 6, Deletions: 1}, {Path: "test.sh", Status: "modified", Additions: 2}}}); err != nil {
		return err
	}
	got.Pulls = append(got.Pulls, 17)
	brief, err := json.Marshal(factory.Brief{SHA: "h17", Summary: "Greets in Galician with --gl.", Why: "Some users speak Galician.",
		Changes: []factory.BriefChange{{Area: "greeting", What: "a --gl flag that says bos días", Files: []string{"greet.sh", "test.sh"}}},
		Risks:   []factory.BriefRisk{{Level: "low", Area: "greeting", What: "an unknown flag still says hello"}}})
	if err != nil {
		return err
	}
	if err := s.SetBrief(name, 17, "h17", brief); err != nil {
		return err
	}
	checks, err := json.Marshal(watch.Checked{SHA: "h17", Total: 1, Passed: 1})
	if err != nil {
		return err
	}
	if err := s.SetFlag(watch.ChecksRead(name, 17), string(checks)); err != nil {
		return err
	}
	return s.SetFlag(watch.MergedAlone+got.Tasks["first_pass"], fmt.Sprintf("%s#11", name))
}

// seedTrust adds the tasks the page of trust measures besides the others: one approved at its first round and one
// with a round at its minor findings, both with their pull requests merged; one a person gave something back to after
// it ended, one whose question the user answered, one cut short and gone on with, and one of the week before. They
// are backdated, to have times to measure, and their pull requests merged before the release, to leave the next one
// as it is.
func seedTrust(s *store.Store, got *Seeded, data, source string, now time.Time) error {
	name := got.Repo
	test := gates.Gate{Name: "test", Command: "sh test.sh"}
	passed := []gates.Outcome{{Gate: test, OK: true, Output: "ok: 3 checks", Duration: 2 * time.Second}}
	broken := []gates.Outcome{{Gate: test, ExitCode: 1, Output: "FAIL: greet() says \"hello\"", Duration: 2 * time.Second}}
	approved := &factory.Review{Summary: "Does what the task asks.", Agent: paid(agent.Result{Subtype: "success", Turns: 4}, 0.31)}
	minor := &factory.Review{Summary: "Does what the task asks.", Findings: []factory.Finding{{File: "greet.sh", Line: 1, Severity: "minor", Problem: "a comment still says hello"}},
		Agent: paid(agent.Result{Subtype: "success", Turns: 4}, 0.29)}
	said := func(text string, usd float64) agent.Result {
		return paid(agent.Result{Subtype: "success", Text: text, Turns: 3, SessionID: "seed-trust"}, usd)
	}
	pr := func(n int) string { return fmt.Sprintf(web+"/%s/pull/%d", name, n) }

	type step struct {
		state   store.State
		rounds  []factory.Round
		failure string
		reply   string
		// proofs, when set, are the last round's evidence map, with the evidence writeEvidence leaves.
		proofs []factory.Proof
	}
	// run takes a task through its steps as kamar would, the user going on between them, and backdates it: created
	// ago, at work for worked in all, ended a minute after.
	run := func(key, text string, ago, worked time.Duration, steps ...step) (string, error) {
		t, err := s.Add(store.Task{Source: source, Text: text, Gates: []gates.Gate{test}, WantsPR: true})
		if err != nil {
			return "", err
		}
		for i, st := range steps {
			if i > 0 {
				if err := s.Answer(t.ID, st.reply); err != nil {
					return "", err
				}
			}
			if err := s.Start(t.ID); err != nil {
				return "", err
			}
			if n := len(st.rounds); n > 0 && st.proofs != nil {
				last := &st.rounds[n-1]
				if last.Evidence, err = writeEvidence(factory.EvidenceDir(data, t.ID, last.Number), firstLine(text)); err != nil {
					return "", err
				}
				last.Proofs = st.proofs
			}
			r := factory.Report{ID: t.ID, Rounds: st.rounds, Commits: []string{"feat: " + strings.ToLower(firstLine(text))},
				Worktree: repo.Worktree{Dir: filepath.Join(data, "worktrees", t.ID), Branch: "kamar/" + t.ID, Base: "main"}}
			if n := len(st.rounds); n > 0 && st.rounds[n-1].Asked != "" {
				r.Question = st.rounds[n-1].Asked
			}
			report, err := json.Marshal(r)
			if err != nil {
				return "", err
			}
			if err := s.Finish(t.ID, st.state, report, st.failure); err != nil {
				return "", err
			}
		}
		created := now.Add(-ago)
		started := created.Add(3 * time.Minute)
		at := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
		if _, err := s.DB().Exec(`UPDATE tasks SET created_at = ?, first_started_at = ?, started_at = ?, finished_at = ?, worked = ? WHERE id = ?`,
			at(created), at(started), at(started), at(started.Add(worked+time.Minute)), int64(worked/time.Second), t.ID); err != nil {
			return "", err
		}
		got.Tasks[key] = t.ID
		return t.ID, nil
	}
	merge := func(id string, n int, after time.Duration) error {
		t, err := s.Get(id)
		if err != nil {
			return err
		}
		if err := s.SetPR(id, n, pr(n)); err != nil {
			return err
		}
		at := t.Finished.Add(after)
		got.Pulls = append(got.Pulls, n)
		return s.SavePull(store.Pull{Repo: name, TaskID: id, Pull: github.Pull{Number: n, Title: firstLine(t.Text), Author: "kamar-bot", State: "closed",
			Head: "kamar/" + id, HeadSHA: fmt.Sprintf("h%d", n), Base: "main", URL: pr(n), MergeCommit: fmt.Sprintf("m%d", n),
			Created: t.Finished, Updated: at, Merged: &at}, Files: []github.File{{Path: "greet.sh", Status: "modified", Additions: 1, Deletions: 1}}})
	}

	first, err := run("first_pass", "Greet in Catalan", 40*time.Hour, 20*time.Minute,
		step{state: store.Done, rounds: []factory.Round{{Number: 1, Agent: said("Said bon dia.", 0.84), Gates: passed, Review: approved}},
			proofs: []factory.Proof{{Point: "sh greet.sh --ca prints bon dia.", Files: []string{"greeting.png"}}, {Point: "sh test.sh passes.", Files: []string{"log.md"}}}})
	if err != nil {
		return err
	}
	if err := merge(first, 11, 3*time.Hour); err != nil {
		return err
	}
	// #11 merged by itself: what the inbox shows of it to look back at, its brief among it.
	brief, err := json.Marshal(factory.Brief{SHA: "h11", Summary: "Greets in Catalan with --ca.", Why: "Some users speak Catalan.",
		Changes: []factory.BriefChange{{Area: "greeting", What: "a --ca flag that says bon dia", Files: []string{"greet.sh"}}}})
	if err != nil {
		return err
	}
	if err := s.SetBrief(name, 11, "h11", brief); err != nil {
		return err
	}
	minors, err := run("minors", "Greet in Basque", 38*time.Hour, 30*time.Minute,
		step{state: store.Done, rounds: []factory.Round{{Number: 1, Agent: said("Said kaixo.", 1.12), Gates: passed, Review: minor},
			{Number: 2, Minors: true, Agent: after(said("Fixed the comment.", 0.37), 1.12), Gates: passed, Review: approved}}})
	if err != nil {
		return err
	}
	if err := merge(minors, 12, 5*time.Hour); err != nil {
		return err
	}
	one := factory.Round{Number: 1, Agent: said("Said olá.", 0.95), Gates: passed, Review: approved}
	returned, err := run("returned", "Greet in Portuguese", 30*time.Hour, 50*time.Minute,
		step{state: store.Done, rounds: []factory.Round{one}},
		step{state: store.Done, reply: "It should say olá also in the second line", rounds: []factory.Round{one,
			{Number: 2, Told: "It should say olá also in the second line", Agent: after(said("Both lines say olá.", 0.58), 0.95), Gates: passed, Review: approved}}})
	if err != nil {
		return err
	}
	if err := s.SetPR(returned, 13, pr(13)); err != nil {
		return err
	}
	question := "Should it say ciao or buongiorno?"
	asked := factory.Round{Number: 1, Asked: question, Agent: said("QUESTION FOR THE USER\n"+question, 0.46)}
	answered, err := run("answered", "Greet in Italian", 20*time.Hour, 25*time.Minute,
		step{state: store.Waiting, rounds: []factory.Round{asked}},
		step{state: store.Done, reply: "ciao", rounds: []factory.Round{asked,
			{Number: 2, Told: "ciao", Agent: after(said("Said ciao.", 0.71), 0.46), Gates: passed, Review: approved}}})
	if err != nil {
		return err
	}
	if err := s.SetPR(answered, 14, pr(14)); err != nil {
		return err
	}
	cut := factory.Round{Number: 1, Cut: true, Agent: agent.Result{SessionID: "seed-trust"}}
	resumed, err := run("resumed", "Greet in German", 10*time.Hour, 40*time.Minute,
		step{state: store.Failed, rounds: []factory.Round{cut}, failure: "the round was cut: the kamar running it stopped"},
		step{state: store.Done, reply: "Go on", rounds: []factory.Round{cut,
			{Number: 2, Told: "Go on", Agent: said("Said hallo.", 0.66), Gates: passed, Review: approved}}})
	if err != nil {
		return err
	}
	if err := s.SetPR(resumed, 15, pr(15)); err != nil {
		return err
	}
	before, err := run("last_week", "Greet in Dutch", 7*24*time.Hour, 35*time.Minute,
		step{state: store.Done, rounds: []factory.Round{{Number: 1, Agent: costOnly(said("Said hallo.", 0.9)), Gates: broken},
			{Number: 2, Agent: costOnly(after(said("Said hoi.", 0.4), 0.9)), Gates: passed,
				Review: &factory.Review{Summary: approved.Summary, Agent: costOnly(approved.Agent)}}}})
	if err != nil {
		return err
	}
	return s.SetPR(before, 16, pr(16))
}

// paid is res as a run that cost usd, with tokens in the proportions of a real one, mostly reads of the cache, and as
// long as one that costs that takes.
func paid(res agent.Result, usd float64) agent.Result {
	res.CostUSD = usd
	res.Duration = time.Duration(usd * float64(6*time.Minute)).Round(time.Second)
	res.Tokens = agent.Tokens{Input: int64(usd * 40), Output: int64(usd * 9000), CacheWrite: int64(usd * 45000), CacheRead: int64(usd * 700000)}
	return res
}

// after is res as a run that went on in a session that had cost before already: Claude Code's total_cost_usd counts
// the whole session.
func after(res agent.Result, before float64) agent.Result {
	res.CostUSD += before
	return res
}

func ptr[T any](v T) *T { return &v }

// stamp gives the rounds of a seeded task the times kamar keeps of them, all at when it was seeded, as it starts then.
func stamp(r *factory.Report, at time.Time) {
	for i := range r.Rounds {
		rd := &r.Rounds[i]
		rd.Started, rd.Worked, rd.Ended = at, at, at
		if rd.Tried {
			rd.TriedAt = at
		}
		if rd.Review != nil {
			rd.Review.At = at
		}
	}
}

// costOnly is res as kamar kept it before it read the tokens: its cost alone.
func costOnly(res agent.Result) agent.Result {
	res.Tokens = agent.Tokens{}
	return res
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
	pr := func(n int) string { return fmt.Sprintf(web+"/%s/pull/%d", name, n) }
	nine, ten := now.Add(-2*time.Hour), now.Add(-time.Hour)
	for _, p := range []store.Pull{
		{Repo: name, Pull: github.Pull{Number: 9, Title: "feat: Fill the greetings table", Author: "teammate", State: "closed", Body: fillBody,
			Head: "fill", HeadSHA: "h9", Base: "main", URL: pr(9), MergeCommit: "m9", Created: nine.Add(-time.Hour), Updated: nine, Merged: &nine},
			Files: []github.File{{Path: "scripts/fill-greetings.sh", Status: "added", Additions: 4}, {Path: "greet.sh", Status: "modified", Additions: 1, Deletions: 1}}},
		{Repo: name, Pull: github.Pull{Number: 10, Title: "fix: Greet louder", Author: "teammate", State: "closed", Body: "Says the greeting with an exclamation mark.",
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
		Changes: []factory.BriefChange{{Area: "greetings", What: "a table of greetings", Files: []string{"greet.sh"}}, {Area: "scripts", What: "the script that fills it"}},
		Risks:   []factory.BriefRisk{{Level: "high", Area: "deploy", What: "until the script runs on production, greet.sh prints nothing"}},
		Check:   []string{"Run sh greet.sh on production right after the script"}})
	if err != nil {
		return err
	}
	if err := s.SetBrief(name, 9, "h9", brief); err != nil {
		return err
	}
	loud, err := json.Marshal(factory.Brief{SHA: "h10", Summary: "Ends the greeting with an exclamation mark.", Why: "It read flat.",
		Changes: []factory.BriefChange{{Area: "greetings", What: "an exclamation mark"}},
		Risks:   []factory.BriefRisk{{Level: "low", Area: "greetings", What: "a script that reads the greeting word for word stops matching"}}})
	if err != nil {
		return err
	}
	if err := s.SetBrief(name, 10, "h10", loud); err != nil {
		return err
	}
	ci := store.BranchCI{Branch: "main", State: "failing", Workflow: "deploy", URL: web + "/" + name + "/actions",
		Since: now.Add(-26 * time.Hour), Read: now}
	if err := s.SetBranchCI(name, &ci); err != nil {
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
	shot, err := screenshot(40, color.RGBA{R: 94, G: 106, B: 210, A: 255})
	if err != nil {
		return nil, err
	}
	log := "# " + what + "\n\n- Ran `sh greet.sh`: it printed `hola` and `hola otra vez`.\n"
	return leave(dir, []named{{"greeting.png", shot}, {"log.md", []byte(log)}})
}

// greetingVideo is a three second recording of a bar crossing a dark screen, the video a trial leaves.
//
//go:embed greeting.webm
var greetingVideo []byte

// writeMedia leaves in dir more screenshots and a video, for a round with a sequence of them to pass through.
func writeMedia(dir string) ([]factory.EvidenceFile, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	var files []named
	for i, s := range []struct {
		name string
		y    int
		c    color.RGBA
	}{{"greeting-1-help.png", 20, color.RGBA{R: 120, G: 160, B: 110, A: 255}}, {"greeting-2-gl.png", 75, color.RGBA{R: 210, G: 140, B: 70, A: 255}}, {"greeting-4-error.png", 130, color.RGBA{R: 200, G: 80, B: 80, A: 255}}} {
		shot, err := screenshot(s.y, s.c)
		if err != nil {
			return nil, err
		}
		files = append(files, named{s.name, shot})
		if i == 1 {
			files = append(files, named{"greeting-3-run.webm", greetingVideo})
		}
	}
	return leave(dir, files)
}

type named struct {
	name string
	data []byte
}

// screenshot is a dark 320×180 PNG with a bar of colour c from height y.
func screenshot(y0 int, c color.RGBA) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := range 180 {
		for x := range 320 {
			px := color.RGBA{R: 30, G: 32, B: 40, A: 255}
			if y > y0 && y < y0+30 && x > 20 && x < 300 {
				px = c
			}
			img.Set(x, y, px)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func leave(dir string, files []named) ([]factory.EvidenceFile, error) {
	var out []factory.EvidenceFile
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), f.data, 0o600); err != nil {
			return nil, err
		}
		out = append(out, factory.EvidenceFile{Name: f.name, Kind: factory.EvidenceKind(f.name, bytes.NewReader(f.data)), Size: int64(len(f.data))})
	}
	return out, nil
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}

// seedGuards keeps one guard of each kind with the times it went off: main's CI flaky once and red after, with the
// task that fixes it; a new error of the error tracker "production" whose task waits for the OK, and one past its cap;
// and #8, someone else's, sitting idle. kamar.yaml needs an error tracker called production for its guard to look.
func seedGuards(s *store.Store, got *Seeded, source string, now time.Time) error {
	got.Guards = map[string]string{}
	name := got.Repo
	pr := func(n int) string { return fmt.Sprintf(web+"/%s/pull/%d", name, n) }
	runs := fmt.Sprintf(web+"/%s/actions/runs/", name)
	test := gates.Gate{Name: "test", Command: "sh test.sh"}
	task := func(text string) *store.Task {
		return &store.Task{Source: source, Base: "main", Text: text, Gates: []gates.Gate{test}, WantsPR: true}
	}
	day := 24 * time.Hour
	for _, k := range []struct {
		g    store.Guard
		runs []store.GuardRun
		task []*store.Task
	}{
		{store.Guard{Name: "Main's CI in red", Kind: store.GuardCI, Repos: []string{source}, Start: store.Auto, Cap: 1, On: true},
			[]store.GuardRun{
				{At: now.Add(-2*day - 3*time.Hour), Repo: name, Key: "ci:" + name + ":c1", Outcome: store.GuardBilling, Subject: "test",
					Detail: "The job was not started because recent account payments have failed or your spending limit needs to be increased.", URL: runs + "101"},
				{At: now.Add(-day - 5*time.Hour), Repo: name, Key: "ci:" + name + ":c2", Subject: "test", Detail: "test.sh: greets twice", URL: runs + "102"},
				{At: now.Add(-2 * time.Hour), Repo: name, Key: "ci:" + name + ":c3", Outcome: store.GuardFlaky, Subject: "test", Detail: "TestGreetsInTime",
					URL: runs + "103"},
			},
			[]*store.Task{nil, task("Fix the CI of `main` in " + name + "\n\nThe CI of `main` fails since commit c2c2c2c, the first red one after the last green. " +
				"Kamar ran the failed jobs again once and they still fail.\n\nFailing tests: test.sh: greets twice\n"), nil}},
		{store.Guard{Name: "New error in production", Kind: store.GuardErrors, Repos: []string{source}, Start: store.Ask, Cap: 1, Source: "production", On: true},
			[]store.GuardRun{
				{At: now.Add(-50 * time.Minute), Repo: name, Key: "error:production:41", Subject: "TypeError: greeting is undefined", Detail: "greet.sh in say",
					Who: "production", URL: "https://errors.example.com/issues/41"},
				{At: now.Add(-40 * time.Minute), Repo: name, Key: "error:production:42", Subject: "RangeError: too many greetings", Detail: "greet.sh in loop",
					Who: "production", URL: "https://errors.example.com/issues/42"},
			},
			[]*store.Task{task("Look into the error «TypeError: greeting is undefined» from production and propose the fix\n\nproduction saw a new error:\n" +
				"- Error: TypeError: greeting is undefined\n- Where: greet.sh in say\n"), task("Look into the error «RangeError: too many greetings» from production")}},
		{store.Guard{Name: "Idle pull request", Kind: store.GuardStale, Days: 2, On: true},
			[]store.GuardRun{{At: now.Add(-3 * time.Hour), Repo: name, Key: "stale:" + name + "#8", Outcome: store.GuardTold, Subject: "#8 Greet in uppercase",
				Who: "teammate", Detail: "Says the greeting in uppercase.", URL: pr(8)}},
			[]*store.Task{nil}},
	} {
		g, err := s.AddGuard(k.g)
		if err != nil {
			return err
		}
		got.Guards[g.Kind] = g.ID
		for i, r := range k.runs {
			if k.task[i] == nil && r.Outcome == "" {
				r.Outcome = store.GuardTold
			}
			if _, _, err := s.FireGuard(g, r, k.task[i], r.At.Add(-day)); err != nil {
				return err
			}
		}
	}
	return nil
}
