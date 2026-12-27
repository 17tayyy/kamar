// Command kamar-app is kamar's desktop app: a window on kamar serve's interface, which it reaches at the address it
// keeps, and an icon in the tray that keeps it at hand.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/17tayyy/kamar/app/notice"
	"github.com/17tayyy/kamar/app/pausemenu"
	"github.com/17tayyy/kamar/app/selfupdate"
	"github.com/17tayyy/kamar/app/shell"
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

//go:embed connect.html
var connectPage string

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
	return s
}

func (s settings) save() error {
	if err := os.MkdirAll(filepath.Dir(settingsPath()), 0o700); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(settingsPath(), data, 0o600)
}

// reachable reports whether kamar serve answers at server: its API answers, paired or not.
func reachable(server string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(server, "/")+"/api/me", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("kamar serve does not answer at %s", server)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusUnauthorized {
		return fmt.Errorf("%s answers, but not as kamar serve (%s)", server, res.Status)
	}
	return nil
}

func normalize(server string) (string, error) {
	server = strings.TrimRight(strings.TrimSpace(server), "/")
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("write the address as http://host:port")
	}
	return u.Scheme + "://" + u.Host, nil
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
	var window atomic.Pointer[application.WebviewWindow]
	var app *application.App
	var updates selfupdate.Updater
	var asked sync.Mutex
	sh := shell.New(s.Server, version, s.Connected, func(server string) bool { return reachable(server) == nil })
	// The window does one step at a time, away from what asks for it, which may be what draws the window.
	steps := make(chan shell.Step, 64)
	do := func(step shell.Step) {
		if step != (shell.Step{}) {
			steps <- step
		}
	}
	watch := func(visit int) {
		time.AfterFunc(shell.Patience, func() { do(sh.Late(visit)) })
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

	pages := http.NewServeMux()
	pages.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(strings.ReplaceAll(connectPage, "{{server}}", s.Server)))
	})
	pages.HandleFunc("POST /shell/connect", func(w http.ResponseWriter, r *http.Request) {
		var in settings
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
		server, err := normalize(in.Server)
		if err == nil {
			err = reachable(server)
		}
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		s.Server = server
		if err := s.save(); err != nil {
			log.Print(err)
		}
		step := sh.Connecting(server)
		watch(step.Visit)
		_ = json.NewEncoder(w).Encode(map[string]string{"url": step.Load})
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
		OnShutdown:  func() { hands.Shutdown() },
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
		w := app.Window.NewWithOptions(application.WebviewWindowOptions{
			Name:             "kamar",
			Title:            "Kamar",
			Width:            1320,
			Height:           860,
			MinWidth:         380,
			MinHeight:        520,
			URL:              url,
			BackgroundColour: application.NewRGB(20, 20, 19),
			InitialPosition:  application.WindowCentered,
		})
		window.Store(w)
		w.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
			if window.CompareAndSwap(w, nil) {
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
			watch(step.Visit)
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

	tray := app.SystemTray.New()
	tray.SetIcon(trayIcon)
	tray.SetTooltip("Kamar")
	menu := app.NewMenu()
	menu.Add("Open Kamar").OnClick(func(*application.Context) { do(sh.Open("")) })
	menu.Add("Note an idea…").OnClick(func(*application.Context) { do(sh.Ask(shell.Idea, true)) })
	menu.Add("Pause or resume the queue").OnClick(func(*application.Context) { do(sh.Ask(shell.TogglePause, false)) })
	if runtime.GOOS == "windows" {
		here := menu.AddSubmenu("Pause this computer")
		for _, c := range pausemenu.Choices() {
			here.Add(c.Label).OnClick(func(*application.Context) {
				go sayKamar(app, &s, func(m string) string { return pausemenu.Pause(m, c) })
			})
		}
		menu.Add("Resume this computer").OnClick(func(*application.Context) { go sayKamar(app, &s, pausemenu.Resume) })
	}
	menu.AddSeparator()
	menu.Add("Reload").OnClick(func(*application.Context) { do(sh.Reload()) })
	menu.Add("Change server…").OnClick(func(*application.Context) { do(sh.Connect()) })
	if runtime.GOOS == "windows" {
		menu.AddCheckbox("Start with Windows", autostartSet()).OnClick(func(ctx *application.Context) {
			item := ctx.ClickedMenuItem()
			if err := setAutostart(item.Checked()); err != nil {
				log.Print(err)
				item.SetChecked(autostartSet())
			}
		})
	}
	menu.AddSeparator()
	menu.Add("Quit Kamar").OnClick(func(*application.Context) {
		go func() {
			n, err := hands.Tasks()
			if err == nil && n == 0 {
				quit(app, 20*time.Second)
				return
			}
			message := "kamar worker may be running tasks here, and cannot say. Quitting Kamar stops it, and cancels any it runs."
			them := "them"
			if err == nil {
				what := "a task"
				if n == 1 {
					them = "it"
				} else {
					what = fmt.Sprintf("%d tasks", n)
				}
				message = "kamar worker is running " + what + " here. Quitting Kamar stops it, and cancels " + them + "."
			}
			d := app.Dialog.Question().SetTitle("Quit Kamar").SetMessage(message)
			d.AddButton("Quit and cancel " + them).OnClick(func() { quit(app, 20*time.Second) })
			d.SetDefaultButton(d.AddButton("Keep Kamar open").SetAsCancel())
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

// sayKamar runs in this computer's kamar the line that pauses or resumes it, by its name, and shows what kamar says.
func sayKamar(app *application.App, s *settings, line func(machine string) string) {
	if !s.Worker || s.Machine == "" {
		app.Dialog.Info().SetTitle("Kamar").SetMessage("This computer runs no tasks for kamar: Settings, Computers turns it on.").Show()
		return
	}
	said, err := runKamar(line(s.Machine))
	if err != nil {
		app.Dialog.Error().SetTitle("Kamar").SetMessage(strings.TrimSpace(said + "\n" + err.Error())).Show()
		return
	}
	if err := notices.SendNotification(notifications.NotificationOptions{ID: "pause", Title: "Kamar", Body: said}); err != nil {
		log.Printf("showing a notification: %v", err)
	}
}

// notices shows, as the app, the system notifications kamar worker hands it.
var notices = notifications.New()
