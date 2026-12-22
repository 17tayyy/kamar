// Package remote is kamar on one of the user's computers: it asks kamar's server for the tasks meant for that
// computer, runs them there with its own clones and Claude, and tells the server how they go, logs included.
package remote

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/wong/memory/hook"
	"github.com/17tayyy/wong/memory/search"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
)

// Client reaches kamar's server as a paired device, by its token, and through Cloudflare Access with a service
// token when Access is in front of the server.
type Client struct {
	Server       string
	Token        string
	AccessID     string
	AccessSecret string
	HTTP         *http.Client
	// Session is the Claude Code session the requests come from, when they do.
	Session string
	// Chat says that session is the agent of a conversation of kamar's app.
	Chat bool
	// ForTask, when set, is the task whose agent makes the requests, which gets the tools of its pages alone.
	ForTask string
}

// Claimed is what the server hands a computer that asks for work: tasks to start, with who their commits are by when
// their project says, and running ones to stop.
type Claimed struct {
	Tasks []ClaimedTask `json:"tasks"`
	Stop  []string      `json:"stop"`
	// Clean are tasks this computer ran whose pull requests are merged or closed, whose worktrees can go.
	Clean []struct {
		ID     string `json:"id"`
		Source string `json:"source"`
	} `json:"clean"`
	// Publish are tasks this computer ran whose branches it pushes, opening their pull requests, with no agent.
	Publish []ClaimedTask `json:"publish"`
	// Checks are pull requests of tasks this computer ran to check merged into their bases, with no agent, each in
	// one of its slots; StopChecks those it runs that are no longer its to run.
	Checks     []ClaimedCheck `json:"checks"`
	StopChecks []int64        `json:"stop_checks"`
	// Version and Platform are the server's kamar, which a computer on the same platform runs too.
	Version  string `json:"version"`
	Platform string `json:"platform"`
	// Platforms are the systems the server has its kamar for, its own among them.
	Platforms []string `json:"platforms"`
	// Ready, when this computer asked for it, are the repositories it keeps a worktree ready for; nil when it did not
	// ask or the server does not know of them.
	Ready []factory.ReadyRepo `json:"ready"`
	// ReadyEvery is how often kamar's settings say a free computer brings up to date the worktrees it keeps ready.
	ReadyEvery time.Duration `json:"ready_every"`
	// Updating says the server hands this computer no new tasks for now, for it to end those it runs and update.
	Updating bool `json:"updating"`
	// Settings, when set, are how many tasks this computer runs at once and the most memory they take, as the user
	// set them in kamar's Settings, over worker.yaml; nil when Settings say nothing of it, or from a server of before.
	Settings *store.MachineSettings `json:"settings,omitempty"`
}

