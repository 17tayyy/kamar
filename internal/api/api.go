// Package api serves kamar to its apps over HTTP: what it knows as JSON, what happens as it happens as server-sent
// events, and the interface itself, to the devices the user paired at a terminal.
package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/17tayyy/kamar/internal/access"
	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/attach"
	"github.com/17tayyy/kamar/internal/busy"
	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/desktop"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/push"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
	"github.com/17tayyy/kamar/internal/upgrade"
	"github.com/17tayyy/kamar/internal/vault"
)

// Server answers for kamar: Tools are the user's own tools, as kamar mcp serves them; Data is kamar's data folder,
// where the runs of tasks are logged; Web, when set, serves the interface. Sources are where the issues come from,
// GitHub's and Linear's. Config is kamar.yaml,
// which the apps change in their settings, and Keys the keys they may save, such as the GitHub token. PushKeys,
// when set, sign the notifications sent to the devices that take them, through PushClient or the default client.
type Server struct {
	pageKeyOnce sync.Once
	pageSecret  []byte

	Store   *store.Store
	Tools   *mcp.Server
	Strange *strange.Strange
	Data    string
	Web     http.Handler
	Hub     Hub
	Sources map[string]Source
	Config  *config.Live
	Keys    map[string]Key
	// UsageStreak counts the readings of the plan's usage kamar cannot make sense of; store.DefaultStreak unless set.
	UsageStreak *store.Streak
	// Autostart, when set, is how the factory works alone, which says where the backlog stands to start.
	Autostart *queue.Autostart

	PushKeys   *push.Keys
	PushClient *http.Client

	// Access, when set, lets through only what came through Cloudflare Access.
	Access *access.Verifier
	// Version is this kamar's, which the user's computers run too: they update themselves to it.
	Version string
	// Slots is how many agents kamar's server runs at once, 0 when it runs none.
	Slots int
	// Update, when set, says what version runs and how kamar's updates of itself went.
	Update func() upgrade.Status
	// Memory, when set, says how the server holds the processes of its tasks to a memory limit.
	Memory func() MemoryState
	// Accounts, when set, keeps the conversations of the server itself to the Claude account its settings give them.
	Accounts *account.Keeper
	// GitHubAPI is where GitHub's API is, when not where kamar.yaml says, as in tests.
	GitHubAPI string
	// Worktrees removes the worktrees of the tasks kamar's server ran, once their pull requests close.
	Worktrees Worktrees
	// Vault, when set, keeps the secrets the user gives the agents.
	Vault *vault.Vault
	// Detector, when set, has an agent read a repository and propose its setup and gates.
	Detector  func(ctx context.Context, source, base string) (factory.RepoSetup, error)
	Publisher func(ctx context.Context, source string) (factory.Publisher, error)
	// WakeWatcher, when set, has the watcher look at the pull requests now rather than on its next pass.
	WakeWatcher func()
	// Revert, when set, opens the pull request that undoes one kamar merged by itself, with the user's reason.
	Revert func(ctx context.Context, name string, number int, reason string) (github.Opened, error)
	// Work counts what kamar's server does itself, such as merging or writing a summary, which its updates wait for.
	Work *busy.Work
	// Holding, when set, says whether the Claude plan is so used that no task may start, on a computer either.
	Holding func() bool
	// OnFinish, when set, hears of each task a computer ran once it ended, as the queue's own do.
	OnFinish func(ctx context.Context, id string)
	// IssueFor, when set, is a task's text as its issue reads now, which a computer's planner reads as the queue's does.
	IssueFor func(ctx context.Context, t store.Task) string
	// NotesFor, when set, is what the user's brain says for a task, which a computer's agents read as the queue's do.
	NotesFor func(ctx context.Context, t store.Task) memory.Work
	// BrainFor, when set, is the brain the notes a computer's task learns are judged against, as the queue's are.
	BrainFor func(ctx context.Context, t store.Task) map[string]string
	// PreferencesFor, when set, are the user's own notes, which only the learning of a computer's task weighs what it
	// learned against, as the queue's does.
	PreferencesFor func(ctx context.Context, t store.Task) map[string]string
	// NoteWordsFor, when set, is what the user said of the notes they corrected, as the queue's is.
	NoteWordsFor func(ctx context.Context, t store.Task) map[string]string
	// ShelvesFor, when set, are the shelves of the brain of a computer's task's repository, as the queue's are.
	ShelvesFor func(ctx context.Context, t store.Task) []string
	// DecisionsFor, when set, are the decision notes of a computer's task's project, as the queue's are.
	DecisionsFor func(ctx context.Context, t store.Task) map[string]string
	// ShelfNotesFor, when set, are the notes a computer's task reads on its own, as the queue's are.
	ShelfNotesFor func(ctx context.Context, t store.Task) map[string]memory.NoteCopy
	// OnStart, when set, hears of each task a computer takes, as it starts there.
	OnStart func(ctx context.Context, id string)
	// Stale, when set, says whether the next queued task of a computer no longer has to run, after giving it back.
	Stale func(ctx context.Context, t store.Task) bool
	// OnPlanned, when set, hears of each task a computer runs whose planner made it ready for an agent.
	OnPlanned func(ctx context.Context, id string)
	// Notes, when set, writes the notes of a release, as the factory does.
	Notes func(ctx context.Context, in factory.ReleaseInput) (factory.ReleaseNotes, error)
	// Review, when set, prepares the review of the inbox, as the factory does.
	Review func(ctx context.Context, in factory.ReviewInput) (factory.InboxReview, error)
	// Now, when set, is the time, as in tests.
	Now func() time.Time
	// ReadyWait, when set, is how long a request for work waits for its task to be readied, instead of answerWait.
	ReadyWait time.Duration
	// ReadyLimit, when set, is how long readying a task may take in all, instead of readyLimit.
	ReadyLimit time.Duration

	ctx   context.Context
	turns sync.WaitGroup
	// chores are what goes on of the conversations after what started it, such as tidying an archived one's worktree:
	// ServeListener waits for them before it returns.
	chores sync.WaitGroup
	mu     sync.Mutex
	// placesMu holds a change of the order of the computers, or of what they take, until it is kept.
	placesMu sync.Mutex
	// said are the first sentences of the reports read, by their task and when it ended.
	said         map[string]string
	whos         whoCache
	brainKept    brainKept
	news         news
	github       flows
	rereading    map[string]bool
	rereads      sync.WaitGroup
	detecting    map[string]bool
	writingNotes writing
	reviewing    writing
	joining      joins
	address      string
	chats        *chat.Host
	feeds        map[string]*Hub
	workerWake   map[string]chan struct{}
	// workerTakes is what the kamar worker of each paired device says it takes besides what every one does: say, a message
	// with its files, worktree, a conversation in a worktree of a folder of the user's or from a base of its own,
	// account, the Claude account of its conversations, and git, reading, committing and pushing a conversation's worktree.
	workerTakes map[string][]string
	// orders are what each paired device is to do about signing in to the account of its conversations, until it takes
	// them, and logins how the last signing in of each computer went, kept only here as they hold Claude's address.
	orders map[string][]account.Order
	logins map[string]account.Login
	// settledPulls is what the user just did on pull requests, by pullKeyOf, until kamar reads them again.
	settledPulls map[string]settledPull
	// addLogins are how the last signing in of each computer to another account of its own went.
	addLogins map[string]account.Login
	// chatTurns are the locks of lockChat, by conversation.
	chatTurns map[string]*sync.Mutex
	// tidies are the orders to tidy a conversation's worktree that are not over, by conversation.
	tidies map[string]tidies
	drafts drafts
	// modes are the changes of permission mode Claude Code has not answered yet, by the id of the request.
	modes sync.Map
	// fast is how the fast mode of each running conversation's Claude Code stands, by conversation, for those that have one.
	fast sync.Map
	// gitWaits are the answers to git commands that requests wait for from the user's computers, by conversation and
	// request, as "id:request".
	gitWaits sync.Map
	// untold is why kamar could not tell each pull request's task to change what it decided alone, by "owner/name#n",
	// so that trying it again on each pass says it once.
	untold sync.Map
	// pairs counts the pairings each origin asked for, so that none takes every place of those that wait.
	pairs limiter
	// readyings are the tasks being readied for the computers that asked for work, by task, until they have them.
	readyings map[string]*readying
	// shelving says the librarian goes through the brain now, as the user asked.
	shelving atomic.Bool
	// checking says that kamar checks the brain now, as the user asked, and checkFailed why it could not the last time.
	checking    atomic.Bool
	checkFailed atomic.Pointer[checkFailure]
}

