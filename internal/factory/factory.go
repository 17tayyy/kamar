// Package factory takes tasks through their steps, each a bounded agent run judged by checks the agent does not run.
package factory

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/wong/memory/hook"
	"github.com/17tayyy/wong/memory/noteuse"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/proc"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/vault"
)

// Task is one piece of work on a repository: its id, where the repository is, what to do, and the checks that judge
// it. Issue is the issue it comes from, if any: a Linear one goes in its branch's name. OnEvent, when set, gets the
// events of its agents instead of the runner's OnEvent.
type Task struct {
	ID     string
	Issue  string
	Source string
	Base   string
	Text   string
	Gates  []gates.Gate
	// GatesNow, when set, is the gates the task passes now, read as each round starts, in place of Gates.
	GatesNow func() []gates.Gate
	OnEvent  func(agent.Event)
	// NoFixes keeps "Fixes <issue>" out of the task's pull request, for a repository whose issues link otherwise.
	NoFixes bool
	// MarkedPublic says kamar.yaml marks the task's repository public: its branch, commits and pull request are for
	// anyone to read, whatever GitHub says, as WritesPublic decides.
	MarkedPublic bool
	// GitHubIssues says the issues its report proposes are created in its repository on GitHub, where anyone reads them
	// when it is public.
	GitHubIssues bool
	// Notes is what the user's brain says for the work, which its agent and its reviewer read before they start, and
	// NotePaths the notes it names, by path.
	Notes     string
	NotePaths []string
	// Brain is the brain the notes the task learns are judged against, by path: the notes of its project's shelf, and
	// under waiting/ those other tasks learned that wait for the user.
	Brain map[string]string
	// Preferences are the user's own notes, those of me/ by path, which only learning weighs a preference the task
	// learned against: no other run of the task, nor its planner, gets them.
	Preferences map[string]string
	// NoteWords are what the user said of the notes they corrected among those of Brain and Preferences, by path, as an
	// agent reads it beside each, and of those of their shelves now in the archive, which no agent is given.
	NoteWords map[string]string
	// Shelves are the shelves of the brain of the task's repository, that of its project first, the only one what the
	// task learns changes, and then those it shares with other repositories: the notes of t.ShelfNotes, t.Brain and
	// t.Decisions on them that cite or apply to a file reach its agent as it reads or changes it, and it can search them.
	Shelves []string
	// ShelfNotes are the notes of the brain the task's agent reads on its own, by path, whatever kamar.yaml says of
	// learning: those of its repository's shelves, and the user's preferences.
	ShelfNotes map[string]memory.NoteCopy
	// RepoName is the name of the folder the notes cite the files of the task's repository by, when it is not the
	// name of its clone.
	RepoName string
	// Decisions are the decision notes of the task's project, by path, whatever kamar.yaml says of learning: those
	// that apply to a file reach its agent as it reads or changes it, and its reviewer judges the change against those
	// it touches.
	Decisions map[string]string
	// Reply, with Prior, goes on with a task that ran before as Prior reports: the user's answer to its agent's
	// question, or what the user says about how it went. The same agent goes on, in its session and its worktree.
	Reply string
	Prior *Report
	// Inbox, when set, is what the user says to the task's agent while it implements, which it reads without stopping.
	Inbox func() []string
	// Setup readies a new worktree before the agent starts: the repository's setup command, if it has one.
	Setup string
	// Verify is how to try a change end to end in the repository, which the agent does before it finishes.
	Verify string
	// Secrets are the repository's secrets, name to value, which the setup, the agent and the gates get in their
	// environment and every log and report of the run hides.
	Secrets map[string]string
	// Hosted are the repository's secrets with hosts: the setup, the agent and the gates get a marker in place of each,
	// and a proxy that puts the value in its header on requests to its hosts, which every log and report hides too.
	Hosted []secretproxy.Secret
	// MCP are the MCP servers of the task's repository, which its agent may use with the secrets they name put in.
	MCP []config.MCPServer
	// Progress, when set, hears the report so far as soon as the task has its worktree and as each implementing run
	// starts its session, with the round in flight marked cut, so that a run that dies leaves what to go on with.
	Progress func(Report)
	// Plan has a planner make the task ready for an agent from its issue, which Text says, before its first round; when
	// the issue is not ready, the task waits for the user's answer instead. Planned, when set, hears the task it made.
	Plan    bool
	Planned func(text string)
	// OnLimit, when set, hears the plan's usage as soon as a run of the task hits the plan's limit, before the task
	// waits for the plan.
	OnLimit func(agent.Usage)
	// ReportOnly has the task end with its agent's report instead of a change: no gates, no trial and nothing to
	// publish; the reviewer judges the report, and what the agent changes in the repository stays where it is.
	ReportOnly bool
	// Investigates, with ReportOnly, says the report investigates an error of an error tracker: it ends with the
	// decision on what kamar does with the error, which kamar gives the user once the reviewer approves the report.
	Investigates bool
	// Machine is the computer the task runs on, as store.MachineKey names it, and Moved says another one has its
	// worktree and its agent's session: with Prior, it goes on here from its published branch, with a new agent.
	Machine string
	Moved   bool
	// OwnIssue is the issue of kamar's own the task carries out, which its pull request names, but not in public, and Captures
	// the files that came with it, which OpenCapture reads by their ids for its agent to open.
	OwnIssue    string
	Captures    []store.Capture
	OpenCapture func(id string) (io.ReadCloser, error)
	// Pull, when set, is the pull request someone else opened that the task reviews, and all it does: it ends with
	// Report.PullReview.
	Pull *PullAsk
	// captureDir is where this run has the captures, and captureNames what they are called there.
	captureDir   string
	captureNames []string
	// hook tells the task's agent the notes of its brain on each file it reads or changes.
	hook fileHook
	// planWait, when set, has a run the plan's limit stopped wait for the plan and go on.
	planWait *planHook
	// public says the task's repository is for anyone to read, as Report.Public does.
	public bool
	// mcp is the --mcp-config of the task's agent, written for this run of the task, and kamarMCP says it has kamar's.
	mcp      string
	kamarMCP bool
	// harness is what the agents in its worktree work with besides Claude Code's defaults, and userMCP the user's own
	// MCP servers its --mcp-config has, as harness chose them.
	harness config.Harness
	userMCP map[string]any
	// proxy is what puts the secrets with hosts in the requests of this run; nil when there are none.
	proxy *secretproxy.Proxy
}

// Limits bound the work: time for each agent run and, when set, its turns; time for each gate; and the rounds of
// implementing, checking and reviewing before a person takes over. Without MaxTurns an agent run takes as many turns as
// it needs within its time.
type Limits struct {
	MaxTurns int
	Agent    time.Duration
	Gate     time.Duration
	Rounds   int
}

// Factory runs tasks with its data under Data: the clones in repos/, the worktrees in worktrees/ and every run's
// events in runs/. Identity is who the commits of its agents and its own are by; empty, git's own setting. With
// Review, a reviewer agent reads each change that passed the gates.
type Factory struct {
	Data   string
	Runner agent.Runner
	// Model and Effort, when set, are what every agent of the factory runs with, whatever Agents says, as kamar run,
	// serve and worker take them with --model and --effort.
	Model  string
	Effort string
	// Agents, when set, is the model and effort of each agent, read on each run; kamar's defaults otherwise.
	Agents func() config.Agents
	// Rounds, when set and Limits.Rounds is not, is the most rounds of a task before it needs a person, read as each
	// task starts its rounds.
	Rounds   func() int
	Limits   Limits
	Identity repo.Identity
	Review   bool
	// NoRoom, when set, says whether this computer's disk has no room for new work now: no worktree is made ready then.
	NoRoom func() bool
	// Token is the GitHub token to read a repository on GitHub with, by its source, read each time; nil or empty when
	// there is none.
	Token func(source string) string
	// Language, when set, is the language kamar writes in for the user, such as español, read each time: what agents
	// say when they finish, reviews, briefs and the text of pull requests. Code, comments and commits follow the
	// repository, whatever its language.
	Language func() string
	// Env is what the agents, the setup and the gates of every task get in their environment besides the clean one,
	// before the task's secrets, such as how many processes a test runner may start.
	Env []string
	// Learn, when it says so, has the agent of a task say at the end what it learned that is worth keeping, as notes
	// for the user's brain, whether the task ended done, needing a person or failed, but not when it waits for an
	// answer or was stopped; LearnNotes, when set and above 0, is the most notes it proposes.
	Learn      func() bool
	LearnNotes func() int
	// ReviewNotes, when it says so, has a reviewer judge the notes of a project a task learned, for kamar to keep on its
	// own those it approves.
	ReviewNotes func() bool
	// Address, when set, is where the user opens kamar, such as https://kamar.example.com, for the pull request to
	// link to the task's page; read each time.
	Address func() string
	// OnEvidence, when set, gets the folder of a round's evidence once its trial ends and kamar kept in it only what
	// may be evidence, as a worker does to send it to kamar's server, and says what of it was not kept there and why.
	OnEvidence func(id string, round int, dir string) []string
	// Pages, when set, are the pages a task's agent published in kamar, for its pull request to link them.
	Pages func(id string) []PageLink
	// Overlaps, when set, is the other work on the files a task touches, for its pull request to say; for a public one,
	// only what is on GitHub already: the open pull requests, with the files they have there.
	Overlaps func(id string, public bool) []Overlap
	// Kamar, when set, is the kamar binary the hook of a task's agent runs to tell it the notes of the task's brain on
	// the files it reads or changes.
	Kamar string
	// Visibility, when set, says whether a source's repository is public on GitHub, read each time. A repository it
	// cannot tell of counts as public; with no Visibility, none does.
	Visibility func(ctx context.Context, source string) (bool, error)
	// WaitPlan, when set, is how a task whose run the plan's limit stopped waits for the plan to free at until, instead
	// of a timer; it returns early with an error once ctx ends.
	WaitPlan func(ctx context.Context, until time.Time) error
	// OnReadyCut, when set, hears of the requests kamar cut while a worktree of a repository was made ready, which no
	// task may ever tell: each carried a secret to a host that is not the secret's.
	OnReadyCut func(source string, leaks []secretproxy.Leak)
	// temp is the temporary folder of what this Factory runs, once withTemp gives it one.
	temp string
	// proxyOptions are what the proxies of the secrets with hosts start with, for the tests.
	proxyOptions secretproxy.Options
}

// Configure has the agents of f run as settings says, read each time.
func (f *Factory) Configure(settings func() config.TaskSettings) {
	f.Language = func() string { return settings().Language }
	f.Learn = func() bool { return settings().Learn }
	f.LearnNotes = func() int { return settings().LearnNotes }
	f.ReviewNotes = func() bool { return settings().ReviewNotes }
	f.Rounds = func() int { return settings().Rounds }
	f.Agents = func() config.Agents {
		if a := settings().Agents; a != nil {
			return *a
		}
		return config.Agents{}
	}
}

// public says whether what kamar writes in the task's repository, its branch and commits, anyone may read, as
// WritesPublic decides with what Visibility says.
func (f Factory) public(ctx context.Context, t Task) bool {
	var onGitHub func() (bool, error)
	if f.Visibility != nil {
		onGitHub = func() (bool, error) { return f.Visibility(ctx, t.Source) }
	}
	return WritesPublic(t.MarkedPublic, onGitHub)
}

func (f Factory) address() string {
	if f.Address == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(f.Address()), "/")
}

func (f Factory) language() string {
	if f.Language == nil {
		return ""
	}
	return strings.TrimSpace(f.Language())
}

// spanish says whether kamar writes to the user in Spanish.
func (f Factory) spanish() bool { return Spanish(f.language()) }

// writeIn is the line of a prompt that has an agent write what says in the user's language, or nothing when kamar
// has none.
func (f Factory) writeIn(format string) string {
	l := f.language()
	if l == "" {
		return ""
	}
	return "\n" + fmt.Sprintf(format, l) + "\n"
}

func (f Factory) token(source string) string {
	if f.Token == nil {
		return ""
	}
	return f.Token(source)
}

// agentSettings are the Claude Code settings every agent runs with: no auto memory, since what an agent learns goes
// through kamar, and no attribution in commits and pull requests.
const agentSettings = `{"autoMemoryEnabled":false,"attribution":{"commit":"","pr":"","sessionUrl":false}}`

// untrustedSettings are agentSettings for a run on code nobody vouched for: no hooks at all, not even the user's.
const untrustedSettings = `{"autoMemoryEnabled":false,"disableAllHooks":true,"attribution":{"commit":"","pr":"","sessionUrl":false}}`

