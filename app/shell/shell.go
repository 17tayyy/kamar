// Package shell decides what the app's window shows, where a notification leads and when kamar's page runs what the tray
// asks of it: apart from Wails, so that it can be tested anywhere.
package shell

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// ConnectPage is the app's own page, which asks where kamar serve is.
	ConnectPage = "/"
	// Patience is how long a page of kamar may take to say it is ready before the app looks whether kamar answers.
	Patience = 8 * time.Second
	// PressWait is how long the app waits for the notification Windows started it for.
	PressWait = 2 * time.Second
	// answerWithin is how long the page may take to say it does what it is asked, and after it the page no longer does.
	answerWithin = 2 * time.Second
	// AnswerWait is how long the app waits for that.
	AnswerWait = answerWithin + 500*time.Millisecond
	// Prefix starts what the page says to a Shell.
	Prefix = "kamar:shell:"
	// lookingPrefix starts what kamar's page says of whether the user is looking at it.
	lookingPrefix = "kamar:looking:"
)

// The hooks kamar's page leaves for the app. The old app has no Idea, and a page of before no Open.
const (
	Idea        = "idea"
	NewTask     = "newTask"
	TogglePause = "togglePause"
	open        = "open"
)

// Step is what the window is to do next.
type Step struct {
	// Load is the address to go to, in a new window when there is none, and Visit numbers it.
	Load  string
	Visit int
	// Show brings the window up.
	Show bool
	// Run is what the page runs, and Call the number it answers with, if it is to answer.
	Run  string
	Call int
}

type place int

const (
	closed place = iota
	connecting
	kamar
)

type call struct {
	hook, path string
}

// looking is whether the user looks at a page, in the Nth word it says of that.
type looking struct {
	Is   bool    `json:"is"`
	Page float64 `json:"page"`
	N    int     `json:"n"`
}

// Shell is the state of the app's window.
type Shell struct {
	version string
	answers func(server string) bool
	now     func() time.Time

	mu        sync.Mutex
	server    string
	connected map[string]bool
	at        place
	visit     int
	// ready says the page of this visit loaded, and hooks what it can be asked for. looks counts the times the app looked
	// at a page, and seen is the last of them that counts: Wails may hand over the messages of a page in another order.
	ready bool
	hooks []string
	looks int
	seen  int
	// looking is what the page last said of the user, nil when it said nothing, as a page of before.
	looking *looking
	// waiting are the hooks asked of a page that cannot run them yet.
	waiting   []string
	calls     map[int]call
	lastCall  int
	unpressed bool
}

// New is the shell of an app of version whose kamar is at server, and which connected before to those of connected.
// answers says whether kamar answers at a server.
func New(server, version string, connected []string, answers func(server string) bool) *Shell {
	s := &Shell{server: Origin(server), version: version, answers: answers, now: time.Now, connected: map[string]bool{}, calls: map[int]call{}}
	for _, c := range connected {
		s.connected[Origin(c)] = true
	}
	return s
}

// Origin is the address of a server as a browser says the origin of its pages, whichever way the user wrote it: the
// host in lower case, and no port when it is that of the scheme. A name with letters such as ñ, which a browser says in
// another way, comes from the connect page as the browser has it.
func Origin(server string) string {
	u, err := url.Parse(server)
	if err != nil || u.Host == "" {
		return server
	}
	host := strings.ToLower(u.Host)
	switch u.Scheme {
	case "http":
		host = strings.TrimSuffix(host, ":80")
	case "https":
		host = strings.TrimSuffix(host, ":443")
	}
	return u.Scheme + "://" + strings.TrimSuffix(host, ":")
}

