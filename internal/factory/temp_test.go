package factory

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
)

// useTemp is a command that leaves its TMPDIR in the file at seen, and a file called name in that folder.
func useTemp(seen, name string) string {
	return `echo "$TMPDIR" >> "` + seen + `" && echo x > "$TMPDIR/` + name + `"`
}

// tempsLeft are the temporary folders of f's data, and what else is beside them.
func tempsLeft(f Factory) []string {
	left, _ := filepath.Glob(filepath.Join(f.Data, "tmp", "*"))
	return left
}

func TestAllThatATaskRunsHasItsTemporaryFolderWhichGoesAsItStops(t *testing.T) {
	src, fk, seen := source(t), newFake(t), filepath.Join(t.TempDir(), "seen")
	real, err := os.ReadFile(fk.bin)
	if err != nil {
		t.Fatal(err)
	}
	double := strings.Replace(string(real), "#!/bin/sh\n", "#!/bin/sh\n"+useTemp(seen, "agent")+"\n", 1)
	if err := os.WriteFile(fk.bin, []byte(double), 0o755); err != nil {
		t.Fatal(err)
	}
	f := fk.factory(t, true)
	task := Task{Source: src, Text: "Add work.txt", Verify: "Run the app", Setup: useTemp(seen, "setup"),
		Gates: []gates.Gate{{Name: "temp", Command: useTemp(seen, "gate") + ` && test -f "$TMPDIR/setup" && test -f "$TMPDIR/agent"`}}}
	r, err := f.Run(t.Context(), task)
	if err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	want := filepath.Join(f.Data, "tmp", r.ID)
	check := func(when string, atLeast int) {
		t.Helper()
		raw, _ := os.ReadFile(seen)
		// The setups of the task and of its reviewer, the agent as it works, as it tries its change and as it says what it
		// did, the gate and the reviewer.
		got := strings.Fields(string(raw))
		if len(got) < atLeast || slices.ContainsFunc(got, func(dir string) bool { return dir != want }) {
			t.Errorf("%s, the temporary folders were %q, want %s in at least %d", when, got, want, atLeast)
		}
		if left := tempsLeft(f); len(left) > 0 {
			t.Errorf("%s, %q is still there", when, left)
		}
		_ = os.Remove(seen)
	}
	check("as a new task", 7)

	// The setup does not run again, and what it left there is gone.
	prior := r
	task.ID, task.Prior, task.Reply = r.ID, &prior, "Go on"
	task.Gates[0].Command = useTemp(seen, "gate") + ` && test ! -f "$TMPDIR/setup" && test -f "$TMPDIR/agent"`
	if r, err = f.Run(t.Context(), task); err != nil || !r.Done() {
		t.Fatalf("gone on with: %+v, %v", r, err)
	}
	check("as it goes on", 4)
}

func TestATaskWhoseAgentDeletesItsTemporaryFolderGetsItAgain(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", `rm -rf "$TMPDIR"; ln -s / "$TMPDIR"; echo x > work.txt; git add work.txt; git commit --quiet -m work`)
	r, err := fk.factory(t, false).Run(t.Context(), Task{Source: source(t), Text: "Add work.txt",
		Gates: []gates.Gate{{Name: "temp", Command: `test ! -L "$TMPDIR" && echo x > "$TMPDIR/x"`}}})
	if err != nil || !r.Done() {
		t.Errorf("report = %+v, %v", r, err)
	}
}

func TestDeletingATemporaryFolderLeavesWhatItsLinksLeadTo(t *testing.T) {
	outside := t.TempDir()
	kept := filepath.Join(outside, "kept")
	if err := os.WriteFile(kept, []byte("x"), 0o400); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(outside, 0o700) })
	fk := newFake(t)
	// Beside the links, a folder nobody may delete from, as those of Go's module cache.
	fk.set(t, "implementer", `ln -s "`+outside+`" "$TMPDIR/folder"; ln -s "`+kept+`" "$TMPDIR/file"
mkdir -p "$TMPDIR/mod/pkg"; echo x > "$TMPDIR/mod/pkg/a.go"; ln -s "`+outside+`" "$TMPDIR/mod/pkg/out"; chmod -R a-w "$TMPDIR/mod/pkg/a.go"; chmod a-w "$TMPDIR/mod/pkg" "$TMPDIR/mod"
echo x > work.txt; git add work.txt; git commit --quiet -m work`)
	f := fk.factory(t, false)
	if r, err := f.Run(t.Context(), Task{Source: source(t), Text: "Add work.txt"}); err != nil || !r.Done() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if left := tempsLeft(f); len(left) > 0 {
		t.Errorf("%q is still there", left)
	}
	if info, err := os.Stat(outside); err != nil || info.Mode().Perm() != 0o500 {
		t.Errorf("the folder a link led to changed: %v, %v", info, err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("what a link led to is gone: %v", err)
	}
}

func TestKamarStartingDeletesTheTemporaryFoldersACutLeft(t *testing.T) {
	f := Factory{Data: t.TempDir()}
	leave := func(id string) string {
		dir := filepath.Join(f.Data, "tmp", id)
		if err := os.MkdirAll(filepath.Join(dir, "browser"), 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	cut, other, notKamars := leave("00000001"), leave("00000002"), leave("mine")
	if err := os.WriteFile(cut+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// Another kamar, as a kamar run beside kamar serve, holds its own.
	release, err := config.Share(other + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, drop, err := f.withTemp("00000003")
	if err != nil {
		t.Fatal(err)
	}
	running := filepath.Join(f.Data, "tmp", "00000003")
	if err := f.SweepTemp(); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]bool{cut: false, other: true, notKamars: true, running: true} {
		if _, err := os.Stat(dir); (err == nil) != want {
			t.Errorf("%s is there: %t, want %t", filepath.Base(dir), err == nil, want)
		}
	}
	// Taken up again while the run that was cancelled still ends, as when the user has it go on at once.
	_, dropAgain, err := f.withTemp("00000003")
	if err != nil {
		t.Fatal(err)
	}
	drop(context.Background())
	if _, err := os.Stat(running); err != nil {
		t.Errorf("the folder of what runs went with the run before: %v", err)
	}
	dropAgain(context.Background())
	if _, err := os.Stat(running); err == nil {
		t.Error("the folder of what ran is there once it ended")
	}
}

func TestTheAgentsKnowWhereTheirTemporaryFilesGoAndMayWriteThem(t *testing.T) {
	for _, c := range []struct {
		name string
		task Task
	}{
		{"a change", Task{Text: "Add work.txt"}},
		{"a report", Task{Text: "What is in the README?", ReportOnly: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fk := newFake(t)
			if c.task.ReportOnly {
				fk.set(t, "implementer", "true")
			}
			f := fk.factory(t, true)
			c.task.Source = source(t)
			r, err := f.Run(t.Context(), c.task)
			if err != nil || len(r.Rounds) == 0 || r.Rounds[0].Review == nil {
				t.Fatalf("report = %+v, %v", r, err)
			}
			for n, who := range []string{"agent", "reviewer"} {
				n := strconv.Itoa(n + 1)
				if prompt := fk.get(t, "prompt-"+n); !strings.Contains(prompt, "Put temporary files in $TMPDIR, never in /tmp") {
					t.Errorf("the %s is not told where its temporary files go:\n%s", who, prompt)
				}
				rule := "Edit(/" + filepath.ToSlash(filepath.Join(f.Data, "tmp", r.ID)) + "/**)"
				if args := fk.get(t, "args-"+n); !strings.Contains(args, rule) {
					t.Errorf("the %s may not write there: no %s in\n%s", who, rule, args)
				}
			}
		})
	}
}
