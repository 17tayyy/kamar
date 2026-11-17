// Package remote is kamar on one of the user's computers: it asks kamar's server for the tasks meant for that
// computer, runs them there with its own clones and Claude, and tells the server how they go, logs included.
package remote

import (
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
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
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
}

// Claimed is what the server hands a computer that asks for work: tasks to start, with who their commits are by when
// their project says, and running ones to stop.
type Claimed struct {
	Tasks []ClaimedTask `json:"tasks"`
	Turns []ClaimedTurn `json:"turns"`
	Stop  []string      `json:"stop"`
	// Clean are tasks this computer ran whose pull requests are merged or closed, whose worktrees can go.
	Clean []struct {
		ID     string `json:"id"`
		Source string `json:"source"`
	} `json:"clean"`
	// Version and Platform are the server's kamar, which a computer on the same platform runs too.
	Version  string `json:"version"`
	Platform string `json:"platform"`
}

// ClaimedTask is a task the server hands this computer, with who its commits are by when its project says, the
// GitHub token to work with, the language kamar writes in for the user, what the user's brain says for it, and
// whether its agent says at the end what it learned.
type ClaimedTask struct {
	Task     store.Task        `json:"task"`
	Author   string            `json:"author"`
	GitHub   string            `json:"github"`
	Language string            `json:"language"`
	Notes    string            `json:"notes"`
	Learn    bool              `json:"learn"`
	Setup    string            `json:"setup"`
	Secrets  map[string]string `json:"secrets"`
}

// ClaimedTurn is a turn of a session the server hands this computer: talk to its agent, or, as Action says, publish
// its branch or discard it.
type ClaimedTurn struct {
	Seq       int64             `json:"seq"`
	Action    string            `json:"action"`
	Session   string            `json:"session"`
	Message   int               `json:"message"`
	Source    string            `json:"source"`
	Base      string            `json:"base"`
	Text      string            `json:"text"`
	Resume    string            `json:"resume"`
	Model     string            `json:"model"`
	Effort    string            `json:"effort"`
	Untrusted bool              `json:"untrusted"`
	Setup     string            `json:"setup"`
	Secrets   map[string]string `json:"secrets"`
	GitHub    string            `json:"github"`
	Author    string            `json:"author"`
	Title     string            `json:"title"`
	Body      string            `json:"body"`
}

// TurnDone is how a turn of a session ended here, for the server to keep.
type TurnDone struct {
	Error   string          `json:"error,omitempty"`
	Session string          `json:"session_id,omitempty"`
	Model   string          `json:"model,omitempty"`
	Texts   []string        `json:"texts,omitempty"`
	Tools   json.RawMessage `json:"tools,omitempty"`
	Base    string          `json:"base,omitempty"`
	Branch  string          `json:"branch,omitempty"`
	State   json.RawMessage `json:"state,omitempty"`
	PR      string          `json:"pr,omitempty"`
	Stopped bool            `json:"stopped,omitempty"`
}

// TurnEvents sends the server lines of a session's turn as they come, for the apps to follow.
func (c Client) TurnEvents(ctx context.Context, seq int64, lines []byte) error {
	_, err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/worker/turns/%d/events", seq), "application/x-ndjson", lines, nil)
	return err
}

// TurnDone tells the server how a session's turn ended, trying again for a while when it cannot be reached.
func (c Client) TurnDone(seq int64, d TurnDone) error {
	return Recorder{Client: c}.retry(func(ctx context.Context) (int, error) {
		return c.postStatus(ctx, fmt.Sprintf("/api/worker/turns/%d/done", seq), d, nil)
	})
}

// TurnStop says whether someone asked a session's turn running here to stop.
// TurnInbox is what the user said to a session's agent while it works, which from now on it has read.
func (c Client) TurnInbox(ctx context.Context, seq int64) []string {
	var out struct {
		Texts []string `json:"texts"`
	}
	if _, err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/worker/turns/%d/inbox", seq), "application/json", []byte("{}"), &out); err != nil {
		return nil
	}
	return out.Texts
}