// Round is one pass of the work: the agent's run, the commit kamar made with what it left, the gates and the review.
// Told is what the user said that started it, when the user did, and Asked the question its agent ended with.
type Round struct {
	Number int
	// Machine is the computer that ran it, as store.MachineKey names it; empty in the reports of before kamar kept it.
	Machine     string `json:",omitempty"`
	Agent       agent.Result
	Log         string
	CommittedBy bool
	Gates       []gates.Outcome
	Review      *Review
	Told        string `json:",omitempty"`
	// Changes are what the round changed, from the commit it started on to the one it ended on.
	Changes []repo.Change `json:",omitempty"`
	Asked   string        `json:",omitempty"`
	// Verified is what the agent says it ran to try its change end to end, and what it saw.
	Verified string `json:",omitempty"`
	// Shortcuts is what the agent says it took as shortcuts: special cases for one particular case, tests it changed
	// or removed and why, and what it did not try; "none" when it says it took none.
	Shortcuts string `json:",omitempty"`
	// Tried says the agent had a turn to try its change end to end, Trial is that run, and Evidence is what it left to
	// show it, with what kamar removed from it and why in Dropped, and what it moved out of a subfolder or renamed, and as
	// what, in Flattened.
	Tried     bool           `json:",omitempty"`
	Trial     *agent.Result  `json:",omitempty"`
	Evidence  []EvidenceFile `json:",omitempty"`
	Dropped   []string       `json:",omitempty"`
	Flattened []string       `json:",omitempty"`
	// TriedSince is the commit approved before that the trial went on from, when it was only of what changed since: the
	// trial of the approved change stands for the rest.
	TriedSince string `json:",omitempty"`
	// Cut says the round was cut short before it ended, as when the kamar running it stopped; its agent goes on in
	// its session.
	Cut bool `json:",omitempty"`
	// Minors says the round was one of the agent's turns at the minor findings of a review that approved the change,
	// and Left is what of them the agent says it leaves unfixed as of this round, each with why.
	Minors bool     `json:",omitempty"`
	Left   []string `json:",omitempty"`
	// Approved is the commit the reviewer had approved when kamar had the task go on for a conflict with its base, a base
	// that breaks it or its CI, which the run's reviewer and trial go on from; empty in a run that reads the change whole.
	// Kept, when nothing that may run changed since, is the round, counting from 1, whose trial, evidence and maps stand
	// for this one.
	Approved string `json:",omitempty"`
	Kept     int    `json:",omitempty"`
	// Unread says kamar could not take the decision the round ends with, its agent's question or that of its report on an
	// error, and sent the agent back to write it again, which does not count for the limit. UnreadWhy is why it could not
	// take the question's, also the second time, when it asked it as well as it could.
	Unread    bool   `json:",omitempty"`
	UnreadWhy string `json:",omitempty"`
	// Proofs is the agent's evidence map, each point of when the task is done with the files of the round's evidence
	// that show it, when the task says when it is done; Unproven is what kamar found it lacks, which sent the round back
	// to the agent before any review.
	Proofs   []Proof  `json:",omitempty"`
	Unproven []string `json:",omitempty"`
	// Work is the agent's work map, each point of what the task says to do with where its change does it, when the task
	// says what to do; Removes is what the agent says its change removes that existed, each with why, and RemovesNothing
	// that it says it removes nothing. Undone is what kamar found the map and the list lack, which sent the round back to
	// the agent before any review.
	Work           []WorkPoint `json:",omitempty"`
	Removes        []string    `json:",omitempty"`
	RemovesNothing bool        `json:",omitempty"`
	Undone         []string    `json:",omitempty"`
	// Started is when the round started, Worked when its agent finished, TriedAt when its trial did and Ended when the
	// round ended; zero in the reports of before kamar kept them.
	Started time.Time `json:",omitzero"`
	Worked  time.Time `json:",omitzero"`
	TriedAt time.Time `json:",omitzero"`
	Ended   time.Time `json:",omitzero"`
}

// Report is what came of a task: its rounds, its branch's commits and changes, and, when it stopped short, why, and
// whether that needs a person.
type Report struct {
	ID       string
	Worktree repo.Worktree
	Rounds   []Round
	Commits  []string
	DiffStat string
	// Log and Changes are the branch's commits and what it changes file by file, for the user to read on the task.
	Log     []repo.Made   `json:",omitempty"`
	Changes []repo.Change `json:",omitempty"`
	// Setup is how the repository's setup command went in the new worktree, when it has one.
	Setup      *gates.Outcome `json:",omitempty"`
	NeedsHuman bool
	Why        string
	// Question is what the agent asks the user before it goes on; the task waits for the answer.
	Question string `json:",omitempty"`
	// Decision is the question as a choice, when the agent asked it as a good one, or the choice a stop of kamar's
	// that waits for a person gives; Question has it in words, when the agent asked it.
	Decision *Decision `json:",omitempty"`
	// Secret is the name of a secret the agent asked for, with Question saying what it is for; the task waits for the
	// user to store it.
	Secret string `json:",omitempty"`
	// Learned are the notes the agent proposes for the user's brain from what it learned, and Learn the run that
	// asked it.
	Learned []memory.Lesson `json:",omitempty"`
	Learn   *agent.Result   `json:",omitempty"`
	// Checks are the tasks the agent proposes, as it learned, to turn mistakes agents repeat into checks.
	Checks []memory.Fix `json:",omitempty"`
	// Served is what the agent said, as it learned, of how each note of the brain it received served the task.
	Served []noteuse.Served `json:",omitempty"`
	// NoteVerdicts are what the reviewer of the notes made of those of a project, and NoteReview its run.
	NoteVerdicts []memory.NoteVerdict `json:",omitempty"`
	NoteReview   *agent.Result        `json:",omitempty"`
	// Lost says why the task can no longer go on where it ran, as when its worktree is gone from that computer.
	Lost string `json:",omitempty"`
	// Unheard is what the user told the task to go on with that no agent got, as its worktree was gone when it was to: the
	// agent that goes on with it, once the user moves it, starts with it.
	Unheard []string `json:",omitempty"`
	// Machine is the computer that has its worktree, as store.MachineKey names it.
	Machine string `json:",omitempty"`
	// NewAgent is the agent that goes on with the task where its worktree is, when those before it ran elsewhere.
	NewAgent *NewAgent `json:",omitempty"`
	// Plan is what the planner made of the task's issue before its first round, when it had one.
	Plan *Plan `json:",omitempty"`
	// Public says the task's repository was public, or kamar could not tell, when its worktree was made: its branch
	// and the commits kamar makes name neither kamar nor the task.
	Public bool `json:",omitempty"`
	// Description is what the agent wrote, at the end of its last round, for whoever reads the pull request: for anyone
	// on a public repository, or, when Template says so, the repository's template for pull requests as the agent filled
	// it. Title is the pull request's title the agent wrote with it. Both describe the branch as it stands after its
	// last round. Describe is the run that asked them.
	Title       string        `json:",omitempty"`
	Description string        `json:",omitempty"`
	Describe    *agent.Result `json:",omitempty"`
	Template    bool          `json:",omitempty"`
	// Unpushed is what the report said before kamar could not push the branch and made the task need a person for
	// it, for publishing again, once the push goes, to put it back.
	Unpushed *Unpushed `json:",omitempty"`
	// PRText is what kamar wrote last in the task's pull request outside its own sections, as kamarParts tells them
	// apart: while the pull request still says it, nobody edited it, and kamar writes it anew with the next round.
	PRText string `json:",omitempty"`
	// PlanWait, while the task runs, says one of its runs hit the plan's limit and waits for the plan until then, or
	// for a while when the plan did not say.
	PlanWait time.Time `json:",omitzero"`
	// Received are the notes of the user's brain its agent was given, by path.
	Received *Received `json:",omitempty"`
	// ReportOnly says the task ended with its agent's report instead of a change: Written is that report, Issues the
	// issues of Linear it proposes, for the user to approve each, and Unpublished the files the agent changed in the
	// repository all the same, which kamar does not publish.
	ReportOnly  bool         `json:",omitempty"`
	Written     string       `json:",omitempty"`
	Issues      []IssueDraft `json:",omitempty"`
	Unpublished []string     `json:",omitempty"`
	// Scan is what kamar found in the branch the last time it checked it before pushing it, for its pull request to
	// say: see CheckPatch.
	Scan *PatchScan `json:",omitempty"`
	// Weakened is what the branch takes away from its tests, as CheckTests found it once its last round ended, for
	// its pull request, its review and automerge to say.
	Weakened *Weakened `json:",omitempty"`
	// Closing is the decision on what kamar does with the error a report investigates, as its agent last gave it,
	// until the report is approved and it becomes the task's Decision; Closed is what kamar did once the user picked,
	// and ClosedFailed what of it failed, when part of it went and part did not.
	Closing *Decision `json:",omitempty"`
	// closingDropped says kamar could not read the decision the report ends with, twice, and goes on without it: the
	// reviewer hears that kamar asks its own, which is no finding on the report. Only for the run that reviews it.
	closingDropped bool
	Closed         string `json:",omitempty"`
	ClosedFailed   string `json:",omitempty"`
	// ReadSecrets are the names of the secrets whose value the task's agent could read, HostedSecrets those it only had
	// a marker of, and Leaks the requests that carried such a marker to a host that is not the secret's, which kamar cut.
	ReadSecrets   []string           `json:",omitempty"`
	HostedSecrets []string           `json:",omitempty"`
	Leaks         []secretproxy.Leak `json:",omitempty"`
	// PullReview is what a task that reviews someone else's pull request made of it.
	PullReview *PullReview `json:",omitempty"`
}

// Received are the notes of the brain a task's agent was given, by path: those of the block its prompt began with,
// and those the hook on files told it as it read or changed one.
type Received struct {
	Block []string `json:"block,omitempty"`
	Files []string `json:"files,omitempty"`
}

// All are the notes it was given, each once.
func (r *Received) All() []string {
	if r == nil {
		return nil
	}
	out := slices.Concat(r.Block, r.Files)
	slices.Sort(out)
	return slices.Compact(out)
}

func (r *Report) received(block, files []string) {
	if len(block)+len(files) == 0 {
		return
	}
	if r.Received == nil {
		r.Received = &Received{}
	}
	for _, p := range block {
		if !slices.Contains(r.Received.Block, p) {
			r.Received.Block = append(r.Received.Block, p)
		}
	}
	for _, p := range files {
		if !slices.Contains(r.Received.Files, p) {
			r.Received.Files = append(r.Received.Files, p)
		}
	}
}

// Last is the last round, or a zero one before any.
func (r Report) Last() Round {
	if len(r.Rounds) == 0 {
		return Round{}
	}
	return r.Rounds[len(r.Rounds)-1]
}

// Verified is what the agent says it ran to try the change end to end and what it saw, as of the round that stands for
// the change: see Judged. When that round does not try the change again, as one at the minor findings or one that kept
// the trial of the approved change, it is what the agent said in the round that did, and since is what it says of the
// rounds after it that kept its trial, when it says something else, a line for each.
func (r Report) Verified() (verified, since string) {
	i := r.approvedRound()
	if i < 0 || r.Rounds[i].Verified == "" {
		return r.Judged().Verified, ""
	}
	verified = r.Rounds[i].Verified
	var said []string
	for _, rd := range r.Rounds[i+1 : r.judgedAt()+1] {
		if (rd.Minors || rd.Kept > 0) && rd.Verified != "" && rd.Verified != verified && !slices.Contains(said, rd.Verified) {
			said = append(said, rd.Verified)
		}
	}
	return verified, strings.Join(said, "\n")
}

// Shortcuts is what the agent says it took as shortcuts, as of the last round that said it, or nothing when it says
// it took none.
func (r Report) Shortcuts() string {
	for i := len(r.Rounds) - 1; i >= 0; i-- {
		if said := r.Rounds[i].Shortcuts; said != "" {
			if noShortcuts(said) {
				return ""
			}
			return said
		}
	}
	return ""
}

// Proven is the round whose evidence map stands for the change: the one Judged says, or, when it is one at the minor
// findings or one that kept the trial of the approved change, which neither give a map nor have one checked, the round
// the reviewer approved.
func (r Report) Proven() Round {
	if i := r.approvedRound(); i >= 0 {
		return r.Rounds[i]
	}
	return r.Judged()
}

// approvedRound is the index of the round whose trial and maps stand for the one Judged says, when that one did not
// try the change: see standsOn. -1 when it did, or no round before it does.
func (r Report) approvedRound() int {
	at := r.judgedAt()
	if i := r.standsOn(at); i != at {
		return i
	}
	return -1
}

// MinorRounds is the most rounds at the minor findings of an approved change a task has in a run, outside its limit:
// the reviewer reads each, and what it still finds goes back to the agent while the round before changed something.
const MinorRounds = 3

// What a round leaves the next one to change: nothing, what the gates failed on, what its maps lack, or what the
// reviewer found. A round that owes it and changes nothing stops the task for the user, with a decision.
const (
	owesNothing = iota
	owesGates
	owesMaps
	owesReview
)

