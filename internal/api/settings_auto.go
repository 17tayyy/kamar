package api

import "github.com/17tayyy/kamar/internal/settings"

// autoSettings is what kamar does alone. Sources says whether the issues that start on their own can come.
type autoSettings struct {
	sectionView
	Sources sourcesView `json:"sources"`
}

func (seen settingsSeen) auto() autoSettings {
	return autoSettings{sectionView: seen.section(settings.SectionAuto), Sources: seen.sources}
}
