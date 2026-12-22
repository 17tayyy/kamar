package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

func TestATaskMovedToAnotherComputerGoesOnFromItsPublishedBranch(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "says-1", `Started on it.\nQUESTION FOR THE USER\nOne line or many?`)
	desk := fk.factory(t, false)
	task := Task{Source: src, Text: "Add work.txt", Machine: "desk", Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}}
	r, err := desk.Run(context.Background(), task)
	if err != nil || r.Question == "" || r.Machine != "desk" {
		t.Fatalf("report = %+v, %v", r, err)
	}
	git(t, r.Worktree.Dir, "push", "--quiet", src, "HEAD:refs/heads/"+r.Worktree.Branch)

	laptop := fk.factory(t, false)
	laptop.Data = t.TempDir()
	task.ID, task.Machine, task.Moved, task.Prior, task.Reply, task.Setup = r.ID, "laptop", true, &r, "Many lines.", "touch ready"
	r2, err := laptop.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Done() || r2.Machine != "laptop" || r2.Worktree.Branch != r.Worktree.Branch || r2.Worktree.Base != r.Worktree.Base ||
		!strings.HasPrefix(r2.Worktree.Dir, laptop.Data) || len(r2.Rounds) != 2 || r2.Rounds[1].Number != 2 || len(r2.Commits) != 2 {
		t.Fatalf("on the new computer: %+v", r2)
	}
	if r2.Setup == nil || !r2.Setup.OK {
		t.Errorf("its new worktree was not set up: %+v", r2.Setup)
	}
	prompt, args := fk.get(t, "prompt-2"), fk.get(t, "args-2")
	for _, want := range []string{"Add work.txt", "another computer", "with every commit that was published", "Started on it.", "One line or many?", "Many lines."} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the new agent is not told %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(args, "--resume") {
		t.Errorf("it resumes a session the new computer does not have: %s", args)
	}
	if r2.Rounds[0].Machine != "desk" || r2.Rounds[1].Machine != "laptop" {
		t.Errorf("the rounds ran on %q and %q, not on desk and laptop", r2.Rounds[0].Machine, r2.Rounds[1].Machine)
	}
	if r2.Rounds[1].Told != "Many lines." {
		t.Errorf("the round says it was told %q", r2.Rounds[1].Told)
	}

	// Back on the first, whose own worktree is behind and lost its folder, it takes what the second published.
	if err := os.RemoveAll(r.Worktree.Dir); err != nil {
		t.Fatal(err)
	}
	git(t, r2.Worktree.Dir, "push", "--quiet", src, "HEAD:refs/heads/"+r.Worktree.Branch)
	task.Machine, task.Prior, task.Reply, task.Setup = "desk", &r2, "One more.", ""
	r3, err := desk.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r3.Done() || r3.Machine != "desk" || len(r3.Commits) != 3 {
		t.Errorf("back on the first: %+v", r3)
	}
}