// minorsStand tells the agent at the minor findings of an approved change that the trial, the evidence and the maps
// of the change the reviewer approved stand.
const minorsStand = "\n\nThe trial of the change the reviewer approved, its evidence and its maps stand: do not try it end to end " +
	"again, nor give an evidence map or a work map, in this round. Its \"Verified:\" line says how you checked what you " +
	"changed in it.\n"

// Usage is the Claude plan's usage as the latest run of the task, its agent's or its reviewer's, reported it.
func (r Report) Usage() agent.Usage {
	var u agent.Usage
	for _, rd := range r.Rounds {
		if rd.Agent.Usage.Status != "" {
			u = rd.Agent.Usage
		}
		if rd.Review != nil && rd.Review.Agent.Usage.Status != "" {
			u = rd.Review.Agent.Usage
		}
		if rd.Review != nil && rd.Review.Confirm != nil && rd.Review.Confirm.Usage.Status != "" {
			u = rd.Review.Confirm.Usage
		}
	}
	if r.Plan != nil && r.Plan.Agent.Usage.Status != "" && len(r.Rounds) == 0 {
		u = r.Plan.Agent.Usage
	}
	if r.Describe != nil && r.Describe.Usage.Status != "" {
		u = r.Describe.Usage
	}
	if r.Learn != nil && r.Learn.Usage.Status != "" {
		u = r.Learn.Usage
	}
	if r.NoteReview != nil && r.NoteReview.Usage.Status != "" {
		u = r.NoteReview.Usage
	}
	if v := r.PullReview; v != nil {
		u = v.Agent.Usage
		if v.Confirm != nil && v.Confirm.Usage.Status != "" {
			u = v.Confirm.Usage
		}
	}
	return u
}

// Done reports whether the task is finished: its last round's agent ended well, left commits, every gate passed, its
// evidence map and its work map lacked nothing and the reviewer, when there is one, approved.
func (r Report) Done() bool {
	l := r.Last()
	if r.PullReview != nil {
		return r.PullReview.Verdict != "" && !r.NeedsHuman
	}
	if r.ReportOnly {
		return len(r.Rounds) > 0 && !r.NeedsHuman && r.Question == "" && !l.Agent.IsError && strings.TrimSpace(r.Written) != "" &&
			len(l.Unproven) == 0 && (l.Review == nil || l.Review.Approved())
	}
	return len(r.Rounds) > 0 && !r.NeedsHuman && r.Question == "" && !l.Agent.IsError && len(r.Commits) > 0 &&
		gates.Passed(l.Gates) && len(l.Unproven) == 0 && len(l.Undone) == 0 && (l.Review == nil || l.Review.Approved())
}

var (
	// workTools are Claude Code's default tools, which the agents in a task's worktree work with as a session does,
	// and workAllowed those they use without asking: the file tools only in the run's folders, as agent.Spec.allowed
	// makes them. Of the rest, kamar allows those agent.Spec.AllowRest opens.
	workTools   = []string{agent.DefaultTools}
	workAllowed = []string{"Read", "Edit", "Write", "Glob", "Grep", "Bash", "Agent", "Task", "Skill", "WebSearch", "WebFetch",
		"ToolSearch", "TodoWrite", "BashOutput", "KillShell", "Monitor"}
	noPush = []string{"Bash(git push *)"}
	// noSecrets keeps the agents of a task with secrets with hosts from asking kamar for them as a session of the user's does.
	noSecrets = []string{"Bash(kamar secrets *)", "Bash(*/kamar secrets *)"}
	// skillsDir is the only folder of .claude/ the task's agent may write in.
	skillsDir = filepath.Join(".claude", "skills")
)

// denials are the uses of a tool the agents in the task's worktree may not make: those its harness denies and, when it
// has secrets with hosts, those that ask kamar for their values.
func (t Task) denials() []string {
	denied := t.harness.Denials()
	if len(t.Hosted) > 0 {
		denied = append(denied, noSecrets...)
	}
	return denied
}

// workSpec is what every run in the task's agent's session shares: what it works with, the round's evidence folder
// and the hook that tells it the notes on the files it touches. Claude Code only reuses the session's prompt cache
// when they stay the same from run to run.
func workSpec(t Task, session, evidence string) agent.Spec {
	s := agent.Spec{Tools: workTools, Allowed: workAllowed, Denied: t.denials(), Writable: []string{skillsDir}, AllowRest: true,
		Resume: session, Trusted: true, UserSettings: t.harness.LoadsUserSettings(), Env: []string{EvidenceEnv + "=" + evidence}, Dirs: t.withCaptures([]string{evidence})}
	if s.UserSettings {
		s.AppendSystem = notASession
	}
	if t.hook.settings != "" {
		s.Settings, s.HookEvents, s.Dirs = t.hook.settings, true, append(s.Dirs, t.hook.dir)
	}
	if t.mcp != "" {
		s.MCPConfig, s.Allowed = t.mcp, slices.Concat(workAllowed, mcpAllowed(t.MCP, t.kamarMCP), userMCPAllowed(t.userMCP))
	}
	return s
}

// Run works a task in rounds: an agent makes the change in a worktree of kamar's clone, kamar commits what it left
// uncommitted, the gates judge the branch, and a reviewer reads it. When a gate fails or the reviewer asks for
// changes, the same agent fixes it in the next round; once the rounds run out, that round changes nothing or the
// reviewer finds the same problem again, the task needs a person. When the reviewer approves with minor findings, the
// agent has a round outside the limit to fix them or say why not, which the reviewer reads too: what it still finds
// goes back again, up to MinorRounds in a run, unless the round at them changed nothing. When the agent asks the user
// something, the task stops there and waits for the answer, which goes on with it as t.Reply. A run that stops short,
// by its limits or ctx, returns the report so far and the error; one its computer cut that goes on with ComputerBack
// goes on with the rounds that run had left.
func (f Factory) Run(ctx context.Context, t Task) (Report, error) {
	defer taskStarts()()
	if t.ID == "" {
		t.ID = newID()
	}
	f, dropTemp, err := f.withTemp(t.ID)
	if err != nil {
		return Report{ID: t.ID, ReportOnly: t.ReportOnly || t.Pull != nil, Machine: t.Machine}, fmt.Errorf("making its temporary folder: %w", err)
	}
	defer dropTemp(ctx)
	if t.Pull != nil {
		return f.reviewPull(ctx, t)
	}
	t = f.WithHarness(t)
	t, noted, closeProxy, err := f.withProxy(t)
	if err != nil {
		return Report{ID: t.ID, ReportOnly: t.ReportOnly, Machine: t.Machine}, err
	}
	defer closeProxy()
	r, err := f.runTask(ctx, t)
	r = noted(r)
	r.PlanWait = time.Time{}
	// Claude Code missing or signed out stops every task alike, and only a person can fix it: the task waits for them,
	// with what to do, rather than failing with what claude or exec said.
	if why := agent.Unavailable(err); why != nil && ctx.Err() == nil {
		r.NeedsHuman, r.Why, r.Question, r.Decision, err = true, why.Error(), "", nil, nil
	}
	if r.ID != "" && f.Data != "" {
		r.received(nil, hook.TaskShown(TaskBrainDir(f.Data, r.ID)))
	}
	return redactReport(r, t.Hidden()), err
}

