package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

func init() {
	tools = append(tools, tool{
		Name:  "pause_machine",
		Title: "Pause a computer",
		Description: "Pause one of the user's computers, the others and kamar's server going on: it starts no task until it is resumed " +
			"or its time is over. The tasks any computer may run go to the others, and those of only this one wait for it. Those it runs " +
			"end first, or, with stop, stop at once to free its memory and go on where they were, in their session, once it is resumed, " +
			"with nothing asked of the user. Pausing it again changes how. Only when the user asks, saying which of the two.",
		InputSchema: object([]string{"machine"}, map[string]any{
			"machine": str("The computer, by the name kamar gives it."),
			"stop":    boolean("Stop the tasks it runs now, to go on once it is resumed. Default false: they end first."),
			"for":     str("How long the pause lasts, such as 1h or 90m. Without it nor until, until someone resumes it."),
			"until": str("When the pause ends, instead of for: tomorrow, at 8:00; a time such as 18:30, the next time it is, both in the " +
				"user's time zone; or a date with its time and zone, as 2026-01-02T15:04:05+01:00."),
		}),
		Annotations: idempotent,
		run:         pauseMachine,
	}, tool{
		Name:        "resume_machine",
		Title:       "Resume a paused computer",
		Description: "End the pause of one of the user's computers: it takes tasks again, those its pause stopped go on. Only when the user asks.",
		InputSchema: object([]string{"machine"}, map[string]any{
			"machine": str("The computer, by the name kamar gives it."),
		}),
		Annotations: idempotent,
		run:         resumeMachine,
	})
}

// morning is the hour a pause until tomorrow ends.
const morning = 8

// PauseUntil is when a pause that starts at now ends, by how long it lasts or until when, as pause_machine takes them:
// in now's time zone, and never when both are empty.
func PauseUntil(now time.Time, lasts, until string) (time.Time, error) {
	lasts, until = strings.TrimSpace(lasts), strings.TrimSpace(until)
	switch {
	case lasts != "" && until != "":
		return time.Time{}, errors.New("say how long the pause lasts or until when, not both")
	case lasts != "":
		d, err := time.ParseDuration(lasts)
		if err != nil || d < time.Minute {
			return time.Time{}, fmt.Errorf("%q is not how long a pause lasts: give one such as 1h or 90m, of a minute or more", lasts)
		}
		return now.Add(d), nil
	case until == "":
		return time.Time{}, nil
	case strings.EqualFold(until, "tomorrow"):
		return time.Date(now.Year(), now.Month(), now.Day()+1, morning, 0, 0, 0, now.Location()), nil
	}
	if t, err := time.Parse("15:04", until); err == nil {
		at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if !at.After(now) {
			at = time.Date(now.Year(), now.Month(), now.Day()+1, t.Hour(), t.Minute(), 0, 0, now.Location())
		}
		return at, nil
	}
	at, err := time.Parse(time.RFC3339, until)
	if err != nil {
		return at, fmt.Errorf("%q is not when a pause ends: give tomorrow, a time such as 18:30, or a date such as 2026-01-02T15:04:05+01:00", until)
	}
	if !at.After(now) {
		return at, errors.New("the pause would be over already: give a time to come")
	}
	return at, nil
}

type machineState struct {
	Machine string              `json:"machine"`
	Paused  *store.MachinePause `json:"paused"`
	Note    string              `json:"note"`
}

// computer is the name of one of the user's computers that runs tasks, as they wrote it.
func (s *Server) computer(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errors.New("say which computer in machine")
	}
	machine, err := s.Machine(name)
	if err == nil && (machine == "" || machine == store.AnyMachine) {
		err = errors.New("only one of the user's computers is paused by its name: kamar pause, or the app, pauses the whole queue")
	}
	return machine, err
}