func TestATaskThatCouldNotStartWhereItMovedStartsThereOnceItCan(t *testing.T) {
	t.Parallel()
	for _, published := range []bool{true, false} {
		t.Run(fmt.Sprintf("published %v", published), func(t *testing.T) {
			src := source(t)
			fk := newFake(t)
			fk.set(t, "says-1", `Started on it.\nQUESTION FOR THE USER\nOne line or many?`)
			desk := fk.factory(t, false)
			task := Task{Source: src, Text: "Add work.txt", Machine: "desk"}
			r, err := desk.Run(context.Background(), task)
			if err != nil || r.Question == "" {
				t.Fatalf("report = %+v, %v", r, err)
			}
			commits, has := 1, "start the work anew"
			if published {
				git(t, r.Worktree.Dir, "push", "--quiet", src, "HEAD:refs/heads/"+r.Worktree.Branch)
				commits, has = 2, "with every commit that was published"
			}

			// Its setup fails on the new computer, before its new agent starts.
			laptop := fk.factory(t, false)
			laptop.Data = t.TempDir()
			ready := filepath.Join(t.TempDir(), "ready")
			task.ID, task.Machine, task.Moved, task.Prior, task.Reply, task.Setup = r.ID, "laptop", true, &r, "Many lines.", "test -f '"+ready+"'"
			r2, err := laptop.Run(context.Background(), task)
			if err != nil || !r2.NeedsHuman || r2.Setup == nil || r2.Setup.OK || len(r2.Rounds) != 1 {
				t.Fatalf("with a setup that fails: %+v, %v", r2, err)
			}
			if s := r2.Session(); s != "" {
				t.Errorf("it goes on in %q, a session of the other computer", s)
			}

			// Then Claude Code is signed out there, and leaves a session with nothing in it.
			if err := os.WriteFile(ready, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			out := r2
			out.Why = agent.ErrSignedOut.Error()
			out.Rounds = append(out.Rounds[:1:1], Round{Number: 2, Machine: "laptop", Agent: agent.Result{SessionID: "nothing", Text: "Please log in."}})
			for name, prior := range map[string]Report{"its setup failed": r2, "Claude Code was signed out": out} {
				if again := (Task{Machine: "laptop", Prior: &prior}); !again.startsHere() {
					t.Errorf("once %s, it does not start with a new agent", name)
				}
			}

			task.Moved, task.Prior, task.Reply = false, &out, "It is fixed, try again."
			r3, err := laptop.Run(context.Background(), task)
			if err != nil || !r3.Done() || r3.Setup == nil || !r3.Setup.OK || len(r3.Rounds) != 2 || len(r3.Commits) != commits {
				t.Fatalf("once it can start: %+v, %v", r3, err)
			}
			prompt, args := fk.get(t, "prompt-2"), fk.get(t, "args-2")
			if strings.Contains(args, "--resume") {
				t.Errorf("it resumes a session the new computer does not have: %s", args)
			}
			for _, want := range []string{"Add work.txt", "on another computer", has, "Started on it.", "One line or many?", "Many lines.", "It is fixed, try again."} {
				if !strings.Contains(prompt, want) {
					t.Errorf("the new agent is not told %q:\n%s", want, prompt)
				}
			}
			if strings.Contains(prompt, "Please log in.") {
				t.Errorf("what Claude Code said without working is told as the agent's:\n%s", prompt)
			}

			// From then on it goes on in its own session there.
			task.Prior, task.Reply = &r3, "One more line."
			r4, err := laptop.Run(context.Background(), task)
			if err != nil || !r4.Done() || len(r4.Rounds) != 3 {
				t.Fatalf("going on there: %+v, %v", r4, err)
			}
			if args := fk.get(t, "args-4"); !strings.Contains(args, "--resume") {
				t.Errorf("it does not go on in its session: %s", args)
			}
		})
	}
}

func TestATaskBackBeforeAnAgentStartedElsewhereGoesOnWhereItWas(t *testing.T) {
	t.Parallel()
	signedOut := func(r Report) Report {
		r.Why = agent.ErrSignedOut.Error()
		r.Rounds = append(slices.Clone(r.Rounds), Round{Number: 2, Machine: "laptop", Told: r.NewAgent.told(), Agent: agent.Result{SessionID: "nothing", Text: "Please log in."}})
		return r
	}
	for _, c := range []struct {
		name            string
		published, gone bool
		failed          func(Report) Report
		shelf           bool
	}{
		{name: "its setup failed"},
		{name: "its setup failed, published", published: true},
		{name: "Claude Code was signed out", failed: signedOut},
		{name: "its folder is gone", gone: true},
		{name: "through a third computer", failed: signedOut, shelf: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := source(t)
			fk := newFake(t)
			fk.set(t, "says-1", `Started on it.\nQUESTION FOR THE USER\nOne line or many?`)
			desk := fk.factory(t, false)
			task := Task{Source: src, Text: "Add work.txt", Machine: "desk"}
			r, err := desk.Run(context.Background(), task)
			if err != nil || r.Question == "" {
				t.Fatalf("report = %+v, %v", r, err)
			}
			if c.published {
				git(t, r.Worktree.Dir, "push", "--quiet", src, "HEAD:refs/heads/"+r.Worktree.Branch)
				git(t, r.Worktree.Dir, "commit", "--quiet", "--allow-empty", "-m", "not published")
			}
			had := git(t, r.Worktree.Dir, "rev-parse", "HEAD")

			told := []string{"Many lines."}
			task.ID, task.Moved, task.Prior, task.Reply, task.Setup = r.ID, true, &r, told[0], "false"
			places := []string{"laptop"}
			if c.shelf {
				places = append(places, "shelf")
			}
			for _, place := range places {
				f := fk.factory(t, false)
				f.Data, task.Machine = t.TempDir(), place
				failed, err := f.Run(context.Background(), task)
				if err != nil || !failed.NeedsHuman || failed.Machine != place || failed.LeftOn() != "desk" {
					t.Fatalf("with a setup that fails on %s: %+v, %v", place, failed, err)
				}
				if c.failed != nil {
					failed = c.failed(failed)
				}
				if on := failed.LeftOn(); on != "desk" {
					t.Errorf("what it did is on %q, not on desk", on)
				}
				// The report goes through the store.
				data, _ := json.Marshal(failed)
				var kept Report
				if err := json.Unmarshal(data, &kept); err != nil {
					t.Fatal(err)
				}
				told = append(told, "Not on "+place+".")
				task.Prior, task.Reply = &kept, told[len(told)-1]
			}

			if c.gone {
				if err := os.RemoveAll(r.Worktree.Dir); err != nil {
					t.Fatal(err)
				}
				task.Setup = ""
			}
			task.Machine = "desk"
			r2, err := desk.Run(context.Background(), task)
			if err != nil || !r2.Done() || r2.Machine != "desk" || r2.LeftOn() != "" || len(r2.Rounds) != 2 || r2.Worktree.Branch != r.Worktree.Branch {
				t.Fatalf("back on desk: %+v, %v", r2, err)
			}
			git(t, r2.Worktree.Dir, "merge-base", "--is-ancestor", had, "HEAD")
			if args := fk.get(t, "args-2"); strings.Contains(args, "--resume") == c.gone {
				t.Errorf("with its folder gone %v, its agent goes on with %s", c.gone, args)
			}
			prompt := fk.get(t, "prompt-2")
			for _, want := range told {
				if strings.Count(prompt, want) != 1 {
					t.Errorf("its agent is told %q %d times, not once:\n%s", want, strings.Count(prompt, want), prompt)
				}
			}
		})
	}
}