func (f Factory) runTask(ctx context.Context, t Task) (r Report, err error) {
	r = Report{ID: t.ID, ReportOnly: t.ReportOnly, Machine: t.Machine}
	if r.ID == "" {
		r.ID = newID()
	}
	defer func() {
		if errors.Is(context.Cause(ctx), ErrPaused) {
			// What still runs then is tried again as the round goes on, which says so.
			_ = stopCutRound(context.WithoutCancel(ctx), r.Worktree.Dir)
		} else if ctx.Err() == nil && len(r.Rounds) > 0 && r.Worktree.Dir != "" {
			// What the setup started waits for the first round.
			stopComposeIn(ctx, r.Worktree.Dir)
		}
	}()
	if p := t.Prior; p != nil && p.Secret != "" && len(p.Rounds) == 0 && p.Worktree.Dir == "" && p.Plan == nil {
		// It waited for a secret of its MCP servers before anything ran: it starts now as a new task.
		t.Prior, t.Reply = nil, ""
	}
	if name, question := mcpMissing(t); name != "" {
		if t.Prior != nil {
			r = *t.Prior
			r.NeedsHuman, r.Why, r.Decision = false, "", nil
		}
		r.Question, r.Secret = question, name
		return r, nil
	}
	f.SweepMCP()
	if t.Prior != nil {
		// Whichever way the task goes on, a review that was cut ends first.
		if err := f.dropReviewCopies(ctx, r.ID); err != nil {
			return *t.Prior, err
		}
	}
	if path, err := f.writeMCP(r.ID, t); err != nil {
		return r, fmt.Errorf("writing the config of its MCP servers: %w", err)
	} else if path != "" {
		t.mcp, t.kamarMCP = path, f.Kamar != ""
		defer os.Remove(path)
	}
	t = t.back()
	var session, feedback, reviewedAt, lastEvidence string
	// reviewed is the review whose findings the next round is at, and reviewedAt the commit its reviewer reads on from,
	// none when it reads the whole change.
	var reviewed *Review
	// lastInbox says the session's last run took its prompt as stream-json, as an agent the user may talk to does.
	var lastInbox bool
	before, answered, cut := 0, false, false
	// finishing says the task goes on only to finish what comes after its rounds, as writing its pull request: its
	// computer stopped once the reviewer had approved its last round.
	finishing := false
	// again is what the user said to go on with a task that starts again: once Claude Code runs, or after its computer
	// went off before it said how it went.
	var again string
	// movedNote is what the agent of a task that goes on on another computer, or that starts as a new one would where
	// it had run, is told besides the task.
	var movedNote string
	// extra counts the rounds outside the limit: those at the minor findings of an approved change, which minors says
	// comes next, minorsRun counts in this run and minorsHad says the task had, in it or before, and the one that fixes
	// what one of them broke or left undone.
	extra, minors, minorsHad, minorsRun := 0, false, false, 0
	// closingRetried says the agent of an error's investigation was sent back once to write anew the decision its report
	// ends with, which kamar could not read: a second one it cannot read gives way to kamar's own.
	closingRetried := false
	// reask is what the agent is told to write again a question whose decision kamar could not take, reasked that it was
	// told so for the question it asks now, and reaskMinors that it asked it in a round at the minor findings.
	reask, reasked, reaskMinors := "", false, false
	// owed is what the last round left for the next one to change in the branch, if anything.
	owed := owesNothing
	// Whatever way the task ends once its agent has a session, but waiting for an answer or stopped, it says what it
	// learned: a task that failed teaches too.
	defer func() {
		if f.Learn == nil || !f.Learn() || session == "" || ctx.Err() != nil || r.Learn != nil || r.Question != "" || r.Secret != "" || r.Lost != "" {
			return
		}
		if lastEvidence == "" && len(r.Rounds) > 0 {
			lastEvidence = EvidenceDir(f.Data, r.ID, r.Last().Number)
		}
		var received []string
		if f.Data != "" {
			received = hook.TaskShown(TaskBrainDir(f.Data, r.ID))
		}
		received = slices.Concat(r.Received.All(), received)
		slices.Sort(received)
		var out learned
		out, r.Learn = f.learn(ctx, t, r.ID, session, lastEvidence, lastInbox, r.Worktree, slices.Compact(received))
		r.Learned, r.Checks, r.Served = out.notes, out.checks, out.served
		if len(r.Learned) > 0 && f.ReviewNotes != nil && f.ReviewNotes() && ctx.Err() == nil {
			r.NoteVerdicts, r.NoteReview = f.reviewNotes(ctx, t, r.ID, r.Learned, r.Worktree)
		}
	}()
	// inFlight is the round whose implementing agent runs, for Progress to hear of the session it starts, and sent
	// the session Progress last heard of for it. flightMu guards them while it runs, as its inbox is read apart.
	var flightMu sync.Mutex
	var inFlight *Round
	var sent string
	// progress has Progress hear the report so far, with the round in flight, if any, marked cut: if the run dies,
	// that is the last kamar knows of it.
	progress := func(inFlight ...Round) {
		if t.Progress == nil {
			return
		}
		snap := r
		snap.Rounds = slices.Clone(r.Rounds)
		for _, rd := range inFlight {
			rd.Cut = true
			snap.Rounds = append(snap.Rounds, rd)
		}
		t.Progress(redactReport(snap, t.Hidden()))
	}
	// waiting has Progress hear that the task waits for the plan, or no longer does.
	waiting := func() {
		flightMu.Lock()
		defer flightMu.Unlock()
		if inFlight != nil {
			progress(*inFlight)
		} else {
			progress()
		}
	}
	// userAsked has Progress hear that the user asked for something while the agent works: the change is read whole from
	// then on, also by the run that goes on with this one if it dies.
	userAsked := func() {
		flightMu.Lock()
		defer flightMu.Unlock()
		if inFlight == nil || inFlight.Approved == "" {
			return
		}
		inFlight.Approved = ""
		rd := *inFlight
		rd.Agent.SessionID = sent
		progress(rd)
	}
	t.planWait = &planHook{
		limited: func(res agent.Result, until time.Time) {
			if t.OnLimit != nil {
				t.OnLimit(fullUntil(res.Usage, until))
			}
			r.PlanWait = until.UTC()
			waiting()
		},
		freed: func() {
			r.PlanWait = time.Time{}
			waiting()
		},
	}
	// keep leaves in a round's evidence only what may be evidence, once its trial ends or, when it has none, once it
	// ends, and has OnEvidence hear of it.
	keep := func(rd *Round) {
		dir := EvidenceDir(f.Data, r.ID, rd.Number)
		if entries, err := os.ReadDir(dir); err != nil || (len(entries) == 0 && !rd.Tried) {
			return
		}
		rd.Evidence, rd.Dropped, rd.Flattened = keepEvidence(dir, EvidenceLeft(f.Data, r.ID, rd.Number), t.Hidden())
		if f.OnEvidence != nil {
			rd.Dropped = append(rd.Dropped, f.OnEvidence(r.ID, rd.Number, dir)...)
		}
	}
	end := func(rd Round) {
		rd.Ended = time.Now().UTC()
		if !rd.Tried && rd.Evidence == nil && rd.Dropped == nil {
			keep(&rd)
		}
		r.Rounds = append(r.Rounds, rd)
		progress()
	}
	// cutAt ends the task with the round left cut where its kamar stopped, for its agent to go on from there.
	cutAt := func(rd Round) (Report, error) {
		rd.Cut = true
		end(rd)
		return r, fmt.Errorf("the round was cut: %w", context.Cause(ctx))
	}
	if t.Progress != nil {
		on := t.OnEvent
		if on == nil {
			on = f.Runner.OnEvent
		}
		t.OnEvent = func(e agent.Event) {
			if id := sessionStarted(e); id != "" {
				flightMu.Lock()
				if inFlight != nil && id != sent {
					sent = id
					rd := *inFlight
					rd.Agent.SessionID = id
					progress(rd)
				}
				flightMu.Unlock()
			}
			if on != nil {
				on(e)
			}
		}
	}
	if t.Prior == nil {
		// One that ran before and never said how it went starts as a new one would, without what it left here.
		again, t.Reply = strings.TrimSpace(t.Reply), ""
		// What a run that could not say how it went did stays in a branch of its own, which its agent is told of.
		aside, aerr := f.setWorkAside(ctx, t, r.ID)
		if aerr != nil {
			return r, aerr
		}
		movedNote = asideNote(aside)
		// It may have worked in a worktree of its own or in one that was ready.
		_, serr := os.Stat(filepath.Join(f.Data, "worktrees", r.ID))
		if serr == nil || again != "" || len(aside) > 0 || len(takenBy(f.Data, r.ID)) > 0 {
			if err = f.dropWorktree(ctx, t.Source, r.ID); err != nil {
				return r, err
			}
		}
	}
	startsHere := t.startsHere()
	if p, ok := unblocked(t.Prior); ok && startsHere {
		// Without the round Claude Code could not run, as below, but with what it was told, which no agent heard; a new
		// agent that did not start has it in its NewAgent.
		if len(p.Rounds) < len(t.Prior.Rounds) && (t.Prior.NewAgent == nil || t.Prior.began()) {
			p = p.unheard(t.Prior.Last().Told)
		}
		t.Prior = &p
	}
	if startsHere && replans(t) {
		// Nothing of it is anywhere but the planner's questions: its worktree is made here anew.
		if err = f.dropWorktree(ctx, t.Source, r.ID); err != nil {
			return *t.Prior, err
		}
		prior := t.Prior.unheard(t.Reply)
		t.Reply = strings.Join(prior.Unheard, "\n\n")
		prior.Worktree, prior.Setup, prior.Lost, prior.Unheard = repo.Worktree{}, nil, "", nil
		if prior.Plan != nil {
			// The planner's session is where it ran: it reads the issue again, with what the user answered.
			plan := *prior.Plan
			plan.Agent.SessionID = ""
			prior.Plan = &plan
		}
		t.Prior = &prior
	}
	if t.Prior != nil && replans(t) {
		// The planner had not made the task: it makes it again, with what the user answered, before the first round.
		r = *t.Prior
		r.NeedsHuman, r.Why, r.Question, r.Decision = false, "", "", nil
		if r.Worktree.Dir == "" {
			if r.Worktree, r.Public, r.Setup, err = f.worktree(ctx, t, r.ID); err != nil {
				return r, err
			}
			r.Machine = t.Machine
		} else if _, serr := os.Stat(r.Worktree.Dir); serr != nil {
			r = r.lost(store.LostWorktree(r.Worktree.Dir), t.Reply)
			return r, fmt.Errorf("%s: %w", reason.WorktreeGone.Text(), serr)
		} else {
			t.letModelBy(ctx, r.Worktree)
		}
		prior := t.Prior.Plan
		if prior == nil {
			prior = &Plan{Issue: t.Text}
		}
		if t, err = f.planned(ctx, t, &r, prior, progress); err != nil || !r.Plan.Ready() {
			return r, err
		}
		t.Prior, t.Reply = nil, ""
		// No agent worked on it before: the one that does it starts as that of a new task.
		startsHere = false
	} else if startsHere {
		if r, err = f.startHere(ctx, t, r.ID); err != nil {
			return r, err
		}
		t.letModelBy(ctx, r.Worktree)
		before = len(r.Rounds)
		movedNote = movedPrompt(*t.Prior, r)
		progress()
	} else if p, ok := unblocked(t.Prior); ok && p.Session() == "" {
		// Claude Code could not run, missing or signed out, before its agent did anything to go on from: once the user
		// fixed it, the task starts again in its worktree, as a new one would.
		r = p
		if p.Worktree.Dir == "" {
			r = r.lost(store.LostNoWorktree, t.Reply)
			return r, errors.New(reason.NoWorktree.Text())
		}
		if _, serr := os.Stat(p.Worktree.Dir); serr != nil {
			r = r.lost(store.LostWorktree(p.Worktree.Dir), t.Reply)
			return r, fmt.Errorf("%s: %w", reason.WorktreeGone.Text(), serr)
		}
		t.letModelBy(ctx, p.Worktree)
		again = strings.TrimSpace(t.Reply)
		t.Prior, t.Reply = nil, ""
	} else if t.Prior != nil {
		prior := *t.Prior
		if ok {
			// Without the round Claude Code could not run, if it did no work: the agent goes on in its last session that
			// worked.
			prior = p
		}
		if r, session, err = goOn(prior, t.Reply); err != nil {
			return r, err
		}
		f.fetchBase(ctx, t)
		t.letModelBy(ctx, r.Worktree)
		before, answered, cut = len(r.Rounds), t.Prior.Question != "", r.Last().Cut
		if cut {
			if err := stopCutRound(ctx, r.Worktree.Dir); err != nil {
				return *t.Prior, err
			}
		}
		// Kamar had it go on after its computer stopped, or was paused, with nothing it was told and never heard: once its reviewer
		// approved its last round, only its pull request is left.
		finishing = isBack(t.Reply) && !strings.Contains(t.Reply, unfinishedBefore) && !cut && r.approvedAsIs()
	} else if r.Worktree, r.Public, r.Setup, err = f.worktree(ctx, t, r.ID); err != nil {
		return r, err
	} else if progress(); t.Plan {
		if t, err = f.planned(ctx, t, &r, nil, progress); err != nil || !r.Plan.Ready() {
			return r, err
		}
	}
	if (t.Prior == nil || startsHere) && t.Setup != "" && r.Setup == nil {
		o := f.setup(ctx, t, r.ID, r.Worktree)
		r.Setup = &o
		if !o.OK {
			r.NeedsHuman, r.Why = true, reason.SetupFailed.Text()
			return r, nil
		}
	}
	if t, err = f.placeCaptures(t, r.ID); err != nil {
		return r, err
	}
	t.hook = f.fileHookFor(t, r.ID, r.Worktree)
	t.public = r.Public
	minorsHad = slices.ContainsFunc(r.Rounds, func(rd Round) bool { return rd.Minors })
	// plain says the user only had the task do another round, with nothing of their own for the reviewer to hear.
	plain, unheard := false, ""
	if t.Prior != nil {
		if picked, adds := t.Prior.anotherRound(t.Reply); picked {
			// The round is at what stopped the task, as if it had not stopped. What its agent never heard goes in the
			// option too, and may be the user's.
			_, unheard, _ = strings.Cut(t.Reply, unfinishedBefore)
			_, users := comesBack(unheard)
			plain = !adds && !users
			if head, herr := r.Worktree.Head(ctx); herr == nil {
				reviewed, owed, feedback = t.Prior.owes(head)
			}
		}
	}
	// said is what the user told the agent besides the task, in earlier rounds, to go on and while it worked, for the
	// reviewer to judge the change against.
	var said []string
	for _, rd := range r.Rounds {
		if rd.Told != "" {
			said = append(said, rd.Told)
		}
	}
	var heardMu sync.Mutex
	inbox := t.Inbox
	if inbox != nil {
		inbox = func() []string {
			texts := t.Inbox()
			heardMu.Lock()
			said = append(said, texts...)
			heardMu.Unlock()
			if len(texts) > 0 {
				userAsked()
			}
			return texts
		}
	}
	// heard is how much the user has said so far, and heeded how much of it the last review took into account.
	heard := func() int {
		heardMu.Lock()
		defer heardMu.Unlock()
		return len(said)
	}
	heeded := heard()
	// back is the review that had approved the change this run goes on from, nil when its reviewer reads the change whole.
	var back *Review
	if t.Prior != nil && !t.ReportOnly {
		switch {
		case startsHere:
			back = r.approvedBefore(r.NewAgent.Told...)
		case plain:
			back = r.approvedBefore(unheard)
		default:
			back = r.approvedBefore(t.Reply)
		}
	}
	points, todo := donePoints(t.Text), todoPoints(t.Text)
	if t.ReportOnly {
		// A report changes no line for a work map to point at.
		todo = nil
	}
	// spent is how many rounds of its limit the run its computer cut had spent, when kamar has the task go on with it:
	// this one goes on with what is left, and with one at least, to finish the round that was cut. One cut at the minor
	// findings goes on at them, minorsCut, outside the limit as it was.
	limit, spent, minorsCut := f.rounds(), 0, false
	if onlyBack(t.Reply) {
		spent, minorsRun, closingRetried = r.soFar(t.Reply)
		reasked = closingRetried
		limit = max(limit-spent, 1)
		if minorsCut = cut && r.Last().Minors; minorsCut {
			minors = true
			minorsRun++
			if v := r.lastReview(); v.Head != "" {
				reviewedAt = v.Head
			}
		}
	}
	if finishing {
		limit = 0
	}
	for n := 1; n <= limit; n++ {
		if cutShort(ctx) {
			return r, context.Cause(ctx)
		}
		if t.GatesNow != nil {
			t.Gates = t.GatesNow()
		}
		round := Round{Number: before + n + extra, Machine: t.Machine, Minors: minors || reaskMinors, Started: time.Now().UTC()}
		if back != nil {
			round.Approved = back.Head
		}
		minors = false
		reasking := reask != ""
		fixing := owed
		owed = owesNothing
		var prompt string
		var perr error
		switch {
		case reasking:
			prompt, reask, reaskMinors = reask, "", false
		case n+extra == 1 && t.Prior != nil && !startsHere:
			prompt, perr = replyPrompt(r.Worktree, t.Reply, answered, cut)
			prompt += hostedNote(newlyHosted(t))
			if t.ReportOnly {
				prompt += reportReminder
			}
			if t.Investigates {
				prompt += closingAsk
			}
			round.Told = strings.TrimSpace(t.Reply)
			heardMu.Lock()
			said = append(said, round.Told)
			heardMu.Unlock()
		case round.Minors:
			prompt, perr = minorPrompt(r.Worktree, feedback)
		case n+extra == 1 && t.ReportOnly:
			prompt, perr = reportPrompt(r.Worktree, t.Text, t.Notes, secretNames(t.given()))
			prompt += hostedNote(t.Hosted) + f.searchNote(t.hook)
			if t.Notes != "" {
				r.received(t.NotePaths, nil)
			}
		case n+extra == 1:
			prompt, perr = implementPrompt(r.Worktree, t.Text, t.Notes, t.Verify, secretNames(t.given()))
			prompt += hostedNote(t.Hosted) + f.searchNote(t.hook)
			if t.kamarMCP {
				prompt += pagesNote
			}
			if t.Notes != "" {
				r.received(t.NotePaths, nil)
			}
		case t.ReportOnly:
			prompt, perr = reportFixPrompt(r.Worktree, feedback)
			if t.Investigates {
				prompt += closingAsk
			}
		default:
			prompt, perr = fixPrompt(r.Worktree, feedback)
		}
		if perr != nil {
			return r, perr
		}
		if n+extra == 1 {
			prompt += movedNote + t.capturesNote()
		}
		if t.publicIssues() {
			prompt += publicIssuesNote
		}
		if n+extra == 1 && startsHere {
			if round.Told = r.NewAgent.told(); round.Told != "" {
				heardMu.Lock()
				said = append(said, round.Told)
				heardMu.Unlock()
			}
		}
		if n+extra == 1 && again != "" {
			prompt += "\n\nWhat the user said when they had the task start again:\n\n" + again + "\n"
			round.Told = again
			heardMu.Lock()
			said = append(said, again)
			heardMu.Unlock()
		}
		if n+extra == 1 && plain {
			heeded = heard()
		}
		if earlier := minorFindings(r.Rounds); len(earlier) > 0 && !reasking {
			// Those of earlier rounds at them too: only what the agent still leaves of them reaches the pull request.
			prompt += minorsReminder(earlier)
		}
		if said := r.Shortcuts(); said != "" && !t.ReportOnly && !reasking {
			prompt += shortcutsReminder(said)
		}
		evidence, eerr := newEvidenceDir(f.Data, r.ID, round.Number)
		if eerr != nil {
			return r, fmt.Errorf("making the folder of its evidence: %w", eerr)
		}
		if reasking {
			// Its first prompt, in the same session, said what to give once the work is done.
		} else if round.Minors {
			// The change was approved with its trial, its evidence and its maps, which stand: this round neither tries
			// it again nor gives them again.
			if t.Verify != "" || len(points) > 0 || len(todo) > 0 {
				prompt += minorsStand
			}
		} else {
			if len(points) > 0 {
				prompt += proofsAsk(points)
			}
			if len(todo) > 0 {
				prompt += workAsk(todo)
			}
		}
		prompt += evidenceNote(evidence)
		if i := approvedIn(r.Rounds, round.Approved); i >= 0 && len(points) > 0 && !round.Minors {
			if i = r.standsOn(i); i >= 0 {
				prompt += "\n" + copyNote(EvidenceDir(f.Data, r.ID, r.Rounds[i].Number))
			}
		}
		if t.public {
			prompt += publicNote
		}
		if t.ReportOnly {
			prompt += f.writeIn(reportIn)
		} else {
			prompt += f.writeIn(summaryIn)
		}
		started, _ := r.Worktree.Head(ctx)
		toldBefore := heard()
		round.Agent.SessionID, inFlight, sent = session, &round, session
		progress(round)
		spec := workSpec(t, session, evidence)
		spec.Prompt, spec.Inbox = prompt, inbox
		lastEvidence, lastInbox = evidence, inbox != nil
		round.Agent, round.Log, err = f.implement(ctx, t, r.ID, runName(RunImplement, round.Number), spec, r.Worktree)
		round.Worked = time.Now().UTC()
		inFlight = nil
		if heard() > toldBefore {
			// The user asked for something while it worked: the change is read whole, as when they had it go on.
			back, round.Approved = nil, ""
		}
		if err != nil {
			if round.Agent.SessionID == "" {
				round.Agent.SessionID = session
			}
			round.Cut = cutShort(ctx)
			end(round)
			return r, fmt.Errorf("%s: %w", reason.AgentFailed.Text(), err)
		}
		if round.Agent.SessionID != "" {
			session = round.Agent.SessionID
		}
		stopLeftovers(context.WithoutCancel(ctx), r.Worktree.Dir)
		if t.ReportOnly {
			if err := reportRound(ctx, &r); err != nil {
				if cutShort(ctx) {
					return cutAt(round)
				}
				return r, err
			}
		} else if round.CommittedBy, err = f.commitLeftovers(ctx, r.Worktree, t); err != nil {
			if cutShort(ctx) {
				return cutAt(round)
			}
			return r, err
		}
		// changed says the round's agent changed the branch, as a round at the minor findings that left them all may not;
		// for one that goes on with a round cut at them, whether either did, since the review that found them.
		changed, since := false, started
		if minorsCut && n+extra == 1 {
			since = reviewedAt
		}
		if ended, err := r.Worktree.Head(ctx); err == nil && started != "" {
			changed = ended != since
			if ended != started {
				round.Changes, _ = r.Worktree.ChangesBetween(ctx, started, ended, 256<<10)
			}
		}
		if r.Commits, err = r.Worktree.Commits(ctx); err != nil {
			if cutShort(ctx) {
				return cutAt(round)
			}
			return r, err
		}
		if says, name, why := secretAsked(round.Agent.Text); name != "" && !round.Agent.IsError {
			round.Agent.Text, round.Asked, r.Question, r.Secret = says, why, why, name
			if r.Question == "" {
				r.Question = name
			}
			end(round)
			break
		}
		if t.Investigates {
			// Each round's report brings its own decision: one an earlier round gave no longer goes with it.
			r.Closing, r.closingDropped = nil, false
			if says, q := asked(round.Agent.Text); q != "" && !round.Agent.IsError {
				d, derr := closingOf(q, f.spanish())
				switch {
				case derr == nil:
					// The decision that closes the investigation waits for the report's review.
					round.Agent.Text, r.Closing, closingRetried = says, d, false
				case !closingRetried:
					// It is never a question of the agent's own: the agent writes it again, and the round does not count.
					closingRetried, round.Unread = true, true
					end(round)
					feedback = closingUnread(derr)
					extra++
					n--
					continue
				default:
					// Written wrong twice: the report goes on without it, and ends with kamar's own decision.
					round.Agent.Text, closingRetried, r.closingDropped = says, false, true
				}
			} else {
				closingRetried = false
			}
		}
		if says, q := asked(round.Agent.Text); q != "" && !round.Agent.IsError {
			d, derr := decisionOf(q)
			switch {
			case derr == nil:
				q, r.Decision = d.Text(), d
			case !meantDecision(q):
				// A question in words, as an agent may ask it.
			case !reasked:
				// The agent writes it again, with why, and the round does not count.
				round.Agent.Text, round.Unread, round.UnreadWhy = says, true, derr.Error()
				end(round)
				if !changed {
					// What it had to change in the branch it still has to, if it no longer asks.
					owed = fixing
				}
				reask, reasked, reaskMinors = questionUnread(derr), true, round.Minors
				extra++
				n--
				continue
			default:
				round.UnreadWhy = derr.Error()
				r.Decision, q = salvaged(q)
			}
			round.Agent.Text, round.Asked, r.Question = says, q, q
			end(round)
			break
		}
		reasked = false
		var given map[int]Proof
		if len(points) > 0 {
			round.Agent.Text, given = proofsOf(round.Agent.Text)
		}
		var work workSaid
		if len(todo) > 0 {
			round.Agent.Text, work = workOf(round.Agent.Text)
		}
		round.Verified = verifiedOf(round.Agent.Text)
		round.Shortcuts = shortcutsOf(round.Agent.Text)
		if t.ReportOnly && !round.Agent.IsError {
			round.Agent.Text, r.Issues = issuesOf(round.Agent.Text)
			r.Written = strings.TrimSpace(round.Agent.Text)
		}
		if minorsHad {
			round.Left = notFixedOf(round.Agent.Text)
		}
		if round.Agent.IsError && round.Minors {
			end(round)
			feedback = "Your last run stopped before it finished (" + round.Agent.Subtype + "). Check where you were with git " +
				"status and git log, and finish it.\n"
			extra++
			n--
			continue
		}
		if round.Agent.IsError || (len(r.Commits) == 0 && !t.ReportOnly) || (t.ReportOnly && r.Written == "") {
			end(round)
			r.Why = reason.NoChanges.Text()
			if t.ReportOnly {
				r.Why = reason.NoReport.Text()
			}
			if round.Agent.IsError {
				r.Why = reason.AgentStoppedRound.Text("what", round.Agent.Subtype, "n", round.Number)
			}
			break
		}
		if fixing == owesReview && !changed && !t.ReportOnly && heard() == heeded &&
			!work.differs(r.Rounds, todo) && !moreShortcuts(r.Rounds, round.Shortcuts) && !leaves(round.Agent.Text, *reviewed) {
			// The code is as the reviewer read it, and so are the work map, the list of what it removes and its shortcuts,
			// the agent gave no reason for the reviewer to judge and the user said nothing since: the gates, the trial and
			// the reviewer would say the same again.
			end(round)
			blocker, _ := firstBlocker(reviewed.Findings)
			r.NeedsHuman, r.Why = true, reason.ReviewerUnchanged.With(blocker)
			r.Decision = UnchangedStop(withoutShortcuts(withoutVerified(round.Agent.Text)), feedback, f.spanish())
			break
		}
		if !t.ReportOnly {
			round.Gates = f.runGates(ctx, r.Worktree, t)
		}
		if cutShort(ctx) {
			// The gates were stopped with it: what they say is not about the change.
			round.Gates = nil
			return cutAt(round)
		}
		// scope is what changed since the approved change this run goes on from, when the round is judged only by that.
		var scope *approved
		sinceApproved := func() {
			if scope = nil; back != nil && !round.Minors && gates.Passed(round.Gates) {
				scope = f.approvedSince(ctx, r, *back)
			}
			if round.Kept = 0; scope != nil && !round.Tried && scope.stands(t.Verify) {
				round.Kept = scope.at + 1
			}
		}
		sinceApproved()
		// The round at the minor findings is not tried again: the trial of the change the reviewer approved stands, and
		// its review reads only what changed since. Nor is one that changed nothing that may run since the approval.
		if gates.Passed(round.Gates) && t.Verify != "" && session != "" && !t.ReportOnly && !round.Minors && round.Kept == 0 {
			inFlight = &round
			tries := scope
			if scope != nil && !scope.wasTried(t.Verify) {
				// The approved change was never tried: there is no trial to add to.
				tries = nil
			}
			trial, _, moved, terr := f.trial(ctx, t, r.ID, round.Number, r.Worktree, session, evidence, points, todo, tries)
			lastInbox = false
			inFlight = nil
			round.Tried, round.Trial, round.TriedAt = true, &trial, time.Now().UTC()
			if tries != nil {
				round.TriedSince = tries.review.Head
			}
			keep(&round)
			if terr != nil {
				round.Cut = cutShort(ctx)
				end(round)
				return r, fmt.Errorf("%s: %w", reason.TrialFailed.Text(), terr)
			}
			if trial.SessionID != "" {
				session = trial.SessionID
			}
			if _, g := proofsOf(trial.Text); g != nil && len(points) > 0 {
				given = g
			}
			if _, w := workOf(trial.Text); len(todo) > 0 {
				// What the trial says again is the latest: it may have changed the code.
				if w.Map != nil {
					work.Map = w.Map
				}
				if w.listed() {
					work.Removes, work.Nothing = w.Removes, w.Nothing
				}
			}
			if v := verifiedOf(trial.Text); v != "" {
				round.Verified = v
			} else if trial.IsError {
				round.Verified = "not run: the agent stopped while trying it (" + trial.Subtype + ")"
			}
			if moved {
				changed = true
				if r.Commits, err = r.Worktree.Commits(ctx); err != nil {
					if cutShort(ctx) {
						return cutAt(round)
					}
					return r, err
				}
				round.Gates = f.runGates(ctx, r.Worktree, t)
				if cutShort(ctx) {
					round.Gates = nil
					return cutAt(round)
				}
				sinceApproved()
			}
		}
		if !round.Tried {
			keep(&round)
		}
		// In the round at the minor findings the maps of the approved round stand: it keeps only those its agent gave
		// anyway, which no point of its own leaves empty. One that kept the approved trial keeps its maps too.
		if len(points) > 0 && round.Kept == 0 && (!round.Minors || given != nil) {
			round.Proofs = mapProofs(points, given, round, evidence)
		}
		if len(todo) > 0 && round.Kept == 0 && (!round.Minors || work.Map != nil) {
			round.Work, round.Removes, round.RemovesNothing = mapWork(todo, work.Map, r.Worktree.Dir), work.Removes, work.Nothing
		}
		if !gates.Passed(round.Gates) {
			end(round)
			feedback = gateFeedback(round.Gates)
			if fixing == owesGates && !changed && n < limit {
				failed := failedGates(round.Gates)
				r.NeedsHuman, r.Why = true, reason.GatesUnchanged.With(strings.Join(failed, ", "))
				r.Decision = GatesUnchangedStop(failed, feedback, f.spanish())
				break
			}
			owed = owesGates
			if round.Minors {
				// The round at the minor findings does not count, nor does the fix of what it broke.
				extra++
				n--
				continue
			}
			if n == limit {
				r.NeedsHuman, r.Why = true, reason.Gates.With(strings.Join(failedGates(round.Gates), ", "), "n", spent+n)
				r.Decision = GatesStop(spent+n, failedGates(round.Gates), feedback, f.spanish())
			}
			continue
		}
		if !f.Review {
			end(round)
			break
		}
		// What can be checked without judgement goes back to the agent before a reviewer reads the change; not in the
		// round at the minor findings, which the evidence and the maps of the round the reviewer approved stand for, nor in
		// one that kept them.
		if !round.Minors && round.Kept == 0 {
			round.Unproven = unproven(round.Proofs, round, evidence, false)
		}
		var lines map[string][]repo.Lines
		if len(todo) > 0 && !round.Minors && round.Kept == 0 {
			var cerr error
			lines, cerr = r.Worktree.ChangedLines(ctx)
			if cerr != nil {
				if cutShort(ctx) {
					return cutAt(round)
				}
				return r, cerr
			}
			round.Undone = undone(round.Work, work.listed(), lines, false)
		}
		if len(round.Unproven) > 0 || len(round.Undone) > 0 {
			asked := r.Last()
			end(round)
			feedback = ""
			if len(round.Unproven) > 0 {
				feedback = proofsFeedback(round.Unproven, evidence)
			}
			if len(round.Undone) > 0 {
				feedback += workFeedback(round.Undone)
			}
			if round.Minors {
				extra++
				n--
				continue
			}
			if fixing == owesMaps && !changed && slices.Equal(round.Unproven, asked.Unproven) && slices.Equal(round.Undone, asked.Undone) {
				lacks := slices.Concat(round.Unproven, round.Undone)
				r.NeedsHuman, r.Why = true, reason.ProofsUnchanged.Text()+lacking(lacks)
				if len(round.Unproven) == 0 {
					r.Why = reason.WorkMapUnchanged.Text() + lacking(lacks)
				}
				es := f.spanish()
				if es {
					lacks = unproven(round.Proofs, round, evidence, es)
					if len(round.Undone) > 0 {
						lacks = append(lacks, undone(round.Work, work.listed(), lines, es)...)
					}
				}
				r.Decision = MapsUnchangedStop(lacks, feedback, !t.ReportOnly, es)
				break
			}
			owed = owesMaps
			if n == limit {
				r.NeedsHuman, r.Why = true, reason.Proofs.Text("n", spent+n)+lacking(round.Unproven)
				if len(round.Unproven) == 0 {
					r.Why = reason.WorkMap.Text("n", spent+n) + lacking(round.Undone)
				}
			}
			continue
		}
		head, herr := r.Worktree.Head(ctx)
		if herr != nil {
			if cutShort(ctx) {
				return cutAt(round)
			}
			return r, herr
		}
		heardMu.Lock()
		told := append([]string(nil), said...)
		heardMu.Unlock()
		var review Review
		var rerr error
		if t.ReportOnly {
			review, rerr = f.reviewReport(ctx, t, r.ID, r, reviewed, told, round)
		} else {
			var approved string
			if scope == nil && round.TriedSince != "" {
				// Its trial changed so much that the change is read whole again, but it was only of what changed since.
				approved = strings.Join(Report{Rounds: append(slices.Clone(r.Rounds), round)}.earlierTrials(len(r.Rounds)), "\n")
			}
			if round.Minors {
				// How the agent tried the change the reviewer approved, before its rounds at the minor findings.
				if approved, _ = r.Verified(); approved != "" {
					approved = strings.Join(append(r.earlierTrials(r.standsOn(len(r.Rounds)-1)), approved), "\n")
				}
			}
			last, reply := replied(append(slices.Clone(r.Rounds), round), r.NewAgent)
			if scope != nil && (last == nil || last.Approved() && last.Head == scope.review.Head) {
				last = &scope.review
			}
			lastAt := reviewedAt
			if last != nil && scope == nil && (!round.Minors || back == nil) && r.lastReview().Since != "" {
				// The review before was only of what changed since the approval, which this one no longer goes on from: it
				// reads the change whole, and hears of those findings.
				lastAt, reply = "", cmp.Or(reply, "It said nothing of them.")
			}
			review, rerr = f.review(ctx, t, r.ID, r.Worktree, last, lastAt, reply, told, round, approved, scope, r)
			switch {
			case scope != nil:
				review.Since = scope.review.Head
			case round.Minors && back != nil:
				review.Since = r.lastReview().Since
			default:
				// It read the change whole, or on from a review that did: that one is where the next round goes on from.
				back = nil
			}
		}
		review.At, review.Head = time.Now().UTC(), head
		round.Review = &review
		if agent.Unavailable(rerr) != nil {
			// Claude Code could not run the reviewer: there is no review, and an empty one would read as approved.
			round.Review = nil
		}
		round.Cut = rerr != nil && cutShort(ctx)
		end(round)
		if rerr != nil {
			return r, fmt.Errorf("%s: %w", reason.ReviewerFailed.Text(), rerr)
		}
		heeded = len(told)
		again, back := repeated(r.Rounds)
		// The reviewer read again the code it had asked to change, for what the agent said of it, such as its work map.
		same := !t.ReportOnly && reviewed != nil && asksForCode(reviewed.Findings) && head == reviewed.Head
		if asksForCode(review.Findings) {
			owed = owesReview
		}
		switch {
		case review.Tampered && t.ReportOnly:
			r.NeedsHuman, r.Why = true, reason.ReviewerChangedFiles.Text()
		case review.Tampered:
			r.NeedsHuman, r.Why = true, reason.ReviewerChanged.Text()
		case review.Invalid != "":
			r.NeedsHuman, r.Why = true, reason.NoVerdict.With(review.Invalid)
		case !review.Approved() && back && (n < limit || round.Minors):
			what, _ := firstBlocker([]Finding{again})
			r.NeedsHuman, r.Why = true, reason.ReviewerAgain.With(what)
			r.Decision = RepeatStop(what, reviewFeedback(review), !t.ReportOnly, f.spanish())
		case !review.Approved() && same:
			blocker, _ := firstBlocker(review.Findings)
			r.NeedsHuman, r.Why = true, reason.ReviewerUnchanged.With(blocker)
			r.Decision = UnchangedStop(withoutShortcuts(withoutVerified(round.Agent.Text)), reviewFeedback(review), f.spanish())
		case !review.Approved() && round.Minors:
			feedback, reviewed, reviewedAt = reviewFeedback(review), &review, head
			extra++
			n--
			continue
		case !review.Approved() && n == limit:
			blocker, _ := firstBlocker(review.Findings)
			r.NeedsHuman, r.Why = true, reason.Reviewer.With(blocker, "n", spent+n)
			r.Decision = ReviewerStop(spent+n, reviewFeedback(review), f.spanish())
		case !review.Approved() && t.ReportOnly:
			feedback, reviewed, reviewedAt = reportFeedback(review), &review, head
			continue
		case !review.Approved():
			feedback, reviewed, reviewedAt = reviewFeedback(review), &review, head
			continue
		case len(review.Open()) > 0 && !t.ReportOnly && minorsRun < MinorRounds && (!round.Minors || changed):
			// The minor findings go back to the agent, in a round of their own that does not count, as long as the
			// reviewer finds some, up to MinorRounds in a run: once a round at them changes nothing, another would not
			// either. Those the task ends with are still open, and say so on the task and in its pull request. The agent
			// hears nothing of what a second reading showed wrong.
			feedback, reviewed, reviewedAt = listFindings(review.Open()), &review, head
			minors, minorsHad = true, true
			minorsRun++
			extra++
			n--
			continue
		}
		break
	}
	if t.Investigates && r.Done() {
		// The report is approved: the user decides what kamar does with the error.
		d := r.Closing
		if d == nil {
			d = defaultClosing(f.spanish())
		}
		r.Decision, r.Question, r.Closing = d, d.Text(), nil
	}
	if r.Commits, err = r.Worktree.Commits(ctx); err != nil {
		return r, err
	}
	if r.DiffStat, err = r.Worktree.DiffStat(ctx); err != nil {
		return r, err
	}
	if r.Log, err = r.Worktree.Log(ctx); err != nil {
		return r, err
	}
	if r.Changes, err = r.Worktree.Changes(ctx, 1<<20); err != nil {
		return r, err
	}
	if session != "" && ctx.Err() == nil && r.Publishable() {
		// Each round writes the pull request's title and description anew from the branch as it ends up, so that they
		// do not go on saying what an earlier round did and a later one changed.
		public, template := f.public(ctx, t), prTemplate(r.Worktree.Dir)
		if lastEvidence == "" && len(r.Rounds) > 0 {
			lastEvidence = EvidenceDir(f.Data, r.ID, r.Last().Number)
		}
		title, description := r.Title, r.Description
		prompt := describePromptFor(public, template, branchNow(r))
		r.Title, r.Description, r.Describe = f.describe(ctx, t, r.ID, session, lastEvidence, lastInbox, r.Worktree, prompt)
		r.Template = template != ""
		if r.Title == "" {
			// A round whose agent wrote none keeps the title of the round before.
			r.Title = title
		}
		switch {
		case r.Description == "" && description != "":
			// Or the description of the round before.
			r.Description = description
		case r.Description == "" && r.Template && !public:
			// With no description from the agent yet, the pull request starts from the template as it is, for a
			// person to fill.
			r.Description = template
		}
	}
	return r, ctx.Err()
}

