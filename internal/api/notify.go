package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/push"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// happening is something to tell the user about: a task that finished, work Strange proposes, a digest, or one of
// Strange's answers. Key names it, so that it is told once; URL is where the app shows it.
type happening struct {
	Kind    string
	Key     string
	URL     string
	Repo    string
	Subject string
	Detail  string
	Count   int
}

// Kinds of happening.
const (
	hPull       = "pull"
	hDone       = "done"
	hNeedsHuman = "needs_human"
	hFailed     = "failed"
	hWaiting    = "waiting"
	hProposal   = "proposal"
	hAsk        = "ask"
	hDigest     = "digest"
	hReply      = "reply"
	hTest       = "test"
)

// group is the kind of notification a happening is, as the user turns them on and off.
func (h happening) group() string {
	switch h.Kind {
	case hProposal, hAsk:
		return config.NotifyProposals
	case hDigest:
		return config.NotifyDigests
	case hReply:
		return config.NotifyReplies
	case hTest:
		return ""
	}
	return config.NotifyTasks
}

func (h happening) urgent() bool {
	return h.Kind == hNeedsHuman || h.Kind == hWaiting || h.Kind == hProposal || h.Kind == hAsk
}

// notice is a happening as a device shows it, in its language. Looking says whether the user is looking at kamar
// on some device, when the others keep quiet.
type notice struct {
	Kind    string `json:"kind"`
	Tag     string `json:"tag"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Looking bool   `json:"looking,omitempty"`
}

var noticeTitles = map[string]map[string]string{
	"en": {
		hPull: "Pull request ready · %s", hDone: "Task done · %s", hNeedsHuman: "Needs you · %s", hFailed: "Did not work out · %s",
		hWaiting:  "A task asks you · %s",
		hProposal: "Strange proposes a task", hProposal + "s": "Strange proposes %d tasks", hAsk: "Strange asks for your go-ahead",
		hDigest: "Digest · %s", hReply: "Strange · %s", hReply + "0": "Strange answered",
		hTest: "Kamar will notify you here", hTest + "body": "This is how tasks, proposals and digests will reach you.",
	},
	"es": {
		hPull: "PR listo · %s", hDone: "Trabajo hecho · %s", hNeedsHuman: "Necesita que lo mires · %s", hFailed: "No ha salido · %s",
		hWaiting:  "Un trabajo te pregunta · %s",
		hProposal: "Strange propone un trabajo", hProposal + "s": "Strange propone %d trabajos", hAsk: "Strange te pide el visto bueno",
		hDigest: "Resumen · %s", hReply: "Strange · %s", hReply + "0": "Strange ha contestado",
		hTest: "Kamar te avisará aquí", hTest + "body": "Así te llegarán los trabajos, las propuestas y los resúmenes.",
	},
}

// langOf is the language of the notices for a device that reads lang, such as es-ES or español.
func langOf(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if strings.HasPrefix(l, "es") || strings.HasPrefix(l, "spa") {
		return "es"
	}
	return "en"
}

func (h happening) notice(lang string) notice {
	t := noticeTitles[langOf(lang)]
	n := notice{Kind: h.group(), Tag: h.Key, URL: h.URL, Body: h.Detail}
	switch h.Kind {
	case hPull, hDone, hNeedsHuman, hFailed, hWaiting:
		n.Title, n.Body = fmt.Sprintf(t[h.Kind], h.Repo), h.Subject
	case hProposal:
		n.Title = t[hProposal]
		if h.Count > 1 {
			n.Title = fmt.Sprintf(t[hProposal+"s"], h.Count)
		}
	case hDigest:
		n.Title = fmt.Sprintf(t[hDigest], h.Subject)
	case hReply:
		n.Title = t[hReply+"0"]
		if h.Subject != "" {
			n.Title = fmt.Sprintf(t[hReply], h.Subject)
		}
	case hTest:
		n.Title, n.Body = t[hTest], t[hTest+"body"]
	default:
		n.Title = t[h.Kind]
	}
	return n
}

// news keeps what kamar already told the user about since it started, so that each thing is told once.
type news struct {
	mu      sync.Mutex
	started time.Time
	told    map[string]time.Time
	looking map[string]time.Time
}

// newsWindow is how far back kamar looks for news each time: long enough for a task's pull request to open after it
// finished.
const newsWindow = 3 * time.Minute

// lookForNews tells the user what happened since it last looked, or since kamar started.
func (s *Server) lookForNews(ctx context.Context) {
	s.news.mu.Lock()
	if s.news.started.IsZero() {
		s.news.started = time.Now().Add(-2 * time.Second)
	}
	now := time.Now()
	since := now.Add(-newsWindow)
	if since.Before(s.news.started) {
		since = s.news.started
	}
	s.news.mu.Unlock()

	var found []happening
	tasks, err := s.Store.FinishedSince(since)
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, t := range tasks {
		if h, ok := taskNews(t, now); ok {
			found = append(found, h)
		}
	}
	proposed := map[string]time.Time{}
	props, err := s.Store.ProposedSince(since)
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, p := range props {
		if p.State != store.Pending {
			continue
		}
		proposed[p.Conversation] = p.Created
		found = append(found, proposalNews(p))
	}
	said, err := s.Store.SaidSince(store.Strange, since)
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	// Of each conversation, only Strange's last answer is news, and not the one that comes with a proposal, which
	// the proposal tells.
	last, withProposal := map[string]int{}, map[string]int{}
	for _, x := range said {
		id := x.Conversation.ID
		last[id] = x.Message.Seq
		if at, ok := proposed[id]; ok && !x.Message.At.Before(at) {
			if _, seen := withProposal[id]; !seen {
				withProposal[id] = x.Message.Seq
			}
		}
	}
	for _, x := range said {
		id := x.Conversation.ID
		if last[id] != x.Message.Seq {
			continue
		}
		if seq, ok := withProposal[id]; ok && seq == x.Message.Seq {
			continue
		}
		found = append(found, saidNews(x))
	}

	s.news.mu.Lock()
	if s.news.told == nil {
		s.news.told = map[string]time.Time{}
	}
	var fresh []happening
	for _, h := range found {
		if _, ok := s.news.told[h.Key]; !ok {
			s.news.told[h.Key] = now
			fresh = append(fresh, h)
		}
	}
	for k, at := range s.news.told {
		if now.Sub(at) > 2*newsWindow {
			delete(s.news.told, k)
		}
	}
	s.news.mu.Unlock()
	for _, h := range fresh {
		s.tell(ctx, h)
	}
}

// taskNews is what to tell about a task that finished, if anything: not a task the user stopped, nor one whose pull
// request is about to open. A task that asks the user something is told with its question.
func taskNews(t store.Task, now time.Time) (happening, bool) {
	h := happening{Key: "task:" + t.ID + "@" + t.Finished.UTC().Format(time.RFC3339), URL: "/tasks/" + t.ID, Repo: repo.Name(t.Source),
		Subject: firstLine(t.Text, 120)}
	switch t.State {
	case store.Waiting:
		h.Kind = hWaiting
		var r factory.Report
		if json.Unmarshal(t.Report, &r) == nil && r.Question != "" {
			h.Subject = firstLine(r.Question, 160)
		}
	case store.Done, store.NeedsHuman:
		if t.WantsPR && t.PRURL == "" && !strings.Contains(t.Error, "publishing:") && now.Sub(t.Finished) < 2*time.Minute {
			return h, false
		}
		h.Kind = hDone
		if t.State == store.NeedsHuman {
			h.Kind = hNeedsHuman
		} else if t.PRURL != "" {
			h.Kind = hPull
		}
		if p := pullPath(t.PRURL); p != "" {
			h.URL = p
		}
	case store.Failed, store.NotDone:
		h.Kind = hFailed
	default:
		return h, false
	}
	return h, true
}

// pullPath is where the app shows a pull request on GitHub, empty when url is not one.
func pullPath(u string) string {
	p, err := url.Parse(u)
	if err != nil || p.Host != "github.com" {
		return ""
	}
	parts := strings.Split(strings.Trim(p.Path, "/"), "/")
	if len(parts) != 4 || parts[2] != "pull" {
		return ""
	}
	return "/pulls/" + parts[0] + "/" + parts[1] + "/" + parts[3]
}

func proposalNews(p store.Proposal) happening {
	h := happening{Kind: hProposal, Key: "proposal:" + p.ID, URL: "/strange/" + p.Conversation, Detail: plain(p.Why, 160)}
	if p.Conversation == "" {
		h.URL = "/"
	}
	for _, it := range p.Items {
		if it.Kind != store.ItemTask {
			h.Kind = hAsk
		}
	}
	h.Count = len(p.Items)
	if h.Detail == "" && len(p.Items) > 0 {
		h.Detail = firstLine(p.Items[0].Task, 160)
	}
	return h
}

func saidNews(x store.Said) happening {
	c := x.Conversation
	h := happening{Kind: hReply, Key: fmt.Sprintf("said:%s:%d", c.ID, x.Message.Seq), URL: "/strange/" + c.ID,
		Subject: clip(c.Title, 60), Detail: plain(x.Message.Text, 160)}
	if c.Kind == store.Digest {
		h.Kind = hDigest
		if h.Subject == "" {
			h.Subject = c.Digest
		}
	}
	return h
}

// tell lets the user know: on every app that is open, and, unless they are looking at kamar somewhere, on the
// devices that take notifications.
func (s *Server) tell(ctx context.Context, h happening) {
	var want config.Notify
	if s.Config != nil {
		want = s.Config.Get().Notify
	}
	if !want.Wants(h.group()) {
		return
	}
	looking := s.someoneLooking()
	s.Hub.Publish(Event{Type: "notify", Data: told{h, looking}})
	if looking || s.PushKeys == nil {
		return
	}
	subs, err := s.Store.Subscriptions("")
	if err != nil {
		log.Printf("notifications: %v", err)
		return
	}
	s.send(ctx, subs, h, want.Contact)
}

// told is a happening on its way to the apps, which each show it in their own language.
type told struct {
	h       happening
	looking bool
}

// send sends a notification to each subscription, and keeps how it went: it forgets the ones the push service no
// longer has. It returns what went wrong with each that failed.
func (s *Server) send(ctx context.Context, subs []store.Subscription, h happening, contact string) []string {
	sender := &push.Sender{Keys: s.PushKeys, Contact: contact, Client: s.PushClient}
	var mu sync.Mutex
	var failed []string
	var wg sync.WaitGroup
	for _, sub := range subs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			payload, _ := jsonBytes(h.notice(sub.Lang))
			m := push.Message{Payload: payload, TTL: 24 * time.Hour, Urgency: "normal"}
			if h.urgent() {
				m.Urgency = "high"
			}
			sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			defer cancel()
			err := sender.Send(sctx, push.Subscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}, m)
			switch {
			case errors.Is(err, push.ErrGone):
				_ = s.Store.Unsubscribe(sub.Endpoint, "")
			case err != nil:
				log.Printf("notifications: %v", err)
				_ = s.Store.Sent(sub.Endpoint, err.Error())
			default:
				_ = s.Store.Sent(sub.Endpoint, "")
			}
			if err != nil {
				mu.Lock()
				failed = append(failed, err.Error())
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return failed
}

// lookingFor is how long a device counts as showing kamar after it last said so; open apps say so every 20 seconds.
const lookingFor = 45 * time.Second

func (s *Server) someoneLooking() bool {
	s.news.mu.Lock()
	defer s.news.mu.Unlock()
	for id, at := range s.news.looking {
		if time.Since(at) < lookingFor {
			return true
		}
		delete(s.news.looking, id)
	}
	return false
}

// presence keeps whether the device shows kamar to the user right now.
func (s *Server) presence(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Visible bool `json:"visible"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	d := r.Context().Value(deviceKey{}).(store.Device)
	s.news.mu.Lock()
	if s.news.looking == nil {
		s.news.looking = map[string]time.Time{}
	}
	if in.Visible {
		s.news.looking[d.ID] = time.Now()
	} else {
		delete(s.news.looking, d.ID)
	}
	s.news.mu.Unlock()
	reply(w, http.StatusOK, map[string]any{"visible": in.Visible})
}

