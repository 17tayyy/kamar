package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

// The app installs itself for the user, without asking for an administrator: into its own folder under the user's
// programs, with a Start menu entry, an entry among the installed apps to uninstall it, and a start with Windows,
// in the tray, which the tray menu turns off.

const (
	uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\Kamar`
	runKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
)

func installDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserCacheDir()
	}
	return filepath.Join(base, "Programs", "Kamar")
}

func installedExe() string { return filepath.Join(installDir(), "Kamar.exe") }

func startMenuShortcut() string {
	return filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Kamar.lnk")
}

// ensureInstalled installs the app when it runs from elsewhere, such as the downloads folder, and starts the
// installed copy, saying so; run from its folder, it brings its entry among the installed apps up to date.
func ensureInstalled() (handedOver bool, err error) {
	self, err := os.Executable()
	if err != nil {
		return false, err
	}
	if same(self, installedExe()) {
		_ = os.Remove(filepath.Join(installDir(), "Kamar.old.exe"))
		return false, register()
	}
	if err := os.MkdirAll(installDir(), 0o755); err != nil {
		return false, err
	}
	_ = hidden(fmt.Sprintf(`taskkill /F /IM Kamar.exe /FI "PID ne %d"`, os.Getpid())).Run()
	if err := replaceWith(self); err != nil {
		return false, err
	}
	if err := register(); err != nil {
		return false, err
	}
	if !autostartSet() {
		_ = setAutostart(true)
	}
	_ = shortcut()
	return true, startDetached(installedExe())
}

func same(a, b string) bool {
	ea, err1 := filepath.EvalSymlinks(a)
	eb, err2 := filepath.EvalSymlinks(b)
	if err1 != nil || err2 != nil {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return strings.EqualFold(ea, eb)
}

// replaceWith puts the program at path in the installed copy's place, moving a running copy aside first, which
// Windows allows where it does not allow overwriting it.
func replaceWith(path string) error {
	dst := installedExe()
	tmp := dst + ".new"
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	old := filepath.Join(installDir(), "Kamar.old.exe")
	_ = os.Remove(old)
	if _, err := os.Stat(dst); err == nil {
		if err := os.Rename(dst, old); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dst)
}

// register writes the app's entry among the installed apps.
func register() error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	exe := installedExe()
	size := uint32(0)
	if info, err := os.Stat(exe); err == nil {
		size = uint32(info.Size() / 1024)
	}
	for name, value := range map[string]string{
		"DisplayName":     "Kamar",
		"DisplayVersion":  version,
		"Publisher":       "Kamar",
		"DisplayIcon":     exe,
		"InstallLocation": installDir(),
		"UninstallString": `"` + exe + `" --uninstall`,
	} {
		if err := k.SetStringValue(name, value); err != nil {
			return err
		}
	}
	_ = k.SetDWordValue("NoModify", 1)
	_ = k.SetDWordValue("NoRepair", 1)
	return k.SetDWordValue("EstimatedSize", size)
}

// shortcut puts Kamar in the Start menu.
func shortcut() error {
	script := fmt.Sprintf(`$s = (New-Object -ComObject WScript.Shell).CreateShortcut('%s'); $s.TargetPath = '%s'; $s.WorkingDirectory = '%s'; $s.Description = 'Kamar'; $s.Save()`,
		quotePS(startMenuShortcut()), quotePS(installedExe()), quotePS(installDir()))
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd.Run()
}

func quotePS(s string) string { return strings.ReplaceAll(s, "'", "''") }

func autostartSet() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue("Kamar")
	return err == nil
}

// setAutostart has Windows start Kamar in the tray when the user signs in, or not.
func setAutostart(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue("Kamar"); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	return k.SetStringValue("Kamar", `"`+installedExe()+`" --background`)
}

// uninstall takes Kamar off the machine: its entries, its shortcut, its start with Windows, its settings and the
// browser data that keep it signed in, and its folder, once it has quit.
func uninstall() error {
	_ = hidden(fmt.Sprintf(`taskkill /F /IM Kamar.exe /FI "PID ne %d"`, os.Getpid())).Run()
	_ = setAutostart(false)
	_ = registry.DeleteKey(registry.CURRENT_USER, uninstallKey)
	_ = os.Remove(startMenuShortcut())
	_ = os.RemoveAll(filepath.Dir(settingsPath()))
	if cache, err := os.UserCacheDir(); err == nil {
		_ = os.RemoveAll(filepath.Join(cache, "Kamar"))
	}
	return hidden(`ping -n 3 127.0.0.1 >nul & rmdir /S /Q "` + installDir() + `"`).Start()
}

// hidden is a command line for cmd.exe, given as is, run without a window.
func hidden(line string) *exec.Cmd {
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000, CmdLine: `cmd.exe /C "` + line + `"`}
	return cmd
}

// startDetached starts the program at path with args once this one has had time to quit, about five seconds, so that
// the single instance lock is free for it.
func startDetached(path string, args ...string) error {
	line := `ping -n 6 127.0.0.1 >nul & start "" "` + path + `"`
	for _, a := range args {
		line += " " + a
	}
	return hidden(line).Start()
}

// applyUpdate puts the program at path in place of the installed one and starts it once this one quits.
func applyUpdate(path string, background bool) error {
	if err := replaceWith(path); err != nil {
		return err
	}
	_ = os.Remove(path)
	if background {
		return startDetached(installedExe(), "--background")
	}
	return startDetached(installedExe())
}