// heavySlot lets one task at a time on this computer run its setup or its gates, which may take all its cores and
// much of its memory, such as a test suite run in parallel; the agents of the others go on meanwhile.
var heavySlot = make(chan struct{}, 1)

// heavyTurn waits for this computer's heavySlot, and reports whether it got it before ctx ended.
func heavyTurn(ctx context.Context) bool {
	select {
	case heavySlot <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// PytestWorkers is the environment variable that has pytest -n auto start one process per core this computer gives
// each of the slots tasks it runs at once, two at least, or the one kamar was started with, when it was.
func PytestWorkers(cores, slots int) string {
	const name = "PYTEST_XDIST_AUTO_NUM_WORKERS"
	if v, ok := os.LookupEnv(name); ok {
		return name + "=" + v
	}
	return fmt.Sprintf("%s=%d", name, max(cores/max(slots, 1), 2))
}

// runGates runs the task's gates, and runs again once the ones that failed, but for those that ran out of time: one
// that passes the second time on the same change is flaky, and counts as passed, marked so for the user to see,
// rather than costing the agent a round over something its change did not break. A gate with paths the change does
// not touch is skipped, unless what the change touches cannot be told. They run in this computer's heavy turn.
func (f Factory) runGates(ctx context.Context, w repo.Worktree, t Task) []gates.Outcome {
	limit, env := f.limit(f.Limits.Gate, 15*time.Minute), slices.Concat(f.Env, t.secretEnv())
	if len(t.Gates) == 0 {
		return nil
	}
	changed, known := touchedFiles(ctx, w)
	var run []gates.Gate
	for _, g := range t.Gates {
		if !known || g.Touched(changed) {
			run = append(run, g)
		}
	}
	out := make([]gates.Outcome, 0, len(t.Gates))
	if len(run) > 0 {
		if !heavyTurn(ctx) {
			for _, g := range t.Gates {
				if slices.ContainsFunc(run, g.Same) {
					out = append(out, gates.Outcome{Gate: g, ExitCode: -1, Output: "stopped while waiting for its turn: " + ctx.Err().Error()})
				} else {
					out = append(out, gates.Skip(g))
				}
			}
			return out
		}
		defer func() { <-heavySlot }()
		f.keepTemp()
		noteCompose(ctx, w.Dir)
		defer stopComposeIn(context.WithoutCancel(ctx), w.Dir)
	}
	ran := gates.RunEnv(ctx, w.Dir, run, limit, env)
	for _, g := range t.Gates {
		if i := slices.IndexFunc(run, g.Same); i >= 0 {
			out = append(out, ran[i])
			run, ran = slices.Delete(run, i, i+1), slices.Delete(ran, i, i+1)
		} else {
			out = append(out, gates.Skip(g))
		}
	}
	var again []gates.Gate
	for _, o := range out {
		if !o.OK && !o.TimedOut {
			again = append(again, o.Gate)
		}
	}
	if len(again) == 0 || ctx.Err() != nil {
		return out
	}
	second := gates.RunEnv(ctx, w.Dir, again, limit, env)
	for i, o := range out {
		for _, s := range second {
			if !o.OK && s.OK && s.Gate.Same(o.Gate) {
				s.Flaky = true
				out[i] = s
			}
		}
	}
	return out
}

// touchedFiles are the files the worktree's branch changes from its base, renamed ones by both names, and whether
// they could be told.
func touchedFiles(ctx context.Context, w repo.Worktree) ([]string, bool) {
	if w.Base == "" {
		return nil, false
	}
	out, err := exec.CommandContext(ctx, "git", "-C", w.Dir, "-c", "core.quotePath=false", "diff", "--name-only", "--no-renames", w.Base+"...HEAD").Output()
	if err != nil {
		return nil, false
	}
	var files []string
	for _, p := range strings.Split(string(out), "\n") {
		if p = strings.TrimSpace(p); p != "" {
			files = append(files, p)
		}
	}
	return files, true
}

// unblocked is the report of a task that stopped because Claude Code was not installed or not signed in, which needs
// no person any longer: without its last round when Claude Code could not run its agent there, as that round did no
// work and left no session to go on in; with it when its agent worked and Claude Code stopped after, at the trial or
// the review, as the agent goes on in its session with what it did. False for any other task.
func unblocked(prior *Report) (Report, bool) {
	if prior == nil || !prior.NeedsHuman || !agent.Said(prior.Why) {
		return Report{}, false
	}
	r := *prior
	r.Rounds = slices.Clone(prior.Rounds)
	if n := len(r.Rounds); n > 0 && !worked(r.Rounds[n-1]) {
		r.Rounds = r.Rounds[:n-1]
	}
	r.NeedsHuman, r.Why, r.Question, r.Decision = false, "", "", nil
	return r, true
}

// worked says a round's agent did its work: it was judged by the gates, tried or reviewed, or changed the branch,
// which only follows an implementing run that ended well.
func worked(rd Round) bool {
	return rd.Tried || rd.Review != nil || rd.Gates != nil || len(rd.Changes) > 0 || rd.CommittedBy
}

// Judged is the round whose gates and review stand for the change as the task ends: its last one, or the last before it
// that changed or judged anything when the task stopped for a person after rounds that did not.
func (r Report) Judged() Round {
	if i := r.judgedAt(); i >= 0 {
		return r.Rounds[i]
	}
	return Round{}
}

// judgedAt is the index of the round Judged says, or -1 before any.
func (r Report) judgedAt() int {
	for i := len(r.Rounds) - 1; i >= 0 && r.NeedsHuman && !r.Rounds[i].Cut; i-- {
		if worked(r.Rounds[i]) {
			return i
		}
	}
	return len(r.Rounds) - 1
}

// approvedAsIs says the task's last round ended whole and the reviewer approved it, with no finding left for a round
// of its own: all its rounds had to do is done, and what comes after them, as writing its pull request, is left.
func (r Report) approvedAsIs() bool {
	l := r.Last()
	return r.Done() && !l.Cut && l.Review != nil && strings.TrimSpace(l.Review.Summary) != "" &&
		len(l.Review.Open()) == 0
}

// goOn is the report of a task that ran before, ready for its agent to go on with reply: in the same worktree and in
// the session of its last run.
func goOn(prior Report, reply string) (Report, string, error) {
	if strings.TrimSpace(reply) == "" {
		return prior, "", errors.New("say how the task goes on")
	}
	session := prior.Session()
	if session == "" {
		return prior, "", errors.New(reason.NoSession.Text())
	}
	if prior.Worktree.Dir == "" {
		return prior, "", errors.New(reason.NoWorktree.Text())
	}
	if _, err := os.Stat(prior.Worktree.Dir); err != nil {
		prior = prior.lost(store.LostWorktree(prior.Worktree.Dir), reply)
		return prior, "", fmt.Errorf("%s: %w", reason.WorktreeGone.Text(), err)
	}
	r := prior
	r.Rounds = slices.Clone(prior.Rounds)
	r.NeedsHuman, r.Why, r.Question, r.Decision = false, "", "", nil
	return r, session, nil
}

// ErrCut, as the cause that ends a task's run, or wrapped in it, says the process running the task is stopping, as
// kamar worker or kamar's server when they are stopped: the round in flight is left cut, for its agent to go on from
// where it was once the user says so.
var ErrCut = errors.New("the kamar running it stopped")

// ErrPaused is the ErrCut of a computer the user paused, to free its memory: what the round left running in its
// worktree stops with it, rather than as the round goes on.
var ErrPaused = fmt.Errorf("its computer was paused: %w", ErrCut)

// cutShort says the task's run ends because the process running it is stopping, not for anything of the task's own.
func cutShort(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), ErrCut)
}

