package shell

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	server = "https://kamar.example.org"
	home   = server + "/?app=Kamar+desktop&v=v2"
	// What each version of the page leaves for the app.
	newHooks    = `["newTask","togglePause","open","idea","updateFailed"]`
	oldApp      = `["newTask","togglePause","open"]`
	beforeHooks = `["newTask","togglePause","updateFailed","updateWaits"]`
)

var (
	up   = func(string) bool { return true }
	down = func(string) bool { return false }
)

func before(answers func(string) bool) *Shell { return New(server, "v2", []string{server}, answers) }

// loaded is a page of kamar that loaded, as the app hears it when it looks, and leaves then the hooks of a list.
func loaded(s *Shell) (Step, bool) {
	s.Look()
	return s.Heard("kamar:shell:ready:" + strconv.Itoa(s.looks))
}

func leaves(s *Shell, hooks string) (Step, bool) {
	return s.Heard("kamar:shell:hooks:" + strconv.Itoa(s.looks) + ":" + hooks)
}

func looks(s *Shell, is bool, n int) {
	s.Heard(fmt.Sprintf(`kamar:looking:{"is":%v,"page":1.5,"n":%d}`, is, n))
}

// at is a window on a page of kamar that has the hooks a message says.
func at(t *testing.T, hooks string) *Shell {
	t.Helper()
	s := before(up)
	s.Open("")
	loaded(s)
	leaves(s, hooks)
	return s
}

func loads(t *testing.T, what string, got Step, address string) {
	t.Helper()
	if got.Load != address || got.Run != "" || !got.Show {
		t.Errorf("%s: loads %q (runs %q, shows %v), not %q", what, got.Load, got.Run, got.Show, address)
	}
}

func runs(t *testing.T, what string, got Step, hook, arg string) {
	t.Helper()
	if got.Load != "" || got.Call == 0 || !strings.Contains(got.Run, `["`+hook+`"`) || !strings.Contains(got.Run, "hook("+arg+")") {
		t.Errorf("%s: loads %q and runs %q, not the hook %s(%s)", what, got.Load, got.Run, hook, arg)
	}
}

func nothing(t *testing.T, what string, got Step) {
	t.Helper()
	if got != (Step{}) {
		t.Errorf("%s: %+v, not nothing", what, got)
	}
}

func TestWhatTheAppOpensAsItStarts(t *testing.T) {
	for _, c := range []struct {
		name      string
		connected []string
		answers   func(string) bool
		want      string
	}{
		{"connected before, and kamar answers", []string{server}, up, home},
		{"connected before, and kamar does not answer", []string{server}, down, home},
		{"never connected, and kamar answers", nil, up, home},
		{"never connected, and kamar does not answer", nil, down, ConnectPage},
		{"connected only to another server", []string{"https://other.example.org"}, down, ConnectPage},
	} {
		loads(t, c.name, New(server, "v2", c.connected, c.answers).Open(""), c.want)
	}
	asked := false
	before(func(string) bool { asked = true; return true }).Open("")
	if asked {
		t.Error("it asked whether kamar answers, though it connected before")
	}
}

func TestAPageThatIsNotReadyInTime(t *testing.T) {
	s := before(down)
	first := s.Open("")
	loads(t, "nothing ready and no answer", s.Late(first.Visit), ConnectPage)

	s = before(up)
	first = s.Open("")
	nothing(t, "a login in front of kamar, which never says it is ready", s.Late(first.Visit))

	s = before(down)
	first = s.Open("")
	loaded(s)
	nothing(t, "a page kept on the device, with kamar stopped", s.Late(first.Visit))

	s = before(down)
	first = s.Open("")
	s.Reload()
	nothing(t, "a page that another took the place of", s.Late(first.Visit))
	first = s.Reload()
	s.Closed()
	nothing(t, "a window that closed", s.Late(first.Visit))

	// The page gets ready while the app looks whether kamar answers.
	s = before(nil)
	s.answers = func(string) bool { loaded(s); return false }
	first = s.Open("")
	nothing(t, "a page ready at the last moment", s.Late(first.Visit))
}

func TestAServerIsRememberedOnceItsPageIsReady(t *testing.T) {
	s := New(server, "v2", nil, up)
	s.Open("")
	if _, connected := loaded(s); !connected {
		t.Error("it is not remembered as its page is ready")
	}
	if _, connected := loaded(s); connected {
		t.Error("it is remembered twice")
	}
	s.Connect()
	loads(t, "another server, from the connect page", s.Connected("https://other.example.org"), "https://other.example.org/?app=Kamar+desktop&v=v2")
	if _, connected := loaded(s); !connected {
		t.Error("another server is not remembered apart")
	}
}

