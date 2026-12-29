package api

import (
	"encoding/json"

	"github.com/17tayyy/kamar/internal/disk"
	"github.com/17tayyy/kamar/internal/store"
)

// diskView is the disk kamar's data folder is on, and whether little room is left on it.
type diskView struct {
	disk.Space
	Low bool `json:"low,omitempty"`
	// None says it has no room for new work, and Enough how much has to be free for the computer to get it again.
	None   bool  `json:"none,omitempty"`
	Enough int64 `json:"enough,omitempty"`
}

// stops has v say that its computer gets no work for want of room, by what it last measured.
func (v *diskView) stops(r store.NoRoom) {
	v.Total, v.Free, v.Low, v.None, v.Enough = r.Disk.Total, r.Disk.Free, true, true, r.Disk.Enough()
}

func diskViewOf(s *disk.Space) *diskView {
	if s == nil {
		return nil
	}
	return &diskView{Space: disk.Space{Total: s.Total, Free: s.Free}, Low: s.Low()}
}

// diskSaid is the disk a computer said it has, as the store keeps it, or nil when it says nothing of it.
func diskSaid(text string) *disk.Space {
	var s disk.Space
	if json.Unmarshal([]byte(text), &s) != nil || !s.Valid() {
		return nil
	}
	return &s
}

// keepDisk keeps what a computer says of its disk, nil from an older kamar, once it shows otherwise than what is kept,
// and says whether it did, for the apps to hear only of what they show.
func (s *Server) keepDisk(device string, now *disk.Space) (bool, error) {
	text, err := s.Store.MachineDisk(device)
	if err != nil {
		return false, err
	}
	was := diskSaid(text)
	if now != nil && !now.Valid() {
		now = nil
	}
	if now != nil {
		now = &disk.Space{Total: now.Total, Free: now.Free}
	}
	if now == nil {
		if was == nil {
			return false, nil
		}
		return true, s.Store.SetMachineDisk(device, "")
	}
	if was != nil && !disk.Differs(*was, *now) {
		return false, nil
	}
	data, err := json.Marshal(now)
	if err != nil {
		return false, err
	}
	return true, s.Store.SetMachineDisk(device, string(data))
}
