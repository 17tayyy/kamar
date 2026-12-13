// Package notifier shows a notification of the system on this computer.
package notifier

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// windowsToast shows a toast of Windows with the title and body in KAMAR_NOTICE_TITLE and KAMAR_NOTICE_BODY, which keep
// them out of the script.
const windowsToast = `[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] > $null
$x = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$t = $x.GetElementsByTagName('text')
$t.Item(0).AppendChild($x.CreateTextNode($env:KAMAR_NOTICE_TITLE)) > $null
$t.Item(1).AppendChild($x.CreateTextNode($env:KAMAR_NOTICE_BODY)) > $null
$id = '{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe'
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($id).Show([Windows.UI.Notifications.ToastNotification]::new($x))`

// Show shows title and body with command, which gets them as its two last arguments, or with the system's notifier
// when command is empty: notify-send on Linux and osascript on macOS.
func Show(ctx context.Context, command, title, body string) error {
	var cmd []string
	switch {
	case strings.TrimSpace(command) != "":
		cmd = append(strings.Fields(command), title, body)
	case runtime.GOOS == "linux" && inWSL():
		// The Windows app runs the worker in WSL: the toast is Windows', through its PowerShell.
		cmd = []string{"powershell.exe", "-NoProfile", "-NonInteractive", "-Command", windowsToast}
	case runtime.GOOS == "darwin":
		cmd = []string{"osascript", "-e", "on run argv\ndisplay notification (item 2 of argv) with title (item 1 of argv)\nend run", title, body}
	case runtime.GOOS == "linux" || runtime.GOOS == "freebsd":
		cmd = []string{"notify-send", "--app-name=kamar", title, body}
	case runtime.GOOS == "windows":
		cmd = []string{"powershell", "-NoProfile", "-NonInteractive", "-Command", windowsToast}
	default:
		return fmt.Errorf("no notifier on %s: set one", runtime.GOOS)
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	c := exec.CommandContext(cctx, cmd[0], cmd[1:]...)
	c.Env = append(os.Environ(), "KAMAR_NOTICE_TITLE="+title, "KAMAR_NOTICE_BODY="+body, "WSLENV="+wslenv())
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %v: %s", cmd[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// inWSL says whether this Linux runs inside Windows, in WSL.
func inWSL() bool {
	if os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != "" {
		return true
	}
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// wslenv is WSLENV with the notice's title and body, which WSL hands that way to the programs of Windows.
func wslenv() string {
	v := "KAMAR_NOTICE_TITLE:KAMAR_NOTICE_BODY"
	if was := os.Getenv("WSLENV"); was != "" {
		v = was + ":" + v
	}
	return v
}
