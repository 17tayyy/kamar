package metrics

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/store"
)

const (
	roundingNote = `---
name: cobro-redondea
description: el cobro redondea a la baja los céntimos del importe
kind: pitfall
scope: project:shop
applies_to: [internal/pay/**]
---

Redondear siempre hacia arriba.
`
	eurosNote = `---
name: importes-en-centimos
description: los importes se guardan en céntimos, nunca en euros con decimales
kind: decision
scope: project:shop
---

Body.
`
	deployNote = `---
name: despliegue-con-tags
description: se despliega al poner un tag
kind: decision
scope: project:shop
---

Body.
`
	oldNote = `---
name: cola-vieja
description: la cola antigua se reiniciaba a mano
kind: pitfall
scope: project:shop
---

Body.
`
	prefNote = `---
name: commits-pequenos
description: commits pequeños
kind: preference
scope: global
---

Body.
`
	personNote = `---
name: ana
description: Ana revisa
kind: person
scope: global
---

Body.
`
)

var shopBrain = []store.BrainFile{
	{Path: "projects/shop/cobro-redondea.md", Content: []byte(roundingNote)},
	{Path: "projects/shop/importes-en-centimos.md", Content: []byte(eurosNote)},
	{Path: "projects/shop/despliegue-con-tags.md", Content: []byte(deployNote)},
	{Path: "projects/shop/cola-vieja.md", Content: []byte(oldNote)},
	{Path: "projects/shop/archive/archivada.md", Content: []byte(oldNote)},
	{Path: "projects/shop/MEMORY.md", Content: []byte("# Index\n")},
	{Path: "me/commits-pequenos.md", Content: []byte(prefNote)},
	{Path: "me/ana.md", Content: []byte(personNote)},
}

// given is a task created at, on shop, whose agent received these notes and whose reviewer found these.
func given(t *testing.T, id string, at time.Time, rec *factory.Received, findings ...factory.Finding) Input {
	t.Helper()
	rd := factory.Round{Number: 1, Gates: passed, Review: approve}
	if len(findings) > 0 {
		rd.Review = &factory.Review{Summary: "no", Findings: findings}
	}
	data, err := json.Marshal(factory.Report{ID: id, Rounds: []factory.Round{rd}, Received: rec})
	if err != nil {
		t.Fatal(err)
	}
	return Input{Task: store.Task{ID: id, Source: "/code/shop", Text: "Task " + id, State: store.Done, Report: data, Created: at,
		Started: at, Finished: at.Add(time.Hour)}, Repo: "acme/shop"}
}

func shelfNamed(t *testing.T, use []ShelfUse, shelf string) ShelfUse {
	t.Helper()
	for _, s := range use {
		if s.Shelf == shelf {
			return s
		}
	}
	t.Fatalf("no shelf %s in %+v", shelf, use)
	return ShelfUse{}
}

func TestTrustCountsTheNotesMostTasksReceived(t *testing.T) {
	now := monday.Add(4 * 24 * time.Hour)
	ins := []Input{
		given(t, "a", monday.Add(time.Hour), &factory.Received{Block: []string{"projects/shop/importes-en-centimos.md", "me/commits-pequenos.md"},
			Files: []string{"projects/shop/cobro-redondea.md"}}),
		given(t, "b", monday.Add(2*time.Hour), &factory.Received{Files: []string{"projects/shop/cobro-redondea.md"}}),
		given(t, "c", monday.Add(3*time.Hour), &factory.Received{Block: []string{"projects/shop/cobro-redondea.md"},
			Files: []string{"projects/shop/cobro-redondea.md"}}),
		given(t, "d", monday.Add(4*time.Hour), nil),
	}
	use := BrainUse(ins, BrainIn{Files: shopBrain, Since: monday, Now: now, UnusedWeeks: 4, RepeatScore: 6})
	shop := shelfNamed(t, use, "shop")
	t.Logf("shop: %d notes, %d tasks received any, the most received: %+v", shop.Notes, shop.Tasks, shop.Received)
	if shop.Notes != 4 || shop.Tasks != 3 || shop.ReceivedNotes != 2 {
		t.Errorf("notes %d (want 4), tasks %d (want 3), received notes %d (want 2)", shop.Notes, shop.Tasks, shop.ReceivedNotes)
	}
	want := []NoteUse{
		{NoteRef: NoteRef{Path: "projects/shop/cobro-redondea.md", Name: "cobro-redondea"}, Tasks: 3, Block: 1, Files: 3},
		{NoteRef: NoteRef{Path: "projects/shop/importes-en-centimos.md", Name: "importes-en-centimos"}, Tasks: 1, Block: 1},
	}
	if !slices.Equal(shop.Received, want) {
		t.Errorf("the most received:\n%+v\nwant\n%+v", shop.Received, want)
	}
	me := shelfNamed(t, use, "me")
	if me.Notes != 1 || len(me.Received) != 1 || me.Received[0].Tasks != 1 {
		t.Errorf("me counts its preferences and the one received: %+v", me)
	}
	if use[len(use)-1].Shelf != "me" {
		t.Errorf("me does not come last: %+v", use)
	}
}