const cookie = "kamar_token"

// Serve listens on addr until ctx ends, and tells the clients that listen for events whenever what they show
// changes, whoever changed it.
func (s *Server) Serve(ctx context.Context, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return s.ServeListener(ctx, ln)
}

// ServeListener is Serve on a listener of the caller's.
func (s *Server) ServeListener(ctx context.Context, ln net.Listener) error {
	s.ctx = ctx
	h := s.Handler()
	if s.Access != nil {
		h = s.Access.Handler(h)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	go s.watch(ctx, 2*time.Second)
	s.settleChats()
	go s.watchChats(ctx, 5*time.Second)
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
	}()
	err := srv.Serve(ln)
	s.turns.Wait()
	s.waitChores()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// watch publishes a changed event whenever the store's version moves, and tells the user what happened that they
// would want to know.
func (s *Server) watch(ctx context.Context, every time.Duration) {
	last, _ := s.Store.Version()
	byOthers := s.Config.ByOthers()
	board := ""
	var lapsed, summed, released time.Time
	s.lookForNews(ctx)
	looked := time.Now()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if time.Since(lapsed) > 30*time.Second {
			lapsed = time.Now()
			if n, err := s.Store.Lapse(machineQuiet); err == nil && n > 0 {
				s.Hub.Publish(Event{Type: "changed"})
			}
		}
		if time.Since(summed) > 30*time.Second {
			summed = time.Now()
			s.summarize(ctx, summed)
		}
		if time.Since(released) > time.Minute {
			released = time.Now()
			s.releaseNews(ctx, released)
		}
		if n, err := s.Store.EndPauses(time.Now()); err == nil && n > 0 {
			s.Hub.Publish(Event{Type: "changed"})
		}
		if v, err := s.Store.Version(); err == nil && v != last {
			last = v
			s.Hub.Publish(Event{Type: "changed"})
			s.lookForNews(ctx)
			looked = time.Now()
		} else if time.Since(looked) > time.Minute {
			// Neither a setting nor the hour move the version, and either may make something news.
			looked = time.Now()
			s.lookForNews(ctx)
		}
		// What this kamar saves of its settings, whoever saved it tells.
		if n := s.Config.ByOthers(); n != byOthers {
			byOthers = n
			s.Hub.Publish(Event{Type: "changed"})
		}
		board = s.hearBoard(board)
	}
}

