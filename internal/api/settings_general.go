package api

import "github.com/17tayyy/kamar/internal/settings"

// general is the language and the time zone and, folded, how changes look, kamar's updates, the chat and the review of
// the Inbox.
func (seen settingsSeen) general() sectionView { return seen.section(settings.SectionGeneral) }
