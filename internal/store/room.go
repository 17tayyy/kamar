package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/17tayyy/kamar/internal/disk"
)

// NoRoom says that the disk of one of the computers, or of kamar's server, has no room for new work: it gets no tasks nor
// checks until there is enough again, whether the user paused it or not. Disk is what was last measured of it, and Key
// tells this time from any other, the same for those that share the disk.
type NoRoom struct {
	Key   string     `json:"key"`
	Since time.Time  `json:"since"`
	Disk  disk.Space `json:"disk"`
}

// noRoom is the flag that keeps NoRoom, by the computer's name as MachineKey has it, for it to outlast any restart.
const noRoom = "no-room:"

// SetRoom takes what the computer called name, ServerMachine for kamar's server, has just measured of its disk, nil when
// it says nothing of it. It says whether the computer has no room for new work and whether that, or what is left while so,
// changed. The first goes by what was measured even when the database cannot be written, as on a full disk: with an error,
// what it could not keep is held in memory, and kept the next time it can.
func (s *Store) SetRoom(name string, now *disk.Space) (none, changed bool, err error) {
	s.room.Lock()
	defer s.room.Unlock()
	none = now != nil && now.None()
	was, err := s.noRoomOf(name)
	switch {
	case err != nil:
		return none, false, err
	case was == nil && (!none || now.Cleaning):
		// While kamar there makes room it gets nothing, and the user hears of it only if that was not enough.
		return none, false, s.keepRoom(name, nil, false)
	case now == nil || was != nil && now.Free >= now.Enough():
		return false, true, s.keepRoom(name, nil, true)
	}
	next := NoRoom{Disk: *now}
	next.Disk.Cleaning = false
	if was != nil {
		next.Key, next.Since = was.Key, was.Since
		if was.Disk.ID == next.Disk.ID && !disk.Differs(was.Disk, next.Disk) {
			return true, false, s.keepRoom(name, was, false)
		}
		return true, true, s.keepRoom(name, &next, true)
	}
	next.Since = time.Now().UTC()
	next.Key = AlertNoRoom + ":" + name + "@" + next.Since.Format(time.RFC3339Nano)
	others, err := s.noRooms()
	for _, o := range others {
		if o.Disk.ID != "" && o.Disk.ID == next.Disk.ID {
			next.Key, next.Since = o.Key, o.Since
		}
	}
	return true, true, errors.Join(err, s.keepRoom(name, &next, true))
}

// keepRoom keeps r of the computer called name, nil when it has room, when it is new or could not be kept before.
func (s *Store) keepRoom(name string, r *NoRoom, isNew bool) error {
	if _, held := s.unkept[name]; !held && !isNew {
		return nil
	}
	value := ""
	if r != nil {
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		value = string(data)
	}
	if err := s.SetFlag(noRoom+name, value); err != nil {
		if s.unkept == nil {
			s.unkept = map[string]*NoRoom{}
		}
		s.unkept[name] = r
		return fmt.Errorf("keeping how much room the disk of %s has: %w", name, err)
	}
	delete(s.unkept, name)
	return nil
}

func (s *Store) noRoomOf(name string) (*NoRoom, error) {
	if r, held := s.unkept[name]; held {
		return r, nil
	}
	value, _, err := s.Flag(noRoom + name)
	if err != nil || value == "" {
		return nil, err
	}
	var r NoRoom
	if json.Unmarshal([]byte(value), &r) != nil {
		return nil, nil
	}
	return &r, nil
}

func (s *Store) noRooms() (map[string]NoRoom, error) {
	kept, err := s.FlagsWith(noRoom)
	out := map[string]NoRoom{}
	for name, value := range kept {
		var r NoRoom
		if json.Unmarshal([]byte(value), &r) == nil {
			out[name] = r
		}
	}
	for name, r := range s.unkept {
		if delete(out, name); r != nil {
			out[name] = *r
		}
	}
	return out, err
}

// NoRooms are the computers whose disks have no room for new work, by their names, ServerMachine for kamar's server.
func (s *Store) NoRooms() (map[string]NoRoom, error) {
	s.room.Lock()
	defer s.room.Unlock()
	return s.noRooms()
}

// NoRoomOn says how the computer called name, ServerMachine for kamar's server, has no room for new work, nil when it has.
func (s *Store) NoRoomOn(name string) (*NoRoom, error) {
	s.room.Lock()
	defer s.room.Unlock()
	return s.noRoomOf(name)
}

// forgetRoom forgets that the computer called name had no room.
func (s *Store) forgetRoom(name string) error {
	s.room.Lock()
	defer s.room.Unlock()
	was, err := s.noRoomOf(name)
	if err != nil || was == nil {
		return err
	}
	return s.keepRoom(name, nil, true)
}

// roomAlerts are the alerts of the disks with no room, one for each disk, however many of the computers are on it. They
// come from what is measured, and so go on their own.
func (s *Store) roomAlerts() ([]Alert, error) {
	rooms, err := s.NoRooms()
	if err != nil {
		return nil, err
	}
	names := slices.SortedFunc(maps.Keys(rooms), func(a, b string) int {
		if a == ServerMachine || b == ServerMachine {
			return map[bool]int{true: -1, false: 1}[a == ServerMachine]
		}
		return strings.Compare(a, b)
	})
	var out []Alert
	at := map[string]int{}
	for _, name := range names {
		r := rooms[name]
		if i, ok := at[r.Key]; ok {
			out[i].Also = append(out[i].Also, name)
			continue
		}
		at[r.Key] = len(out)
		out = append(out, Alert{Key: r.Key, Kind: AlertNoRoom, Machine: machineOfKey(name), Fix: "room", Why: r.Left(), Since: r.Since, At: r.Since,
			Disk: &AlertDisk{Total: r.Disk.Total, Free: r.Disk.Free, Enough: r.Disk.Enough()}})
	}
	return out, nil
}

// Left says how much room is left, and with how much the computer gets work again.
func (r NoRoom) Left() string {
	return fmt.Sprintf("%s left of the %s of its disk, and it gets work again with %s", inGB(r.Disk.Free), inGB(r.Disk.Total), inGB(r.Disk.Enough()))
}

func inGB(bytes int64) string { return fmt.Sprintf("%.1f GB", float64(bytes)/(1<<30)) }

// IsFull says whether err is that the database could not be written for want of room on its disk.
func IsFull(err error) bool {
	var e *sqlite.Error
	if errors.As(err, &e) {
		return e.Code()&0xff == sqlite3.SQLITE_FULL || e.Code() == sqlite3.SQLITE_IOERR_SHMSIZE
	}
	return disk.IsFull(err)
}
