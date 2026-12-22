package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// inboxMarks is what the user read and took off in the inbox, the same on each of their devices.
func (s *Server) inboxMarks(w http.ResponseWriter, r *http.Request) {
	m, err := s.Store.Marks()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, m)
}

// markInbox keeps what the user read or took off in the inbox, or put back, and tells the other devices.
func (s *Server) markInbox(w http.ResponseWriter, r *http.Request) {
	var in store.MarkChange
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if len(in.Read)+len(in.Unread)+len(in.Gone)+len(in.Back) == 0 {
		fail(w, http.StatusBadRequest, errors.New("say which keys to mark: read, unread, gone or back"))
		return
	}
	if len(in.Read)+len(in.Unread)+len(in.Gone)+len(in.Back) > 2000 {
		fail(w, http.StatusBadRequest, errors.New("mark at most 2000 keys at once"))
		return
	}
	if err := s.Store.Mark(in, time.Now()); errors.Is(err, store.ErrMark) {
		fail(w, http.StatusBadRequest, err)
		return
	} else if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	m, err := s.Store.Marks()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, m)
}
