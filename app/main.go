// Command kamar-app is kamar's desktop app: a window on kamar serve's interface, which it reaches at the address it
// keeps, and an icon in the tray that keeps it at hand.
package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/17tayyy/kamar/app/connect"
	"github.com/17tayyy/kamar/app/frame"
	"github.com/17tayyy/kamar/app/notice"
	"github.com/17tayyy/kamar/app/pausemenu"
	"github.com/17tayyy/kamar/app/selfupdate"
	"github.com/17tayyy/kamar/app/shell"
	"github.com/17tayyy/kamar/app/words"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

//go:embed icon.png
var icon []byte

// trayIcon is the thicker k drawn for 32 px and less.
//
//go:embed icon-tray.png
var trayIcon []byte

const defaultServer = "http://127.0.0.1:7473"

// version is the app's version, set when it is built; kamar's server has the latest one.
var version = "dev"

// settings are what the app keeps between runs: where kamar serve is, and whether this computer runs tasks for it,
// under what name. Connected are the servers whose page was ready here once.
type settings struct {
	Server    string   `json:"server"`
	Worker    bool     `json:"worker,omitempty"`
	Machine   string   `json:"machine,omitempty"`
	Connected []string `json:"connected,omitempty"`
}

func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "Kamar", "app.json")
}

func load() settings {
	s := settings{Server: defaultServer}
	if data, err := os.ReadFile(settingsPath()); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	if s.Server == "" {
		s.Server = defaultServer
	}
	s.Server = shell.Origin(s.Server)
	return s
}

func (s settings) save() error {
	if err := os.MkdirAll(filepath.Dir(settingsPath()), 0o700); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(settingsPath(), data, 0o600)
}

