package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/memory/notemarks"
	"github.com/17tayyy/kamar/internal/store"
)

// The user's brain, through kamar's tools: what their notes say, for the user's sessions to read.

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
				"those that have to do with the query, the best first: its words in their name, tags, keys, description, paths or text, " +
				"accents aside, and the files it names. Each comes with its path, shelf (me for what holds everywhere, " +
				"or a project's id), name, kind and description; read_note gives one whole.",
			InputSchema: object([]string{"query"}, map[string]any{
				"query": str("What to look for: words, a question, an error, or the files it is about."),
				"shelf": str("Only this shelf: me, or a project's id."),
			}),
			Annotations: readOnly,
			run:         searchNotes,
		},
		tool{
			Name:        "read_note",
			Title:       "Read a note of the user's brain",
			Description: "Read a note of the user's brain whole, by its path, or by its name: what it says, its kind, tags, sources and when it was last checked against them, and its utility when tasks or sessions used it: how many tasks were given it, sessions read it, it helped, went unused in, confused, or whose reviewer repeated it, the older the less, and a score from -1 to 1.",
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
	use := s.Config.Get().NoteUse
	found, err := memory.Brain{Store: s.Store, Use: &use}.Notes(a.Shelf, false, a.Query)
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
		notes, err := b.Notes("", archived, "")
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
	if of, err := notemarks.Load(s.Store, s.Config.Get().NoteUse, s.clock()); err == nil && of[p] != nil {
		out["utility"] = of[p]
	}
	return out, nil
}