func TestATaskBackAfterAnAgentWorkedElsewhereKeepsWhatItLeft(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name            string
		published, gone bool
	}{
		{name: "nothing published"},
		{name: "nothing published, its folder gone", gone: true},
		{name: "the other one published", published: true},
		{name: "the other one published, its folder gone", published: true, gone: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := source(t)
			fk := newFake(t)
			desk := fk.factory(t, false)
			task := Task{Source: src, Text: "Add work.txt", Machine: "desk"}
			r, err := desk.Run(context.Background(), task)
			if err != nil || len(r.Commits) != 1 {
				t.Fatalf("report = %+v, %v", r, err)
			}
			had := git(t, r.Worktree.Dir, "rev-parse", "HEAD")
			if !c.gone {
				if err := os.WriteFile(filepath.Join(r.Worktree.Dir, "half.txt"), []byte("half\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			laptop := fk.factory(t, false)
			laptop.Data = t.TempDir()
			task.ID, task.Machine, task.Moved, task.Prior, task.Reply = r.ID, "laptop", true, &r, "Not on desk."
			r2, err := laptop.Run(context.Background(), task)
			if err != nil || !r2.Done() || r2.Session() == "" || r2.LeftOn() != "" {
				t.Fatalf("on laptop: %+v, %v", r2, err)
			}
			if c.published {
				git(t, r2.Worktree.Dir, "push", "--quiet", src, "HEAD:refs/heads/"+r2.Worktree.Branch)
			}
			if c.gone {
				if err := os.RemoveAll(r.Worktree.Dir); err != nil {
					t.Fatal(err)
				}
			}

			// While the repository cannot be read, nothing here goes.
			task.Machine, task.Prior, task.Reply = "desk", &r2, "Back on desk."
			if err := os.Rename(src, src+"-off"); err != nil {
				t.Fatal(err)
			}
			if off, err := desk.Run(context.Background(), task); err == nil {
				t.Fatalf("with no repository to read: %+v", off)
			}
			if err := os.Rename(src+"-off", src); err != nil {
				t.Fatal(err)
			}
			clone := repo.CloneDir(desk.Data, src)
			if got := git(t, clone, "rev-parse", "refs/heads/"+r.Worktree.Branch); got != had {
				t.Fatalf("its branch is at %s, not at %s", got, had)
			}

			r3, err := desk.Run(context.Background(), task)
			if err != nil || !r3.Done() || r3.Machine != "desk" {
				t.Fatalf("back on desk: %+v, %v", r3, err)
			}
			prompt := fk.get(t, "prompt-5")
			if !c.published {
				git(t, r3.Worktree.Dir, "merge-base", "--is-ancestor", had, "HEAD")
				if !strings.Contains(prompt, "has what an agent did on this computer before that") || strings.Contains(prompt, "start the work anew") {
					t.Errorf("the new agent is not told what its branch has:\n%s", prompt)
				}
				if _, err := os.Stat(filepath.Join(r3.Worktree.Dir, "half.txt")); (err == nil) == c.gone {
					t.Errorf("with its folder gone %v, what was not committed: %v", c.gone, err)
				}
				return
			}
			aside := r3.NewAgent.Aside
			if aside == "" || !strings.Contains(prompt, aside) || !strings.Contains(prompt, "every commit that was published") {
				t.Fatalf("the new agent is not told of %q:\n%s", aside, prompt)
			}
			git(t, clone, "merge-base", "--is-ancestor", had, aside)
			if files := git(t, clone, "ls-tree", "--name-only", aside); strings.Contains(files, "half.txt") == c.gone {
				t.Errorf("with its folder gone %v, it set aside %s", c.gone, files)
			}
			if err := desk.Cleanup(context.Background(), src, r.ID); err != nil {
				t.Fatal(err)
			}
			if left := git(t, clone, "branch", "--list", "kamar*"); left != "" {
				t.Errorf("once it is done with, its branches stay: %s", left)
			}
		})
	}
}

func TestAPlannerThatAskedElsewhereReadsTheIssueAgain(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "verdict-1", `{"verdict":"decision","why":"Two names.","what":[],"done_when":[],"out":[],"decided":[],"questions":["Which name?"],"done_in":""}`)
	fk.set(t, "verdict-2", `{"verdict":"decision","why":"Two names.","what":[],"done_when":[],"out":[],"decided":[],"questions":["Which other name?"],"done_in":""}`)
	desk := fk.factory(t, false)
	task := Task{Source: src, Text: "Greet by name\n\nFixes ENG-1", Plan: true, Machine: "desk"}
	r, err := desk.Run(context.Background(), task)
	if err != nil || !strings.Contains(r.Question, "Which name?") || r.Plan.Agent.SessionID == "" {
		t.Fatalf("report = %+v, %v", r, err)
	}
	laptop := fk.factory(t, false)
	laptop.Data = t.TempDir()
	task.ID, task.Machine, task.Moved, task.Prior, task.Reply = r.ID, "laptop", true, &r, "Ada."
	r2, err := laptop.Run(context.Background(), task)
	if err != nil || !strings.Contains(r2.Question, "Which other name?") {
		t.Fatalf("on the new computer: %+v, %v", r2, err)
	}
	prompt, args := fk.get(t, "prompt-2"), fk.get(t, "args-2")
	if strings.Contains(args, "--resume") || !strings.Contains(prompt, "Greet by name") || !strings.Contains(prompt, "Ada.") {
		t.Errorf("the planner resumes the session of the other computer, or is not told the issue and the answer: %s\n%s", args, prompt)
	}
}