func main() {
	args := map[string]bool{}
	for _, a := range os.Args[1:] {
		args[a] = true
	}
	if args["--uninstall"] {
		if err := uninstall(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if !args["--portable"] {
		if handed, err := ensureInstalled(); err != nil {
			log.Print(err)
		} else if handed {
			return
		}
	}
	keepLog()
	s := load()
	lang := words.Of(languages())
	left := frame.Remember(filepath.Join(filepath.Dir(settingsPath()), "window.json"))
	var window atomic.Pointer[application.WebviewWindow]
	var app *application.App
	var updates selfupdate.Updater
	var asked sync.Mutex
	sh := shell.New(s.Server, version, s.Connected, func(server string) bool { return connect.Reach(server) == nil })
	// The window does one step at a time, away from what asks for it, which may be what draws the window.
	steps := make(chan shell.Step, 64)
	do := func(step shell.Step) {
		if step != (shell.Step{}) {
			steps <- step
		}
	}
	awaitPress := func() { time.AfterFunc(shell.PressWait, func() { do(sh.Unpressed()) }) }
	hands := newKeeper(func(n notice.Notice) {
		// Asking whether the window is in front waits for what draws it, which the worker's output must not.
		go func() {
			w := window.Load()
			if !sh.Toasts(w != nil && w.IsFocused()) {
				return
			}
			o := notifications.NotificationOptions{ID: n.Key, Title: n.Title, Body: n.Body}
			if n.Path != "" {
				o.Data = map[string]any{"path": n.Path}
			}
			if err := notices.SendNotification(o); err != nil {
				log.Printf("showing a notification: %v", err)
			}
		}()
	})
	notices.OnNotificationResponse(func(r notifications.NotificationResult) {
		if r.Error != nil {
			log.Printf("opening a notification: %v", r.Error)
		}
		path, _ := r.Response.UserInfo["path"].(string)
		go func() { do(sh.Open(path)) }()
	})
	var pendingMu sync.Mutex
	pending := ""

	pages := connect.Handler(lang, func() string { return s.Server }, func(server string) {
		s.Server = server
		if err := s.save(); err != nil {
			log.Print(err)
		}
		do(sh.Connected(server))
	})

	localData, err := os.UserCacheDir()
	if err != nil {
		localData = os.TempDir()
	}
	app = application.New(application.Options{
		Services:    []application.Service{application.NewService(notices)},
		Name:        "Kamar",
		Description: "Your software factory",
		Icon:        icon,
		Assets:      application.AssetOptions{Handler: pages, DisableLogging: true},
		OnShutdown: func() {
			keepFrame(left)
			hands.Shutdown()
		},
		RawMessageHandler: func(_ application.Window, message string, origin *application.OriginInfo) {
			if origin == nil || !selfupdate.FromServer(origin.Origin, origin.TopOrigin, s.Server) {
				if origin != nil && strings.HasPrefix(message, "kamar:") {
					log.Printf("ignored a message from %s (top %s), not from %s", origin.Origin, origin.TopOrigin, s.Server)
				}
				return
			}
			if shell.Takes(message) {
				step, connected := sh.Heard(message)
				do(step)
				if server := s.Server; connected {
					go func() {
						asked.Lock()
						defer asked.Unlock()
						s.Connected = append(s.Connected, server)
						if err := s.save(); err != nil {
							log.Print(err)
						}
					}()
				}
				return
			}
			if rest, ok := strings.CutPrefix(message, "kamar:worker:"); ok {
				// Stopping kamar worker waits for it to stop, and asking WSL takes a while: the window goes on meanwhile.
				go func() {
					asked.Lock()
					state, err := handleWorker(rest, &s, hands)
					asked.Unlock()
					detail := map[string]any{"state": state}
					if err != nil {
						detail["error"] = err.Error()
					}
					data, _ := json.Marshal(detail)
					if w := window.Load(); w != nil {
						w.ExecJS(`window.dispatchEvent(new CustomEvent("kamar:worker", {detail: ` + string(data) + `}))`)
					}
				}()
				return
			}
			if link, ok := strings.CutPrefix(message, "kamar:open:"); ok {
				if u, err := url.Parse(link); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
					if err := app.Browser.OpenURL(u.String()); err != nil {
						log.Printf("opening %s: %v", u.Redacted(), err)
					}
				}
				return
			}
			rest, ok := strings.CutPrefix(message, "kamar:update:")
			if !ok {
				return
			}
			if strings.Contains(rest, `"kind":"begin"`) {
				log.Printf("update: from %s, which says %.200s", origin.Origin, rest)
			}
			failed := func(err error) {
				log.Printf("update: %v", err)
				if w := window.Load(); w != nil {
					why, _ := json.Marshal(err.Error())
					w.ExecJS("window.kamar && window.kamar.updateFailed && window.kamar.updateFailed(" + string(why) + ")")
				}
			}
			path, err := updates.Take(rest, version)
			if err != nil {
				failed(err)
				return
			}
			if path == "" {
				return
			}
			pendingMu.Lock()
			if pending != "" && pending != path {
				_ = os.Remove(pending)
			}
			pending = path
			pendingMu.Unlock()
			// The update waits for kamar worker to finish the tasks it runs, which quitting would cancel.
			install := func() {
				pendingMu.Lock()
				path := pending
				pending = ""
				pendingMu.Unlock()
				if path == "" {
					return
				}
				log.Printf("update: putting it in place")
				w := window.Load()
				if err := applyUpdate(path, w == nil || !w.IsVisible()); err != nil {
					failed(err)
					if s.Worker {
						hands.Start()
					}
					return
				}
				log.Printf("update: in place, starting over")
				quit(app, 3*time.Second)
			}
			log.Printf("update: whole and checked")
			n, err := hands.AfterDrain(install)
			if err != nil {
				log.Printf("update: waiting, since kamar worker cannot yet stop once its tasks end, and asking it again: %v", err)
				n = -1
			} else if n > 0 {
				log.Printf("update: updating when kamar worker's %d tasks end", n)
			}
			if w := window.Load(); w != nil && n != 0 {
				w.ExecJS(fmt.Sprintf("window.kamar && window.kamar.updateWaits && window.kamar.updateWaits(%d)", n))
			}
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "dev.kamar.desktop",
			OnSecondInstanceLaunch: func(second application.SecondInstanceData) {
				if shell.ForNotification(second.Args) {
					sh.AwaitPress()
					awaitPress()
					return
				}
				go func() { do(sh.Open("")) }()
			},
		},
		Windows: application.WindowsOptions{
			WebviewUserDataPath:           filepath.Join(localData, "Kamar", "WebView2"),
			DisableQuitOnLastWindowClosed: true,
		},
		Mac: application.MacOptions{ActivationPolicy: application.ActivationPolicyRegular},
	})

	if s.Worker {
		go hands.Start()
	}
	// The window is made when the user opens it and goes when they close it, so that Kamar in the tray holds no web
	// view, hundreds of megabytes nobody looks at; started with Windows, in the background, it starts without one.
	open := func(url string) *application.WebviewWindow {
		at, maximised := left.Opens(screens(app))
		w := app.Window.NewWithOptions(application.WebviewWindowOptions{
			Name:             "kamar",
			Title:            "Kamar",
			X:                at.X,
			Y:                at.Y,
			Width:            at.Width,
			Height:           at.Height,
			MinWidth:         frame.MinWidth,
			MinHeight:        frame.MinHeight,
			URL:              url,
			BackgroundColour: background(app),
			InitialPosition:  application.WindowXY,
		})
		window.Store(w)
		look := func(*application.WindowEvent) { left.Look(seen{w}) }
		w.OnWindowEvent(events.Common.WindowDidMove, look)
		w.OnWindowEvent(events.Common.WindowDidResize, look)
		if maximised {
			// Wails places a window it makes maximised once more, and has one it maximises lose its least size.
			w.Maximise()
			w.EnableSizeConstraints()
		}
		w.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
			if window.CompareAndSwap(w, nil) {
				keepFrame(left)
				sh.Closed()
			}
		})
		// Each page of kamar says it as its code loads, before it has its hooks.
		w.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) { do(sh.Look()) })
		return w
	}
	perform := func(step shell.Step) {
		w := window.Load()
		if step.Load != "" {
			if w == nil {
				w = open(step.Load)
			} else {
				w.SetURL(step.Load)
			}
			time.AfterFunc(shell.Patience, func() { do(sh.Late(step.Visit)) })
		}
		if w == nil {
			return
		}
		if step.Show {
			w.Show()
			w.Focus()
		}
		if step.Run != "" {
			w.ExecJS(step.Run)
		}
		if step.Call != 0 {
			time.AfterFunc(shell.AnswerWait, func() { do(sh.Unanswered(step.Call)) })
		}
	}
	pressed := shell.ForNotification(os.Args[1:])
	if pressed {
		sh.AwaitPress()
	}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			for step := range steps {
				perform(step)
			}
		}()
		switch {
		case pressed:
			awaitPress()
		case !args["--background"]:
			do(sh.Open(""))
		}
	})

	app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		if w := window.Load(); w != nil {
			w.SetBackgroundColour(background(app))
		}
	})

	tray := app.SystemTray.New()
	tray.SetIcon(trayIcon)
	tray.SetTooltip("Kamar")
	menu := app.NewMenu()
	menu.Add(lang.Say(words.OpenApp)).OnClick(func(*application.Context) { do(sh.Open("")) })
	menu.Add(lang.Say(words.NoteIdea)).OnClick(func(*application.Context) { do(sh.Ask(shell.Idea, true)) })
	menu.Add(lang.Say(words.PauseQueue)).OnClick(func(*application.Context) { do(sh.Ask(shell.TogglePause, false)) })
	if runtime.GOOS == "windows" {
		here := menu.AddSubmenu(lang.Say(words.PauseHere))
		for _, c := range pausemenu.Choices() {
			here.Add(lang.Say(c.Label)).OnClick(func(*application.Context) {
				go haveKamar(app, lang, s, func(m string) string { return pausemenu.Pause(m, c) }, words.PauseFailed,
					func(m string) (string, string) { return pausemenu.Paused(lang, m, c) })
			})
		}
		menu.Add(lang.Say(words.StartHere)).OnClick(func(*application.Context) {
			go haveKamar(app, lang, s, pausemenu.Resume, words.StartFailed,
				func(m string) (string, string) { return pausemenu.Resumed(lang, m) })
		})
	}
	menu.AddSeparator()
	menu.Add(lang.Say(words.Reload)).OnClick(func(*application.Context) { do(sh.Reload()) })
	menu.Add(lang.Say(words.ChangeServer)).OnClick(func(*application.Context) { do(sh.Connect()) })
	if runtime.GOOS == "windows" {
		menu.AddCheckbox(lang.Say(words.WithWindows), autostartSet()).OnClick(func(ctx *application.Context) {
			item := ctx.ClickedMenuItem()
			if err := setAutostart(item.Checked()); err != nil {
				log.Print(err)
				item.SetChecked(autostartSet())
			}
		})
	}
	menu.AddSeparator()
	menu.Add(lang.Say(words.Quit)).OnClick(func(*application.Context) {
		go func() {
			n, err := hands.Tasks()
			if err == nil && n == 0 {
				quit(app, 20*time.Second)
				return
			}
			message, cancel := lang.Say(words.QuitUnknown), lang.Say(words.QuitAnyway)
			if err == nil && n == 1 {
				message, cancel = lang.Say(words.QuitOne), lang.Say(words.CancelOne)
			} else if err == nil {
				message, cancel = lang.Say(words.QuitMany, "n", strconv.Itoa(n)), lang.Say(words.CancelMany)
			}
			d := app.Dialog.Question().SetTitle(lang.Say(words.Quit)).SetMessage(message)
			d.AddButton(cancel).OnClick(func() { quit(app, 20*time.Second) })
			d.SetDefaultButton(d.AddButton(lang.Say(words.Stay)).SetAsCancel())
			d.Show()
		}()
	})
	tray.SetMenu(menu)
	tray.OnClick(func() { go func() { do(sh.Open("")) }() })

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// keepLog writes the app's log to Kamar.log in its data folder, so that what went wrong, as with an update, can be
// read; it starts over once it grows past a megabyte.
func keepLog() {
	dir, err := os.UserCacheDir()
	if err != nil {
		return
	}
	path := filepath.Join(dir, "Kamar", "Kamar.log")
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	if f, err := os.OpenFile(path, flags, 0o600); err == nil {
		log.SetOutput(f)
		log.Printf("Kamar %s starts", version)
	}
}