// ClaimedTask is a task the server hands this computer, with who its commits are by when its project says, the
// GitHub token to work with, the language kamar writes in for the user, what the user's brain says for it, and
// whether its agent says at the end what it learned.
type ClaimedTask struct {
	Task     store.Task `json:"task"`
	Author   string     `json:"author"`
	GitHub   string     `json:"github"`
	Language string     `json:"language"`
	Notes    string     `json:"notes"`
	// NotePaths are the notes of the brain Notes names, by path.
	NotePaths []string `json:"note_paths,omitempty"`
	Learn     bool     `json:"learn"`
	// Agents are the model and effort each agent of the task runs with, as the server's kamar.yaml says; nil from a
	// server of before, whose tasks run with kamar's defaults.
	Agents *config.Agents `json:"agents,omitempty"`
	// Rounds is the most rounds of the task before it needs a person, as the server's kamar.yaml says; 0 from a server
	// of before, whose tasks take kamar's default. The worker's --rounds goes over it.
	Rounds int `json:"rounds,omitempty"`
	// LearnNotes is the most notes its agent proposes from what it learned.
	LearnNotes int `json:"learn_notes,omitempty"`
	// ReviewNotes says whether a reviewer judges the notes its agent learns, against Brain: the notes of its project
	// and those that wait for the user, by path.
	ReviewNotes bool              `json:"review_notes"`
	Brain       map[string]string `json:"brain"`
	// Preferences are the user's own notes, by path, which only its learning weighs a preference against.
	Preferences map[string]string `json:"preferences,omitempty"`
	Setup       string            `json:"setup"`
	Secrets     map[string]string `json:"secrets"`
	Verify      string            `json:"verify"`
	Address     string            `json:"address"`
	// MCP are the repository's MCP servers, which the task's agent may use, with the secrets they name in Secrets.
	MCP []config.MCPServer `json:"mcp_servers"`
	// NoFixes keeps "Fixes <issue>" out of the task's pull request, as its repository says.
	NoFixes bool `json:"no_fixes,omitempty"`
	// Public says its repository is marked public, so that what kamar writes in it is for anyone to read whatever
	// GitHub says.
	Public bool `json:"public,omitempty"`
	// Shelves are the shelves of the brain of the task's repository, whose notes in Brain reach its agent on each file
	// it reads or changes.
	Shelves []string `json:"shelves"`
	// Decisions are the decision notes of the task's project, by path, which reach its agent and its reviewer.
	Decisions map[string]string `json:"decisions"`
	// ShelfNotes are the notes of its repository's shelves and the user's preferences, by path, which its agent hears of on
	// each file it reads or changes and searches.
	ShelfNotes map[string]memory.NoteCopy `json:"shelf_notes"`
	// NotesRepo is the name of the folder the notes cite the files of the task's repository by.
	NotesRepo string `json:"notes_repo"`
	// LiveEvery is how often this computer sends what the task's worktree changes while it runs, when that changed,
	// and LiveLimit the most bytes of diffs that carries; it does not when LiveEvery is 0.
	LiveEvery time.Duration `json:"live_every"`
	LiveLimit int           `json:"live_limit"`
}

// ClaimedCheck is a check of the pull request of a task this computer ran, merged into its base as it is now, which it
// runs with its own clone and memory limit and whose outcome it sends back by its id.
type ClaimedCheck struct {
	ID    int64              `json:"id"`
	Task  string             `json:"task"`
	Check factory.MergeCheck `json:"check"`
}

// ErrOffset is how AppendLog says the server's copy of a log is at another offset, which it returns.
var ErrOffset = errors.New("the server's log is at another offset")

func (c Client) client() *http.Client {
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	h := *hc
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &h
}

// sign has a request carry this device's token, Cloudflare Access's service token and the Claude Code session.
func (c Client) sign(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if c.AccessID != "" {
		req.Header.Set("CF-Access-Client-Id", c.AccessID)
		req.Header.Set("CF-Access-Client-Secret", c.AccessSecret)
	}
	if c.Session != "" {
		req.Header.Set(mcp.SessionHeader, c.Session)
	}
	if c.Chat {
		req.Header.Set(mcp.ChatHeader, "1")
	}
	if c.ForTask != "" {
		req.Header.Set(mcp.TaskHeader, c.ForTask)
	}
}

func (c Client) do(ctx context.Context, method, path, ctype string, body []byte, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.Server, "/")+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	c.sign(req)
	res, err := c.client().Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	// The files of a message to a conversation come in the answer to a poll, whole.
	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return res.StatusCode, err
	}
	switch {
	case res.StatusCode/100 == 3:
		return res.StatusCode, errors.New("the server sent kamar to sign in, as Cloudflare Access does: give kamar worker connect a service token Access lets in")
	case res.StatusCode/100 != 2:
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return res.StatusCode, fmt.Errorf("the server: %s", e.Error)
		}
		return res.StatusCode, fmt.Errorf("the server answered %s", res.Status)
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return res.StatusCode, fmt.Errorf("the server's answer: %w", err)
		}
	}
	return res.StatusCode, nil
}

