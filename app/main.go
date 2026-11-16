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
	"time"

	"github.com/17tayyy/kamar/app/selfupdate"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed icon.png
var icon []byte

//go:embed connect.html
var connectPage string

const defaultServer = "http://127.0.0.1:7473"

// version is the app's version, set when it is built; kamar's server has the latest one.
var version = "dev"

// settings are what the app keeps between runs: where kamar serve is, and whether this computer runs tasks for it,
// under what name.
type settings struct {
	Server  string `json:"server"`
	Worker  bool   `json:"worker,omitempty"`
	Machine string `json:"machine,omitempty"`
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

func appURL(server string) string {
	return server + "/?app=" + url.QueryEscape("Kamar desktop") + "&v=" + url.QueryEscape(version)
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
	var window *application.WebviewWindow
	var app *application.App
	var updates selfupdate.Updater
	var hands worker

	shell := http.NewServeMux()
	shell.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(strings.ReplaceAll(connectPage, "{{server}}", s.Server)))
	})
	shell.HandleFunc("POST /shell/connect", func(w http.ResponseWriter, r *http.Request) {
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
		_ = json.NewEncoder(w).Encode(map[string]string{"url": appURL(server)})
	})

	localData, err := os.UserCacheDir()
	if err != nil {
		localData = os.TempDir()
	}
	app = application.New(application.Options{
		Name:        "Kamar",
		Description: "Your software factory",
		Icon:        icon,
		Assets:      application.AssetOptions{Handler: shell, DisableLogging: true},
		OnShutdown:  func() { hands.stop() },
		RawMessageHandler: func(_ application.Window, message string, origin *application.OriginInfo) {
			if origin == nil || !selfupdate.FromServer(origin.Origin, origin.TopOrigin, s.Server) {
				if origin != nil && strings.HasPrefix(message, "kamar:") {
					log.Printf("ignored a message from %s (top %s), not from %s", origin.Origin, origin.TopOrigin, s.Server)
				}
				return
			}
			if rest, ok := strings.CutPrefix(message, "kamar:worker:"); ok {
				state, err := handleWorker(rest, &s, &hands)
				detail := map[string]any{"state": state}
				if err != nil {
					detail["error"] = err.Error()
				}
				data, _ := json.Marshal(detail)
				window.ExecJS(`window.dispatchEvent(new CustomEvent("kamar:worker", {detail: ` + string(data) + `}))`)
				return
			}
			if rest, ok := strings.CutPrefix(message, "kamar:claude:"); ok {
				var in struct {
					Project string `json:"project"`
				}
				err := json.Unmarshal([]byte(rest), &in)
				if err == nil {
					err = openStrange(in.Project)
				}
				detail := map[string]any{"opened": err == nil}
				if err != nil {
					log.Printf("opening Strange in a terminal: %v", err)
					detail["error"] = err.Error()
				}
				data, _ := json.Marshal(detail)
				window.ExecJS(`window.dispatchEvent(new CustomEvent("kamar:claude", {detail: ` + string(data) + `}))`)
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
			path, err := updates.Take(rest, version)
			if err == nil && path != "" {
				log.Printf("update: whole and checked, putting it in place")
				if err = applyUpdate(path, !window.IsVisible()); err == nil {
					log.Printf("update: in place, starting over")
					app.Quit()
					return
				}
			}
			if err != nil {
				log.Printf("update: %v", err)
			}
			if err != nil && window != nil {
				why, _ := json.Marshal(err.Error())
				window.ExecJS("window.kamar && window.kamar.updateFailed && window.kamar.updateFailed(" + string(why) + ")")
			}
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "dev.kamar.desktop",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if window != nil {
					window.Show()
					window.Focus()
				}
			},
		},
		Windows: application.WindowsOptions{
			WebviewUserDataPath:           filepath.Join(localData, "Kamar", "WebView2"),
			DisableQuitOnLastWindowClosed: true,
		},
		Mac: application.MacOptions{ActivationPolicy: application.ActivationPolicyRegular},
	})

	if s.Worker {
		go hands.start()
	}
	start := "/"
	if reachable(s.Server) == nil {
		start = appURL(s.Server)
	}
	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "kamar",
		Title:            "Kamar",
		Width:            1320,
		Height:           860,
		MinWidth:         380,
		MinHeight:        520,
		URL:              start,
		BackgroundColour: application.NewRGB(20, 20, 19),
		InitialPosition:  application.WindowCentered,
		Hidden:           args["--background"],
	})
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		window.Hide()
		e.Cancel()
	})

	show := func() {
		window.Show()
		window.Focus()
	}
	tray := app.SystemTray.New()
	tray.SetIcon(icon)
	tray.SetTooltip("Kamar")
	// page runs one of the hooks kamar's page leaves for the tray, on the page the window shows, if it is kamar's.
	page := func(hook string, showing bool) func(*application.Context) {
		return func(*application.Context) {
			if showing {
				show()
			}
			window.ExecJS("window.kamar && window.kamar." + hook + "()")
		}
	}
	menu := app.NewMenu()
	menu.Add("Open Kamar").OnClick(func(*application.Context) { show() })
	menu.Add("New task…").OnClick(page("newTask", true))
	menu.Add("Ask Strange…").OnClick(page("ask", true))
	menu.Add("Pause or resume the queue").OnClick(page("togglePause", false))
	menu.AddSeparator()
	menu.Add("Reload").OnClick(func(*application.Context) {
		if reachable(s.Server) == nil {
			window.SetURL(appURL(s.Server))
		} else {
			window.SetURL("/")
		}
		show()
	})
	menu.Add("Change server…").OnClick(func(*application.Context) {
		window.SetURL("/")
		show()
	})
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
	menu.Add("Quit Kamar").OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(menu)
	tray.OnClick(show)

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