func TestAPlannerThatMakesTheTaskOnAnotherComputerHasItDoneThere(t *testing.T) {
	t.Parallel()
	asks := `{"verdict":"decision","why":"Two names.","what":[],"done_when":[],"out":[],"decided":[],"questions":["Which name?"],"done_in":""}`
	ready := `{"verdict":"ready","why":"It only says hello.","what":["Add ` + "`work.txt`" + `."],"done_when":[{"point":"work.txt is there","proof":"git show"}],"out":[],"decided":[],"questions":[],"done_in":""}`
	for name, change := range map[string]func(*Report){
		"it asked":    func(*Report) {},
		"it failed":   func(r *Report) { r.Question, r.NeedsHuman, r.Why = "", true, "the planner stopped" },
		"it was lost": func(r *Report) { r.Lost = "its worktree is gone" },
		"it ran":      func(r *Report) { r.Question, r.Plan = "", nil },
	} {
		t.Run(name, func(t *testing.T) {
			src := source(t)
			fk := newFake(t)
			fk.set(t, "verdict-1", asks)
			fk.set(t, "verdict-2", ready)
			task := Task{Source: src, Text: "Greet by name\n\nFixes ENG-1", Plan: true, Machine: "desk", Setup: "touch ready"}
			r, err := fk.factory(t, false).Run(context.Background(), task)
			if err != nil || !strings.Contains(r.Question, "Which name?") {
				t.Fatalf("report = %+v, %v", r, err)
			}
			change(&r)
			laptop := fk.factory(t, false)
			laptop.Data = t.TempDir()
			task.ID, task.Machine, task.Moved, task.Prior, task.Reply = r.ID, "laptop", true, &r, "Ada."
			r2, err := laptop.Run(context.Background(), task)
			if err != nil || !r2.Plan.Ready() || len(r2.Rounds) != 1 || len(r2.Commits) != 1 || r2.Setup == nil || !r2.Setup.OK {
				t.Fatalf("on the new computer: %+v, %v", r2, err)
			}
			if prompt := fk.get(t, "prompt-3"); !strings.Contains(prompt, "Add `work.txt`") || strings.Contains(prompt, "This task ran before") {
				t.Errorf("the agent does not start on the planned task as a new one:\n%s", prompt)
			}
		})
	}
}

