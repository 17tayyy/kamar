package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/17tayyy/kamar/internal/store"
)

func init() {
	tools = append(tools,
		tool{
			Name:  "publish_page",
			Title: "Publish a page in kamar",
			Description: "Publish a page for the user to see in kamar: an HTML file, index.html, with the files it loads " +
				"(CSS, JS, images) by paths relative to it. Without id it makes a new page, of this conversation or, with " +
				"task, of that task; with the id of a page it publishes its next version, and the earlier ones stay. It " +
				"gives back the page's address in kamar, where the user sees it, private to those who sign in to kamar, " +
				"and comments on it: each comment reaches the conversation or the task that published it, with its version " +
				"and its spot. The page runs isolated: it reaches no network and nothing of kamar's, so it carries all it " +
				"needs in its files.",
			InputSchema: object([]string{"files"}, map[string]any{
				"id":    str("The page to publish a new version of; without it, a new page."),
				"title": str("Its title, which a new page needs; for a new version, only when it changes."),
				"task":  str("The kamar task whose agent publishes it, by its id, when it is not a conversation's."),
				"files": map[string]any{"type": "array", "description": "The page's files, index.html among them.",
					"items": object([]string{"path"}, map[string]any{
						"path":   str("Its path within the page, such as index.html or img/logo.png."),
						"text":   str("Its content as text, for HTML, CSS, JS or SVG."),
						"base64": str("Its content in base64, for an image or any other binary file."),
					})},
			}),
			Annotations: writes,
			run:         publishPage,
		},
		tool{
			Name:  "list_pages",
			Title: "List the published pages",
			Description: "The pages agents published in kamar, the most recently published first, each with the " +
				"conversation or the task it came from, its latest version and its address.",
			InputSchema: object(nil, map[string]any{
				"chat": str("Only the pages of this conversation."),
				"task": str("Only the pages of this task."),
			}),
			Annotations: readOnly,
			run:         listPages,
		},
		tool{
			Name:  "get_page_comments",
			Title: "Read the comments on a page",
			Description: "What the user said of a page, the oldest first: each comment with the version it is about " +
				"and its spot, a selector or a point of the page, or none when it is about all of it.",
			InputSchema: object([]string{"id"}, map[string]any{
				"id":    str("The page's id."),
				"after": integer("Only the comments after this one, by its id."),
			}),
			Annotations: readOnly,
			run:         pageComments,
		},
	)
}

type pageView struct {
	store.Page
	URL string `json:"url"`
	// From is the title of the conversation or the task the page came from.
	From string `json:"from,omitempty"`
}

func (s *Server) pageView(p store.Page) pageView {
	address := ""
	if s.Address != nil {
		address = strings.TrimRight(s.Address(), "/")
	}
	v := pageView{Page: p, URL: PageURL(address, p.ID)}
	if c, err := s.Store.GetChat(p.Chat); p.Chat != "" && err == nil {
		v.From = c.Title
	} else if t, err := s.Store.Glance(p.Task); p.Task != "" && err == nil {
		v.From = clip(firstLine(t.Text), 120)
	}
	return v
}

// PageURL is where the user sees a page in kamar's app.
func PageURL(address, id string) string { return address + "/pages/" + id }

func publishPage(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var in struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Task  string `json:"task"`
		Files []struct {
			Path   string  `json:"path"`
			Text   *string `json:"text"`
			Base64 *string `json:"base64"`
		} `json:"files"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, f := range in.Files {
		name, err := store.CleanPagePath(f.Path)
		if err != nil {
			return nil, err
		}
		if _, twice := files[name]; twice {
			return nil, fmt.Errorf("%s comes twice", name)
		}
		switch {
		case f.Text != nil && f.Base64 == nil:
			files[name] = []byte(*f.Text)
		case f.Base64 != nil && f.Text == nil:
			b, err := base64.StdEncoding.DecodeString(*f.Base64)
			if err != nil {
				return nil, fmt.Errorf("%s: its base64 is not: %v", name, err)
			}
			files[name] = b
		default:
			return nil, fmt.Errorf("%s needs its content in text or in base64, one of them", name)
		}
	}
	chat, task := "", ""
	if own := s.task(ctx); own != "" {
		if in.Task != "" && in.Task != own {
			return nil, errors.New("a task's agent publishes the pages of its own task alone")
		}
		in.Task = own
		if in.ID != "" {
			if p, err := s.Store.GetPage(in.ID); err != nil || p.Task != own {
				return nil, fmt.Errorf("%w %s", store.ErrNoPage, in.ID)
			}
		}
	}
	if in.ID == "" {
		if in.Task != "" {
			t, err := s.Store.Glance(in.Task)
			if err != nil {
				return nil, err
			}
			task = t.ID
		} else if chat = s.chat(ctx); chat == "" {
			return nil, errors.New("only the agent of a conversation of kamar's app or of a kamar task publishes pages: " +
				"name the task in task")
		}
	}
	p, err := s.Store.PublishPage(in.ID, in.Title, chat, task, files)
	if err != nil {
		return nil, err
	}
	return s.pageView(p), nil
}

func listPages(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var in struct {
		Chat string `json:"chat"`
		Task string `json:"task"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	ps, err := s.Store.Pages(in.Chat, in.Task)
	if err != nil {
		return nil, err
	}
	out := make([]pageView, len(ps))
	for i, p := range ps {
		out[i] = s.pageView(p)
	}
	return map[string]any{"pages": out}, nil
}

func pageComments(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var in struct {
		ID    string `json:"id"`
		After int64  `json:"after"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	p, err := s.Store.GetPage(in.ID)
	if err != nil {
		return nil, err
	}
	if own := s.task(ctx); own != "" && p.Task != own {
		return nil, fmt.Errorf("%w %s", store.ErrNoPage, in.ID)
	}
	all, err := s.Store.PageComments(p.ID)
	if err != nil {
		return nil, err
	}
	out := []store.PageComment{}
	for _, c := range all {
		if c.ID > in.After {
			out = append(out, c)
		}
	}
	return map[string]any{"page": s.pageView(p), "comments": out}, nil
}
