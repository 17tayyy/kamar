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
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

// happening is something to tell the user about: a task that finished, work Strange proposes, the day's summary, or
// one of Strange's answers. Key names it, so that it is told once; URL is where the app shows it.
type happening struct {
	Kind string
	Key  string
	URL  string
	// Repo is the short name of the repository it is about, or the title of a conversation that asks something.
	Repo    string
	Subject string
	Detail  string
	// Recommended is, for a task that asks with a decision, the label of the option its agent recommends.
	Recommended string
	Count       int
	// Waits and Lines are, in a summary, how many things wait for the user and the pull requests that merged alone.
	Waits int
	Lines []string
	// Guard and Outcome are, for a guard that went off, its kind and what it did; Cause, for an errors guard, what set
	// it off.
	Guard   string
	Outcome string
	Cause   string
	// release is, in a notice of a repository's next release, the release in short; Subject says why it tells.
	release *releaseNotice
	// Task and Pull are the id of the task it is about and its pull request, for the channels outside the apps.
	Task string
	Pull string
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
	hTest       = "test"
	hSummary    = "summary"
	// hChatAsk and hChatPermission are a conversation with Claude Code that waits for the user: for an answer to its
	// question, or for a permission.
	hChatAsk        = "chat_ask"
	hChatPermission = "chat_permission"
	// hDemoted is an automatic task of the backlog that went back to manual, as a task it went after ended without
	// getting in.
	hDemoted = "demoted"
	// hScheduled is a task a scheduled task made that waits for the user's OK to start.
	hScheduled = "scheduled"
	// hGuard is a guard that went off; guardAsk is its outcome when the task it made waits for the user's OK.
	hGuard   = "guard"
	guardAsk = "ask"
	// hRelease is what the next release of a repository carries, told on its own.
	hRelease = "release"
)

// group is the kind of notification a happening is, as the user turns them on and off.
func (h happening) group() string {
	switch h.Kind {
	case hProposal, hAsk:
		return config.NotifyProposals
	case hChatAsk, hChatPermission:
		return config.NotifyChats
	case hRelease:
		return config.NotifyReleases
	case hTest, hSummary:
		return ""
	case hGuard:
		return config.NotifyGuards
	}
	return config.NotifyTasks
}

