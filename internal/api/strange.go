package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/17tayyy/kamar/internal/repo"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

type conversationLine struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	Digest  string    `json:"digest,omitempty"`
	Title   string    `json:"title"`
	Model   string    `json:"model"`
	Effort  string    `json:"effort"`
	Project string    `json:"project,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Waiting int       `json:"waiting"`
	Busy    bool      `json:"busy"`
	Pinned  bool      `json:"pinned,omitempty"`
	Hidden  bool      `json:"archived,omitempty"`
	// A session's.
	Repo      string `json:"repo,omitempty"`
	Base      string `json:"base,omitempty"`
	Machine   string `json:"machine,omitempty"`
	Branch    string `json:"branch,omitempty"`
	PR        string `json:"pr,omitempty"`
	Untrusted bool   `json:"untrusted,omitempty"`
}

type messageView struct {
	Seq     int                `json:"seq"`
	Role    string             `json:"role"`
	Text    string             `json:"text"`
	At      time.Time          `json:"at"`
	Context []strange.Attached `json:"context,omitempty"`
	Tools   []part             `json:"tools,omitempty"`
	Model   string             `json:"model,omitempty"`
}

func messageOf(m store.Message) messageView {
	v := messageView{Seq: m.Seq, Role: m.Role, Text: m.Text, At: m.At, Model: m.Model}
	if len(m.Context) > 0 {
		_ = json.Unmarshal(m.Context, &v.Context)
	}
	var used []strange.Used
	if len(m.Tools) > 0 && json.Unmarshal(m.Tools, &used) == nil {
		for _, u := range used {
			v.Tools = append(v.Tools, toolPart(u.Tool, u.Input))
		}
	}
	return v
}

type proposalView struct {
	ID           string       `json:"id"`
	Conversation string       `json:"conversation"`
	Why          string       `json:"why"`
	State        string       `json:"state"`
	Items        []store.Item `json:"items"`
	Created      time.Time    `json:"created"`
	Decided      *time.Time   `json:"decided,omitempty"`
}

func proposalOf(p store.Proposal) proposalView {
	v := proposalView{ID: p.ID, Conversation: p.Conversation, Why: p.Why, State: string(p.State), Items: p.Items, Created: p.Created}
	if v.Items == nil {
		v.Items = []store.Item{}
	}
	if !p.Decided.IsZero() {
		v.Decided = &p.Decided
	}
	return v
}

func (s *Server) line(c store.Conversation, waiting []store.Proposal) conversationLine {
	l := conversationLine{ID: c.ID, Kind: c.Kind, Digest: c.Digest, Title: c.Title, Model: c.Model, Effort: c.Effort, Project: c.Project, Created: c.Created, Updated: c.Updated,
		Busy: s.isBusy(c.ID), Pinned: c.Pinned, Hidden: c.Hidden, Base: c.Base, Machine: c.Machine, Branch: c.Branch, PR: c.PR, Untrusted: c.Untrusted}
	if c.Source != "" {
		l.Repo = repo.Name(c.Source)
		if s.Tools != nil {
			l.Repo = s.Tools.RepoOf(context.Background(), c.Source)
		}
	}
	for _, p := range waiting {
		if p.Conversation == c.ID {
			l.Waiting++
		}
	}
	return l
}

func (s *Server) conversations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var convs []store.Conversation
	var err error
	if q.Get("limit") == "" && q.Get("pinned") == "" {
		convs, err = s.Store.Conversations(200)
	} else {
		limit, _ := strconv.Atoi(q.Get("limit"))
		cq := store.ConversationQuery{Limit: limit, Project: q.Get("project"), Words: q.Get("q"), Archived: q.Get("archived") == "1", Pinned: q.Get("pinned") == "1"}
		switch q.Get("kind") {
		case "session":
			cq.Kinds = []string{store.Session}
		case "chat":
			cq.Kinds = []string{store.Chat, store.Digest}
		}
		if at, id, ok := strings.Cut(q.Get("after"), ","); ok {
			cq.AfterUpdated, _ = time.Parse(time.RFC3339, at)
			cq.AfterID = id
		}
		convs, err = s.Store.ConversationPage(cq)
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	waiting, err := s.Store.Proposals("", true, 500)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []conversationLine{}
	for _, c := range convs {
		out = append(out, s.line(c, waiting))
	}
	reply(w, http.StatusOK, out)
}

func (s *Server) conversation(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetConversation(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	msgs, err := s.Store.Messages(c.ID, 1000)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	ps, err := s.Store.Proposals(c.ID, false, 200)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	slices.Reverse(ps)
	out := struct {
		conversationLine
		Messages  []messageView  `json:"messages"`
		Proposals []proposalView `json:"proposals"`
		Live      *liveTurn      `json:"live,omitempty"`
	}{conversationLine: s.line(c, ps), Messages: []messageView{}, Proposals: []proposalView{}, Live: s.liveOf(c.ID)}
	out.Waiting = 0
	for _, p := range ps {
		if p.State == store.Pending {
			out.Waiting++
		}
		out.Proposals = append(out.Proposals, proposalOf(p))
	}
	for _, m := range msgs {
		out.Messages = append(out.Messages, messageOf(m))
	}
	reply(w, http.StatusOK, out)
}

var (
	models  = []string{"", "fable", "opus", "sonnet", "haiku"}
	efforts = []string{"", "low", "medium", "high", "xhigh", "max"}
)

func checkModel(model, effort string) error {
	if !slices.Contains(models, model) {
		return fmt.Errorf("the model is one of %s, not %q", strings.Join(models[1:], ", "), model)
	}
	if !slices.Contains(efforts, effort) {
		return fmt.Errorf("the effort is one of %s, not %q", strings.Join(efforts[1:], ", "), effort)
	}
	return nil
}

func (s *Server) startConversation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text    string `json:"text"`
		Model   string `json:"model"`
		Effort  string `json:"effort"`
		Context []ref  `json:"context"`
		Project string `json:"project"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := checkModel(in.Model, in.Effort); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	attached, err := s.attach(r.Context(), in.Context)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Project != "" && len(s.Strange.Config.Get().ReposOf(in.Project)) == 0 {
		fail(w, http.StatusBadRequest, fmt.Errorf("kamar has no project named %q", in.Project))
		return
	}
	c, err := s.Strange.Start("", in.Project)
	if err == nil && (in.Model != "" || in.Effort != "") {
		err = s.Store.SetModel(c.ID, in.Model, in.Effort)
		c.Model, c.Effort = in.Model, in.Effort
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if text := strings.TrimSpace(in.Text); text != "" {
		s.turn(c.ID, func(ctx context.Context, on func(agent.Event)) error {
			_, err := s.Strange.SayWith(ctx, c.ID, text, attached, on)
			return err
		})
	}
	reply(w, http.StatusCreated, s.line(c, nil))
}

