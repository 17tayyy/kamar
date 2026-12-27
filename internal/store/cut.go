package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/reason"
)

// ComputerBack is what kamar tells a task's agent as it goes on after the computer running it stopped answering.
const ComputerBack = "Kamar: the computer running you stopped answering before your last run finished, and it answers again. " +
	"Go on with what you were doing, from where you were, and end as you were asked to."

// toldBefore goes before what a task was told to go on with that its agent had not finished, as kamar tells it again
// once it goes on after its computer stopped, or on another computer.
const toldBefore = "\n\nWhat you were told before, which you had not finished:\n\n"

// wentOn marks the report of a task kamar queued again after the computer running it stopped, with how many rounds it
// had then, for as long as the run that goes on runs: Progress keeps it in that run's reports.
const wentOn = "KamarWentOn"

// cutReport is what kamar reads of the report of a run cut for its computer's sake, to tell whether its task goes on
// by itself.
type cutReport struct {
	Rounds []struct {
		Told  string
		Agent struct{ SessionID string }
	}
	NewAgent *struct{ After int }
	// Plan is what the task's planner made, with what the user answered it: the task its agent starts on, once ready.
	Plan *struct {
		Verdict string
		Answers []string
	}
	// Lost says why what its agent did is gone, as its worktree, so that it cannot go on in it.
	Lost   string
	WentOn *int `json:"KamarWentOn"`
}

// session says whether an agent left a session to go on in, among the rounds of its own: those before a new agent,
// NewAgent.After of them, are another's.
func (c cutReport) session() bool {
	from := 0
	if c.NewAgent != nil {
		from = min(max(c.NewAgent.After, 0), len(c.Rounds))
	}
	for _, rd := range c.Rounds[from:] {
		if rd.Agent.SessionID != "" {
			return true
		}
	}
	return false
}

// again says whether kamar may have a task cut again go on by itself, once a round: not while its cut round is the
// one kamar already had go on, which the run that went on has as the round after the at it had then, or has not
// started yet. A run kamar had go on before wentOn lasted the run has only reply, ComputerBack, to say so, and the
// round its agent was told it in.
func (c cutReport) again(reply string) bool {
	at := -1
	switch {
	case c.WentOn != nil:
		at = *c.WentOn
	case strings.HasPrefix(reply, ComputerBack):
		at = len(c.Rounds)
		for i := len(c.Rounds) - 1; i >= 0; i-- {
			if strings.HasPrefix(c.Rounds[i].Told, ComputerBack) {
				at = i
				break
			}
		}
	}
	return at < 0 || len(c.Rounds) > at+1
}

// readCut reads a report of a cut run, which is empty when it was cut before it sent any.
func readCut(report json.RawMessage) (c cutReport, ok bool) {
	ok = len(report) == 0 || json.Unmarshal(report, &c) == nil
	return c, ok
}

// untouched says whether no agent worked on the task, so that it loses nothing by starting anew: its planner, if it has
// one, reads the issue again, but not once the user answered it, nor once it made the task, which is the task's text
// from then on.
func (c cutReport) untouched() bool {
	return len(c.Rounds) == 0 && c.NewAgent == nil && c.Lost == "" && (c.Plan == nil || c.Plan.Verdict != planReady && len(c.Plan.Answers) == 0)
}

// SecretStored starts what kamar tells a task that waited for a secret once the user stored it.
var SecretStored = reason.SecretStored.Text()

// saidByPerson says whether what a cut run never heard, as unfinished has it, is something a person said, which a task
// that starts anew would lose, and not only kamar telling it that the user moved it or stored its secret.
func saidByPerson(unheard string) bool {
	said := strings.TrimPrefix(strings.TrimPrefix(unheard, MovedOn), toldBefore)
	return said != "" && !reason.Tells(said, reason.SecretStored)
}

// planReady is the factory's PlanReady, the verdict of a planner that made its task.
const planReady = "ready"

// startedAnew says whether last, the last time a task went on, was kamar starting it anew after its computer cut it: to
// its first round, as one it has go on in its session goes to a later one.
func startedAnew(last Reply) bool {
	return last.By == ByKamar && last.After == Running && last.Round == 1
}

// unfinished is what the cut run was to go on with, reply, when none of its rounds from the one it went on to, round as
// Reply.Round counts it, heard it, as when it was cut before its agent started: the user's answer, or what kamar told
// it, which the run that goes on is told again, so that it is not lost. Of a reply kamar gave as it had the task go on
// before, after a cut or a pause, it is what kamar kept in it so.
func (c cutReport) unfinished(reply string, round int) string {
	said := strings.TrimSpace(reply)
	if said == "" {
		return ""
	}
	for _, rd := range c.Rounds[min(max(round-1, 0), len(c.Rounds)):] {
		// A new agent's first round is told what the agents before it never heard, too.
		if strings.Contains(rd.Told, said) {
			return ""
		}
	}
	if strings.HasPrefix(said, ComputerBack) || strings.HasPrefix(said, PausedBack) {
		_, kept, _ := strings.Cut(said, strings.TrimSpace(toldBefore))
		return strings.TrimSpace(kept)
	}
	return said
}

