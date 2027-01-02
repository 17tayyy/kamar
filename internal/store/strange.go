package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// A conversation is a chat with Strange, a digest Strange wrote, or a session of the user's with Strange in Claude
// Code in a terminal of theirs, which kamar keeps only for its proposals and what came of them.
const (
	Chat     = "chat"
	Digest   = "digest"
	Terminal = "terminal"
)

// Conversation is one of Strange's: its kind, the name of the digest that made it when it is one, its title, the
// Claude Code session it goes on in, and the model and effort chosen for it, empty for the ones kamar.yaml gives.
type Conversation struct {
	ID      string
	Kind    string
	Digest  string
	Title   string
	Session string
	Model   string
	Effort  string
	Project string
	Pinned  bool
	Hidden  bool
	Created time.Time
	Updated time.Time
	// A session's: the repository and branch it works on, where it runs, its own branch, whether the code it started
	// from is someone else's, how its branch stands after its last turn, as JSON, and its pull request once published.
	Source    string
	Base      string
	Machine   string
	Branch    string
	Untrusted bool
	Changes   json.RawMessage
	PR        string
}

// Who says a message.
const (
	User    = "user"
	Strange = "strange"
	Kamar   = "kamar"
	// Agent is the agent of a session.
	Agent = "agent"
)

// Message is one turn of a conversation: the user's, Strange's, or a note of kamar's, such as what came of a
// proposal. Context, for the user's, is what they attached; Tools and Model, for Strange's, are the tools it used to
// answer and the model that answered, as Claude Code named it.
type Message struct {
	Seq     int
	Role    string
	Text    string
	At      time.Time
	Context json.RawMessage
	Tools   json.RawMessage
	Model   string
}

// ProposalState is where a proposal stands.
type ProposalState string

const (
	Pending  ProposalState = "pending"
	Approved ProposalState = "approved"
	Rejected ProposalState = "rejected"
	// Superseded is a proposal its task took the place of with a newer one, which carries its items, or whose items the
	// reviewer of the notes settled: the user did not decide it.
	Superseded ProposalState = "superseded"
)

// What an item proposes.
const (
	ItemTask    = "task"
	ItemStop    = "stop"
	ItemPublish = "publish"
	// ItemNote writes a note in the user's brain: a new one on a shelf, or over a note it names by its path.
	ItemNote = "note"
	// ItemIssue creates an issue the report of the task Target proposes, with Title, Body and Labels: on GitHub, in Repo,
	// when it is set, and in Linear, in Team, otherwise. Or one in Linear that fixes a defect of the code that task ran
	// into, with Shelf, Path and Note of the note that works around it: kamar keeps that note only once the user approves
	// the issue.
	ItemIssue = "issue"
)