// settings chooses the model and effort a conversation goes on with.
func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Model  string `json:"model"`
		Effort string `json:"effort"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := checkModel(in.Model, in.Effort); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	c, err := s.Store.GetConversation(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	if err := s.Store.SetModel(c.ID, in.Model, in.Effort); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	c.Model, c.Effort = in.Model, in.Effort
	reply(w, http.StatusOK, s.line(c, nil))
}

func (s *Server) message(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text    string `json:"text"`
		Context []ref  `json:"context"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	c, err := s.Store.GetConversation(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		fail(w, http.StatusBadRequest, errors.New("say something"))
		return
	}
	if c.Kind == store.Session {
		steered, err := s.sayToSession(c, text)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		state := "answering"
		if steered {
			state = "told"
		}
		s.Hub.Publish(Event{Type: "changed"})
		reply(w, http.StatusAccepted, map[string]any{"conversation": c.ID, "state": state})
		return
	}
	attached, err := s.attach(r.Context(), in.Context)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !s.turn(c.ID, func(ctx context.Context, on func(agent.Event)) error {
		_, err := s.Strange.SayWith(ctx, c.ID, text, attached, on)
		return err
	}) {
		fail(w, http.StatusConflict, strange.ErrBusy)
		return
	}
	reply(w, http.StatusAccepted, map[string]any{"conversation": c.ID, "state": "answering"})
}

func (s *Server) digest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Ask     string `json:"ask"`
		Since   string `json:"since"`
		Project string `json:"project"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	now := time.Now()
	last, err := s.Store.LastDigest("")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	since := strange.Window(config.Digest{}, last, now)
	if in.Since != "" {
		if since, err = mcp.Since(in.Since, now); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	c, err := s.Strange.NewDigest("", in.Project)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.turn(c.ID, func(ctx context.Context, on func(agent.Event)) error {
		_, err := s.Strange.WriteDigest(ctx, c, in.Ask, since, on)
		return err
	})
	reply(w, http.StatusCreated, s.line(c, nil))
}

// arrange renames, pins, archives or deletes a conversation, as the user asks from its menu.
func (s *Server) arrange(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetConversation(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	var in struct {
		Title    *string `json:"title"`
		Pinned   *bool   `json:"pinned"`
		Archived *bool   `json:"archived"`
		Delete   bool    `json:"delete"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	switch {
	case in.Delete:
		if s.isBusy(c.ID) {
			fail(w, http.StatusConflict, errors.New("Strange is answering in this conversation: stop it first"))
			return
		}
		if c.Kind == store.Session {
			s.dropSession(r.Context(), c)
		}
		err = s.Store.DeleteConversation(c.ID)
	case in.Title != nil:
		title := strings.Join(strings.Fields(*in.Title), " ")
		if title == "" {
			fail(w, http.StatusBadRequest, errors.New("a conversation needs a title"))
			return
		}
		err = s.Store.SetTitle(c.ID, clip(title, 120))
	case in.Pinned != nil:
		err = s.Store.SetPinned(c.ID, *in.Pinned)
	case in.Archived != nil:
		err = s.Store.SetArchived(c.ID, *in.Archived)
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"id": c.ID})
}