func TestAServerWrittenInAnotherWay(t *testing.T) {
	for written, origin := range map[string]string{
		"http://Desk-PC:7473":              "http://desk-pc:7473",
		"https://Kamar.Example.org:443":    "https://kamar.example.org",
		"HTTP://desk-pc:80":                "http://desk-pc",
		"https://kamar.example.org/":       "https://kamar.example.org",
		"https://kamar.example.org:80":     "https://kamar.example.org:80",
		"http://kamar.example.org:443":     "http://kamar.example.org:443",
		"http://[::1]:80":                  "http://[::1]",
		"http://[FE80::80]:7473":           "http://[fe80::80]:7473",
		"http://127.0.0.1:7473":            "http://127.0.0.1:7473",
		"nothing that says where kamar is": "nothing that says where kamar is",
	} {
		if got := Origin(written); got != origin {
			t.Errorf("%q is %q, and a browser says %q", written, got, origin)
		}
	}
	for _, written := range []string{"HTTPS://Kamar.Example.ORG", server + ":443"} {
		// One that an app of before kept, and one written now.
		kept := New(written, "v2", nil, up)
		kept.Open("")
		now := New("http://127.0.0.1:7473", "v2", nil, down)
		now.Open("")
		loads(t, written+" in the connect page", now.Connected(written), home)
		for name, s := range map[string]*Shell{"kept": kept, "written now": now} {
			look := s.Look().Run
			s.Heard("kamar:shell:ready:" + strconv.Itoa(s.looks))
			leaves(s, newHooks)
			for _, run := range []string{look, s.Ask(TogglePause, false).Run} {
				if !strings.Contains(run, `location.origin !== "`+server+`"`) {
					t.Errorf("%s, %s: the page runs nothing of %q", written, name, run)
				}
			}
		}
		loads(t, written+" connected before, with kamar stopped", New(server, "v2", []string{written}, down).Open(""), home)
	}
}

func TestTheWindowClosesWhileItConnects(t *testing.T) {
	const other = "https://other.example.org"
	s := before(up)
	s.Connect()
	s.Closed()
	nothing(t, "kamar answers to a window that closed", s.Connected(other))
	loads(t, "the next window", s.Open(""), other+"/?app=Kamar+desktop&v=v2")

	s = before(up)
	s.Connect()
	s.Closed()
	s.Connected(other)
	s.Ask(TogglePause, false)
	loaded(s)
	step, _ := leaves(s, newHooks)
	runs(t, "the tray after it", step, "togglePause", "")
}

func TestReloadAndChangeServer(t *testing.T) {
	s := at(t, newHooks)
	s.now = func() time.Time { return time.UnixMilli(36) }
	loads(t, "Reload, past what the device keeps", s.Reload(), server+"/?kamar-fresh=10&app=Kamar+desktop&v=v2")
	loads(t, "Change server", s.Connect(), ConnectPage)
}

func TestTheAddressOfAPath(t *testing.T) {
	const rest = "app=Kamar+desktop&v=v2"
	for path, want := range map[string]string{
		"":                               "/?" + rest,
		"/":                              "/?" + rest,
		"/tasks/1a2b":                    "/tasks/1a2b?" + rest,
		"/?work=wait:proposal:7":         "/?work=wait:proposal:7&" + rest,
		"/guards?open=g%201#top":         "/guards?open=g%201&" + rest + "#top",
		"//evil.example.org/x":           "/?" + rest,
		`/\evil.example.org`:             "/?" + rest,
		"/\t/evil.example.org":           "/?" + rest,
		"https://evil.example.org/tasks": "/?" + rest,
		"javascript:alert(1)":            "/?" + rest,
		"tasks/1":                        "/?" + rest,
	} {
		if got := Address(server, "v2", path); got != server+want {
			t.Errorf("%q opens %q, not %q", path, got, server+want)
		}
	}
}

