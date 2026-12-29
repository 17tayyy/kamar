package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

func (k brainKit) vault(query string) brainVault {
	k.t.Helper()
	code, body := k.do("GET", "/api/brain/vault"+query, "")
	var v brainVault
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the vault%s = %d %s", query, code, body)
	}
	return v
}

func (v brainVault) said() string {
	var out []string
	for _, n := range v.Items {
		out = append(out, fmt.Sprintf("%s%v", n.Path[strings.LastIndexByte(n.Path, '/')+1:len(n.Path)-3], n.In))
	}
	return strings.Join(out, " ")
}

func TestTheVaultHasEveryNoteItsFoldersAndItsLinks(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	k.note("projects/backend/ties.md", "decision", "See [[limit]], [[cents]] and [[limit]] again, and [[dusty]].", "", 2)
	k.note("projects/frontend/back.md", "pitfall", "See [[ties]].", "", 8)
	if err := k.s.Store.SetNoteNames([]store.NoteName{{Path: "projects/backend/limit.md", Name: "Rows an hour", Seq: 1, Sha: "x"}}); err != nil {
		t.Fatal(err)
	}
	v := k.vault("")
	if got := (brainView{Cards: v.Cards}).cards(); !v.Vault || got != (k.brain("")).cards() {
		t.Fatalf("the folders are %s", got)
	}
	// The latest first; the archived one and the one that is only of its computer are not there.
	if got := v.said(); !strings.HasPrefix(got, "limit[1] ") || strings.Contains(got, "dusty") || strings.Contains(got, "home") || len(v.Items) != v.Notes || v.Notes != 11 {
		t.Fatalf("the notes are %d: %s", v.Notes, got)
	}
	if v.Items[0].Short != "Rows an hour" || v.Items[1].Short != "" || v.Items[1].Title == "" {
		t.Fatalf("the names are %+v", v.Items[:2])
	}
	var ties []string
	for _, l := range v.Links {
		names := []string{v.Items[l[0]].Path, v.Items[l[1]].Path}
		slices.Sort(names)
		ties = append(ties, strings.Join(names, " "))
	}
	slices.Sort(ties)
	if got := strings.Join(ties, ", "); got != "projects/backend/cents.md projects/backend/ties.md, projects/backend/limit.md projects/backend/ties.md, projects/backend/ties.md projects/frontend/back.md" {
		t.Fatalf("the links are %s", got)
	}
	shop := k.vault("?project=Shop")
	if len(shop.Cards) != 1 || shop.Cards[0].Project != "Shop" || shop.Notes != shop.Cards[0].Notes || len(shop.Links) != 3 {
		t.Fatalf("the vault of a project is %+v", shop)
	}
	if code, _ := k.do("GET", "/api/brain/vault?project=none", ""); code != http.StatusBadRequest {
		t.Fatalf("a project that is not there answers %d", code)
	}
}

func TestANoteOfSeveralProjectsIsInTheFolderOfEach(t *testing.T) {
	k := setupBrain(t)
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Repos[1].Project = "Web"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	k.file("remotes.yaml", "acme/api: {project: backend}\nacme/web: {project: backend}\n", "laptop", "push", historyNow)
	k.note("projects/backend/both.md", "pitfall", "Of the two.", "", 0)
	v := k.vault("")
	if len(v.Items) != 1 || len(v.Items[0].In) != 2 || len(v.Cards) != 2 || v.Notes != 1 {
		t.Fatalf("the vault is %+v", v)
	}
}

func TestTheShortNameGoesWithTheNoteEverywhere(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	k.note("projects/backend/ties.md", "decision", "See [[limit]].", "", 2)
	if err := k.s.Store.SetNoteNames([]store.NoteName{{Path: "projects/backend/limit.md", Name: "Rows an hour", Seq: 1, Sha: "x"}}); err != nil {
		t.Fatal(err)
	}
	if v := k.brain("?q=hour"); len(v.Rows) == 0 || v.Rows[0].Short != "Rows an hour" || !slices.Contains(v.Matches, "projects/backend/limit.md") {
		t.Fatalf("the search has %+v", v)
	}
	if n := k.open("limit"); n.Short != "Rows an hour" || n.Title != "About limit" {
		t.Fatalf("the note is %q, %q", n.Short, n.Title)
	}
	if n := k.open("ties"); len(n.Around) == 0 || n.Around[0].Short != "Rows an hour" {
		t.Fatalf("around it there is %+v", n.Around)
	}
	// One that is gone has it for as long as kamar does.
	if _, err := (memory.Brain{Store: k.s.Store}).DeleteNote("laptop", "limit"); err != nil {
		t.Fatal(err)
	}
	gone := func() (g brainGone) {
		code, body := k.do("GET", "/api/brain/note?ref=limit", "")
		if err := json.Unmarshal([]byte(body), &g); code != http.StatusOK || err != nil || !g.Gone || g.Title != "About limit" {
			t.Fatalf("the note, gone = %d %s", code, body)
		}
		return g
	}
	if g := gone(); g.Short != "Rows an hour" {
		t.Fatalf("the note, gone, is %q", g.Short)
	}
	if err := k.s.Store.SetNoteNames(nil, "projects/backend/limit.md"); err != nil {
		t.Fatal(err)
	}
	if g := gone(); g.Short != "" {
		t.Fatalf("the note, gone and with no name, is %q", g.Short)
	}
	// Several types at once, as the page leaves some out.
	if got := k.brain("?q=cache&kind=pitfall,decision"); got.Notes != 2 || got.Kinds.Pitfall != 2 {
		t.Fatalf("two types have %+v", got)
	}
	if code, _ := k.do("GET", "/api/brain?kind=pitfall,none", ""); code != http.StatusBadRequest {
		t.Fatalf("a type that is not one answers %d", code)
	}
}