// Handler routes the API, and everything else to the interface.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	open := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, guard(h)) }
	paired := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, guard(s.paired(h))) }

	open("POST /api/pair", s.limited(&s.pairs, pairsPerOrigin, store.PairingLife, s.startPairing))
	open("GET /api/pair/{id}", s.claimPairing)
	paired("GET /api/me", s.me)
	paired("POST /api/unpair", s.unpair)
	paired("GET /api/events", s.events)
	paired("POST /api/presence", s.presence)
	paired("GET /api/push", s.pushState)
	paired("POST /api/push/subscribe", s.subscribe)
	paired("POST /api/push/unsubscribe", s.unsubscribe)
	paired("POST /api/push/test", s.testPush)

	paired("GET /api/frame", s.frame)
	// The app reads the status whole: the status tool gives it in short to a Claude Code session.
	paired("GET /api/status", s.tool("status", whole(query("project"))))
	paired("GET /api/board", s.getBoard)
	paired("GET /api/prs", s.getPrs)
	paired("GET /api/prs/merged", s.getMergedPrs)
	paired("GET /api/history", s.getHistory)
	paired("GET /api/auto", s.getAuto)
	paired("GET /api/performance", s.getPerformance)
	paired("GET /api/history/to-release", s.getHistoryToRelease)
	paired("GET /api/work/{id}", s.getWork)
	paired("GET /api/work/{owner}/{name}/{number}", s.getPullWork)
	paired("GET /api/happened", s.tool("what_happened", query("since", "repo", "project", "whole")))
	paired("GET /api/metrics", s.tool("get_metrics", query("weeks", "repo", "project", "tasks", "agents", "brain")))
	paired("GET /api/tasks", s.tool("list_tasks", query("state", "repo", "limit", "project", "q", "after")))
	paired("POST /api/tasks", s.tool("add_task", body))
	paired("GET /api/tasks/{id}", s.tool("get_task", path("id")))
	paired("GET /api/tasks/{id}/log", s.taskLog)
	paired("GET /api/tasks/{id}/evidence/{round}/{name}", s.taskEvidence)
	paired("GET /api/tasks/{id}/changes", s.taskChanges)
	paired("POST /api/tasks/{id}/duplicate", s.duplicateTask)
	paired("POST /api/tasks/{id}/edit", s.editTask)
	paired("POST /api/tasks/{id}/delete", s.deleteTask)
	paired("POST /api/tasks/{id}/say", s.sayToTask)
	paired("GET /api/tasks/{id}/messages", s.taskMessages)
	paired("POST /api/tasks/{id}/cancel", s.tool("cancel_task", pathAndMaybe("id")))
	paired("POST /api/tasks/{id}/start", s.tool("start_task", pathAnd("id")))
	paired("POST /api/tasks/{id}/machine", s.tool("set_machine", pathAnd("id")))
	paired("POST /api/tasks/{id}/start-mode", s.tool("set_start", pathAnd("id")))
	paired("GET /api/autostart", s.autostartNow)
	paired("GET /api/schedules", s.tool("list_schedules", nil))
	paired("POST /api/schedules", s.tool("add_schedule", body))
	paired("GET /api/schedules/{id}", s.tool("get_schedule", path("id")))
	paired("POST /api/schedules/{id}/edit", s.tool("edit_schedule", pathAnd("id")))
	paired("POST /api/schedules/{id}/switch", s.tool("switch_schedule", pathAnd("id")))
	paired("POST /api/schedules/{id}/run", s.tool("run_schedule", pathAndMaybe("id")))
	paired("POST /api/schedules/{id}/delete", s.tool("delete_schedule", pathAndMaybe("id")))
	paired("GET /api/runs", s.tool("list_runs", query("limit", "after", "project")))
	paired("GET /api/guards", s.tool("list_guards", nil))
	paired("POST /api/guards", s.tool("add_guard", body))
	paired("GET /api/guards/{id}", s.tool("get_guard", path("id")))
	paired("POST /api/guards/{id}/edit", s.tool("edit_guard", pathAnd("id")))
	paired("POST /api/guards/{id}/switch", s.tool("switch_guard", pathAnd("id")))
	paired("POST /api/guards/{id}/delete", s.tool("delete_guard", pathAndMaybe("id")))
	paired("POST /api/alerts/retry", s.tool("retry_alert", body))
	paired("POST /api/tasks/{id}/leave", s.leaveTask)
	paired("POST /api/tasks/{id}/publish", s.doing(busy.Publish, s.tool("publish_task", path("id"))))
	paired("POST /api/tasks/{id}/answer", s.tool("answer_task", pathAnd("id")))
	paired("GET /api/pulls", s.tool("list_pulls", query("repo", "state", "limit", "project", "author", "q", "after")))
	paired("GET /api/pulls/{owner}/{name}/{number}", s.tool("get_pull", pull))
	paired("GET /api/pulls/{owner}/{name}/{number}/changes", s.pullChanges)
	paired("GET /api/pulls/{owner}/{name}/{number}/activity", s.pullActivity)
	paired("POST /api/pulls/{owner}/{name}/{number}/act", s.actOnPull)
	paired("POST /api/pulls/{owner}/{name}/{number}/revert", s.doing(busy.Revert, s.revertPull))
	paired("POST /api/pulls/{owner}/{name}/{number}/brief", s.askBrief)
	paired("POST /api/pulls/{owner}/{name}/{number}/changes", s.askChanges)
	paired("GET /api/pulls/{owner}/{name}/{number}/decisions", s.pullDecisions)
	paired("POST /api/pulls/{owner}/{name}/{number}/decisions/{id}", s.answerPullDecision)
	paired("POST /api/pulls/{owner}/{name}/{number}/decisions/{id}/draft", s.pullDraft)
	paired("GET /api/decisions", s.openDecisions)
	paired("GET /api/machines", s.machines)
	paired("POST /api/machines/connect", s.connectMachine)
	paired("GET /api/machines/places", s.places)
	paired("POST /api/machines/repos", s.setMachineRepos)
	paired("POST /api/machines/order", s.setMachineOrder)
	paired("POST /api/machines/settings", s.setMachine)
	paired("POST /api/machines/settings/forget", s.forgetMachine)
	paired("POST /api/machines/pause", s.tool("pause_machine", body))
	paired("POST /api/machines/resume", s.tool("resume_machine", body))
	paired("GET /api/machines/server", s.serverMemory)
	paired("POST /api/machines/chats", s.setChatAccount)
	paired("POST /api/machines/chats/login", s.loginChatAccount)
	paired("POST /api/machines/accounts", s.setAccounts)
	paired("POST /api/machines/accounts/login", s.loginAccount)
	paired("POST /api/machines/join", s.startJoin)
	mux.HandleFunc("GET /api/join/{code}", s.joinScript)
	mux.HandleFunc("GET /api/join/{code}/kamar", s.joinBinary)
	mux.HandleFunc("POST /api/join/{code}/config", s.joinConfig)
	paired("GET /api/app/windows", s.desktopApp)
	paired("GET /api/app/windows/download", s.downloadDesktopApp)
	paired("POST /api/worker/claim", s.claimWork)
	paired("POST /api/worker/access", s.keepServiceToken)
	paired("GET /api/worker/kamar", s.workerBinary)
	paired("GET /api/worker/tasks/{id}/github", s.workGitHub)
	mux.Handle("POST /api/worker/tasks/{id}/log", s.paired(s.appendLog))
	mux.Handle("POST /api/worker/tasks/{id}/evidence/{round}/{name}", s.paired(s.putEvidence))
	paired("POST /api/worker/usage", s.workUsage)
	paired("POST /api/worker/ready-cut", s.workReadyCut)
	paired("POST /api/worker/account", s.workAccount)
	paired("POST /api/worker/setup", s.workSetup)
	paired("POST /api/worker/tasks/{id}/finish", s.finishWork)
	paired("POST /api/worker/tasks/{id}/report", s.workReport)
	paired("POST /api/worker/tasks/{id}/live", s.workLive)
	paired("POST /api/worker/tasks/{id}/planned", s.workPlanned)
	paired("POST /api/worker/tasks/{id}/pr", s.workPR)
	paired("POST /api/worker/tasks/{id}/prtext", s.workPRText)
	paired("POST /api/worker/tasks/{id}/published", s.workPublished)
	paired("GET /api/worker/tasks/{id}/stop", s.workStop)
	paired("GET /api/worker/tasks/{id}/overlaps", s.workOverlaps)
	paired("POST /api/worker/checks/{id}", s.workChecked)
	paired("POST /api/worker/tasks/{id}/inbox", s.workInbox)
	paired("GET /api/worker/tasks/{id}/gates", s.workGates)
	paired("GET /api/worker/tasks/{id}/captures/{file}", s.workCapture)
	paired("POST /api/worker/chats/poll", s.pollWorker(s.chatsAlong))
	paired("POST /api/worker/chats/{id}/lines", s.workChatLines)
	paired("POST /api/worker/chats/{id}/ended", s.workChatEnded)
	paired("GET /api/chats", s.listChats)
	paired("POST /api/chats", s.createChat)
	paired("GET /api/chats/commands", s.chatCommands)
	paired("GET /api/chats/search", s.searchChats)
	paired("GET /api/chats/models", s.chatModels)
	paired("GET /api/chats/{id}", s.getChat)
	paired("GET /api/chats/{id}/events", s.chatStream)
	paired("GET /api/chats/{id}/files/{file}", s.chatFile)
	paired("GET /api/chats/{id}/changes", s.getChatChanges)
	paired("GET /api/chats/{id}/changes/{seq}", s.getTurnChanges)
	paired("GET /api/chats/{id}/tasks", s.chatTasks)
	paired("POST /api/chats/{id}/messages", s.sayChat)
	paired("POST /api/chats/{id}/interrupt", s.interruptChat)
	paired("POST /api/chats/{id}/queue/{item}/send", s.sendQueuedNow)
	paired("POST /api/chats/{id}/queue/{item}/remove", s.unqueueChat)
	paired("POST /api/chats/{id}/permissions/{request}", s.answerChat)
	paired("POST /api/chats/{id}/close", s.closeChat)
	paired("POST /api/chats/{id}/continue", s.continueChat)
	paired("POST /api/chats/{id}/fork", s.forkChat)
	paired("POST /api/chats/{id}/title", s.renameChat)
	paired("POST /api/chats/{id}/model", s.modelChat)
	paired("POST /api/chats/{id}/mode", s.modeChat)
	paired("POST /api/chats/{id}/fast", s.fastChat)
	paired("POST /api/chats/{id}/pin", s.pinChat)
	paired("POST /api/chats/{id}/archive", s.archiveChat)
	paired("GET /api/chats/{id}/follows", s.chatFollows)
	paired("POST /api/chats/{id}/follow", s.followFromChat)
	paired("GET /api/chats/{id}/git", s.chatGit)
	paired("POST /api/chats/{id}/commit", s.commitChat)
	paired("POST /api/chats/{id}/pr", s.doing(busy.Publish, s.openChatPull))
	paired("POST /api/chats/{id}/merge", s.doing(busy.Merge, s.mergeChatPull))
	paired("GET /api/releases", s.tool("list_releases", query("repo", "limit", "project")))
	paired("GET /api/releases/{owner}/{name}/{tag}", s.release)
	paired("POST /api/releases/notes", s.writeNotes)
	paired("GET /api/next/{owner}/{name}", s.tool("get_next_release", repoPath))
	paired("POST /api/next/{owner}/{name}/take", s.tool("take_release", repoPath))
	paired("POST /api/next/{owner}/{name}/drop", s.tool("drop_release", repoPath))
	paired("POST /api/next/{owner}/{name}/check", s.tool("check_release_item", repoPathAnd))
	paired("GET /api/issues", s.listIssues)
	paired("GET /api/issues/one", s.oneIssue)
	paired("GET /api/search", s.candidates)
	paired("POST /api/issues", s.addIssue)
	paired("POST /api/issues/order", s.orderIssues)
	paired("POST /api/issues/{ref}", s.editIssue)
	paired("POST /api/issues/{ref}/drop", s.dropIssue)
	paired("POST /api/issues/{ref}/restore", s.restoreIssue)
	paired("POST /api/issues/{ref}/start", s.startIssue)
	paired("GET /api/ideas", s.listIdeas)
	paired("POST /api/ideas", s.addIdea)
	paired("GET /api/ideas/{id}", s.oneIdea)
	paired("POST /api/ideas/{id}", s.editIdea)
	paired("POST /api/ideas/{id}/order", s.orderIdea)
	paired("POST /api/ideas/{id}/drop", s.dropIdea)
	paired("POST /api/ideas/{id}/restore", s.restoreIdea)
	paired("POST /api/ideas/{id}/issue", s.ideaToIssue)
	paired("GET /api/captures/{file}", s.capture)
	paired("GET /api/memory", s.memoryShelves)
	paired("GET /api/memory/notes", s.memoryNotes)
	paired("GET /api/memory/note", s.memoryNote)
	paired("POST /api/memory/note", s.saveNote)
	paired("POST /api/memory/archive", s.archiveNote)
	paired("POST /api/memory/remove", s.removeNote)
	paired("POST /api/memory/restore", s.restoreNote)
	paired("GET /api/wong/library", s.wongLibrary)
	paired("GET /api/wong/note", s.wongNote)
	paired("GET /api/wong/graph", s.wongGraph)
	paired("GET /api/wong/changes", s.wongChanges)
	paired("GET /api/wong/changes/{seq}", s.wongChange)
	paired("POST /api/wong/changes/{seq}/undo", s.undoChange)
	paired("POST /api/wong/changes/{seq}/restore", s.restoreChange)
	paired("POST /api/wong/notes/{op}", s.noteOp)
	paired("GET /api/wong/words", s.noteWords)
	paired("POST /api/wong/ops/{op}/undo", s.undoOp)
	paired("GET /api/wong/week", s.wongWeek)
	paired("GET /api/wong/skills", s.wongSkills)
	paired("GET /api/wong/skill", s.wongSkill)
	paired("GET /api/wong/export", s.wongExport)
	paired("GET /api/brain", s.getBrain)
	paired("GET /api/brain/health", s.getBrainHealth)
	paired("POST /api/brain/health/check", s.checkNow)
	paired("GET /api/brain/note", s.getBrainNote)
	paired("GET /api/brain/change/{seq}", s.getBrainChange)
	paired("POST /api/brain/change/{seq}/{how}", s.turnBack)
	paired("GET /api/brain/changes", s.brainChanges)
	paired("GET /api/brain/version", s.brainVersion)
	paired("GET /api/brain/upkeep", s.brainUpkeep)
	paired("POST /api/brain/check", s.checkBrain)
	paired("POST /api/brain/linear", s.brainLinear)
	paired("POST /api/brain/fix", s.fixNote)
	paired("GET /api/brain/librarian", s.librarian)
	paired("POST /api/brain/librarian", s.runLibrarian)
	paired("POST /api/brain/librarian/undo", s.undoLibrarian)
	paired("POST /api/brain/push", s.brainPush)
	paired("POST /api/brain/reads", s.noteReads)
	paired("GET /api/brain/utility", s.noteUtility)
	paired("POST /api/issues/take", s.takeIssue)

	paired("POST /api/mcp", s.userMCP)
	paired("GET /api/session/repo", s.sessionRepo)
	paired("GET /api/proposals", s.proposals)
	paired("GET /api/proposals/{id}", s.proposal)
	paired("POST /api/proposals/{id}/decide", s.doing(busy.Publish, s.decide))
	paired("POST /api/proposals/{id}/retry", s.doing(busy.Publish, s.retryProposal))

	paired("POST /api/queue", s.pause)
	paired("GET /api/inbox/marks", s.inboxMarks)
	paired("POST /api/inbox/marks", s.markInbox)
	paired("POST /api/inbox/review", s.reviewInbox)
	paired("GET /api/settings", s.getSettings)
	paired("POST /api/settings", s.saveSettings)
	paired("GET /api/settings/options", s.settingOptions)
	paired("GET /api/settings/window", s.settingsWindow)
	paired("POST /api/settings/one", s.saveSetting)
	paired("POST /api/settings/tracker", s.saveTracker)
	paired("POST /api/settings/repo", s.saveRepoPart)
	paired("POST /api/settings/project", s.saveProjectPart)
	paired("POST /api/settings/key", s.saveKeyPart)
	paired("GET /api/settings/found", s.found)
	paired("POST /api/settings/repos", s.addRepos)
	paired("POST /api/settings/repos/add", s.addReposNow)
	paired("POST /api/settings/repos/update", s.updateRepo)
	paired("POST /api/settings/repos/remove", s.removeRepo)
	paired("POST /api/settings/repos/drop", s.removeRepoNow)
	paired("POST /api/settings/repos/detect", s.detectRepo)
	paired("POST /api/settings/repos/suggestion", s.decideSuggestion)
	paired("GET /api/suggestions", s.suggestions)
	paired("GET /api/secrets", s.listSecrets)
	paired("GET /api/secrets/hosts", s.secretsHaveHosts)
	paired("POST /api/secrets", s.setSecret)
	paired("POST /api/tasks/{id}/secret", s.giveTaskSecret)
	paired("POST /api/settings/projects", s.saveProject)
	paired("POST /api/settings/keys", s.saveKey)
	paired("GET /api/github", s.gitHubState)
	paired("POST /api/github/connect", s.connectGitHub)
	paired("POST /api/github/disconnect", s.disconnectGitHub)
	mux.HandleFunc("GET /api/github/start", s.startGitHub)
	mux.HandleFunc("GET /api/github/created", s.createdGitHub)
	mux.HandleFunc("GET /api/github/callback", s.callbackGitHub)
	paired("GET /api/devices", s.devices)
	paired("GET /api/pages", s.tool("list_pages", query("chat", "task")))
	paired("GET /api/pages/{id}", s.page)
	paired("POST /api/pages/{id}/comments", s.commentPage)
	mux.HandleFunc("GET /p/{id}/{version}/{seal}/{file...}", s.pageFile)
	paired("POST /api/devices/{id}/remove", s.removeDevice)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		fail(w, http.StatusNotFound, errors.New("no such endpoint: "+r.Method+" "+r.URL.Path))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if s.Web == nil {
			http.NotFound(w, r)
			return
		}
		s.Web.ServeHTTP(w, r)
	})
	return mux
}

