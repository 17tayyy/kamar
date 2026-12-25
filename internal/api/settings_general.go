package api

import (
	"github.com/17tayyy/kamar/internal/desktop"
	"github.com/17tayyy/kamar/internal/settings"
	"github.com/17tayyy/kamar/internal/upgrade"
)

// generalView is the language and the time zone and, folded, how changes look, kamar's updates, the chat and the review
// of the Inbox; with the version that runs and the desktop app this kamar carries.
type generalView struct {
	sectionView
	// Update is the version that runs, and how kamar's updates of itself went.
	Update *upgrade.Status `json:"update,omitempty"`
	// Windows is none when this kamar was built without the desktop app.
	Windows *windowsApp `json:"windows,omitempty"`
}

type windowsApp struct {
	Version string `json:"version"`
}

func (s *Server) generalSection(seen settingsSeen) generalView {
	v := generalView{sectionView: seen.section(settings.SectionGeneral)}
	if s.Update != nil {
		u := s.Update()
		v.Update = &u
	}
	if _, version, ok := desktop.App(); ok {
		v.Windows = &windowsApp{Version: version}
	}
	return v
}
