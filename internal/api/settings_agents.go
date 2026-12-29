package api

import "github.com/17tayyy/kamar/internal/settings"

// agentsView is how kamar's agents work and what they learn. Sources says whether the issues they prepare can come.
type agentsView struct {
	sectionView
	Sources sourcesView `json:"sources"`
}

func (seen settingsSeen) agents() agentsView {
	return agentsView{sectionView: seen.section(settings.SectionAgents), Sources: seen.sources}
}
