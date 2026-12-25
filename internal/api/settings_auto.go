package api

import "github.com/17tayyy/kamar/internal/settings"

// autoSettings is what kamar does alone. Sources says whether the issues that start on their own can come.
type autoSettings struct {
	sectionView
	Sources sourcesView `json:"sources"`
	Pauses  pausesView  `json:"pauses"`
}

// pausesView is the percent of each window of the plan at which kamar starts no new task, 0 for one it does not stop at.
type pausesView struct {
	FiveHour int `json:"five_hour_percent"`
	Week     int `json:"week_percent"`
}

func (s *Server) autoSection(seen settingsSeen) autoSettings {
	p := s.limits()
	return autoSettings{sectionView: seen.section(settings.SectionAuto), Sources: seen.sources,
		Pauses: pausesView{FiveHour: percentOf(p.FiveHour), Week: percentOf(p.SevenDay)}}
}
