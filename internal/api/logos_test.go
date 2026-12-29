package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/plan"
)

const aLogo = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" fill="#0a7"/><circle cx="32" cy="32" r="20" fill="#fff"/></svg>`

func commitFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

// withRepos has kamar follow a repository with these files for each project, and nothing else.
func (k *kit) withRepos(projects map[string]map[string]string) map[string]string {
	k.t.Helper()
	at := map[string]string{}
	var repos []config.Repo
	for name, files := range projects {
		dir := filepath.Join(k.t.TempDir(), name)
		commitFiles(k.t, dir, files)
		at[name] = dir
		repos = append(repos, config.Repo{Source: dir, Project: name})
	}
	if err := k.s.Config.Update(func(c *config.Config) error { c.Repos, c.Projects = repos, nil; return nil }); err != nil {
		k.t.Fatal(err)
	}
	return at
}

func (k *kit) logos() map[string]string {
	k.t.Helper()
	var v struct {
		Projects []frameProject `json:"projects"`
	}
	_, body := k.do("GET", "/api/frame", "")
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		k.t.Fatal(err)
	}
	out := map[string]string{}
	for _, p := range v.Projects {
		out[p.Name] = p.Logo
	}
	return out
}

func (k *kit) logoWindow(project string) (v logoView) {
	k.t.Helper()
	code, body := k.do("GET", "/api/settings/logo?project="+project, "")
	if err := json.Unmarshal([]byte(body), &v); err != nil || code != http.StatusOK {
		k.t.Fatalf("the window of %s = %d %s", project, code, body)
	}
	return v
}

// draws has an agent that draws as many as it is asked for, none like another, and counts how many times.
func (k *kit) draws() *atomic.Int32 {
	var ran atomic.Int32
	k.s.Drawer = func(_ context.Context, in factory.LogoAsk) ([]string, error) {
		n := ran.Add(1)
		var out []string
		for i := range in.N {
			out = append(out, strings.Replace(aLogo, `r="20"`, `r="`+string(rune('1'+i))+string(rune('0'+n))+`"`, 1))
		}
		return out, nil
	}
	return &ran
}

// full has the plan of the server's tasks with no room.
func (k *kit) full() {
	k.s.Tools.Pause = func() plan.Limits { return plan.Limits{FiveHour: 0.9, SevenDay: 0.9} }
	k.serverTells("~/.claude", signedIn("~/.claude", "server@example.com", used(0.95, 48*time.Hour)))
}

func TestAProjectHasTheLogoItsRepositoryCarries(t *testing.T) {
	k := setup(t)
	k.pair()
	vite := strings.Replace(aLogo, "<circle", `<path fill="#41D1FF" d="M0 0h9v9z"/><path fill="#BD34FE" d="M0 0h9v9z"/><circle`, 1)
	at := k.withRepos(map[string]map[string]string{"shop": {"public/icon.svg": aLogo}, "blog": {"public/favicon.svg": vite}})
	waitFor(t, "the logo of its repository", func() bool { return k.logos()["shop"] != "" })
	first := k.logos()["shop"]
	waitFor(t, "kamar to look in the other", func() bool { _, all := k.s.foundLogo(k.s.Config.Get(), "blog"); return all })
	if got := k.logos()["blog"]; got != "" || !strings.HasPrefix(first, "repo-") {
		t.Errorf("with the icon of Vite it has %q, and the other %q", got, first)
	}
	if code, body := k.do("GET", "/api/logos/"+first, ""); code != http.StatusOK || !strings.Contains(body, "<circle") {
		t.Errorf("the logo = %d %s", code, body)
	}
	if code, _ := k.do("GET", "/api/logos/repo-0000000000000000-none.svg", ""); code != http.StatusNotFound {
		t.Errorf("a logo that is not there = %d", code)
	}

	// It changes in the repository, and its address with it.
	commitFiles(t, at["shop"], map[string]string{"public/icon.svg": strings.Replace(aLogo, "#0a7", "#a07", 1)})
	r, _ := k.s.repoNamed(at["shop"])
	was, _ := k.s.repoLogoOf(r)
	if now, err := k.s.lookForLogo(t.Context(), r, was); err != nil || now.Logo == first || now.Logo == "" {
		t.Errorf("after it changed there: %+v, %v", now, err)
	}
}

