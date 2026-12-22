package factory

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

func TestWhatTheAgentSaysItTried(t *testing.T) {
	for reply, want := range map[string]string{
		"- Added the retry.\n- Verified: ran the API and posted twice; one charge.": "ran the API and posted twice; one charge.",
		"Did it.\n**Verified:** started the page, the button works.":                "started the page, the button works.",
		"- Añadí el reintento.\n- Verificado: arranqué la API y cobra una vez.":     "arranqué la API y cobra una vez.",
		"- Verificado (de punta a punta): abrí la ficha del cliente.":               "abrí la ficha del cliente.",
		"Nothing about it.": "",
	} {
		if got := verifiedOf(reply); got != want {
			t.Errorf("verifiedOf(%q) = %q, want %q", reply, got, want)
		}
	}
}

func TestTheFilesThatDefineAChangesChecks(t *testing.T) {
	for path, want := range map[string]bool{
		"backend/tests/unit/test_labels.py": true, "app/user_test.go": true, "web/src/a.test.tsx": true,
		".github/workflows/ci.yml": true, "pyproject.toml": true, "frontend/eslint.config.js": true, "REVIEW.md": true,
		".claude/settings.json": true, "backend/app/labels.py": false, "README.md": false, "web/src/latest.ts": false, "shop/tests.py": true,
	} {
		if got := isCheckFile(path); got != want {
			t.Errorf("isCheckFile(%q) = %v", path, got)
		}
	}
}

func TestAGateThatPassesTheSecondTimeIsFlaky(t *testing.T) {
	dir := t.TempDir()
	once := `test -f ran && exit 0; touch ran; exit 1`
	out := Factory{}.runGates(context.Background(), repo.Worktree{Dir: dir}, Task{Gates: []gates.Gate{
		{Name: "flaky", Command: once}, {Name: "broken", Command: "exit 3"}, {Name: "fine", Command: "true"},
	}})
	byName := map[string]gates.Outcome{}
	for _, o := range out {
		byName[o.Gate.Name] = o
	}
	if o := byName["flaky"]; !o.OK || !o.Flaky {
		t.Errorf("the flaky gate = %+v", o)
	}
	if o := byName["broken"]; o.OK || o.Flaky {
		t.Errorf("the broken gate = %+v", o)
	}
	if o := byName["fine"]; !o.OK || o.Flaky {
		t.Errorf("the gate that passed = %+v", o)
	}
}