// sessionStarted is the session an agent's run starts, from its init event, or nothing for any other event.
func sessionStarted(e agent.Event) string {
	if e.Type != "system" || e.Subtype != "init" {
		return ""
	}
	var init struct {
		SessionID string `json:"session_id"`
	}
	if json.Unmarshal(e.Raw, &init) != nil {
		return ""
	}
	return init.SessionID
}

// summaryIn is the line of an implementing prompt that has the agent write its summary in the user's language.
const summaryIn = "Write your final summary in %s. Write code, comments and commit messages as the repository does, whatever language that is."

// goOns is how many times an implementing agent that ran out of turns or time goes on in its session, as long as it
// changed something in the worktree since it started or last went on.
const goOns = 3

// implement runs an implementing agent and, when it runs out of turns or time while it is still changing the worktree,
// has it go on in its session, up to goOns times. Each time is logged as <name>-2, <name>-3 and so on, and the result
// adds up their turns, tokens and time; its cost is the session's, which already counts the times before.
func (f Factory) implement(ctx context.Context, t Task, id, name string, s agent.Spec, w repo.Worktree) (agent.Result, string, error) {
	before, _ := w.Snapshot(ctx)
	res, log, err := f.run(ctx, t, id, name, s, w)
	for n := 2; n <= goOns+1; n++ {
		what := ranOut(ctx, res, err)
		if what == "" || res.SessionID == "" {
			break
		}
		now, serr := w.Snapshot(ctx)
		if serr != nil || now == before {
			break
		}
		before = now
		prompt, perr := ranOutPrompt(w, what)
		if perr != nil {
			return res, log, perr
		}
		s.Prompt, s.Resume = prompt+f.writeIn(summaryIn), res.SessionID
		prior := res
		res, log, err = f.run(ctx, t, id, runName(name, n), s, w)
		res = goneOn(res, prior)
		if res.Usage.Status == "" {
			res.Usage = prior.Usage
		}
	}
	return res, log, err
}

