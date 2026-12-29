package memory

import (
	"slices"
	"strings"
	"testing"
)

const sharing = "# mine\nacme/web:\n  project: web\n  dir: web\n  also: [common, design]\nacme/api:\n  project: api\n  dir: api\n"

// slip is a remotes.yaml whose first also is neither a name nor a list.
const slip = "acme/web:\n  project: web\n  dir: web\n  also:\n    design:\nacme/api:\n  project: api\n  dir: api\n  also: [common]\n"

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
		"a slip in the also of one repository":         {slip, []string{"acme/web", "acme/api"}, []string{"web", "api", "common"}},
		"a slip in one name of the list":               {"acme/web:\n  project: web\n  also: [common, {design: }]\n", []string{"acme/web"}, []string{"web", "common"}},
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
	const more = "acme/app:\n  project: app\n  dir: app\n"
	const anchored = "acme/api:\n  project: api\n  dir: api\n  also: &all [common]\nacme/web:\n  project: web\n  dir: web\n  also: *all\n"
	for name, c := range map[string]struct{ old, now, want string }{
		"nothing new": {sharing, "acme/api:\n  project: api\n  dir: api\nacme/web:\n  project: web\n  dir: web\n", sharing},
		"a repository more": {sharing, "acme/api:\n  project: api\n  dir: api\n" + more + "acme/web:\n  project: web\n  dir: web\n",
			"acme/api:\n  project: api\n  dir: api\n" + more + "acme/web:\n  project: web\n  dir: web\n  also: [common, design]\n"},
		"another folder": {sharing, "acme/web:\n  project: web\n  dir: site\n", "acme/web:\n  project: web\n  dir: site\n  also: [common, design]\n"},
		"a slip, as it was written": {slip, more + "acme/api:\n  project: api\n  dir: api\nacme/web:\n  project: web\n  dir: web\n",
			"acme/api:\n  project: api\n  dir: api\n  also: [common]\n" + more + "acme/web:\n  project: web\n  dir: web\n  also:\n    design:\n"},
		"a reference to what is gone": {anchored, "acme/web:\n  project: web\n  dir: web\n", "acme/web:\n  project: web\n  dir: web\n  also: [common]\n"},
		"nothing shared":              {more, more, more},
		"cut as it wrote":             {sharing, "", sharing},
		"what another wrote since":    {sharing, "acme/web:\n  project: web\n  dir: web\n  also: [other]\n", "acme/web:\n  project: web\n  dir: web\n  also: [other]\n"},
	} {
		got, err := KeepAlso([]byte(c.now), []byte(c.old))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", name, err, got, c.want)
		}
		if again, err := KeepAlso(got, []byte(c.old)); err != nil || string(again) != string(got) {
			t.Errorf("%s, put back twice: %v\n%s", name, err, again)
		}
	}
	if HasAlso([]byte(more)) || !HasAlso([]byte(slip)) {
		t.Error("HasAlso does not tell a file with also from one without it")
	}
}