func (c Client) post(ctx context.Context, path string, in, out any) error {
	_, err := c.postStatus(ctx, path, in, out)
	return err
}

func (c Client) postStatus(ctx context.Context, path string, in, out any) (int, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	return c.do(ctx, http.MethodPost, path, "application/json", body, out)
}

// Ask is how the computer called Machine asks for work: it offers Slots now, none while it drains, of the Capacity it
// has, runs the tasks of Running, and waits up to Wait for some; with Ready, it also asks for the repositories it keeps a
// worktree ready for. Updates says it would update kamar to the server's version once free, as Platform's kamar.
type Ask struct {
	Machine  string
	Version  string
	Platform string
	Slots    int
	Capacity int
	Draining bool
	Updates  bool
	Running  []string
	// Checks are the checks of pull requests it runs, which take its slots as tasks do.
	Checks []int64
	Wait   time.Duration
	Ready  bool
	// Memory, when set, is how this computer holds its tasks to a memory limit, for kamar's Settings to show.
	Memory *api.MemoryState
}

// Claim asks for work as a says.
func (c Client) Claim(ctx context.Context, a Ask) (Claimed, error) {
	var out Claimed
	if a.Running == nil {
		a.Running = []string{}
	}
	if a.Checks == nil {
		a.Checks = []int64{}
	}
	ask := map[string]any{"machine": a.Machine, "version": a.Version, "platform": a.Platform,
		"slots": a.Slots, "capacity": a.Capacity, "draining": a.Draining, "updates": a.Updates, "running": a.Running,
		"checks": a.Checks, "moves": true, "wait": int(a.Wait.Seconds()), "ready": a.Ready}
	if a.Memory != nil {
		ask["memory"] = a.Memory
	}
	err := c.post(ctx, "/api/worker/claim", ask, &out)
	return out, err
}

// ErrGone is how the client says the server dropped what it asked about.
var ErrGone = errors.New("the server dropped it")

// BrainPage is a page of the brain's changes on the server: the latest version of each file changed after the
// cursor asked for, where the computer stands once it has them, and whether more follow.
type BrainPage struct {
	Cursor  int64         `json:"cursor"`
	More    bool          `json:"more"`
	Changes []BrainChange `json:"changes"`
}

// BrainChange is the latest version of a file of the brain on the server; an empty sha says it was removed.
type BrainChange struct {
	Seq     int64  `json:"seq"`
	Path    string `json:"path"`
	Sha     string `json:"sha"`
	Content []byte `json:"content"`
}

// BrainUpload is a file of the brain this computer changed, over the version it last had of it.
type BrainUpload struct {
	Path    string `json:"path"`
	Base    string `json:"base"`
	Content []byte `json:"content,omitempty"`
	Removed bool   `json:"removed,omitempty"`
}

// BrainResult is how the server took an upload: its new version, or that it changed there too, or why not.
type BrainResult struct {
	Path     string `json:"path"`
	Sha      string `json:"sha"`
	Conflict bool   `json:"conflict"`
	TooLarge bool   `json:"too_large"`
	Error    string `json:"error"`
}

// BrainChanges asks for the brain's changes after since.
func (c Client) BrainChanges(ctx context.Context, since int64) (BrainPage, error) {
	var out BrainPage
	_, err := c.do(ctx, http.MethodGet, "/api/brain/changes?since="+strconv.FormatInt(since, 10), "", nil, &out)
	return out, err
}

// BrainPush sends what this computer changed in its copy of the brain.
func (c Client) BrainPush(ctx context.Context, uploads []BrainUpload) ([]BrainResult, error) {
	var out struct {
		Results []BrainResult `json:"results"`
	}
	err := c.post(ctx, "/api/brain/push", map[string]any{"uploads": uploads}, &out)
	return out.Results, err
}

