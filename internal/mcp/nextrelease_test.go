package mcp

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/upgrade"
)

const deployBody = `Rellena los precios.

**Notas de soporte:**
Nada que cambiar.

**Por qué**
Faltaban.

## Qué cambia
Rellena los precios.

<!-- Rellena esto antes de pedir revisión -->
## Probado en staging
Abrí el panel en PRE y cargan.

### Detalle
Con el usuario demo.

## Pasos al desplegar
` + "```sh\n# no es un título\npython backend/scripts/fill.py\n```" + `

**En PRO**
Después del despliegue.

## Revisión
Bien.
`

// nextWorld is a repository released as v1.0.0 with #1, then #2, #3 and #4 merged into main after it, #5 merged into
// another branch, and a note of its project's left for the release.
func nextWorld(t *testing.T, rel config.Release) *Server {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	now := time.Now().UTC().Truncate(time.Second)
	ago := func(h int) *time.Time { at := now.Add(-time.Duration(h) * time.Hour); return &at }
	for _, p := range []store.Pull{
		{Pull: github.Pull{Number: 1, Title: "One", Base: "main", Merged: ago(10)}},
		{Pull: github.Pull{Number: 2, Title: "Prices", Author: "ann", Base: "main", Merged: ago(3), Body: deployBody},
			Files: []github.File{{Path: "backend/scripts/fill.py", Status: "added"}, {Path: "backend/scripts/old.py", Status: "removed"}, {Path: "backend/app.py"}}},
		{Pull: github.Pull{Number: 3, Title: "Pager", Base: "main", Merged: ago(2)}, Files: []github.File{{Path: "backend/scripts/sub/x.sql"}}},
		{Pull: github.Pull{Number: 4, Title: "Open", Base: "main", State: "open"}},
		{Pull: github.Pull{Number: 5, Title: "Elsewhere", Base: "feature", Merged: ago(1)}},
	} {
		p.Repo = "acme/api"
		if err := s.SavePull(p); err != nil {
			t.Fatal(err)
		}
	}
	brief, _ := json.Marshal(factory.Brief{Summary: "Fills the prices.", SHA: "h2", Risks: []factory.BriefRisk{{Level: "high", What: "wrong prices"}}})
	s.SetBrief("acme/api", 2, "h2", brief)
	s.SaveRelease(store.Release{Repo: "acme/api", Name: "v1.0.0", SHA: "m1", At: now.Add(-9 * time.Hour), Pulls: []int{1}})
	note := "---\nname: precios-pre\ndescription: Correr el script de precios en PRO\nkind: project\npending: release\n---\nCorrerlo.\n"
	if _, err := s.PutBrain("projects/api/precios-pre.md", []byte(note), "", "test", "test"); err != nil {
		t.Fatal(err)
	}
	done := "---\nname: hecho\ndescription: Nada pendiente\nkind: project\n---\nYa.\n"
	s.PutBrain("projects/api/hecho.md", []byte(done), "", "test", "test")
	cfg := config.Config{Repos: []config.Repo{{Source: src, Base: "main", Release: rel}}}
	return &Server{Store: s, Config: config.Fixed(cfg), Version: "test"}
}

var customRelease = config.Release{Sections: []string{"Probado en staging", "Notas de soporte", "pasos al desplegar"}, Files: []string{"backend/scripts/**"}}

func numbers(v nextReleaseView) []int {
	var out []int
	for _, p := range v.Pulls {
		out = append(out, p.Number)
	}
	return out
}

func TestTheNextReleaseCarriesWhatMergedSinceTheLatestTag(t *testing.T) {
	s := nextWorld(t, config.Release{})
	var v nextReleaseView
	asOK(t, s, "", "get_next_release", `{}`, &v)
	if v.Repo != "acme/api" || v.After != "v1.0.0" || v.Branch != "main" || !reflect.DeepEqual(numbers(v), []int{3, 2}) || v.OnMerge || v.Running != nil {
		t.Fatalf("next release = %+v", v)
	}
	if p := v.Pulls[1]; p.Summary != "Fills the prices." || len(p.Risks) != 1 || len(p.Sections) != 0 || len(p.Files) != 0 {
		t.Errorf("without settings #2 = %+v", p)
	}
	if len(v.Notes) != 1 || v.Notes[0].Name != "precios-pre" || len(v.Checklist) != 1 || v.Left != 1 || v.Holder != nil {
		t.Errorf("notes = %+v, checklist = %+v", v.Notes, v.Checklist)
	}
}