func TestAProjectWithNoLogoGetsOneDrawnOnce(t *testing.T) {
	k := setup(t)
	k.pair()
	at := k.withRepos(map[string]map[string]string{"shop": {"README.md": "# Shop\nIt sells hats."}, "site": {"icon.svg": aLogo}})
	look := func() {
		waitFor(t, "kamar to look in the repositories", func() bool {
			_, shop := k.s.foundLogo(k.s.Config.Get(), "shop")
			_, site := k.s.foundLogo(k.s.Config.Get(), "site")
			return shop && site
		})
	}
	look()
	ran := k.draws()
	k.full()
	k.s.drawMissing(t.Context())
	if ran.Load() != 0 || k.logos()["shop"] != "" {
		t.Fatalf("with no room in the plan the agent ran %d times, and the logo is %q", ran.Load(), k.logos()["shop"])
	}
	k.serverTells("~/.claude", signedIn("~/.claude", "server@example.com", used(0.10, 48*time.Hour)))
	if err := k.s.Store.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	k.s.drawMissing(t.Context())
	if ran.Load() != 0 {
		t.Fatal("the agent ran while kamar was paused")
	}
	if err := k.s.Store.SetPaused(false); err != nil {
		t.Fatal(err)
	}

	for range 3 {
		k.s.drawMissing(t.Context())
	}
	drawn := k.logos()["shop"]
	if ran.Load() != 1 || !strings.HasPrefix(drawn, "drawn-") || !strings.HasPrefix(k.logos()["site"], "repo-") {
		t.Fatalf("the agent ran %d times, and the logos are %v", ran.Load(), k.logos())
	}
	// It stays though its repository gets one, until the user picks another.
	commitFiles(t, at["shop"], map[string]string{"icon.svg": aLogo})
	if got := k.logos()["shop"]; got != drawn {
		t.Errorf("the logo went from %q to %q", drawn, got)
	}
}