func TestATaskMovedWithNothingPublishedStartsAnew(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "says-1", `Started on it.\nQUESTION FOR THE USER\nOne line or many?`)
	desk := fk.factory(t, false)
	task := Task{Source: src, Text: "Add work.txt", Machine: "desk"}
	r, err := desk.Run(context.Background(), task)
	if err != nil || r.Question == "" {
		t.Fatalf("report = %+v, %v", r, err)
	}
	laptop := fk.factory(t, false)
	laptop.Data = t.TempDir()
	// Even one whose worktree was found gone goes on once it is moved.
	r.Lost = "its worktree is gone"
	task.ID, task.Machine, task.Moved, task.Prior, task.Reply = r.ID, "laptop", true, &r, "Many lines."
	r2, err := laptop.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Done() || r2.Lost != "" || len(r2.Commits) != 1 || len(r2.Rounds) != 2 {
		t.Fatalf("on the new computer: %+v", r2)
	}
	if prompt := fk.get(t, "prompt-2"); !strings.Contains(prompt, "start the work anew") || !strings.Contains(prompt, "Many lines.") {
		t.Errorf("the new agent is not told it starts anew:\n%s", prompt)
	}
	if _, err := os.Stat(filepath.Join(desk.Data, "worktrees", r.ID)); err != nil {
		t.Errorf("what it did on the first computer is gone: %v", err)
	}
}

func TestATaskMovedBeforeItsAgentLeftASessionStartsAnewWhereItWas(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, false)
	task := Task{ID: "ab12cd34", Source: src, Text: "Add work.txt", Machine: "desk"}
	r, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	r.Rounds = nil
	task.Prior, task.Reply = &r, MovedOn+", which stopped you."
	r2, err := f.Run(context.Background(), task)
	if err != nil || !r2.Done() {
		t.Fatalf("moved and back: %+v, %v", r2, err)
	}
}

func TestATaskThatLostItsWorktreeGoesOnFromItsBranchOnTheSameComputer(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, false)
	task := Task{ID: "ab12cd34", Source: src, Text: "Add work.txt", Machine: "desk"}
	r, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(r.Worktree.Dir); err != nil {
		t.Fatal(err)
	}
	task.Prior, task.Reply = &r, "One more line."
	lost, err := f.Run(context.Background(), task)
	if err == nil || lost.Lost == "" {
		t.Fatalf("without its worktree: %+v, %v", lost, err)
	}
	// Moved to any computer, the same one takes it again.
	task.Prior = &lost
	r2, err := f.Run(context.Background(), task)
	if err != nil || !r2.Done() || r2.Lost != "" || r2.Last().Told != "One more line." {
		t.Fatalf("once it starts anew: %+v, %v", r2, err)
	}
	if _, err := os.Stat(filepath.Join(r2.Worktree.Dir, "work.txt")); err != nil {
		t.Errorf("its new worktree has no work: %v", err)
	}
	// Its first commit was never published, and only its branch in the clone here has it.
	if len(r2.Commits) != 2 || r2.Worktree.Branch != r.Worktree.Branch || r2.Worktree.Base != r.Worktree.Base {
		t.Errorf("it goes on in %+v with %v, without what it had committed", r2.Worktree, r2.Commits)
	}
	if prompt := fk.get(t, "prompt-3"); !strings.Contains(prompt, "published or not") || !strings.Contains(prompt, "One more line.") {
		t.Errorf("the new agent is not told that its branch has every commit:\n%s", prompt)
	}
}