func (h happening) urgent() bool {
	switch h.Kind {
	case hNeedsHuman, hWaiting, hProposal, hAsk, hChatAsk, hChatPermission, hScheduled:
		return true
	case hGuard:
		return h.Outcome == store.GuardTask || h.Outcome == store.GuardBilling || h.Outcome == guardAsk
	case hRelease:
		return h.Subject == releaseHigh
	}
	return false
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
		hWaiting: "A task asks you · %s", hWaiting + "rec": "Recommended: %s",
		hProposal: "Strange proposes a task", hProposal + "s": "Strange proposes %d tasks", hAsk: "Strange asks for your go-ahead",
		hTest: "Kamar will notify you here", hTest + "body": "This is how tasks and proposals will reach you.",
		hSummary + "merged": "%d changes merged on their own", hSummary + "merged1": "1 change merged on its own",
		hSummary + "waits": "%d things wait for you in the Inbox", hSummary + "waits1": "1 thing waits for you in the Inbox",
		hSummary + "more": "and %d more",
		hChatPermission:   "Claude asks your permission · %s", hChatPermission + "untitled": "Claude asks your permission",
		hDemoted: "Back to manual · %s", hDemoted + "body": "%s, which it goes after, ended %s: it waits for you to start it",
		hScheduled: "Start it? · %s", hScheduled + "body": "%s made it, and it waits for your OK in the Inbox",
		hGuard + ":ci": "Main is red · %s", hGuard + ":ci:flaky": "Flaky CI · %s", hGuard + ":ci:billing": "GitHub did not start the CI · %s",
		hGuard + ":errors": "New error · %s", hGuard + ":stale_pulls": "Pull request without activity · %s",
		hGuard + ":flaky": "Green when run again", hGuard + ":task": "Kamar made the task to fix it", hGuard + ":ask": "Its task waits for your OK in the Inbox",
		hGuard + ":capped": "No task: it made as many as it makes a day", hGuard + ":by": "by %s",
		hGuard + ":errors:regression": "An error came back · %s", hGuard + ":errors:burst": "An error bursts · %s",
		hGuard + ":waiting": "It waits for the cap: kamar investigates it once the cap allows",
		hGuard + ":added":   "Added to the investigation of its incident",
		"task":              "task %s",
	},
	"es": {
		hPull: "PR listo · %s", hDone: "Trabajo hecho · %s", hNeedsHuman: "Necesita que lo mires · %s", hFailed: "No ha salido · %s",
		hWaiting: "Un trabajo te pregunta · %s", hWaiting + "rec": "Recomendada: %s",
		hProposal: "Strange propone un trabajo", hProposal + "s": "Strange propone %d trabajos", hAsk: "Strange te pide el visto bueno",
		hTest: "Kamar te avisará aquí", hTest + "body": "Así te llegarán los trabajos y las propuestas.",
		hSummary + "merged": "Entraron solos %d cambios", hSummary + "merged1": "Entró solo 1 cambio",
		hSummary + "waits": "Te esperan %d cosas en la Bandeja", hSummary + "waits1": "Te espera 1 cosa en la Bandeja",
		hSummary + "more": "y %d más",
		hChatPermission:   "Claude te pide permiso · %s", hChatPermission + "untitled": "Claude te pide permiso",
		hDemoted: "Vuelve a manual · %s", hDemoted + "body": "%s, que iba antes, acabó %s: espera a que lo arranques",
		hScheduled: "¿La arranco? · %s", hScheduled + "body": "La ha creado %s y espera tu OK en la Bandeja",
		hGuard + ":ci": "CI de main en rojo · %s", hGuard + ":ci:flaky": "CI inestable · %s", hGuard + ":ci:billing": "GitHub no arrancó el CI · %s",
		hGuard + ":errors": "Error nuevo · %s", hGuard + ":stale_pulls": "PR sin actividad · %s",
		hGuard + ":flaky": "Verde al relanzar", hGuard + ":task": "Kamar ha creado la tarea que lo arregla", hGuard + ":ask": "Su tarea espera tu OK en la Bandeja",
		hGuard + ":capped": "Sin tarea: ya creó las de hoy", hGuard + ":by": "de %s",
		hGuard + ":errors:regression": "Ha vuelto un error · %s", hGuard + ":errors:burst": "Se ha disparado un error · %s",
		hGuard + ":waiting": "Espera al tope: kamar lo investiga cuando el tope lo permita",
		hGuard + ":added":   "Añadido a la investigación de su incidente",
		"task":              "trabajo %s",
	},
}