func TestNextPullsWithoutAnyReleaseOrBranch(t *testing.T) {
	now := time.Now()
	pulls := []store.Pull{
		{Pull: github.Pull{Number: 1, Base: "main", Merged: &now}},
		{Pull: github.Pull{Number: 2, Base: "dev", Merged: &now}},
		{Pull: github.Pull{Number: 3, Base: "main", State: "open"}},
	}
	if got := NextPulls(pulls, nil, ""); len(got) != 2 {
		t.Errorf("any branch = %+v", got)
	}
	if got := NextPulls(pulls, nil, "main"); len(got) != 1 || got[0].Pull.Number != 1 {
		t.Errorf("main = %+v", got)
	}
}

func TestTheSectionsAndFilesTheSettingsAskFor(t *testing.T) {
	s := nextWorld(t, customRelease)
	var v nextReleaseView
	asOK(t, s, "", "get_next_release", `{"repo":"api"}`, &v)
	two := v.Pulls[1]
	var headings []string
	for _, sec := range two.Sections {
		headings = append(headings, sec.Heading)
	}
	if !reflect.DeepEqual(headings, []string{"Probado en staging", "Notas de soporte", "Pasos al desplegar"}) {
		t.Fatalf("sections = %+v", two.Sections)
	}
	if got := two.Sections[0].Text; got != "Abrí el panel en PRE y cargan.\n\n### Detalle\nCon el usuario demo." {
		t.Errorf("Probado en staging = %q", got)
	}
	if got := two.Sections[1].Text; got != "Nada que cambiar." {
		t.Errorf("Notas de soporte = %q", got)
	}
	if got := two.Sections[2].Text; !strings.Contains(got, "python backend/scripts/fill.py") || !strings.Contains(got, "En PRO") || strings.Contains(got, "Bien") {
		t.Errorf("Pasos al desplegar = %q", got)
	}
	if len(two.Files) != 1 || two.Files[0].Path != "backend/scripts/fill.py" || two.Files[0].Item != "file:2:backend/scripts/fill.py" {
		t.Errorf("files of #2 = %+v", two.Files)
	}
	if three := v.Pulls[0]; len(three.Files) != 1 || three.Files[0].Path != "backend/scripts/sub/x.sql" {
		t.Errorf("files of #3 = %+v", three.Files)
	}
	if len(v.Checklist) != 6 || v.Left != 6 || v.Checklist[0].Item != "file:3:backend/scripts/sub/x.sql" || v.Checklist[5].Item != "note:projects/api/precios-pre.md" {
		t.Errorf("checklist = %+v", v.Checklist)
	}
}

func TestGlobs(t *testing.T) {
	for _, c := range []struct {
		pattern, path string
		match         bool
	}{
		{"backend/scripts/**", "backend/scripts/a/b.py", true},
		{"backend/scripts/", "backend/scripts/b.py", true},
		{"backend/scripts/*", "backend/scripts/a/b.py", false},
		{"**/migrations/*.sql", "db/migrations/1.sql", true},
		{"**/migrations/*.sql", "migrations/1.sql", true},
		{"*.md", "docs/a.md", false},
	} {
		if got := glob(c.pattern).MatchString(c.path); got != c.match {
			t.Errorf("%s ~ %s = %v", c.pattern, c.path, got)
		}
	}
}

