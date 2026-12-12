package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

const pager = `---
name: pager
description: The pager lives in api/pager.go
kind: pitfall
scope: project:acme
tags: [billing]
sources: [file:api/pager.go]
---

Retrying a page without the key pages twice. See [[deploy]].

Second paragraph.
`

const deploy = `---
name: deploy
description: How acme deploys
kind: preference
scope: project:acme
sources: [file:api/deploy.sh]
---

Through the pipeline.
`

func TestANoteForTheSessionsSaysSoThroughTheAPI(t *testing.T) {
	k := setup(t)
	k.pair()
	b := memory.Brain{Store: k.s.Store}
	only := "---\nname: dictation\ndescription: How the user dictates\nkind: preference\nscope: global\naudience: sessions\n---\n\nRead it by context.\n"
	if _, err := b.Create("me", []byte(only), "PC"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Create("acme", []byte(strings.Replace(deploy, "kind: preference", "kind: preference\naudience: sessions", 1)), "PC"); err != nil {
		t.Fatal(err)
	}
	if _, body := k.do("GET", "/api/wong/note?path=dictation", ""); !strings.Contains(body, `"audience":"sessions"`) {
		t.Errorf("the note for the sessions does not say so: %s", body)
	}
	if _, body := k.do("GET", "/api/wong/note?path=deploy", ""); strings.Contains(body, `"audience"`) {
		t.Errorf("a note of a project's shelf, which every task of it gets even marked, says an audience: %s", body)
	}
}

func TestWongsLibraryNotesAndHistoryThroughTheAPI(t *testing.T) {
	k := setup(t)
	k.pair()
	b := memory.Brain{Store: k.s.Store}
	if _, err := b.Create("acme", []byte(deploy), "PC"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Create("acme", []byte(pager), "PC"); err != nil {
		t.Fatal(err)
	}

	code, body := k.do("GET", "/api/wong/library", "")
	var lib struct {
		Notes []libraryNote `json:"notes"`
		Tags  []struct {
			Tag string `json:"tag"`
			N   int    `json:"n"`
		} `json:"tags"`
		Edition *changeView `json:"edition"`
	}
	json.Unmarshal([]byte(body), &lib)
	if code != http.StatusOK || len(lib.Notes) != 2 || lib.Tags[0].Tag != "billing" || lib.Edition == nil || lib.Edition.Name != "pager" {
		t.Fatalf("library = %d %s", code, body)
	}
	for _, n := range lib.Notes {
		if n.Name == "deploy" && (len(n.Mentions) != 1 || n.Mentions[0] != "projects/acme/pager.md") {
			t.Errorf("deploy's mentions = %v", n.Mentions)
		}
		if n.Changed == nil || n.Changed.Action != "created" {
			t.Errorf("%s changed this week = %+v", n.Name, n.Changed)
		}
	}

	code, body = k.do("GET", "/api/wong/note?path=pager", "")
	var nv struct {
		Sha    string         `json:"sha"`
		Links  []noteRef      `json:"links"`
		Blocks []memory.Block `json:"blocks"`
		Graph  graphData      `json:"graph"`
		Hist   []changeView   `json:"history"`
		Note   map[string]any `json:"note"`
	}
	json.Unmarshal([]byte(body), &nv)
	if code != http.StatusOK || len(nv.Links) != 1 || nv.Links[0].Name != "deploy" || len(nv.Blocks) != 2 || len(nv.Graph.Nodes) != 2 || len(nv.Hist) != 1 {
		t.Fatalf("the note = %d %s", code, body)
	}

	from := nv.Blocks[1].From
	req, _ := json.Marshal(map[string]any{"path": "projects/acme/pager.md", "base": nv.Sha, "from": from, "until": nv.Blocks[1].To, "text": "Another paragraph."})
	if code, body := k.do("POST", "/api/wong/notes/block", string(req)); code != http.StatusOK {
		t.Fatalf("editing a block = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/wong/notes/block", string(req)); code != http.StatusConflict {
		t.Errorf("editing a block over an old version = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/wong/notes/rename", `{"path":"projects/acme/deploy.md","name":"shipping"}`); code != http.StatusOK || !strings.Contains(body, `"path":"projects/acme/shipping.md"`) {
		t.Fatalf("renaming = %d %s", code, body)
	}
	if f, _ := k.s.Store.BrainFile("projects/acme/pager.md"); !strings.Contains(string(f.Content), "[[shipping]]") || !strings.Contains(string(f.Content), "Another paragraph.") {
		t.Errorf("the note that links to the renamed one: %s", f.Content)
	}

	code, body = k.do("GET", "/api/wong/changes", "")
	var ch struct {
		Changes []changeView `json:"changes"`
	}
	json.Unmarshal([]byte(body), &ch)
	if code != http.StatusOK || len(ch.Changes) != 4 || ch.Changes[0].Action != "renamed" || ch.Changes[0].Also != 3 || !ch.Changes[0].Latest || ch.Changes[1].Action != "edited" {
		t.Fatalf("the history = %d %s", code, body)
	}
	code, body = k.do("GET", "/api/wong/changes/"+itoa(ch.Changes[0].Seq), "")
	if code != http.StatusOK || strings.Count(body, `"path":`) < 4 || !strings.Contains(body, `"op":"added","text":"name: shipping"`) {
		t.Errorf("the rename's change = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/wong/changes/"+itoa(ch.Changes[0].Seq)+"/undo", `{}`); code != http.StatusOK {
		t.Fatalf("undoing the rename = %d %s", code, body)
	}
	if _, err := k.s.Store.BrainFile("projects/acme/deploy.md"); err != nil {
		t.Error("undoing the rename did not bring deploy back")
	}
	if code, body := k.do("POST", "/api/wong/changes/"+itoa(ch.Changes[0].Seq)+"/undo", `{}`); code != http.StatusConflict {
		t.Errorf("undoing it twice = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/wong/notes/new", `{"shelf":"me","name":"use uv","description":"Use uv for Python","kind":"preference","tags":["Tooling"],"body":"Never pip."}`); code != http.StatusOK || !strings.Contains(body, `"path":"me/use-uv.md"`) {
		t.Errorf("a new note = %d %s", code, body)
	}
	for _, c := range []struct{ why, req, says string }{
		{"a reference without sources", `{"shelf":"acme","name":"queues","description":"Billing runs on two queues","kind":"reference","tags":["billing"],"body":"Two."}`, "A reference needs `sources`"},
		{"a misspelled tag", `{"shelf":"acme","name":"queues","description":"Billing runs on two queues","kind":"reference","tags":["Billings"],"sources":["file:api/queue.go"],"body":"Two."}`, `\"billings\" is a spelling of \"billing\"`},
		{"state", `{"shelf":"acme","name":"queues","description":"The new queues are not deployed yet","kind":"project","tags":["billing"],"body":"Soon."}`, "how work stands (not deployed)"},
	} {
		if code, body := k.do("POST", "/api/wong/notes/new", c.req); code != http.StatusUnprocessableEntity || !strings.Contains(body, c.says) {
			t.Errorf("%s from the app = %d %s", c.why, code, body)
		}
	}
	if code, body := k.do("POST", "/api/wong/notes/new", `{"shelf":"acme","name":"queues","description":"Billing runs on two queues","kind":"reference","tags":["billing"],`+
		`"sources":["file:api/queue.go"," "],"body":"Two."}`); code != http.StatusOK || !strings.Contains(body, `"path":"projects/acme/queues.md"`) {
		t.Errorf("a reference with its sources from the app = %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/wong/graph", ""); code != http.StatusOK || !strings.Contains(body, `"edges":[[`) {
		t.Errorf("the graph = %d %s", code, body)
	}
	if code, body := k.do("GET", "/api/wong/week", ""); code != http.StatusOK || !strings.Contains(body, `"name":"use uv"`) {
		t.Errorf("the week = %d %s", code, body)
	}
	if code, _ := k.do("GET", "/api/wong/export", ""); code != http.StatusOK {
		t.Errorf("exporting = %d", code)
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestWongsLibrarySaysWhichTaskLearnedANoteAndHowManyWait(t *testing.T) {
	k := setup(t)
	k.pair()
	// Pager links to a note this brain lacks, as a computer's push may bring it.
	if _, err := k.s.Store.PutBrain("projects/acme/pager.md", []byte(pager), "", "PC", "push"); err != nil {
		t.Fatal(err)
	}
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Fix the pager", Issue: "ENG-4"})
	at := time.Now()
	k.s.Store.SetLearned(task.ID, []store.LearnedNote{
		{Name: "pager", Shelf: "acme", Outcome: store.NoteKept, Why: "checked in api/pager.go", Path: "projects/acme/pager.md", At: at},
		{Name: "noise", Shelf: "acme", Outcome: store.NoteDropped, At: at},
	})
	k.s.Store.Propose(store.Proposal{Why: "w", Items: []store.Item{{Kind: store.ItemNote, Shelf: "acme", Note: "x"}, {Kind: store.ItemNote, Shelf: "acme", Note: "y"}, {Kind: store.ItemTask, Task: "t"}}})

	code, body := k.do("GET", "/api/wong/library", "")
	var lib struct {
		Notes   []libraryNote `json:"notes"`
		Waiting int           `json:"waiting"`
	}
	json.Unmarshal([]byte(body), &lib)
	if code != http.StatusOK || lib.Waiting != 2 || len(lib.Notes) != 1 {
		t.Fatalf("library = %d %s", code, body)
	}
	if l := lib.Notes[0].Learned; l == nil || l.Task != task.ID || l.Issue != "ENG-4" || l.Outcome != store.NoteKept || l.Why == "" {
		t.Errorf("who learned pager = %+v", l)
	}
	if _, body := k.do("GET", "/api/wong/note?path=pager", ""); !strings.Contains(body, `"issue":"ENG-4"`) {
		t.Errorf("the note does not say who learned it: %s", body)
	}
}