// guard refuses a request that changes something unless it comes as JSON from kamar's own pages, which a page of
// another site cannot send without the browser asking kamar first.
func guard(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				fail(w, http.StatusUnsupportedMediaType, errors.New("send JSON, with Content-Type application/json"))
				return
			}
			if !fromHere(r) {
				fail(w, http.StatusForbidden, errors.New("this request comes from another site"))
				return
			}
		}
		h(w, r)
	})
}

// guardAudio is guard for a recording: it takes audio, which a page of another site cannot send either without the
// browser asking kamar first.
func guardAudio(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "audio/") && !strings.HasPrefix(ct, "video/webm") {
			fail(w, http.StatusUnsupportedMediaType, errors.New("send the recording as audio, such as audio/webm"))
			return
		}
		if !fromHere(r) {
			fail(w, http.StatusForbidden, errors.New("this request comes from another site"))
			return
		}
		h(w, r)
	})
}

// fromHere says whether a request comes from kamar's own pages: it names no origin, or kamar's, as the browser
// reached it, directly or through a proxy on this machine that serves kamar over HTTPS, such as tailscale serve.
func fromHere(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	return u.Host == r.Host || (byProxy(r) && u.Host == r.Header.Get("X-Forwarded-Host"))
}

// byProxy says whether a request came through a proxy on this machine, which says for whom.
func byProxy(r *http.Request) bool {
	return fromLoopback(r) && r.Header.Get("X-Forwarded-Host") != ""
}