func pauseMachine(_ context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Machine string `json:"machine"`
		Stop    bool   `json:"stop"`
		For     string `json:"for"`
		Until   string `json:"until"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	name, err := s.computer(a.Machine)
	if err != nil {
		return nil, err
	}
	zone := time.Local
	if s.Config != nil {
		zone = s.Config.Get().Location()
	}
	until, err := PauseUntil(s.clock().In(zone), a.For, a.Until)
	if err != nil {
		return nil, err
	}
	if s.Config != nil && s.Config.Get().Strange.Zone != "" {
		// A date keeps the zone it was given with only while kamar does not know the user's.
		until = until.In(zone)
	}
	stopping, err := s.Store.PauseMachine(name, store.MachinePause{Until: until, Stop: a.Stop})
	if err != nil {
		return nil, err
	}
	p, _, err := s.Store.MachinePaused(name, s.clock())
	if err != nil {
		return nil, err
	}
	note := name + " is paused until it is resumed"
	if !until.IsZero() {
		note = name + " is paused until " + until.Format("Mon 2 Jan 15:04")
	}
	switch {
	case !a.Stop:
		note += ": the tasks it runs end first, and it starts no more"
	case stopping == 1:
		note += ": the task it runs stops now, and goes on there after"
	case stopping > 1:
		note += fmt.Sprintf(": the %d tasks it runs stop now, and go on there after", stopping)
	default:
		note += ": it starts no task"
	}
	return machineState{Machine: name, Paused: &p, Note: note}, nil
}

func resumeMachine(_ context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Machine string `json:"machine"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	name, err := s.computer(a.Machine)
	if err != nil {
		return nil, err
	}
	was, err := s.Store.ResumeMachine(name)
	if err != nil {
		return nil, err
	}
	note := name + " takes tasks again"
	if !was {
		note = name + " was not paused"
	}
	room, err := s.Store.NoRoomOn(name)
	if err != nil {
		return nil, err
	}
	if room != nil {
		if was {
			note = name + " is no longer paused"
		}
		note += ", but it still starts no task, as its disk has no room: " + room.Left()
	}
	return machineState{Machine: name, Note: note}, nil
}

// placeName is what kamar calls a computer, as a task keeps it.
func placeName(machine string) string {
	if machine == "" || machine == store.ServerMachine {
		return "kamar's server"
	}
	return machine
}

// noRoomLine is a computer whose disk has no room for new work, as status says it.
type noRoomLine struct {
	Machine string    `json:"machine"`
	Since   time.Time `json:"since"`
	Free    int64     `json:"free_bytes"`
	Total   int64     `json:"total_bytes"`
	Enough  int64     `json:"resumes_with_bytes"`
	Says    string    `json:"says"`
}

// withoutRoom are the computers whose disks have no room for new work now, kamar's server among them.
func (s *Server) withoutRoom() ([]noRoomLine, error) {
	rooms, err := s.Store.NoRooms()
	if err != nil {
		return nil, err
	}
	var out []noRoomLine
	for _, name := range slices.Sorted(maps.Keys(rooms)) {
		r := rooms[name]
		out = append(out, noRoomLine{Machine: name, Since: r.Since, Free: r.Disk.Free, Total: r.Disk.Total, Enough: r.Disk.Enough(), Says: r.Left()})
	}
	return out, nil
}

// pausedLine is a computer the user paused, as status says it.
type pausedLine struct {
	Machine string `json:"machine"`
	store.MachinePause
}

// pausedComputers are the user's computers that are paused now.
func (s *Server) pausedComputers() ([]pausedLine, error) {
	ms, err := s.Store.Machines()
	if err != nil {
		return nil, err
	}
	var out []pausedLine
	for _, m := range ms {
		p, paused, err := s.Store.MachinePaused(m.Name, s.clock())
		if err != nil {
			return nil, err
		}
		if paused {
			out = append(out, pausedLine{Machine: m.Name, MachinePause: p})
		}
	}
	return out, nil
}