// Own reports whether path is one of kamar's: what a notification may open.
func Own(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.HasPrefix(path, `/\`) {
		return false
	}
	// A browser drops these from an address, and what is left could be another site's.
	if strings.ContainsFunc(path, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return false
	}
	_, err := url.Parse(path)
	return err == nil
}

// Address is that of path in the kamar at server, for an app of version; the page of kamar when path is not one of its.
func Address(server, version, path string) string {
	if !Own(path) {
		path = "/"
	}
	path, hash, _ := strings.Cut(path, "#")
	page, query, _ := strings.Cut(path, "?")
	if query != "" {
		query += "&"
	}
	address := server + page + "?" + query + "app=" + url.QueryEscape("Kamar desktop") + "&v=" + url.QueryEscape(version)
	if hash != "" {
		address += "#" + hash
	}
	return address
}

// load has the window go to address, which is of kamar or the connect page.
func (s *Shell) load(at place, address string) Step {
	s.at, s.ready, s.hooks, s.looking = at, false, nil, nil
	// What a page looked at before this says is of the one that goes.
	s.seen = s.looks + 1
	s.visit++
	clear(s.calls)
	if at != kamar {
		s.waiting = nil
	}
	return Step{Load: address, Visit: s.visit, Show: true}
}

func (s *Shell) kamar(path string) Step { return s.load(kamar, Address(s.server, s.version, path)) }

// opens is what the first page of a new window is: path in the kamar the app connected to before, whether it answers or
// not, or in one that answers, or else the connect page. It gives false when another window opened meanwhile.
func (s *Shell) opens(path string) (Step, bool) {
	if !s.connected[s.server] {
		server := s.server
		s.mu.Unlock()
		answers := s.answers(server)
		s.mu.Lock()
		if s.at != closed {
			return Step{}, false
		}
		if !answers {
			return s.load(connecting, ConnectPage), true
		}
	}
	return s.kamar(path), true
}

// Open brings the window up, at path when it is one of kamar's: what a notification that was pressed is about.
func (s *Shell) Open(path string) Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unpressed = false
	if s.at == closed {
		if step, ok := s.opens(path); ok {
			return step
		}
	}
	switch {
	case !Own(path):
		return Step{Show: true}
	case s.at == kamar && slices.Contains(s.hooks, open):
		return s.call(call{hook: open, path: path})
	}
	return s.kamar(path)
}

// Ask has kamar's page run a hook, once it can, and brings the window up when show says so or the hook has to wait.
func (s *Shell) Ask(hook string, show bool) Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	step := Step{Show: true}
	if s.at == closed {
		if opened, ok := s.opens(""); ok {
			step = opened
		}
	}
	switch {
	case s.at == kamar && len(s.hooks) > 0:
		step = s.call(call{hook: hook})
		step.Show = show
		return step
	case s.at == connecting && s.connected[s.server]:
		step = s.kamar("")
	}
	if s.at == kamar {
		s.wait(hook)
	}
	return step
}

func (s *Shell) wait(hook string) {
	if !slices.Contains(s.waiting, hook) {
		s.waiting = append(s.waiting, hook)
	}
}

// Reload has the window load kamar again, from kamar and not from what this device keeps.
func (s *Shell) Reload() Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	// ui/src/version.ts and ui/public/sw.js know the page that comes from kamar by this.
	return s.kamar("/?kamar-fresh=" + strconv.FormatInt(s.now().UnixMilli(), 36))
}

// Connect has the window ask where kamar serve is.
func (s *Shell) Connect() Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load(connecting, ConnectPage)
}

// Connected says the connect page found kamar at server, and takes the window there. One that closed meanwhile stays
// closed, and the next goes to that server.
func (s *Shell) Connected(server string) Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.server = Origin(server)
	if s.at == closed {
		return Step{}
	}
	return s.kamar("")
}

// Late is a visit whose Patience is over: the connect page when the page is not ready and kamar does not answer. When it
// does, what is in the window is a login in front of it, or a page about to be ready, and it stays.
func (s *Shell) Late(visit int) Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	late := func() bool { return s.visit == visit && s.at == kamar && !s.ready }
	if !late() {
		return Step{}
	}
	server := s.server
	s.mu.Unlock()
	answers := s.answers(server)
	s.mu.Lock()
	if answers || !late() {
		return Step{}
	}
	return s.load(connecting, ConnectPage)
}

// Closed says the window closed.
func (s *Shell) Closed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load(closed, "")
}

// ForNotification reports whether args are those Windows starts the app with when a notification of it is pressed.
func ForNotification(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return strings.EqualFold(a, "-Embedding") || strings.EqualFold(a, "/Embedding") })
}

// AwaitPress says Windows started the app for a notification, whose path Open is yet to get.
func (s *Shell) AwaitPress() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unpressed = true
}

// Unpressed is after PressWait: kamar's page, when no notification said what to open.
func (s *Shell) Unpressed() Step {
	s.mu.Lock()
	unpressed := s.unpressed
	s.mu.Unlock()
	if !unpressed {
		return Step{}
	}
	return s.Open("")
}

// Toasts reports whether Windows shows a notification: not while the user looks at kamar's page, which shows its own.
// A page of before does not say whether they do, and then it goes by whether the window is in front.
func (s *Shell) Toasts(inFront bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at != kamar || len(s.hooks) == 0 {
		return true
	}
	if s.looking != nil {
		return !s.looking.Is
	}
	return !inFront
}

// Heard is a message of a page of the server the app shows. connected says it is the first page of that server to be
// ready, for the app to remember it.
func (s *Shell) Heard(message string) (step Step, connected bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at != kamar {
		return Step{}, false
	}
	if rest, ok := strings.CutPrefix(message, lookingPrefix); ok {
		var l looking
		if json.Unmarshal([]byte(rest), &l) == nil && (s.looking == nil || s.looking.Page != l.Page || s.looking.N < l.N) {
			s.looking = &l
		}
		return Step{}, false
	}
	what, rest, _ := strings.Cut(strings.TrimPrefix(message, Prefix), ":")
	number, rest, _ := strings.Cut(rest, ":")
	id, err := strconv.Atoi(number)
	if err != nil {
		return Step{}, false
	}
	switch what {
	case "ready":
		return Step{}, s.arrived(id)
	case "hooks":
		connected = s.arrived(id)
		var hooks []string
		if s.seen != id || json.Unmarshal([]byte(rest), &hooks) != nil {
			return Step{}, connected
		}
		s.hooks = hooks
		return s.next(), connected
	case "done":
		delete(s.calls, id)
		return s.next(), false
	case "none":
		return s.unanswered(id), false
	}
	return Step{}, false
}

// arrived is a page saying it loaded, in the look numbered id, and gives whether it is the first of its server.
func (s *Shell) arrived(id int) bool {
	if id < s.seen || id == s.seen && s.ready {
		return false
	}
	first := !s.connected[s.server]
	s.seen, s.ready, s.hooks, s.connected[s.server] = id, true, nil, true
	return first
}

// next has a page that can run hooks run the first of those that wait.
func (s *Shell) next() Step {
	if len(s.hooks) == 0 || len(s.waiting) == 0 {
		return Step{}
	}
	hook := s.waiting[0]
	s.waiting = s.waiting[1:]
	return s.call(call{hook: hook})
}

// Unanswered is a call the page did not take within AnswerWait, as one that went meanwhile: what a notification is about
// loads instead, and a hook waits for the page that comes.
func (s *Shell) Unanswered(id int) Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unanswered(id)
}

func (s *Shell) unanswered(id int) Step {
	c, ok := s.calls[id]
	if !ok {
		return Step{}
	}
	delete(s.calls, id)
	if c.hook == open {
		return s.kamar(c.path)
	}
	s.hooks = nil
	if !slices.Contains(s.waiting, c.hook) {
		s.waiting = append([]string{c.hook}, s.waiting...)
	}
	return Step{Show: true, Run: s.look()}
}

// call has the page run c, and say so first: a page without the hook, or that is no longer kamar's, does nothing. The old
// app has a new task where the new one has an idea, and the page knows which of them it is now.
func (s *Shell) call(c call) Step {
	names := []string{c.hook}
	if c.hook == Idea {
		names = append(names, NewTask)
	}
	if !slices.ContainsFunc(names, func(n string) bool { return slices.Contains(s.hooks, n) }) {
		return Step{Show: true}
	}
	list, _ := json.Marshal(names)
	s.lastCall++
	s.calls[s.lastCall] = c
	arg := ""
	if c.path != "" {
		arg = quoted(c.path)
	}
	return Step{Show: true, Call: s.lastCall, Run: fmt.Sprintf(`(() => {
  if (location.origin !== %s || Date.now() > %d) return;
  const hook = %s.map((name) => window.kamar && window.kamar[name]).find(Boolean);
  window.chrome.webview.postMessage(%s + (hook ? "done:" : "none:") + %d);
  if (hook) hook(%s);
})()`, quoted(s.server), s.now().Add(answerWithin).UnixMilli(), list, quoted(Prefix), s.lastCall, arg)}
}

// Look has a page of kamar that loaded say so, and which hooks it has once it has them. The page of any version does, as
// it is the app that asks.
func (s *Shell) Look() Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Step{Run: s.look()}
}

func (s *Shell) look() string {
	s.looks++
	return fmt.Sprintf(`(() => {
  if (location.origin !== %s) return;
  const say = (m) => window.chrome.webview.postMessage(%s + m);
  say("ready:%d");
  clearInterval(window.kamarLook);
  window.kamarLook = setInterval(() => {
    if (!window.kamar) return;
    clearInterval(window.kamarLook);
    say("hooks:%d:" + JSON.stringify(Object.keys(window.kamar)));
  }, 50);
})()`, quoted(s.server), quoted(Prefix), s.looks, s.looks)
}

// Takes reports whether a message of the page is one for Heard.
func Takes(message string) bool {
	return strings.HasPrefix(message, Prefix) || strings.HasPrefix(message, lookingPrefix)
}

func quoted(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
