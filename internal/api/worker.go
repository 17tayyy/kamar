package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

// The user's computers run the tasks meant for them: each asks kamar for work, sends the logs of its agents as they
// grow, and says how each task ended, through these routes, as the paired device that is kamar there.

// machineName is what a computer may call itself.
var machineName = regexp.MustCompile(`^[\pL\pN][\pL\pN ._-]{0,39}$`)

// stepName is what a run of a task may be called in its logs, such as implement-1 or review-2.
var stepName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// machineQuiet is how long a computer may go without saying it still runs a task before kamar marks the task failed.
const machineQuiet = 2 * time.Minute

// Claimed is what a computer gets when it asks for work: the tasks it is to start, with who their commits are by
// when their project says, and the ones it runs that it is to stop.
type Claimed struct {
	Tasks []ClaimedTask `json:"tasks"`
	Stop  []string      `json:"stop"`
}

// ClaimedTask is a task a computer is to run, with the GitHub token for its repository, which the computer borrows to
// clone it, push its branch and open its pull request.
type ClaimedTask struct {
	Task   store.Task `json:"task"`
	Author string     `json:"author,omitempty"`
	GitHub string     `json:"github,omitempty"`
}

func (s *Server) claimWork(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	var in struct {
		Machine string   `json:"machine"`
		Slots   int      `json:"slots"`
		Running []string `json:"running"`
		Wait    int      `json:"wait"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !machineName.MatchString(in.Machine) {
		fail(w, http.StatusBadRequest, errors.New("name the computer with letters, digits, spaces, dots, dashes or underscores, up to 40"))
		return
	}
	in.Slots = min(max(in.Slots, 0), 32)
	if err := s.Store.SetMachine(d.ID, in.Machine, in.Slots); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if _, err := s.Store.Lapse(machineQuiet, "the computer running it stopped answering"); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	stop, err := s.Store.Renew(d.ID, in.Running)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := Claimed{Tasks: []ClaimedTask{}, Stop: stop}
	if out.Stop == nil {
		out.Stop = []string{}
	}
	free := in.Slots - (len(in.Running) - len(stop))
	deadline := time.Now().Add(time.Duration(min(max(in.Wait, 0), 25)) * time.Second)
	for {
		for free > 0 && !s.holding() {
			t, ok, err := s.Store.ClaimFor(in.Machine, d.ID)
			if err != nil {
				fail(w, http.StatusInternalServerError, err)
				return
			}
			if !ok {
				break
			}
			ct := ClaimedTask{Task: t, GitHub: s.tokenFor(r.Context(), t.Source)}
			if s.Config != nil {
				c := s.Config.Get()
				ct.Author = c.ProjectNamed(c.ProjectOf(t.Source)).Author
			}
			out.Tasks = append(out.Tasks, ct)
			free--
		}
		if len(out.Tasks) > 0 || len(out.Stop) > 0 || !time.Now().Before(deadline) {
			break
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(time.Second):
		}
	}
	if len(out.Tasks) > 0 {
		s.Hub.Publish(Event{Type: "changed"})
	}
	reply(w, http.StatusOK, out)
}

// holding says whether no task may start now: the queue is paused, or the Claude plan nears its limits.
func (s *Server) holding() bool {
	if p, _, err := s.Store.Paused(); err == nil && p {
		return true
	}
	return s.Holding != nil && s.Holding()
}

// workTask is the task of the request's path, when the device that asks runs it.
func (s *Server) workTask(w http.ResponseWriter, r *http.Request) (store.Task, bool) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	t, err := s.Store.Get(r.PathValue("id"))
	if err != nil || t.ID != r.PathValue("id") {
		fail(w, http.StatusNotFound, fmt.Errorf("no task %s", r.PathValue("id")))
		return t, false
	}
	if t.Worker != d.ID {
		fail(w, http.StatusForbidden, fmt.Errorf("task %s runs elsewhere", t.ID))
		return t, false
	}
	return t, true
}

// appendLog adds to the log of one of a running task's runs what its agent wrote since offset, and shows it live.
func (s *Server) appendLog(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/x-ndjson" {
		fail(w, http.StatusUnsupportedMediaType, errors.New("send the log as application/x-ndjson"))
		return
	}
	step := r.URL.Query().Get("step")
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if !stepName.MatchString(step) || err != nil || offset < 0 {
		fail(w, http.StatusBadRequest, errors.New("say which run with step, and from where with offset"))
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	path := filepath.Join(s.Data, "runs", t.ID, step+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if info.Size() != offset {
		reply(w, http.StatusConflict, map[string]any{"error": "the log is at another offset", "size": info.Size()})
		return
	}
	if _, err := f.WriteAt(data, offset); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var head struct {
			Type    string `json:"type"`
			Subtype string `json:"subtype"`
		}
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) > 0 && json.Unmarshal(line, &head) == nil {
			s.Agent(t.ID, agent.Event{Type: head.Type, Subtype: head.Subtype, Raw: append(json.RawMessage(nil), line...)})
		}
	}
	reply(w, http.StatusOK, map[string]any{"size": offset + int64(len(data))})
}

func (s *Server) workUsage(w http.ResponseWriter, r *http.Request) {
	var u agent.Usage
	if err := read(r, &u); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Store.SetUsage(u); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{})
}

var endings = map[store.State]bool{store.Done: true, store.NotDone: true, store.NeedsHuman: true, store.Failed: true, store.Cancelled: true}

func (s *Server) finishWork(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	var in struct {
		State   store.State     `json:"state"`
		Report  json.RawMessage `json:"report"`
		Failure string          `json:"failure"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	if err := dec.Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("the request's JSON: %v", err))
		return
	}
	if !endings[in.State] {
		fail(w, http.StatusBadRequest, fmt.Errorf("%q is not how a task ends", in.State))
		return
	}
	first := t.State == store.Running
	if err := s.Store.Finish(t.ID, in.State, in.Report, clip(in.Failure, 4000)); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	if first && s.OnFinish != nil {
		s.turns.Add(1)
		go func() {
			defer s.turns.Done()
			s.OnFinish(s.ctx, t.ID)
		}()
	}
	reply(w, http.StatusOK, map[string]any{})
}