// turn runs one of Strange's turns in a conversation in the background, publishing its steps as it goes; it does
// not start one when another runs there.
func (s *Server) turn(conversation string, run func(context.Context, func(agent.Event)) error) bool {
	return s.turnThen(conversation, run, nil)
}

// turnThen runs a turn as turn does, and then, once the conversation is free again, calls then.
func (s *Server) turnThen(conversation string, run func(context.Context, func(agent.Event)) error, then func()) bool {
	base := s.ctx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	s.mu.Lock()
	if s.busy == nil {
		s.busy = map[string]context.CancelFunc{}
	}
	if s.busy[conversation] != nil {
		s.mu.Unlock()
		cancel()
		return false
	}
	s.busy[conversation] = cancel
	if s.strangeLive == nil {
		s.strangeLive = map[string]*liveTurn{}
	}
	s.strangeLive[conversation] = &liveTurn{Since: time.Now().UTC(), Parts: []part{}}
	s.mu.Unlock()
	s.Hub.Publish(Event{Type: "turn", Data: map[string]any{"conversation": conversation, "state": "started"}})
	s.turns.Add(1)
	go func() {
		defer s.turns.Done()
		err := run(ctx, func(e agent.Event) {
			for _, p := range parts(e) {
				p.Conversation = conversation
				s.mu.Lock()
				if l := s.strangeLive[conversation]; l != nil {
					l.add(p)
				}
				s.mu.Unlock()
				s.Hub.Publish(Event{Type: "strange", Data: p})
			}
		})
		s.mu.Lock()
		delete(s.busy, conversation)
		delete(s.strangeLive, conversation)
		s.mu.Unlock()
		cancel()
		done := map[string]any{"conversation": conversation, "state": "done"}
		switch {
		case errors.Is(err, strange.ErrStopped):
			done["stopped"] = true
		case err != nil:
			done["error"] = err.Error()
		}
		s.Hub.Publish(Event{Type: "turn", Data: done})
		if then != nil {
			then()
		}
	}()
	return true
}

// liveTurn is a turn of Strange's under way, as far as it has gone: when it started and the steps and text so far,
// for an app that opens the conversation meanwhile.
type liveTurn struct {
	Since time.Time `json:"since"`
	Parts []part    `json:"parts"`
}

// add folds a step into the turn: a piece of text joins the text written so far, which its whole replaces.
func (l *liveTurn) add(p part) {
	p.Conversation = ""
	n := len(l.Parts)
	switch {
	case p.Kind == "delta" && n > 0 && l.Parts[n-1].Kind == "delta":
		l.Parts[n-1].Text += p.Text
	case p.Kind != "delta" && n > 0 && l.Parts[n-1].Kind == "delta":
		l.Parts[n-1] = p
	default:
		l.Parts = append(l.Parts, p)
	}
}

func (s *Server) liveOf(conversation string) *liveTurn {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.strangeLive[conversation]
	if l == nil {
		return nil
	}
	return &liveTurn{Since: l.Since, Parts: slices.Clone(l.Parts)}
}

func (s *Server) isBusy(conversation string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy[conversation] != nil
}

// stop stops Strange's turn in a conversation, if one runs.
func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cancel := s.busy[r.PathValue("id")]
	s.mu.Unlock()
	if cancel == nil {
		fail(w, http.StatusConflict, errors.New("Strange is not answering in this conversation"))
		return
	}
	cancel()
	reply(w, http.StatusAccepted, map[string]any{"state": "stopping"})
}

func (s *Server) proposals(w http.ResponseWriter, r *http.Request) {
	ps, err := s.Store.Proposals("", r.URL.Query().Get("all") == "", 100)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := []proposalView{}
	for _, p := range ps {
		out = append(out, proposalOf(p))
	}
	reply(w, http.StatusOK, out)
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keep  []int `json:"keep"`
		Start bool  `json:"start"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.Strange.Decide(r.Context(), r.PathValue("id"), in.Keep, in.Start)
	switch {
	case errors.Is(err, store.ErrDecided):
		fail(w, http.StatusConflict, err)
	case err != nil:
		fail(w, http.StatusBadRequest, err)
	default:
		s.Hub.Publish(Event{Type: "changed"})
		reply(w, http.StatusOK, proposalOf(p))
	}
}