// overHTTPS says whether the browser reached kamar over HTTPS, directly or through a proxy on this machine, such as
// tailscale serve or a Cloudflare tunnel.
func overHTTPS(r *http.Request) bool {
	return r.TLS != nil || (fromLoopback(r) && r.Header.Get("X-Forwarded-Proto") == "https")
}

func fromLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// paired lets through the requests of a paired device, by the token in its cookie or its Authorization header.
func (s *Server) paired(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if c, err := r.Cookie(cookie); err == nil && token == "" {
			token = c.Value
		}
		if token == "" {
			fail(w, http.StatusUnauthorized, errors.New("pair this device first"))
			return
		}
		d, err := s.Store.DeviceByToken(token)
		if err != nil {
			fail(w, http.StatusUnauthorized, errors.New("this device is not paired: pair it again"))
			return
		}
		if _, err := r.Cookie(cookie); err == nil {
			s.reached(r)
		}
		h(w, r.WithContext(context.WithValue(r.Context(), deviceKey{}, d)))
	}
}

type deviceKey struct{}

func (s *Server) startPairing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "a device"
	}
	if id, ok := access.From(r.Context()); ok && id.Person() {
		d, token, err := s.Store.AddDevice(clip(name, 60))
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		s.setDevice(w, r, token)
		s.Hub.Publish(Event{Type: "changed"})
		reply(w, http.StatusOK, map[string]any{"state": "paired", "token": token, "device": d.ID})
		return
	}
	p, err := s.Store.StartPairing(clip(name, 60))
	if errors.Is(err, store.ErrTooManyWaiting) {
		fail(w, http.StatusTooManyRequests, err)
		return
	} else if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"id": p.ID, "code": p.Code, "expires": p.Created.Add(store.PairingLife),
		"approve": "kamar pair " + p.Code})
}