func TestANewAgentIsToldEverythingTheUserSaid(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "says-1", `Started on it.\nQUESTION FOR THE USER\nRed or blue?`)
	fk.set(t, "says-2", `Painted it.\nQUESTION FOR THE USER\nOne coat or two?`)
	f := fk.factory(t, false)
	task := Task{ID: "ab12cd34", Source: src, Text: "Add work.txt", Machine: "desk"}
	r, err := f.Run(context.Background(), task)
	if err != nil || r.Question != "Red or blue?" {
		t.Fatalf("report = %+v, %v", r, err)
	}
	told := func(n string, want ...string) {
		t.Helper()
		prompt := fk.get(t, "prompt-"+n)
		for _, w := range want {
			if strings.Count(prompt, w) != 1 {
				t.Errorf("the new agent is told %q %d times, not once:\n%s", w, strings.Count(prompt, w), prompt)
			}
		}
	}
	// Claude Code was signed out where it ran as it went on with the answer, which no agent heard.
	out := r
	out.NeedsHuman, out.Why, out.Question = true, agent.ErrSignedOut.Error(), ""
	out.Rounds = append(slices.Clone(r.Rounds), Round{Number: 2, Machine: "desk", Told: "Red, please.", Agent: agent.Result{SessionID: "nothing", Text: "Please log in."}})

	task.Prior, task.Reply = &r, "Red, please."
	r2, err := f.Run(context.Background(), task)
	if err != nil || r2.Question != "One coat or two?" {
		t.Fatalf("report = %+v, %v", r2, err)
	}
	// Its folder was gone when it was to go on with the second answer, so no agent heard that one.
	if err := os.RemoveAll(r2.Worktree.Dir); err != nil {
		t.Fatal(err)
	}
	task.Prior, task.Reply = &r2, "Two coats."
	lost, err := f.Run(context.Background(), task)
	if err == nil || lost.Lost == "" {
		t.Fatalf("without its worktree: %+v, %v", lost, err)
	}
	laptop := fk.factory(t, false)
	laptop.Data = t.TempDir()
	task.Machine, task.Moved, task.Prior, task.Reply = "laptop", true, &lost, "Go on there."
	r3, err := laptop.Run(context.Background(), task)
	if err != nil || !r3.Done() || r3.Unheard != nil || r3.Last().Told != "Two coats.\n\nGo on there." {
		t.Fatalf("once it is moved: %+v, %v", r3, err)
	}
	told("3", "Asked: Red or blue?", "The user said: Red, please.", "One coat or two?", "Two coats.", "Go on there.")

	laptop.Data = t.TempDir()
	task.Prior = &out
	if r4, err := laptop.Run(context.Background(), task); err != nil || !r4.Done() {
		t.Fatalf("moved from where it was signed out: %+v, %v", r4, err)
	}
	told("5", "Red or blue?", "Red, please.", "Go on there.")
}

func TestATaskThatLostItsWorktreeAndItsBranchStartsAnew(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, false)
	task := Task{ID: "ab12cd34", Source: src, Text: "Add work.txt", Machine: "desk"}
	r, err := f.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Cleanup(context.Background(), src, r.ID); err != nil {
		t.Fatal(err)
	}
	r.Lost = "its worktree is gone"
	task.Prior, task.Reply = &r, "One more line."
	r2, err := f.Run(context.Background(), task)
	if err != nil || !r2.Done() || r2.Lost != "" || len(r2.Commits) != 1 {
		t.Fatalf("without its branch: %+v, %v", r2, err)
	}
	if prompt := fk.get(t, "prompt-3"); !strings.Contains(prompt, "start the work anew") {
		t.Errorf("the new agent is not told it starts anew:\n%s", prompt)
	}
}

func TestATaskThatNeverSaidHowItWentStartsAsNewWithWhatItIsTold(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, false)
	task := Task{ID: "ab12cd34", Source: src, Text: "Add work.txt", Machine: "desk"}
	if _, err := f.Run(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	// Its computer went off before any report of it arrived: it left a worktree here that nobody knows of.
	for _, reply := range []string{"Only one line.", ""} {
		task.Reply = reply
		r, err := f.Run(context.Background(), task)
		if err != nil || !r.Done() || len(r.Rounds) != 1 || r.Rounds[0].Told != reply {
			t.Fatalf("told %q: %+v, %v", reply, r, err)
		}
	}
	// Each run so far made two: the work, and the description of its pull request.
	if prompt := fk.get(t, "prompt-3"); !strings.Contains(prompt, "Add work.txt") || !strings.Contains(prompt, "Only one line.") {
		t.Errorf("the agent is not told the task and what the user said:\n%s", prompt)
	}
}

