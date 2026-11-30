package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOneHoldsTheNextReleaseUntilANewTag(t *testing.T) {
	s, _ := open(t)
	now := time.Now().UTC().Truncate(time.Second)
	s.SaveRelease(Release{Repo: "acme/api", Name: "v1.0.0", SHA: "a", At: now.Add(-time.Hour)})
	one := Actor{Session: "s-1", Machine: "workstation"}
	two := Actor{Session: "s-2"}

	h, err := s.TakeRelease("acme/api", one)
	if err != nil || h.Base != "v1.0.0" || !h.By.Same(one) || h.Since.IsZero() {
		t.Fatalf("TakeRelease = %+v, %v", h, err)
	}
	if again, err := s.TakeRelease("acme/api", one); err != nil || !again.Since.Equal(h.Since) {
		t.Errorf("taking it again = %+v, %v", again, err)
	}
	_, err = s.TakeRelease("acme/api", two)
	var held HeldError
	if !errors.As(err, &held) || held.Hold.By.Session != "s-1" || !strings.Contains(err.Error(), "s-1 on workstation since ") {
		t.Fatalf("another session took a held release: %v", err)
	}
	if _, err := s.DropRelease("acme/api", two); !errors.As(err, &held) {
		t.Errorf("another session let go of it: %v", err)
	}
	if hs, _ := s.ReleaseHolds(); len(hs) != 1 || hs[0].Repo != "acme/api" {
		t.Errorf("ReleaseHolds = %+v", hs)
	}

	s.SaveRelease(Release{Repo: "acme/api", Name: "v1.1.0", SHA: "b", At: now})
	if _, held, err := s.ReleaseHolder("acme/api"); held || err != nil {
		t.Errorf("the new tag did not let it go: %v, %v", held, err)
	}
	if h, err := s.TakeRelease("acme/api", two); err != nil || h.Base != "v1.1.0" {
		t.Errorf("taking it after the tag = %+v, %v", h, err)
	}
	if dropped, err := s.DropRelease("acme/api", Actor{User: true}); !dropped || err != nil {
		t.Errorf("the user could not let go of it: %v, %v", dropped, err)
	}
	if _, held, _ := s.ReleaseHolder("acme/api"); held {
		t.Error("still held after letting go")
	}
}

func TestCheckingWhatADeployLeavesToDo(t *testing.T) {
	s, _ := open(t)
	s.SaveRelease(Release{Repo: "acme/api", Name: "v1.0.0", SHA: "a", At: time.Now().Add(-time.Hour)})
	before := time.Now().UTC().Add(-time.Second)
	c, err := s.CheckRelease("acme/api", "file:7:scripts/fill.py", Actor{User: true, Machine: "phone"}, true)
	if err != nil || c.At.Before(before) {
		t.Fatalf("CheckRelease = %+v, %v", c, err)
	}
	checks, err := s.ReleaseChecks("acme/api")
	got := checks["file:7:scripts/fill.py"]
	if err != nil || !got.By.User || got.By.Machine != "phone" || got.At.Before(before) {
		t.Fatalf("ReleaseChecks = %+v, %v", checks, err)
	}
	s.CheckRelease("acme/api", "file:7:scripts/fill.py", Actor{}, false)
	if checks, _ := s.ReleaseChecks("acme/api"); len(checks) != 0 {
		t.Errorf("unchecking left %+v", checks)
	}
	s.CheckRelease("acme/api", "note:x.md", Actor{Session: "s-1"}, true)
	s.SaveRelease(Release{Repo: "acme/api", Name: "v1.1.0", SHA: "b", At: time.Now()})
	if checks, _ := s.ReleaseChecks("acme/api"); len(checks) != 0 {
		t.Errorf("the next release starts with %+v", checks)
	}
}
