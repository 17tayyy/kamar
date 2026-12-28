package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/reason"
)

// MachinePause is a pause of one of the user's computers: it starts no task until Until, or until someone resumes it
// when that is zero. Stop says the tasks it ran were stopped at once, to go on there once it is resumed, rather than
// left to end.
type MachinePause struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until,omitzero"`
	Stop  bool      `json:"stop,omitempty"`
}

// PartPause is the part of kamar that stops the tasks of a computer the user paused.
const PartPause = "pause"

// PausedBack is what kamar tells the agent of a task that the pause of its computer stopped, as it goes on there.
const PausedBack = "Kamar: the user paused the computer running you before your last run finished, and it is resumed now. " +
	"Go on with what you were doing, from where you were, and end as you were asked to."

// machinePause is the flag that keeps the pause of a computer, by its name, for it to outlast any restart.
const machinePause = "machine-pause:"

// PauseMachine pauses the computer called name as p says, from now on, in place of any pause it had. With p.Stop it asks
// the tasks that run there to stop, and returns how many.
func (s *Store) PauseMachine(name string, p MachinePause) (int, error) {
	now := time.Now()
	p.Since = now.UTC().Truncate(time.Second)
	if !p.Until.IsZero() {
		if p.Until = p.Until.UTC(); !p.Until.After(now) {
			return 0, errors.New("the pause would be over already: give a time to come")
		}
	}
	data, err := json.Marshal(p)
	if err != nil {
		return 0, err
	}
	if err := s.SetFlag(machinePause+name, string(data)); err != nil {
		return 0, err
	}
	return s.StopPaused(name, now)
}

// ResumeMachine ends the pause of the computer called name, and reports whether it was paused.
func (s *Store) ResumeMachine(name string) (bool, error) {
	_, paused, err := s.MachinePaused(name, time.Now())
	if err != nil {
		return false, err
	}
	return paused, s.SetFlag(machinePause+name, "")
}

// MachinePaused is the pause of the computer called name at now, and whether it is paused.
func (s *Store) MachinePaused(name string, now time.Time) (MachinePause, bool, error) {
	value, _, err := s.Flag(machinePause + name)
	if err != nil || value == "" {
		return MachinePause{}, false, err
	}
	var p MachinePause
	if err := json.Unmarshal([]byte(value), &p); err != nil {
		return MachinePause{}, false, fmt.Errorf("the pause of %s: %w", name, err)
	}
	if p.over(now) {
		return MachinePause{}, false, nil
	}
	return p, true, nil
}

func (p MachinePause) over(now time.Time) bool { return !p.Until.IsZero() && !now.Before(p.Until) }

// EndPauses forgets the pauses whose time is over at now, and returns how many, for the apps to hear that they ended.
func (s *Store) EndPauses(now time.Time) (int, error) {
	pauses, err := s.FlagsWith(machinePause)
	if err != nil {
		return 0, err
	}
	ended := 0
	for name, value := range pauses {
		var p MachinePause
		if json.Unmarshal([]byte(value), &p) != nil || !p.over(now) {
			continue
		}
		// Only the one read: the user may have paused it again since.
		n, err := rows(s.db.Exec(`UPDATE flags SET value = '', updated_at = ? WHERE name = ? AND value = ?`, stamp(now), machinePause+name, value))
		if err != nil {
			return ended, err
		}
		ended += int(n)
	}
	return ended, nil
}

// StopPaused asks the tasks that run on the computer called name to stop when it is paused so at now, and returns how
// many it asked: also one that started as the user paused it. Those somebody stopped or moved already stay so.
func (s *Store) StopPaused(name string, now time.Time) (int, error) {
	p, paused, err := s.MachinePaused(name, now)
	if err != nil || !paused || !p.Stop {
		return 0, err
	}
	at := stamp(now)
	n, err := rows(s.db.Exec(`UPDATE tasks SET stop_asked = ?, stopped = `+kamarStop+` WHERE state = ? AND machine = ? AND worker != '' AND stop_asked = '' AND moving = 0`,
		at, PartPause, at, reason.ComputerPaused.Text("name", name), Running, name))
	return int(n), err
}

// pausing is a running task asked to stop for the pause of its computer, and by nobody since.
const pausing = `state = 'running' AND stop_asked != '' AND moving = 0 AND CASE WHEN json_valid(stopped) THEN json_extract(stopped, '$.by') = 'kamar'
	AND json_extract(stopped, '$.name') = '` + PartPause + `' ELSE 0 END`

// PauseAsked says whether a running task was asked to stop for the pause of its computer, to go on there later.
func (s *Store) PauseAsked(id string) (bool, error) {
	var n int
	err := s.read.QueryRow(`SELECT count(*) FROM tasks WHERE id = ? AND `+pausing, id).Scan(&n)
	return n > 0, err
}

// requeuePaused queues again, on its computer, a running task that stopped for the pause of it, with report, or the one
// it had when that one has fewer rounds, and reports whether it was so. It asks nobody anything: a task goes on in its
// session, told so by PausedBack and told again what it never heard, or with a new agent when it left none. It is not
// one of the times kamar has a task go on by itself after a cut, which cutRun counts, nor does it give it another.
func requeuePaused(tx execer, id string, report json.RawMessage) (bool, error) {
	var had, reply string
	err := tx.QueryRow(`SELECT report, reply FROM tasks WHERE id = ? AND `+pausing, id).Scan(&had, &reply)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	keep := json.RawMessage(had)
	before, _ := readCut(keep)
	c := before
	if ended, ok := readCut(report); ok && len(report) > 0 && len(ended.Rounds) >= len(before.Rounds) {
		keep, c = report, ended
	}
	var last Reply
	err = tx.QueryRow(`SELECT round FROM task_replies WHERE task = ? ORDER BY seq DESC LIMIT 1`, id).Scan(&last.Round)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	unheard := c.unfinished(reply, last.Round)
	anew := c.untouched() && !saidByPerson(unheard)
	switch {
	case anew:
		keep, reply = nil, ""
	case !c.session() && (c.NewAgent != nil || c.Plan != nil && c.Plan.Verdict != planReady):
		// The agent, or the planner, that was to start starts with what this one was to.
	default:
		reply = PausedBack
		if unheard != "" {
			reply += toldBefore + unheard
		}
	}
	var mark any
	if at := before.WentOn; at != nil && !anew {
		// The round that goes on is the one kamar already had go on, when it was that one.
		if mark = *at; len(c.Rounds) == *at+1 {
			mark = len(c.Rounds)
		}
	}
	now := stamp(time.Now())
	if _, err := tx.Exec(`UPDATE tasks SET state = ?, report = CASE WHEN ? IS NULL THEN ? ELSE json_set(?, '$.`+wentOn+`', ?) END, reply = ?,
		error = '', stop_asked = '', stopped = '', finished_at = '', lease = '', handed = '', pid = 0, `+worked+` WHERE id = ?`,
		Queued, mark, string(keep), string(keep), mark, reply, now, id); err != nil {
		return false, err
	}
	if !anew {
		if _, err := tx.Exec(`INSERT INTO task_replies (task, after, by, at, round) VALUES (?, ?, ?, ?, ?)`, id, Running, ByKamar, now, len(c.Rounds)+1); err != nil {
			return false, err
		}
	}
	_, err = tx.Exec(`DELETE FROM live_changes WHERE task = ?`, id)
	return err == nil, err
}

// PausedInQueue says whether a queued task waits to go on after the pause of its computer stopped it.
func (t Task) PausedInQueue() bool {
	return t.State == Queued && strings.HasPrefix(t.Reply, PausedBack) && !t.Moved()
}