func TestTakingAHeldReleaseSaysWhoHoldsIt(t *testing.T) {
	s := nextWorld(t, customRelease)
	var took struct{ Holder holderView }
	asOK(t, s, "s-1", "take_release", `{"repo":"acme/api"}`, &took)
	if !took.Holder.You || took.Holder.By.Session != "s-1" || took.Holder.After != "v1.0.0" {
		t.Fatalf("take_release = %+v", took)
	}
	text, failed := as(t, s, "s-2", "take_release", `{}`)
	if !failed || !strings.Contains(text, "held by Claude Code session s-1 since ") {
		t.Fatalf("a second session took it: %s", text)
	}
	if text, failed := as(t, s, "s-2", "drop_release", `{}`); !failed || !strings.Contains(text, "s-1") {
		t.Errorf("a second session let go of it: %s", text)
	}
	if text, failed := as(t, s, "", "take_release", `{}`); !failed || !strings.Contains(text, "names no session") {
		t.Errorf("no session took it: %s", text)
	}

	var v nextReleaseView
	asOK(t, s, "s-2", "get_next_release", `{}`, &v)
	if v.Holder == nil || v.Holder.You || v.Holder.By.Session != "s-1" {
		t.Errorf("holder = %+v", v.Holder)
	}
	var st statusView
	asOK(t, s, "s-2", "status", `{}`, &st)
	if len(st.Held) != 1 || st.Held[0].Repo != "acme/api" || st.Held[0].Holder.By.Session != "s-1" {
		t.Errorf("status = %+v", st.Held)
	}
	var rels []releaseView
	asOK(t, s, "s-2", "list_releases", `{}`, &rels)
	if len(rels) != 1 || rels[0].NextHolder == nil || rels[0].NextHolder.By.Session != "s-1" {
		t.Errorf("list_releases = %+v", rels)
	}

	if _, err := s.Call(AsUser(t.Context(), "phone"), "take_release", json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "s-1") {
		t.Errorf("the user took a release a session holds: %v", err)
	}
	var dropped struct {
		LetGo bool `json:"let_go"`
	}
	asOK(t, s, "s-1", "drop_release", `{}`, &dropped)
	if !dropped.LetGo {
		t.Error("the holder could not let go of it")
	}
	asOK(t, s, "s-2", "take_release", `{}`, nil)
}

func TestANewTagLetsTheReleaseGo(t *testing.T) {
	s := nextWorld(t, customRelease)
	asOK(t, s, "s-1", "take_release", `{}`, nil)
	asOK(t, s, "s-1", "check_release_item", `{"item":"file:2:backend/scripts/fill.py"}`, nil)
	s.Store.SaveRelease(store.Release{Repo: "acme/api", Name: "v1.1.0", SHA: "m3", At: time.Now(), Pulls: []int{2, 3}})

	var v nextReleaseView
	asOK(t, s, "s-2", "get_next_release", `{}`, &v)
	if v.Holder != nil || v.After != "v1.1.0" || len(v.Pulls) != 0 || len(v.Checklist) != 1 || v.Checklist[0].Done != nil {
		t.Fatalf("after the tag = %+v", v)
	}
	asOK(t, s, "s-2", "take_release", `{}`, nil)
}

func TestCheckingAnItemKeepsWhoAndWhen(t *testing.T) {
	s := nextWorld(t, customRelease)
	before := time.Now().Add(-time.Second)
	asOK(t, s, "s-1", "take_release", `{}`, nil)
	asOK(t, s, "s-1", "check_release_item", `{"item":"section:2:pasos al desplegar"}`, nil)
	if _, err := s.Call(AsUser(t.Context(), "phone"), "check_release_item", json.RawMessage(`{"item":"note:projects/api/precios-pre.md"}`)); err != nil {
		t.Fatal(err)
	}
	var v nextReleaseView
	asOK(t, s, "s-1", "get_next_release", `{}`, &v)
	steps := v.Pulls[1].Sections[2].Done
	if steps == nil || steps.By.Session != "s-1" || steps.At.Before(before) {
		t.Errorf("steps = %+v", steps)
	}
	if n := v.Notes[0].Done; n == nil || !n.By.User || n.By.Machine != "phone" || n.At.Before(before) {
		t.Errorf("note = %+v", n)
	}
	if v.Left != 4 {
		t.Errorf("left = %d", v.Left)
	}
	asOK(t, s, "s-1", "check_release_item", `{"item":"section:2:pasos al desplegar","done":false}`, nil)
	v = nextReleaseView{}
	asOK(t, s, "s-1", "get_next_release", `{}`, &v)
	if v.Pulls[1].Sections[2].Done != nil || v.Left != 5 {
		t.Errorf("unchecked = %+v", v.Pulls[1].Sections[2])
	}
	if text, failed := as(t, s, "s-1", "check_release_item", `{"item":"file:9:x"}`); !failed || !strings.Contains(text, "no item") {
		t.Errorf("an unknown item: %s", text)
	}
}