// What was drawn for a project goes with it: its repository in another project, or back in kamar, is of a new one.
func TestARepositoryInANewProjectGetsALogoDrawnForIt(t *testing.T) {
	for name, breaks := range map[string]bool{"drawn": false, "not drawn": true} {
		k := setup(t)
		k.pair()
		at := k.withRepos(map[string]map[string]string{"shop": {"README.md": "# Shop"}})["shop"]
		ran := k.draws()
		draws := k.s.Drawer
		if breaks {
			k.s.Drawer = func(ctx context.Context, in factory.LogoAsk) ([]string, error) {
				_, _ = draws(ctx, in)
				return nil, errors.New("it broke")
			}
		}
		pass := func(project string, runs int32) {
			t.Helper()
			waitFor(t, "kamar to look in the repository", func() bool { _, all := k.s.foundLogo(k.s.Config.Get(), project); return all })
			for range 2 {
				k.s.drawMissing(t.Context())
			}
			got := k.logos()[project]
			if ran.Load() != runs || strings.HasPrefix(got, "drawn-") == breaks {
				t.Errorf("%s: for %s the agent ran %d times, not %d, and the logo is %q", name, project, ran.Load(), runs, got)
			}
			// Its window offers what was drawn for it, and nothing of the project its repository was in.
			if d := k.logoWindow(project).Drawn; !breaks && !slices.Equal(d.Logos, []string{got}) || breaks && len(d.Logos) > 0 {
				t.Errorf("%s: the window of %s offers %v, and its logo is %q", name, project, d.Logos, got)
			}
		}
		change := func(path, body string) {
			t.Helper()
			if code, out := k.do("POST", path, body); code != http.StatusOK {
				t.Fatalf("%s %s = %d %s", path, body, code, out)
			}
		}
		pass("shop", 1)
		// With another name it is the same project.
		change("/api/settings/project", `{"name":"shop","rename":"store"}`)
		pass("store", 1)
		change("/api/settings/repo", `{"source":"`+at+`","project":"hats"}`)
		pass("hats", 2)
		change("/api/settings/repos/drop", `{"source":"`+at+`"}`)
		if err := k.s.Config.Update(func(c *config.Config) error {
			c.Repos = append(c.Repos, config.Repo{Source: at, Project: "hats"})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		pass("hats", 3)
	}
}

// The repositories of a project come and go while its logo is drawn, which is still its own, and the only one.
func TestALogoIsDrawnOnceThoughTheRepositoriesChangeMeanwhile(t *testing.T) {
	bare := map[string]string{"main.go": "package main"}
	for name, c := range map[string]struct {
		meanwhile func(k *kit, one, other string)
		// project has the drawing, and runs is how many there are once each project has its own.
		project string
		runs    int32
	}{
		"one more": {func(k *kit, _, other string) {
			k.do("POST", "/api/settings/repo", `{"source":"`+other+`","project":"shop"}`)
		}, "shop", 1},
		"the first dropped": {func(k *kit, one, other string) {
			k.do("POST", "/api/settings/repo", `{"source":"`+other+`","project":"shop"}`)
			k.do("POST", "/api/settings/repos/drop", `{"source":"`+one+`"}`)
		}, "shop", 1},
		"the first in a project of its own": {func(k *kit, one, other string) {
			k.do("POST", "/api/settings/repo", `{"source":"`+other+`","project":"shop"}`)
			k.do("POST", "/api/settings/repo", `{"source":"`+one+`","project":"hats"}`)
		}, "shop", 2},
		"another name, and one more": {func(k *kit, _, other string) {
			k.do("POST", "/api/settings/project", `{"name":"shop","rename":"store"}`)
			k.do("POST", "/api/settings/repo", `{"source":"`+other+`","project":"store"}`)
		}, "store", 1},
		"all of it in a new project": {func(k *kit, one, other string) {
			k.do("POST", "/api/settings/repo", `{"source":"`+one+`","project":"hats"}`)
			k.do("POST", "/api/settings/repo", `{"source":"`+other+`","project":"hats"}`)
		}, "hats", 1},
	} {
		t.Run(name, func(t *testing.T) {
			k := setup(t)
			k.pair()
			one, other := filepath.Join(t.TempDir(), "one"), filepath.Join(t.TempDir(), "other")
			commitFiles(t, one, bare)
			commitFiles(t, other, bare)
			// The other is not known to have no logo until it is in a project with the first.
			if err := k.s.Config.Update(func(c *config.Config) error {
				c.Repos, c.Projects = []config.Repo{{Source: one, Project: "shop"}, {Source: other, Project: "spare"}}, []config.Project{{Name: "spare", Logo: config.LogoLetter}}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			look := func() {
				waitFor(t, "kamar to look in the repositories", func() bool { _, all := k.s.foundLogo(k.s.Config.Get(), ""); return all })
			}
			look()
			ran := k.draws()
			draws, first := k.s.Drawer, []string{}
			k.s.Drawer = func(ctx context.Context, in factory.LogoAsk) ([]string, error) {
				out, err := draws(ctx, in)
				if ran.Load() == 1 {
					c.meanwhile(k, one, other)
					first = out
				}
				return out, err
			}
			for range 3 {
				look()
				k.s.drawMissing(t.Context())
			}
			got := k.logoWindow(c.project)
			if ran.Load() != c.runs || got.From != "drawn" || !slices.Equal(got.Drawn.Logos, []string{got.Logo}) {
				t.Fatalf("the agent ran %d times, not %d, and %s has %+v, of %v", ran.Load(), c.runs, c.project, got, k.logos())
			}
			if _, body := k.do("GET", "/api/logos/"+got.Logo, ""); !strings.Contains(first[0], body[strings.Index(body, "<circle"):strings.Index(body, "></circle>")]) {
				t.Errorf("%s has not the one that was being drawn: %s", c.project, body)
			}
		})
	}
}

func TestAProjectKeepsItsDrawingsWithoutItsFirstRepository(t *testing.T) {
	k := setup(t)
	k.pair()
	at := k.withRepos(map[string]map[string]string{"one": {"main.go": "package main"}, "other": {"main.go": "package main"}})
	for _, dir := range at {
		k.do("POST", "/api/settings/repo", `{"source":"`+dir+`","project":"shop"}`)
	}
	k.draws()
	k.do("POST", "/api/settings/logo/draw", `{"project":"shop","wish":"a hat"}`)
	waitFor(t, "the drawings", func() bool { return k.logoWindow("shop").Drawn.State == "ready" })
	was, first := k.logoWindow("shop").Drawn, k.s.Config.Get().ReposOf("shop")[0].Source
	k.do("POST", "/api/settings/repo", `{"source":"`+first+`","project":"hats"}`)
	if now := k.logoWindow("shop").Drawn; len(was.Logos) != 4 || !slices.Equal(now.Logos, was.Logos) || now.Wish != "a hat" {
		t.Errorf("without its first repository the window offers %+v, and before %+v", now, was)
	}
	if now := k.logoWindow("hats").Drawn; len(now.Logos) > 0 || now.Wish != "" {
		t.Errorf("the project that repository went to has the drawings of the other: %+v", now)
	}
}

func TestALogoDrawnStaysToBePicked(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withRepos(map[string]map[string]string{"shop": {"README.md": "# Shop"}})
	waitFor(t, "kamar to look in the repository", func() bool { _, all := k.s.foundLogo(k.s.Config.Get(), "shop"); return all })
	k.draws()
	k.s.drawMissing(t.Context())
	alone := k.logos()["shop"]
	if got := k.logoWindow("shop").Drawn.Logos; alone == "" || !slices.Equal(got, []string{alone}) {
		t.Fatalf("the one drawn alone is %q, and the window offers %v", alone, got)
	}
	k.do("POST", "/api/settings/logo/draw", `{"project":"shop"}`)
	waitFor(t, "the drawings", func() bool { d := k.logoWindow("shop").Drawn; return d.State == "ready" && len(d.Logos) > 1 })
	if code, body := k.do("POST", "/api/settings/logo", `{"project":"shop","pick":"letter"}`); code != http.StatusOK {
		t.Fatalf("picking the letter = %d %s", code, body)
	}
	if got := k.logoWindow("shop").Drawn.Logos; len(got) != 5 || got[4] != alone {
		t.Errorf("after four more, and the letter, the window offers %v, without %s", got, alone)
	}
}

func TestWhenTheAgentCannotDrawTheLetterStays(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withRepos(map[string]map[string]string{"shop": {"main.go": "package main"}})
	waitFor(t, "kamar to look in the repository", func() bool { _, all := k.s.foundLogo(k.s.Config.Get(), "shop"); return all })
	ran, failure := 0, error(agent.ErrSignedOut)
	k.s.Drawer = func(context.Context, factory.LogoAsk) ([]string, error) { ran++; return nil, failure }
	if wait := k.s.drawMissing(t.Context()); wait == 0 || ran != 1 {
		t.Errorf("signed out, the agent ran %d times, and is left for %v", ran, wait)
	}
	failure = errors.New("it broke")
	k.s.drawMissing(t.Context())
	k.s.drawMissing(t.Context())
	if ran != 2 || k.logos()["shop"] != "" {
		t.Errorf("the agent ran %d times, and the logo is %q", ran, k.logos()["shop"])
	}
}

func TestTheUserPicksTheLogoOfAProject(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withRepos(map[string]map[string]string{"shop": {"icon.svg": aLogo}, "bare": {"main.go": "package main"}})
	waitFor(t, "the logo of its repository", func() bool { return k.logos()["shop"] != "" })
	ran := k.draws()
	pick := func(project, what string) (int, string) {
		return k.do("POST", "/api/settings/logo", `{"project":"`+project+`","pick":"`+what+`"}`)
	}
	send := func(data []byte) (int, string) {
		return k.do("POST", "/api/settings/logo", `{"project":"shop","data":"`+base64.StdEncoding.EncodeToString(data)+`"}`)
	}

	mine := strings.Replace(aLogo, "#0a7", "#70a", 1)
	if code, body := send([]byte(mine)); code != http.StatusOK || !strings.HasPrefix(k.logos()["shop"], "mine-") {
		t.Fatalf("uploading = %d %s, and the logo is %q", code, body, k.logos()["shop"])
	}
	for name, c := range map[string]struct {
		data []byte
		code string
	}{"text": {[]byte("hello"), "logo_type"}, "too big": {append([]byte(mine), make([]byte, 1<<20)...), "logo_big"}, "far too big": {make([]byte, 5<<20), "logo_big"}} {
		if code, body := send(c.data); code != http.StatusBadRequest || !strings.Contains(body, `"code":"`+c.code+`"`) {
			t.Errorf("uploading what is %s = %d %s", name, code, body)
		}
	}

	draw := func(wish string) logoView {
		t.Helper()
		if code, body := k.do("POST", "/api/settings/logo/draw", `{"project":"shop","wish":"`+wish+`"}`); code != http.StatusAccepted {
			t.Fatalf("drawing = %d %s", code, body)
		}
		waitFor(t, "the drawings", func() bool { return k.logoWindow("shop").Drawn.State == "ready" })
		return k.logoWindow("shop")
	}
	one := draw("a hat")
	two := draw("")
	if len(one.Drawn.Logos) != 4 || len(two.Drawn.Logos) != 4 || one.Drawn.Wish != "a hat" || ran.Load() != 2 {
		t.Fatalf("the drawings are %+v and then %+v, in %d runs", one.Drawn, two.Drawn, ran.Load())
	}
	for _, id := range two.Drawn.Logos {
		if slices.Contains(one.Drawn.Logos, id) {
			t.Errorf("%s was there before drawing again", id)
		}
	}
	if two.From != "mine" {
		t.Errorf("drawing changed the logo to one of %s", two.From)
	}
	for _, c := range []struct{ pick, from string }{{two.Drawn.Logos[2], "drawn"}, {"repo", "repo"}, {"letter", "letter"}} {
		if code, body := pick("shop", c.pick); code != http.StatusOK || k.logoWindow("shop").From != c.from {
			t.Errorf("picking %s = %d %s, and it is that of %s", c.pick, code, body, k.logoWindow("shop").From)
		}
	}
	if got := k.logos()["shop"]; got != "" {
		t.Errorf("with the letter it has the logo %q", got)
	}
	for what, code := range map[string]string{"repo": "logo_none", "../../kamar.yaml": "logo_gone"} {
		if status, body := pick("bare", what); status != http.StatusBadRequest || !strings.Contains(body, code) {
			t.Errorf("picking %s = %d %s", what, status, body)
		}
	}
	if status, body := pick("nothing", "letter"); status != http.StatusBadRequest || !strings.Contains(body, "project_gone") {
		t.Errorf("a project that is not there = %d %s", status, body)
	}

	k.full()
	if status, body := k.do("POST", "/api/settings/logo/draw", `{"project":"shop"}`); status != http.StatusBadRequest || !strings.Contains(body, "logo_held") || ran.Load() != 2 {
		t.Errorf("drawing with no room in the plan = %d %s, in %d runs", status, body, ran.Load())
	}
	if !k.logoWindow("shop").Held {
		t.Error("the window does not say the plan has no room")
	}
}

func TestADrawingThatFailsKeepsTheOnesOfBefore(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withRepos(map[string]map[string]string{"shop": {"main.go": "package main"}})
	k.draws()
	draw := func(state string) drawnLogos {
		k.do("POST", "/api/settings/logo/draw", `{"project":"shop"}`)
		waitFor(t, "the drawing to be "+state, func() bool { return k.logoWindow("shop").Drawn.State == state })
		return k.logoWindow("shop").Drawn
	}
	was := draw("ready")
	k.s.Drawer = func(context.Context, factory.LogoAsk) ([]string, error) { return nil, factory.ErrPlanSpent }
	if now := draw("failed"); now.Why != "plan" || !slices.Equal(now.Logos, was.Logos) {
		t.Errorf("after it failed the drawings are %+v", now)
	}
}

func TestALogoFollowsTheNameOfItsProject(t *testing.T) {
	k := setup(t)
	k.pair()
	k.withRepos(map[string]map[string]string{"shop": {"main.go": "package main"}, "blog": {"main.go": "package main"}})
	send := `{"project":"shop","data":"` + base64.StdEncoding.EncodeToString([]byte(aLogo)) + `"}`
	if code, body := k.do("POST", "/api/settings/logo", send); code != http.StatusOK {
		t.Fatalf("uploading = %d %s", code, body)
	}
	logo := k.logos()["shop"]
	change := func(body string) {
		t.Helper()
		if code, out := k.do("POST", "/api/settings/project", body); code != http.StatusOK {
			t.Fatalf("%s = %d %s", body, code, out)
		}
	}
	change(`{"name":"shop","rename":"store"}`)
	if got := k.logos()["store"]; got != logo || logo == "" {
		t.Errorf("renamed, its logo goes from %q to %q", logo, got)
	}
	// Who signs in it comes and goes, and its logo stays.
	change(`{"name":"store","author":"Ann <ann@example.com>"}`)
	change(`{"name":"store","author":""}`)
	if got := k.logos()["store"]; got != logo {
		t.Errorf("without who signs its logo is %q", got)
	}
	change(`{"name":"blog","rename":"shop"}`)
	if got := k.logos()["shop"]; got != "" {
		t.Errorf("another project with the name of before has its logo, %q", got)
	}
}

func TestALogoNeedsAPairedDevice(t *testing.T) {
	k := setup(t)
	w := httptest.NewRecorder()
	k.s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/logos/mine-0000000000000000-none.svg", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("a logo for a stranger = %d", w.Code)
	}
}
