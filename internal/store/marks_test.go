package store

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestInboxMarksAreKeptAndForgotten(t *testing.T) {
	s, path := open(t)
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	if err := s.Mark(MarkChange{Read: []string{"notice:end:a", "notice:end:b"}, Gone: []string{"notice:end:b", "pull:x"}}, now.Add(-9*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.Mark(MarkChange{Read: []string{"notice:end:c"}}, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Reopened, as another device reads them.
	s.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := s.Marks()
	if err != nil || !slices.Equal(m.Read, []string{"notice:end:c"}) || !slices.Equal(m.Gone, []string{"pull:x"}) {
		t.Fatalf("Marks = %+v, %v; want the notices older than a week forgotten and the wait kept", m, err)
	}
	if err := s.Mark(MarkChange{Unread: []string{"notice:end:c"}, Back: []string{"pull:x"}, Read: []string{""}}, now); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.Marks(); len(m.Read) != 0 || len(m.Gone) != 0 {
		t.Fatalf("after unread and back, Marks = %+v", m)
	}
}

func TestInboxMarksKeepTheNewestOfWhatWaits(t *testing.T) {
	s, _ := open(t)
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	for i := range KeptMarks + 3 {
		if err := s.Mark(MarkChange{Gone: []string{fmt.Sprintf("pull:%04d", i)}}, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	m, err := s.Marks()
	if err != nil || len(m.Gone) != KeptMarks || m.Gone[0] != "pull:0003" {
		t.Fatalf("Marks kept %d, first %q, %v", len(m.Gone), m.Gone[0], err)
	}
}

func TestInboxMarksOfWhatMergedAloneOutlastTheWeek(t *testing.T) {
	s, _ := open(t)
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	if err := s.Mark(MarkChange{Read: []string{"alone:o/r#11", "notice:alone:o/r#11"}}, now.Add(-30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.Mark(MarkChange{Read: []string{"notice:end:a"}}, now); err != nil {
		t.Fatal(err)
	}
	if m, err := s.Marks(); err != nil || !slices.Equal(m.Read, []string{"alone:o/r#11", "notice:end:a"}) {
		t.Fatalf("Marks = %+v, %v; want a pull request seen a month ago still seen", m, err)
	}
}

func TestInboxMarksOfWhatMergedAloneDoNotMakeRoomForWhatWaits(t *testing.T) {
	s, _ := open(t)
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	if err := s.Mark(MarkChange{Read: []string{"alone:o/r#1"}}, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	for i := range KeptMarks + 3 {
		if err := s.Mark(MarkChange{Gone: []string{fmt.Sprintf("pull:%04d", i)}}, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	m, err := s.Marks()
	if err != nil || !slices.Equal(m.Read, []string{"alone:o/r#1"}) || len(m.Gone) != KeptMarks {
		t.Fatalf("Marks read %v, %d gone, %v; want the pull request seen still seen", m.Read, len(m.Gone), err)
	}
	for i := range KeptAlone + 1 {
		if err := s.Mark(MarkChange{Read: []string{fmt.Sprintf("alone:o/r#%d", i+2)}}, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if m, _ := s.Marks(); len(m.Read) != KeptAlone || slices.Contains(m.Read, "alone:o/r#1") || len(m.Gone) != KeptMarks {
		t.Fatalf("Marks kept %d seen (first %q) and %d gone; want the newest %d seen", len(m.Read), m.Read[0], len(m.Gone), KeptAlone)
	}
}
