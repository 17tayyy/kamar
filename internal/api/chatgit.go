package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/chat"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// gitRefused is why kamar did not do what the user asked with a conversation's worktree or pull request: Code says it to
// the apps, and Status is the answer's.
type gitRefused struct {
	Status int
	Code   string
	Why    string
}

func (e gitRefused) Error() string { return e.Why }

// gitFail answers a request about a conversation's worktree or pull request with what went wrong.
func gitFail(w http.ResponseWriter, err error) {
	var r gitRefused
	if errors.As(err, &r) {
		reply(w, r.Status, map[string]string{"error": r.Why, "code": r.Code})
		return
	}
	chatFail(w, err)
}

// gitStatuses are the answers' statuses for the codes of chat.Host.Git; any other is 500.
var gitStatuses = map[string]int{chat.GitNoWorktree: http.StatusConflict, chat.GitInTurn: http.StatusConflict,
	chat.GitNothing: http.StatusConflict, chat.GitNoCommits: http.StatusConflict, chat.GitDetached: http.StatusConflict,
	chat.GitOtherBranch: http.StatusConflict, chat.GitRebaseFailed: http.StatusConflict, chat.GitPushFailed: http.StatusBadGateway}

func refusedBy(a chat.GitAnswer) gitRefused {
	status, ok := gitStatuses[a.Code]
	if !ok {
		status = http.StatusInternalServerError
	}
	return gitRefused{status, a.Code, a.Error}
}

var errNoWorktree = gitRefused{http.StatusConflict, chat.GitNoWorktree,
	"this conversation works in no worktree of its own, so kamar leaves what it changes to it"}

// gitPatience is how long kamar waits for a computer to take a git command and send its answer, besides what the command
// itself may take.
const gitPatience = 30 * time.Second

// askGit has the worktree of the conversation c do o where it is, and returns its answer: here at once, or from the
// user's computer that has it, which takes it as the next thing it does with its conversations. held is called once the
// order no longer needs the conversation's lock: once done here, or once it waits for the computer, which takes it before
// what is said to the conversation after it. The thread says what came of a commit or a push, also when nobody waits for
// it any more.
func (s *Server) askGit(ctx context.Context, c store.ClaudeChat, o chat.GitOrder, held func()) (chat.GitAnswer, error) {
	release := sync.OnceFunc(func() {
		if held != nil {
			held()
		}
	})
	defer release()
	if !c.Worktree {
		return chat.GitAnswer{}, errNoWorktree
	}
	o.Repo, o.Base = c.Repo, c.Base
	if c.Machine == "" {
		h := s.chatHost()
		if h == nil {
			return chat.GitAnswer{}, gitRefused{http.StatusConflict, "not_connected", "kamar's server runs no conversations"}
		}
		if o.Op == chat.GitPush {
			o.Token = s.tokenFor(ctx, o.URL)
		}
		a := h.Git(c.ID, o)
		s.gitEvent(c.ID, a)
		return a, nil
	}
	m, ok := s.machineNamed(c.Machine)
	switch {
	case !ok:
		return chat.GitAnswer{}, gitRefused{http.StatusConflict, "not_connected", fmt.Sprintf("kamar no longer knows the computer %s", c.Machine)}
	case !m.Online(time.Now()):
		return chat.GitAnswer{}, gitRefused{http.StatusConflict, "not_connected",
			fmt.Sprintf("%s, where this conversation's worktree is, is not connected", m.Name)}
	case !s.deviceTakes(m.Device, "git"):
		return chat.GitAnswer{}, gitRefused{http.StatusConflict, "old_worker", fmt.Sprintf("%s cannot do this yet: update kamar there", m.Name)}
	}
	if m.Device != c.Device {
		// Its answer comes from the device the computer is kamar through now.
		if err := s.Store.SetChatDevice(c.ID, m.Device); err != nil {
			return chat.GitAnswer{}, err
		}
	}
	o.Request = randomID()
	answer := make(chan chat.GitAnswer, 1)
	key := c.ID + ":" + o.Request
	s.gitWaits.Store(key, answer)
	defer s.gitWaits.Delete(key)
	data, err := json.Marshal(o)
	if err != nil {
		return chat.GitAnswer{}, err
	}
	if err := s.Store.QueueChatCommand(c.ID, m.Device, "git", data); err != nil {
		return chat.GitAnswer{}, err
	}
	release()
	s.wakeWorker(m.Device)
	wait, cancel := context.WithTimeout(ctx, chat.GitTime(o.Op)+gitPatience)
	defer cancel()
	select {
	case a := <-answer:
		return a, nil
	case <-wait.Done():
		return chat.GitAnswer{}, gitRefused{http.StatusGatewayTimeout, "no_answer", fmt.Sprintf("%s did not answer in time", m.Name)}
	}
}

