package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/strange"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// Worker runs on the computer called Machine up to Slots of the tasks kamar's server has for it at once, with Exec,
// whose factory keeps its clones, worktrees and runs here; it borrows the GitHub token the server gives with each task
// to clone, push and open its pull request, or uses this computer's own when the server gives none. Identity, when set, reads who a task's commits are by when its project says.
type Worker struct {
	Client   Client
	Machine  string
	Slots    int
	Exec     queue.Exec
	Identity func(author string) (repo.Identity, bool)
	Say      func(string)
	// LogEvery is how often the logs of running tasks are sent; a second when zero.
	LogEvery time.Duration
	// Wait is how long each request for work waits for some; 25 seconds when zero.
	Wait time.Duration
	// Version and Platform are this computer's kamar, and Update, when set, brings it to the server's version while
	// no task runs; it returns only if that fails.
	Version  string
	Platform string
	Update   func(ctx context.Context, version string) error
	// Transcribe, when set, has this computer transcribe the recordings the server has for it, as it asks for them.
	Transcribe func(ctx context.Context, audio []byte, contentType, language string) (string, error)
	// LiveEvery is how often, at most, a recording under way is written down again; 700ms when zero.
	LiveEvery time.Duration
}

// Run works until ctx ends, then lets the running tasks stop, which records them as stopped, and returns.
func (w *Worker) Run(ctx context.Context) error {
	if w.Transcribe != nil {
		var voiced sync.WaitGroup
		voiced.Add(1)
		go func() {
			defer voiced.Done()
			w.listen(ctx)
		}()
		defer voiced.Wait()
	}
	var mu sync.Mutex
	running := map[string]context.CancelCauseFunc{}
	var wg sync.WaitGroup
	defer wg.Wait()
	backoff, failing := time.Second, false
	tried := map[string]bool{}
	for ctx.Err() == nil {
		mu.Lock()
		ids := make([]string, 0, len(running))
		for id := range running {
			ids = append(ids, id)
		}
		mu.Unlock()
		c, err := w.Client.Claim(ctx, w.Machine, w.Slots, ids, w.wait())
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			if !failing {
				w.say("kamar's server cannot be reached: " + err.Error())
				failing = true
			}
			sleep(ctx, backoff)
			backoff = min(backoff*2, time.Minute)
			continue
		}
		if failing {
			w.say("kamar's server answers again")
			failing = false
		}
		backoff = time.Second
		mu.Lock()
		idle := len(running) == 0 && len(c.Tasks) == 0
		mu.Unlock()
		if idle && w.outdated(c) && !tried[c.Version] {
			tried[c.Version] = true
			w.say("updating kamar here to the server's version, " + c.Version)
			if err := w.Update(ctx, c.Version); err != nil {
				w.say("kamar here could not update: " + err.Error())
			}
		}
		mu.Lock()
		for _, id := range c.Stop {
			if cancel, ok := running[id]; ok {
				cancel(queue.ErrStopped)
			}
		}
		mu.Unlock()
		for _, cl := range c.Clean {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := w.Exec.Factory.Cleanup(ctx, cl.Source, cl.ID); err != nil {
					w.say("removing the worktree of task " + cl.ID + ": " + err.Error())
				}
			}()
		}
		for _, turn := range c.Turns {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w.session(ctx, turn)
			}()
		}
		for _, ct := range c.Tasks {
			t := ct.Task
			tctx, cancel := context.WithCancelCause(ctx)
			mu.Lock()
			running[t.ID] = cancel
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer cancel(nil)
				w.run(tctx, ct)
				mu.Lock()
				delete(running, t.ID)
				mu.Unlock()
			}()
		}
	}
	return nil
}

// outdated says whether the server runs another kamar this computer could run instead of its own.
func (w *Worker) outdated(c Claimed) bool {
	return w.Update != nil && c.Version != "" && c.Version != "dev" && w.Version != "dev" && c.Version != w.Version &&
		c.Platform == w.Platform
}

// listen transcribes the recordings the server has for this computer, one at a time, until ctx ends.
func (w *Worker) listen(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		j, err := w.Client.ClaimVoice(ctx, w.Machine, w.wait())
		if ctx.Err() != nil {
			return
		}
		if err != nil || j.Off {
			sleep(ctx, backoff)
			backoff = min(backoff*2, time.Minute)
			continue
		}
		backoff = time.Second
		if j.Live != "" {
			w.follow(ctx, j)
			continue
		}
		if j.ID == "" {
			continue
		}
		text, err := w.Transcribe(ctx, j.Audio, j.Type, j.Language)
		failure := ""
		if err != nil {
			failure = err.Error()
		}
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		if err := w.Client.VoiceDone(dctx, j.ID, text, failure); err != nil {
			w.say("sending a transcription: " + err.Error())
		}
		cancel()
	}
}