// quit has the app quit, and leaves at once when that takes longer than within, so that a quit that hangs neither
// leaves the window stuck nor keeps an update from starting.
func quit(app *application.App, within time.Duration) {
	time.AfterFunc(within, func() {
		log.Printf("quitting took longer than %s: leaving now", within)
		os.Exit(0)
	})
	app.Quit()
}

// haveKamar runs in this computer's kamar the line that pauses it or starts it again, by its name, and says it is done in
// the words of done, or that it failed and what kamar said of it.
func haveKamar(app *application.App, lang words.Lang, s settings, line func(machine string) string, failed words.Key, done func(machine string) (title, body string)) {
	if !s.Worker || s.Machine == "" {
		app.Dialog.Info().SetTitle("Kamar").SetMessage(lang.Say(words.NoWorkHere)).Show()
		return
	}
	said, err := runKamar(line(s.Machine))
	if err != nil {
		log.Printf("pausing this computer or starting it: %v %s", err, said)
		if said == "" {
			said = err.Error()
		}
		app.Dialog.Error().SetTitle("Kamar").SetMessage(lang.Say(failed) + "\n\n" + lang.Say(words.KamarSaid) + "\n" + said).Show()
		return
	}
	title, body := done(s.Machine)
	if err := notices.SendNotification(notifications.NotificationOptions{ID: "pause", Title: title, Body: body}); err != nil {
		log.Printf("showing a notification: %v", err)
	}
}

// seen is the app's window as its memory looks at it.
type seen struct{ *application.WebviewWindow }

func (w seen) State() frame.State {
	switch {
	case w.IsMinimised(), w.IsFullscreen():
		return frame.Away
	case w.IsMaximised():
		return frame.Maximised
	}
	return frame.Normal
}

func (w seen) Bounds() frame.Rect { return frame.Rect(w.WebviewWindow.Bounds()) }

func keepFrame(left *frame.Memory) {
	if err := left.Save(); err != nil {
		log.Printf("keeping where the window is: %v", err)
	}
}

func screens(app *application.App) []frame.Screen {
	var out []frame.Screen
	for _, s := range app.Screen.GetAll() {
		out = append(out, frame.Screen{Work: frame.Rect(s.WorkArea), Primary: s.IsPrimary})
	}
	return out
}

func background(app *application.App) application.RGBA {
	return application.NewRGB(frame.Background(app.Env.IsDarkMode()))
}

// notices shows, as the app, the system notifications kamar worker hands it.
var notices = notifications.New()