// Item is one thing a proposal asks for: a task on a repository of kamar.yaml, by its owner/name and its source,
// made for a Linear issue when Issue is set, or stopping or publishing the task Target. On a note, Issue is the one the
// user approved that fixes what it works around, until which it is kept. Once decided, Kept says whether the user kept
// it, Outcome what came of it, and TaskID the task it queued.
type Item struct {
	Kind    string `json:"kind"`
	Repo    string `json:"repo,omitempty"`
	Source  string `json:"source,omitempty"`
	Issue   string `json:"issue,omitempty"`
	Task    string `json:"task,omitempty"`
	Base    string `json:"base,omitempty"`
	PR      bool   `json:"pr,omitempty"`
	Target  string `json:"target,omitempty"`
	Kept    bool   `json:"kept,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	TaskID  string `json:"task_id,omitempty"`
	// Assumed is what Strange filled in for a task that neither its issue nor the user said, for the user to check.
	Assumed string `json:"assumed,omitempty"`
	// Shelf, Path and Note are a note's: the shelf of a new one, the path of one it rewrites, and the note whole. Sha,
	// when set, is the version of the note the rewrite starts from: it is not written over a later one.
	Shelf string `json:"shelf,omitempty"`
	Path  string `json:"path,omitempty"`
	Note  string `json:"note,omitempty"`
	Sha   string `json:"sha,omitempty"`
	// Rename, on a note it rewrites, is the name the note takes after, with the links to it in other notes.
	Rename string `json:"rename,omitempty"`
	// Archive, on the note at Path, moves it into its shelf's archive instead of writing it; Note is the note as it is.
	Archive bool `json:"archive,omitempty"`
	// After, on a note it archives, is the note an item before it in the same proposal rewrites to take its place: it
	// is archived only once that one is written, in the same approval.
	After string `json:"after,omitempty"`
	// Mine, on a note, says it keeps what the user decided themselves, in their own words; Alone, that kamar decided it
	// for them, and Overturns, that it is the user's and goes against the note it rewrites.
	Mine      bool `json:"mine,omitempty"`
	Alone     bool `json:"alone,omitempty"`
	Overturns bool `json:"overturns,omitempty"`
	// Given, on a note a task learned, is the version of the brain the task had been given, when kamar kept it: what the
	// user says of a note while this waits is news to it.
	Given int64 `json:"given,omitempty"`
	// NoIssue, on a note, says the user turned down the issue that would fix what it works around, so that the note is
	// judged on its own.
	NoIssue bool `json:"no_issue,omitempty"`
	// Title, Body, Team and Labels are an issue's: its title, its text in Markdown, the key of its Linear team and the
	// names of its labels. Files are those the defect it fixes was found in, with or without a note that cites them. URL is
	// the issue kamar created, once approved.
	Title  string   `json:"title,omitempty"`
	Body   string   `json:"body,omitempty"`
	Team   string   `json:"team,omitempty"`
	Labels []string `json:"labels,omitempty"`
	Files  []string `json:"files,omitempty"`
	URL    string   `json:"url,omitempty"`
	// Reported, on an issue, says the report of its task, Target, proposes it, and not what the task learned: the next
	// report of that task takes its place.
	Reported bool `json:"reported,omitempty"`
	// TeamNamed, on an issue, says its Team is one its report names, other than the one Settings had for the repository.
	TeamNamed bool `json:"team_named,omitempty"`
	// Public says anyone will be able to read the issue where it is created, and Made how creating it goes, once approved.
	Public bool       `json:"public,omitempty"`
	Made   *IssueMade `json:"made,omitempty"`
}

// How creating an issue the user approved goes.
const (
	IssueWaits    = "waits"
	IssueCreating = "creating"
	IssueCreated  = "created"
	IssueFailed   = "failed"
	// IssueUnsure is one whose answer was lost: it may be there, so only the user has kamar try it again.
	IssueUnsure = "unsure"
	// IssueLeft is one the user left uncreated, with Maybe when it may be there.
	IssueLeft = "left"
)

// Why an issue was not created, or why kamar could not look for one that is unsure, for the app to say it in the user's
// language: with IssueRefused, Detail is what Linear or GitHub said.
const (
	IssueNoTeam   = "no_team"
	IssueNoLinear = "no_linear"
	IssueNoGitHub = "no_github"
	IssueMoved    = "moved"
	IssueRefused  = "refused"
	// IssueNoSuchTeam, IssueNotAllowed and IssuesOff are what Linear and GitHub refuse for most, and IssueUnreached that
	// neither took the request.
	IssueNoSuchTeam = "no_such_team"
	IssueNotAllowed = "not_allowed"
	IssuesOff       = "issues_off"
	IssueUnreached  = "unreached"
)

// IssueMade is how creating an issue went: Ref is the one created, and Missing the labels it could not take.
type IssueMade struct {
	State   string   `json:"state"`
	Ref     string   `json:"ref,omitempty"`
	Why     string   `json:"why,omitempty"`
	Detail  string   `json:"detail,omitempty"`
	Missing []string `json:"missing,omitempty"`
	// Again says the user had kamar try it again, and Maybe that an answer about it was lost: kamar looks for it before it
	// creates it.
	Again bool `json:"again,omitempty"`
	Maybe bool `json:"maybe,omitempty"`
}

// Proposal is work Strange proposes in a conversation, which runs only once the user approves it. Task is the task
// whose agent learned what it proposes, if any, and ReplacedBy the proposal that superseded it.
type Proposal struct {
	ID           string
	Conversation string
	Task         string
	ReplacedBy   string
	Why          string
	Items        []Item
	State        ProposalState
	Created      time.Time
	Decided      time.Time
	// Missed is when an issue the user approved was last not created, or its answer lost, until none is missing. Settled is
	// when the last of its issues was created, or the user left uncreated those that were missing.
	Missed  time.Time
	Settled time.Time
}

// Missing says whether the user approved an issue and it was not created, or kamar does not know.
func (it Item) Missing() bool {
	return it.Made != nil && (it.Made.State == IssueFailed || it.Made.State == IssueUnsure)
}

// InHand says whether kamar is to create an issue, or is creating it.
func (it Item) InHand() bool {
	return it.Made != nil && (it.Made.State == IssueWaits || it.Made.State == IssueCreating)
}

// Back says whether a proposal the user approved waits for them again, as some of its issues were not created. While kamar
// creates any it does not.
func (p Proposal) Back() bool {
	return !p.Missed.IsZero() && slices.ContainsFunc(p.Items, Item.Missing) && !slices.ContainsFunc(p.Items, Item.InHand)
}

// Brain says whether the proposal only changes the user's brain, which the reviewer of the notes settles.
func (p Proposal) Brain() bool {
	return !slices.ContainsFunc(p.Items, func(it Item) bool { return it.Kind != ItemNote })
}

// ErrDecided marks a proposal that is no longer pending.
var ErrDecided = errors.New("already decided")

// AddConversation starts a conversation and returns it with its new id.
func (s *Store) AddConversation(c Conversation) (Conversation, error) {
	if c.Kind == "" {
		c.Kind = Chat
	}
	c.Created = time.Now().UTC().Truncate(time.Second)
	c.Updated = c.Created
	var err error
	for range 5 {
		c.ID = newID()
		_, err = s.db.Exec(`INSERT INTO conversations (id, kind, digest, title, session, model, effort, project, created_at, updated_at, source, base, machine, untrusted)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.ID, c.Kind, c.Digest, c.Title, c.Session, c.Model, c.Effort, c.Project, stamp(c.Created), stamp(c.Updated), c.Source, c.Base, c.Machine, c.Untrusted)
		if err == nil || !isUnique(err) {
			break
		}
	}
	return c, err
}

const conversationColumns = `id, kind, digest, title, session, model, effort, project, pinned, archived, created_at, updated_at, source, base, machine, branch, untrusted, changes, pr`

func scanConversation(row scanner) (Conversation, error) {
	var c Conversation
	var created, updated, changes string
	err := row.Scan(&c.ID, &c.Kind, &c.Digest, &c.Title, &c.Session, &c.Model, &c.Effort, &c.Project, &c.Pinned, &c.Hidden, &created, &updated,
		&c.Source, &c.Base, &c.Machine, &c.Branch, &c.Untrusted, &changes, &c.PR)
	if changes != "" {
		c.Changes = json.RawMessage(changes)
	}
	c.Created, c.Updated = parse(created), parse(updated)
	return c, err
}