// follow writes down a recording as it comes: each time more of it came, and at most every so often, all that was
// said so far, for the apps to show; once it ends, all of it, for the text to keep.
func (w *Worker) follow(ctx context.Context, j VoiceJob) {
	audio, have, ended := j.Audio, j.Have, j.Ended
	every := w.LiveEvery
	if every <= 0 {
		every = 700 * time.Millisecond
	}
	written, last, said := 0, time.Time{}, ""
	send := func(text string, final bool, failure string) error {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return w.Client.LiveText(sctx, j.Live, text, final, failure)
	}
	// take asks for what came beyond have, waiting up to wait, and says whether the recording is still there.
	take := func(wait time.Duration) bool {
		p, err := w.Client.LiveNext(ctx, j.Live, have, wait)
		if errors.Is(err, ErrGone) {
			return false
		}
		if err != nil {
			sleep(ctx, time.Second)
			return true
		}
		if p.Have > have {
			audio, have = append(audio, p.Audio...), p.Have
		}
		ended = p.Ended
		return true
	}
	for ctx.Err() == nil {
		if ended {
			text, err := w.Transcribe(ctx, audio, j.Type, j.Language)
			failure := ""
			if err != nil {
				failure = err.Error()
			}
			_ = send(text, true, failure)
			return
		}
		if len(audio) > written {
			if d := every - time.Since(last); d > 0 {
				sleep(ctx, d)
				if !take(0) {
					return
				}
				continue
			}
			written, last = len(audio), time.Now()
			if text, err := w.Transcribe(ctx, audio, j.Type, j.Language); err == nil && text != said {
				said = text
				if errors.Is(send(text, false, ""), ErrGone) {
					return
				}
			}
			continue
		}
		if !take(5 * time.Second) {
			return
		}
	}
}

func (w *Worker) run(ctx context.Context, ct ClaimedTask) {
	t, author, token, language := ct.Task, ct.Author, ct.GitHub, ct.Language
	w.say(t.ID + " started: " + firstLine(t.Text))
	exec := w.Exec
	exec.Record = Recorder{Client: w.Client}
	if language != "" {
		exec.Factory.Language = func() string { return language }
	}
	exec.Factory.Learn = func() bool { return ct.Learn }
	if ct.Notes != "" {
		exec.NotesFor = func(context.Context, store.Task) string { return ct.Notes }
		exec.SetupFor = func(string) string { return ct.Setup }
		exec.SecretsFor = func(string) map[string]string { return ct.Secrets }
	}
	if token != "" {
		// The server's tokens may last less than the task, so each use asks for a fresh one.
		fresh := func(ctx context.Context) string {
			fctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			if t, err := w.Client.GitHubToken(fctx, t.ID); err == nil && t != "" {
				return t
			}
			return token
		}
		exec.Factory.Token = func(string) string { return fresh(ctx) }
		exec.Publisher = func(ctx context.Context, source string) (factory.Publisher, error) {
			r, err := github.Upstream(ctx, source)
			if err != nil {
				return nil, err
			}
			return github.Publisher{Repo: r, Client: github.Client{Token: fresh(ctx)}}, nil
		}
	}
	if author != "" && w.Identity != nil {
		if id, ok := w.Identity(author); ok {
			exec.IdentityFor = func(string) (repo.Identity, bool) { return id, true }
		}
	}
	done := make(chan struct{})
	synced := make(chan struct{})
	go func() {
		defer close(synced)
		w.syncLogs(context.WithoutCancel(ctx), t.ID, done)
	}()
	_, err := exec.Run(ctx, t, nil)
	close(done)
	<-synced
	switch {
	case errors.Is(err, queue.ErrStopped):
		w.say(t.ID + " stopped")
	case err != nil:
		w.say(t.ID + " ended: " + err.Error())
	default:
		w.say(t.ID + " ended")
	}
}

// syncLogs sends the server the logs of a task's runs as they grow, whole lines at a time, until done, and then what
// is left of them.
func (w *Worker) syncLogs(ctx context.Context, id string, done <-chan struct{}) {
	sent := map[string]int64{}
	dir := filepath.Join(w.Exec.Factory.Data, "runs", id)
	every := w.LogEvery
	if every <= 0 {
		every = time.Second
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-done:
			w.sendLogs(ctx, id, dir, sent, true)
			return
		case <-tick.C:
			w.sendLogs(ctx, id, dir, sent, false)
		}
	}
}