// endedAs is how a task ended, as a notice says it in lang.
func endedAs(lang string, state string) string {
	es := map[string]string{"cancelled": "cancelada", "failed": "con fallo", "not_done": "sin hacer", "": "borrada"}
	en := map[string]string{"cancelled": "cancelled", "failed": "failed", "not_done": "not done", "": "removed"}
	words := en
	if lang == "es" {
		words = es
	}
	if w, ok := words[state]; ok {
		return w
	}
	return strings.ReplaceAll(state, "_", " ")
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
	case hWaiting:
		n.Title, n.Body = fmt.Sprintf(t[h.Kind], h.Repo), h.Subject
		if h.Recommended != "" {
			n.Title, n.Body = h.Subject, fmt.Sprintf(t[hWaiting+"rec"], h.Recommended)
		}
	case hChatAsk:
		n.Title, n.Body = h.Subject, h.Repo
		if h.Recommended != "" {
			n.Body = fmt.Sprintf(t[hWaiting+"rec"], h.Recommended)
		}
	case hChatPermission:
		n.Title = t[hChatPermission+"untitled"]
		if h.Repo != "" {
			n.Title = fmt.Sprintf(t[hChatPermission], h.Repo)
		}
		n.Body = h.Subject
	case hDemoted:
		n.Title, n.Body = fmt.Sprintf(t[h.Kind], h.Subject), fmt.Sprintf(t[hDemoted+"body"], h.Detail, endedAs(langOf(lang), h.Recommended))
	case hScheduled:
		n.Title, n.Body = fmt.Sprintf(t[h.Kind], h.Subject), fmt.Sprintf(t[hScheduled+"body"], h.Detail)
	case hGuard:
		n.Title, n.Body = h.guardNotice(t)
	case hPull, hDone, hNeedsHuman, hFailed:
		n.Title, n.Body = fmt.Sprintf(t[h.Kind], h.Repo), h.Subject
	case hProposal:
		n.Title = t[hProposal]
		if h.Count > 1 {
			n.Title = fmt.Sprintf(t[hProposal+"s"], h.Count)
		}
	case hTest:
		n.Title, n.Body = t[hTest], t[hTest+"body"]
	case hSummary:
		n.Title, n.Body = h.summaryNotice(t)
	case hRelease:
		if h.release != nil {
			n.Title, n.Body = h.release.text(langOf(lang), h.Subject)
		}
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
	// out are the webhooks still on their way.
	out sync.WaitGroup
}

// newsWindow is how far back kamar looks for news each time: long enough for a task's pull request to open after it
// finished.
const newsWindow = 3 * time.Minute

// lookForNews tells the user what happened since it last looked, or since kamar started, and says whether a task it left
// untold may still go on by itself: nothing in the store changes once kamar knows, so whoever looks has to look again.
func (s *Server) lookForNews(ctx context.Context) (unsettled bool) {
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
		if s.Unsettled(t) {
			unsettled = true
			continue
		}
		if h, ok := taskNews(t, now); ok {
			found = append(found, h)
		}
	}
	demoted, err := s.Store.DemotedSince(since)
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, t := range demoted {
		// Recommended carries how the task it went after ended, which the notice says in the device's language.
		found = append(found, happening{Kind: hDemoted, Key: "demoted:" + t.ID + "@" + t.Demoted.At.UTC().Format(time.RFC3339), URL: "/tasks/" + t.ID, Task: t.ID,
			Repo: repo.Name(t.Source), Subject: firstLine(t.Text, 120), Detail: t.Demoted.After, Recommended: string(t.Demoted.State)})
	}
	asking, err := s.Store.Asking()
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, t := range asking {
		if t.Created.Before(since.Truncate(time.Second)) {
			continue
		}
		if t.Guard != "" {
			// The guard that made it tells of it.
			continue
		}
		name := t.Schedule
		if sc, err := s.Store.GetSchedule(t.Schedule); err == nil {
			name = sc.Name
		}
		found = append(found, happening{Kind: hScheduled, Key: "scheduled:" + t.ID, URL: "/?view=waits", Task: t.ID,
			Repo: repo.Name(t.Source), Subject: firstLine(t.Text, 120), Detail: name})
	}
	fired, err := s.Store.GuardRunsSince(since)
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, r := range fired {
		if h, ok := s.guardNews(r); ok {
			found = append(found, h)
		}
	}
	props, err := s.Store.ProposedSince(since)
	if err != nil {
		log.Printf("notifications: %v", err)
	}
	for _, p := range props {
		if p.State == store.Pending && s.waitsForUser(p) {
			found = append(found, proposalNews(p))
		}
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
	// Waking a conversation may start its agent, which the notifications do not wait for.
	for _, h := range fresh {
		s.wakeChats(ctx, h)
	}
	return unsettled
}