// gitAnswered takes a computer's answer to a git command of the conversation id: its thread says what came of it, and
// whoever waits for it hears it.
func (s *Server) gitAnswered(id string, a chat.GitAnswer) {
	s.gitEvent(id, a)
	if ch, ok := s.gitWaits.LoadAndDelete(id + ":" + a.Request); ok {
		ch.(chan chat.GitAnswer) <- a
	}
}

// gitEvent has the conversation's thread say what came of a commit or a push: done, or failed. What was refused before
// anything was done it does not say.
func (s *Server) gitEvent(id string, a chat.GitAnswer) {
	e := chat.Event{Kind: chat.Git}
	switch {
	case a.Op == chat.GitCommit && a.Commit != nil:
		e.Code, e.Git = chat.GitCommitted, &chat.GitDone{SHA: a.Commit.SHA, Subject: a.Commit.Subject}
	case a.Op == chat.GitPush && a.Code == "" && a.State != nil:
		e.Code, e.Git = chat.GitPushed, &chat.GitDone{Branch: a.State.Branch, SHA: a.State.Head}
	case a.Code == chat.GitCommitFailed || a.Code == chat.GitPushFailed:
		e.Code, e.Text = a.Code, clip(a.Error, 2000)
	default:
		return
	}
	s.addChatEvent(id, e)
}

// chatPull is the pull request a conversation opened: its repository, as owner/name, its number and its address.
type chatPull struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	URL    string `json:"url"`
	// ReadyAt is when kamar marked it ready for review, which may start checks its repository skipped on the draft.
	ReadyAt time.Time `json:"ready_at,omitzero"`
}

// same says whether p is the pull request o, whatever kamar noted of each.
func (p chatPull) same(o chatPull) bool { return p.Repo == o.Repo && p.Number == o.Number }

// readyWait is how long, after kamar marks a pull request ready for review, a check its repository skipped on the draft
// counts as yet to run: enough for GitHub to queue the runs that marking it ready starts. One that no later run took the
// place of by then stays skipped, as when the workflow it is of does not run on a pull request marked ready, or skips it
// for another reason.
const readyWait = 90 * time.Second

// afterReady is checks as they stand at now, once kamar marked their pull request ready for review at the time at: until
// readyWait after it, one skipped before then, as a repository may skip a check on drafts, has yet to run, unless a later
// one of its name took its place. It says until when it waits for one, if it does.
func afterReady(checks []github.Check, at, now time.Time) ([]github.Check, time.Time) {
	until := at.Add(readyWait)
	if at.IsZero() || !now.Before(until) {
		return checks, time.Time{}
	}
	later := map[string]bool{}
	for _, c := range checks {
		if c.Status != "completed" || c.At.After(at) {
			later[c.Name] = true
		}
	}
	out, waits := []github.Check{}, false
	for _, c := range checks {
		if c.Conclusion == "skipped" && !c.At.After(at) {
			if later[c.Name] {
				continue
			}
			c.Status, c.Conclusion, waits = "queued", "", true
		}
		out = append(out, c)
	}
	if !waits {
		until = time.Time{}
	}
	return out, until
}

