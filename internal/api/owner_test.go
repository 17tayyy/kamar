package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/github"
)

// The app reads in /api/me whether kamar reaches GitHub, to leave pull requests off and say why when it does not.
func TestMeSaysWhetherKamarReachesGitHub(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	k := setup(t)
	k.pair()
	if code, body := k.do("GET", "/api/me", ""); code != 200 || !strings.Contains(body, `"github":false`) {
		t.Errorf("me without GitHub = %d %s", code, body)
	}
	path, _ := github.TokenFile()
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte("ghp_mine\n"), 0o600)
	if code, body := k.do("GET", "/api/me", ""); code != 200 || !strings.Contains(body, `"github":true`) {
		t.Errorf("me with a token = %d %s", code, body)
	}
}

// Without the desktop app the settings say why, as the server tells it: what carries the app inside.
func TestNoDesktopAppSaysWhy(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("GET", "/api/app/windows", ""); code != 404 || !strings.Contains(body, "without the desktop app") || !strings.Contains(body, "make server") {
		t.Errorf("a kamar built without the app: %d %s", code, body)
	}
}