func (s *Server) workPR(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	var in struct {
		Number int    `json:"number"`
		URL    string `json:"url"`
	}
	if err := read(r, &in); err != nil || in.Number <= 0 {
		fail(w, http.StatusBadRequest, errors.New("say the pull request's number and address"))
		return
	}
	if err := s.Store.SetPR(t.ID, in.Number, clip(in.URL, 300)); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{})
}

func (s *Server) workStop(w http.ResponseWriter, r *http.Request) {
	t, ok := s.workTask(w, r)
	if !ok {
		return
	}
	asked, err := s.Store.StopAsked(t.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"stop": asked})
}

type machineView struct {
	Name    string     `json:"name"`
	Slots   int        `json:"slots"`
	Online  bool       `json:"online"`
	Seen    *time.Time `json:"seen,omitempty"`
	Running int        `json:"running"`
	Waiting int        `json:"waiting"`
	This    bool       `json:"this,omitempty"`
}

// machines lists the user's computers that run tasks: whether each is on, and how many tasks it runs and has waiting.
func (s *Server) machines(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	ms, err := s.Store.Machines()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	tasks, err := s.Store.List(500)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []machineView{}
	now := time.Now()
	for _, m := range ms {
		v := machineView{Name: m.Name, Slots: m.Slots, Online: m.Online(now), This: m.Device == d.ID}
		if !m.Seen.IsZero() {
			seen := m.Seen
			v.Seen = &seen
		}
		for _, t := range tasks {
			if t.Machine != m.Name {
				continue
			}
			switch t.State {
			case store.Running:
				v.Running++
			case store.Queued:
				v.Waiting++
			}
		}
		out = append(out, v)
	}
	reply(w, http.StatusOK, out)
}

// connectMachine pairs kamar on the computer of the device that asks, such as the desktop app, so that the computer
// runs tasks without anyone pairing it at a terminal: the device that asks is paired already, and may do all the
// computer's kamar will. It replaces the token of a computer of that name it paired before.
func (s *Server) connectMachine(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if !machineName.MatchString(in.Name) {
		fail(w, http.StatusBadRequest, errors.New("name the computer with letters, digits, spaces, dots, dashes or underscores, up to 40"))
		return
	}
	worker, token, err := s.Store.PairWorker(in.Name + " (worker)")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if ms, err := s.Store.Machines(); err == nil {
		for _, m := range ms {
			if strings.EqualFold(m.Name, in.Name) && m.Device != worker.ID {
				_ = s.Store.RemoveDevice(m.Device)
			}
		}
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"token": token, "device": worker.ID})
}

// tokenFor is the GitHub token for the repository at source: its owner's, when kamar keeps one, or kamar's own.
func (s *Server) tokenFor(ctx context.Context, source string) string {
	r, err := github.Upstream(ctx, source)
	if err != nil {
		return s.githubToken()
	}
	if t := s.readKey("github:" + strings.ToLower(r.Owner)); t != "" {
		return t
	}
	return s.githubToken()
}