// cutRun takes back a task whose run its computer cut, with report, or the report it last sent when nil: as when that
// computer stopped answering, or kamar worker was stopped there, which why says, and only while still holds of it, a
// condition on the task's row with its args. A task whose agent left a session there goes back to the queue on that
// computer, for kamar, not a person, to have it go on in that session when it answers again, told so by
// ComputerBack, and told again what it was to go on with and never heard; once a round, as again says. One cut before
// its agent started, untouched and with nothing a person told it that it never heard, goes back to the queue there with
// no report nor reply, to start as a new one would; once, as startedAnew says. With no report, as its computer stopped
// answering, it keeps its lease, as that run may go on there: StillRuns has it run again. One that cannot waits for a
// person with a decision, saying why. It reports whether the task was still running so.
func (s *Store) cutRun(tx execer, id string, report json.RawMessage, why, still string, args ...any) (bool, error) {
	var had, reply, machine, ranOn string
	err := tx.QueryRow(`SELECT report, reply, machine, ran_on FROM tasks WHERE id = ? AND state = ? AND worker != '' AND `+still,
		append([]any{id, Running}, args...)...).Scan(&had, &reply, &machine, &ranOn)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	quiet := report == nil
	if quiet {
		report = json.RawMessage(had)
	}
	c, read := readCut(report)
	before, readBefore := readCut(json.RawMessage(had))
	there := ranOn == "" || ranOn == machine
	ok := read && there && c.session()
	if ok {
		if readBefore && before.WentOn != nil {
			// The report the run sends as it ends does not have the mark: the one kept of it does.
			c.WentOn = before.WentOn
		}
		ok = c.again(reply)
	}
	now := stamp(time.Now())
	if _, err := tx.Exec(`DELETE FROM live_changes WHERE task = ?`, id); err != nil {
		return false, err
	}
	var last Reply
	err = tx.QueryRow(`SELECT after, by, round FROM task_replies WHERE task = ? ORDER BY seq DESC LIMIT 1`, id).Scan(&last.After, &last.By, &last.Round)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	// queue has the task go back to the queue there, told reply, with set, SQL with its args, for its report and lease.
	queue := func(reply, set string, args ...any) (bool, error) {
		res, err := tx.Exec(`UPDATE tasks SET state = ?, reply = ?, error = '', stop_asked = '', stopped = '', finished_at = '', handed = '', `+worked+`,
			`+set+`, `+toNext+` WHERE id = ? AND state = ?`,
			slices.Concat([]any{Queued, reply, now}, args, []any{id, Running})...)
		if n, err := rows(res, err); err != nil || n == 0 {
			return false, err
		}
		_, err = tx.Exec(`INSERT INTO task_replies (task, after, by, at, round) VALUES (?, ?, ?, ?, ?)`, id, Running, ByKamar, now, len(c.Rounds)+1)
		return err == nil, err
	}
	unheard := c.unfinished(reply, last.Round)
	switch {
	case ok:
		back := ComputerBack
		if unheard != "" {
			back += toldBefore + unheard
		}
		return queue(back, `lease = '', report = json_set(?, '$.`+wentOn+`', ?)`, string(report), len(c.Rounds))
	case read && readBefore && there && c.untouched() && before.untouched() && !saidByPerson(unheard) && !startedAnew(last):
		return queue("", `lease = CASE WHEN ? THEN lease ELSE '' END, report = ''`, quiet)
	}
	res, err := tx.Exec(`UPDATE tasks SET state = ?, error = ?, finished_at = ?, reply = '', stopped = `+kamarStop+`, `+worked+`,
		report = ?, `+keepsWorktree+` WHERE id = ? AND state = ?`,
		NeedsHuman, why, now, PartWorker, now, why, now, waitsForPerson(report, why, machine, c, unheard, s.writing()), id, Running)
	n, err := rows(res, err)
	if err != nil || n == 0 {
		return false, err
	}
	return true, keepCost(tx, id)
}