func (c Client) TurnStop(ctx context.Context, seq int64) bool {
	var out struct {
		Stop bool `json:"stop"`
	}
	_, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/worker/turns/%d/stop", seq), "", nil, &out)
	return err == nil && out.Stop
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

func (c Client) do(ctx context.Context, method, path, ctype string, body []byte, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.Server, "/")+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if c.AccessID != "" {
		req.Header.Set("CF-Access-Client-Id", c.AccessID)
		req.Header.Set("CF-Access-Client-Secret", c.AccessSecret)
	}
	res, err := c.client().Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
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

// Claim asks for work as the computer called machine, which runs up to slots tasks and is running those of running,
// waiting up to wait for some.
func (c Client) Claim(ctx context.Context, machine string, slots int, running []string, wait time.Duration) (Claimed, error) {
	var out Claimed
	if running == nil {
		running = []string{}
	}
	err := c.post(ctx, "/api/worker/claim", map[string]any{"machine": machine, "slots": slots, "running": running, "wait": int(wait.Seconds())}, &out)
	return out, err
}

// VoiceJob is a recording the server has this computer transcribe.
type VoiceJob struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Language string `json:"language"`
	Audio    []byte `json:"audio"`
	// Live, for a recording under way, is its id: Audio is what came of it so far, Have how long that is, and
	// Ended whether it is over.
	Live  string `json:"live"`
	Have  int    `json:"have"`
	Ended bool   `json:"ended"`
	// Off says the user took voice off this computer.
	Off bool `json:"off"`
}

// LivePiece is what came of a recording under way beyond what this computer had.
type LivePiece struct {
	Audio []byte `json:"audio"`
	Have  int    `json:"have"`
	Ended bool   `json:"ended"`
}

// ErrGone is how the client says the server dropped what it asked about.
var ErrGone = errors.New("the server dropped it")

// LiveNext asks for what came of a recording under way beyond have, waiting up to wait for more.
func (c Client) LiveNext(ctx context.Context, id string, have int, wait time.Duration) (LivePiece, error) {
	var out LivePiece
	status, err := c.postStatus(ctx, "/api/worker/voice/live/"+url.PathEscape(id)+"/next", map[string]any{"have": have, "wait": int(wait.Seconds())}, &out)
	if status == http.StatusGone {
		return out, ErrGone
	}
	return out, err
}

// LiveText sends what this computer wrote down of a recording so far, or of all of it once it ended.
func (c Client) LiveText(ctx context.Context, id, text string, final bool, failure string) error {
	status, err := c.postStatus(ctx, "/api/worker/voice/live/"+url.PathEscape(id)+"/text", map[string]any{"text": text, "final": final, "error": failure}, nil)
	if status == http.StatusGone {
		return ErrGone
	}
	return err
}

// ClaimVoice asks for a recording to transcribe as the computer called machine, waiting up to wait for one; a job
// without an id is none.
func (c Client) ClaimVoice(ctx context.Context, machine string, wait time.Duration) (VoiceJob, error) {
	var out VoiceJob
	err := c.post(ctx, "/api/worker/voice/claim", map[string]any{"machine": machine, "wait": int(wait.Seconds())}, &out)
	return out, err
}

// VoiceDone sends what this computer heard in a recording, or why it could not.
func (c Client) VoiceDone(ctx context.Context, id, text, failure string) error {
	return c.post(ctx, "/api/worker/voice/"+url.PathEscape(id), map[string]string{"text": text, "error": failure}, nil)
}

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

// ShareAccess gives the server the Access service token this computer runs with, for it to hand to the next computer
// the user connects from the desktop app.
func (c Client) ShareAccess(ctx context.Context) error {
	if c.AccessID == "" {
		return nil
	}
	return c.post(ctx, "/api/worker/access", map[string]string{"id": c.AccessID, "secret": c.AccessSecret}, nil)
}

