package store

import (
	"encoding/json"
	"time"
)

func nano(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseNano(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// endedAt is when a pull request merged, or else closed, as the index pulls_ended has it. One kamar read before it kept
// when they close has when it last changed.
const endedAt = `julianday(COALESCE(json_extract(pull, '$.merged'), json_extract(pull, '$.closed'), updated_at))`

// lightPull are pullColumns without the texts of a pull request, its description and its brief, which may be long.
const lightPull = `repo, json_remove(pull, '$.body'), files, task_id, '', '', ''`

// margin is how much more than asked the queries by time read, as SQLite compares them as fractions of a day: who reads
// what they give compares the times.
const margin = time.Second

// PullsEnded are the pull requests merged or closed from from until to, without their texts. It may also give a few of a
// moment before or after.
func (s *Store) PullsEnded(from, to time.Time) ([]Pull, error) {
	return many(s.read, `SELECT `+lightPull+` FROM pulls WHERE `+endedAt+` >= julianday(?) AND `+endedAt+` <= julianday(?)
		AND json_extract(pull, '$.state') != 'open' ORDER BY repo, number`, scanPull, nano(from.Add(-margin)), nano(to.Add(margin)))
}

// PullsMergedSince are the pull requests of a repository merged from from on, with their texts if whole. It may also give
// a few of a moment before.
func (s *Store) PullsMergedSince(repo string, from time.Time, whole bool) ([]Pull, error) {
	cols := lightPull
	if whole {
		cols = pullColumns
	}
	return many(s.read, `SELECT `+cols+` FROM pulls WHERE `+endedAt+` >= julianday(?) AND repo = ? AND json_extract(pull, '$.merged') IS NOT NULL
		ORDER BY updated_at DESC`, scanPull, nano(from.Add(-margin)), repo)
}

// PullRef names a pull request.
type PullRef struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// PullsNamed are the pull requests of refs kamar follows, without their texts.
func (s *Store) PullsNamed(refs []PullRef) ([]Pull, error) {
	return many(s.read, `SELECT `+lightPull+` FROM json_each(?) r CROSS JOIN pulls ON repo = r.value ->> '$.repo' AND number = r.value ->> '$.number'`,
		scanPull, jsonList(refs))
}

// PullsOfTasks are the pull requests that came from the tasks of ids, without their texts.
func (s *Store) PullsOfTasks(ids []string) ([]Pull, error) {
	return many(s.read, `SELECT `+lightPull+` FROM pulls WHERE task_id != '' AND task_id IN (SELECT value FROM json_each(?)) ORDER BY repo, number`,
		scanPull, jsonList(ids))
}

// TasksEnded are the tasks that ended from from until to, and, however they stand, those of ids and those whose pull
// request is at one of urls, as a list gives them, the oldest first. It may also give a few of a moment before or after.
func (s *Store) TasksEnded(from, to time.Time, ids, urls []string) ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state IN `+endedStates+` AND finished_at >= ? AND finished_at <= ?
		OR id IN (SELECT value FROM json_each(?)) OR pr_url != '' AND pr_url IN (SELECT value FROM json_each(?)) ORDER BY created_at, rowid`,
		scanLine, fromStamp(from), stamp(to.Add(margin)), jsonList(ids), jsonList(urls))
}

// TasksRan are the tasks that ended at from or after it and first started before to, the earliest first. One from before
// kamar kept when each first started goes by its last start.
func (s *Store) TasksRan(from, to time.Time) ([]Task, error) {
	const first = `COALESCE(NULLIF(first_started_at, ''), started_at)`
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE state IN `+endedStates+` AND finished_at >= ? AND started_at != '' AND `+first+` < ?
		ORDER BY `+first+`, rowid`, scanLine, fromStamp(from), stamp(to))
}

// TasksNamed are the tasks of ids, as a list gives them.
func (s *Store) TasksNamed(ids []string) ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE id IN (SELECT value FROM json_each(?))`, scanLine, jsonList(ids))
}

// AllReleases are the releases of all repositories without their notes, the newest first.
func (s *Store) AllReleases() ([]Release, error) {
	return many(s.read, `SELECT repo, name, at, pulls FROM releases ORDER BY at DESC, name DESC`, func(row scanner) (Release, error) {
		var r Release
		var at, pulls string
		if err := row.Scan(&r.Repo, &r.Name, &at, &pulls); err != nil {
			return r, err
		}
		r.At = parse(at)
		return r, json.Unmarshal([]byte(pulls), &r.Pulls)
	})
}

// HistoryFrom is when the first thing the history tells ended, zero when nothing has. What says it was before this
// century never kept when it was.
func (s *Store) HistoryFrom() (time.Time, error) {
	firsts, err := many(s.read, `SELECT COALESCE(MIN(finished_at), '') FROM tasks WHERE state IN `+endedStates+` AND finished_at > '2000'
		UNION ALL SELECT COALESCE(strftime('%Y-%m-%dT%H:%M:%SZ', MIN(`+endedAt+`)), '') FROM pulls WHERE `+endedAt+` > julianday('2000-01-01')
		UNION ALL SELECT COALESCE(MIN(at), '') FROM releases WHERE at > '2000'
		UNION ALL SELECT COALESCE(MIN(updated_at), '') FROM pages WHERE updated_at > '2000'
		UNION ALL SELECT COALESCE(MIN(at), '') FROM guard_runs WHERE at > '2000'`, func(row scanner) (time.Time, error) {
		var at string
		err := row.Scan(&at)
		return parseNano(at), err
	})
	var first time.Time
	for _, at := range firsts {
		if !at.IsZero() && (first.IsZero() || at.Before(first)) {
			first = at
		}
	}
	return first, err
}