// Upkeep is what kamar's server found in the brain when it last checked it against its clones, Linear and the other
// notes: each note it found wrong, with its findings.
type Upkeep struct {
	Items []struct {
		Path     string `json:"path"`
		Findings []struct {
			Severity string `json:"severity"`
			Ref      string `json:"ref"`
			Message  string `json:"message"`
			Deploy   bool   `json:"deploy"`
		} `json:"findings"`
		// Waiting says a fix of the note drafted by kamar waits for the user's approval.
		Waiting bool `json:"waiting"`
	} `json:"items"`
}

// BrainUpkeep asks what the server found when it last checked the brain.
func (c Client) BrainUpkeep(ctx context.Context) (Upkeep, error) {
	var out Upkeep
	_, err := c.do(ctx, http.MethodGet, "/api/brain/upkeep", "", nil, &out)
	return out, err
}

// NoteUtility is the utility of the notes of the brain, as the server keeps it.
func (c Client) NoteUtility(ctx context.Context) (search.Utilities, error) {
	var out search.Utilities
	_, err := c.do(ctx, http.MethodGet, "/api/brain/utility", "", nil, &out)
	return out, err
}

// NoteReads gives the server the notes of the brain a session of the user's read, with how each reached it.
func (c Client) NoteReads(ctx context.Context, reads []hook.Read) error {
	return c.post(ctx, "/api/brain/reads", map[string]any{"reads": reads}, nil)
}

// ShareAccess gives the server the Access service token this computer runs with, for it to hand to the next computer
// the user connects from the desktop app.
func (c Client) ShareAccess(ctx context.Context) error {
	if c.AccessID == "" {
		return nil
	}
	return c.post(ctx, "/api/worker/access", map[string]string{"id": c.AccessID, "secret": c.AccessSecret}, nil)
}

// Published is how asking kamar's server to publish a task went: its pull request, or, when the computer that ran
// it has yet to open it, that computer and what the server says of it.
type Published struct {
	ID         string `json:"id"`
	PR         int    `json:"pr"`
	URL        string `json:"url"`
	Machine    string `json:"machine"`
	Publishing bool   `json:"publishing"`
	Note       string `json:"note"`
}

// Publish asks kamar's server to push a done task's branch and open its pull request, where the task's worktree is.
func (c Client) Publish(ctx context.Context, task string) (Published, error) {
	var out Published
	err := c.post(ctx, "/api/tasks/"+url.PathEscape(task)+"/publish", map[string]any{}, &out)
	return out, err
}

// GitHubToken is a fresh token for the repository of a task this computer runs.
func (c Client) GitHubToken(ctx context.Context, task string) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	_, err := c.do(ctx, http.MethodGet, "/api/worker/tasks/"+url.PathEscape(task)+"/github", "", nil, &out)
	return out.Token, err
}

// TaskPages are the pages the agent of a task published on the server, the most recently published first.
func (c Client) TaskPages(ctx context.Context, task string) ([]store.Page, error) {
	var out struct {
		Pages []store.Page `json:"pages"`
	}
	_, err := c.do(ctx, http.MethodGet, "/api/pages?task="+url.QueryEscape(task), "", nil, &out)
	return out.Pages, err
}

// Download writes the server's own kamar to path, checked against the sum the server gives, and returns its version.
func (c Client) Download(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(c.Server, "/")+"/api/worker/kamar?platform="+
		url.QueryEscape(runtime.GOOS+"/"+runtime.GOARCH), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if c.AccessID != "" {
		req.Header.Set("CF-Access-Client-Id", c.AccessID)
		req.Header.Set("CF-Access-Client-Secret", c.AccessSecret)
	}
	hc := c.client()
	hc.Timeout = 10 * time.Minute
	res, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("downloading kamar from the server: it answered %s", res.Status)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), res.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != res.Header.Get("X-Kamar-Sha256") {
		err = errors.New("the kamar downloaded from the server is not the one it meant to send")
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return res.Header.Get("X-Kamar-Version"), nil
}