// GetConversation returns a conversation by its id, or by the start of it when only one conversation's id starts so.
func (s *Store) GetConversation(id string) (Conversation, error) {
	found, err := many(s.read, `SELECT `+conversationColumns+` FROM conversations WHERE id LIKE ? ESCAPE '\' LIMIT 2`, scanConversation, likePrefix(id))
	if err != nil {
		return Conversation{}, err
	}
	switch {
	case len(found) == 0 || id == "":
		return Conversation{}, fmt.Errorf("no such conversation: %s", id)
	case len(found) > 1:
		return Conversation{}, fmt.Errorf("more than one conversation starts with %s", id)
	}
	return found[0], nil
}

// Conversations returns the latest conversations, the most recently active first.
func (s *Store) Conversations(limit int) ([]Conversation, error) {
	return many(s.read, `SELECT `+conversationColumns+` FROM conversations ORDER BY updated_at DESC, rowid DESC LIMIT ?`, scanConversation, limit)
}

// ConversationQuery picks a page of conversations: those of a project, holding words in their title or messages,
// archived or not, pinned or not, after a cursor of the last page.
type ConversationQuery struct {
	Limit int
	// Kinds, when set, are the kinds of conversation listed: chat and digest for Strange's, session for sessions.
	Kinds    []string
	Project  string
	Words    string
	Archived bool
	// Pinned lists only the pinned conversations, all of them; otherwise only the others are listed, unless the
	// query searches, which looks through them all.
	Pinned bool
	// After is the cursor where the last page ended: the updated time and id of its last conversation.
	AfterUpdated time.Time
	AfterID      string
}

// ConversationPage is a page of conversations, the most recently active first.
func (s *Store) ConversationPage(q ConversationQuery) ([]Conversation, error) {
	where := []string{"archived = ?", "pinned = ?"}
	args := []any{q.Archived, q.Pinned}
	if q.Archived || (q.Words != "" && !q.Pinned) {
		where, args = where[:1], args[:1]
	}
	if q.Project != "" {
		where, args = append(where, "project = ?"), append(args, q.Project)
	}
	if len(q.Kinds) > 0 {
		where = append(where, "kind IN (?"+strings.Repeat(", ?", len(q.Kinds)-1)+")")
		for _, k := range q.Kinds {
			args = append(args, k)
		}
	}
	for _, w := range strings.Fields(q.Words) {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(w) + "%"
		where = append(where, `(title LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM messages m WHERE m.conversation = conversations.id AND m.text LIKE ? ESCAPE '\'))`)
		args = append(args, like, like)
	}
	if q.AfterID != "" {
		at := stamp(q.AfterUpdated)
		where, args = append(where, "(updated_at < ? OR (updated_at = ? AND id < ?))"), append(args, at, at, q.AfterID)
	}
	limit := q.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	args = append(args, limit)
	return many(s.read, `SELECT `+conversationColumns+` FROM conversations WHERE `+strings.Join(where, " AND ")+` ORDER BY updated_at DESC, id DESC LIMIT ?`, scanConversation, args...)
}

// SetPinned keeps a conversation at the top of the list, or lets it go back among the others.
func (s *Store) SetPinned(id string, pinned bool) error {
	res, err := s.db.Exec(`UPDATE conversations SET pinned = ? WHERE id = ?`, pinned, id)
	return affected(res, err, fmt.Errorf("no such conversation: %s", id))
}

// SetArchived takes a conversation out of the list, kept whole, or brings it back.
func (s *Store) SetArchived(id string, archived bool) error {
	res, err := s.db.Exec(`UPDATE conversations SET archived = ?, pinned = CASE WHEN ? THEN 0 ELSE pinned END WHERE id = ?`, archived, archived, id)
	return affected(res, err, fmt.Errorf("no such conversation: %s", id))
}

// DeleteConversation removes a conversation, its messages and the proposals in it that still wait for the user.
func (s *Store) DeleteConversation(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{`DELETE FROM messages WHERE conversation = ?`, `DELETE FROM proposals WHERE conversation = ? AND state = 'pending'`} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	res, err := tx.Exec(`DELETE FROM conversations WHERE id = ?`, id)
	if err := affected(res, err, fmt.Errorf("no such conversation: %s", id)); err != nil {
		return err
	}
	return tx.Commit()
}

// RenameProject moves the conversations of a project to its new name.
func (s *Store) RenameProject(from, to string) error {
	_, err := s.db.Exec(`UPDATE conversations SET project = ? WHERE project = ?`, to, from)
	return err
}

// SetSession keeps the Claude Code session a conversation goes on in.
func (s *Store) SetSession(id, session string) error {
	res, err := s.db.Exec(`UPDATE conversations SET session = ? WHERE id = ?`, session, id)
	return affected(res, err, fmt.Errorf("no such conversation: %s", id))
}

// SetModel chooses the model and effort a conversation goes on with; empty, the ones kamar.yaml gives.
func (s *Store) SetModel(id, model, effort string) error {
	res, err := s.db.Exec(`UPDATE conversations SET model = ?, effort = ? WHERE id = ?`, model, effort, id)
	return affected(res, err, fmt.Errorf("no such conversation: %s", id))
}

// SetTitle names a conversation.
func (s *Store) SetTitle(id, title string) error {
	res, err := s.db.Exec(`UPDATE conversations SET title = ? WHERE id = ?`, title, id)
	return affected(res, err, fmt.Errorf("no such conversation: %s", id))
}