func TestOnlyWhoHoldsTheReleaseChecksItsItems(t *testing.T) {
	s := nextWorld(t, customRelease)
	item := `{"item":"file:2:backend/scripts/fill.py"}`
	if text, failed := as(t, s, "s-2", "check_release_item", item); !failed || !strings.Contains(text, "take it with take_release") {
		t.Errorf("a session checked a release nobody holds: %s", text)
	}
	asOK(t, s, "s-1", "take_release", `{}`, nil)
	if text, failed := as(t, s, "s-2", "check_release_item", item); !failed || !strings.Contains(text, "held by Claude Code session s-1 since ") {
		t.Errorf("another session checked a held release: %s", text)
	}
	if text, failed := as(t, s, "s-2", "check_release_item", `{"item":"file:2:backend/scripts/fill.py","done":false}`); !failed {
		t.Errorf("another session unchecked a held release: %s", text)
	}
	if checks, _ := s.Store.ReleaseChecks("acme/api"); len(checks) != 0 {
		t.Errorf("checks = %+v", checks)
	}
	if _, err := s.Call(AsUser(t.Context(), "phone"), "check_release_item", json.RawMessage(item)); err != nil {
		t.Errorf("the user could not check it: %v", err)
	}
}

func TestTheNextReleaseSaysTheIssueAreasAndCIOfWhatItCarries(t *testing.T) {
	s := nextWorld(t, config.Release{})
	task, err := s.Store.Add(store.Task{Source: src, Text: "Pager", Issue: "ENG-7"})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.Store.GetPull("acme/api", 3)
	p.TaskID = task.ID
	s.Store.SavePull(p)
	brief, _ := json.Marshal(factory.Brief{Summary: "Pages.", SHA: "h3", Check: []string{"Open the second page"},
		Changes: []factory.BriefChange{{Area: "backend"}, {Area: "panel"}, {Area: "backend"}}})
	s.Store.SetBrief("acme/api", 3, "h3", brief)
	since := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
	s.Store.SetBranchCI("acme/api", &store.BranchCI{Branch: "main", State: "failing", Workflow: "deploy", Since: since})

	var v nextReleaseView
	asOK(t, s, "", "get_next_release", `{}`, &v)
	three := v.Pulls[0]
	if three.Number != 3 || three.Issue != "ENG-7" || three.Task != task.ID || !reflect.DeepEqual(three.Areas, []string{"backend", "panel"}) ||
		!reflect.DeepEqual(three.Check, []string{"Open the second page"}) {
		t.Errorf("#3 = %+v", three)
	}
	if v.Pulls[1].Issue != "" {
		t.Errorf("#2 has no task, but an issue: %+v", v.Pulls[1])
	}
	if v.Deploys != "tag" || v.CI == nil || v.CI.State != "failing" || v.CI.Workflow != "deploy" || !v.CI.Since.Equal(since) {
		t.Errorf("deploys = %q, ci = %+v", v.Deploys, v.CI)
	}

	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: src, Base: "main", Release: config.Release{Branch: "main"}}}})
	asOK(t, s, "", "get_next_release", `{}`, &v)
	if v.Deploys != "merge" {
		t.Errorf("a repository released by its merges deploys by %q", v.Deploys)
	}
}

func TestARepositoryThatShipsOnMergeHasNoNextRelease(t *testing.T) {
	on := true
	s := nextWorld(t, config.Release{OnMerge: &on})
	green := time.Date(2026, 11, 25, 9, 30, 0, 0, time.UTC)
	s.Store.SetBranchCI("acme/api", &store.BranchCI{Branch: "main", State: "passing", Green: "0123456789abcdef", GreenAt: green})
	var v nextReleaseView
	asOK(t, s, "s-1", "get_next_release", `{}`, &v)
	if !v.OnMerge || v.Deploys != "merge" || len(v.Pulls) != 0 || len(v.Notes) != 0 || len(v.Checklist) != 0 || v.Left != 0 {
		t.Fatalf("next release = %+v", v)
	}
	if v.Running == nil || v.Running.From != "ci" || v.Running.Commit != "0123456789abcdef" || v.Running.Since == nil || !v.Running.Since.Equal(green) {
		t.Errorf("running = %+v", v.Running)
	}
	if !strings.Contains(v.Says, "ships on each merge into main") || !strings.Contains(v.Says, "runs 0123456, the newest commit of main whose CI passed since ") {
		t.Errorf("says %q", v.Says)
	}
	if text, failed := as(t, s, "s-1", "take_release", `{}`); !failed || !strings.Contains(text, "there is no release to prepare") {
		t.Errorf("take_release on a repository that ships on merge: %s", text)
	}
	if _, held, _ := s.Store.ReleaseHolder("acme/api"); held {
		t.Error("the release was taken")
	}
	var st statusView
	asOK(t, s, "s-1", "status", `{}`, &st)
	if len(st.Repos) != 1 || !st.Repos[0].OnMerge {
		t.Errorf("status repos = %+v", st.Repos)
	}
}