// AppendLog sends what a run of a task wrote to its log since offset, and returns how long the server's copy is now.
// When the server's copy is at another offset, it returns that one with ErrOffset.
func (c Client) AppendLog(ctx context.Context, task, step string, offset int64, data []byte) (int64, error) {
	var out struct {
		Size int64 `json:"size"`
	}
	path := "/api/worker/tasks/" + url.PathEscape(task) + "/log?step=" + url.QueryEscape(step) + "&offset=" + strconv.FormatInt(offset, 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(c.Server, "/")+path, bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/x-ndjson")
	if c.AccessID != "" {
		req.Header.Set("CF-Access-Client-Id", c.AccessID)
		req.Header.Set("CF-Access-Client-Secret", c.AccessSecret)
	}
	res, err := c.client().Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out)
	switch res.StatusCode {
	case http.StatusOK:
		return out.Size, nil
	case http.StatusConflict:
		return out.Size, ErrOffset
	}
	return 0, fmt.Errorf("sending the log of %s: the server answered %s", task, res.Status)
}

// ErrTooBig is how PutEvidence says the server keeps no more of a task's evidence, or no file that big.
var ErrTooBig = errors.New("more than the server keeps of a task's evidence")

// ErrNotEvidence is how PutEvidence says the server keeps no such file as evidence, such as a binary one that is not an
// image nor a video.
var ErrNotEvidence = errors.New("binary, and kamar's server keeps only images (png, jpg), videos (webm, mp4) and text files")

// PutEvidence sends the server a file of the evidence of a task's round.
func (c Client) PutEvidence(ctx context.Context, task string, round int, name string, body io.Reader, size int64) error {
	path := "/api/worker/tasks/" + url.PathEscape(task) + "/evidence/" + strconv.Itoa(round) + "/" + url.PathEscape(name)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(c.Server, "/")+path, body)
	if err != nil {
		return err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	c.sign(req)
	hc := c.client()
	hc.Timeout = 0
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	switch res.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusRequestEntityTooLarge:
		return ErrTooBig
	case http.StatusUnprocessableEntity:
		return ErrNotEvidence
	}
	return fmt.Errorf("sending the evidence of %s: the server answered %s", task, res.Status)
}

// Recorder records a task's run on kamar's server, as the store does for the server's own tasks. What says how a task
// ended is tried again for a while when the server cannot be reached, so that a short outage loses nothing.
type Recorder struct {
	Client Client
	// Away, when set, says whether the server cannot be reached for now, as kamar worker finds as it asks for work: how a
	// task ended waits for it to be back, however long, rather than be lost.
	Away func() bool
	// wait is how long after the first call that failed it is tried again; a second when zero.
	wait time.Duration
}

func (r Recorder) SetUsage(u agent.Usage) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return r.Client.post(ctx, "/api/worker/usage", u, nil)
}

func (r Recorder) Finish(id string, state store.State, report json.RawMessage, failure string) error {
	for {
		away := false
		err := r.retry(func(ctx context.Context) (int, error) {
			status, err := r.Client.postStatus(ctx, "/api/worker/tasks/"+url.PathEscape(id)+"/finish",
				map[string]any{"state": state, "report": report, "failure": failure}, nil)
			away = err != nil && !refused(status) && r.Away != nil && r.Away()
			if status == http.StatusConflict {
				err = fmt.Errorf("%w: %w", queue.ErrNotKept, err)
			}
			return status, err
		})
		if err == nil || !away {
			return err
		}
		for r.Away() {
			time.Sleep(r.firstWait())
		}
	}
}

func (r Recorder) Progress(id string, report json.RawMessage) error {
	return r.retry(func(ctx context.Context) (int, error) {
		return r.Client.postStatus(ctx, "/api/worker/tasks/"+url.PathEscape(id)+"/report", map[string]any{"report": report}, nil)
	})
}

