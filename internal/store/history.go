package store

import (
	"encoding/json"
	"fmt"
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

// PullsWhole are the pull requests of refs kamar follows, with their texts.
func (s *Store) PullsWhole(refs []PullRef) ([]Pull, error) {
	return many(s.read, `SELECT `+pullColumns+` FROM json_each(?) r CROSS JOIN pulls ON repo = r.value ->> '$.repo' AND number = r.value ->> '$.number'`,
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

// TasksNamed are the tasks of ids, as a list gives them.
func (s *Store) TasksNamed(ids []string) ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE id IN (SELECT value FROM json_each(?))`, scanLine, jsonList(ids))
}

// TasksAgain are, by the id of each of the tasks of ids, those that did the same work and were done after it ended: with
// its text or for its issue, in its repository. The next time of a scheduled task is not the same work, nor is that of a
// guard but for its issue. One with none is not in it.
func (s *Store) TasksAgain(ids []string) (map[string][]string, error) {
	pairs, err := many(s.read, `SELECT f.id, t.id FROM tasks f JOIN tasks t ON t.state = ? AND t.source = f.source AND t.finished_at > f.finished_at AND t.schedule = ''
		AND (t.text = f.text AND t.guard = '' OR f.issue != '' AND t.issue = f.issue OR f.own_issue != '' AND t.own_issue = f.own_issue)
		WHERE f.id IN (SELECT value FROM json_each(?)) ORDER BY t.finished_at`, func(row scanner) ([2]string, error) {
		var p [2]string
		return p, row.Scan(&p[0], &p[1])
	}, Done, jsonList(ids))
	out := map[string][]string{}
	for _, p := range pairs {
		out[p[0]] = append(out[p[0]], p[1])
	}
	return out, err
}

// PullSaid is what a pull request says of itself: the summary of its brief or, with none, its description.
type PullSaid struct{ Summary, Body string }

// PullsSay is what each of the pull requests of refs kamar follows says, by its repository and its number, as in acme/api#7.
func (s *Store) PullsSay(refs []PullRef) (map[string]PullSaid, error) {
	type said struct {
		of string
		PullSaid
	}
	all, err := many(s.read, `SELECT r.value ->> '$.repo', number, summary, CASE summary WHEN '' THEN body ELSE '' END FROM json_each(?) r CROSS JOIN
		(SELECT repo, number, COALESCE(CASE WHEN json_valid(brief) THEN json_extract(brief, '$.summary') END, '') summary,
			COALESCE(json_extract(pull, '$.body'), '') body FROM pulls) p ON p.repo = r.value ->> '$.repo' AND p.number = r.value ->> '$.number'`,
		func(row scanner) (said, error) {
			var repo string
			var number int
			var one said
			err := row.Scan(&repo, &number, &one.Summary, &one.Body)
			one.of = fmt.Sprintf("%s#%d", repo, number)
			return one, err
		}, jsonList(refs))
	out := map[string]PullSaid{}
	for _, one := range all {
		out[one.of] = one.PullSaid
	}
	return out, err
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
		UNION ALL SELECT COALESCE(MIN(at), '') FROM guard_runs WHERE at > '2000'
		UNION ALL SELECT COALESCE(MIN(ended_at), '') FROM pull_reviews WHERE state = 'done' AND ended_at > '2000'`, func(row scanner) (time.Time, error) {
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
