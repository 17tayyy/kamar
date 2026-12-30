package store

import (
	"database/sql"
	"errors"
)

// GuardTimes returns the latest limit times a guard went off, newest first, but for those that wait for its cap: the runs
// of one incident are one time, and come all of them.
func (s *Store) GuardTimes(id string, limit int) ([]GuardRun, error) {
	const time = `CASE incident WHEN '' THEN 'run:' || seq ELSE incident END`
	return many(s.read, `SELECT `+guardRunColumns+` FROM guard_runs WHERE guard = ? AND outcome != ? AND `+time+` IN (
		SELECT `+time+` FROM guard_runs WHERE guard = ? AND outcome != ? GROUP BY 1 ORDER BY MAX(seq) DESC LIMIT ?) ORDER BY seq DESC`,
		scanGuardRun, id, GuardWaiting, id, GuardWaiting, limit)
}

// LastScheduleTask is the id of the last task a scheduled task made, or "": while it has not ended, it makes no other.
func (s *Store) LastScheduleTask(id string) (string, error) {
	var task string
	err := s.read.QueryRow(`SELECT task FROM schedule_runs WHERE schedule = ? AND task != '' ORDER BY seq DESC LIMIT 1`, id).Scan(&task)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return task, err
}

// writtenStart is how much of what an agent wrote Written gives, in characters.
const writtenStart = 4000

// Written is the start of the report each task of ids ended with, by the task's id. It reads the whole of their reports,
// which may take megabytes: ask once for each.
func (s *Store) Written(ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	_, err := many(s.read, `SELECT id, CASE WHEN json_valid(report) THEN COALESCE(substr(report ->> '$.Written', 1, ?), '') ELSE '' END
		FROM tasks WHERE id IN (SELECT value FROM json_each(?))`, func(row scanner) (string, error) {
		var id, text string
		err := row.Scan(&id, &text)
		out[id] = text
		return id, err
	}, writtenStart, jsonList(ids))
	return out, err
}