// ranOut is what an agent's run ran out of, "turns" or "time", or nothing when it ended otherwise. Time is the run's
// own limit: ctx ending stops the task instead.
func ranOut(ctx context.Context, res agent.Result, err error) string {
	switch {
	case ctx.Err() != nil:
		return ""
	case err == nil && res.Subtype == "error_max_turns":
		return "turns"
	case errors.Is(err, context.DeadlineExceeded):
		return "time"
	}
	return ""
}

// run runs one agent in the worktree with the factory's settings, its events logged in runs/<id>/<name>.jsonl.
func (f Factory) run(ctx context.Context, t Task, id, name string, s agent.Spec, w repo.Worktree) (agent.Result, string, error) {
	return f.runLogged(ctx, t, id, name, s, w, os.O_TRUNC)
}

// runLogged is run with its log opened in mode: os.O_TRUNC starts it anew, and os.O_APPEND goes on in that of the run
// before of the same name.
func (f Factory) runLogged(ctx context.Context, t Task, id, name string, s agent.Spec, w repo.Worktree, mode int) (agent.Result, string, error) {
	phase, kind, round, ok := RunOf(name)
	if !ok {
		return agent.Result{}, "", fmt.Errorf("the factory has no run %s: see RunKinds", name)
	}
	path := filepath.Join(f.Data, "runs", id, name+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return agent.Result{}, "", err
	}
	log, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|mode, 0o666)
	if err != nil {
		return agent.Result{}, "", err
	}
	defer log.Close()
	limit := f.limit(f.Limits.Agent, 30*time.Minute)
	actx, cancel := context.WithTimeout(ctx, limit)
	f.keepTemp()
	runner := f.Runner
	if t.OnEvent != nil {
		runner.OnEvent = t.OnEvent
	}
	var out io.Writer = log
	if hidden := t.Hidden(); len(hidden) > 0 {
		out = redactWriter{w: log, secrets: hidden}
		if on := runner.OnEvent; on != nil {
			runner.OnEvent = func(e agent.Event) {
				e.Raw = json.RawMessage(vault.Redact(string(e.Raw), hidden))
				on(e)
			}
		}
	}
	s.Dir, s.Temp, s.Log, s.Env = w.Dir, f.temp, out, slices.Concat(f.Env, f.Identity.Env(), t.secretEnv(), s.Env, []string{agent.InFactory + "=1"})
	if s.Settings == "" {
		s.Settings = agentSettings
	}
	if !s.Trusted {
		s.Settings = untrustedSettings
	}
	// A secret of several words may be cut in two in what the agent is writing, where nothing would hide it.
	s.Partial = t.OnEvent != nil && !slices.ContainsFunc(slices.Collect(maps.Values(t.Hidden())), func(v string) bool { return strings.ContainsAny(v, " \t\r\n") })
	if s.Trusted && slices.Contains(s.Tools, agent.DefaultTools) && w.Dir != "" {
		// Its subagents may ask for a worktree of their own.
		if s.Settings, err = withSubtrees(s.Settings, w.Dir); err != nil {
			return agent.Result{}, "", err
		}
		noteCompose(ctx, w.Dir)
		if s.Settings, err = agent.OnlyKnownTools(s.Settings); err != nil {
			return agent.Result{}, "", err
		}
		s.Worktrees = subtreesDir(w.Dir)
		if err := os.MkdirAll(s.Worktrees, 0o700); err != nil {
			return agent.Result{}, "", err
		}
		defer f.tidySubtrees(context.WithoutCancel(ctx), t.Source, w)
	}
	ran := f.agentRun(kind.Agent)
	s.Model, s.Effort = ran.Model, ran.Effort
	if s.MaxTurns == 0 {
		s.MaxTurns = f.maxTurns()
	}
	prompt := s.Prompt
	// The run is told its limits, those of actx and s that cut it, for it to plan around them.
	budget := func(actx context.Context) {
		if until, ok := actx.Deadline(); ok && prompt != "" {
			s.Prompt = prompt + budgetLine(phase, limit, until, s.MaxTurns)
		}
	}
	budget(actx)
	moved := f.carry(runner, s.Resume)
	res, err := runner.Run(actx, s)
	cancel()
	// A run the plan's limit stopped is no failure: the task waits for the plan and the same run goes on in its session.
	for t.planWait != nil && res.Limited && ctx.Err() == nil {
		// On the wall clock, as the plan's time is: a monotonic reading would have the wait count on that clock.
		until := res.Frees
		if now := time.Now().Round(0); !until.After(now) {
			until = now.Add(PlanRecheck)
		}
		t.planWait.limited(res, until)
		line, _ := json.Marshal(map[string]any{"type": "kamar_plan", "until": until.UTC(), "at": time.Now().UTC()})
		out.Write(append(line, '\n'))
		if werr := f.waitPlan(ctx, until, moved); werr != nil {
			return res, path, werr
		}
		t.planWait.freed()
		if res.SessionID != "" && !s.Ephemeral {
			prompt, s.Resume, s.SessionID = planFreedPrompt, res.SessionID, ""
		}
		prior := res
		actx, cancel = context.WithTimeout(ctx, limit)
		budget(actx)
		moved = f.carry(runner, s.Resume)
		res, err = runner.Run(actx, s)
		cancel()
		// The stopped run's usage is not carried on: the plan took the run that went on.
		res = goneOn(res, prior)
	}
	res.Agent, res.Phase, res.Round, res.Model, res.Effort = kind.Agent, phase, round, s.Model, s.Effort
	res.Tools, res.Denied, res.MCP, res.MissingMCP = s.Tools, s.Denied, t.mcpServers(s), t.missingMCP()
	return res, path, err
}

// missingMCP are the user's MCP servers chosen for the task's agents that this computer's Claude Code does not have,
// such as one whose name was mistyped.
func (t Task) missingMCP() []string {
	var out []string
	for _, name := range t.harness.UserMCP {
		if _, ok := t.userMCP[name]; !ok && name != kamarMCP {
			out = append(out, name)
		}
	}
	return out
}

// mcpServers are the names of the MCP servers a run of the task reaches: those of its --mcp-config, kamar's only when
// the run may use its tools.
func (t Task) mcpServers(s agent.Spec) []string {
	if s.MCPConfig == "" || s.MCPConfig != t.mcp {
		return nil
	}
	var out []string
	if t.kamarMCP && slices.ContainsFunc(s.Allowed, func(a string) bool { return strings.HasPrefix(a, "mcp__"+kamarMCP+"__") }) {
		out = append(out, kamarMCP)
	}
	for _, m := range t.MCP {
		out = append(out, m.Name)
	}
	for _, a := range userMCPAllowed(t.userMCP) {
		out = append(out, strings.TrimPrefix(a, "mcp__"))
	}
	return out
}

