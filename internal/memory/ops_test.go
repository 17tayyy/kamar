package memory

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/memory/note"
)

func TestRenamingANoteRewritesTheLinksToItAndUndoesAsOne(t *testing.T) {
	b := brain(t)
	p, err := b.Create("kamar", []byte(servidor), "app")
	if err != nil {
		t.Fatal(err)
	}
	other := strings.NewReplacer("servidor-de-kamar", "despliegue", "El servidor de Kamar en su Proxmox", "Cómo se despliega",
		"La VM 110, detrás de Cloudflare Access.", "En [[servidor-de-kamar]], con `[[servidor-de-kamar]]` en código.").Replace(servidor)
	q, err := b.Create("kamar", []byte(other), "app")
	if err != nil {
		t.Fatal(err)
	}
	target, op, err := b.RenameNote("app", "servidor-de-kamar", "servidor")
	if err != nil || target != "projects/kamar/servidor.md" || !strings.HasPrefix(op, "rename:") {
		t.Fatalf("RenameNote = %q, %q, %v", target, op, err)
	}
	f, _ := b.Store.BrainFile(q)
	if !strings.Contains(string(f.Content), "En [[servidor]], con `[[servidor-de-kamar]]`") {
		t.Errorf("the link to the renamed note: %s", f.Content)
	}
	if got := index(t, b, "kamar"); !strings.Contains(got, "\n- servidor — ") || strings.Contains(got, "servidor-de-kamar") {
		t.Errorf("the index once renamed: %q", got)
	}
	vs, _ := b.Store.BrainOp(op)
	if len(vs) != 4 {
		t.Errorf("the rename wrote %d files, not the new note, the old one, the index and the note that links to it", len(vs))
	}
	if _, err := b.Undo(vs[0].Seq, "app"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Store.BrainFile(p); err != nil {
		t.Error("undoing the rename did not bring the old note back")
	}
	if _, err := b.Store.BrainFile(target); err == nil {
		t.Error("undoing the rename left the renamed note")
	}
	if f, _ := b.Store.BrainFile(q); !strings.Contains(string(f.Content), "En [[servidor-de-kamar]]") {
		t.Errorf("undoing the rename left the link: %s", f.Content)
	}
	if _, err := b.Undo(vs[0].Seq, "app"); !errors.Is(err, ErrNotLatest) {
		t.Errorf("undoing a change a later one replaced = %v", err)
	}
}

func TestMovingAndVerifyingANote(t *testing.T) {
	b := brain(t)
	if _, err := b.Create("kamar", []byte(servidor), "app"); err != nil {
		t.Fatal(err)
	}
	target, _, err := b.MoveNote("app", "servidor-de-kamar", "me")
	if err != nil || target != "me/servidor-de-kamar.md" || index(t, b, "kamar") != "" || !strings.Contains(index(t, b, "me"), "- servidor-de-kamar — ") {
		t.Fatalf("MoveNote = %q, %v; indexes %q and %q", target, err, index(t, b, "kamar"), index(t, b, "me"))
	}
	f, _ := b.Store.BrainFile(target)
	if n, _ := note.Parse(f.Content); n.Scope != "global" {
		t.Errorf("the moved note's scope is %q", n.Scope)
	}
	if _, err := b.VerifyNote("app", target, []string{"file:kamar/x.go"}, []string{"x.go: deleted"}, time.Now()); err == nil {
		t.Error("a note with findings open was verified")
	}
	if _, err := b.VerifyNote("app", target, []string{"not a source"}, nil, time.Now()); err == nil {
		t.Error("a source kamar does not understand was taken")
	}
	day := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	if _, err := b.VerifyNote("app", target, []string{"file:kamar/x.go"}, nil, day); err != nil {
		t.Fatal(err)
	}
	f, _ = b.Store.BrainFile(target)
	if n, _ := note.Parse(f.Content); n.Verified.Format(time.DateOnly) != "2026-11-17" || n.Sources[0] != "file:kamar/x.go" {
		t.Errorf("the verified note: %s", f.Content)
	}
}

func TestEditingInPlace(t *testing.T) {
	b := brain(t)
	p, _ := b.Create("kamar", []byte(servidor+"\nSegundo párrafo.\n"), "app")
	f, _ := b.Store.BrainFile(p)
	sha, err := b.SetBody("app", p, f.Sha, 3, 4, "Otro segundo párrafo.")
	if err != nil {
		t.Fatal(err)
	}
	f, _ = b.Store.BrainFile(p)
	if f.Sha != sha || !strings.Contains(string(f.Content), "Otro segundo párrafo.") || strings.Contains(string(f.Content), "\nSegundo") {
		t.Errorf("the edited block: %s", f.Content)
	}
	if _, err := b.SetBody("app", p, "old", 3, 4, "x"); !errors.Is(err, ErrChanged) {
		t.Errorf("an edit over a version that is not the note's = %v", err)
	}
	if _, err := b.SetDescription("app", p, f.Sha, "  Otra   descripción "); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(index(t, b, "kamar"), "— Otra descripción") {
		t.Errorf("the index once described: %q", index(t, b, "kamar"))
	}
	n := note.New("Una nota", "Para probar", note.Decision, "", "Cuerpo.\n")
	n.Tags = []string{"clouds"}
	if _, _, err := b.CreateNote("app", "kamar", n, Agent); err == nil || !strings.Contains(err.Error(), "cloud") {
		t.Errorf("an agent's new spelling of a tag in use = %v", err)
	}
}

func TestArchivingANoteTakesItOutOfTheIndexKamarWrites(t *testing.T) {
	b := brain(t)
	if _, err := b.Store.PutBrain("projects/kamar/MEMORY.md", []byte("# Kamar\n\nLos despliegues, con el OK del usuario.\n\n- [servidor](servidor-de-kamar.md) — a mano\n"), "", "app", "edit"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Create("kamar", []byte(servidor), "app"); err != nil {
		t.Fatal(err)
	}
	keep := note.New("despliegue", "Cómo se despliega", note.Decision, "", "Cuerpo.\n")
	if _, _, err := b.CreateNote("app", "kamar", keep, Checks{}); err != nil {
		t.Fatal(err)
	}
	head := "# Kamar\n\nLos despliegues, con el OK del usuario.\n\n<!-- kamar writes the rest of this file from the notes, up to 6144 bytes; your own lines go above -->\n"
	if got, want := index(t, b, "kamar"), head+"## Decisions\n- despliegue — Cómo se despliega\n## References\n- servidor-de-kamar — El servidor de Kamar en su Proxmox\n"; got != want {
		t.Errorf("index =\n%s\nwant\n%s", got, want)
	}
	if _, _, err := b.ArchiveNote("app", "servidor-de-kamar", false); err != nil {
		t.Fatal(err)
	}
	if got, want := index(t, b, "kamar"), head+"## Decisions\n- despliegue — Cómo se despliega\n"; got != want {
		t.Errorf("index once archived =\n%s\nwant\n%s", got, want)
	}
	if n, err := b.Reindex("app", 3<<10); err != nil || n != 1 || !strings.Contains(index(t, b, "kamar"), "up to 3072 bytes") {
		t.Errorf("Reindex = %d, %v:\n%s", n, err, index(t, b, "kamar"))
	}
	if n, err := b.Reindex("app", 3<<10); err != nil || n != 0 {
		t.Errorf("a second Reindex = %d, %v", n, err)
	}
}