// LastDigest is when the latest digest of a name was made, or of any name when name is empty; zero before any.
func (s *Store) LastDigest(name string) (time.Time, error) {
	var at sql.NullString
	err := s.read.QueryRow(`SELECT MAX(created_at) FROM conversations WHERE kind = ? AND (? = '' OR digest = ?)`, Digest, name, name).Scan(&at)
	return parse(at.String), err
}

// Say adds a message to the end of a conversation.
func (s *Store) Say(conversation, role, text string) (Message, error) {
	return s.AddMessage(conversation, Message{Role: role, Text: text})
}

// AddMessage adds a message to the end of a conversation, with what was attached to it or used to write it.
func (s *Store) AddMessage(conversation string, m Message) (Message, error) {
	m.At = time.Now().UTC().Truncate(time.Second)
	tx, err := s.db.Begin()
	if err != nil {
		return m, err
	}
	defer tx.Rollback()
	if err := tx.QueryRow(`SELECT COALESCE(MAX(seq), 0) + 1 FROM messages WHERE conversation = ?`, conversation).Scan(&m.Seq); err != nil {
		return m, err
	}
	if _, err := tx.Exec(`INSERT INTO messages (conversation, seq, role, text, at, context, tools, model) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		conversation, m.Seq, m.Role, m.Text, stamp(m.At), string(m.Context), string(m.Tools), m.Model); err != nil {
		return m, err
	}
	if _, err := tx.Exec(`UPDATE conversations SET updated_at = ? WHERE id = ?`, stamp(m.At), conversation); err != nil {
		return m, err
	}
	return m, tx.Commit()
}

// Messages returns the last messages of a conversation, in order.
func (s *Store) Messages(conversation string, limit int) ([]Message, error) {
	msgs, err := many(s.read, `SELECT seq, role, text, at, context, tools, model FROM messages WHERE conversation = ? ORDER BY seq DESC LIMIT ?`,
		func(row scanner) (Message, error) {
			var m Message
			var at, context, tools string
			err := row.Scan(&m.Seq, &m.Role, &m.Text, &at, &context, &tools, &m.Model)
			m.At = parse(at)
			if context != "" {
				m.Context = json.RawMessage(context)
			}
			if tools != "" {
				m.Tools = json.RawMessage(tools)
			}
			return m, err
		}, conversation, limit)
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	return msgs, err
}

// Propose keeps a pending proposal and returns it with its new id.
func (s *Store) Propose(p Proposal) (Proposal, error) {
	items, err := json.Marshal(p.Items)
	if err != nil {
		return p, err
	}
	p.State, p.Created = Pending, time.Now().UTC().Truncate(time.Second)
	for range 5 {
		p.ID = newID()
		_, err = s.db.Exec(`INSERT INTO proposals (id, conversation, task, why, items, state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			p.ID, p.Conversation, p.Task, p.Why, string(items), p.State, stamp(p.Created))
		if err == nil || !isUnique(err) {
			break
		}
	}
	return p, err
}

// ErrStale marks a change made on what is no longer so, as proposals of a task that changed since they were read.
var ErrStale = errors.New("changed meanwhile")

// PendingOf returns the proposals of a task that wait for the user, the oldest first.
func (s *Store) PendingOf(task string) ([]Proposal, error) {
	return many(s.read, `SELECT `+proposalColumns+` FROM proposals WHERE task = ? AND state = ? ORDER BY created_at, rowid`,
		scanProposal, task, Pending)
}

// ProposalsOf returns all the proposals of a task, the newest first.
func (s *Store) ProposalsOf(task string) ([]Proposal, error) {
	return many(s.read, `SELECT `+proposalColumns+` FROM proposals WHERE task = ? ORDER BY created_at DESC, rowid DESC`, scanProposal, task)
}

// ProposalsAfter returns the proposals made after one, of any task, the oldest first.
func (s *Store) ProposalsAfter(id string) ([]Proposal, error) {
	return many(s.read, `SELECT `+proposalColumns+` FROM proposals WHERE (created_at, rowid) > (SELECT created_at, rowid FROM proposals WHERE id = ?)
		ORDER BY created_at, rowid`, scanProposal, id)
}

// ReplacePending keeps p as the only pending proposal of its task, p.Task, in place of the proposals replaced, which
// it supersedes: a new one when p has no id, or one of them with p's items. replaced, with p's id, must be all the
// pending proposals of the task; when they are not, as when one was decided meanwhile, nothing changes and it returns
// ErrStale.
func (s *Store) ReplacePending(p Proposal, replaced []string) (Proposal, error) {
	if p.Task == "" {
		return p, errors.New("a proposal for a task needs its task")
	}
	items, err := json.Marshal(p.Items)
	if err != nil {
		return p, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id FROM proposals WHERE task = ? AND state = ?`, p.Task, Pending)
	if err != nil {
		return p, err
	}
	var pending []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return p, err
		}
		pending = append(pending, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return p, err
	}
	want := slices.Clone(replaced)
	if p.ID != "" {
		want = append(want, p.ID)
	}
	slices.Sort(pending)
	slices.Sort(want)
	if !slices.Equal(pending, want) {
		return p, fmt.Errorf("the proposals of task %s: %w", p.Task, ErrStale)
	}
	if p.ID != "" {
		if _, err := tx.Exec(`UPDATE proposals SET items = ? WHERE id = ?`, string(items), p.ID); err != nil {
			return p, err
		}
	} else {
		p.State, p.Created = Pending, time.Now().UTC().Truncate(time.Second)
		for range 5 {
			p.ID = newID()
			_, err = tx.Exec(`INSERT INTO proposals (id, conversation, task, why, items, state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				p.ID, p.Conversation, p.Task, p.Why, string(items), p.State, stamp(p.Created))
			if err == nil || !isUnique(err) {
				break
			}
		}
		if err != nil {
			return p, err
		}
	}
	for _, id := range replaced {
		if _, err := tx.Exec(`UPDATE proposals SET state = ?, replaced_by = ?, decided_at = ? WHERE id = ? AND state = ?`,
			Superseded, p.ID, stamp(time.Now()), id, Pending); err != nil {
			return p, err
		}
	}
	return p, tx.Commit()
}

