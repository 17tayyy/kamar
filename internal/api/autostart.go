package api

import (
	"net/http"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/queue"
)

// autostartView is whether the factory works alone and where the backlog stands to start: each task's outlook, in
// the backlog's order, the slots of each computer, and until when the plan holds the queue.
type autostartView struct {
	Settings config.Autostart `json:"settings"`
	queue.Look
}

func (s *Server) autostart() *queue.Autostart {
	if s.Autostart != nil {
		return s.Autostart
	}
	a := &queue.Autostart{Store: s.Store, Agents: 1}
	if s.Tools != nil {
		a.Pause = s.Tools.Limits()
	}
	if s.Config != nil {
		a.Settings = func() config.Autostart { return s.Config.Get().Autostart }
		a.Machine = func() string { return s.Config.Get().Machine }
		a.IssueTask, a.HasRepo = s.IssueTask, s.HasRepo
	}
	return a
}

func (s *Server) autostartNow(w http.ResponseWriter, r *http.Request) {
	look, err := s.autostart().Look(time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	v := autostartView{Look: look}
	if s.Config != nil {
		v.Settings = s.Config.Get().Autostart
	}
	reply(w, http.StatusOK, v)
}