// GitHubToken is a fresh token for the repository of a task this computer runs.
func (c Client) GitHubToken(ctx context.Context, task string) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	_, err := c.do(ctx, http.MethodGet, "/api/worker/tasks/"+url.PathEscape(task)+"/github", "", nil, &out)
	return out.Token, err
}

// Download writes the server's own kamar to path, checked against the sum the server gives, and returns its version.
func (c Client) Download(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(c.Server, "/")+"/api/worker/kamar", nil)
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

// Recorder records a task's run on kamar's server, as the store does for the server's own tasks. What says how a task
// ended is tried again for a while when the server cannot be reached, so that a short outage loses nothing.
type Recorder struct {
	Client Client
}

func (r Recorder) SetUsage(u agent.Usage) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return r.Client.post(ctx, "/api/worker/usage", u, nil)
}

func (r Recorder) Finish(id string, state store.State, report json.RawMessage, failure string) error {
	return r.retry(func(ctx context.Context) (int, error) {
		return r.Client.postStatus(ctx, "/api/worker/tasks/"+url.PathEscape(id)+"/finish",
			map[string]any{"state": state, "report": report, "failure": failure}, nil)
	})
}

func (r Recorder) SetPR(id string, number int, address string) error {
	return r.retry(func(ctx context.Context) (int, error) {
		return r.Client.postStatus(ctx, "/api/worker/tasks/"+url.PathEscape(id)+"/pr", map[string]any{"number": number, "url": address}, nil)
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

// retry runs call until it works, for about two minutes, waiting longer each time, while the server cannot be
// reached or fails; an answer that refuses the call is final.
func (r Recorder) retry(call func(ctx context.Context) (int, error)) error {
	wait := time.Second
	var err error
	for range 7 {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		var status int
		status, err = call(ctx)
		cancel()
		if err == nil || (status != 0 && status < 500) {
			return err
		}
		time.Sleep(wait)
		wait *= 2
	}
	return err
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

// Terminal is a session of the user's with Strange in Claude Code on this computer: kamar's conversation for it, and
// Strange's instructions, model and effort.
type Terminal struct {
	Conversation string `json:"conversation"`
	System       string `json:"system"`
	Model        string `json:"model"`
	Effort       string `json:"effort"`
}

// StartTerminal begins a session with Strange in Claude Code, about one project when project is set.
func (c Client) StartTerminal(ctx context.Context, project string) (Terminal, error) {
	var out Terminal
	err := c.post(ctx, "/api/strange/terminal", map[string]string{"project": project}, &out)
	return out, err
}

// MCP hands one message of the Model Context Protocol to kamar's server, for the user's own tools, and returns its
// answer, empty for a notification.
func (c Client) MCP(ctx context.Context, message []byte) ([]byte, error) {
	var out json.RawMessage
	_, err := c.do(ctx, http.MethodPost, "/api/mcp", "application/json", message, &out)
	return out, err
}

// TerminalMCP hands one message of the Model Context Protocol to Strange's tools for a session, and returns their
// answer, or nil for a notification.
func (c Client) TerminalMCP(ctx context.Context, conversation string, message []byte) ([]byte, error) {
	var out json.RawMessage
	_, err := c.do(ctx, http.MethodPost, "/api/strange/terminal/"+url.PathEscape(conversation)+"/mcp", "application/json", message, &out)
	return out, err
}

// TerminalNews is what happened for Strange to hear in a session since message since, and the last message it tells of.
func (c Client) TerminalNews(ctx context.Context, conversation string, since int) (string, int, error) {
	var out struct {
		Context string `json:"context"`
		Seq     int    `json:"seq"`
	}
	_, err := c.do(ctx, http.MethodGet, "/api/strange/terminal/"+url.PathEscape(conversation)+"/news?since="+strconv.Itoa(since), "", nil, &out)
	return out.Context, out.Seq, err
}