func chatPullFlag(id string) string { return "chat-pr:" + id }

// pullOfChat is the pull request the conversation id opened, if it opened one.
func (s *Server) pullOfChat(id string) (chatPull, bool) {
	var p chatPull
	raw, _, err := s.Store.Flag(chatPullFlag(id))
	if err != nil || raw == "" || json.Unmarshal([]byte(raw), &p) != nil || p.Number == 0 {
		return p, false
	}
	return p, true
}

func (p chatPull) repo() github.Repo {
	owner, name, _ := strings.Cut(p.Repo, "/")
	return github.Repo{Owner: owner, Name: name}
}

// pullView is a conversation's pull request as GitHub has it now: whether it is open, a draft or merged, the branch it is
// of, whether GitHub can merge it and why not, in mergeable_state, and its checks on its head, with ci, which sums them
// up: none, pending, success or failure. Error says why GitHub could not be read, its checks included.
type pullView struct {
	chatPull
	State          string         `json:"state,omitempty"`
	Draft          bool           `json:"draft"`
	Merged         bool           `json:"merged"`
	HeadSHA        string         `json:"head_sha,omitempty"`
	HeadRef        string         `json:"head_ref,omitempty"`
	Mergeable      *bool          `json:"mergeable"`
	MergeableState string         `json:"mergeable_state,omitempty"`
	CI             string         `json:"ci,omitempty"`
	Checks         []github.Check `json:"checks"`
	// WaitsUntil is until when kamar takes the checks skipped on the draft as yet to run, once it marked it ready.
	WaitsUntil time.Time `json:"waits_until,omitzero"`
	Error      string    `json:"error,omitempty"`
}

// gitHubFor is a client of GitHub's API with the token kamar has for the repository r.
func (s *Server) gitHubFor(ctx context.Context, r github.Repo) github.Client {
	return github.Client{Token: s.tokenFor(ctx, r.CloneURL()), API: s.GitHubAPI}
}

// readPull is the pull request p as GitHub has it now.
func (s *Server) readPull(ctx context.Context, p chatPull) pullView {
	v := pullView{chatPull: p, Checks: []github.Check{}}
	c := s.gitHubFor(ctx, p.repo())
	st, err := c.PullState(ctx, p.repo(), p.Number)
	if err != nil {
		v.Error = err.Error()
		return v
	}
	v.State, v.Draft, v.Merged, v.HeadSHA, v.HeadRef, v.Mergeable, v.MergeableState = st.State, st.Draft, st.Merged, st.HeadSHA, st.HeadRef,
		st.Mergeable, st.MergeableState
	checks, err := c.AllChecks(ctx, p.repo(), st.HeadSHA)
	if checks != nil {
		checks, v.WaitsUntil = afterReady(checks, p.ReadyAt, s.now())
		v.Checks, v.CI = checks, ciOf(checks)
	}
	if err != nil {
		v.Error = err.Error()
	}
	return v
}

// ciOf sums up the checks of a commit: failure when one failed, pending while one has not ended, success when one
// passed and the rest passed or were skipped, and else none: no check ran, as when its repository skips them on drafts.
func ciOf(checks []github.Check) string {
	ci := "none"
	for _, c := range checks {
		switch {
		case c.Failed():
			return "failure"
		case c.Status != "completed":
			ci = "pending"
		case ci == "none" && c.Conclusion == "success":
			ci = "success"
		}
	}
	return ci
}

// gitView is where a conversation's worktree stands, as chat.GitState says, with whether its agent is in a turn, the pull
// request it opened, if any, and the message kamar proposes to commit what it holds with. Unread says why the worktree
// could not be read now, as when its computer is off, with the code of why in unread_code.
type gitView struct {
	chat.GitState
	InTurn     bool      `json:"in_turn"`
	PR         *pullView `json:"pr"`
	Message    string    `json:"message"`
	Unread     string    `json:"unread,omitempty"`
	UnreadCode string    `json:"unread_code,omitempty"`
}

