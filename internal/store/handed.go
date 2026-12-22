package store

import (
	"encoding/json"
	"time"
)

// A task is handed to a computer in the answer to its asking for work, which may never reach it. Until that computer
// says anything of the task, handed keeps what taking it changed, for it to go back to the queue as it was.

// handing keeps in handed what a claim changes of a task, and handedBack puts it back.
const (
	handing = `handed = json_object('machine', machine, 'reply', reply, 'ran_on', ran_on, 'started', started_at, 'first', first_started_at)`

	handedBack = `reply = json_extract(handed, '$.reply'), ran_on = json_extract(handed, '$.ran_on'),
		started_at = json_extract(handed, '$.started'), first_started_at = json_extract(handed, '$.first')`

	// unheard is a task handed to a computer that has said nothing of it, which nobody has asked to stop or move since.
	unheard = `state = 'running' AND worker != '' AND handed != '' AND stop_asked = '' AND moving = 0`

	// unhanded has such a task wait in the queue again as it did, where the user moved it meanwhile if they did.
	unhanded = `state = 'queued', pid = 0, machine = CASE next_machine WHEN '' THEN json_extract(handed, '$.machine') WHEN 'server' THEN '' ELSE next_machine END,
		next_machine = '', ` + handedBack
)

// HandFor is ClaimFor for a task the computer called machine is told of in an answer it may never get: until its
// device worker says it runs it, as Renew and Received hear, Unreceived and Lapse have it go back to the queue as it
// was.
func (s *Store) HandFor(machine, worker string, still ...string) (Task, bool, error) {
	return s.claim(machine, worker, 0, still, true)
}

// Received records that the device worker has a task it was handed, as it says something of its run.
func (s *Store) Received(id, worker string) error {
	_, err := s.db.Exec(`UPDATE tasks SET handed = '' WHERE id = ? AND worker = ? AND state = ?`, id, worker, Running)
	return err
}

// Unreceived has the tasks handed to the device worker that it does not run, as running says when it asks for work
// again, go back to the queue as they were: the answer that handed them never reached it. It returns their ids.
func (s *Store) Unreceived(worker string, running []string) ([]string, error) {
	ids, err := json.Marshal(append([]string{}, running...))
	if err != nil {
		return nil, err
	}
	return many(s.db, `UPDATE tasks SET `+unhanded+`, lease = '', handed = '' WHERE worker = ? AND `+unheard+`
		AND id NOT IN (SELECT value FROM json_each(?)) RETURNING id`, func(row scanner) (string, error) {
		var id string
		return id, row.Scan(&id)
	}, worker, string(ids))
}

// lapseHanded has the tasks handed to computers that have said nothing at all since before go back to the queue. They
// keep their lease and what they ran with, for stillHas to have one run on whose computer got it after all.
func (s *Store) lapseHanded(before string) (int, error) {
	res, err := s.db.Exec(`UPDATE tasks SET `+unhanded+`, `+handing+` WHERE `+unheard+` AND lease < ?`, before)
	n, err := rows(res, err)
	return int(n), err
}

// stillHas has a task lapseHanded queued again run where it was handed, once the device worker says it runs it. It
// reports whether it was so: not once it started again, or somebody stopped, moved or changed it.
func (s *Store) stillHas(id, worker string) (bool, error) {
	res, err := s.db.Exec(`UPDATE tasks SET state = ?, lease = ?, machine = json_extract(handed, '$.machine'), `+handedBack+`, handed = ''
		WHERE id = ? AND state = ? AND worker = ? AND worker != '' AND lease != '' AND handed != ''
		AND machine IN (json_extract(handed, '$.machine'), ?)`, Running, stamp(time.Now()), id, Queued, worker, AnyMachine)
	n, err := rows(res, err)
	return n > 0, err
}
