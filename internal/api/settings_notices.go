package api

import (
	"net/http"
	"strings"

	"github.com/17tayyy/kamar/internal/settings"
	"github.com/17tayyy/kamar/internal/store"
)

// noticesView is what kamar tells about and when, and what the device that asks needs to take notices.
type noticesView struct {
	sectionView
	Push pushView `json:"push"`
}

// noticesSection leaves out the list of the kinds of before, as each type has a switch of its own.
func (s *Server) noticesSection(seen settingsSeen, d store.Device) (noticesView, error) {
	push, err := s.pushOf(d)
	return noticesView{sectionView: seen.section(settings.SectionNotices, "notify.off"), Push: push}, err
}

// webhookHost is the server a webhook goes to: the rest of its address may carry a secret.
func webhookHost(address string) string {
	_, rest, _ := strings.Cut(address, "://")
	if i := strings.IndexAny(rest, `/?#\`); i >= 0 {
		rest = rest[:i]
	}
	return rest[strings.LastIndex(rest, "@")+1:]
}

type devicesView struct {
	Devices []deviceView `json:"devices"`
	// Computers are those that run tasks for kamar, each with a token as a device has.
	Computers []deviceView `json:"computers"`
}

func (s *Server) devicesSection(r *http.Request) (devicesView, error) {
	v := devicesView{Devices: []deviceView{}, Computers: []deviceView{}}
	all, err := s.devicesFor(r)
	if err != nil {
		return v, err
	}
	machines, err := s.Store.Machines()
	if err != nil {
		return v, err
	}
	works := map[string]string{}
	for _, m := range machines {
		works[m.Device] = m.Name
	}
	for _, d := range all {
		name, computer := works[d.ID]
		switch {
		case d.This:
			v.Devices = append([]deviceView{d}, v.Devices...)
		case computer:
			d.Name = name
			v.Computers = append(v.Computers, d)
		default:
			v.Devices = append(v.Devices, d)
		}
	}
	return v, nil
}
