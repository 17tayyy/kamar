package strange

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/exetest"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_AUTHOR_DATE=2026-10-20T12:00:00Z", "GIT_COMMITTER_DATE=2026-10-20T12:00:00Z")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestATaskThatDoesNotLearnGetsTheNotesOfItsShelf(t *testing.T) {
	s, _ := setup(t)
	no := false
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}, Learn: &no})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte(deployNote), "", "pc", "push")
	s.Store.PutBrain("projects/api/archive/old.md", []byte(strings.ReplaceAll(deployNote, "deploy", "old")), "", "pc", "push")
	s.Store.PutBrain("projects/web/other.md", []byte(strings.ReplaceAll(deployNote, "api", "web")), "", "pc", "push")
	s.Store.PutBrain("me/prefs.md", []byte("---\nname: prefs\ndescription: p\nkind: preference\nscope: global\n---\n\nP.\n"), "", "pc", "push")
	s.Store.PutBrain("me/private.md", []byte("---\nname: private\ndescription: p\nkind: decision\nscope: global\nsources:\n  - https://example.com\n---\n\nP.\n"), "", "pc", "push")
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Next"})

	if brain := s.BrainFor(context.Background(), task); brain != nil {
		t.Fatalf("with learning off, the brain learning weighs against went to the task: %v", keys(brain))
	}
	got := s.ShelfNotesFor(context.Background(), task)
	if n := got["projects/api/deploy.md"]; n.Content != deployNote || n.Written.IsZero() {
		t.Errorf("the task does not get the note of its shelf, with its date: %+v", n)
	}
	if _, ok := got["me/prefs.md"]; !ok {
		t.Error("the task does not get the user's preferences to search")
	}
	for _, p := range []string{"projects/api/archive/old.md", "projects/web/other.md", "remotes.yaml", "me/private.md"} {
		if _, ok := got[p]; ok {
			t.Errorf("the task gets %s", p)
		}
	}
	if len(got) != 2 {
		t.Errorf("the task gets %d notes", len(got))
	}
}

func TestTheNotesOfATaskNameItsRepositoryAsRemotesYamlDoes(t *testing.T) {
	s, _ := setup(t)
	origin := filepath.Join(t.TempDir(), "origin")
	gitIn(t, t.TempDir(), "init", "-q", "-b", "main", origin)
	os.WriteFile(filepath.Join(origin, "retry.go"), []byte("package api\n"), 0o644)
	gitIn(t, origin, "add", ".")
	gitIn(t, origin, "commit", "-q", "-m", "retry")
	clone := repo.CloneDir(s.Data, apiSource)
	gitIn(t, t.TempDir(), "clone", "-q", origin, clone)

	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n  dir: acme-api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/deploy.md", []byte(deployNote), "", "pc", "push")
	s.Store.PutBrain("projects/api/retries.md", []byte("---\nname: retries\ndescription: Retries share one budget\nkind: decision\n"+
		"scope: project:api\nsources:\n  - file:acme-api/retry.go\nverified: 2026-10-01\n---\n\nOne budget.\n"), "", "pc", "push")
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Next"})

	w := s.NotesFor(context.Background(), task)
	t.Logf("the block:\n%s", w.Text)
	if w.Repo != "acme-api" {
		t.Errorf("the notes cite the repository as %q, want acme-api", w.Repo)
	}
	if strings.Index(w.Text, "### retries") < 0 || strings.Index(w.Text, "### retries") > strings.Index(w.Text, "### deploy") {
		t.Errorf("the note on the repository's files, cited by the folder remotes.yaml gives, does not come first:\n%s", w.Text)
	}
	if !strings.Contains(w.Text, "(to review: acme-api/retry.go changed on 2026-10-20: check it against its sources before relying on it)") {
		t.Errorf("the note whose source changed since it was verified is not marked:\n%s", w.Text)
	}
	if strings.Count(w.Text, "to review") != 1 {
		t.Errorf("another note is marked:\n%s", w.Text)
	}
}

// What git said of the files the notes cite serves every task until main moves, and then the notes say what it has.
func TestTheNotesOfTheNextTaskAskGitNothingOfTheirFiles(t *testing.T) {
	s, _ := setup(t)
	origin := filepath.Join(t.TempDir(), "origin")
	gitIn(t, t.TempDir(), "init", "-q", "-b", "main", origin)
	commit := func(name string) {
		t.Helper()
		os.WriteFile(filepath.Join(origin, name), []byte("package api\n"), 0o644)
		gitIn(t, origin, "add", ".")
		gitIn(t, origin, "commit", "-q", "-m", name)
	}
	commit("retry.go")
	clone := repo.CloneDir(s.Data, apiSource)
	gitIn(t, t.TempDir(), "clone", "-q", origin, clone)
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}})
	s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
	s.Store.PutBrain("projects/api/retries.md", []byte("---\nname: retries\ndescription: Retries share one budget\nkind: decision\n"+
		"scope: project:api\nsources:\n  - file:api/retry.go\n  - file:api/budget.go\nverified: 2026-10-01\n---\n\nOne budget.\n"), "", "pc", "push")
	task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Next"})

	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin, asked := t.TempDir(), filepath.Join(t.TempDir(), "asked")
	exetest.Write(t, filepath.Join(bin, "git"), "#!/bin/sh\necho \"$*\" >> '"+asked+"'\nexec '"+real+"' \"$@\"\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	const retry, budget = "api/retry.go changed on 2026-10-20", "api/budget.go changed on 2026-10-20"
	read := func(files bool, want ...string) {
		t.Helper()
		os.Remove(asked)
		w := s.NotesFor(context.Background(), task)
		for _, mark := range []string{retry, budget} {
			if strings.Contains(w.Text, mark) != slices.Contains(want, mark) {
				t.Errorf("want the notes marked %q, and they say:\n%s", want, w.Text)
			}
		}
		said, _ := os.ReadFile(asked)
		if got := strings.Contains(string(said), " log ") || strings.Contains(string(said), " cat-file "); got != files {
			t.Errorf("asked git of the files: %t, want %t:\n%s", got, files, said)
		}
	}
	read(true, retry)
	read(false, retry)
	commit("budget.go")
	gitIn(t, clone, "fetch", "-q")
	read(true, retry, budget)
	read(false, retry, budget)
}

