package repos

import (
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
)

// checkout is a git checkout named name whose origin is origin, or that has none when it is empty.
func checkout(t *testing.T, name, origin string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	args := [][]string{{"init", "-q", "-b", "main", dir}}
	if origin != "" {
		args = append(args, []string{"-C", dir, "remote", "add", "origin", origin})
	}
	for _, a := range args {
		if out, err := exec.Command("git", a...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", a, err, out)
		}
	}
	return dir
}

func TestAFolderIsKeptWithTheRepositoryOnGitHubItsOriginWasOf(t *testing.T) {
	shop, plain := checkout(t, "shop", "https://github.com/acme/shop.git"), checkout(t, "plain", "")
	older := checkout(t, "older", "git@github.com:acme/older.git")
	live := config.Fixed(config.Config{Repos: []config.Repo{{Source: older}}})
	added, err := Add(live, []string{shop, plain, "https://github.com/acme/web.git"}, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, rp := range added {
		got[rp.Source] = rp.GitHub
	}
	if got[shop] != "acme/shop" || got[plain] != "" || got["https://github.com/acme/web.git"] != "" || len(got) != 3 {
		t.Errorf("the repositories added on GitHub = %v", got)
	}

	// One added before kamar noted it gets it noted once, and what is noted stays, whatever its origin says after.
	exec.Command("git", "-C", shop, "remote", "set-url", "origin", "https://github.com/other/thing.git").Run()
	noted, err := NoteGitHub(live)
	if err != nil || !slices.Equal(noted, []string{older}) {
		t.Errorf("NoteGitHub = %v, %v", noted, err)
	}
	for _, rp := range live.Get().Repos {
		want := map[string]string{older: "acme/older", shop: "acme/shop"}[rp.Source]
		if rp.GitHub != want {
			t.Errorf("%s is kept as of %q on GitHub, not %q", rp.Source, rp.GitHub, want)
		}
	}
	if noted, err := NoteGitHub(live); err != nil || len(noted) != 0 {
		t.Errorf("NoteGitHub again = %v, %v", noted, err)
	}
}

func TestARepositoryMovedLeavesNoEmptyProject(t *testing.T) {
	c := config.Config{
		Repos:    []config.Repo{{Source: "/code/api"}, {Source: "/code/web"}, {Source: "/code/shop", Project: "web"}},
		Projects: []config.Project{{Name: "api", Author: "Ada <ada@example.com>"}, {Name: "web", Author: "Bo <bo@example.com>"}},
	}
	move := func(source, to string) {
		t.Helper()
		if err := (Edit{Source: source, Project: &to}).Apply(&c); err != nil {
			t.Fatal(err)
		}
	}
	move("/code/api", "api")
	move("/code/shop", "shop")
	if len(c.Projects) != 2 {
		t.Errorf("each still has a repository, and the projects are %+v", c.Projects)
	}
	move("/code/api", "web")
	if len(c.Projects) != 1 || c.Projects[0].Name != "web" {
		t.Errorf("api has none left, and the projects are %+v", c.Projects)
	}
}