func (w *Worker) sendLogs(ctx context.Context, id, dir string, sent map[string]int64, all bool) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	for _, f := range files {
		step := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		for range 2 {
			data, err := readFrom(f, sent[step])
			if err != nil || len(data) == 0 {
				break
			}
			if !all {
				i := bytes.LastIndexByte(data, '\n')
				if i < 0 {
					break
				}
				data = data[:i+1]
			}
			sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			size, err := w.Client.AppendLog(sctx, id, step, sent[step], data)
			cancel()
			if errors.Is(err, ErrOffset) {
				sent[step] = size
				continue
			}
			if err == nil {
				sent[step] = size
			}
			break
		}
	}
}

func readFrom(path string, offset int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(f, 4<<20))
}

func (w *Worker) wait() time.Duration {
	if w.Wait > 0 {
		return w.Wait
	}
	return 25 * time.Second
}

func (w *Worker) say(line string) {
	if w.Say != nil {
		w.Say(line)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80]) + "…"
	}
	return s
}

// session runs a turn of a session here: the agent answers in the session's worktree, its events go to the server as
// they come, and how it ended after; or, as the turn says, the session's branch is published or discarded.
func (w *Worker) session(ctx context.Context, ct ClaimedTurn) {
	f := w.Exec.Factory
	token := ct.GitHub
	f.Token = func(string) string { return token }
	if ct.Author != "" && w.Identity != nil {
		if id, ok := w.Identity(ct.Author); ok {
			f.Identity = id
		}
	}
	t := factory.SessionTurn{ID: ct.Session, Source: ct.Source, Base: ct.Base, Text: ct.Text, Resume: ct.Resume, Model: ct.Model, Effort: ct.Effort,
		Seq: ct.Message, Untrusted: ct.Untrusted, Setup: ct.Setup, Secrets: ct.Secrets}
	done := TurnDone{}
	switch ct.Action {
	case "discard":
		if err := f.DiscardSession(ctx, t); err != nil {
			done.Error = err.Error()
		}
	case "publish":
		r, err := github.Upstream(ctx, ct.Source)
		if err == nil {
			var opened github.Opened
			opened, err = f.PublishSession(ctx, t, ct.Title, ct.Body, github.Publisher{Repo: r, Client: github.Client{Token: token}})
			done.PR = opened.URL
		}
		if err != nil {
			done.Error = err.Error()
		}
	default:
		w.say("session " + ct.Session + ": " + firstLine(ct.Text))
		tctx, cancel := context.WithCancel(ctx)
		defer cancel()
		var stopped atomic.Bool
		go func() {
			tick := time.NewTicker(2 * time.Second)
			defer tick.Stop()
			for {
				select {
				case <-tctx.Done():
					return
				case <-tick.C:
					if w.Client.TurnStop(tctx, ct.Seq) {
						stopped.Store(true)
						cancel()
						return
					}
				}
			}
		}()
		var mu sync.Mutex
		var pending bytes.Buffer
		flush := func() {
			mu.Lock()
			lines := append([]byte(nil), pending.Bytes()...)
			pending.Reset()
			mu.Unlock()
			if len(lines) > 0 {
				sctx, scancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
				_ = w.Client.TurnEvents(sctx, ct.Seq, lines)
				scancel()
			}
		}
		stopFlush := make(chan struct{})
		flushed := make(chan struct{})
		go func() {
			defer close(flushed)
			tick := time.NewTicker(400 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-stopFlush:
					flush()
					return
				case <-tick.C:
					flush()
				}
			}
		}()
		var texts []string
		type used struct {
			Tool  string         `json:"tool"`
			Input map[string]any `json:"input,omitempty"`
		}
		var tools []used
		t.OnEvent = func(e agent.Event) {
			mu.Lock()
			pending.Write(e.Raw)
			pending.WriteByte('\n')
			mu.Unlock()
			if e.Type == "system" && e.Subtype == "init" {
				var init struct{ Model string }
				if json.Unmarshal(e.Raw, &init) == nil {
					done.Model = init.Model
				}
			}
			for _, p := range strange.Parts(e) {
				if p.Text != "" {
					texts = append(texts, p.Text)
				}
				if p.Tool != "" {
					tools = append(tools, used{p.Tool, p.Input})
				}
			}
		}
		t.Inbox = func() []string { return w.Client.TurnInbox(tctx, ct.Seq) }
		res, err := f.Session(tctx, t)
		close(stopFlush)
		<-flushed
		done.Session, done.Texts, done.Base, done.Branch = res.Agent.SessionID, texts, res.Base, res.Branch
		done.Tools, _ = json.Marshal(tools)
		done.State, _ = json.Marshal(map[string]any{"files": res.Changes, "commits": res.Log, "diffstat": res.DiffStat})
		done.Stopped = stopped.Load()
		if err != nil && !done.Stopped {
			done.Error = err.Error()
		}
	}
	if err := w.Client.TurnDone(ct.Seq, done); err != nil {
		w.say("telling the server how a session's turn ended: " + err.Error())
	}
}