// LiveChanges sends what the worktree of a task this computer runs changes now, or, with none, that it is the same,
// once: the next reading sends it again if this one does not reach the server.
func (r Recorder) LiveChanges(id string, changes json.RawMessage) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := r.Client.postStatus(ctx, "/api/worker/tasks/"+url.PathEscape(id)+"/live", map[string]any{"changes": changes}, nil)
	return err
}

func (r Recorder) SetPlanned(id, text string) error {
	return r.retry(func(ctx context.Context) (int, error) {
		return r.Client.postStatus(ctx, "/api/worker/tasks/"+url.PathEscape(id)+"/planned", map[string]any{"text": text}, nil)
	})
}

func (r Recorder) SetPR(id string, number int, address string) error {
	return r.retry(func(ctx context.Context) (int, error) {
		return r.Client.postStatus(ctx, "/api/worker/tasks/"+url.PathEscape(id)+"/pr", map[string]any{"number": number, "url": address}, nil)
	})
}

// SetPRText keeps in the report of a task this computer ran what kamar wrote in its pull request outside its own
// sections, unless the task runs again.
func (r Recorder) SetPRText(id string, text string) error {
	return r.retry(func(ctx context.Context) (int, error) {
		return r.Client.postStatus(ctx, "/api/worker/tasks/"+url.PathEscape(id)+"/prtext", map[string]any{"text": text}, nil)
	})
}

// Published tells the server how publishing a task it handed went: failure says why it failed, empty when the pull
// request is open.
func (r Recorder) Published(id, failure string) error {
	return r.retry(func(ctx context.Context) (int, error) {
		return r.Client.postStatus(ctx, "/api/worker/tasks/"+url.PathEscape(id)+"/published", map[string]any{"failure": failure}, nil)
	})
}

// Checked tells the server how a check it handed went: its result, or, when failure is set, why it could not run.
func (r Recorder) Checked(id int64, result *factory.MergeChecked, failure string) error {
	body := map[string]any{"failure": failure}
	if failure == "" {
		body["result"] = result
	}
	return r.retry(func(ctx context.Context) (int, error) {
		return r.Client.postStatus(ctx, "/api/worker/checks/"+strconv.FormatInt(id, 10), body, nil)
	})
}

func (r Recorder) StopAsked(id string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var out struct {
		Stop bool `json:"stop"`
	}
	_, err := r.Client.do(ctx, http.MethodGet, "/api/worker/tasks/"+url.PathEscape(id)+"/stop", "", nil, &out)
	return out.Stop, err
}

func (r Recorder) TakeMessages(id string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var out struct {
		Messages []string `json:"messages"`
	}
	err := r.Client.post(ctx, "/api/worker/tasks/"+url.PathEscape(id)+"/inbox", map[string]any{}, &out)
	return out.Messages, err
}

// TaskGates are the gates a task this computer runs passes now, asked for until ctx ends.
func (r Recorder) TaskGates(ctx context.Context, id string) ([]gates.Gate, error) {
	var out struct {
		Gates []gates.Gate `json:"gates"`
	}
	err := r.retryIn(ctx, func(ctx context.Context) (int, error) {
		return r.Client.do(ctx, http.MethodGet, "/api/worker/tasks/"+url.PathEscape(id)+"/gates", "", nil, &out)
	})
	return out.Gates, err
}

// retry runs call until it works, for about two minutes, waiting longer each time, while the server cannot be
// reached or fails; an answer that refuses the call is final.
func (r Recorder) retry(call func(ctx context.Context) (int, error)) error {
	return r.retryIn(context.Background(), call)
}

// retryIn is retry that gives up once ctx ends.
func (r Recorder) retryIn(ctx context.Context, call func(ctx context.Context) (int, error)) error {
	wait := r.firstWait()
	var err error
	for range 7 {
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		var status int
		status, err = call(cctx)
		cancel()
		if err == nil || refused(status) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
		wait *= 2
	}
	return err
}

// refused says whether the server answered a call with status to refuse it, not because it fails or is not there.
func refused(status int) bool { return status != 0 && status < 500 }