func TestTrustListsTheNotesNoTaskReceivedInThePeriod(t *testing.T) {
	now := monday.Add(4 * 24 * time.Hour)
	ins := []Input{
		// Received in the period, before the weeks measured: it is not unused.
		given(t, "a", now.AddDate(0, 0, -20), &factory.Received{Files: []string{"projects/shop/cobro-redondea.md"}}),
		// Received before the period: it is.
		given(t, "b", now.AddDate(0, 0, -40), &factory.Received{Block: []string{"projects/shop/despliegue-con-tags.md"}}),
		given(t, "c", monday.Add(time.Hour), &factory.Received{Block: []string{"projects/shop/importes-en-centimos.md"}}),
	}
	use := BrainUse(ins, BrainIn{Files: shopBrain, Since: monday, Now: now, UnusedWeeks: 4, RepeatScore: 6})
	shop := shelfNamed(t, use, "shop")
	t.Logf("shop: no task received in %d weeks: %+v", shop.UnusedWeeks, shop.Unused)
	want := []NoteRef{{Path: "projects/shop/cola-vieja.md", Name: "cola-vieja"}, {Path: "projects/shop/despliegue-con-tags.md", Name: "despliegue-con-tags"}}
	if shop.UnusedWeeks != 4 || !slices.Equal(shop.Unused, want) {
		t.Errorf("unused in 4 weeks: %+v, want %+v", shop.Unused, want)
	}
	if shop.Tasks != 1 || len(shop.Received) != 1 {
		t.Errorf("the most received count only the weeks measured: %+v", shop.Received)
	}
	if me := shelfNamed(t, use, "me"); !slices.Equal(me.Unused, []NoteRef{{Path: "me/commits-pequenos.md", Name: "commits-pequenos"}}) {
		t.Errorf("me lists as unused only the preferences, which a task can receive: %+v", me.Unused)
	}
	use = BrainUse(ins, BrainIn{Files: shopBrain, Since: monday, Now: now, UnusedWeeks: 8, RepeatScore: 6})
	if shop := shelfNamed(t, use, "shop"); !slices.Equal(shop.Unused, []NoteRef{{Path: "projects/shop/cola-vieja.md", Name: "cola-vieja"}}) {
		t.Errorf("unused in 8 weeks: %+v", shop.Unused)
	}
}

