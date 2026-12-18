package memory

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/note"
)

func TestRenamingANoteRewritesTheLinksToItAndUndoesAsOne(t *testing.T) {
	b := brain(t)
	p, err := b.Create("kamar", []byte(preferencia), "app")
	if err != nil {
		t.Fatal(err)
	}
	other := strings.NewReplacer("servidor-de-kamar", "despliegue", "El servidor de Kamar en su Proxmox", "Cómo se despliega",
		"La VM 110, detrás de Cloudflare Access.", "En [[servidor-de-kamar]], con `[[servidor-de-kamar]]` en código.").Replace(preferencia)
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
	if _, err := b.Create("kamar", []byte(preferencia), "app"); err != nil {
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
	p, _ := b.Create("kamar", []byte(preferencia+"\nSegundo párrafo.\n"), "app")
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
	if _, err := b.Create("kamar", []byte(preferencia), "app"); err != nil {
		t.Fatal(err)
	}
	keep := note.New("despliegue", "Cómo se despliega", note.Decision, "", "Cuerpo.\n")
	if _, _, err := b.CreateNote("app", "kamar", keep, Checks{}); err != nil {
		t.Fatal(err)
	}
	head := "# Kamar\n\nLos despliegues, con el OK del usuario.\n\n<!-- kamar writes the rest of this file from the notes, up to 6144 bytes; your own lines go above -->\n"
	if got, want := index(t, b, "kamar"), head+"## Core\n- servidor-de-kamar — El servidor de Kamar en su Proxmox\n"; !strings.HasPrefix(got, want) || !strings.Contains(got, "## Search\n1 more note:") {
		t.Errorf("index =\n%s\nwant it to start with\n%s", got, want)
	}
	if _, _, err := b.ArchiveNote("app", "servidor-de-kamar", false); err != nil {
		t.Fatal(err)
	}
	if got := index(t, b, "kamar"); !strings.HasPrefix(got, head+"## Search\n1 more note:") || strings.Contains(got, "servidor") {
		t.Errorf("index once archived =\n%s", got)
	}
	if n, err := b.Reindex("app", 3<<10); err != nil || n != 1 || !strings.Contains(index(t, b, "kamar"), "up to 3072 bytes") {
		t.Errorf("Reindex = %d, %v:\n%s", n, err, index(t, b, "kamar"))
	}
	if n, err := b.Reindex("app", 3<<10); err != nil || n != 0 {
		t.Errorf("a second Reindex = %d, %v", n, err)
	}
}

func TestEveryWayANoteIsCreatedPassesTheChecksOfTheLint(t *testing.T) {
	b := brain(t)
	if _, err := b.Create("kamar", []byte(servidor), "app"); err != nil {
		t.Fatal(err)
	}
	pitfall := func(name, description, tags, sources, body string) []byte {
		return []byte("---\nname: " + name + "\ndescription: " + description + "\nkind: pitfall\ntags: [" + tags + "]\n" + sources + "---\n\n" + body + "\n")
	}
	for _, c := range []struct {
		why  string
		note []byte
		kind error
		says string
	}{
		{"a pitfall without sources", pitfall("webhooks", "Stripe retries webhooks", "cloud", "", "Answer 200 at once."), ErrInvalid, "A pitfall needs `sources`"},
		{"a misspelled tag", pitfall("webhooks", "Stripe retries webhooks", "clouds", "sources: [file:kamar/pay.go]\n", "Answer 200 at once."), ErrInvalid, `"clouds" is a spelling of "cloud"`},
		{"a link to no note", pitfall("webhooks", "Stripe retries webhooks", "cloud", "sources: [file:kamar/pay.go]\n", "See [[pagos]]."), ErrInvalid, "[[pagos]] reaches no note"},
		{"the same subject", pitfall("servidor", "El servidor de Kamar en su Proxmox", "cloud", "sources: [file:kamar/x.go]\n", "La VM 110."), ErrSimilar, "servidor-de-kamar"},
		{"state", []byte("---\nname: pagos\ndescription: La migración de pagos\nkind: project\ntags: [cloud]\n---\n\nEstá en marcha y sin desplegar.\n"), ErrState, "(en marcha)"},
	} {
		_, err := b.Create("kamar", c.note, "app")
		if !errors.Is(err, c.kind) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: Create = %v", c.why, err)
		}
		_, _, err = b.CreateNote("app", "kamar", mustParse(t, c.note), Agent)
		if !errors.Is(err, c.kind) {
			t.Errorf("%s: CreateNote = %v", c.why, err)
		}
	}
	if _, err := b.Create("kamar", pitfall("webhooks", "Stripe retries webhooks", "cloud", "sources: [file:kamar/pay.go]\n", "Answer 200 at once."), "app"); err != nil {
		t.Errorf("a note that passes them all: %v", err)
	}
}

