package memory

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/shelfindex"

	"github.com/17tayyy/kamar/internal/store"
)

func livesBrain(t *testing.T) Brain {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return Brain{Store: s}
}

func noteOf(name, description, body string) []byte {
	return []byte("---\nname: " + name + "\ndescription: " + description + "\nkind: pitfall\n---\n\n" + body + "\n")
}

func (b Brain) lives(t *testing.T) *Lives {
	t.Helper()
	vs, err := b.NoteVersions(0)
	if err != nil {
		t.Fatal(err)
	}
	return LivesOf(vs)
}

func dids(life *Life) string {
	var out []string
	for _, v := range life.Versions {
		out = append(out, v.Did)
	}
	return strings.Join(out, " ")
}

func must[T any](t *testing.T) func(v T, err error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// Only the text of a note moves its day: neither its data, nor its place, nor its links to one that was renamed.
func TestOnlyItsTextMovesTheDayOfANote(t *testing.T) {
	b := livesBrain(t)
	put := must[string](t)
	a := "projects/api/a.md"
	first := put(b.Store.PutBrain(a, noteOf("a", "One", "See [[b]] first."), "", "laptop", "push"))
	put(b.Store.PutBrain("projects/api/b.md", noteOf("b", "Two", "Other."), "", "laptop", "push"))
	born := b.lives(t).Now(a).Text.Seq
	put(b.Store.PutBrain(a, noteOf("a", "One, better said", "See [[b]] first."), first, "laptop", "push"))
	if _, _, err := b.RenameNote("laptop", "b", "bee"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.ArchiveNote("laptop", a, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.ArchiveNote("laptop", "a", true); err != nil {
		t.Fatal(err)
	}
	life := b.lives(t).Now(a)
	if life == nil || life.Text.Seq != born || dids(life) != "created retouched relinked archived unarchived" {
		t.Fatalf("after changes of all but its text: %+v", life)
	}
	f, _ := b.Store.BrainFile(a)
	put(b.EditNote("laptop", a, f.Sha, noteOf("a", "One", "See [[bee]] last."), Checks{}))
	if life = b.lives(t).Now(a); life.Text.Seq == born || !strings.HasSuffix(dids(life), " edited") {
		t.Errorf("after its text changed: %s", dids(life))
	}
}

// A note keeps its life wherever kamar or a computer takes it, and its paths of before lead to it.
func TestANoteIsFollowedWhereverItGoes(t *testing.T) {
	b := livesBrain(t)
	put := must[string](t)
	put(b.Store.PutBrain("projects/api/a.md", noteOf("a", "One", "Text."), "", "laptop", "push"))
	if _, _, err := b.RenameNote("laptop", "a", "aa"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.MoveNote("laptop", "aa", "web"); err != nil {
		t.Fatal(err)
	}
	f, err := b.Store.BrainFile("projects/web/aa.md")
	if err != nil {
		t.Fatal(err)
	}
	// A computer renames it: the file comes before the old one goes, and another time after.
	put(b.Store.PutBrain("projects/web/c.md", f.Content, "", "laptop", "push"))
	put(b.Store.PutBrain("projects/web/aa.md", nil, f.Sha, "laptop", "remove"))
	put(b.Store.PutBrain("projects/web/c.md", nil, f.Sha, "laptop", "remove"))
	put(b.Store.PutBrain("projects/web/d.md", f.Content, "", "laptop", "push"))
	l := b.lives(t)
	life := l.Now("projects/web/d.md")
	if len(l.All) != 1 || life == nil || dids(life) != "created renamed moved renamed renamed" {
		t.Fatalf("%d notes, %+v", len(l.All), life)
	}
	for _, p := range []string{"projects/api/a.md", "projects/api/aa.md", "projects/web/aa.md", "c", "projects/web/c.md"} {
		if l.Last(p) != life || p != "c" && l.At(p, time.Now()) != life {
			t.Errorf("%s does not lead to it", p)
		}
	}
	// Another content is another note, and one that comes back is the same.
	put(b.Store.PutBrain("projects/web/d.md", nil, f.Sha, "laptop", "remove"))
	put(b.Store.PutBrain("projects/web/e.md", noteOf("e", "One", "Another text."), "", "laptop", "push"))
	if l = b.lives(t); len(l.All) != 2 || !l.Last("projects/web/d.md").Gone || l.Now("projects/web/e.md").Gone {
		t.Errorf("a file with another text took the place of one that went")
	}
	put(b.Store.PutBrain("projects/web/d.md", f.Content, "", "workstation", "push"))
	if life = b.lives(t).Now("projects/web/d.md"); life == nil || life.Born.Path != "projects/api/a.md" || !strings.HasSuffix(dids(life), "deleted restored") {
		t.Errorf("the note that came back: %+v", life)
	}
}

// A name leads to the last note that had it, whatever happened later to the others.
func TestANameLeadsToTheLastNoteThatHadIt(t *testing.T) {
	b := livesBrain(t)
	put := must[string](t)
	put(b.Store.PutBrain("projects/api/big-box.md", noteOf("Big box", "One", "Text."), "", "laptop", "push"))
	if _, _, err := b.RenameNote("laptop", "Big box", "Old box"); err != nil {
		t.Fatal(err)
	}
	if life := b.lives(t).Last("Big box"); life == nil || life.Path != "projects/api/old-box.md" {
		t.Fatalf("the name of before leads to %+v", life)
	}
	put(b.Store.PutBrain("projects/web/new.md", noteOf("Big box", "Two", "Another."), "", "laptop", "push"))
	if _, err := b.DeleteNote("laptop", "projects/web/new.md"); err != nil {
		t.Fatal(err)
	}
	f, err := b.Store.BrainFile("projects/api/old-box.md")
	if err != nil {
		t.Fatal(err)
	}
	put(b.EditNote("laptop", f.Path, f.Sha, noteOf("Old box", "One", "Text, later."), Checks{}))
	l := b.lives(t)
	if life := l.Last("Big box"); life == nil || life.Path != "projects/web/new.md" || !life.Gone {
		t.Errorf("a name another took leads to %+v", life)
	}
	if life := l.Last(" Old box "); life == nil || life.Path != "projects/api/old-box.md" || l.Last("") != nil {
		t.Errorf("the name of now leads to %+v", life)
	}
}

// A path means the note it had when somebody was given the brain, whatever note has it now.
func TestAPathMeansTheNoteItWasToWhoKnewTheBrainThen(t *testing.T) {
	b := livesBrain(t)
	add := func(p string, content []byte) {
		t.Helper()
		if _, err := b.Store.PutBrain(p, content, "", "PC", ""); err != nil {
			t.Fatal(err)
		}
	}
	const p, moved = "projects/api/api-port.md", "projects/api/listening.md"
	add(p, noteOf("api-port", "The api listens on port 80", "Behind Caddy."))
	if _, _, err := b.RenameNote("PC", p, "listening"); err != nil {
		t.Fatal(err)
	}
	vs, err := b.NoteVersions(0)
	if err != nil {
		t.Fatal(err)
	}
	then := vs[len(vs)-1].Seq
	add(p, noteOf("api-port", "Which port the tests take", "A free one."))
	lives := b.lives(t)
	for _, c := range []struct {
		path string
		seq  int64
		want string
	}{{p, then, moved}, {p, 1 << 40, p}, {moved, then, moved}, {p, 0, moved}} {
		if life := lives.Known(c.path, c.seq); life == nil || life.Path != c.want {
			t.Errorf("%s by %d = %+v, want the note now at %s", c.path, c.seq, life, c.want)
		}
	}
	if life := lives.Known("projects/api/none.md", then); life != nil {
		t.Errorf("a path no note had = %+v", life)
	}
}

// More than twenty new notes of a computer within a minute are its first upload, wherever the minute of the clock ends.
func TestTheNotesOfAComputerJustConnectedHaveNoDay(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 45, 0, time.UTC)
	var vs []store.NoteVersion
	add := func(p, machine, op string, at time.Time) {
		vs = append(vs, store.NoteVersion{Seq: int64(len(vs) + 1), Path: p, Sha: p, Text: p, Bare: p, At: at, Machine: machine, Op: op})
	}
	for i := range 21 {
		add(fmt.Sprintf("me/%d.md", i), "laptop", "push", at.Add(time.Duration(i)*2*time.Second))
	}
	for i := range 20 {
		add(fmt.Sprintf("projects/api/%d.md", i), "workstation", "push", at)
	}
	add("me/late.md", "laptop", "push", at.Add(time.Hour))
	vs = append(vs, store.NoteVersion{Seq: 100, Path: "me/3.md", Sha: "x", Text: "x", Bare: "x", At: at.Add(2 * time.Hour), Machine: "laptop", Op: "push"})
	l := LivesOf(vs)
	for p, want := range map[string]bool{"me/0.md": true, "me/20.md": true, "me/3.md": false, "me/late.md": false, "projects/api/0.md": false} {
		if got := l.Now(p).Undated; got != want {
			t.Errorf("%s undated = %v", p, got)
		}
	}
	if !l.Now("me/3.md").Arrived() || l.Now("me/late.md").Arrived() {
		t.Error("the note that changed later came with the others, and the late one did not")
	}
}

// What the history says is worked out once, and only what is new after.
func TestTheVersionsOfNotesAreReadOnce(t *testing.T) {
	b := livesBrain(t)
	put := must[string](t)
	sha := put(b.Store.PutBrain("me/a.md", noteOf("a", "One", "Text."), "", "laptop", "push"))
	put(b.Store.PutBrain("me/MEMORY.md", []byte("index"), "", "laptop", "push"))
	if got := b.lives(t); len(got.All) != 1 {
		t.Fatalf("%d notes", len(got.All))
	}
	if _, err := b.Store.DB().Exec(`UPDATE note_versions SET title = 'kept'`); err != nil {
		t.Fatal(err)
	}
	put(b.Store.PutBrain("me/a.md", noteOf("a", "Two", "Text."), sha, "laptop", "push"))
	vs, err := b.NoteVersions(0)
	if err != nil || len(vs) != 2 || vs[0].Title != "kept" || vs[1].Title != "Two" {
		t.Errorf("%+v %v", vs, err)
	}
	if more, err := b.NoteVersions(vs[0].Seq); err != nil || len(more) != 1 {
		t.Errorf("after the first: %+v %v", more, err)
	}
}

func TestTheFirstSentenceOfANote(t *testing.T) {
	for body, want := range map[string]string{
		"# Heading\n\nIt stops at 100. Then it waits.":                                    "It stops at 100.",
		"```sh\nrun it\n```\n\n- **Never** use `v1.2` of [the kit](https://x.y/z).\n- No": "Never use v1.2 of the kit.",
		"See [[other-note|the other]] and\n[[third]]: they go together":                   "See the other and third: they go together",
		"Its title. What it adds.":                                                        "What it adds.",
		"Its title.":                                                                      "Its title.",
		"":                                                                                "",
	} {
		n := &note.Note{Name: "n", Description: "Its title", Body: body}
		if got := FirstSentence(n, 240); got != want {
			t.Errorf("of %q: %q, not %q", body, got, want)
		}
	}
	for title, want := range map[string]string{
		"Prices in cents":             "Turned down: Prices as floats, as now",
		"How prices are kept, in all": "Prices in cents.",
	} {
		decided := &note.Note{Name: "n", Description: title, Kind: note.Decision,
			Body: "Decided on reviewing https://github.com/acme/api/pull/4 (\"Prices\").\n\nIt stays: Prices in cents.\nTurned down: Prices as floats, as now\n\nWhy: They add up.\n"}
		if got := FirstSentence(decided, 240); got != want {
			t.Errorf("a decision called %q says %q, not %q", title, got, want)
		}
	}
	if got := FirstSentence(&note.Note{Body: strings.Repeat("word ", 100)}, 20); len([]rune(got)) > 21 {
		t.Errorf("%q is long", got)
	}
}

func TestTheTopicsOfAnIndex(t *testing.T) {
	index := shelfindex.WithMap("", shelfindex.MapOf([]shelfindex.Topic{{Name: "store", Summary: "SQLite", Notes: 12}, {Name: "web", Summary: "The app", Notes: 1}}, 4000))
	got := Topics(index)
	if !slices.Equal(got, []shelfindex.Topic{{Name: "store", Notes: 12}, {Name: "web", Notes: 1}}) || Topics("- **store** (12 notes): no map") != nil {
		t.Errorf("%+v", got)
	}
}
