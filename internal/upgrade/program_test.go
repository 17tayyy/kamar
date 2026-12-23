package upgrade

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// otherPlatform is a system the server of these tests does not run on, whose kamar dist/ of the rig lacks.
func otherPlatform() string {
	for _, p := range Platforms {
		if p != thisPlatform() && p != "darwin/arm64" {
			return p
		}
	}
	return ""
}

func programOf(t *testing.T, u *Updater, platform string) string {
	t.Helper()
	path, err := u.Program(context.Background(), platform)
	if err != nil {
		t.Fatalf("the kamar for %s: %v", platform, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A server that install.sh installed has only its own kamar: the others come from its release, once.
func TestAReleaseBringsTheKamarOfTheOtherSystems(t *testing.T) {
	r, s, u := newReleaseRig(t)
	if err := os.RemoveAll(filepath.Join(r.data, "dist")); err != nil {
		t.Fatal(err)
	}
	r.gh.publish(3, "v1.0.0", false, releaseFiles(s, "v1.0.0", workflow+"tags/v1.0.0"))
	r.gh.publish(4, "v1.1.0", false, releaseFiles(s, "v1.1.0", workflow+"tags/v1.1.0"))
	for _, p := range Platforms {
		if p == thisPlatform() {
			continue
		}
		name := "kamar-" + strings.Replace(p, "/", "-", 1)
		if got := programOf(t, u, p); got != name+" v1.0.0" {
			t.Errorf("the kamar for %s = %q, want that of the version the server runs", p, got)
		}
	}
	before := r.gh.downloads()
	programOf(t, u, otherPlatform())
	if n := r.gh.downloads() - before; n != 0 {
		t.Errorf("asked again, it downloaded %d files", n)
	}

	next := r.updater("v1.1.0")
	next.trusted = s.trusted
	if got := programOf(t, next, otherPlatform()); !strings.HasSuffix(got, " v1.1.0") {
		t.Errorf("after installing v1.1.0, the kamar for %s = %q", otherPlatform(), got)
	}
	if entries, _ := os.ReadDir(filepath.Join(r.data, "releases")); len(entries) != 1 {
		t.Errorf("it keeps the kamar of %d versions", len(entries))
	}
}

// dist/ counts when an update of this version brought it; one left by another version does not, not even when the
// release cannot be reached: the computers would take it for this version and download it again and again.
func TestTheDistOfAnotherVersionGivesWayToTheRelease(t *testing.T) {
	r, s, u := newReleaseRig(t)
	const mac = "darwin/arm64"
	if thisPlatform() == mac {
		t.Skip("dist/ of the rig has the kamar of this system")
	}
	stale := "darwin " + oldSHA[:7]
	if path, err := u.Program(context.Background(), mac); err == nil || u.HasProgram(mac) {
		t.Errorf("without the release, the kamar for %s = %s, %v, of another version", mac, path, u.HasProgram(mac))
	}
	r.gh.publish(3, "v1.0.0", false, releaseFiles(s, "v1.0.0", workflow+"tags/v1.0.0"))
	if got := programOf(t, u, mac); got != "kamar-darwin-arm64 v1.0.0" || !u.HasProgram(mac) {
		t.Errorf("the kamar for %s = %q, want that of the release", mac, got)
	}
	if err := saveState(r.data, State{Installed: "v1.0.0"}); err != nil {
		t.Fatal(err)
	}
	if got := programOf(t, u, mac); got != stale {
		t.Errorf("the kamar for %s = %q, want the one the update to this version left in dist", mac, got)
	}
}

func TestBringsTheKamarOfASystemMeanwhile(t *testing.T) {
	r, s, u := newReleaseRig(t)
	other := otherPlatform()
	var mu sync.Mutex
	at, said := time.Now(), 0
	u.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	u.Say = func(line string) {
		mu.Lock()
		defer mu.Unlock()
		if strings.Contains(line, "the computers on "+other+" do not update for now: ") {
			said++
		}
	}
	within := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
	}
	u.BringProgram(other)
	within("it does not say that there is no release", func() bool { mu.Lock(); defer mu.Unlock(); return said == 1 })
	r.gh.publish(3, "v1.0.0", false, releaseFiles(s, "v1.0.0", workflow+"tags/v1.0.0"))
	u.BringProgram(other)
	time.Sleep(100 * time.Millisecond)
	if u.HasProgram(other) {
		t.Error("it tried again at once, as it would at each claim of a computer")
	}
	mu.Lock()
	at = at.Add(bringAgain)
	mu.Unlock()
	u.BringProgram(other)
	within("it did not bring it later", func() bool { return u.HasProgram(other) })
}

func TestSaysWhyItHasNoKamarForASystem(t *testing.T) {
	other := otherPlatform()
	t.Run("a build", func(t *testing.T) {
		r := newRig(t)
		_, err := r.updater(oldSHA[:7]).Program(context.Background(), other)
		var none NoProgram
		if !errors.As(err, &none) || !strings.Contains(err.Error(), "no kamar for "+other) || !strings.Contains(err.Error(), "make dist") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a release nobody published", func(t *testing.T) {
		_, _, u := newReleaseRig(t)
		_, err := u.Program(context.Background(), other)
		var none NoProgram
		if !errors.As(err, &none) || !strings.Contains(err.Error(), "no release v1.0.0 of 17tayyy/kamar") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a release signed by another", func(t *testing.T) {
		r, s, u := newReleaseRig(t)
		r.gh.publish(3, "v1.0.0", false, releaseFiles(s, "v1.0.0", strings.Replace(workflow, "17tayyy", "someone", 1)+"tags/v1.0.0"))
		if _, err := u.Program(context.Background(), other); err == nil || !strings.Contains(err.Error(), "the signature of its SHA256SUMS") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a program that is not the signed one", func(t *testing.T) {
		r, s, u := newReleaseRig(t)
		files := releaseFiles(s, "v1.0.0", workflow+"tags/v1.0.0")
		files["kamar-"+strings.Replace(other, "/", "-", 1)] = []byte("planted")
		r.gh.publish(3, "v1.0.0", false, files)
		if _, err := u.Program(context.Background(), other); err == nil || !strings.Contains(err.Error(), "does not match SHA256SUMS") {
			t.Errorf("err = %v", err)
		}
		if found, _ := filepath.Glob(filepath.Join(r.data, "releases", "*", "*")); len(found) != 0 {
			t.Errorf("it kept %v", found)
		}
	})
}