func (s *Server) claimPairing(w http.ResponseWriter, r *http.Request) {
	token, err := s.Store.ClaimPairing(r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrPending):
		reply(w, http.StatusAccepted, map[string]any{"state": "pending"})
		return
	case err != nil:
		fail(w, http.StatusGone, err)
		return
	}
	s.setDevice(w, r, token)
	reply(w, http.StatusOK, map[string]any{"state": "paired", "token": token})
}

// setDevice gives the browser that asks the token of the device it now is.
func (s *Server) setDevice(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: token, Path: "/", MaxAge: 400 * 24 * 3600, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: overHTTPS(r)})
}

// languages are the names kamar gives the languages its apps speak, for what it writes for the user.
var languages = map[string]string{"es": "español", "en": "English", "ca": "català", "pt": "português", "fr": "français",
	"de": "Deutsch", "it": "italiano"}

// adoptLanguage has kamar write in the language of the apps, as their browser asks for it, when the user has not
// picked one in the settings.
func (s *Server) adoptLanguage(r *http.Request) {
	if s.Config == nil || s.Config.Get().Strange.Language != "" {
		return
	}
	tag, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
	tag, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(tag)), ";")
	code, _, _ := strings.Cut(tag, "-")
	name, ok := languages[code]
	if !ok {
		return
	}
	_ = s.Config.Update(func(c *config.Config) error {
		if c.Strange.Language == "" {
			c.Strange.Language = name
		}
		return nil
	})
}