// WithHarness is t with what kamar.yaml has its agents work with, and with the user's MCP servers it names, whose keys
// Hidden then hides.
func (f Factory) WithHarness(t Task) Task {
	t.harness = f.harness()
	t.userMCP = userMCPServers(t.harness.UserMCP)
	return t
}

// harness is what the agents of a task work with besides Claude Code's defaults, as Agents says.
func (f Factory) harness() config.Harness {
	if f.Agents == nil {
		return config.Harness{}
	}
	return f.Agents().Harness
}

// agentRun is the model and effort the agent of a name runs with: the factory's own when it has them, or what
// Agents says, defaults filled in.
func (f Factory) agentRun(name string) config.AgentRun {
	var a config.Agents
	if f.Agents != nil {
		a = f.Agents()
	}
	r := a.Of(name)
	if f.Model != "" {
		r.Model = f.Model
	}
	if f.Effort != "" {
		r.Effort = f.Effort
	}
	return r
}

// planFreedPrompt is what a run the plan's limit stopped is told when it goes on, once the plan takes runs again.
const planFreedPrompt = "The Claude plan's usage limit stopped your last run before it finished, and it has started over. " +
	"Go on with what you were doing, from where you were, and end as you were asked to."

// PlanRecheck is how long a task the plan's limit stopped waits before it tries again, when the plan did not say when
// it frees or that time has passed and it still rejects the run.
const PlanRecheck = time.Minute

// fullUntil is the usage a run the plan's limit stopped reports to the queue: a window it says is full, with no time
// to free or one past, is full until the task tries again.
func fullUntil(u agent.Usage, until time.Time) agent.Usage {
	u.Status = "rejected"
	for _, w := range []*agent.Window{&u.FiveHour, &u.SevenDay} {
		if w.Status == "rejected" && !w.ResetsAt.After(time.Now()) {
			w.ResetsAt = until
		}
	}
	if u.FiveHour.Status != "rejected" && u.SevenDay.Status != "rejected" {
		u.FiveHour = agent.Window{Utilization: 1, ResetsAt: until, Status: "rejected"}
	}
	return u
}

// planHook is how a task's runs tell its run that the plan's limit stopped one, which waits for the plan, and that
// the plan freed again.
type planHook struct {
	limited func(res agent.Result, until time.Time)
	freed   func()
}

// waitPlan waits until the plan frees, at until by the wall clock, until the tasks run with another account, as moved
// says, or until ctx ends.
func (f Factory) waitPlan(ctx context.Context, until time.Time, moved <-chan struct{}) error {
	if f.WaitPlan != nil {
		return f.WaitPlan(ctx, until)
	}
	// A timer counts on the monotonic clock, which may run ahead of the wall clock the plan's time is on.
	until = until.Round(0)
	for d := time.Until(until); d > 0; d = time.Until(until) {
		timer := time.NewTimer(d)
		select {
		case <-timer.C:
		case <-moved:
			timer.Stop()
			return nil
		case <-ctx.Done():
			timer.Stop()
			return context.Cause(ctx)
		}
	}
	return nil
}

// carry readies a run of the tasks' account: the session it goes on in, when it does, is brought to the folder of the
// account the tasks run with now, which may be another than its run before had. It returns what closes once the tasks
// run with another account.
func (f Factory) carry(r agent.Runner, session string) <-chan struct{} {
	moved := account.TasksMoved()
	if r.ConfigDir == "" && f.Data != "" {
		// One that cannot come says so as Claude Code fails to find it.
		_ = account.CarrySession(f.Data, "", session)
	}
	return moved
}

// commitLeftovers commits what the agent left uncommitted, and reports whether there was anything.
func (f Factory) commitLeftovers(ctx context.Context, w repo.Worktree, t Task) (bool, error) {
	dirty, err := w.Dirty(ctx)
	if err != nil || !dirty {
		return false, err
	}
	return true, w.CommitAll(ctx, f.Identity, leftoversMessage(t, t.public))
}

// leftoversMessage is the message of a commit kamar makes of what an agent of the task left uncommitted.
func leftoversMessage(t Task, public bool) string {
	if public {
		return publicLeftoversSubject
	}
	return leftoversSubject + "\n\nTask: " + firstLine(t.Text)
}

// minorFindings are the minor findings that went back to the agent in the task's rounds at them, each once, or none.
func minorFindings(rounds []Round) []Finding {
	var fs []Finding
	for i, rd := range rounds {
		if !rd.Minors || i == 0 || rounds[i-1].Review == nil {
			continue
		}
		for _, f := range rounds[i-1].Review.Open() {
			if !slices.Contains(fs, f) {
				fs = append(fs, f)
			}
		}
	}
	return fs
}

// stillLeft is what the agent says it leaves unfixed of the minor findings, as of the last round since its round at
// them that ended with its say: one cut short, or that asked the user, leaves it to the round that goes on.
func stillLeft(rounds []Round) []string {
	var left []string
	had := false
	for _, rd := range rounds {
		had = had || rd.Minors
		if had && !rd.Cut && rd.Asked == "" && !rd.Unread && !rd.Agent.IsError {
			left = rd.Left
		}
	}
	return left
}

// leftoversSubject is the subject of the commit kamar makes of what an agent left uncommitted, and
// publicLeftoversSubject its subject on a public repository.
const (
	leftoversSubject       = "Uncommitted work of the agent"
	publicLeftoversSubject = "Add remaining changes"
)

// worktree brings the task's clone up to date and makes the task's worktree in it, one task of a clone at a time, on
// a branch for anyone to read when its repository is public, which it reports. It takes the worktree this computer
// kept ready for the task's base when there is one, and then reports the setup, when it need not run again.
func (f Factory) worktree(ctx context.Context, t Task, id string) (repo.Worktree, bool, *gates.Outcome, error) {
	public := f.public(ctx, t)
	branch := BranchOf(id, t.Issue)
	if public {
		branch = PublicBranchOf(id, t.Issue)
	}
	w, setup, err := f.worktreeAt(ctx, t, filepath.Join(f.Data, "worktrees", id), branch, true)
	if err == nil {
		err = t.proxy.Also(filepath.Base(w.Dir))
		t.letModelBy(ctx, w)
	}
	return w, public, setup, err
}

// setup runs the repository's setup command in a new worktree, with where it is, its clone, the task and a free
// port, for an app the task runs to listen on without clashing with another task's. It runs in this computer's heavy
// turn.
func (f Factory) setup(ctx context.Context, t Task, id string, w repo.Worktree, extra ...string) gates.Outcome {
	env := append([]string{"KAMAR_WORKTREE=" + w.Dir, "KAMAR_CLONE=" + repo.CloneDir(f.Data, t.Source), "KAMAR_TASK=" + id}, extra...)
	if l, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
		env = append(env, fmt.Sprintf("KAMAR_PORT=%d", l.Addr().(*net.TCPAddr).Port))
		l.Close()
	}
	if !heavyTurn(ctx) {
		return gates.Outcome{Gate: gates.Gate{Name: "setup", Command: t.Setup}, ExitCode: -1,
			Output: "stopped while waiting for its turn: " + ctx.Err().Error()}
	}
	defer func() { <-heavySlot }()
	f.keepTemp()
	noteCompose(ctx, w.Dir)
	o := gates.Setup(ctx, w.Dir, t.Setup, f.limit(f.Limits.Gate, 15*time.Minute), slices.Concat(f.Env, env, t.secretEnv()))
	if o.OK {
		if err := w.IgnoreUntracked(ctx); err != nil {
			o.OK, o.Output = false, o.Output+"\nkamar could not keep what the setup made out of commits: "+err.Error()
		}
	}
	return o
}

// worktreeAt makes a worktree at dir on a new branch from the task's base, in its clone brought up to date, or, with
// ready, takes the one kept ready for that base, as takeReady does.
func (f Factory) worktreeAt(ctx context.Context, t Task, at, branch string, ready bool) (repo.Worktree, *gates.Outcome, error) {
	dir := repo.CloneDir(f.Data, t.Source)
	var w repo.Worktree
	var setup *gates.Outcome
	var err error
	repo.Locked(dir, func() {
		var clone repo.Clone
		if clone, err = repo.Sync(ctx, t.Source, dir, f.token(t.Source)); err != nil {
			return
		}
		base := t.Base
		if base == "" {
			if base, err = clone.DefaultBranch(ctx); err != nil {
				return
			}
		}
		if ready {
			var ok bool
			if w, setup, ok = f.takeReady(ctx, clone, t, filepath.Base(at), base, branch); ok {
				return
			}
		}
		w, err = clone.AddWorktree(ctx, at, branch, base)
	})
	return w, setup, err
}

// fetchBase brings the task's clone up to date before its agent goes on, so that its worktree, which shares the
// clone's refs, finds origin's branches as they are now: the agent may have no access of its own to read a private
// repository with, as on a computer where only kamar's token reaches GitHub. A fetch that fails leaves the clone as it
// was: the agent goes on all the same.
func (f Factory) fetchBase(ctx context.Context, t Task) {
	dir := repo.CloneDir(f.Data, t.Source)
	repo.Locked(dir, func() { _, _ = repo.Sync(ctx, t.Source, dir, f.token(t.Source)) })
}

func (f Factory) limit(d, otherwise time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return otherwise
}

func (f Factory) maxTurns() int {
	return max(f.Limits.MaxTurns, 0)
}

// rounds is the most rounds of a task before it needs a person: Limits.Rounds when set, as --rounds sets it; else
// what Rounds says, as kamar.yaml's rounds does; else 2.
func (f Factory) rounds() int {
	if f.Limits.Rounds > 0 {
		return f.Limits.Rounds
	}
	if f.Rounds != nil {
		if n := f.Rounds(); n > 0 {
			return n
		}
	}
	return config.DefaultRounds
}

// soFar is what the run its computer cut had done, as the task goes on with reply, only that its computer is back: how
// many rounds of its limit it had spent and how many at the minor findings it had, both without those cut, and whether
// its agent was writing anew a decision kamar could not read. That run started with the last thing its agent was told
// besides that its computer was back, or with the task.
func (r Report) soFar(reply string) (spent, minors int, unread bool) {
	from := len(r.Rounds)
	for from > 0 && onlyBack(reply) {
		from--
		if told := r.Rounds[from].Told; told != "" {
			reply = told
		}
	}
	// atMinors says the last rounds are at the minor findings: the one that fixes what they broke takes the place, in the
	// limit, of the one the reviewer approved.
	atMinors := false
	for _, rd := range r.Rounds[from:] {
		if rd.Minors && !atMinors {
			atMinors = true
			spent--
		}
		switch {
		case rd.Cut:
			continue
		case rd.Unread:
		case rd.Minors:
			minors++
		default:
			spent++
			atMinors = false
		}
		unread = rd.Unread
	}
	return spent, minors, unread
}

// lastReview is the last review of a whole round, or a zero one before any.
func (r Report) lastReview() Review {
	for _, rd := range slices.Backward(r.Rounds) {
		if !rd.Cut && rd.Review != nil {
			return *rd.Review
		}
	}
	return Review{}
}

// onlyBack says what a task was told is only that its computer is back, without anything it was told before and had
// not heard, which started a run of its own.
func onlyBack(told string) bool {
	return isBack(told) && !strings.Contains(told, unfinishedBefore)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

func newID() string {
	raw := make([]byte, 4)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

// secretEnv is a run's secrets as environment variables.
func secretEnv(secrets map[string]string) []string {
	env := make([]string, 0, len(secrets))
	for name, value := range secrets {
		env = append(env, name+"="+value)
	}
	sort.Strings(env)
	return env
}

// secretNames are the names of a run's secrets its agent finds in its environment: all but those that would change
// the account of its Claude Code, which only its gates and setup get.
func secretNames(secrets map[string]string) []string {
	names := make([]string, 0, len(secrets))
	for name := range secrets {
		if !proc.ClaudeAccountVar(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// redactWriter hides the values of a run's secrets in what it writes to its log.
type redactWriter struct {
	w       io.Writer
	secrets map[string]string
}

func (r redactWriter) Write(p []byte) (int, error) {
	if _, err := r.w.Write([]byte(vault.Redact(string(p), r.secrets))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// redactReport hides the values of a run's secrets in all its report says: what the agents said and ran, the gates'
// output, the setup's, the notes they propose.
func redactReport(r Report, secrets map[string]string) Report {
	if len(secrets) == 0 {
		return r
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return r
	}
	var out Report
	if err := json.Unmarshal([]byte(vault.Redact(string(raw), secrets)), &out); err != nil {
		return r
	}
	return out
}
