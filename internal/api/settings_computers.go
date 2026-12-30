package api

import (
	"context"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/settings"
	"github.com/17tayyy/kamar/internal/store"
)

// computersView is where the tasks run: kamar's server and the user's computers, each with its Claude accounts, in what
// order they take the tasks of any computer and the repositories each takes.
type computersView struct {
	sectionView
	Server   serverView     `json:"server"`
	Machines []computerView `json:"machines"`
	Places   []placeView    `json:"places"`
	// NeedsAccess says that a computer the desktop app connects needs an Access service token kamar does not keep yet.
	NeedsAccess bool `json:"needs_access,omitempty"`
}

// serverView is kamar's server, which runs up to Slots at once, 0 when it does not say, as it was started.
type serverView struct {
	Slots    int           `json:"slots"`
	Doing    []doingView   `json:"doing"`
	Waiting  int           `json:"waiting"`
	Memory   MemoryState   `json:"memory"`
	Disk     *diskView     `json:"disk,omitempty"`
	Accounts *accountsView `json:"accounts,omitempty"`
}

// computerView is one of the user's computers. Device is the paired device it is, to remove it.
type computerView struct {
	machineView
	Device string      `json:"device"`
	Doing  []doingView `json:"doing"`
}

// doingView is a task that runs, by its first line.
type doingView struct {
	ID   string `json:"id"`
	Task string `json:"task"`
}

func (s *Server) computersSection(ctx context.Context, seen settingsSeen) (computersView, error) {
	v := computersView{sectionView: seen.section(settings.SectionComputers), Machines: []computerView{}, Places: []placeView{}}
	machines, err := s.Store.Machines()
	if err != nil {
		return v, err
	}
	running, err := s.Store.Running()
	if err != nil {
		return v, err
	}
	waiting, err := s.Store.QueuedOn()
	if err != nil {
		return v, err
	}
	now := time.Now()
	places, err := s.Store.Places(now)
	if err != nil {
		return v, err
	}
	for _, p := range places {
		v.Places = append(v.Places, placeOf(p))
	}
	doing := func(machine string) []doingView {
		out := []doingView{}
		for _, t := range running {
			if t.Machine == machine {
				out = append(out, doingView{ID: t.ID, Task: firstLine(strings.TrimLeft(t.Text, "# \n"), 120)})
			}
		}
		return out
	}
	v.Server = serverView{Slots: s.Slots, Doing: doing(""), Waiting: waiting[""], Accounts: s.accountsOf("", "")}
	if s.Memory != nil {
		v.Server.Memory = s.Memory()
	}
	if s.Disk != nil {
		v.Server.Disk = diskViewOf(s.Disk())
	}
	if r, err := s.Store.NoRoomOn(store.ServerMachine); err != nil {
		return v, err
	} else if r != nil {
		if v.Server.Disk == nil {
			v.Server.Disk = &diskView{}
		}
		v.Server.Disk.stops(*r)
	}
	asks := ctx.Value(deviceKey{}).(store.Device)
	for _, m := range machines {
		c := computerView{machineView: s.machineNow(m, asks, now), Device: m.Device, Doing: doing(m.Name)}
		c.Running, c.Waiting = len(c.Doing), waiting[m.Name]
		v.Machines = append(v.Machines, c)
	}
	if s.Access != nil {
		_, kept := readServiceToken()
		v.NeedsAccess = !kept
	}
	return v, nil
}