func (r Recorder) firstWait() time.Duration {
	if r.wait > 0 {
		return r.wait
	}
	return time.Second
}

// StartPairing asks the server to pair this computer, by name, and returns the pairing's id and the code the user
// approves it with on the server.
func (c Client) StartPairing(ctx context.Context, name string) (id, code string, err error) {
	var out struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	err = c.post(ctx, "/api/pair", map[string]string{"name": name}, &out)
	return out.ID, out.Code, err
}

// ClaimPairing returns the token of an approved pairing, or that it waits for the user's approval yet.
func (c Client) ClaimPairing(ctx context.Context, id string) (token string, waiting bool, err error) {
	var out struct {
		State string `json:"state"`
		Token string `json:"token"`
	}
	status, err := c.do(ctx, http.MethodGet, "/api/pair/"+url.PathEscape(id), "", nil, &out)
	if err != nil {
		return "", false, err
	}
	return out.Token, status == http.StatusAccepted, nil
}

// JoinConfig is what a computer gets when it joins kamar with the code of the command the app gave: the name the user
// gave it and its own token.
type JoinConfig struct {
	Machine string `json:"machine"`
	Token   string `json:"token"`
}

// Join connects this computer with code, once.
func (c Client) Join(ctx context.Context, code string) (JoinConfig, error) {
	var out JoinConfig
	_, err := c.do(ctx, http.MethodPost, "/api/join/"+url.PathEscape(code)+"/config", "", nil, &out)
	return out, err
}

// SessionRepo is what kamar's server knows of the repository with the git remote remote, for a Claude Code session in
// it: its name, setup, gates and, for one of the user's computers, its secrets. An empty Repo when it is not one of
// kamar's.
type SessionRepo struct {
	Version string            `json:"version"`
	Repo    string            `json:"repo"`
	Setup   string            `json:"setup"`
	Gates   []string          `json:"gates"`
	Secrets map[string]string `json:"secrets"`
	// PromptNotes is how many notes each message of the user brings to a session, as the server's kamar.yaml says.
	PromptNotes config.PromptNotes `json:"prompt_notes"`
}

// SessionRepo asks kamar's server what it knows of the repository with the git remote remote.
func (c Client) SessionRepo(ctx context.Context, remote string) (SessionRepo, error) {
	var out SessionRepo
	_, err := c.do(ctx, http.MethodGet, "/api/session/repo?remote="+url.QueryEscape(remote), "", nil, &out)
	return out, err
}

// MCP hands one message of the Model Context Protocol to kamar's server, for the user's own tools, and returns its
// answer, empty for a notification.
func (c Client) MCP(ctx context.Context, message []byte) ([]byte, error) {
	var out json.RawMessage
	_, err := c.do(ctx, http.MethodPost, "/api/mcp", "application/json", message, &out)
	return out, err
}

// Events listens to the server's events until ctx ends or the connection drops, and hands the type of each to seen.
func (c Client) Events(ctx context.Context, seen func(kind string)) error {
	return c.EventsData(ctx, func(kind string, _ json.RawMessage) { seen(kind) })
}

// EventsData is Events with the data of each event too.
func (c Client) EventsData(ctx context.Context, seen func(kind string, data json.RawMessage)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(c.Server, "/")+"/api/events", nil)
	if err != nil {
		return err
	}
	c.sign(req)
	req.Header.Set("Accept", "text/event-stream")
	hc := c.client()
	hc.Timeout = 0
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode/100 == 3:
		return errors.New("the server sent kamar to sign in, as Cloudflare Access does: give kamar worker connect a service token Access lets in")
	case res.StatusCode/100 != 2:
		return fmt.Errorf("the server answered %s", res.Status)
	}
	scanner := bufio.NewScanner(res.Body)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		var e struct {
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(data)), &e) == nil {
			seen(e.Type, e.Data)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}
