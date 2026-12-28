package factory

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/17tayyy/kamar/internal/store"
)

// CapturesDir is where the agent of a task finds the captures of its issue, outside its worktree, for none to be committed.
func CapturesDir(data, id string) string { return filepath.Join(data, "task-captures", id) }

// placeCaptures writes the task's captures where its agent opens them, and returns the task with that folder and their
// names in it.
func (f Factory) placeCaptures(t Task, id string) (Task, error) {
	if len(t.Captures) == 0 {
		return t, nil
	}
	if t.OpenCapture == nil {
		return t, errors.New("the captures of the task cannot be read here")
	}
	dir := CapturesDir(f.Data, id)
	if err := os.RemoveAll(dir); err != nil {
		return t, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return t, err
	}
	for i, c := range t.Captures {
		name := fmt.Sprintf("%d-%s", i+1, filepath.Base(c.Name))
		if err := t.placeCapture(c, filepath.Join(dir, name)); err != nil {
			return t, fmt.Errorf("reading %s, a capture of the task: %w", c.Name, err)
		}
		t.captureNames = append(t.captureNames, name)
	}
	t.captureDir = dir
	return t, nil
}

func (t Task) placeCapture(c store.Capture, path string) error {
	from, err := t.OpenCapture(c.ID)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	return errors.Join(err, to.Close())
}

// capturesNote tells an agent of the task where its captures are.
func (t Task) capturesNote() string {
	if t.captureDir == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nThe task comes with these files, such as screenshots, which show what it asks. Open them before you start, images too:\n")
	for _, n := range t.captureNames {
		b.WriteString("- " + filepath.Join(t.captureDir, n) + "\n")
	}
	b.WriteString("They are outside the repository: do not copy them into it nor commit them.\n")
	return b.String()
}

// withCaptures are the folders of a run and that of the captures.
func (t Task) withCaptures(dirs []string) []string {
	if t.captureDir == "" {
		return dirs
	}
	return append(slices.Clone(dirs), t.captureDir)
}
