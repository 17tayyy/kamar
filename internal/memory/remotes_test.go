package memory

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/wong/memory/repos"
)

const sharing = "# mine\nacme/web:\n  project: web\n  dir: web\n  also: [common, design]\nacme/api:\n  project: api\n  dir: api\n"

func TestARepositoryReadsTheShelvesItSharesAfterItsProjects(t *testing.T) {
	for name, c := range map[string]struct {
		remotes string
		repos   []string
		want    []string
	}{
		"its project first":                            {sharing, []string{"ACME/web"}, []string{"web", "common", "design"}},
		"none without also":                            {sharing, []string{"acme/api"}, []string{"api"}},
		"every project before any also":                {sharing, []string{"acme/web", "acme/api"}, []string{"web", "api", "common", "design"}},
		"a name alone":                                 {"acme/web:\n  project: web\n  also: common\n", []string{"acme/web"}, []string{"web", "common"}},
		"an empty list":                                {"acme/web:\n  project: web\n  also:\n", []string{"acme/web"}, []string{"web"}},
		"never me nor its own nor what names no shelf": {"acme/web:\n  project: web\n  also: [me, web, ../me, '', common, common]\n", []string{"acme/web"}, []string{"web", "common"}},
	} {
		b := brain(t)
		if _, err := b.Store.PutBrain(RemotesFile, []byte(c.remotes), "", "pc", "push"); err != nil {
			t.Fatal(err)
		}
		if got := b.ShelvesOf(c.repos); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestAddingARepositoryKeepsWhatTheOthersShare(t *testing.T) {
	b := brain(t)
	b.Store.PutBrain(RemotesFile, []byte(sharing), "", "pc", "push")
	for repo, rm := range map[string]Remote{"acme/errors": {Project: "acme", Dir: "errors"}, "acme/app": {Project: "app", Dir: "app", Also: names{"common"}}} {
		if added, err := b.AddRemote(repo, rm, "kamar"); err != nil || !added {
			t.Fatalf("adding %s: %v %v", repo, added, err)
		}
		if got, _ := b.RemoteOf(repo); !got.Equal(rm) {
			t.Errorf("%s = %+v, want %+v", repo, got, rm)
		}
	}
	f, _ := b.Store.BrainFile(RemotesFile)
	if !strings.HasPrefix(string(f.Content), sharing) || strings.Count(string(f.Content), "also:") != 2 {
		t.Errorf("the entries there were did not stay as they were:\n%s", f.Content)
	}
}

func TestWhatWongWritesKeepsAlso(t *testing.T) {
	for name, c := range map[string]struct {
		change func(repos.Remotes)
		want   string
	}{
		"nothing new": {func(repos.Remotes) {}, sharing},
		"a repository more": {func(r repos.Remotes) { r["acme/app"] = repos.Remote{Project: "app", Dir: "app"} },
			"acme/api:\n  project: api\n  dir: api\nacme/app:\n  project: app\n  dir: app\nacme/web:\n  project: web\n  dir: web\n  also: [common, design]\n"},
		"another folder": {func(r repos.Remotes) { r["acme/web"] = repos.Remote{Project: "web", Dir: "site"} },
			"acme/api:\n  project: api\n  dir: api\nacme/web:\n  project: web\n  dir: site\n  also: [common, design]\n"},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, RemotesFile)
		os.WriteFile(path, []byte(sharing), 0o644)
		restore := KeepAlso(dir)
		r, err := repos.ParseRemotes([]byte(sharing))
		if err != nil {
			t.Fatal(err)
		}
		c.change(r)
		var b strings.Builder
		for _, repo := range []string{"acme/api", "acme/app", "acme/web"} {
			if rm, ok := r[repo]; ok {
				b.WriteString(repo + ":\n  project: " + rm.Project + "\n  dir: " + rm.Dir + "\n")
			}
		}
		os.WriteFile(path, []byte(b.String()), 0o644)
		for range 2 {
			if err := restore(); err != nil {
				t.Fatal(err)
			}
		}
		got, _ := os.ReadFile(path)
		if strings.ReplaceAll(string(got), "also:\n    - common\n    - design\n", "also: [common, design]\n") != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, c.want)
		}
	}
	empty := t.TempDir()
	if err := KeepAlso(empty)(); err != nil {
		t.Errorf("a brain with no %s: %v", RemotesFile, err)
	}
	if _, err := os.Stat(filepath.Join(empty, RemotesFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("keeping also made the file: %v", err)
	}
}
