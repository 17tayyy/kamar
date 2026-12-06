package memory

import (
	"path/filepath"
	"strings"
	"testing"

	wongmemory "github.com/17tayyy/wong/memory"

	"github.com/17tayyy/kamar/internal/store"
)

func brain(t *testing.T) Brain {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return Brain{Store: s}
}

const servidor = `---
name: servidor-de-kamar
description: El servidor de Kamar en su Proxmox
kind: reference
scope: project:kamar
tags: [cloud]
sources: [file:kamar/x.go]
---

La VM 110, detrás de Cloudflare Access.
`

// preferencia is servidor as a preference, which the index of its shelf lists in its core.
var preferencia = strings.Replace(servidor, "kind: reference", "kind: preference", 1)

func index(t *testing.T, b Brain, shelf string) string {
	t.Helper()
	folder, _ := wongmemory.Folder(shelf)
	f, err := b.Store.BrainFile(folder + "/" + Index)
	if err != nil {
		return ""
	}
	return string(f.Content)
}

func TestNotesKeepTheirShelfsIndexInStep(t *testing.T) {
	b := brain(t)
	p, err := b.Create("kamar", []byte(preferencia), "app")
	if err != nil || p != "projects/kamar/servidor-de-kamar.md" {
		t.Fatalf("Create = %q, %v", p, err)
	}
	if got := index(t, b, "kamar"); !strings.Contains(got, "-->\n## Core\n- servidor-de-kamar — El servidor de Kamar en su Proxmox\n") {
		t.Errorf("the index once the note was written: %q", got)
	}
	if _, err := b.Create("kamar", []byte(preferencia), "app"); err == nil {
		t.Error("a second note of the same name was written")
	}
	d, _ := b.Read(p)
	if d.Kind != "preference" || len(d.Tags) != 1 || !strings.Contains(d.Body, "VM 110") || len(d.Versions) != 1 {
		t.Errorf("the note as its page shows it: %+v", d)
	}
	edited := strings.Replace(preferencia, "en su Proxmox", "en su Proxmox, tras Access", 1)
	if _, err := b.Save(p, []byte(edited), "stale", "app"); err == nil {
		t.Error("an edit of a version that is not the note's went through")
	}
	if _, err := b.Save(p, []byte(edited), d.Sha, "app"); err != nil {
		t.Fatal(err)
	}
	if got := index(t, b, "kamar"); !strings.Contains(got, "— El servidor de Kamar en su Proxmox, tras Access") || strings.Count(got, "\n- ") != 1 {
		t.Errorf("the index once the description changed: %q", got)
	}
	if found, _ := b.Notes("", false, "detras de cloudflare"); len(found) != 1 {
		t.Errorf("a search without accents finds %d notes", len(found))
	}

	archived, err := b.Archive(p, true, "app")
	if err != nil || archived != "projects/kamar/archive/servidor-de-kamar.md" || index(t, b, "kamar") != "" {
		t.Fatalf("archiving: %q %v, index %q", archived, err, index(t, b, "kamar"))
	}
	shelves, _ := b.Shelves()
	if len(shelves) != 2 || shelves[1].ID != "kamar" || shelves[1].Archived != 1 || shelves[1].Notes != 0 {
		t.Errorf("shelves: %+v", shelves)
	}
	if back, err := b.Archive(archived, false, "app"); err != nil || back != p || !strings.Contains(index(t, b, "kamar"), "- servidor-de-kamar — ") {
		t.Fatalf("bringing it back: %q %v", back, err)
	}
	if err := b.Remove(p, "app"); err != nil || index(t, b, "kamar") != "" {
		t.Fatalf("removing it: %v, index %q", err, index(t, b, "kamar"))
	}
	versions, _ := b.Store.BrainVersions(p, 10)
	var written int64
	for _, v := range versions {
		if strings.HasPrefix(v.Op, "edit:") {
			written = v.Seq
		}
	}
	if _, err := b.Restore(written, "app"); err != nil {
		t.Fatal(err)
	}
	if d, err := b.Read(p); err != nil || !strings.Contains(d.Description, "tras Access") || !strings.Contains(index(t, b, "kamar"), "tras Access") {
		t.Errorf("restoring the edited version: %+v %v", d, err)
	}
}

func TestTheBrainRefusesSecretsAndBrokenNotes(t *testing.T) {
	b := brain(t)
	leak := strings.Replace(servidor, "La VM 110", "La clave es ghp_"+strings.Repeat("aB3dE5fG7h", 4)[:36], 1)
	if _, err := b.Create("kamar", []byte(leak), "app"); err == nil || !strings.Contains(err.Error(), "secret") {
		t.Errorf("a note with a token: %v", err)
	}
	if _, err := b.Create("kamar", []byte("no frontmatter"), "app"); err == nil {
		t.Error("a note without frontmatter was written")
	}
	if _, err := b.Create("../etc", []byte(servidor), "app"); err == nil {
		t.Error("a note was written outside the brain's shelves")
	}
}

func TestNotesFindANoteByItsFileName(t *testing.T) {
	b := brain(t)
	content := "---\nname: La VM\ndescription: Where it runs\nkind: reference\nscope: project:kamar\n---\n\nBody.\n"
	if _, err := b.Store.PutBrain("projects/kamar/servidor-de-produccion.md", []byte(content), "", "pc", "push"); err != nil {
		t.Fatal(err)
	}
	if found, _ := b.Notes("kamar", false, "servidor"); len(found) != 1 || found[0].Path != "projects/kamar/servidor-de-produccion.md" {
		t.Errorf("the search by the file's name found %+v", found)
	}
}

func TestTypedFindsWhatIsBeingTyped(t *testing.T) {
	b := brain(t)
	put := func(name, description string) {
		t.Helper()
		content := "---\nname: " + name + "\ndescription: " + description + "\nkind: pitfall\nscope: project:kamar\n---\n\nBody.\n"
		if _, err := b.Store.PutBrain("projects/kamar/"+name+".md", []byte(content), "", "pc", "push"); err != nil {
			t.Fatal(err)
		}
	}
	put("webhook-de-pagos", "El webhook de pagos responde 401")
	put("migraciones", "La migración va a mano")
	put("deploy-steps", "How a deployment goes out")
	put("hooks", "The hooks of the session")
	for query, want := range map[string]string{
		"hook":   "projects/kamar/hooks.md projects/kamar/webhook-de-pagos.md",
		"mig":    "projects/kamar/migraciones.md",
		"deploy": "projects/kamar/deploy-steps.md",
		"zebra":  "",
	} {
		found, err := b.Typed("kamar", false, query)
		var got []string
		for _, n := range found {
			got = append(got, n.Path)
		}
		if err != nil || strings.Join(got, " ") != want {
			t.Errorf("Typed(%q) = %v, %v; want %s", query, got, err, want)
		}
	}
}
