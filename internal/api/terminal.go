package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

// The user's sessions with Strange in Claude Code, in a terminal of one of their computers: kamar gives the session
// Strange's instructions, serves it Strange's tools over HTTP, and tells it before each message of the user's what
// happened since, as Strange hears it in the app.

func (s *Server) startTerminal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project string `json:"project"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	cfg := s.Strange.Config.Get()
	if in.Project != "" && len(cfg.ReposOf(in.Project)) == 0 {
		fail(w, http.StatusBadRequest, fmt.Errorf("kamar has no project named %q", in.Project))
		return
	}
	c, err := s.Strange.StartTerminal(writer(r), in.Project)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"conversation": c.ID, "system": s.Strange.System(c),
		"model": cfg.Strange.Model, "effort": cfg.Strange.Effort})
}

// terminal is the session a request names.
func (s *Server) terminal(w http.ResponseWriter, r *http.Request) (store.Conversation, bool) {
	c, err := s.Store.GetConversation(r.PathValue("id"))
	if err != nil || c.Kind != store.Terminal {
		fail(w, http.StatusNotFound, errors.New("no such session of Strange's in a terminal"))
		return c, false
	}
	return c, true
}

// terminalMCP answers one message of the Model Context Protocol from the session's Claude Code, with Strange's tools.
func (s *Server) terminalMCP(w http.ResponseWriter, r *http.Request) {
	c, ok := s.terminal(w, r)
	if !ok {
		return
	}
	message, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	srv := &mcp.Server{Store: s.Store, Config: s.Strange.Config, Version: s.Version, Strange: true, Terminal: true,
		Conversation: c.ID, Project: c.Project}
	answer, err := srv.Handle(r.Context(), message)
	switch {
	case err != nil:
		fail(w, http.StatusBadRequest, err)
	case answer == nil:
		w.WriteHeader(http.StatusAccepted)
	default:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(answer)
	}
	var call struct {
		Method string `json:"method"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	if err == nil && json.Unmarshal(message, &call) == nil && call.Method == "tools/call" && call.Params.Name == "propose" {
		s.Hub.Publish(Event{Type: "changed"})
	}
}

func (s *Server) terminalNews(w http.ResponseWriter, r *http.Request) {
	c, ok := s.terminal(w, r)
	if !ok {
		return
	}
	since, _ := strconv.Atoi(r.URL.Query().Get("since"))
	text, last, err := s.Strange.TerminalNews(c.ID, since)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"context": text, "seq": last})
}
