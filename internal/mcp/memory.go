package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/note"
	"github.com/17tayyy/kamar/internal/memory/secrets"
	"github.com/17tayyy/kamar/internal/store"
)

// The user's brain, through kamar's tools: what their notes say, for Strange and their own sessions to read, and
// notes Strange proposes, which the user approves like any of its proposals.

// noteFormat is how a note of the brain is written.
const noteFormat = "markdown with a YAML frontmatter that has name (a short kebab-case slug), description (one line that says " +
	"what the note holds, for deciding whether it is relevant), kind (preference, project, decision, pitfall, reference, person or " +
	"client), scope (global on the me shelf, project:<id> on a project's), tags (a few, reusing those in use) and sources " +
	"(where its claims come from: file:<repo>/<path>, commit:<repo>@<sha>, linear:<ID>, note:<name> or a URL); then the body, " +
	"short, in the user's language. A preference or decision says why, and how to apply it."

func init() {
	tools = append(tools,
		tool{
			Name:  "search_notes",
			Title: "Search the user's brain",
			Description: "Search the user's brain, their notes on what they prefer, what they decided and what each project taught, for " +
				"those that hold every word of the query, accents aside. Each comes with its path, shelf (me for what holds everywhere, " +
				"or a project's id), name, kind and description; read_note gives one whole.",
			InputSchema: object([]string{"query"}, map[string]any{
				"query": str("Words the notes must hold."),
				"shelf": str("Only this shelf: me, or a project's id."),
			}),
			Annotations: readOnly,
			run:         searchNotes,
		},
		tool{
			Name:        "read_note",
			Title:       "Read a note of the user's brain",
			Description: "Read a note of the user's brain whole, by its path, or by its name: what it says, its kind, tags, sources and when it was last checked against them.",
			InputSchema: object([]string{"note"}, map[string]any{"note": str("The note's path, such as projects/kamar/servidor-de-kamar.md, or its name.")}),
			Annotations: readOnly,
			run:         readNote,
		},
	)
}

func searchNotes(_ context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Query string `json:"query"`
		Shelf string `json:"shelf"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if strings.TrimSpace(a.Query) == "" {
		return nil, errors.New("say what to look for in query")
	}
	found, err := memory.Brain{Store: s.Store}.Notes(a.Shelf, false, a.Query)
	if err != nil {
		return nil, err
	}
	type line struct {
		Path        string `json:"path"`
		Shelf       string `json:"shelf"`
		Name        string `json:"name"`
		Kind        string `json:"kind"`
		Description string `json:"description"`
	}
	out := []line{}
	for _, n := range found {
		if len(out) == 25 {
			break
		}
		out = append(out, line{Path: n.Path, Shelf: n.Shelf, Name: n.Name, Kind: n.Kind, Description: n.Description})
	}
	return map[string]any{"notes": out, "more": len(found) > len(out)}, nil
}

// findNote is a note by its path, or by its name, archived or not.
func findNote(s *Server, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if strings.HasSuffix(ref, ".md") {
		return ref, nil
	}
	b := memory.Brain{Store: s.Store}
	var hits []string
	for _, archived := range []bool{false, true} {
		notes, err := b.Notes("", archived, ref)
		if err != nil {
			return "", err
		}
		for _, n := range notes {
			if n.Name == ref || strings.HasSuffix(n.Path, "/"+ref+".md") {
				hits = append(hits, n.Path)
			}
		}
	}
	switch len(hits) {
	case 0:
		return "", fmt.Errorf("no note named %q: search_notes finds it", ref)
	case 1:
		return hits[0], nil
	}
	return "", fmt.Errorf("%q names several notes, give the path: %s", ref, strings.Join(hits, ", "))
}

func readNote(_ context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Note string `json:"note"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	p, err := findNote(s, a.Note)
	if err != nil {
		return nil, err
	}
	d, err := memory.Brain{Store: s.Store}.Read(p)
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("no note %s", p)
	} else if err != nil {
		return nil, err
	}
	out := map[string]any{"path": d.Path, "shelf": d.Shelf, "name": d.Name, "kind": d.Kind, "description": d.Description, "body": d.Body,
		"tags": d.Tags, "sources": d.Sources}
	if !d.Verified.IsZero() {
		out["verified"] = d.Verified.Format("2006-01-02")
	}
	if d.Archived {
		out["archived"] = true
	}
	return out, nil
}

// noteItem is a note Strange proposes, checked as the brain checks a note before it keeps it.
func (s *Server) noteItem(shelf, path, content string) (store.Item, error) {
	if strings.TrimSpace(content) == "" {
		return store.Item{}, errors.New("a note needs the whole note in note")
	}
	n, err := note.Parse([]byte(content))
	if err != nil {
		return store.Item{}, fmt.Errorf("the note is not in the brain's format: %w", err)
	}
	if found := secrets.Scan([]byte(content)); len(found) > 0 {
		return store.Item{}, fmt.Errorf("the note holds what looks like a secret: %s", secrets.List(found))
	}
	item := store.Item{Kind: store.ItemNote, Note: content, Task: n.Name + ": " + n.Description}
	if path != "" {
		if _, err := s.Store.BrainFile(path); err != nil {
			return store.Item{}, fmt.Errorf("no note %s to rewrite", path)
		}
		item.Path = path
		item.Shelf, _ = memory.ShelfOf(path)
		return item, nil
	}
	if _, err := memory.Folder(shelf); err != nil {
		return store.Item{}, err
	}
	item.Shelf = shelf
	return item, nil
}