// StillRuns has a task kamar queued to start anew, as the computer running it stopped answering, run there again as it
// did, once that computer, by the device worker, says that run goes on or how it went: nothing of it is lost, and it
// has not started anew. It reports whether it was so: not once the task started again, somebody stopped it or moved it
// to another computer, or the run said it was stopped. One kamar queued again as its computer had not said it got it
// runs there the same.
func (s *Store) StillRuns(id, worker string) (bool, error) {
	if ok, err := s.stillHas(id, worker); err != nil || ok {
		return ok, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var last Reply
	var seq int64
	var at string
	err = tx.QueryRow(`SELECT seq, after, by, at, round FROM task_replies WHERE task = ? ORDER BY seq DESC LIMIT 1`, id).
		Scan(&seq, &last.After, &last.By, &at, &last.Round)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !startedAnew(last) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	// The time at work the cut counted, up to at, is counted again as the run ends, from the same start. One the user left
	// to any computer runs on where it is.
	res, err := tx.Exec(`UPDATE tasks SET state = ?, lease = ?,
		worked = max(0, worked - max(0, CAST(round((julianday(?) - julianday(started_at)) * 86400) AS INTEGER))), `+keepsWorktree+`
		WHERE id = ? AND state = ? AND worker = ? AND worker != '' AND lease != '' AND report = '' AND reply = '' AND machine IN (ran_on, ?)`,
		Running, stamp(time.Now()), at, id, Queued, worker, AnyMachine)
	if n, err := rows(res, err); err != nil || n == 0 {
		return false, err
	}
	if _, err := tx.Exec(`DELETE FROM task_replies WHERE seq = ?`, seq); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// waitsForPerson is the report of a cut run, c as kamar reads it, whose task cannot go on by itself, which waits for a
// person with a decision instead: on how it goes on in its session on machine, when its agent left one there, with
// unheard, what it was to go on with and never heard. As the factory's own decisions, it has no Question: its agent
// asked nothing.
func waitsForPerson(report json.RawMessage, why, machine string, c cutReport, unheard string, w Writing) string {
	r := map[string]json.RawMessage{}
	if json.Unmarshal(report, &r) != nil || r == nil {
		r = map[string]json.RawMessage{}
	}
	for k, v := range map[string]any{"NeedsHuman": true, "Why": why, "Decision": cutStop(why, machine, c, unheard, w)} {
		r[k], _ = json.Marshal(v)
	}
	delete(r, wentOn)
	delete(r, "Question")
	data, _ := json.Marshal(r)
	return string(data)
}

// TakenBack says kamar took the task back from the computer that ran it, as that computer stopped answering or kamar
// worker was stopped there, and nobody has done anything with it since: it still waits for a person, or failed, with
// kamar's stop for that computer, where it was.
func (t Task) TakenBack() bool {
	return (t.State == NeedsHuman || t.State == Failed) && t.Stopped != nil && t.Stopped.By == StopByKamar &&
		t.Stopped.Name == PartWorker && t.Next == ""
}

// HeardLate says whether how a run that its computer ended after kamar took its task back says something kamar does
// not know: how the run really ended, as a run that went on while its computer was quiet, or that a person stopped
// kamar worker and the task with it. Not that it ended cancelled because kamar told it to stop, or because its
// computer stopped kamar worker, which is why kamar took it back. Once anyone did anything with the task, as a person
// who cancels it or has it go on, or once kamar queued it again, the run that ended says nothing; but for one queued to
// start anew, which StillRuns has run again.
func HeardLate(t Task, state State, failure string) bool {
	return t.TakenBack() && (state != Cancelled || reason.Is(failure, reason.WorkerStoppedByHand))
}

// cutDecision is a decision of kamar's own, as factory.Decision reads it, for a task its computer cut that cannot go
// on by itself; store does not know the factory, and the factory's tests check the two agree.
type cutDecision struct {
	Question    string      `json:"question"`
	Context     string      `json:"context,omitempty"`
	Options     []cutOption `json:"options"`
	Recommended int         `json:"recommended"`
}

type cutOption struct {
	Label  string `json:"label"`
	Effect string `json:"effect"`
	Do     string `json:"do,omitempty"`
	Say    string `json:"say,omitempty"`
}

// CutGoOn is what the agent of a task its computer cut twice in a round hears, after the user's choice, when a person
// has it go on where it was.
const CutGoOn = "Go on with what you were doing, from where you were, and end as you were asked to."

// LostWorktree says, in a report's Lost, that the worktree in dir is gone from the computer that ran the task.
func LostWorktree(dir string) string { return lostWorktree + dir + lostGone }

const (
	lostWorktree = "its worktree, "
	lostGone     = ", is gone from the computer that ran it"
	// LostNoWorktree says, in a report's Lost, that the computer that ran the task has no worktree of it.
	LostNoWorktree = "it has no worktree on the computer that ran it"
)

// lostWords is what a report's Lost says, in Spanish when es says so; as it is when kamar does not write it now.
func lostWords(lost string, es bool) string {
	if !es {
		return lost
	}
	if lost == LostNoWorktree {
		return "no tiene worktree en el ordenador que lo ejecutaba"
	}
	dir, ok := strings.CutPrefix(lost, lostWorktree)
	if dir, gone := strings.CutSuffix(dir, lostGone); ok && gone {
		return "su worktree, " + dir + ", ya no está en el ordenador que lo ejecutaba"
	}
	return lost
}

// Writing is how kamar writes to the user: in Spanish, or in English, and with the times of Zone, UTC when nil.
type Writing struct {
	Spanish bool
	Zone    *time.Location
}

func (w Writing) pick(en, es string) string {
	if w.Spanish {
		return es
	}
	return en
}

// why says a reason of kamar's to the user, or as it is when it is none.
func (w Writing) why(why string) string {
	said := reason.Words(why, w.Spanish, func(at string) string {
		when, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return at
		}
		zone := w.Zone
		if zone == nil {
			zone = time.UTC
		}
		return when.In(zone).Format("2006-01-02 15:04")
	})
	if said == "" {
		return why
	}
	return said
}

// sentence is why as a sentence starts, unless it starts with a name: kamar's, or that of the computer.
func sentence(why, machine string) string {
	if strings.HasPrefix(why, "kamar") || machine != "" && strings.HasPrefix(why, machine) {
		return why
	}
	first, n := utf8.DecodeRuneInString(why)
	if n == 0 {
		return why
	}
	return string(unicode.ToUpper(first)) + why[n:]
}

// writing is how kamar writes now, in English when nobody said.
func (s *Store) writing() Writing {
	if s.Writes == nil {
		return Writing{}
	}
	return s.Writes()
}

// cutStop is the decision of a task cut for why on machine, c as kamar reads its report, that cannot go on by itself:
// cut again in the round kamar had go on, which a person may have go on in its session, told again unheard, what it
// was to go on with and never heard; or with nothing to go on from, which says what it was told so. It is written as w
// says, but for what its agent hears.
func cutStop(why, machine string, c cutReport, unheard string, w Writing) cutDecision {
	why = w.why(why)
	if w.Spanish {
		why = sentence(why, machine)
	}
	where := w.pick("its computer", "su ordenador")
	if machine != "" {
		where = clipRunes(machine, 80)
	}
	look := cutOption{Label: w.pick("I'll look at it myself", "Lo miro yo"),
		Effect: w.pick("The work waits as it is; its agent goes on only with what you tell it.", "El trabajo espera como está; su agente solo sigue con lo que tú le digas."), Do: "look"}
	cancel := cutOption{Label: w.pick("Cancel the work", "Cancelar el trabajo"),
		Effect: w.pick("The work ends cancelled, with its worktree and branch left as they are.", "El trabajo acaba cancelado, y su worktree y su rama se quedan como están."), Do: "cancel"}
	told, say := "", CutGoOn
	if unheard != "" {
		told = w.pick(" It had not heard what it was told last: ", " No había oído lo último que se le dijo: ") + clipRunes(strings.Join(strings.Fields(unheard), " "), 200)
		say += toldBefore + unheard
	}
	switch {
	case !c.session():
		return cutDecision{
			Question: w.pick("The computer running it stopped before its agent started, so kamar has nothing to have it go on from. What now?",
				"El ordenador que lo ejecutaba se paró antes de que empezara su agente, así que kamar no tiene desde dónde seguir. ¿Qué hacemos?"),
			Context:     clipRunes(why+"."+told, 400),
			Options:     []cutOption{look, cancel},
			Recommended: 1,
		}
	case c.Lost != "":
		return cutDecision{
			Question: w.pick("The computer running it stopped, and what its agent did there is gone. What now?",
				"El ordenador que lo ejecutaba se paró, y lo que hizo allí su agente ya no está. ¿Qué hacemos?"),
			Context:     clipRunes(why+"; "+lostWords(c.Lost, w.Spanish)+w.pick(", so going on with it takes new work.", ", así que para seguir hace falta un trabajo nuevo.")+told, 400),
			Options:     []cutOption{look, cancel},
			Recommended: 1,
		}
	}
	return cutDecision{
		Question: w.pick("The computer running it stopped again in the round kamar had go on by itself. How does the work go on?",
			"El ordenador que lo ejecutaba se volvió a parar en la ronda con la que kamar ya había seguido solo. ¿Cómo sigue el trabajo?"),
		Context: clipRunes(why+w.pick(". kamar has work go on by itself once a round; what its agent did is still on ",
			". kamar sigue solo con un trabajo una vez por ronda; lo que hizo su agente sigue en ")+where+"."+told, 400),
		Options: []cutOption{
			{Label: w.pick("Go on where it was", "Seguir donde estaba"),
				Effect: fmt.Sprintf(w.pick("Its agent goes on in its session on %s once that computer answers again.", "Su agente sigue en su sesión en %s cuando ese ordenador vuelva a responder."), where),
				Do:     "go_on", Say: say},
			look,
			cancel,
		},
		Recommended: 1,
	}
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