func TestKamarsRepositoryShipsOnMergeWithTheVersionItsUpdateInstalled(t *testing.T) {
	s := nextWorld(t, config.Release{})
	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: src, Base: "main"}}, Update: config.Update{On: true, Repo: "acme/api"}})
	installed := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	s.Version = "abc1234"
	s.Update = func() upgrade.Status {
		return upgrade.Status{Version: "abc1234", Installed: "abc1234", InstalledAt: &installed}
	}
	for name, version := range map[string]string{"workstation": "old7777", "Mac": "abc1234", "Quiet": ""} {
		d, _, err := s.Store.AddDevice(name)
		if err != nil {
			t.Fatal(err)
		}
		s.Store.SetMachine(d.ID, name, 1)
		s.Store.SetMachineVersion(d.ID, version)
	}
	var v nextReleaseView
	asOK(t, s, "s-1", "get_next_release", `{}`, &v)
	if !v.OnMerge || len(v.Pulls) != 0 {
		t.Fatalf("kamar's repository has a next release: %+v", v)
	}
	r := v.Running
	if r == nil || r.From != "update" || !r.Installed || r.Commit != "abc1234" || r.Since == nil || !r.Since.Equal(installed) {
		t.Fatalf("running = %+v", r)
	}
	if !reflect.DeepEqual(r.Workers, []workerVersion{{Machine: "workstation", Version: "old7777"}}) {
		t.Errorf("workers = %+v", r.Workers)
	}
	if !strings.Contains(v.Says, "kamar abc1234 runs since ") || !strings.Contains(v.Says, "workstation runs kamar old7777") {
		t.Errorf("says %q", v.Says)
	}

	started := installed.Add(time.Hour)
	s.Version, s.Started = "def5678", started
	v = nextReleaseView{}
	asOK(t, s, "s-1", "get_next_release", `{}`, &v)
	if r := v.Running; r == nil || r.Installed || r.Commit != "def5678" || !r.Since.Equal(started) || !strings.Contains(v.Says, "def5678 runs since ") ||
		!strings.Contains(v.Says, "when it started") {
		t.Errorf("a kamar its update did not install: %+v, says %q", r, v.Says)
	}
	s.Started = time.Time{}
	v = nextReleaseView{}
	asOK(t, s, "s-1", "get_next_release", `{}`, &v)
	if v.Running == nil || v.Running.Since != nil || !strings.Contains(v.Says, "kamar def5678 runs.") {
		t.Errorf("a kamar that does not know when it started: %+v, says %q", v.Running, v.Says)
	}

	s.Config = config.Fixed(config.Config{Repos: []config.Repo{{Source: src, Base: "main", Release: config.Release{OnMerge: new(false)}}},
		Update: config.Update{On: true, Repo: "acme/api"}})
	v = nextReleaseView{}
	asOK(t, s, "s-1", "get_next_release", `{}`, &v)
	if v.OnMerge || v.Running != nil || !reflect.DeepEqual(numbers(v), []int{3, 2}) {
		t.Errorf("with on_merge: false = %+v", v)
	}
}

func TestTheNextReleaseCarriesTheNotesOfASharedShelf(t *testing.T) {
	s := nextWorld(t, config.Release{})
	note := "---\nname: licences\ndescription: Check the licences of the fonts\nkind: project\npending: release\n---\nCheck them.\n"
	for p, content := range map[string]string{"projects/common/licences.md": note, "projects/other/more.md": strings.ReplaceAll(note, "licences", "more"),
		"remotes.yaml": "acme/api:\n  project: api\n  dir: api\n  also: [common]\n"} {
		if _, err := s.Store.PutBrain(p, []byte(content), "", "test", "test"); err != nil {
			t.Fatal(err)
		}
	}
	var v nextReleaseView
	asOK(t, s, "", "get_next_release", `{}`, &v)
	if len(v.Notes) != 2 || v.Notes[0].Name != "precios-pre" || v.Notes[1].Name != "licences" {
		t.Errorf("notes = %+v, want the project's and then the shared one", v.Notes)
	}
}