// While git hangs in a clone, whatever it was asked, a task waits for its marks once and no other does, and once it
// answers they come back.
func TestNotesGoWithoutMarksWhileGitHangs(t *testing.T) {
	for _, tc := range []struct {
		hangs string
		// marked says a task was given the marks before git hung.
		marked bool
	}{{"log", false}, {"rev-parse", false}, {"rev-parse", true}} {
		t.Run(fmt.Sprintf("%s, marked before %t", tc.hangs, tc.marked), func(t *testing.T) {
			s, _ := setup(t)
			s.marks.wait = 500 * time.Millisecond
			origin := filepath.Join(t.TempDir(), "origin")
			gitIn(t, t.TempDir(), "init", "-q", "-b", "main", origin)
			os.WriteFile(filepath.Join(origin, "retry.go"), []byte("package api\n"), 0o644)
			gitIn(t, origin, "add", ".")
			gitIn(t, origin, "commit", "-q", "-m", "retry")
			gitIn(t, t.TempDir(), "clone", "-q", origin, repo.CloneDir(s.Data, apiSource))
			s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: apiSource}}})
			s.Store.PutBrain("remotes.yaml", []byte("acme/api:\n  project: api\n"), "", "pc", "push")
			for _, name := range []string{"retries", "budgets"} {
				s.Store.PutBrain("projects/api/"+name+".md", []byte("---\nname: "+name+"\ndescription: On "+name+"\nkind: decision\n"+
					"scope: project:api\nsources:\n  - file:api/retry.go\n  - note:"+name+"\nverified: 2026-10-01\n---\n\nOne of "+name+".\n"), "", "pc", "push")
			}
			task, _ := s.Store.Add(store.Task{Source: apiSource, Text: "Next"})
			marked := func(w memory.Work) bool { return strings.Count(w.Text, "to review: api/retry.go changed") == 2 }

			real, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			bin, hangs := t.TempDir(), filepath.Join(t.TempDir(), "hangs")
			t.Cleanup(func() { os.Remove(hangs) })
			exetest.Write(t, filepath.Join(bin, "git"), "#!/bin/sh\necho \" $* \" >> '"+hangs+".asked'\ncase \" $* \" in *' "+tc.hangs+
				" '*) while [ -e '"+hangs+"' ]; do sleep 0.05; done;; esac\nexec '"+real+"' \"$@\"\n")
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			asked := func(what string) int {
				said, _ := os.ReadFile(hangs + ".asked")
				return strings.Count(string(said), " "+what+" ")
			}
			if tc.marked {
				s.marks.wait = time.Minute
				if w := s.NotesFor(context.Background(), task); !marked(w) {
					t.Fatalf("before git hangs, the notes say:\n%s", w.Text)
				}
				s.marks.wait = 500 * time.Millisecond
			}
			files, before := asked("cat-file"), asked(tc.hangs)
			os.WriteFile(hangs, nil, 0o644)

			var tasks sync.WaitGroup
			for range 3 {
				tasks.Go(func() {
					w := s.NotesFor(context.Background(), task)
					if !strings.Contains(w.Text, "One of retries.") || !strings.Contains(w.Text, "One of budgets.") || strings.Contains(w.Text, "to review") {
						t.Errorf("while git hangs, the notes say:\n%s", w.Text)
					}
				})
			}
			notes := make(chan struct{})
			go func() { tasks.Wait(); close(notes) }()
			select {
			case <-notes:
			case <-time.After(10 * time.Second):
				t.Fatal("the tasks wait for the git that hangs")
			}
			hung := asked(tc.hangs)
			s.NotesFor(context.Background(), task)
			if after := asked(tc.hangs); hung == before || after != hung {
				t.Errorf("git was asked %d times by the tasks at once, and %d more by the next while it hung", hung-before, after-hung)
			}

			os.Remove(hangs)
			s.marks.wait = time.Minute
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				w := s.NotesFor(context.Background(), task)
				if marked(w) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("once git answers, the notes still say:\n%s", w.Text)
				}
			}
			if n := asked("cat-file") - files; tc.marked && n != 0 {
				t.Errorf("the marks of before git hung were lost: it was asked %d times again of their files", n)
			}
		})
	}
}
