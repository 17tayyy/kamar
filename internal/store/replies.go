package store

import (
	"encoding/json"
	"time"

	"github.com/17tayyy/kamar/internal/github"
)

// Who had a task go on with Answer: the user, or kamar on its own.
const (
	ByUser  = "user"
	ByKamar = "kamar"
)

// Reply is one time a task that ended short went on: the state it had ended in, who had it go on and when. Round is
// the round its agent was to hear it in, counted from 1, the one after those the task had then; 0 when kamar did not
// keep it, before 2026-12-19. A round may never hear it, when the run is cut before it starts or only writes its pull
// request: the next time the task goes on is to the same round.
type Reply struct {
	Task  string
	After State
	By    string
	At    time.Time
	Round int
}

// toRound is the round, as Reply.Round counts it, that a task whose row this reads goes on to: the one after the rounds
// of its report.
const toRound = `1 + CASE WHEN json_valid(report) THEN COALESCE(json_array_length(report, '$.Rounds'), 0) ELSE 0 END`

func scanReply(row scanner) (Reply, error) {
	var r Reply
	var at string
	err := row.Scan(&r.Task, &r.After, &r.By, &at, &r.Round)
	r.At = parse(at)
	return r, err
}

// Replies are every time a task went on, by task, in order.
func (s *Store) Replies() (map[string][]Reply, error) {
	all, err := many(s.read, `SELECT task, after, by, at, round FROM task_replies ORDER BY seq`, scanReply)
	out := map[string][]Reply{}
	for _, r := range all {
		out[r.Task] = append(out[r.Task], r)
	}
	return out, err
}

// RepliesSince are the times the user had a task go on from since on, in order.
func (s *Store) RepliesSince(since time.Time) ([]Reply, error) {
	return many(s.read, `SELECT task, after, by, at, round FROM task_replies WHERE by = ? AND at >= ? ORDER BY seq`, scanReply, ByUser, fromStamp(since))
}

// RepliesOf are every time a task went on, in order.
func (s *Store) RepliesOf(task string) ([]Reply, error) {
	return many(s.read, `SELECT task, after, by, at, round FROM task_replies WHERE task = ? ORDER BY seq`, scanReply, task)
}

// AskedLast are the tasks of ids whose last run was for something the user asked, of those the store knows it of: they had
// it go on, or told it something while it worked, and kamar has not had it go on by itself since it was done with that.
// One kamar goes on with after a cut is still at what they asked.
func (s *Store) AskedLast(ids []string) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	list := jsonList(ids)
	asked, err := many(s.read, `SELECT task FROM (
			SELECT task, at, by != ? AS asked FROM task_replies WHERE (by != ? OR after = ?) AND task IN (SELECT value FROM json_each(?))
			UNION ALL SELECT task, at, 1 FROM task_messages WHERE sender = '' AND task IN (SELECT value FROM json_each(?)))
		GROUP BY task HAVING max(asked) AND max(CASE WHEN asked THEN at ELSE '' END) >= max(CASE WHEN asked THEN '' ELSE at END)`,
		func(row scanner) (string, error) {
			var id string
			return id, row.Scan(&id)
		}, ByKamar, ByKamar, Done, list, list)
	out := map[string]bool{}
	for _, id := range asked {
		out[id] = true
	}
	return out, err
}

// WentOnByUser is how many times the user had each task go on.
func (s *Store) WentOnByUser() (map[string]int, error) {
	return s.countByTask(`SELECT task, count(*) FROM task_replies WHERE by = ? GROUP BY task`, ByUser)
}

// MessageCounts is how many times the user said something to each task's agent while it worked.
func (s *Store) MessageCounts() (map[string]int, error) {
	return s.countByTask(`SELECT task, count(*) FROM task_messages WHERE sender = '' GROUP BY task`)
}

func (s *Store) countByTask(query string, args ...any) (map[string]int, error) {
	type count struct {
		task string
		n    int
	}
	all, err := many(s.read, query, func(row scanner) (count, error) {
		var c count
		return c, row.Scan(&c.task, &c.n)
	}, args...)
	out := map[string]int{}
	for _, c := range all {
		out[c.task] = c.n
	}
	return out, err
}

// Merges are when the pull requests kamar follows merged, by the task they came from and by their address, for the
// merged ones only.
func (s *Store) Merges() (byTask, byURL map[string]time.Time, err error) {
	type merge struct {
		task, url string
		at        time.Time
	}
	all, err := many(s.read, `SELECT task_id, pull FROM pulls WHERE json_extract(pull, '$.merged') IS NOT NULL`, func(row scanner) (merge, error) {
		var m merge
		var raw string
		if err := row.Scan(&m.task, &raw); err != nil {
			return m, err
		}
		var p github.Pull
		if err := json.Unmarshal([]byte(raw), &p); err != nil || p.Merged == nil {
			return m, err
		}
		m.url, m.at = p.URL, *p.Merged
		return m, nil
	})
	byTask, byURL = map[string]time.Time{}, map[string]time.Time{}
	for _, m := range all {
		if m.at.IsZero() {
			continue
		}
		if m.task != "" {
			byTask[m.task] = m.at
		}
		if m.url != "" {
			byURL[m.url] = m.at
		}
	}
	return byTask, byURL, err
}