// What a run that never said how it went committed here stays in a branch of its own, with what it had not committed, as
// its task starts as a new one would, until the task is done with. A run that committed nothing leaves none.
func TestATaskThatStartsAsNewKeepsTheCommitsOfTheRunBefore(t *testing.T) {
	t.Parallel()
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, false)
	task := Task{ID: "ab12cd34", Source: src, Text: "Add work.txt", Machine: "desk"}
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if prompt := fk.get(t, "prompt-1"); strings.Contains(prompt, "never got to say how it went") {
		t.Errorf("a new task is told of a run before:\n%s", prompt)
	}
	had := git(t, r.Worktree.Dir, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(r.Worktree.Dir, "half.txt"), []byte("half\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := f.Run(context.Background(), task)
	if err != nil || !again.Done() || len(again.Commits) != 1 {
		t.Fatalf("started again: %+v, %v", again, err)
	}
	clone := repo.CloneDir(f.Data, src)
	aside := git(t, clone, "branch", "--list", "--format=%(refname:short)", asideOf(task.ID)+"*")
	if aside == "" || strings.Contains(aside, "\n") {
		t.Fatalf("the branches set aside: %q", aside)
	}
	git(t, clone, "merge-base", "--is-ancestor", had, aside)
	if files := git(t, clone, "ls-tree", "--name-only", aside); !strings.Contains(files, "half.txt") {
		t.Errorf("what it had not committed is gone: %s", files)
	}
	if prompt := fk.get(t, "prompt-3"); !strings.Contains(prompt, aside) {
		t.Errorf("its agent is not told of %s:\n%s", aside, prompt)
	}
	// Set aside before, as when it was cut in between, the same commit does not keep the task from starting.
	head := git(t, again.Worktree.Dir, "rev-parse", "HEAD")
	git(t, clone, "branch", asideOf(task.ID)+head[:12], head)
	if third, err := f.Run(context.Background(), task); err != nil || !third.Done() || len(third.Commits) != 1 {
		t.Fatalf("started once more: %+v, %v", third, err)
	}
	if prompt := fk.get(t, "prompt-5"); !strings.Contains(prompt, aside) || !strings.Contains(prompt, asideOf(task.ID)+head[:12]) {
		t.Errorf("its agent is not told of both branches:\n%s", prompt)
	}
	if err := f.Cleanup(context.Background(), src, task.ID); err != nil {
		t.Fatal(err)
	}
	if left := git(t, clone, "branch", "--list", "kamar*"); left != "" {
		t.Errorf("once it is done with, its branches stay: %s", left)
	}

	// Cut before its agent started, a run leaves a worktree with nothing of its own.
	task.ID, task.Setup = "ef56ab78", "false"
	if r, err := f.Run(context.Background(), task); err != nil || !r.NeedsHuman {
		t.Fatalf("with a setup that fails: %+v, %v", r, err)
	}
	task.Setup = ""
	if r, err := f.Run(context.Background(), task); err != nil || !r.Done() {
		t.Fatalf("started again: %+v, %v", r, err)
	}
	if left := git(t, clone, "branch", "--list", asideOf(task.ID)+"*"); left != "" {
		t.Errorf("a run that did nothing left %s", left)
	}
}

// A new task whose repository another task is cloning here waits for that clone, rather than read it half made.
func TestANewTaskWaitsForTheCloneAnotherTaskMakes(t *testing.T) {
	src := source(t)
	f := newFake(t).factory(t, false)
	type end struct {
		r   Report
		err error
	}
	ended := make(chan end, 1)
	dir := repo.CloneDir(f.Data, src)
	repo.Locked(dir, func() {
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		go func() {
			r, err := f.Run(context.Background(), Task{Source: src, Text: "Add work.txt"})
			ended <- end{r, err}
		}()
		select {
		case got := <-ended:
			t.Errorf("it did not wait for the clone: %v", got.err)
			ended <- got
		case <-time.After(300 * time.Millisecond):
		}
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	})
	if got := <-ended; got.err != nil || !got.r.Done() {
		t.Errorf("once the clone is made: %+v, %v", got.r, got.err)
	}
}

// What an agent had not committed yet as its computer went off, as in the middle of its first round, is kept too as its
// task starts as a new one would, but not what a setup left as it was cut, though an agent worked for the task before.
func TestATaskThatStartsAsNewKeepsWhatItsAgentHadNotCommitted(t *testing.T) {
	t.Parallel()
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, false)
	clone := repo.CloneDir(f.Data, src)
	task := Task{ID: "ab12cd34", Source: src, Text: "Add work.txt", Machine: "desk"}
	cutHalfway(t, fk, f, task)

	asides := func() []string {
		return strings.Fields(git(t, clone, "branch", "--list", "--format=%(refname:short)", asideOf(task.ID)+"*"))
	}
	prompt := "prompt-" + next(t, strings.TrimSpace(fk.get(t, "count")))
	r, err := f.Run(context.Background(), task)
	if err != nil || !r.Done() || len(r.Commits) != 1 {
		t.Fatalf("started again: %+v, %v", r, err)
	}
	had := asides()
	if len(had) != 1 || git(t, clone, "show", had[0]+":half.txt") != "half" {
		t.Fatalf("what its agent had not committed is gone: %q", had)
	}
	if told := fk.get(t, prompt); !strings.Contains(told, had[0]) {
		t.Errorf("its agent is not told of %s:\n%s", had[0], told)
	}

	task.Setup = "echo left > debris.txt; false"
	if r, err := f.Run(context.Background(), task); err != nil || !r.NeedsHuman {
		t.Fatalf("with a setup that fails: %+v, %v", r, err)
	}
	had = asides()
	task.Setup = ""
	if r, err := f.Run(context.Background(), task); err != nil || !r.Done() {
		t.Fatalf("started once more: %+v, %v", r, err)
	}
	if now := asides(); len(now) != len(had) {
		t.Errorf("what a setup left is set aside: %q, before %q", now, had)
	}
}