func TestWhereAPressedNotificationLeads(t *testing.T) {
	const path, there = "/?work=wait:proposal:7", server + "/?work=wait:proposal:7&app=Kamar+desktop&v=v2"
	s := at(t, newHooks)
	step := s.Open(path)
	runs(t, "with a page of kamar", step, "open", `"`+path+`"`)
	if !step.Show {
		t.Error("the window does not come up")
	}

	loads(t, "with a page of before, without the hook", at(t, beforeHooks).Open(path), there)

	s = before(up)
	s.Connect()
	loads(t, "with the connect page", s.Open(path), there)

	s = before(up)
	s.Open("")
	loads(t, "with a login in front", s.Open(path), there)

	// The login took the place of a page that had the hook: nothing there answers.
	s = at(t, newHooks)
	step = s.Open(path)
	loads(t, "with a page that went meanwhile", s.Unanswered(step.Call), there)
	nothing(t, "a call that was already seen to", s.Unanswered(step.Call))

	loads(t, "without a window", before(down).Open(path), there)

	s = at(t, newHooks)
	step = s.Open(path)
	s.Heard("kamar:shell:done:" + strconv.Itoa(step.Call))
	nothing(t, "a page that did it", s.Unanswered(step.Call))

	for _, bad := range []string{"", "//evil.example.org", `/\evil.example.org`} {
		if got := at(t, newHooks).Open(bad); got != (Step{Show: true}) {
			t.Errorf("a notification with the path %q does %+v, not only bring kamar up", bad, got)
		}
		loads(t, "one without a window nor a path", before(up).Open(bad), home)
	}
}

func TestWindowsStartsTheAppForANotification(t *testing.T) {
	for args, want := range map[string]bool{"-Embedding": true, "/embedding": true, "--background": false, "": false} {
		if got := ForNotification([]string{args}); got != want {
			t.Errorf("started with %q it says %v", args, got)
		}
	}
	s := before(up)
	s.AwaitPress()
	loads(t, "the notification says what it is about", s.Open("/tasks/1"), server+"/tasks/1?app=Kamar+desktop&v=v2")
	nothing(t, "after it", s.Unpressed())

	s = before(up)
	s.AwaitPress()
	loads(t, "it says nothing in time", s.Unpressed(), home)
	loaded(s)
	leaves(s, newHooks)
	runs(t, "it says it late", s.Open("/tasks/1"), "open", `"/tasks/1"`)
}

func TestANotificationShowsOnce(t *testing.T) {
	for _, c := range []struct {
		name    string
		shell   func() *Shell
		inFront bool
		toasts  bool
	}{
		{"no window", func() *Shell { return before(up) }, false, true},
		{"the connect page in front", func() *Shell { s := before(up); s.Connect(); return s }, true, true},
		{"a login in front", func() *Shell { s := before(up); s.Open(""); return s }, true, true},
		{"the user looks at the page", func() *Shell { s := at(t, newHooks); looks(s, true, 1); return s }, true, false},
		{"the page is behind", func() *Shell { s := at(t, newHooks); looks(s, false, 1); return s }, false, true},
		{"in front, but the page says the user is not on it", func() *Shell { s := at(t, newHooks); looks(s, false, 1); return s }, true, true},
		{"a page of before in front", func() *Shell { return at(t, beforeHooks) }, true, false},
		{"a page of before behind", func() *Shell { return at(t, beforeHooks) }, false, true},
		{"the window closed as the user looked", func() *Shell {
			s := at(t, newHooks)
			looks(s, true, 1)
			s.Closed()
			return s
		}, false, true},
	} {
		if got := c.shell().Toasts(c.inFront); got != c.toasts {
			t.Errorf("%s: Windows shows it %v, want %v", c.name, got, c.toasts)
		}
	}
}

func TestTheTrayAsksThePage(t *testing.T) {
	step := at(t, newHooks).Ask(TogglePause, false)
	runs(t, "pause", step, "togglePause", "")
	if step.Show {
		t.Error("pausing brings the window up")
	}
	step = at(t, newHooks).Ask(Idea, true)
	runs(t, "an idea", step, "idea", "")
	if !step.Show {
		t.Error("noting an idea does not bring the window up")
	}
	for name, hooks := range map[string]string{"the old app": oldApp, "a page of before": beforeHooks} {
		if step = at(t, hooks).Ask(Idea, true); !strings.Contains(step.Run, `["idea","newTask"].map(`) {
			t.Errorf("%s has a new task instead of an idea, and it runs %q", name, step.Run)
		}
	}
	if step = at(t, `["updateFailed"]`).Ask(Idea, true); step != (Step{Show: true}) {
		t.Errorf("a page with neither does %+v", step)
	}
}