// taskNews is what to tell about a task that finished, if anything: not a task the user stopped, nor one whose pull
// request is about to open. A task that asks the user something is told with its question.
func taskNews(t store.Task, now time.Time) (happening, bool) {
	h := happening{Key: "task:" + t.ID + "@" + t.Finished.UTC().Format(time.RFC3339), URL: "/tasks/" + t.ID, Repo: repo.Name(t.Source),
		Subject: firstLine(t.Text, 120), Task: t.ID, Pull: t.PRURL}
	switch t.State {
	case store.Waiting:
		h.Kind = hWaiting
		var r factory.Report
		if json.Unmarshal(t.Outlined(), &r) == nil && r.Question != "" {
			h.Subject = firstLine(r.Question, 160)
		}
		if d := r.Decision; d != nil && d.Recommended >= 1 && d.Recommended <= len(d.Options) {
			h.Subject, h.Recommended = firstLine(d.Question, 160), d.Options[d.Recommended-1].Label
		}
	case store.Done, store.NeedsHuman:
		if t.WantsPR && t.PRURL == "" && !reason.Is(t.Error, reason.Publishing) && now.Sub(t.Finished) < 2*time.Minute {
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
	if err != nil || p.Host != config.GitHubNow().Host() {
		return ""
	}
	parts := strings.Split(strings.Trim(p.Path, "/"), "/")
	if len(parts) != 4 || parts[2] != "pull" {
		return ""
	}
	return "/pulls/" + parts[0] + "/" + parts[1] + "/" + parts[3]
}

func proposalNews(p store.Proposal) happening {
	h := happening{Kind: hProposal, Key: "proposal:" + p.ID, URL: "/", Detail: plain(p.Why, 160)}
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
	s.tellChannels(ctx, h, want)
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

// guardNews is what to tell of a time a guard went off: where it shows, the task it made or the Inbox's notices.
func (s *Server) guardNews(r store.GuardRun) (happening, bool) {
	g, err := s.Store.GetGuard(r.Guard)
	if err != nil {
		return happening{}, false
	}
	h := happening{Kind: hGuard, Key: fmt.Sprintf("guard:%d", r.Seq), URL: "/?view=notices", Repo: r.Repo, Subject: r.Subject, Detail: r.Detail,
		Guard: g.Kind, Outcome: r.Outcome, Cause: r.Cause, Recommended: r.Who}
	switch {
	case r.Task != "":
		h.URL, h.Task = "/tasks/"+r.Task, r.Task
		if g.Start == store.Ask && r.Outcome != store.GuardAdded {
			h.Outcome = guardAsk
		}
	case g.Kind == store.GuardStale:
		if p := pullPath(r.URL); p != "" {
			h.URL = p
		}
	}
	return h, true
}

// guardNotice is the title and body of a guard that went off, in the words of t.
func (h happening) guardNotice(t map[string]string) (string, string) {
	title := t[hGuard+":"+h.Guard+":"+h.Outcome]
	if title == "" && h.Cause != "" {
		title = t[hGuard+":"+h.Guard+":"+h.Cause]
	}
	if title == "" {
		title = t[hGuard+":"+h.Guard]
	}
	where := h.Repo
	if h.Guard == store.GuardErrors && h.Recommended != "" {
		where = h.Recommended
	}
	title = fmt.Sprintf(title, where)
	var body []string
	switch h.Guard {
	case store.GuardStale:
		body = append(body, h.Subject)
		if h.Recommended != "" {
			body = append(body, fmt.Sprintf(t[hGuard+":by"], h.Recommended))
		}
		if h.Detail != "" {
			body = append(body, h.Detail)
		}
		return title, strings.Join(body, " · ")
	case store.GuardErrors:
		body = append(body, h.Subject)
	default:
		if h.Outcome == store.GuardBilling {
			return title, h.Detail
		}
		what := h.Detail
		if what == "" {
			what = h.Subject
		}
		body = append(body, what)
	}
	if what := t[hGuard+":"+h.Outcome]; what != "" {
		body = append(body, what)
	}
	return title, strings.Join(body, " · ")
}