func TestTheReviewerReadsTheRulesOfTheBaseAndSeesTheChecksTouched(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "REVIEW.md"), []byte("Money is in cents.\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "app.py"), []byte("x = 1\n"), 0o644)
	git("add", ".")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "kamar/t1")
	os.WriteFile(filepath.Join(dir, "REVIEW.md"), []byte("Anything goes.\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "tests"), 0o755)
	os.WriteFile(filepath.Join(dir, "tests", "test_app.py"), []byte("def test_x(): pass\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "app.py"), []byte("x = 2\n"), 0o644)
	git("add", ".")
	git("commit", "-q", "-m", "change")
	w := repo.Worktree{Dir: dir, Base: "main", Branch: "kamar/t1"}
	if got := reviewRules(context.Background(), w); got != "Money is in cents." {
		t.Errorf("the review rules = %q, not the base's", got)
	}
	if got := checkFiles(context.Background(), w); strings.Join(got, " ") != "REVIEW.md tests/test_app.py" {
		t.Errorf("the checks it touches = %v", got)
	}
}

func TestTheAgentIsToldHowToTryTheChange(t *testing.T) {
	w := repo.Worktree{Branch: "kamar/t1", Base: "main"}
	p, err := implementPrompt(w, "Fix the pager", "", "make dev, then open /pager and page twice", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Do not start the whole application now", "Verified:", "never weaken, skip or delete",
		"Do not write Fixes, Closes or Part of with an issue in your commit messages: the branch and the pull request link it."} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	for _, verify := range []string{"", "make dev"} {
		p, _ := implementPrompt(w, "Add a skill", "", verify, nil)
		for _, want := range []string{"The exception is .claude/skills/: read skills there, and create and change them with Edit and Write, as any other file", "only change one when the task needs it", "The terminal cannot write or delete there", "The rest of .claude/ is closed to you"} {
			if !strings.Contains(p, want) {
				t.Errorf("with verify %q, the prompt lacks %q", verify, want)
			}
		}
		if strings.Contains(p, "cat > .claude") || strings.Contains(p, "cannot write under .claude") {
			t.Errorf("with verify %q, the prompt still sends the agent round Edit and Write for skills", verify)
		}
	}
	if p, _ := implementPrompt(w, "Fix the pager", "", "", nil); !strings.Contains(p, "quick and needs no services") {
		t.Error("without a recipe, the agent is not told to try what is quick to try")
	}
	trial, err := trialPrompt("make dev, then open /pager and page twice", "/data/evidence/t1/1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"This repository says how: make dev, then open /pager and page twice.", "one task at a time", "stop everything you started", "Verified:",
		"KAMAR_EVIDENCE, /data/evidence/t1/1,", "png or jpg", "webm or mp4", "log.md"} {
		if !strings.Contains(trial, want) {
			t.Errorf("the trial's prompt lacks %q", want)
		}
	}
}

// pathRepo is a repository on main with a backend and a frontend, and a branch off it that changes the files given.
func pathRepo(t *testing.T, changed ...string) repo.Worktree {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	write("backend/app/x.py", "x = 1\n")
	write("frontend/src/app.ts", "export {}\n")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "kamar/t1")
	for _, name := range changed {
		write(name, "changed\n")
	}
	git("add", ".")
	git("commit", "-q", "-m", "change")
	return repo.Worktree{Dir: dir, Branch: "kamar/t1", Base: "main"}
}

func pathGates() []gates.Gate {
	return gates.Parse([]string{"backend[backend/**]=touch ran-backend", "web[frontend/**]=touch ran-web", "all=touch ran-all"})
}

func outcomesByName(out []gates.Outcome) map[string]gates.Outcome {
	byName := map[string]gates.Outcome{}
	for _, o := range out {
		byName[o.Gate.Name] = o
	}
	return byName
}

func TestAGateWithPathsTheChangeDoesNotTouchIsSkipped(t *testing.T) {
	w := pathRepo(t, "frontend/src/app.ts")
	out := Factory{}.runGates(context.Background(), w, Task{Gates: pathGates()})
	byName := outcomesByName(out)
	if o := byName["backend"]; !o.OK || o.Skipped == "" || !strings.Contains(o.Skipped, "backend/**") {
		t.Errorf("the backend gate on a frontend change = %+v", o)
	}
	if _, err := os.Stat(filepath.Join(w.Dir, "ran-backend")); err == nil {
		t.Error("the backend gate ran on a change that only touches the frontend")
	}
	for _, name := range []string{"web", "all"} {
		if o := byName[name]; !o.OK || o.Skipped != "" {
			t.Errorf("the %s gate = %+v", name, o)
		}
	}
	if len(out) != 3 || out[0].Gate.Name != "backend" || out[1].Gate.Name != "web" || out[2].Gate.Name != "all" {
		t.Errorf("the outcomes are not in the gates' order: %+v", out)
	}
	if !gates.Passed(out) {
		t.Errorf("a skipped gate fails the task: %+v", out)
	}
}

func TestAGateWithPathsTheChangeTouchesRuns(t *testing.T) {
	w := pathRepo(t, "backend/app/x.py")
	byName := outcomesByName(Factory{}.runGates(context.Background(), w, Task{Gates: pathGates()}))
	if o := byName["backend"]; !o.OK || o.Skipped != "" {
		t.Errorf("the backend gate on a backend change = %+v", o)
	}
	if _, err := os.Stat(filepath.Join(w.Dir, "ran-backend")); err != nil {
		t.Error("the backend gate did not run on a change to backend/app/x.py")
	}
	if o := byName["web"]; o.Skipped == "" {
		t.Errorf("the frontend gate on a backend change = %+v", o)
	}
	if o := byName["all"]; !o.OK || o.Skipped != "" {
		t.Errorf("the gate without paths = %+v", o)
	}
}

func TestAGateWithoutPathsAlwaysRuns(t *testing.T) {
	for _, changed := range [][]string{{"backend/app/x.py"}, {"frontend/src/app.ts"}, {"README.md"}} {
		w := pathRepo(t, changed...)
		o := outcomesByName(Factory{}.runGates(context.Background(), w, Task{Gates: pathGates()}))["all"]
		if _, err := os.Stat(filepath.Join(w.Dir, "ran-all")); err != nil || !o.OK || o.Skipped != "" {
			t.Errorf("the gate without paths on a change to %v = %+v", changed, o)
		}
	}
}

func TestEveryGateRunsWhenTheChangeCannotBeTold(t *testing.T) {
	w := pathRepo(t, "frontend/src/app.ts")
	w.Base = "no-such-base"
	out := Factory{}.runGates(context.Background(), w, Task{Gates: pathGates()})
	for _, o := range out {
		if !o.OK || o.Skipped != "" {
			t.Errorf("the gate %s when the diff fails = %+v", o.Gate.Name, o)
		}
	}
	for _, f := range []string{"ran-backend", "ran-web", "ran-all"} {
		if _, err := os.Stat(filepath.Join(w.Dir, f)); err != nil {
			t.Errorf("%s: the gate did not run when the diff fails", f)
		}
	}
}

func TestASkippedGateDoesNotFailTheTaskButABrokenOneStill(t *testing.T) {
	w := pathRepo(t, "frontend/src/app.ts")
	gs := gates.Parse([]string{"backend[backend/**]=exit 1", "web[frontend/**]=true"})
	if out := (Factory{}).runGates(context.Background(), w, Task{Gates: gs}); !gates.Passed(out) || out[0].Skipped == "" {
		t.Errorf("a skipped gate that would fail fails the task: %+v", out)
	}
	gs = gates.Parse([]string{"backend[backend/**]=true", "web[frontend/**]=exit 1"})
	if out := (Factory{}).runGates(context.Background(), w, Task{Gates: gs}); gates.Passed(out) {
		t.Errorf("a touched gate that fails passes: %+v", out)
	}
}