func TestWhatIsAskedBeforeThePageCanDoItWaits(t *testing.T) {
	s := before(up)
	loads(t, "pause without a window", s.Ask(TogglePause, false), home)
	s.Ask(TogglePause, false)
	s.Ask(Idea, true)
	step, _ := loaded(s)
	nothing(t, "a page that loaded and has no hooks yet", step)
	step, _ = leaves(s, newHooks)
	runs(t, "once it has them", step, "togglePause", "")
	step, _ = s.Heard("kamar:shell:done:" + strconv.Itoa(step.Call))
	runs(t, "the next one", step, "idea", "")
	step, _ = s.Heard("kamar:shell:done:" + strconv.Itoa(step.Call))
	nothing(t, "when all are done", step)

	// It waits also for a page that takes the place of the one that loads.
	s = before(up)
	s.Ask(TogglePause, false)
	s.Open("/tasks/1")
	loaded(s)
	step, _ = leaves(s, newHooks)
	runs(t, "in the page of a notification", step, "togglePause", "")

	// The page went as it was asked: the one that comes does it.
	s = at(t, newHooks)
	step = s.Ask(TogglePause, false)
	step, _ = s.Heard("kamar:shell:none:" + strconv.Itoa(step.Call))
	if !strings.Contains(step.Run, "setInterval") {
		t.Errorf("a page without the hook is not looked at again: %+v", step)
	}
	loaded(s)
	step, _ = leaves(s, newHooks)
	runs(t, "in the page that came", step, "togglePause", "")
}

func TestWhatIsAskedRunsInNoOtherPageLater(t *testing.T) {
	for name, leave := range map[string]func(*Shell){
		"the window closed":               func(s *Shell) { s.Closed(); s.Open("") },
		"the user changed the server":     func(s *Shell) { s.Connect(); s.Connected("https://other.example.org") },
		"kamar did not answer for a time": func(s *Shell) { s.answers = down; s.Late(s.visit); s.Connected(server) },
	} {
		s := before(up)
		s.Ask(TogglePause, false)
		leave(s)
		loaded(s)
		step, _ := leaves(s, newHooks)
		nothing(t, name, step)
	}
	s := New(server, "v2", nil, down)
	loads(t, "with no kamar to ask", s.Ask(TogglePause, false), ConnectPage)
	s.Ask(TogglePause, false)
	s.Connected(server)
	loaded(s)
	step, _ := leaves(s, newHooks)
	nothing(t, "asked at the connect page", step)
}

func TestThePageRunsWhatItIsAskedOnlyInTimeAndInKamar(t *testing.T) {
	s := at(t, newHooks)
	s.now = func() time.Time { return time.UnixMilli(1000) }
	step := s.Open(`/tasks/"+alert(1)+"`)
	for _, want := range []string{`location.origin !== "` + server + `"`, "Date.now() > 3000", `hook("/tasks/\"+alert(1)+\"")`} {
		if !strings.Contains(step.Run, want) {
			t.Errorf("the page runs %s, without %s", step.Run, want)
		}
	}
	if AnswerWait <= answerWithin {
		t.Error("the app gives the page up while it may still do what it is asked")
	}
}

func TestTheMessagesOfAPageInAnotherOrder(t *testing.T) {
	s := before(up)
	s.Ask(TogglePause, false)
	s.Look()
	step, _ := leaves(s, newHooks)
	runs(t, "the hooks before the page is ready", step, "togglePause", "")
	s.Heard("kamar:shell:ready:" + strconv.Itoa(s.looks))
	runs(t, "after it", s.Open("/tasks/1"), "open", `"/tasks/1"`)

	looks(s, true, 1)
	looks(s, false, 3)
	looks(s, true, 2)
	if !s.Toasts(true) {
		t.Error("the user no longer looks at the page, and nothing shows the notification")
	}
	s.Heard(`kamar:looking:{"is":true,"page":2.5,"n":1}`)
	if s.Toasts(true) {
		t.Error("the page that came later is not heard")
	}

	// A page that goes as another loads says nothing of the one that comes.
	s = at(t, newHooks)
	s.Reload()
	leaves(s, newHooks)
	loads(t, "with the page that comes still loading", s.Open("/tasks/1"), server+"/tasks/1?app=Kamar+desktop&v=v2")
}

func TestTheMessagesOfAShell(t *testing.T) {
	look := before(up).Look().Run
	for _, m := range regexp.MustCompile(`say\("(\w+)`).FindAllStringSubmatch(look, -1) {
		if !slices.Contains([]string{"ready", "hooks"}, m[1]) || !Takes(Prefix+m[1]) {
			t.Errorf("the page says %q, which the app does not hear", m[1])
		}
	}
	for _, m := range []string{"kamar:update:{}", "kamar:open:https://example.org", "wails:runtime:ready", ""} {
		if Takes(m) {
			t.Errorf("a shell takes %q", m)
		}
	}
	s := at(t, newHooks)
	for _, m := range []string{"kamar:shell:", "kamar:shell:done:x", "kamar:shell:none:99", "kamar:shell:hooks:1:nope", "kamar:shell:ready", "kamar:shell:else"} {
		step, _ := s.Heard(m)
		nothing(t, m, step)
	}
}