// adoptZone has kamar tell times in the time zone of the apps, as their browser says it, when the user has not set one.
func (s *Server) adoptZone(r *http.Request) {
	zone := r.Header.Get("X-Kamar-Zone")
	if s.Config == nil || s.Config.Get().Strange.Zone != "" || zone == "" || zone == "UTC" || zone == "Local" {
		return
	}
	if _, err := time.LoadLocation(zone); err != nil {
		return
	}
	_ = s.Config.Update(func(c *config.Config) error {
		if c.Strange.Zone == "" {
			c.Strange.Zone = zone
		}
		return nil
	})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	s.adoptLanguage(r)
	s.adoptZone(r)
	d := r.Context().Value(deviceKey{}).(store.Device)
	out := map[string]any{"device": d.ID, "name": d.Name, "paired": d.Created}
	if s.Config != nil {
		out["machine"] = s.Config.Get().Machine
	}
	out["access"] = s.Access != nil
	// github says whether kamar reaches GitHub at all, so that the app leaves off what needs it, such as pull requests.
	out["github"] = github.Connected()
	if s.Access != nil {
		_, kept := readServiceToken()
		out["accessKept"] = kept
	}
	reply(w, http.StatusOK, out)
}

func (s *Server) unpair(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	if err := s.Store.RemoveDevice(d.ID); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	reply(w, http.StatusOK, map[string]any{"state": "unpaired"})
}

// events streams what happens: changed when what clients show changed, agent for each step of a running agent,
// strange for each step of Strange's turns, turn when a turn starts or ends, and notify for what the user would want
// to know, in the language the client asks for.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, errors.New("this connection cannot stream"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	// A proxy in between, such as Cloudflare's, must neither compress nor hold the stream: either would show it in bursts.
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	events, stop := s.Hub.Subscribe()
	defer stop()
	lang := r.URL.Query().Get("lang")
	fmt.Fprint(w, "retry: 3000\n\n")
	send := func(e Event) bool {
		if t, ok := e.Data.(told); ok {
			n := t.h.notice(lang)
			n.Looking = t.looking
			e.Data = n
		}
		data, err := json.Marshal(e)
		if err != nil {
			return true
		}
		_, err = fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
		return err == nil
	}
	if !send(Event{Type: "hello", Data: map[string]string{"version": s.Version}}) {
		return
	}
	beat := time.NewTicker(20 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-events:
			if !send(e) {
				return
			}
		case <-beat.C:
			if _, err := fmt.Fprint(w, ": beat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// Agent publishes what a running agent of a task does.
func (s *Server) Agent(task string, e agent.Event) {
	for _, p := range parts(e) {
		p.Task = task
		s.Hub.Publish(Event{Type: "agent", Data: p})
	}
}

// tool answers with what one of the user's tools gives back, its arguments taken from the request by args. The tool
// acts as the user, from the device that asks, as every route of kamar's app does: a tool that keeps who did something
// keeps the user. A route that acts as someone else says so with toolAs.
func (s *Server) tool(name string, args func(*http.Request) (map[string]any, error)) http.HandlerFunc {
	return s.toolAs(asUser, name, args)
}

// caller is who a route's request acts as, put in its context for the tool to read.
type caller func(*http.Request) context.Context

// asUser has a tool act as the user, from the device that asks, rather than as a Claude Code session.
func asUser(r *http.Request) context.Context { return mcp.AsUser(r.Context(), writer(r)) }

// toolAs is tool acting as who says.
func (s *Server) toolAs(who caller, name string, args func(*http.Request) (map[string]any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(who(r))
		in := map[string]any{}
		if args != nil {
			var err error
			if in, err = args(r); err != nil {
				fail(w, http.StatusBadRequest, err)
				return
			}
		}
		raw, err := json.Marshal(in)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		out, err := s.Tools.Call(r.Context(), name, raw)
		switch {
		case errors.Is(err, store.ErrNotFound) || errors.Is(err, mcp.ErrUnknownTool):
			fail(w, http.StatusNotFound, err)
		case errors.As(err, new(store.HeldError)):
			fail(w, http.StatusConflict, err)
		case err != nil:
			fail(w, http.StatusBadRequest, err)
		default:
			reply(w, http.StatusOK, out)
		}
	}
}

// query takes a tool's arguments from the query string; limit, number and weeks are numbers, and tasks says yes or no.
// whole asks a tool for its answer whole, as kamar's app reads it, besides the arguments args reads.
func whole(args func(*http.Request) (map[string]any, error)) func(*http.Request) (map[string]any, error) {
	return func(r *http.Request) (map[string]any, error) {
		in, err := args(r)
		if err == nil {
			in["whole"] = true
		}
		return in, err
	}
}

func query(names ...string) func(*http.Request) (map[string]any, error) {
	return func(r *http.Request) (map[string]any, error) {
		in := map[string]any{}
		for _, n := range names {
			v := r.URL.Query().Get(n)
			if v == "" {
				continue
			}
			if n == "tasks" || n == "agents" || n == "brain" || n == "whole" {
				in[n] = v == "true" || v == "1"
				continue
			}
			if n == "limit" || n == "number" || n == "weeks" {
				i, err := strconv.Atoi(v)
				if err != nil {
					return nil, fmt.Errorf("%s is a number, not %q", n, v)
				}
				in[n] = i
				continue
			}
			in[n] = v
		}
		return in, nil
	}
}

func path(name string) func(*http.Request) (map[string]any, error) {
	return func(r *http.Request) (map[string]any, error) { return map[string]any{name: r.PathValue(name)}, nil }
}

func repoPath(r *http.Request) (map[string]any, error) {
	return map[string]any{"repo": r.PathValue("owner") + "/" + r.PathValue("name")}, nil
}

// repoPathAnd is a request's JSON body with the repository of the path added to it.
func repoPathAnd(r *http.Request) (map[string]any, error) {
	in := map[string]any{}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	in["repo"] = r.PathValue("owner") + "/" + r.PathValue("name")
	return in, nil
}

func pull(r *http.Request) (map[string]any, error) {
	n, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		return nil, fmt.Errorf("a pull request's number is a number, not %q", r.PathValue("number"))
	}
	return map[string]any{"repo": r.PathValue("owner") + "/" + r.PathValue("name"), "number": n}, nil
}

// pathAnd is a request's JSON body with the path's value of name added to it.
func pathAnd(name string) func(*http.Request) (map[string]any, error) {
	return func(r *http.Request) (map[string]any, error) {
		in := map[string]any{}
		if err := read(r, &in); err != nil {
			return nil, err
		}
		in[name] = r.PathValue(name)
		return in, nil
	}
}

// pathAndMaybe is pathAnd for a request whose body may be empty.
func pathAndMaybe(name string) func(*http.Request) (map[string]any, error) {
	return func(r *http.Request) (map[string]any, error) {
		in := map[string]any{}
		if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("the request's JSON: %v", err)
		}
		in[name] = r.PathValue(name)
		return in, nil
	}
}

