package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestTheBrainKeepsEveryVersion(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v1, err := s.PutBrain("me/a.md", []byte("one"), "", "pc", "write")
	if err != nil || v1 != Sha([]byte("one")) {
		t.Fatalf("a new note: %q %v", v1, err)
	}
	if now, err := s.PutBrain("me/a.md", []byte("two"), "", "mac", "write"); !errors.Is(err, ErrConflict) || now != v1 {
		t.Errorf("a write that did not start from the note as it is: %q %v", now, err)
	}
	v2, err := s.PutBrain("me/a.md", []byte("two"), v1, "mac", "edit")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.PutBrain("me/a.md", []byte("two"), v1, "pc", "edit"); err != nil || again != v2 {
		t.Errorf("the same content again is no conflict: %q %v", again, err)
	}
	s.PutBrain("projects/k/b.md", []byte("b"), "", "pc", "write")
	if _, err := s.PutBrain("me/a.md", nil, v2, "pc", "remove"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BrainFile("me/a.md"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a removed note: %v", err)
	}
	all, _ := s.BrainChanges(0, 100)
	if len(all) != 2 || all[0].Path != "projects/k/b.md" || all[1].Path != "me/a.md" || all[1].Sha != "" {
		t.Errorf("the changes, the latest of each file: %+v", all)
	}
	versions, _ := s.BrainVersions("me/a.md", 10)
	if len(versions) != 3 || string(versions[1].Content) != "two" || versions[2].Machine != "pc" {
		t.Errorf("the versions of me/a.md: %+v", versions)
	}
	cursor, _ := s.BrainCursor()
	if later, _ := s.BrainChanges(cursor, 100); len(later) != 0 {
		t.Errorf("changes after the cursor: %+v", later)
	}
}