// What an agent had not committed is kept though the repository's hook refuses work half done, git was killed as it
// wrote the index, or the agent left another branch of its own with commits, which is kept too.
func TestATaskThatStartsAsNewKeepsWhatItsAgentHadNotCommittedWhateverIsThere(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		leave func(t *testing.T, w repo.Worktree)
		// aside is how many branches it sets aside.
		aside int
	}{
		"a hook that refuses it": {func(t *testing.T, w repo.Worktree) {
			hook := git(t, w.Dir, "rev-parse", "--path-format=absolute", "--git-path", "hooks/pre-commit")
			if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(hook, []byte("#!/bin/sh\n! git diff --cached --name-only | grep -q half.txt\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, 1},
		"an index locked": {func(t *testing.T, w repo.Worktree) {
			if err := os.WriteFile(git(t, w.Dir, "rev-parse", "--path-format=absolute", "--git-path", "index.lock"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}, 1},
		"another branch with commits": {func(t *testing.T, w repo.Worktree) {
			git(t, w.Dir, "branch", w.Branch+"-backup", git(t, w.Dir, "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "backup"))
		}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			src := source(t)
			fk := newFake(t)
			f := fk.factory(t, false)
			task := Task{ID: "ab12cd34", Source: src, Text: "Add work.txt", Machine: "desk"}
			tc.leave(t, cutHalfway(t, fk, f, task).Worktree)
			prompt := "prompt-" + next(t, strings.TrimSpace(fk.get(t, "count")))
			r, err := f.Run(context.Background(), task)
			if err != nil || !r.Done() || len(r.Commits) != 1 {
				t.Fatalf("started again: %+v, %v", r, err)
			}
			clone, told := repo.CloneDir(f.Data, src), fk.get(t, prompt)
			aside := strings.Fields(git(t, clone, "branch", "--list", "--format=%(refname:short)", asideOf(task.ID)+"*"))
			half := 0
			for _, b := range aside {
				if strings.Contains(git(t, clone, "ls-tree", "--name-only", b), "half.txt") {
					half++
				}
				if !strings.Contains(told, b) {
					t.Errorf("its agent is not told of %s:\n%s", b, told)
				}
			}
			if len(aside) != tc.aside || half != 1 {
				t.Errorf("set aside %q, %d with what its agent had not committed", aside, half)
			}
		})
	}
}

// cutHalfway runs the task until its agent wrote half.txt in its first round, and cuts it there, with nothing committed.
func cutHalfway(t *testing.T, fk fake, f Factory, task Task) Report {
	t.Helper()
	fk.set(t, "implementer", `echo half > half.txt; touch "`+fk.state+`/working"; sleep 60`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan Report, 1)
	go func() {
		r, _ := f.Run(ctx, task)
		ended <- r
	}()
	for range 400 {
		if _, err := os.Stat(filepath.Join(fk.state, "working")); err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	cancel()
	cut := <-ended
	if out := git(t, cut.Worktree.Dir, "status", "--porcelain"); out != "?? half.txt" || git(t, cut.Worktree.Dir, "rev-list", "--count", cut.Worktree.Base+"..HEAD") != "0" {
		t.Fatalf("the run cut in its first round left %q: %+v", out, cut)
	}
	if err := os.Remove(filepath.Join(fk.state, "implementer")); err != nil {
		t.Fatal(err)
	}
	return cut
}