func body(r *http.Request) (map[string]any, error) {
	in := map[string]any{}
	return in, read(r, &in)
}

func read(r *http.Request, into any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("the request's JSON: %v", err)
	}
	return nil
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, err error) {
	reply(w, status, map[string]string{"error": err.Error()})
}

func jsonBytes(v any) ([]byte, error) { return json.Marshal(v) }

// serveKept gives the file attach.Keep kept in dir as id, or missing when there is none.
func serveKept(w http.ResponseWriter, r *http.Request, dir, id string, missing error) {
	switch err := attach.Serve(w, r, dir, id); {
	case errors.Is(err, attach.ErrName):
		fail(w, http.StatusBadRequest, err)
	case errors.Is(err, attach.ErrNone):
		fail(w, http.StatusNotFound, missing)
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	}
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// askBrief has kamar brief a pull request as its head is now, as the user asks for one that kamar does not brief on
// its own, such as one of a public repository.
func (s *Server) askBrief(w http.ResponseWriter, r *http.Request) {
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil || number <= 0 {
		fail(w, http.StatusBadRequest, errors.New("say which pull request by its number"))
		return
	}
	repo := r.PathValue("owner") + "/" + r.PathValue("name")
	if err := s.Store.AskBrief(repo, number); errors.Is(err, store.ErrNotFound) {
		fail(w, http.StatusNotFound, err)
		return
	} else if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if s.WakeWatcher != nil {
		s.WakeWatcher()
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusAccepted, map[string]any{"asked": true})
}

// errNoDesktopApp is why a kamar has no desktop app to give, which the settings show as it is.
var errNoDesktopApp = errors.New("this kamar was built without the desktop app for Windows, which only a build with make server carries inside it")

// desktopApp says which version of the desktop app for Windows this kamar carries, so that the app can tell it is
// behind and update itself.
func (s *Server) desktopApp(w http.ResponseWriter, r *http.Request) {
	exe, v, ok := desktop.App()
	if !ok {
		fail(w, http.StatusNotFound, errNoDesktopApp)
		return
	}
	sum := sha256.Sum256(exe)
	reply(w, http.StatusOK, map[string]any{"version": v, "sha256": hex.EncodeToString(sum[:]), "size": len(exe)})
}

func (s *Server) downloadDesktopApp(w http.ResponseWriter, r *http.Request) {
	exe, _, ok := desktop.App()
	if !ok {
		fail(w, http.StatusNotFound, errNoDesktopApp)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.microsoft.portable-executable")
	w.Header().Set("Content-Disposition", `attachment; filename="Kamar.exe"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(exe)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(exe)
}

// doing counts h as kind of what kamar's server does itself while it answers.
func (s *Server) doing(kind string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer s.Work.Start(kind)()
		h(w, r)
	}
}