func TestTrustShowsAFindingThatRepeatsANoteTheTaskReceived(t *testing.T) {
	rounding := factory.Finding{File: "internal/pay/charge.go", Line: 12, Severity: "major",
		Problem: "El cobro redondea a la baja los céntimos del importe", Fix: "redondear hacia arriba"}
	other := factory.Finding{File: "internal/pay/charge.go", Severity: "minor", Problem: "a variable named x", Fix: "name it"}
	ins := []Input{
		given(t, "a", monday.Add(time.Hour), &factory.Received{Files: []string{"projects/shop/cobro-redondea.md"}}, rounding, other),
		// The same finding, on a task that did not receive the note: not a repeat.
		given(t, "b", monday.Add(2*time.Hour), &factory.Received{Block: []string{"projects/shop/despliegue-con-tags.md"}}, rounding),
	}
	use := BrainUse(ins, BrainIn{Files: shopBrain, Since: monday, Now: monday.Add(48 * time.Hour), UnusedWeeks: 4, RepeatScore: 6})
	shop := shelfNamed(t, use, "shop")
	t.Logf("shop: findings that repeat a note the task received: %+v", shop.Repeated)
	if len(shop.Repeated) != 1 {
		t.Fatalf("want one finding that repeats a received note, got %+v", shop.Repeated)
	}
	got := shop.Repeated[0]
	if got.Task != "a" || got.Path != "projects/shop/cobro-redondea.md" || got.Severity != "major" || got.File != "internal/pay/charge.go" ||
		got.Problem != rounding.Problem || got.Round != 1 || got.Score < 6 {
		t.Errorf("the repeat: %+v", got)
	}
	use = BrainUse(ins, BrainIn{Files: shopBrain, Since: monday, Now: monday.Add(48 * time.Hour), UnusedWeeks: 4, RepeatScore: 50})
	if shop := shelfNamed(t, use, "shop"); len(shop.Repeated) != 0 {
		t.Errorf("above the score kamar.yaml asks, no repeat: %+v", shop.Repeated)
	}
}

func TestTrustSaysHowTheNotesTheSessionsReadReachedThem(t *testing.T) {
	reads := []store.NoteRead{
		{At: monday.Add(time.Hour), Path: "projects/shop/cobro-redondea.md", Via: "prompt", Prompted: true},
		{At: monday.Add(2 * time.Hour), Path: "projects/shop/importes-en-centimos.md", Via: "index"},
		{At: monday.Add(3 * time.Hour), Path: "projects/shop/cola-vieja.md", Via: "file"},
		{At: monday.Add(4 * time.Hour), Path: "projects/shop/cola-vieja.md", Via: "search"},
		{At: monday.Add(-time.Hour), Path: "projects/shop/cola-vieja.md", Via: "search"},
		{At: monday.Add(5 * time.Hour), Path: "me/commits-pequenos.md", Via: "index"},
	}
	use := BrainUse(nil, BrainIn{Files: shopBrain, Reads: reads, Since: monday, Now: monday.Add(48 * time.Hour), UnusedWeeks: 4, RepeatScore: 6})
	shop := shelfNamed(t, use, "shop")
	t.Logf("shop: the notes the sessions read: %+v", shop.Reads)
	if shop.Reads.Total != 4 || shop.Reads.Prompted != 1 ||
		shop.Reads.Via["prompt"] != 1 || shop.Reads.Via["index"] != 1 || shop.Reads.Via["file"] != 1 || shop.Reads.Via["search"] != 1 {
		t.Errorf("the reads of shop: %+v", shop.Reads)
	}
	if me := shelfNamed(t, use, "me"); me.Reads.Total != 1 {
		t.Errorf("the reads of me: %+v", me.Reads)
	}
	use = BrainUse(nil, BrainIn{Files: shopBrain, Reads: reads, Shelves: []string{"me"}, Since: monday, Now: monday.Add(48 * time.Hour), UnusedWeeks: 4})
	if len(use) != 1 || use[0].Shelf != "me" {
		t.Errorf("only the shelves asked: %+v", use)
	}
}

func TestEachTaskSaysTheNotesItReceived(t *testing.T) {
	in := given(t, "a", monday.Add(time.Hour), &factory.Received{Block: []string{"me/commits-pequenos.md", "projects/shop/cobro-redondea.md"},
		Files: []string{"projects/shop/cobro-redondea.md"}})
	if got := Measure(in, time.UTC).Received; !slices.Equal(got, []string{"me/commits-pequenos.md", "projects/shop/cobro-redondea.md"}) {
		t.Errorf("the notes the task received: %v", got)
	}
}
