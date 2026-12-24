package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

// userMCP answers one message of the Model Context Protocol from a Claude Code session of the user's, on any of their
// computers, with the tools kamar mcp serves: kamar's tasks, pull requests and releases, and work to queue, answer,
// stop or publish.
func (s *Server) userMCP(w http.ResponseWriter, r *http.Request) {
	if s.Tools == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("this kamar serves no tools"))
		return
	}
	ctx := mcp.WithSession(r.Context(), r.Header.Get(mcp.SessionHeader))
	if r.Header.Get(mcp.ChatHeader) != "" {
		ctx = mcp.WithChat(ctx)
	}
	if task := r.Header.Get(mcp.TaskHeader); task != "" {
		ctx = mcp.WithTask(ctx, task)
	}
	if d, ok := r.Context().Value(deviceKey{}).(store.Device); ok {
		_ = s.Store.TouchMachine(d.ID)
		ctx = mcp.WithMachine(ctx, d.Name)
	}
	// A call to show_file, or with captures, from another computer carries its files, of up to 10 MB in all, in base64.
	message, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	answer, err := s.Tools.Handle(ctx, message)
	switch {
	case err != nil:
		fail(w, http.StatusBadRequest, err)
		return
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
	if json.Unmarshal(message, &call) == nil && call.Method == "tools/call" && s.Tools.Writes(call.Params.Name) {
		s.Hub.Publish(Event{Type: "changed"})
	}
}