func mustParse(t *testing.T, data []byte) *note.Note {
	t.Helper()
	n, err := note.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAPushOfTheBrainIsCheckedAsTheBrainWillBe(t *testing.T) {
	b := brain(t)
	p, err := b.Create("kamar", []byte(servidor), "app")
	if err != nil {
		t.Fatal(err)
	}
	f, _ := b.Store.BrainFile(p)
	unsourced := strings.Replace(servidor, "sources: [file:kamar/x.go]\n", "", 1)
	linking := "---\nname: despliegue\ndescription: Cómo se despliega kamar\nkind: reference\ntags: [cloud]\nsources: [file:kamar/deploy.sh]\n---\n\nSegún [[backups]].\n"
	backups := "---\nname: backups\ndescription: Las copias de la base de datos\nkind: reference\ntags: [cloud]\nsources: [file:kamar/backup.sh]\n---\n\nCada noche.\n"
	refused, err := b.Refused([]Pushed{
		{Path: "projects/kamar/servidor-de-kamar.md", Content: []byte(strings.Replace(servidor, "detrás de", "tras", 1))},
		{Path: "projects/kamar/despliegue.md", Content: []byte(linking)},
		{Path: "projects/kamar/backups.md", Content: []byte(backups)},
		{Path: "projects/kamar/copia.md", Content: []byte(strings.Replace(unsourced, "servidor-de-kamar", "copia", 1))},
		{Path: "projects/kamar/vm.md", Content: []byte("---\nname: vm\ndescription: Los discos de la máquina virtual\nkind: reference\ntags: [clouds]\nsources: [file:kamar/disk.sh]\n---\n\nDos discos.\n")},
		{Path: "projects/kamar/red.md", Content: []byte("---\nname: red\ndescription: La red de la VM\nkind: reference\ntags: [clouds]\nsources: [file:kamar/net.sh]\n---\n\nUn puente.\n")},
		{Path: "projects/kamar/estado.md", Content: []byte("---\nname: estado\ndescription: Dónde estamos\nkind: project\ntags: [cloud]\n---\n\nLa release está sin desplegar.\n")},
		{Path: "projects/kamar/MEMORY.md", Content: []byte("- whatever\n")},
		{Path: "projects/kamar/archive/viejo.md", Content: []byte("---\nname: viejo\ndescription: x\nkind: pitfall\n---\n\nx\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(refused) != 4 || refused["projects/kamar/vm.md"] == nil || !errors.Is(refused["projects/kamar/copia.md"], ErrInvalid) || !errors.Is(refused["projects/kamar/estado.md"], ErrState) ||
		refused["projects/kamar/red.md"] == nil || !strings.Contains(refused["projects/kamar/red.md"].Error(), `"clouds" is a spelling of "cloud"`) {
		t.Errorf("refused = %v", refused)
	}
	moved, err := b.Refused([]Pushed{
		{Path: "projects/kamar/servidor-de-kamar.md", Removed: true},
		{Path: "me/servidor-de-kamar.md", Content: f.Content},
	})
	if err != nil || len(moved) != 0 {
		t.Errorf("a note moved to another shelf: %v, %v", moved, err)
	}
	if out, err := b.Refused([]Pushed{{Path: p, Content: []byte(unsourced)}}); err != nil || !errors.Is(out[p], ErrInvalid) {
		t.Errorf("an edit that takes the sources out of a reference: %v, %v", out, err)
	}
}

func TestAChangeUndoesAfterOthersOfItsShelf(t *testing.T) {
	b := brain(t)
	st := b.Store
	write := func(name, about string) string {
		t.Helper()
		p, err := b.Create("me", []byte("---\nname: "+name+"\ndescription: "+about+"\nkind: preference\nscope: global\n---\n\n"+about+".\n"), "reviewer")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := write("use-uv", "Run Python with uv")
	seq, _ := st.BrainLatest(first)
	second := write("short-answers", "Answer in a few words")

	vs, err := b.Changes(seq)
	if err != nil || !b.Latest(vs) {
		t.Fatalf("the first note cannot be undone once another is written: %v", err)
	}
	if _, err := b.Undo(seq, "PC"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BrainFile(first); err == nil {
		t.Error("the note is still there once undone")
	}
	if _, err := st.BrainFile(second); err != nil {
		t.Errorf("undoing it took the other note too: %v", err)
	}
	index, _ := st.BrainFile("me/MEMORY.md")
	if strings.Contains(string(index.Content), "use-uv") || !strings.Contains(string(index.Content), "short-answers") {
		t.Errorf("the index once undone:\n%s", index.Content)
	}
}