// chatGit says where the worktree of a conversation stands, as it is now where it is.
func (s *Server) chatGit(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	if !c.Worktree {
		gitFail(w, errNoWorktree)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	v := gitView{GitState: chat.GitState{Branch: chat.Branch(c.ID), Base: c.Base, Commits: []repo.Made{},
		Uncommitted: chat.Changes{Files: []repo.Change{}}}, InTurn: c.State.InTurn()}
	a, err := s.askGit(ctx, c, chat.GitOrder{Op: chat.GitStatus}, nil)
	var refused gitRefused
	switch {
	case errors.As(err, &refused):
		v.Unread, v.UnreadCode = refused.Why, refused.Code
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
		return
	case a.State == nil:
		v.Unread, v.UnreadCode = a.Error, a.Code
	default:
		v.GitState = *a.State
	}
	if p, ok := s.pullOfChat(c.ID); ok {
		pv := s.readPull(ctx, p)
		v.PR = &pv
		if pv.State == "open" && pv.HeadSHA != "" && v.Head != "" {
			v.Pushed, v.UpToDate = true, v.UpToDate || pv.HeadSHA == v.Head
		}
	}
	v.Message = proposedMessage(c.Title, v.Uncommitted)
	reply(w, http.StatusOK, v)
}

// proposedMessage is the message kamar proposes to commit what a conversation's worktree holds with: the conversation's
// title, in a line, or else what it changes. kamar has nothing that writes one from a change without an agent.
func proposedMessage(title string, u chat.Changes) string {
	line, _, _ := strings.Cut(strings.TrimSpace(title), "\n")
	if line = strings.TrimRight(cutWords(strings.TrimSpace(line), 72), ". "); line != "" && !strings.HasPrefix(line, noticeTag) {
		return line
	}
	switch n := len(u.Files) + u.More; {
	case n == 1 && len(u.Files) == 1:
		return "Update " + u.Files[0].Path
	case n > 1:
		return fmt.Sprintf("Update %d files", n)
	}
	return ""
}

// cutWords is s up to n characters, cut between words when it is longer.
func cutWords(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimSpace(cut)
}

// commitChat commits everything the worktree of a conversation holds with the user's message, where the worktree is.
func (s *Server) commitChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Message string `json:"message"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	message := strings.TrimSpace(in.Message)
	if message == "" {
		fail(w, http.StatusBadRequest, errors.New("write the commit's message in message"))
		return
	}
	// Under the conversation's lock no message starts a turn before the commit is done here, or taken by the computer.
	unlock := s.lockChat(r.PathValue("id"))
	c, err := s.Store.GetChat(r.PathValue("id"))
	switch {
	case err != nil:
	case c.State.InTurn():
		err = gitRefused{http.StatusConflict, chat.GitInTurn, "the agent is in a turn: commit once it ends"}
	}
	if err != nil {
		unlock()
		gitFail(w, err)
		return
	}
	a, err := s.askGit(r.Context(), c, chat.GitOrder{Op: chat.GitCommit, Message: message}, unlock)
	if err == nil && a.Code != "" {
		err = refusedBy(a)
	}
	if err != nil {
		gitFail(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"commit": a.Commit, "state": a.State})
}

// openChatPull pushes the branch of a conversation's worktree, from where it is, and opens a draft pull request of it on
// its base, with the title and text the user gives or else those kamar writes from its commits. When the branch has an open
// one already, it pushes and returns that one. kamar follows it as every pull request of its repositories.
func (s *Server) openChatPull(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		fail(w, http.StatusBadRequest, fmt.Errorf("the request's JSON: %v", err))
		return
	}
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	if !c.Worktree {
		gitFail(w, errNoWorktree)
		return
	}
	gr, err := s.chatUpstream(r.Context(), c)
	if err == nil && s.tokenFor(r.Context(), gr.CloneURL()) == "" {
		err = gitRefused{http.StatusConflict, "no_github", github.ErrNotConnected.Error()}
	}
	if err != nil {
		gitFail(w, err)
		return
	}
	o := chat.GitOrder{Op: chat.GitPush, URL: gr.CloneURL()}
	if was, ok := s.pullOfChat(c.ID); ok {
		// Its pull request merged or closed, the branch goes up again for a new one, with only what came after a merge.
		st, err := s.gitHubFor(r.Context(), was.repo()).PullState(r.Context(), was.repo(), was.Number)
		o.Anew = err == nil && st.State != "open"
		if o.Anew && st.Merged {
			o.Merged = st.HeadSHA
		}
	}
	a, err := s.askGit(r.Context(), c, o, nil)
	if err == nil && a.Code != "" {
		err = refusedBy(a)
	}
	if err != nil {
		gitFail(w, err)
		return
	}
	st := *a.State
	if st.Branch != chat.Branch(c.ID) {
		gitFail(w, gitRefused{http.StatusConflict, chat.GitOtherBranch, fmt.Sprintf("the worktree is on %s, not on the conversation's branch %s",
			st.Branch, chat.Branch(c.ID))})
		return
	}
	pr := github.PR{Title: strings.TrimSpace(in.Title), Head: chat.Branch(c.ID), Base: st.Base, Body: strings.TrimSpace(in.Body), Draft: true}
	if pr.Title == "" {
		pr.Title = pullTitle(c.Title, st.Commits)
	}
	if pr.Body == "" && len(st.Commits) > 1 {
		var b strings.Builder
		for _, m := range st.Commits {
			fmt.Fprintf(&b, "- %s\n", m.Subject)
		}
		pr.Body = strings.TrimSpace(b.String())
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	opened, err := s.gitHubFor(ctx, gr).OpenPR(ctx, gr, pr)
	if err != nil {
		s.addChatEvent(c.ID, chat.Event{Kind: chat.Git, Code: chat.GitOpenFailed, Text: clip(err.Error(), 2000)})
		gitFail(w, gitRefused{http.StatusBadGateway, "github_failed", err.Error()})
		return
	}
	p := chatPull{Repo: gr.String(), Number: opened.Number, URL: opened.URL}
	was, _ := s.pullOfChat(c.ID)
	fresh := !was.same(p)
	if !fresh {
		p = was
	} else {
		data, _ := json.Marshal(p)
		if err := s.Store.SetFlag(chatPullFlag(c.ID), string(data)); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		s.addChatEvent(c.ID, chat.Event{Kind: chat.Git, Code: chat.GitOpened, Git: &chat.GitDone{Repo: p.Repo, Number: p.Number, URL: p.URL,
			Branch: st.Branch}})
	}
	if s.WakeWatcher != nil {
		s.WakeWatcher()
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"pr": p, "opened": fresh, "state": st})
}

// chatUpstream is the repository on GitHub the branch of the conversation c goes to: the one kamar's configuration
// names for its repository, by its source or, for a folder, as kamar noted it from the folder's origin when it added
// it. For a folder the conversation's agent may have changed that origin, so it must still be that repository where
// the conversation runs, which that computer says, or kamar pushes nothing.
func (s *Server) chatUpstream(ctx context.Context, c store.ClaudeChat) (github.Repo, error) {
	want, ok := s.gitHubOfRepo(c.Repo)
	if !ok {
		return github.Repo{}, gitRefused{http.StatusConflict, "no_github", fmt.Sprintf("kamar knows no repository on GitHub for %s: give the folder "+
			"an origin on GitHub and restart kamar, which notes it then, or name it as github: owner/name of the repository in kamar.yaml", c.Repo)}
	}
	if _, url := github.ParseRemote(c.Repo); url {
		return want, nil
	}
	a, err := s.askGit(ctx, c, chat.GitOrder{Op: chat.GitStatus}, nil)
	switch {
	case err != nil:
		return github.Repo{}, err
	case a.State == nil:
		return github.Repo{}, refusedBy(a)
	case !strings.EqualFold(a.State.Upstream, want.String()):
		where, origin := "here", a.State.Upstream
		if c.Machine != "" {
			where = "on " + c.Machine
		}
		if origin == "" {
			origin = "no repository on GitHub"
		}
		return github.Repo{}, gitRefused{http.StatusConflict, "other_upstream", fmt.Sprintf("the origin of %s %s is %s, not %s, the repository on "+
			"GitHub kamar has for it: kamar pushes the conversation's branch only there, so set the origin back", c.Repo, where, origin, want)}
	}
	return want, nil
}

// gitHubOfRepo is the repository on GitHub kamar's configuration names for its repository source: the one the source
// is, or, for a folder, the one kamar noted of it.
func (s *Server) gitHubOfRepo(source string) (github.Repo, bool) {
	if r, ok := github.ParseRemote(source); ok {
		return r, true
	}
	if s.Config == nil {
		return github.Repo{}, false
	}
	for _, rp := range s.Config.Get().Repos {
		if rp.Source == source && rp.GitHub != "" {
			return github.ParseRemote("https://github.com/" + rp.GitHub)
		}
	}
	return github.Repo{}, false
}

// pullTitle is the title of the pull request of a conversation's branch: the subject of its first commit, the one of its
// main change, as a task's has, or else the conversation's title.
func pullTitle(title string, commits []repo.Made) string {
	if len(commits) > 0 {
		return commits[0].Subject
	}
	if t := proposedMessage(title, chat.Changes{}); t != "" {
		return t
	}
	return "Changes"
}

// mergeChatPull merges the pull request a conversation opened, as kamar merges those of tasks, squashed: only the one of
// the conversation's branch, when GitHub says it can, and once its checks ran and passed, read whole. A draft it marks
// ready for review instead, which may start checks its repository skips on drafts, and merges only when asked again. The
// app asks the user before.
func (s *Server) mergeChatPull(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetChat(r.PathValue("id"))
	if err != nil {
		chatFail(w, err)
		return
	}
	p, ok := s.pullOfChat(c.ID)
	if !ok {
		gitFail(w, gitRefused{http.StatusConflict, "no_pr", "this conversation has opened no pull request"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	v := s.readPull(ctx, p)
	refuse := func(code, why string) { gitFail(w, gitRefused{http.StatusConflict, code, why}) }
	switch {
	case v.Error != "":
		gitFail(w, gitRefused{http.StatusBadGateway, "github_failed", v.Error})
	case v.Merged:
		refuse("merged", fmt.Sprintf("#%d is merged already", p.Number))
	case v.State != "open":
		refuse("closed", fmt.Sprintf("#%d is closed", p.Number))
	case v.HeadRef != chat.Branch(c.ID):
		refuse(chat.GitOtherBranch, fmt.Sprintf("#%d is of %s, not of the conversation's branch %s", p.Number, v.HeadRef, chat.Branch(c.ID)))
	case v.CI == "failure":
		refuse("checks_failed", fmt.Sprintf("the checks of #%d failed: %s", p.Number, checkNames(v.Checks, github.Check.Failed)))
	case v.CI == "pending" && !v.WaitsUntil.IsZero():
		refuse("checks_pending", fmt.Sprintf("the checks of #%d skipped on the draft may run now that it is ready: kamar waits %s more for %s, and then takes them as skipped",
			p.Number, v.WaitsUntil.Sub(s.now()).Round(time.Second), checkNames(v.Checks, func(c github.Check) bool { return c.Status == "queued" })))
	case v.CI == "pending":
		refuse("checks_pending", fmt.Sprintf("the checks of #%d have not ended: %s", p.Number,
			checkNames(v.Checks, func(c github.Check) bool { return c.Status != "completed" })))
	case v.Mergeable != nil && !*v.Mergeable || v.MergeableState == "dirty":
		refuse("not_mergeable", fmt.Sprintf("#%d conflicts with its base", p.Number))
	case v.Draft:
		s.ready(ctx, w, c, p, v)
	case v.CI == "none":
		refuse("no_checks", fmt.Sprintf("no check has run on #%d yet: kamar merges it once they have run and passed", p.Number))
	case v.Mergeable == nil:
		refuse("not_mergeable", fmt.Sprintf("GitHub has yet to say whether #%d can be merged: try again in a moment", p.Number))
	case v.MergeableState == "behind":
		refuse("not_mergeable", fmt.Sprintf("#%d is behind its base, and the base asks for it to be up to date", p.Number))
	case v.MergeableState == "blocked":
		refuse("not_mergeable", fmt.Sprintf("GitHub blocks #%d: it lacks a review, or something else its base asks for", p.Number))
	default:
		s.merge(ctx, w, c, p, v)
	}
}

// ready marks the conversation's draft pull request ready for review, and its thread says so.
func (s *Server) ready(ctx context.Context, w http.ResponseWriter, c store.ClaudeChat, p chatPull, v pullView) {
	if err := s.gitHubFor(ctx, p.repo()).Ready(ctx, p.repo(), p.Number); err != nil {
		gitFail(w, gitRefused{http.StatusBadGateway, "github_failed", err.Error()})
		return
	}
	// The checks it had are of the draft: those its repository skipped then have yet to run.
	p.ReadyAt = s.now()
	if data, err := json.Marshal(p); err == nil {
		if err := s.Store.SetFlag(chatPullFlag(c.ID), string(data)); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.addChatEvent(c.ID, chat.Event{Kind: chat.Git, Code: chat.GitReady, Git: &chat.GitDone{Repo: p.Repo, Number: p.Number, URL: p.URL}})
	s.Hub.Publish(Event{Type: "changed"})
	v.chatPull, v.Draft = p, false
	v.Checks, v.WaitsUntil = afterReady(v.Checks, p.ReadyAt, p.ReadyAt)
	v.CI = ciOf(v.Checks)
	reply(w, http.StatusOK, map[string]any{"merged": false, "ready": true, "pr": v})
}

func (s *Server) merge(ctx context.Context, w http.ResponseWriter, c store.ClaudeChat, p chatPull, v pullView) {
	// Only the head GitHub judged: a commit pushed meanwhile waits for its own checks.
	err := s.gitHubFor(ctx, p.repo()).Merge(ctx, p.repo(), p.Number, "squash", v.HeadSHA)
	done := &chat.GitDone{Repo: p.Repo, Number: p.Number, URL: p.URL}
	if err != nil {
		s.addChatEvent(c.ID, chat.Event{Kind: chat.Git, Code: chat.GitMergeFailed, Git: done, Text: clip(err.Error(), 2000)})
		gitFail(w, gitRefused{http.StatusBadGateway, "github_failed", err.Error()})
		return
	}
	done.SHA = v.HeadSHA
	s.addChatEvent(c.ID, chat.Event{Kind: chat.Git, Code: chat.GitMerged, Git: done})
	if s.WakeWatcher != nil {
		s.WakeWatcher()
	}
	s.Hub.Publish(Event{Type: "changed"})
	v.State, v.Merged, v.Draft = "closed", true, false
	reply(w, http.StatusOK, map[string]any{"merged": true, "pr": v})
}

// checkNames are the names of the checks that ok says, joined.
func checkNames(checks []github.Check, ok func(github.Check) bool) string {
	var names []string
	for _, c := range checks {
		if ok(c) {
			names = append(names, c.Name)
		}
	}
	return strings.Join(names, ", ")
}
