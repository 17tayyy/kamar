package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// IssueState is how an issue of kamar's own stands, which its task says: open, with no task that goes on; running,
// while its task does or can go on, even if it failed; done, once its pull request merged, or its task ended well
// without one; or dropped by the user.
type IssueState string

const (
	IssueOpen    IssueState = "open"
	IssueRunning IssueState = "running"
	IssueDone    IssueState = "done"
	IssueDropped IssueState = "dropped"
)

// OwnIssue is an issue kept in kamar, for a project whose issues are not in Linear: what is to be done, defined before
// anyone starts on it. It has no task until it starts.
type OwnIssue struct {
	// Ref is three letters of its project's and a number, such as BLO-12, which never changes.
	Ref     string
	Title   string
	Text    string
	Files   []Capture
	Project string
	// Source is the repository it is for, empty while nobody said which of its project's.
	Source string
	// Priority is on Linear's scale: 0 none, 1 urgent, 2 high, 3 medium and 4 low.
	Priority   int
	Labels     []string
	Idea       string
	Definition Definition
	// Start, After, Machine, Placed and Demoted are those of a task of the backlog. After has tasks by their ids and
	// issues of kamar's own by their references.
	Start    Start
	After    []string
	Machine  string
	Placed   bool
	Position int
	Demoted  *Demotion
	// Task is the one that carries it out, or the last that did.
	Task    string
	State   IssueState
	Dropped time.Time
	Created time.Time
	Edited  time.Time
	edited  string
	// taskState is how its task is, and pull the address of the pull request that has; left is that address once the task was
	// removed.
	taskState  State
	pull, left string
}

// Definition is what an issue asks, in the sections of the task the planner writes.
type Definition struct {
	Why      string     `json:"why"`
	What     []string   `json:"what"`
	DoneWhen []Point    `json:"done_when"`
	Out      []string   `json:"out"`
	Decided  []Decision `json:"decided"`
}

// Point is one of those that say when an issue is done, and what proves it.
type Point struct {
	Point string `json:"point"`
	Proof string `json:"proof"`
}

// Who took a decision of an issue.
const (
	ByPerson = "person"
	ByAgent  = "agent"
)

// Decision is something decided in an issue, ByPerson or ByAgent.
type Decision struct {
	What string `json:"what"`
	By   string `json:"by"`
}

// Empty says nobody defined the issue yet.
func (d Definition) Empty() bool {
	return d.Why == "" && len(d.What)+len(d.DoneWhen)+len(d.Out)+len(d.Decided) == 0
}

// Whole says the definition is enough for an agent to start on without what the user wrote.
func (d Definition) Whole() bool { return d.Why != "" && len(d.What) > 0 && len(d.DoneWhen) > 0 }

