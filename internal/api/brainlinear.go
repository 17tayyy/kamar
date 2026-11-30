package api

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// brainLinear tells a computer without a Linear key of its own the Linear teams and where the issues it names stand,
// read with the server's key, so that it can check notes that cite them.
func (s *Server) brainLinear(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if len(in.IDs) > 1000 {
		fail(w, http.StatusBadRequest, errors.New("ask for at most 1000 issues at a time"))
		return
	}
	l, ok := s.Sources["linear"].(LinearIssues)
	if !ok || !l.Ready() {
		fail(w, http.StatusServiceUnavailable, errors.New("kamar's server has no Linear key: connect Linear in its settings"))
		return
	}
	c, err := l.client()
	if err != nil {
		fail(w, http.StatusServiceUnavailable, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	out := linearState{Issues: []linearIssue{}}
	if out.Teams, err = c.TeamKeys(ctx); err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	if len(in.IDs) > 0 {
		got, err := c.Closings(ctx, in.IDs)
		if err != nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
		for _, cl := range got {
			out.Issues = append(out.Issues, linearIssue{Identifier: cl.Identifier, State: cl.State, Type: cl.Type, ClosedAt: cl.ClosedAt})
		}
	}
	reply(w, http.StatusOK, out)
}

type linearState struct {
	Teams  []string      `json:"teams"`
	Issues []linearIssue `json:"issues"`
}

type linearIssue struct {
	Identifier string    `json:"identifier"`
	State      string    `json:"state"`
	Type       string    `json:"type"`
	ClosedAt   time.Time `json:"closed_at"`
}
