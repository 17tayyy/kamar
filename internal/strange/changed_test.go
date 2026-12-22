package strange

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/check"
)

// What a note cites changed as the brain's own check says it did, which asks git about each file.
func TestTheFilesANoteCitesChangeAsTheCheckOfTheBrainSays(t *testing.T) {
	ctx := context.Background()
	origin := filepath.Join(t.TempDir(), "origin")
	gitIn(t, t.TempDir(), "init", "-q", "-b", "main", origin)
	write := func(name, text string) {
		t.Helper()
		p := filepath.Join(origin, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(day string) {
		t.Helper()
		gitIn(t, origin, "add", "-A")
		gitIn(t, origin, "-c", "user.name=t", "commit", "-q", "-m", day)
		gitIn(t, origin, "-c", "user.name=t", "-c", "user.email=t@t", "rebase", "-q", "--exec",
			"GIT_COMMITTER_DATE="+day+"T12:00:00Z git commit -q --amend --no-edit", "HEAD~1")
	}
	write("README.md", "hi\n")
	gitIn(t, origin, "add", "-A")
	gitIn(t, origin, "commit", "-q", "-m", "first")
	write("api/retry.go", "package api\n")
	write("api/old name.go", "package api // the one to rename\n")
	write("api/gone.go", "package api // the one to delete\n")
	commit("2026-10-22")
	os.Rename(filepath.Join(origin, "api/old name.go"), filepath.Join(origin, "api/niño.go"))
	os.Remove(filepath.Join(origin, "api/gone.go"))
	commit("2026-10-24")
	clone := filepath.Join(t.TempDir(), "acme")
	gitIn(t, t.TempDir(), "clone", "-q", origin, clone)

	var l lastChanges
	sources := []string{"file:acme/README.md", "file:acme/api/retry.go:12", "file:Acme/api/", "file:acme/api/old name.go", "file:acme/api/niño.go#Two",
		"file:acme/api/gone.go", "file:acme/api/never.go", "file:other/README.md", "https://example.com", "file:acme"}
	same := func(want int) {
		t.Helper()
		most := 0
		for _, since := range []time.Time{{}, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC),
			time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)} {
			was := check.OpenCache("").Changes(sources, map[string]string{"acme": clone}, "origin/HEAD", since)
			got := citedChanges(sources, func(repo string) cloneChanges {
				if repo != "acme" && repo != "Acme" {
					return cloneChanges{}
				}
				return l.of(ctx, clone)
			}, since)
			if !reflect.DeepEqual(got, was) {
				t.Errorf("since %s the files changed\n%+v, and the check says\n%+v", since, got, was)
			}
			most = max(most, len(got))
		}
		if most != want {
			t.Errorf("at most %d of the files changed, want %d", most, want)
		}
	}
	same(6)
	write("api/never.go", "package api\n")
	commit("2026-10-26")
	gitIn(t, clone, "fetch", "-q")
	same(7)
}