// Tidy is the definition without blanks, or why it is none.
func (d Definition) Tidy() (Definition, error) {
	lines := func(list []string) []string {
		var out []string
		for _, l := range list {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
		return out
	}
	out := Definition{Why: strings.TrimSpace(d.Why), What: lines(d.What), Out: lines(d.Out)}
	for _, p := range d.DoneWhen {
		p = Point{Point: strings.TrimSpace(p.Point), Proof: strings.TrimSpace(p.Proof)}
		if p.Point == "" && p.Proof == "" {
			continue
		}
		if p.Point == "" || p.Proof == "" {
			return out, errors.New("each point of done_when says what is so when the issue is done, in point, and what proves it, in proof")
		}
		out.DoneWhen = append(out.DoneWhen, p)
	}
	for _, k := range d.Decided {
		if k.What = strings.TrimSpace(k.What); k.What == "" {
			continue
		}
		if k.By != ByPerson && k.By != ByAgent {
			return out, fmt.Errorf("decided %q: say who decided it in by, %s or %s", k.What, ByPerson, ByAgent)
		}
		out.Decided = append(out.Decided, k)
	}
	return out, nil
}

var ownRef = regexp.MustCompile(`^[A-Za-z]{3}-[0-9]+$`)

// OwnRef is a reference as kamar writes those of its own issues, and whether it may be one: Linear's look the same, so
// only the store says whether it is.
func OwnRef(ref string) (string, bool) {
	ref = strings.ToUpper(strings.TrimSpace(ref))
	return ref, ownRef.MatchString(ref)
}

// IsOwn says whether ref names an issue of kamar's own.
func (s *Store) IsOwn(ref string) bool {
	_, err := s.GetOwnIssue(ref)
	return err == nil
}

// The pull request is that of the task or, once it was removed, the one it left. Its address, .../owner/name/pull/12, gives
// the key of its table.
const (
	itsURL    = `coalesce(t.pr_url, i.pr_url)`
	itsNumber = `coalesce(t.pr_number, i.pr_number)`
)

const ownIssues = `SELECT i.ref, i.title, i.text, i.files, i.project, i.source, i.priority, i.labels, i.idea, i.definition, i.start_mode, i.after_items, i.machine,
		i.placed, i.position, i.demoted, i.task, i.done_at, i.dropped_at, i.created_at, i.edited,
		coalesce(t.state, ''), coalesce(t.wants_pr, 0), ` + itsURL + `, t.id IS NULL, coalesce(json_extract(p.pull, '$.merged'), '') != '',
		coalesce(json_extract(p.pull, '$.state'), '')
	FROM own_issues i LEFT JOIN tasks t ON i.task != '' AND t.id = i.task
	LEFT JOIN pulls p ON ` + itsURL + ` != '' AND p.number = ` + itsNumber + ` AND p.repo = replace(substr(substr(` + itsURL + `, instr(` + itsURL + `, '://') + 3),
		instr(substr(` + itsURL + `, instr(` + itsURL + `, '://') + 3), '/') + 1), '/pull/' || ` + itsNumber + `, '')`

const inOrder = ` ORDER BY i.position, i.created_at, i.rowid`

func scanOwnIssue(row scanner) (OwnIssue, error) {
	var i OwnIssue
	var files, labels, definition, after, demoted, done, dropped, created, prURL, prState string
	var task State
	var wantsPR, gone, merged bool
	err := row.Scan(&i.Ref, &i.Title, &i.Text, &files, &i.Project, &i.Source, &i.Priority, &labels, &i.Idea, &definition, &i.Start, &after, &i.Machine,
		&i.Placed, &i.Position, &demoted, &i.Task, &done, &dropped, &created, &i.edited, &task, &wantsPR, &prURL, &gone, &merged, &prState)
	if err != nil {
		return i, err
	}
	for from, into := range map[string]any{files: &i.Files, labels: &i.Labels, definition: &i.Definition, after: &i.After} {
		_ = json.Unmarshal([]byte(from), into)
	}
	if demoted != "" {
		var d Demotion
		if json.Unmarshal([]byte(demoted), &d) == nil {
			i.Demoted = &d
		}
	}
	i.taskState, i.pull = task, prURL
	if gone {
		i.left = prURL
	}
	i.Dropped, i.Created, i.Edited = parse(dropped), parse(created), parse(i.edited)
	switch {
	case dropped != "":
		i.State = IssueDropped
	case done != "" || merged:
		i.State = IssueDone
	default:
		i.State = stateByTask(task, wantsPR, prURL != "", prState == "closed")
	}
	return i, nil
}

// stateByTask is how an issue stands by its task, whose pull request did not merge: task is empty when it has none, or no
// longer.
func stateByTask(task State, wantsPR, hasPR, closed bool) IssueState {
	switch task {
	case "":
		// Its task, if it had one, was removed: only the pull request it left says more.
		if !hasPR {
			return IssueOpen
		}
	case Cancelled:
		return IssueOpen
	case Done:
		if !hasPR && !wantsPR {
			return IssueDone
		}
	case Queued, Running, Waiting, Backlog:
		return IssueRunning
	}
	if closed {
		return IssueOpen
	}
	return IssueRunning
}

// OwnIssues are all the issues of kamar's own, however they stand, in their order.
func (s *Store) OwnIssues() ([]OwnIssue, error) {
	return many(s.read, ownIssues+inOrder, scanOwnIssue)
}

// GetOwnIssue is the issue called ref, whatever case it is written in.
func (s *Store) GetOwnIssue(ref string) (OwnIssue, error) {
	name, ok := OwnRef(ref)
	if !ok {
		return OwnIssue{}, fmt.Errorf("%w: %s", ErrNoIssue, ref)
	}
	i, err := scanOwnIssue(s.read.QueryRow(ownIssues+` WHERE i.ref = ?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return i, fmt.Errorf("%w: %s", ErrNoIssue, name)
	}
	return i, err
}

// Reopened says the issue had a task that ended without getting in: it starts on its own only once the user says so again.
func (i OwnIssue) Reopened() bool { return i.State == IssueOpen && i.Task != "" }

// StartsAlone says whether the factory may start the issue without anyone starting it, manual being whether it takes
// what waits for the user too.
func (i OwnIssue) StartsAlone(manual bool) bool {
	return i.Start.Alone(manual) && (i.Start == Auto || !i.Reopened())
}

// checkOwn says what an issue lacks, or has wrong, to be kept.
func (s *Store) checkOwn(i *OwnIssue) error {
	if i.Title = strings.TrimSpace(i.Title); i.Title == "" {
		return errors.New("give the issue a title")
	}
	if i.Priority < 0 || i.Priority > 4 {
		return fmt.Errorf("priority %d: say 0 for none, 1 urgent, 2 high, 3 medium or 4 low", i.Priority)
	}
	var labels []string
	for _, l := range i.Labels {
		if l = strings.TrimSpace(l); l != "" && !slices.Contains(labels, l) {
			labels = append(labels, l)
		}
	}
	i.Labels = labels
	if i.Start != Auto {
		i.Start = Manual
	}
	var err error
	if i.Definition, err = i.Definition.Tidy(); err != nil {
		return err
	}
	i.After, err = s.checkAfter(i.Ref, i.After)
	return err
}

// AddOwnIssue keeps an issue, with the next number of its project, whose letters it chooses with the first one, away
// from those of taken, the teams of Linear kamar knows. It goes behind the ones of its priority: ranks are the
// priorities of the tasks of the backlog, by their ids. An issue made of an idea takes the idea out of the open ones.
func (s *Store) AddOwnIssue(i OwnIssue, taken []string, ranks map[string]int) (OwnIssue, error) {
	i.Ref = ""
	if i.Project == "" {
		return i, errors.New("an issue is of a project: say which")
	}
	if err := s.checkOwn(&i); err != nil {
		return i, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return i, err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	if i.Idea != "" {
		res, err := tx.Exec(`UPDATE ideas SET state = ?, edited = ? WHERE id = ? AND state = ?`, IdeaIssue, exactly(now), i.Idea, IdeaOpen)
		if err := affected(res, err, fmt.Errorf("%w: only an open idea can be made an issue", ErrState)); err != nil {
			return i, err
		}
	}
	if i.Ref, err = nextRef(tx, i.Project, taken); err != nil {
		return i, err
	}
	if _, err := tx.Exec(`INSERT INTO own_issues (ref, title, text, files, project, source, priority, labels, idea, definition, start_mode, after_items, machine, placed, created_at, edited)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, i.Ref, i.Title, i.Text, asJSON(i.Files), i.Project, i.Source, i.Priority, asJSON(i.Labels), i.Idea,
		definitionJSON(i.Definition), i.Start, idList(i.After), i.Machine, i.Placed, stamp(now), exactly(now)); err != nil {
		return i, err
	}
	if err := placeByPriority(tx, i.Ref, i.Priority, ranks); err != nil {
		return i, err
	}
	if err := tx.Commit(); err != nil {
		return i, err
	}
	return s.GetOwnIssue(i.Ref)
}

func definitionJSON(d Definition) string {
	data, _ := json.Marshal(d)
	return string(data)
}

// EditOwnIssue keeps what i says now of an open issue, how it starts included; one that says again how it starts is no
// longer demoted.
func (s *Store) EditOwnIssue(i OwnIssue) error {
	if err := s.checkOwn(&i); err != nil {
		return err
	}
	return s.whileOpen(i.Ref, func(tx *sql.Tx, now OwnIssue) error {
		if now.State != IssueOpen {
			return issueIs(now, "only an open issue can be edited")
		}
		_, err := tx.Exec(`UPDATE own_issues SET title = ?, text = ?, files = ?, project = ?, source = ?, priority = ?, labels = ?, definition = ?, start_mode = ?, after_items = ?,
		machine = ?, placed = ?, demoted = CASE WHEN start_mode = ? AND after_items = ? THEN demoted ELSE '' END, edited = ? WHERE ref = ?`,
			i.Title, i.Text, asJSON(i.Files), i.Project, i.Source, i.Priority, asJSON(i.Labels), definitionJSON(i.Definition), i.Start, idList(i.After), i.Machine, i.Placed,
			i.Start, idList(i.After), exactly(time.Now()), i.Ref)
		return err
	})
}

// whileOpen changes an issue by how it stands in the same transaction, for nothing, such as its task going on once more, to
// come in between.
func (s *Store) whileOpen(ref string, change func(tx *sql.Tx, now OwnIssue) error) error {
	name, ok := OwnRef(ref)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoIssue, ref)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now, err := ownIssueIn(tx, name)
	if err != nil {
		return err
	}
	if err := change(tx, now); err != nil {
		return err
	}
	return tx.Commit()
}

// ownIssueIn is the issue called ref as it stands in a transaction.
func ownIssueIn(tx *sql.Tx, ref string) (OwnIssue, error) {
	i, err := scanOwnIssue(tx.QueryRow(ownIssues+` WHERE i.ref = ?`, ref))
	if errors.Is(err, sql.ErrNoRows) {
		return i, fmt.Errorf("%w: %s", ErrNoIssue, ref)
	}
	return i, err
}

// issueIs is why nothing can be done to an issue as it stands.
func issueIs(i OwnIssue, why string) error {
	switch {
	case i.State == IssueRunning && i.left != "":
		return fmt.Errorf("%w: %s has a pull request open, %s, of a task that was removed, and %s", ErrState, i.Ref, i.left, why)
	case i.State == IssueRunning:
		return fmt.Errorf("%w: the task %s carries %s out, and %s", ErrState, i.Task, i.Ref, why)
	case i.State != IssueOpen:
		return fmt.Errorf("%w: %s is %s, and %s", ErrState, i.Ref, i.State, why)
	}
	return fmt.Errorf("%w: %s is open, and %s", ErrState, i.Ref, why)
}

// DropOwnIssue puts an open issue aside. One whose task goes on, or can, is not: its task is cancelled first or, once that is
// done, its pull request closed.
func (s *Store) DropOwnIssue(ref string) error {
	return s.whileOpen(ref, func(tx *sql.Tx, i OwnIssue) error {
		switch {
		case i.State == IssueRunning && i.left != "":
			return issueIs(i, "it can be dropped once that closes")
		case i.State == IssueRunning && i.taskState == Done && i.pull != "":
			return issueIs(i, "it can be dropped once its pull request, "+i.pull+", closes")
		case i.State == IssueRunning && i.taskState == Done:
			return issueIs(i, "it can be dropped once that task, which is done and has no pull request yet, is removed")
		case i.State == IssueRunning:
			return issueIs(i, "it can be dropped once that task is cancelled")
		case i.State != IssueOpen:
			return issueIs(i, "only an open issue can be dropped")
		}
		now := time.Now()
		_, err := tx.Exec(`UPDATE own_issues SET dropped_at = ?, edited = ? WHERE ref = ?`, stamp(now), exactly(now), i.Ref)
		return err
	})
}

// RestoreOwnIssue takes a dropped issue back, behind the ones of its priority as a new one.
func (s *Store) RestoreOwnIssue(ref string, ranks map[string]int) error {
	i, err := s.GetOwnIssue(ref)
	if err != nil {
		return err
	}
	if i.State != IssueDropped {
		return issueIs(i, "only a dropped issue can be taken back")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE own_issues SET dropped_at = '', edited = ? WHERE ref = ?`, exactly(time.Now()), i.Ref); err != nil {
		return err
	}
	if err := placeByPriority(tx, i.Ref, i.Priority, ranks); err != nil {
		return err
	}
	return tx.Commit()
}

// StartOwnIssue has i, an open issue as it was read, carried out: t, its task, is made in the queue with i's captures.
// It fails when the issue changed since it was read or has a task that goes on already, so that it never gets two. From then
// on only the user has it start again, should that task not get in.
func (s *Store) StartOwnIssue(i OwnIssue, t Task) (Task, error) {
	if i.State != IssueOpen {
		return t, issueIs(i, "only an open issue starts")
	}
	if i.Source == "" {
		return t, fmt.Errorf("%w: say first which repository %s is for", ErrState, i.Ref)
	}
	t.OwnIssue, t.State, t.Start, t.After, t.Files = i.Ref, Queued, Manual, nil, i.Files
	return s.insert(t, func(tx *sql.Tx, id string) error {
		now, err := ownIssueIn(tx, i.Ref)
		if err != nil {
			return err
		}
		// The task it had, cancelled when it was read, may go on once more.
		if now.State != IssueOpen {
			return issueIs(now, "only an open issue starts")
		}
		if now.Task != i.Task || now.edited != i.edited {
			return fmt.Errorf("%w: %s changed meanwhile", ErrState, i.Ref)
		}
		_, err = tx.Exec(`UPDATE own_issues SET task = ?, start_mode = ?, demoted = '' WHERE ref = ?`, id, Manual, i.Ref)
		return err
	})
}

// takeOver has the task id, made again of one that carried the issue ref out or going on once more, be the one that does, unless
// another one goes on with it, and says whether it is.
func takeOver(tx *sql.Tx, ref, id string) (bool, error) {
	i, err := ownIssueIn(tx, ref)
	if errors.Is(err, ErrNoIssue) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if i.State == IssueDropped {
		return false, nil
	}
	if i.Task == id && i.State != IssueOpen {
		return true, nil
	}
	if i.State == IssueRunning {
		if i.left != "" {
			return false, nil
		}
		var over bool
		if err := tx.QueryRow(`SELECT state IN (?, ?, ?) AND pr_url = '' FROM tasks WHERE id = ?`, NeedsHuman, NotDone, Failed, i.Task).Scan(&over); err != nil || !over {
			return false, err
		}
	} else if i.State != IssueOpen {
		return false, nil
	}
	_, err = tx.Exec(`UPDATE own_issues SET task = ?, start_mode = ? WHERE ref = ?`, id, Manual, ref)
	return true, err
}

// leaveIssue keeps in the issue of a task about to be removed what it still needs of it: that it did it, and its pull
// request.
func leaveIssue(tx *sql.Tx, id string) error {
	var ref, url string
	var number int
	err := tx.QueryRow(`SELECT own_issue, coalesce(pr_url, ''), coalesce(pr_number, 0) FROM tasks WHERE id = ?`, id).Scan(&ref, &url, &number)
	if errors.Is(err, sql.ErrNoRows) || err == nil && ref == "" {
		return nil
	}
	if err != nil {
		return err
	}
	i, err := ownIssueIn(tx, ref)
	if errors.Is(err, ErrNoIssue) || err == nil && i.Task != id {
		return nil
	}
	if err != nil {
		return err
	}
	// A cancelled task leaves nothing: its issue is open again whatever its pull request.
	if i.State == IssueOpen {
		url, number = "", 0
	}
	done := ""
	if i.State == IssueDone {
		done = stamp(time.Now())
	}
	_, err = tx.Exec(`UPDATE own_issues SET pr_url = ?, pr_number = ?, done_at = ? WHERE ref = ?`, url, number, done, i.Ref)
	return err
}

// DemoteOwnIssue is Demote for an issue of kamar's own.
func (s *Store) DemoteOwnIssue(ref string, d Demotion) (bool, error) {
	d.At = d.At.UTC().Truncate(time.Second)
	data, err := json.Marshal(d)
	if err != nil {
		return false, err
	}
	n, err := rows(s.db.Exec(`UPDATE own_issues SET start_mode = ?, demoted = ? WHERE ref = ? AND start_mode = ? AND dropped_at = ''`, Manual, string(data), ref, Auto))
	return n > 0, err
}

// waits is a task of the backlog or an open issue in the one order of what waits to start.
type waits struct {
	key   string
	issue bool
	at    int
	rank  int
}

// rankOf is where a priority goes, none being the last.
func rankOf(priority int) int {
	if priority < 1 || priority > 4 {
		return 5
	}
	return priority
}

// waitingInOrder are the tasks of the backlog and the open issues, in their one order. Those of scheduled tasks and guards
// go ahead of any priority.
func waitingInOrder(tx queries, ranks map[string]int) ([]waits, error) {
	type row struct {
		waits
		created string
	}
	tasks, err := many(tx, `SELECT id, position, created_at, schedule != '' OR guard != '' FROM tasks WHERE state = ? ORDER BY position, created_at, rowid`, func(r scanner) (row, error) {
		var w row
		var ahead bool
		err := r.Scan(&w.key, &w.at, &w.created, &ahead)
		if w.rank = rankOf(ranks[w.key]); ahead {
			w.rank = 0
		}
		return w, err
	}, Backlog)
	if err != nil {
		return nil, err
	}
	issues, err := many(tx, ownIssues+` WHERE i.dropped_at = ''`+inOrder, scanOwnIssue)
	if err != nil {
		return nil, err
	}
	for _, i := range issues {
		if i.State == IssueOpen {
			tasks = append(tasks, row{waits{i.Ref, true, i.Position, rankOf(i.Priority)}, stamp(i.Created)})
		}
	}
	slices.SortStableFunc(tasks, func(a, b row) int {
		if a.at != b.at {
			return a.at - b.at
		}
		return strings.Compare(a.created, b.created)
	})
	out := make([]waits, len(tasks))
	for i, t := range tasks {
		out[i] = t.waits
	}
	return out, nil
}

// PlaceOf is where a task of the backlog or an open issue is in the one order of both, from 0, or -1 when it does not wait.
func (s *Store) PlaceOf(key string) (int, error) {
	all, err := waitingInOrder(s.read, nil)
	return slices.IndexFunc(all, func(w waits) bool { return w.key == key }), err
}

func setOrder(tx *sql.Tx, all []waits, first int) error {
	for i, w := range all {
		if w.at == first+i {
			continue
		}
		query := `UPDATE tasks SET position = ? WHERE id = ?`
		if w.issue {
			query = `UPDATE own_issues SET position = ? WHERE ref = ?`
		}
		if _, err := tx.Exec(query, first+i, w.key); err != nil {
			return err
		}
	}
	return nil
}

// placeByPriority puts the issue ref behind the last of its priority or, without any, of those more urgent.
func placeByPriority(tx *sql.Tx, ref string, priority int, ranks map[string]int) error {
	all, err := waitingInOrder(tx, ranks)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(w waits) bool { return w.key == ref })
	if at < 0 {
		return nil
	}
	mine := all[at]
	all = slices.Delete(all, at, at+1)
	same, above := -1, -1
	for i, w := range all {
		if w.rank == mine.rank {
			same = i
		} else if w.rank < mine.rank {
			above = i
		}
	}
	if same < 0 {
		same = above
	}
	first := 1
	if len(all) > 0 {
		first = all[0].at
	}
	return setOrder(tx, slices.Insert(all, same+1, mine), first)
}

// MoveWaiting puts what waits to start, a task of the backlog by its id or an open issue by its reference, at index of
// the one order of both, from 0; one past the end puts it last.
func (s *Store) MoveWaiting(key string, index int) error {
	return s.moveWaiting(key, func([]waits) int { return index })
}

func (s *Store) moveWaiting(key string, to func(rest []waits) int) error {
	if ref, ok := OwnRef(key); ok {
		key = ref
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	all, err := waitingInOrder(tx, nil)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(w waits) bool { return w.key == key })
	if at < 0 {
		return fmt.Errorf("%w: only a task of the backlog, or an open issue, has a place in it", ErrBusy)
	}
	first, moved := all[0].at, all[at]
	all = slices.Delete(all, at, at+1)
	all = slices.Insert(all, min(max(to(all), 0), len(all)), moved)
	if err := setOrder(tx, all, first); err != nil {
		return err
	}
	return tx.Commit()
}

// nextRef is the reference of the next issue of a project.
func nextRef(tx *sql.Tx, project string, taken []string) (string, error) {
	var letters sql.NullString
	err := tx.QueryRow(`SELECT letters FROM issue_projects WHERE project = ?`, project).Scan(&letters)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if !letters.Valid {
		used, err := many(tx, `SELECT letters FROM issue_projects WHERE letters IS NOT NULL`, func(r scanner) (string, error) {
			var l string
			return l, r.Scan(&l)
		})
		if err != nil {
			return "", err
		}
		for _, t := range taken {
			used = append(used, strings.ToUpper(strings.TrimSpace(t)))
		}
		if letters.String = lettersFor(project, used); letters.String == "" {
			return "", errors.New("kamar has no three letters left for the project's issues")
		}
		if _, err := tx.Exec(`INSERT INTO issue_projects (project, letters) VALUES (?, ?) ON CONFLICT (project) DO UPDATE SET letters = excluded.letters`,
			project, letters.String); err != nil {
			return "", err
		}
	}
	var n int
	err = tx.QueryRow(`UPDATE issue_projects SET last = last + 1 WHERE project = ? RETURNING last`, project).Scan(&n)
	return fmt.Sprintf("%s-%d", letters.String, n), err
}

var plainLetters = strings.NewReplacer("Á", "A", "À", "A", "Ä", "A", "Â", "A", "Ã", "A", "É", "E", "È", "E", "Ë", "E", "Ê", "E", "Í", "I", "Ì", "I", "Ï", "I", "Î", "I",
	"Ó", "O", "Ò", "O", "Ö", "O", "Ô", "O", "Õ", "O", "Ú", "U", "Ù", "U", "Ü", "U", "Û", "U", "Ñ", "N", "Ç", "C")

// lettersFor are three letters for a project's issues that none of used are: the first three of its name, or else its
// first with others of it, in their order, or else its first ones with any.
func lettersFor(project string, used []string) string {
	var name []rune
	for _, r := range plainLetters.Replace(strings.ToUpper(project)) {
		if r <= unicode.MaxASCII && unicode.IsLetter(r) {
			name = append(name, r)
		}
	}
	free := func(l string) bool { return !slices.Contains(used, l) }
	for i := 1; i < len(name); i++ {
		for j := i + 1; j < len(name); j++ {
			if l := string([]rune{name[0], name[i], name[j]}); free(l) {
				return l
			}
		}
	}
	const abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	starts := []string{""}
	for n := 1; n <= min(len(name), 2); n++ {
		starts = append(starts, string(name[:n]))
	}
	slices.Reverse(starts)
	for _, start := range starts {
		all := []string{start}
		for len(all[0]) < 3 {
			var longer []string
			for _, a := range all {
				for _, r := range abc {
					longer = append(longer, a+string(r))
				}
			}
			all = longer
		}
		if i := slices.IndexFunc(all, free); i >= 0 {
			return all[i]
		}
	}
	return ""
}

// FollowProjects keeps the ideas and the issues with their projects, whose repositories projects says by their names
// now: one kamar knew by another name, as its repositories say, takes its ideas, its issues and its letters along.
func (s *Store) FollowProjects(projects map[string][]string) error {
	type known struct {
		project string
		sources []string
	}
	rows, err := many(s.read, `SELECT project, sources FROM issue_projects`, func(r scanner) (known, error) {
		var k known
		var sources string
		err := r.Scan(&k.project, &sources)
		_ = json.Unmarshal([]byte(sources), &k.sources)
		return k, err
	})
	if err != nil {
		return err
	}
	has := map[string]bool{}
	for _, k := range rows {
		has[k.project] = true
	}
	for _, k := range rows {
		if sources, ok := projects[k.project]; ok {
			if !slices.Equal(sources, k.sources) {
				if _, err := s.db.Exec(`UPDATE issue_projects SET sources = ? WHERE project = ?`, asJSON(sources), k.project); err != nil {
					return err
				}
			}
			continue
		}
		to := ""
		for name, sources := range projects {
			if slices.ContainsFunc(sources, func(src string) bool { return slices.Contains(k.sources, src) }) && (to == "" || name < to) {
				to = name
			}
		}
		if to == "" {
			continue
		}
		if err := s.renameProject(k.project, to, projects[to], has[to]); err != nil {
			return err
		}
		has[to] = true
	}
	return nil
}

func (s *Store) renameProject(from, to string, sources []string, has bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A project that has letters of its own keeps them, and what came with others keeps its references.
	if !has {
		if _, err := tx.Exec(`UPDATE issue_projects SET project = ?, sources = ? WHERE project = ?`, to, asJSON(sources), from); err != nil {
			return err
		}
	}
	now := exactly(time.Now())
	for _, table := range []string{"ideas", "own_issues"} {
		if _, err := tx.Exec(`UPDATE `+table+` SET project = ?, edited = ? WHERE project = ?`, to, now, from); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// KnowProject notes the repositories of a project that has an idea or an issue, for FollowProjects.
func (s *Store) KnowProject(project string, sources []string) error {
	if project == "" {
		return nil
	}
	_, err := s.db.Exec(`INSERT INTO issue_projects (project, sources) VALUES (?, ?) ON CONFLICT (project) DO UPDATE SET sources = excluded.sources
		WHERE sources != excluded.sources`, project, asJSON(sources))
	return err
}

// TeamsOfTasks are the keys of the teams of Linear whose issues kamar had tasks of.
func (s *Store) TeamsOfTasks() ([]string, error) {
	return many(s.read, `SELECT DISTINCT upper(substr(issue, 1, instr(issue, '-') - 1)) FROM tasks WHERE instr(issue, '-') > 1 AND instr(issue, '#') = 0`,
		func(r scanner) (string, error) {
			var t string
			return t, r.Scan(&t)
		})
}