// Prune takes out of the pending proposals each item out says goes, with by the proposal that takes its place, and
// the items that archive a note after one that goes. A proposal left with no items is superseded, by the proposal that
// took the place of the last item it lost, so that the user never decides it. It returns how many it superseded.
func (s *Store) Prune(out func(p Proposal, i int) (by string, gone bool)) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT `+proposalColumns+` FROM proposals WHERE state = ? ORDER BY created_at, rowid`, Pending)
	if err != nil {
		return 0, err
	}
	var ps []Proposal
	for rows.Next() {
		p, err := scanProposal(rows)
		if err != nil {
			rows.Close()
			return 0, err
		}
		ps = append(ps, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, p := range ps {
		var left []Item
		gone := map[string]bool{}
		replaced := ""
		for i, it := range p.Items {
			by, drop := out(p, i)
			if !drop {
				left = append(left, it)
				continue
			}
			if it.Path != "" {
				gone[it.Path] = true
			}
			replaced = by
		}
		if len(left) == len(p.Items) {
			continue
		}
		left = slices.DeleteFunc(left, func(it Item) bool { return it.After != "" && gone[it.After] })
		if len(left) == 0 {
			if _, err := tx.Exec(`UPDATE proposals SET state = ?, replaced_by = ?, decided_at = ? WHERE id = ? AND state = ?`,
				Superseded, replaced, stamp(time.Now()), p.ID, Pending); err != nil {
				return 0, err
			}
			n++
			continue
		}
		items, err := json.Marshal(left)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`UPDATE proposals SET items = ? WHERE id = ? AND state = ?`, string(items), p.ID, Pending); err != nil {
			return 0, err
		}
	}
	return n, tx.Commit()
}

// SettleItems takes out of a pending proposal the items done says were settled, as it gives them, with what came of each.
// They stay on a proposal nobody has to decide: this one, superseded, when they were all it had, or one of their own.
func (s *Store) SettleItems(id string, done func(Item) (Item, bool)) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := scanProposal(tx.QueryRow(`SELECT `+proposalColumns+` FROM proposals WHERE id = ? AND state = ?`, id, Pending))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var left, settled []Item
	for _, it := range p.Items {
		if was, ok := done(it); ok {
			settled = append(settled, was)
		} else {
			left = append(left, it)
		}
	}
	if len(settled) == 0 {
		return nil
	}
	kept, err := json.Marshal(settled)
	if err != nil {
		return err
	}
	now := stamp(time.Now())
	if len(left) == 0 {
		if _, err := tx.Exec(`UPDATE proposals SET state = ?, items = ?, decided_at = ? WHERE id = ?`, Superseded, string(kept), now, id); err != nil {
			return err
		}
		return tx.Commit()
	}
	waits, err := json.Marshal(left)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE proposals SET items = ? WHERE id = ?`, string(waits), id); err != nil {
		return err
	}
	for range 5 {
		_, err = tx.Exec(`INSERT INTO proposals (id, conversation, task, why, items, state, created_at, decided_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			newID(), p.Conversation, p.Task, p.Why, string(kept), Superseded, stamp(p.Created), now)
		if err == nil || !isUnique(err) {
			break
		}
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// SetProposalTask names the task of a proposal that had none.
func (s *Store) SetProposalTask(id, task string) error {
	res, err := s.db.Exec(`UPDATE proposals SET task = ? WHERE id = ? AND task = ''`, task, id)
	return affected(res, err, fmt.Errorf("proposal %s has a task already, or is not there", id))
}

const proposalColumns = `id, conversation, task, replaced_by, why, items, state, created_at, decided_at, missed_at, settled_at`

func scanProposal(row scanner) (Proposal, error) {
	var p Proposal
	var items, created, decided, missed, settled string
	if err := row.Scan(&p.ID, &p.Conversation, &p.Task, &p.ReplacedBy, &p.Why, &items, &p.State, &created, &decided, &missed, &settled); err != nil {
		return p, err
	}
	p.Created, p.Decided, p.Missed, p.Settled = parse(created), parse(decided), parse(missed), parse(settled)
	return p, json.Unmarshal([]byte(items), &p.Items)
}

// GetProposal returns a proposal by its id, or by the start of it when only one proposal's id starts so.
func (s *Store) GetProposal(id string) (Proposal, error) {
	found, err := many(s.read, `SELECT `+proposalColumns+` FROM proposals WHERE id LIKE ? ESCAPE '\' LIMIT 2`, scanProposal, likePrefix(id))
	if err != nil {
		return Proposal{}, err
	}
	switch {
	case len(found) == 0 || id == "":
		return Proposal{}, fmt.Errorf("no such proposal: %s", id)
	case len(found) > 1:
		return Proposal{}, fmt.Errorf("more than one proposal starts with %s", id)
	}
	return found[0], nil
}

// Proposals returns the latest proposals, newest first: of one conversation, or of all when conversation is empty,
// and only the pending ones when asked.
func (s *Store) Proposals(conversation string, pendingOnly bool, limit int) ([]Proposal, error) {
	return many(s.read, `SELECT `+proposalColumns+` FROM proposals WHERE (? = '' OR conversation = ?) AND (? = 0 OR state = ?)
		ORDER BY created_at DESC, rowid DESC LIMIT ?`, scanProposal, conversation, conversation, pendingOnly, Pending, limit)
}

// MissingIssues are the approved proposals with issues that were not created, or may not be, also while kamar tries them
// again, the latest to fail first.
func (s *Store) MissingIssues() ([]Proposal, error) {
	return many(s.read, `SELECT `+proposalColumns+` FROM proposals WHERE missed_at != '' ORDER BY missed_at DESC, rowid DESC`, scanProposal)
}

// ProposalsSettledSince are the proposals decided from since on, and those whose issues were all created or left since, the
// latest decided first.
func (s *Store) ProposalsSettledSince(since time.Time) ([]Proposal, error) {
	return many(s.read, `SELECT `+proposalColumns+` FROM proposals WHERE decided_at >= ?1 OR settled_at >= ?1 ORDER BY decided_at DESC, rowid DESC`, scanProposal, fromStamp(since))
}

// Decide settles a pending proposal as approved or rejected, so that only one decision ever takes it.
func (s *Store) Decide(id string, state ProposalState) error {
	res, err := s.db.Exec(`UPDATE proposals SET state = ?, decided_at = ? WHERE id = ? AND state = ?`, state, stamp(time.Now()), id, Pending)
	return affected(res, err, fmt.Errorf("proposal %s is %w", id, ErrDecided))
}

// Supersede settles a pending proposal that by takes the place of.
func (s *Store) Supersede(id, by string) error {
	res, err := s.db.Exec(`UPDATE proposals SET state = ?, replaced_by = ?, decided_at = ? WHERE id = ? AND state = ?`, Superseded, by, stamp(time.Now()), id, Pending)
	return affected(res, err, fmt.Errorf("proposal %s is %w", id, ErrDecided))
}

// Approve settles a pending proposal as approved with the items of keep, by their index, and has its issues wait to be
// created, all at once: whoever comes second finds it decided.
func (s *Store) Approve(id string, keep []int) (Proposal, error) {
	return s.changeProposal(id, func(p *Proposal) error {
		if p.State != Pending {
			return fmt.Errorf("proposal %s is %w", id, ErrDecided)
		}
		p.State, p.Decided = Approved, time.Now().UTC().Truncate(time.Second)
		for i := range p.Items {
			it := &p.Items[i]
			if it.Kept = slices.Contains(keep, i); it.Kept && it.Kind == ItemIssue {
				it.Made = &IssueMade{State: IssueWaits}
			}
		}
		return nil
	})
}

// ChangeItem changes the item at i of a decided proposal as change does, and leaves the others as they are by then. It
// says whether change took it.
func (s *Store) ChangeItem(id string, i int, change func(*Item) bool) (Proposal, bool, error) {
	took := false
	p, err := s.changeProposal(id, func(p *Proposal) error {
		if i < 0 || i >= len(p.Items) {
			return fmt.Errorf("proposal %s has no item %d", id, i+1)
		}
		took = change(&p.Items[i])
		return nil
	})
	return p, took && err == nil, err
}

// ErrTrying marks a proposal whose issues kamar is creating.
var ErrTrying = errors.New("its issues are being created")

// LeaveIssues leaves uncreated the issues a proposal waits for the user again for, and says which, by their index. It does
// not while kamar tries them again, ErrTrying, nor once none is missing, ErrDecided.
func (s *Store) LeaveIssues(id string) (Proposal, []int, error) {
	var left []int
	p, err := s.changeProposal(id, func(p *Proposal) error {
		if slices.ContainsFunc(p.Items, Item.InHand) {
			return fmt.Errorf("proposal %s: %w", id, ErrTrying)
		}
		if !p.Back() {
			return fmt.Errorf("proposal %s is %w, and no issue of it is missing", id, ErrDecided)
		}
		for i := range p.Items {
			it := &p.Items[i]
			if !it.Missing() {
				continue
			}
			m := *it.Made
			m.Maybe, m.State = m.State == IssueUnsure, IssueLeft
			it.Made, it.Outcome = &m, "left uncreated by the user, "+it.Outcome
			left = append(left, i)
		}
		return nil
	})
	return p, left, err
}

// follow keeps when an issue of the proposal was last not created and when the last was settled, by how they stood before.
func (p *Proposal) follow(before []Item) {
	open := func(items []Item) bool {
		return slices.ContainsFunc(items, func(it Item) bool { return it.Missing() || it.InHand() })
	}
	for i, it := range p.Items {
		if it.Missing() && !before[i].Missing() {
			p.Missed = time.Now()
		}
	}
	if open(before) && !open(p.Items) {
		p.Missed, p.Settled = time.Time{}, time.Now()
	}
}

func (s *Store) changeProposal(id string, change func(*Proposal) error) (Proposal, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Proposal{}, err
	}
	defer tx.Rollback()
	p, err := scanProposal(tx.QueryRow(`SELECT `+proposalColumns+` FROM proposals WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("no such proposal: %s", id)
	}
	if err != nil {
		return p, err
	}
	before := slices.Clone(p.Items)
	if err := change(&p); err != nil {
		return p, err
	}
	p.follow(before)
	items, err := json.Marshal(p.Items)
	if err != nil {
		return p, err
	}
	// An issue may fail twice in a second, and the app tells one from the other by when.
	missed := ""
	if !p.Missed.IsZero() {
		missed = p.Missed.UTC().Format("2006-01-02T15:04:05.000Z07:00")
	}
	if _, err := tx.Exec(`UPDATE proposals SET state = ?, items = ?, decided_at = ?, missed_at = ?, settled_at = ? WHERE id = ?`,
		p.State, string(items), stampOrNone(p.Decided), missed, stampOrNone(p.Settled), id); err != nil {
		return p, err
	}
	return p, tx.Commit()
}

// CreatingIssues are the approved proposals with issues still to create, or that were being created.
func (s *Store) CreatingIssues() ([]Proposal, error) {
	all, err := many(s.read, `SELECT `+proposalColumns+` FROM proposals WHERE state = ? AND items LIKE '%"made":%' ORDER BY created_at, rowid`, scanProposal, Approved)
	return slices.DeleteFunc(all, func(p Proposal) bool {
		return !slices.ContainsFunc(p.Items, Item.InHand)
	}), err
}

// SetItems keeps what came of a decided proposal's items.
func (s *Store) SetItems(id string, items []Item) error {
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`UPDATE proposals SET items = ? WHERE id = ?`, string(data), id)
	return affected(res, err, fmt.Errorf("no such proposal: %s", id))
}

// queries is the database or a transaction of it.
type queries interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func many[T any](db queries, query string, scan func(scanner) (T, error), args ...any) ([]T, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// versioned are the tables Version looks at, with the columns of each that say its rows changed: the latest of those of
// latest, the sum of those of sums, how long those of lengths are in all, and those of each one by one, which have to be
// short. How many rows it has always counts. A table or a column that is not here changes with no client hearing of it
// from Version: the test of it lists those.
var versioned = []struct {
	table                       string
	latest, sums, lengths, each []string
}{
	{table: "tasks", latest: []string{"created_at", "started_at", "finished_at", "stop_asked", "edited", "moved_at"}, sums: []string{"pr_number"},
		lengths: []string{"text", "report", "error", "publish", "demoted", "investigates"}, each: []string{"state", "start_mode", "after_tasks", "position"}},
	{table: "conversations", latest: []string{"updated_at"}},
	{table: "messages"},
	{table: "proposals", latest: []string{"decided_at", "missed_at", "settled_at"}, lengths: []string{"items"}},
	{table: "pulls", latest: []string{"updated_at"}, lengths: []string{"pull", "brief", "brief_sha", "brief_asked"}},
	{table: "releases", lengths: []string{"pulls", "notes"}},
	{table: "usage", latest: []string{"updated_at"}},
	{table: "flags", latest: []string{"updated_at"}},
	{table: "pull_answers", latest: []string{"at", "posted"}, sums: []string{"dropped"}, lengths: []string{"proposal", "task", "draft"}},
	{table: "schedules", latest: []string{"updated_at"}},
	{table: "schedule_runs"},
	{table: "guards", latest: []string{"updated_at"}},
	{table: "guard_runs", each: []string{"outcome"}},
	{table: "task_replies"},
	{table: "task_messages", lengths: []string{"delivered"}},
	{table: "ideas", latest: []string{"edited"}, each: []string{"state", "position"}},
	{table: "own_issues", latest: []string{"edited"}, lengths: []string{"demoted", "dropped_at"}, each: []string{"start_mode", "position", "task"}},
	{table: "pages", latest: []string{"updated_at"}},
	{table: "note_words", sums: []string{"rev"}},
	{table: "note_names", latest: []string{"at"}},
	{table: "day_texts", latest: []string{"at"}},
}

var versionQuery = func() string {
	var tables []string
	for _, v := range versioned {
		parts := []string{"COUNT(*)"}
		for _, c := range v.latest {
			parts = append(parts, "COALESCE(MAX("+c+"), '')")
		}
		for _, c := range v.sums {
			parts = append(parts, "COALESCE(SUM("+c+"), 0)")
		}
		for _, c := range v.lengths {
			// In bytes, which SQLite knows without reading the text.
			parts = append(parts, "COALESCE(SUM(OCTET_LENGTH("+c+")), 0)")
		}
		for _, c := range v.each {
			parts = append(parts, "COALESCE(GROUP_CONCAT("+c+"), '')")
		}
		tables = append(tables, "(SELECT "+strings.Join(parts, " || ':' || ")+" FROM "+v.table+")")
	}
	return "SELECT " + strings.Join(tables, " || '|' || ")
}()

// Version changes whenever anything a client shows changes: tasks, conversations, proposals, pull requests,
// releases, the plan's usage, the scheduled tasks, the guards, who had a task go on, what its agent was told while it ran
// and has read, the ideas, the issues of kamar's own, the pages published, what the user said of the notes and their short
// names and what was written of each day, whoever wrote them.
func (s *Store) Version() (string, error) {
	var v string
	err := s.read.QueryRow(versionQuery).Scan(&v)
	return v, err
}

// Session is the kind of a conversation with a Claude Code of the user's in a worktree of its own.
const Session = "session"

// SetSessionState keeps how a session's branch stands after a turn: where its worktree's branch starts and is, and
// what it changed, as JSON.
func (s *Store) SetSessionState(id, base, branch string, changes json.RawMessage) error {
	res, err := s.db.Exec(`UPDATE conversations SET base = ?, branch = ?, changes = ? WHERE id = ?`, base, branch, string(changes), id)
	return affected(res, err, fmt.Errorf("no such conversation: %s", id))
}

// SetSessionPR keeps the pull request a session was published as.
func (s *Store) SetSessionPR(id, url string) error {
	res, err := s.db.Exec(`UPDATE conversations SET pr = ? WHERE id = ?`, url, id)
	return affected(res, err, fmt.Errorf("no such conversation: %s", id))
}

// SessionTurn is a turn of a session that runs on one of the user's computers, waiting for it or running there.
type SessionTurn struct {
	Seq       int64
	Session   string
	Message   int
	Text      string
	Machine   string
	State     string
	Device    string
	Created   time.Time
	StopAsked bool
	// Action is what the turn does instead of talking to the agent: publish its branch, or discard it.
	Action string
}

// QueueSessionTurn has a session's turn wait for the computer it runs on.
func (s *Store) QueueSessionTurn(session string, message int, text, machine, action string) (SessionTurn, error) {
	t := SessionTurn{Session: session, Message: message, Text: text, Machine: machine, State: "queued", Created: time.Now().UTC().Truncate(time.Second), Action: action}
	res, err := s.db.Exec(`INSERT INTO session_turns (session, message, text, machine, created_at, action) VALUES (?, ?, ?, ?, ?, ?)`, session, message, text, machine, stamp(t.Created), action)
	if err != nil {
		return t, err
	}
	t.Seq, _ = res.LastInsertId()
	return t, nil
}

// ClaimSessionTurn hands a computer the oldest turn waiting for it, if any, now running there.
func (s *Store) ClaimSessionTurn(machine, device string) (SessionTurn, bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return SessionTurn{}, false, err
	}
	defer tx.Rollback()
	var t SessionTurn
	var created string
	err = tx.QueryRow(`SELECT seq, session, message, text, machine, created_at, action FROM session_turns WHERE machine = ? AND state = 'queued' ORDER BY seq LIMIT 1`, machine).
		Scan(&t.Seq, &t.Session, &t.Message, &t.Text, &t.Machine, &created, &t.Action)
	if errors.Is(err, sql.ErrNoRows) {
		return t, false, nil
	}
	if err != nil {
		return t, false, err
	}
	if _, err := tx.Exec(`UPDATE session_turns SET state = 'running', device = ? WHERE seq = ?`, device, t.Seq); err != nil {
		return t, false, err
	}
	t.Created, t.State, t.Device = parse(created), "running", device
	return t, true, tx.Commit()
}

// SessionTurnByID is a turn by its number.
func (s *Store) SessionTurnByID(seq int64) (SessionTurn, error) {
	var t SessionTurn
	var created, stop string
	err := s.read.QueryRow(`SELECT seq, session, message, text, machine, state, device, created_at, stop_asked, action FROM session_turns WHERE seq = ?`, seq).
		Scan(&t.Seq, &t.Session, &t.Message, &t.Text, &t.Machine, &t.State, &t.Device, &created, &stop, &t.Action)
	if errors.Is(err, sql.ErrNoRows) {
		return t, fmt.Errorf("%w: turn %d", ErrNotFound, seq)
	}
	t.Created, t.StopAsked = parse(created), stop != ""
	return t, err
}

// EndSessionTurn marks a turn done.
func (s *Store) EndSessionTurn(seq int64) error {
	_, err := s.db.Exec(`UPDATE session_turns SET state = 'done' WHERE seq = ?`, seq)
	return err
}

// StopSessionTurn asks a session's turn, waiting or running, to stop; one still waiting simply ends.
func (s *Store) StopSessionTurn(session string) (bool, error) {
	if _, err := s.db.Exec(`UPDATE session_turns SET state = 'done' WHERE session = ? AND state = 'queued'`, session); err != nil {
		return false, err
	}
	res, err := s.db.Exec(`UPDATE session_turns SET stop_asked = ? WHERE session = ? AND state = 'running'`, stamp(time.Now()), session)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// OpenSessionTurn is the turn of a session that waits or runs on a computer, if one does.
func (s *Store) OpenSessionTurn(session string) (SessionTurn, bool) {
	var seq int64
	if s.read.QueryRow(`SELECT seq FROM session_turns WHERE session = ? AND state IN ('queued', 'running') ORDER BY seq DESC LIMIT 1`, session).Scan(&seq) != nil {
		return SessionTurn{}, false
	}
	t, err := s.SessionTurnByID(seq)
	return t, err == nil
}

// SessionMessage is something the user said to a session's agent while it worked.
type SessionMessage struct {
	Message int
	Text    string
}

// SteerSession keeps what the user said to a session's agent while it works, for it to read in the same turn.
func (s *Store) SteerSession(session string, message int, text string) error {
	_, err := s.db.Exec(`INSERT INTO session_messages (session, message, text) VALUES (?, ?, ?)`, session, message, text)
	return err
}

// TakeSessionMessages are what the user said to a session's agent that it has not read yet, which from now on it has.
func (s *Store) TakeSessionMessages(session string) ([]SessionMessage, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT seq, message, text FROM session_messages WHERE session = ? AND delivered = '' ORDER BY seq`, session)
	if err != nil {
		return nil, err
	}
	var seqs []int64
	var out []SessionMessage
	for rows.Next() {
		var seq int64
		var m SessionMessage
		if err := rows.Scan(&seq, &m.Message, &m.Text); err != nil {
			rows.Close()
			return nil, err
		}
		seqs, out = append(seqs, seq), append(out, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	now := stamp(time.Now().UTC())
	for _, seq := range seqs {
		if _, err := tx.Exec(`UPDATE session_messages SET delivered = ? WHERE seq = ?`, now, seq); err != nil {
			return nil, err
		}
	}
	return out, tx.Commit()
}