type subscriptionView struct {
	Endpoint string     `json:"endpoint"`
	Service  string     `json:"service"`
	Created  time.Time  `json:"created"`
	Sent     *time.Time `json:"sent,omitempty"`
	Error    string     `json:"error,omitempty"`
}

// pushState says what the device needs to take notifications: the server's key, and the subscriptions it has.
func (s *Server) pushState(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(deviceKey{}).(store.Device)
	out := map[string]any{"ready": s.PushKeys != nil, "subscriptions": []subscriptionView{}}
	if s.PushKeys == nil {
		reply(w, http.StatusOK, out)
		return
	}
	out["key"] = s.PushKeys.Public()
	subs, err := s.Store.Subscriptions(d.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	views := make([]subscriptionView, 0, len(subs))
	for _, sub := range subs {
		v := subscriptionView{Endpoint: sub.Endpoint, Created: sub.Created, Error: sub.Error}
		if u, err := url.Parse(sub.Endpoint); err == nil {
			v.Service = u.Host
		}
		if !sub.Sent.IsZero() {
			at := sub.Sent
			v.Sent = &at
		}
		views = append(views, v)
	}
	out["subscriptions"] = views
	reply(w, http.StatusOK, out)
}

func (s *Server) subscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		Lang string `json:"lang"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if s.PushKeys == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("this kamar cannot send notifications: it has no keys to sign them"))
		return
	}
	u, err := url.Parse(in.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(in.Endpoint) > 2048 || in.Keys.P256dh == "" || in.Keys.Auth == "" {
		fail(w, http.StatusBadRequest, errors.New("give the subscription as the browser gives it: an https endpoint and its keys"))
		return
	}
	d := r.Context().Value(deviceKey{}).(store.Device)
	sub := store.Subscription{Endpoint: in.Endpoint, Device: d.ID, P256dh: in.Keys.P256dh, Auth: in.Keys.Auth, Lang: clip(in.Lang, 20)}
	if err := s.Store.Subscribe(sub); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusCreated, map[string]any{"subscribed": true})
}

func (s *Server) unsubscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	d := r.Context().Value(deviceKey{}).(store.Device)
	if err := s.Store.Unsubscribe(in.Endpoint, d.ID); err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"subscribed": false})
}

// testPush sends a notification to the device that asks, and says how it went.
func (s *Server) testPush(w http.ResponseWriter, r *http.Request) {
	if s.PushKeys == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("this kamar cannot send notifications: it has no keys to sign them"))
		return
	}
	d := r.Context().Value(deviceKey{}).(store.Device)
	subs, err := s.Store.Subscriptions(d.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if len(subs) == 0 {
		fail(w, http.StatusConflict, errors.New("this device takes no notifications yet: turn them on first"))
		return
	}
	var contact string
	if s.Config != nil {
		contact = s.Config.Get().Notify.Contact
	}
	failed := s.send(r.Context(), subs, happening{Kind: hTest, Key: "test", URL: "/settings"}, contact)
	if len(failed) == len(subs) {
		fail(w, http.StatusBadGateway, errors.New(failed[0]))
		return
	}
	reply(w, http.StatusOK, map[string]any{"sent": len(subs) - len(failed), "failed": failed})
}

var (
	mdLink  = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	mdMarks = regexp.MustCompile("(?m)^\\s{0,3}(#{1,6}\\s+|[-*+]\\s+|>\\s?|\\d+\\.\\s+)|[*_`~]+")
	spaces  = regexp.MustCompile(`\s+`)
)

// plain is text written in Markdown as a notification shows it: without its marks, on one line, at most n
// characters long.
func plain(text string, n int) string {
	text = mdLink.ReplaceAllString(text, "$1")
	text = mdMarks.ReplaceAllString(text, "")
	return clip(strings.TrimSpace(spaces.ReplaceAllString(text, " ")), n)
}

func firstLine(text string, n int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return clip(strings.TrimSpace(line), n)
}
