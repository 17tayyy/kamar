package upgrade

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
)

const (
	oldSHA = "aaaaaaa1111111111111111111111111111111111"
	newSHA = "bbbbbbb2222222222222222222222222222222222"
)

// fakeGitHub stands for GitHub's API of 17tayyy/kamar: its runs, their artifacts, its releases, how commits compare,
// and the zips of the artifacts and the releases.
type fakeGitHub struct {
	t         *testing.T
	srv       *httptest.Server
	mu        sync.Mutex
	runs      []github.Run
	artifacts map[int64][]github.Artifact
	releases  []github.Release
	// releasesStatus, when set, is what GitHub answers to the listing of the releases.
	releasesStatus int
	zips           map[string][]byte
	compare        map[string]string
	hits           []string
	// refuse, when set, takes tokens as GitHub does and answers 401 to a request with a token it refuses.
	refuse func(path, token string) bool
}

func init() { Platform = runtime.GOOS + "/" + runtime.GOARCH }

func newGitHub(t *testing.T) *fakeGitHub {
	g := &fakeGitHub{t: t, artifacts: map[int64][]github.Artifact{}, zips: map[string][]byte{}, compare: map[string]string{}}
	g.srv = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.hits = append(g.hits, r.URL.Path)
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	switch {
	case g.refuse == nil && token != "":
		g.t.Errorf("%s got a token, though it is not GitHub", r.URL.Path)
	case g.refuse != nil && g.refuse(r.URL.Path, token):
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return
	}
	p := r.URL.Path
	switch {
	case p == "/repos/17tayyy/kamar/actions/runs":
		var runs []github.Run
		for _, run := range g.runs {
			if run.Branch == r.URL.Query().Get("branch") {
				runs = append(runs, run)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"workflow_runs": runs})
	case strings.HasPrefix(p, "/repos/17tayyy/kamar/actions/runs/") && strings.HasSuffix(p, "/artifacts"):
		var id int64
		fmt.Sscanf(strings.TrimPrefix(p, "/repos/17tayyy/kamar/actions/runs/"), "%d", &id)
		json.NewEncoder(w).Encode(map[string]any{"artifacts": g.artifacts[id]})
	case p == "/repos/17tayyy/kamar/releases" && g.releasesStatus != 0:
		http.Error(w, `{"message":"Resource not accessible by personal access token"}`, g.releasesStatus)
	case p == "/repos/17tayyy/kamar/releases":
		releases := g.releases
		if releases == nil {
			releases = []github.Release{}
		}
		json.NewEncoder(w).Encode(releases)
	case strings.HasPrefix(p, "/repos/17tayyy/kamar/releases/tags/"):
		i := slices.IndexFunc(g.releases, func(r github.Release) bool {
			return r.Tag == strings.TrimPrefix(p, "/repos/17tayyy/kamar/releases/tags/")
		})
		if i < 0 {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(g.releases[i])
	case strings.HasPrefix(p, "/repos/17tayyy/kamar/releases/assets/"):
		if r.Header.Get("Accept") != "application/octet-stream" {
			http.Error(w, "the file of a release comes with Accept: application/octet-stream", http.StatusUnsupportedMediaType)
			return
		}
		z, ok := g.zips[strings.TrimPrefix(p, "/repos/17tayyy/kamar/releases/assets/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(z)
	case strings.HasPrefix(p, "/repos/17tayyy/kamar/compare/"):
		status, ok := g.compare[strings.TrimPrefix(p, "/repos/17tayyy/kamar/compare/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"status": status})
	case strings.HasPrefix(p, "/zips/"):
		z, ok := g.zips[strings.TrimPrefix(p, "/zips/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(z)
	default:
		http.NotFound(w, r)
	}
}

// build adds a run of CI on branch at sha, green or red, with the build of version as its artifact when z is not nil.
func (g *fakeGitHub) build(id int64, branch, sha string, green bool, version string, z []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	run := github.Run{ID: id, Workflow: "ci", SHA: sha, Branch: branch, Event: "push", Status: "completed", Conclusion: "success",
		Created: time.Now().Add(time.Duration(id) * time.Minute)}
	if !green {
		run.Conclusion = "failure"
	}
	g.runs = append([]github.Run{run}, g.runs...)
	if z != nil {
		name := "kamar-" + version
		g.zips[name] = z
		g.artifacts[id] = []github.Artifact{{ID: id * 10, Name: name, Size: int64(len(z)), Download: g.srv.URL + "/zips/" + name}}
	}
}

// release adds a prerelease of CI at sha tagged build-<version>, with its zip under name when z is not nil, newer
// than those before.
func (g *fakeGitHub) release(id int64, sha, version, name string, z []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rel := github.Release{ID: id, Tag: "build-" + version, Target: sha, Prerelease: true, Created: time.Now().Add(time.Duration(id) * time.Minute)}
	if z != nil {
		key := fmt.Sprint(id * 10)
		g.zips[key] = z
		rel.Assets = []github.Asset{{ID: id * 10, Name: name, Size: int64(len(z)), URL: g.srv.URL + "/repos/17tayyy/kamar/releases/assets/" + key}}
	}
	g.releases = append([]github.Release{rel}, g.releases...)
}

func (g *fakeGitHub) downloads() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, h := range g.hits {
		if strings.HasPrefix(h, "/zips/") || strings.HasPrefix(h, "/repos/17tayyy/kamar/releases/assets/") {
			n++
		}
	}
	return n
}

func (g *fakeGitHub) requests() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.hits)
}

// script is a kamar that says it is of version, as a build's would.
func script(version string) []byte {
	return []byte("#!/bin/sh\necho \"kamar " + version + "\"\n")
}

// buildZip is the artifact CI keeps for version: the server's kamar, dist/ and SHA256SUMS; change alters it after
// the sums are taken.
func buildZip(t *testing.T, version string, change func(files map[string][]byte)) []byte {
	files := map[string][]byte{
		ServerBinary():            script(version),
		"dist/kamar-darwin-arm64": []byte("darwin " + version),
		"dist/kamar-linux-arm64":  []byte("linux arm " + version),
	}
	var names []string
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	var sums strings.Builder
	for _, name := range names {
		h := sha256.Sum256(files[name])
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(h[:]), name)
	}
	if change != nil {
		change(files)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, _ := zw.Create(name)
		w.Write(data)
	}
	w, _ := zw.Create("SHA256SUMS")
	w.Write([]byte(sums.String()))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fakeClock is the time of the updater and the queue, which only the test moves.
type fakeClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// fakeQueue is kamar's queue: what runs on kamar's server itself, whether the server is held and the whole queue
// paused and why, with what happened to them, and how many times the updater looked at what runs.
type fakeQueue struct {
	mu    sync.Mutex
	clock *fakeClock
	looks int
	// starting, when set, is what starts on the server as it is held, which shows up as running right after.
	starting int
	running  int
	other    int
	held     bool
	heldWhy  string
	heldAt   time.Time
	paused   bool
	why      string
	events   []string
}

func (q *fakeQueue) Here() (map[string]int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.looks++
	here := map[string]int{}
	if q.running > 0 {
		here[Tasks] = q.running
	}
	if q.other > 0 {
		here["merge"] = q.other
	}
	return here, nil
}

func (q *fakeQueue) Held() (bool, time.Time, string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.held, q.heldAt, q.heldWhy, nil
}

func (q *fakeQueue) Hold(why string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.held, q.heldWhy, q.heldAt = true, why, q.clock.now()
	q.events = append(q.events, fmt.Sprintf("held (%d running): %s", q.running+q.other, why))
	q.running += q.starting
	q.starting = 0
	return nil
}

func (q *fakeQueue) Release() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.held, q.heldWhy, q.heldAt = false, "", time.Time{}
	q.events = append(q.events, "released")
	return nil
}

func (q *fakeQueue) Paused() (bool, string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.paused, q.why, nil
}

func (q *fakeQueue) Pause(why string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.paused, q.why = true, why
	q.events = append(q.events, fmt.Sprintf("paused (%d running): %s", q.running, why))
	return nil
}

func (q *fakeQueue) Resume() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.paused, q.why = false, ""
	q.events = append(q.events, "resumed")
	return nil
}

func (q *fakeQueue) set(running int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.running = running
}

func (q *fakeQueue) setOther(n int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.other = n
}

func (q *fakeQueue) looked() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.looks
}

func (q *fakeQueue) busyNow() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.running + q.other
}

// state is whether the server is held, why, and what happened to the queue.
func (q *fakeQueue) state() (bool, string, []string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.held, q.heldWhy, slices.Clone(q.events)
}

// pause is whether the whole queue is paused, and why.
func (q *fakeQueue) pause() (bool, string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.paused, q.why
}

type rig struct {
	t        *testing.T
	clock    *fakeClock
	gh       *fakeGitHub
	q        *fakeQueue
	data     string
	exe      string
	settings config.Update
	mu       sync.Mutex
	said     []string
	restarts []int
}

// newRig is kamar serve at version oldSHA[:7], its program in a folder of its own, with dist/ of that version.
func newRig(t *testing.T) *rig {
	clock := &fakeClock{at: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	r := &rig{t: t, clock: clock, gh: newGitHub(t), q: &fakeQueue{clock: clock}, data: t.TempDir()}
	r.settings = config.Update{On: true, API: r.gh.srv.URL, Wait: "1h"}
	r.exe = filepath.Join(t.TempDir(), "kamar")
	if err := os.WriteFile(r.exe, script(oldSHA[:7]), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(r.data, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.data, "dist", "kamar-darwin-arm64"), []byte("darwin "+oldSHA[:7]), 0o755); err != nil {
		t.Fatal(err)
	}
	r.gh.build(1, "main", oldSHA, true, oldSHA[:7], buildZip(t, oldSHA[:7], nil))
	return r
}

// updater is the updater of the kamar of version that runs from the rig's program.
func (r *rig) updater(version string) *Updater {
	return &Updater{Data: r.data, Exe: r.exe, Version: version, Queue: r.q,
		Settings: func() config.Update {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.settings
		},
		Client: func(_ context.Context, s config.Update, _ github.Repo) (github.Client, error) {
			return github.Client{API: s.API}, nil
		},
		Say: func(line string) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.said = append(r.said, line)
			r.t.Log("kamar: " + line)
		},
		Restart: func() {
			n := r.q.busyNow()
			r.mu.Lock()
			defer r.mu.Unlock()
			r.restarts = append(r.restarts, n)
		},
		Poll: 10 * time.Millisecond, Settle: 10 * time.Millisecond, Startup: 300 * time.Millisecond, Probation: 50 * time.Millisecond,
		now: r.clock.now}
}

func (r *rig) restarted() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.restarts)
}

func (r *rig) saidAll() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.said, "\n")
}

func (r *rig) exeSays() string { return VersionOf(context.Background(), r.exe) }

func (r *rig) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(r.data, name))
	return string(b)
}

// newBuild makes the newest commit of main a green one, ahead of the one kamar runs, with its build.
func (r *rig) newBuild(z []byte) {
	r.gh.build(2, "main", newSHA, true, newSHA[:7], z)
	r.gh.mu.Lock()
	r.gh.compare[oldSHA[:7]+"..."+newSHA] = "ahead"
	r.gh.mu.Unlock()
}

// install has the kamar of oldSHA find and install the build of newSHA, with no task running.
func (r *rig) install() {
	r.t.Helper()
	r.newBuild(buildZip(r.t, newSHA[:7], nil))
	u := r.updater(oldSHA[:7])
	c, err := u.Check(context.Background())
	if err != nil || c == nil {
		r.t.Fatalf("Check = %v, %v; want the build of %s", c, err, newSHA[:7])
	}
	if restarted, err := u.Update(context.Background(), c); !restarted || err != nil {
		r.t.Fatalf("Update = %v, %v", restarted, err)
	}
}

func TestInstallsANewGreenBuild(t *testing.T) {
	r := newRig(t)
	r.install()
	if got := r.exeSays(); got != newSHA[:7] {
		t.Errorf("the program says kamar %q, want %s", got, newSHA[:7])
	}
	if got := VersionOf(context.Background(), r.exe+".prev"); got != oldSHA[:7] {
		t.Errorf("the program before, kept as .prev, says %q, want %s", got, oldSHA[:7])
	}
	if got := r.read("dist/kamar-darwin-arm64"); got != "darwin "+newSHA[:7] {
		t.Errorf("dist/kamar-darwin-arm64 = %q", got)
	}
	if got := r.read("dist/kamar-linux-arm64"); got != "linux arm "+newSHA[:7] {
		t.Errorf("dist/kamar-linux-arm64 = %q", got)
	}
	if got := r.restarted(); !slices.Equal(got, []int{0}) {
		t.Errorf("restarts, with the tasks running at each: %v, want one with none", got)
	}
	if _, err := os.Stat(filepath.Join(r.data, "update")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the downloaded build is left behind: %v", err)
	}
	held, why, _ := r.q.state()
	if !held || !strings.Contains(why, "updating itself to "+newSHA[:7]) {
		t.Errorf("the server, until the new kamar serves: held %v, %q", held, why)
	}
	if paused, _ := r.q.pause(); paused {
		t.Error("the update paused the whole queue")
	}

	// The new kamar starts, serves, and lets the server go on that the old one held.
	next := r.updater(newSHA[:7])
	if err := next.Started(); err != nil {
		t.Fatal(err)
	}
	next.Confirm(context.Background(), func(context.Context) error { return nil })
	if held, _, events := r.q.state(); held || events[len(events)-1] != "released" {
		t.Errorf("the server after the new kamar serves: held %v, %v", held, events)
	}
	st := next.Status()
	if st.Installed != newSHA[:7] || st.From != oldSHA[:7] || st.InstalledAt == nil || st.Trying != "" || st.Problem != "" {
		t.Errorf("status: %+v", st)
	}
	if !strings.Contains(r.saidAll(), "updated itself to "+newSHA[:7]+", from "+oldSHA[:7]) {
		t.Errorf("the log does not say it updated itself:\n%s", r.saidAll())
	}
	if c, err := next.Check(context.Background()); c != nil || err != nil {
		t.Errorf("the new kamar finds %v, %v to install", c, err)
	}
}

func TestLeavesAloneBuildsItShouldNotInstall(t *testing.T) {
	for name, add := range map[string]func(r *rig){
		"red": func(r *rig) {
			r.gh.build(2, "main", newSHA, false, newSHA[:7], buildZip(t, newSHA[:7], nil))
			r.gh.compare[oldSHA[:7]+"..."+newSHA] = "ahead"
		},
		"without an artifact": func(r *rig) {
			r.gh.build(2, "main", newSHA, true, "", nil)
			r.gh.compare[oldSHA[:7]+"..."+newSHA] = "ahead"
		},
		"older": func(r *rig) {
			r.gh.build(2, "main", newSHA, true, newSHA[:7], buildZip(t, newSHA[:7], nil))
			r.gh.compare[oldSHA[:7]+"..."+newSHA] = "behind"
		},
		"diverged": func(r *rig) {
			r.gh.build(2, "main", newSHA, true, newSHA[:7], buildZip(t, newSHA[:7], nil))
			r.gh.compare[oldSHA[:7]+"..."+newSHA] = "diverged"
		},
		"of another branch": func(r *rig) {
			r.gh.build(2, "feature", newSHA, true, newSHA[:7], buildZip(t, newSHA[:7], nil))
			r.gh.compare[oldSHA[:7]+"..."+newSHA] = "ahead"
		},
		"of another event": func(r *rig) {
			r.gh.build(2, "main", newSHA, true, newSHA[:7], buildZip(t, newSHA[:7], nil))
			r.gh.runs[0].Event = "pull_request"
			r.gh.compare[oldSHA[:7]+"..."+newSHA] = "ahead"
		},
		"while off": func(r *rig) {
			r.newBuild(buildZip(t, newSHA[:7], nil))
			r.settings.On = false
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			add(r)
			u := r.updater(oldSHA[:7])
			c, err := u.Check(context.Background())
			if c != nil || err != nil {
				t.Fatalf("Check = %+v, %v; want nothing to install", c, err)
			}
			if n := r.gh.downloads(); n != 0 {
				t.Errorf("%d downloads", n)
			}
			if got := r.exeSays(); got != oldSHA[:7] {
				t.Errorf("the program says %q", got)
			}
		})
	}
}

func TestRefusesSumsThatDoNotMatch(t *testing.T) {
	r := newRig(t)
	r.newBuild(buildZip(t, newSHA[:7], func(files map[string][]byte) {
		files[ServerBinary()] = append(files[ServerBinary()], []byte("echo planted\n")...)
	}))
	u := r.updater(oldSHA[:7])
	c, err := u.Check(context.Background())
	if c == nil || err != nil {
		t.Fatalf("Check = %v, %v", c, err)
	}
	restarted, err := u.Update(context.Background(), c)
	if restarted || err == nil || !strings.Contains(err.Error(), "does not match SHA256SUMS") {
		t.Fatalf("Update = %v, %v; want it refused for its sums", restarted, err)
	}
	t.Logf("refused: %v", err)
	if got := r.exeSays(); got != oldSHA[:7] {
		t.Errorf("the program says %q", got)
	}
	if _, err := os.Stat(r.exe + ".prev"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a .prev was made: %v", err)
	}
	if got := r.read("dist/kamar-darwin-arm64"); got != "darwin "+oldSHA[:7] {
		t.Errorf("dist changed: %q", got)
	}
	if len(r.restarted()) != 0 {
		t.Error("it restarted")
	}
	if paused, _, events := r.q.state(); paused {
		t.Errorf("the queue stays paused: %v", events)
	}
	if st := u.Status(); !strings.Contains(st.Problem, "does not match") || !slices.Contains(st.Failed, newSHA[:7]) {
		t.Errorf("status: %+v", st)
	}
	if c, _ := u.Check(context.Background()); c != nil {
		t.Errorf("it would try the same build again")
	}
	if n := r.gh.downloads(); n != 1 {
		t.Errorf("%d downloads, want 1", n)
	}
}

// newRelease has CI publish the build of newSHA as a prerelease of main, which comes after oldSHA.
func (r *rig) newRelease(z []byte) {
	r.gh.release(3, newSHA, newSHA[:7], "kamar-"+newSHA[:7]+".zip", z)
	r.gh.mu.Lock()
	r.gh.compare[oldSHA[:7]+"..."+newSHA] = "ahead"
	r.gh.mu.Unlock()
}

// withoutSums is the zip z without its SHA256SUMS.
func withoutSums(t *testing.T, z []byte) []byte {
	zr, err := zip.NewReader(bytes.NewReader(z), int64(len(z)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		if f.Name == "SHA256SUMS" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		w, _ := zw.Create(f.Name)
		io.Copy(w, rc)
		rc.Close()
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstallsTheNewestPrereleaseOfMain(t *testing.T) {
	r := newRig(t)
	// An artifact of a run before CI published prereleases, of a commit between both.
	r.gh.build(1, "main", "ccccccc3333333333333333333333333333333333", true, "ccccccc", buildZip(t, "ccccccc", nil))
	r.gh.release(2, "ddddddd4444444444444444444444444444444444", "ddddddd", "kamar-ddddddd.zip", buildZip(t, "ddddddd", nil))
	r.newRelease(buildZip(t, newSHA[:7], nil))
	u := r.updater(oldSHA[:7])
	c, err := u.Check(context.Background())
	if err != nil || c == nil {
		t.Fatalf("Check = %v, %v", c, err)
	}
	if c.Version != newSHA[:7] || c.Commit != newSHA || c.Asset.Name != "kamar-"+newSHA[:7]+".zip" || c.Artifact.Name != "" {
		t.Fatalf("Check = %+v; want the prerelease of %s", c, newSHA[:7])
	}
	if restarted, err := u.Update(context.Background(), c); !restarted || err != nil {
		t.Fatalf("Update = %v, %v", restarted, err)
	}
	if got := r.exeSays(); got != newSHA[:7] {
		t.Errorf("the program says kamar %q, want %s", got, newSHA[:7])
	}
	if got := r.read("dist/kamar-linux-arm64"); got != "linux arm "+newSHA[:7] {
		t.Errorf("dist/kamar-linux-arm64 = %q", got)
	}
	r.gh.mu.Lock()
	hits := slices.Clone(r.gh.hits)
	r.gh.mu.Unlock()
	if !slices.Contains(hits, "/repos/17tayyy/kamar/releases/assets/30") || slices.ContainsFunc(hits, func(h string) bool {
		return strings.HasPrefix(h, "/zips/") || strings.HasSuffix(h, "/artifacts")
	}) {
		t.Errorf("it did not take the build from the prerelease alone: %v", hits)
	}
	if c, err := r.updater(newSHA[:7]).Check(context.Background()); c != nil || err != nil {
		t.Errorf("the new kamar finds %v, %v to install", c, err)
	}
}

func TestInstallsTheNewestCommitThoughAnOlderOneWasPublishedLater(t *testing.T) {
	const midSHA = "ccccccc3333333333333333333333333333333333"
	r := newRig(t)
	r.gh.release(2, newSHA, newSHA[:7], "kamar-"+newSHA[:7]+".zip", buildZip(t, newSHA[:7], nil))
	// CI ran again on an older commit after, and published its build as the newest.
	r.gh.release(3, midSHA, midSHA[:7], "kamar-"+midSHA[:7]+".zip", buildZip(t, midSHA[:7], nil))
	r.gh.compare[oldSHA[:7]+"..."+midSHA] = "ahead"
	r.gh.compare[oldSHA[:7]+"..."+newSHA] = "ahead"
	r.gh.compare[midSHA+"..."+newSHA] = "ahead"
	r.gh.compare[midSHA[:7]+"..."+newSHA] = "ahead"
	for _, running := range []string{oldSHA[:7], midSHA[:7]} {
		c, err := r.updater(running).Check(context.Background())
		if err != nil || c == nil || c.Version != newSHA[:7] || c.Commit != newSHA {
			t.Errorf("the kamar of %s: Check = %+v, %v; want the build of %s", running, c, err, newSHA[:7])
		}
	}
	if c, err := r.updater(newSHA[:7]).Check(context.Background()); c != nil || err != nil {
		t.Errorf("the kamar of the newest commit finds %+v, %v to install", c, err)
	}
}

func TestTakesTheArtifactsWhenItCannotListTheReleases(t *testing.T) {
	r := newRig(t)
	r.gh.releasesStatus = http.StatusForbidden
	u := r.updater(oldSHA[:7])
	// The newest artifact is the build that runs.
	if c, err := u.Check(context.Background()); c != nil || err != nil {
		t.Errorf("Check = %+v, %v; want nothing to install", c, err)
	}
	r.newBuild(buildZip(t, newSHA[:7], nil))
	c, err := u.Check(context.Background())
	if err != nil || c == nil || c.Artifact.Name != "kamar-"+newSHA[:7] {
		t.Fatalf("Check = %+v, %v; want the artifact of %s", c, err, newSHA[:7])
	}
	if restarted, err := u.Update(context.Background(), c); !restarted || err != nil {
		t.Fatalf("Update = %v, %v", restarted, err)
	}
	if got := r.exeSays(); got != newSHA[:7] {
		t.Errorf("the program says kamar %q, want %s", got, newSHA[:7])
	}
}

func TestSaysWhyItCannotListTheReleasesWithoutArtifacts(t *testing.T) {
	r := newRig(t)
	r.gh.releasesStatus = http.StatusForbidden
	r.gh.mu.Lock()
	clear(r.gh.artifacts)
	r.gh.mu.Unlock()
	c, err := r.updater(oldSHA[:7]).Check(context.Background())
	if c != nil || err == nil || !strings.Contains(err.Error(), "listing the releases") {
		t.Errorf("Check = %+v, %v; want the error of the releases", c, err)
	}
}

func TestRefusesAPrereleaseWhoseSumsDoNotHold(t *testing.T) {
	for name, tc := range map[string]struct {
		zip  func(t *testing.T) []byte
		says string
	}{
		"without SHA256SUMS": {func(t *testing.T) []byte { return withoutSums(t, buildZip(t, newSHA[:7], nil)) }, "has no SHA256SUMS"},
		"with a sum that does not match": {func(t *testing.T) []byte {
			return buildZip(t, newSHA[:7], func(files map[string][]byte) {
				files["dist/kamar-darwin-arm64"] = []byte("planted")
			})
		}, "does not match SHA256SUMS"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.newRelease(tc.zip(t))
			u := r.updater(oldSHA[:7])
			c, err := u.Check(context.Background())
			if c == nil || err != nil {
				t.Fatalf("Check = %v, %v", c, err)
			}
			restarted, err := u.Update(context.Background(), c)
			if restarted || err == nil || !strings.Contains(err.Error(), tc.says) {
				t.Fatalf("Update = %v, %v; want it refused because it %s", restarted, err, tc.says)
			}
			t.Logf("refused: %v", err)
			if got := r.exeSays(); got != oldSHA[:7] {
				t.Errorf("the program says %q", got)
			}
			if got := r.read("dist/kamar-darwin-arm64"); got != "darwin "+oldSHA[:7] {
				t.Errorf("dist changed: %q", got)
			}
			if len(r.restarted()) != 0 {
				t.Error("it restarted")
			}
			if c, _ := u.Check(context.Background()); c != nil {
				t.Errorf("it would try the same build again")
			}
			if n := r.gh.downloads(); n != 1 {
				t.Errorf("%d downloads, want 1", n)
			}
		})
	}
}

func TestLeavesAloneReleasesThatAreNotBuildsOfMain(t *testing.T) {
	for name, add := range map[string]func(r *rig){
		"a release of a version": func(r *rig) {
			r.newRelease(buildZip(t, newSHA[:7], nil))
			r.gh.releases[0].Prerelease = false
		},
		"a draft": func(r *rig) {
			r.newRelease(buildZip(t, newSHA[:7], nil))
			r.gh.releases[0].Draft = true
		},
		"another tag": func(r *rig) {
			r.newRelease(buildZip(t, newSHA[:7], nil))
			r.gh.releases[0].Tag = "v" + newSHA[:7]
		},
		"without its zip": func(r *rig) {
			r.newRelease(nil)
		},
		"with the zip of another version": func(r *rig) {
			r.gh.release(3, newSHA, newSHA[:7], "kamar-ccccccc.zip", buildZip(t, newSHA[:7], nil))
			r.gh.compare[oldSHA[:7]+"..."+newSHA] = "ahead"
		},
		"of a commit its name does not start": func(r *rig) {
			r.newRelease(buildZip(t, newSHA[:7], nil))
			r.gh.releases[0].Target = "main"
		},
		"while following another branch": func(r *rig) {
			r.newRelease(buildZip(t, newSHA[:7], nil))
			r.settings.Branch = "feature"
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			add(r)
			u := r.updater(oldSHA[:7])
			if c, err := u.Check(context.Background()); c != nil || err != nil {
				t.Fatalf("Check = %+v, %v; want nothing to install", c, err)
			}
			if n := r.gh.downloads(); n != 0 {
				t.Errorf("%d downloads", n)
			}
		})
	}
}

func TestRefusesABuildWhoseKamarSaysAnotherVersion(t *testing.T) {
	r := newRig(t)
	r.newBuild(buildZip(t, newSHA[:7], nil))
	r.gh.zips["kamar-"+newSHA[:7]] = buildZip(t, "ccccccc", nil)
	u := r.updater(oldSHA[:7])
	c, _ := u.Check(context.Background())
	if _, err := u.Update(context.Background(), c); err == nil || !strings.Contains(err.Error(), "not kamar "+newSHA[:7]) {
		t.Fatalf("Update = %v", err)
	}
	if got := r.exeSays(); got != oldSHA[:7] {
		t.Errorf("the program says %q", got)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitLooks waits for the updater to look at the server through a whole round that started after now.
func (r *rig) waitLooks() {
	r.t.Helper()
	n := r.q.looked()
	waitFor(r.t, "the updater to look at the server again", func() bool { return r.q.looked() >= n+3 })
}

func TestWaitsWhileTasksRunAndCutsNone(t *testing.T) {
	r := newRig(t)
	r.newBuild(buildZip(t, newSHA[:7], nil))
	r.q.set(2)
	u := r.updater(oldSHA[:7])
	c, _ := u.Check(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := u.Update(context.Background(), c)
		done <- err
	}()
	waitFor(t, "the update to wait", func() bool { return u.Status().Waiting == newSHA[:7] })
	r.clock.add(59 * time.Minute)
	r.waitLooks()
	if held, _, events := r.q.state(); held || len(events) > 0 {
		t.Errorf("the server, while the patience lasts: held %v, %v", held, events)
	}
	if st := u.Status(); st.Here[Tasks] != 2 || st.WaitingSince == nil || st.HoldingSince != nil {
		t.Errorf("status while it waits: %+v", st)
	}
	if got := r.exeSays(); got != oldSHA[:7] || len(r.restarted()) > 0 {
		t.Fatalf("it installed while tasks ran: the program says %q, restarts %v", got, r.restarted())
	}
	r.q.set(1)
	r.waitLooks()
	if len(r.restarted()) > 0 {
		t.Fatal("it restarted with a task running")
	}
	r.q.set(0)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := r.restarted(); !slices.Equal(got, []int{0}) {
		t.Errorf("restarts, with the tasks running at each: %v", got)
	}
	_, _, events := r.q.state()
	t.Logf("the queue: %v", events)
	if len(events) != 1 || !strings.HasPrefix(events[0], "held (0 running)") {
		t.Errorf("the queue: %v; want the server held only once nothing ran there", events)
	}
	if !strings.Contains(r.saidAll(), "installs it once what runs on its server ends: 2 tasks") {
		t.Errorf("the log does not say it waits:\n%s", r.saidAll())
	}
}

func TestHoldsTheServerAfterItsPatienceAndLetsItGoOn(t *testing.T) {
	r := newRig(t)
	r.settings.Wait = "100ms"
	r.newBuild(buildZip(t, newSHA[:7], nil))
	r.q.set(1)
	u := r.updater(oldSHA[:7])
	c, _ := u.Check(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := u.Update(context.Background(), c)
		done <- err
	}()
	waitFor(t, "the update to wait", func() bool { return u.Status().Waiting == newSHA[:7] })
	r.clock.add(99 * time.Millisecond)
	r.waitLooks()
	if held, _, events := r.q.state(); held {
		t.Fatalf("the server is held before the patience ends: %v", events)
	}
	r.clock.add(time.Millisecond)
	waitFor(t, "the server to be held", func() bool { p, _, _ := r.q.state(); return p })
	_, why, _ := r.q.state()
	if !strings.Contains(why, "waits for 1 task to end to update itself to "+newSHA[:7]) {
		t.Errorf("why the server is held: %q", why)
	}
	if st := u.Status(); st.HoldingSince == nil {
		t.Errorf("the status does not say since when it holds the server: %+v", st)
	}
	r.clock.add(time.Minute)
	r.waitLooks()
	if len(r.restarted()) > 0 || r.exeSays() != oldSHA[:7] {
		t.Fatal("it installed with a task running")
	}
	r.q.set(0)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := r.restarted(); !slices.Equal(got, []int{0}) {
		t.Errorf("restarts: %v", got)
	}
	next := r.updater(newSHA[:7])
	if err := next.Started(); err != nil {
		t.Fatal(err)
	}
	next.Confirm(context.Background(), func(context.Context) error { return nil })
	held, _, events := r.q.state()
	t.Logf("the queue: %v", events)
	if held || len(events) != 2 || events[1] != "released" {
		t.Errorf("the server at the end: held %v, %v", held, events)
	}
	if !strings.Contains(r.saidAll(), "kamar's server still runs 1 task after 100ms: it starts nothing more there") {
		t.Errorf("the log:\n%s", r.saidAll())
	}
}

func TestHoldsTheServerOnlyUpToItsLongestHold(t *testing.T) {
	r := newRig(t)
	r.settings.Wait, r.settings.MaxHold = "0s", "150ms"
	r.newBuild(buildZip(t, newSHA[:7], nil))
	r.q.set(1)
	r.q.setOther(1)
	u := r.updater(oldSHA[:7])
	c, _ := u.Check(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := u.Update(context.Background(), c)
		done <- err
	}()
	waitFor(t, "the server to be held", func() bool { h, _, _ := r.q.state(); return h })
	r.clock.add(149 * time.Millisecond)
	r.waitLooks()
	if held, _, events := r.q.state(); !held {
		t.Fatalf("the server goes on before its longest hold: %v", events)
	}
	r.clock.add(time.Millisecond)
	waitFor(t, "the log to say the server goes on past the longest hold", func() bool {
		return strings.Contains(r.saidAll(), "kamar's server still runs 1 merge, 1 task after holding it for 150ms: it goes on starting tasks and conversations")
	})
	if _, _, events := r.q.state(); !slices.Contains(events, "released") {
		t.Fatalf("the server is not let go past the longest hold: %v", events)
	}
	r.clock.add(time.Hour)
	r.waitLooks()
	if held, _, events := r.q.state(); held || len(r.restarted()) > 0 {
		t.Fatalf("past its longest hold: held %v, %v, restarts %v", held, events, r.restarted())
	}
	if st := u.Status(); st.Waiting != newSHA[:7] || st.HoldingSince != nil {
		t.Errorf("status past the longest hold: %+v", st)
	}
	r.q.set(0)
	r.q.setOther(0)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	_, _, events := r.q.state()
	t.Logf("the queue: %v", events)
	if got := r.restarted(); !slices.Equal(got, []int{0}) {
		t.Errorf("restarts: %v", got)
	}
	if len(events) != 3 || !strings.HasPrefix(events[2], "held (0 running)") {
		t.Errorf("the queue: %v; want the server held once more, only once nothing ran there", events)
	}
}

func TestLetsGoOfAHoldWhenSomethingStartsPastTheLongestHold(t *testing.T) {
	r := newRig(t)
	r.settings.Wait, r.settings.MaxHold = "0s", "0s"
	r.newBuild(buildZip(t, newSHA[:7], nil))
	r.q.set(1)
	u := r.updater(oldSHA[:7])
	c, _ := u.Check(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := u.Update(ctx, c)
		done <- err
	}()
	waitFor(t, "the server to go on past the longest hold", func() bool {
		_, _, events := r.q.state()
		return slices.Contains(events, "released")
	})
	r.q.mu.Lock()
	r.q.running, r.q.starting = 0, 1
	r.q.mu.Unlock()
	waitFor(t, "the server to go on again", func() bool {
		h, _, events := r.q.state()
		return !h && len(events) == 4
	})
	_, _, events := r.q.state()
	t.Logf("the queue: %v", events)
	if !strings.HasPrefix(events[2], "held (0 running)") || events[3] != "released" {
		t.Errorf("the queue: %v; want the server held with nothing running, then let go once a task started", events)
	}
	if len(r.restarted()) > 0 {
		t.Fatal("it restarted with a task running")
	}
	cancel()
	<-done
}

func TestAnUpdateCountsAHoldItFindsForItsLongestHold(t *testing.T) {
	r := newRig(t)
	r.settings.Wait, r.settings.MaxHold = "1h", "100ms"
	r.newBuild(buildZip(t, newSHA[:7], nil))
	r.q.set(1)
	r.q.Hold("kamar is updating itself to " + newSHA[:7])
	r.q.mu.Lock()
	r.q.heldAt = r.clock.now().Add(-time.Minute)
	r.q.mu.Unlock()
	u := r.updater(oldSHA[:7])
	c, _ := u.Check(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := u.Update(ctx, c)
		done <- err
	}()
	waitFor(t, "the hold it found to end past the longest hold", func() bool { h, _, _ := r.q.state(); return !h })
	cancel()
	<-done
}

func TestTheNewKamarLetsGoOfItsHoldThoughAnotherUpdateWaits(t *testing.T) {
	r := newRig(t)
	r.install()
	held, why, _ := r.q.state()
	if !held {
		t.Fatal("the install left the server unheld")
	}
	next := r.updater(newSHA[:7])
	next.Started()
	next.setWaiting("ccccccc", time.Now())
	next.Confirm(context.Background(), func(context.Context) error { return nil })
	if held, _, events := r.q.state(); held {
		t.Errorf("the hold %q the old kamar left stays while another update waits: %v", why, events)
	}
}

func TestResumesTheQueueAKamarBeforePausedToUpdateItself(t *testing.T) {
	r := newRig(t)
	why := "kamar is updating itself to " + newSHA[:7]
	r.q.Pause(why)
	if err := saveState(r.data, State{Paused: why, Trying: &Attempt{Version: newSHA[:7], Previous: oldSHA[:7], At: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	next := r.updater(newSHA[:7])
	next.Started()
	next.Confirm(context.Background(), func(context.Context) error { return nil })
	if paused, _ := r.q.pause(); paused {
		t.Errorf("the queue a kamar before paused stays paused: %v", r.q.events)
	}
}

func TestLeavesAQueueTheUserPausedPaused(t *testing.T) {
	r := newRig(t)
	r.q.Pause("")
	r.q.events = nil
	r.install()
	next := r.updater(newSHA[:7])
	next.Started()
	next.Confirm(context.Background(), func(context.Context) error { return nil })
	if paused, _ := r.q.pause(); !paused {
		t.Errorf("the queue the user paused was resumed: %v", r.q.events)
	}
}

func TestLetsTheServerGoOnWhenTheInstallFails(t *testing.T) {
	r := newRig(t)
	r.newBuild(buildZip(t, newSHA[:7], nil))
	u := r.updater(oldSHA[:7])
	c, _ := u.Check(context.Background())
	r.gh.mu.Lock()
	delete(r.gh.zips, "kamar-"+newSHA[:7])
	r.gh.mu.Unlock()
	if _, err := u.Update(context.Background(), c); err == nil {
		t.Fatal("the download of a missing zip did not fail")
	}
	if held, _, events := r.q.state(); held || !slices.Equal(events[1:], []string{"released"}) {
		t.Errorf("the server: held %v, %v", held, events)
	}
	if st := u.Status(); slices.Contains(st.Failed, newSHA[:7]) {
		t.Error("a download that failed marks the build as one never to install")
	}
}

func TestRollsBackAVersionThatDoesNotServe(t *testing.T) {
	r := newRig(t)
	r.install()
	next := r.updater(newSHA[:7])
	if err := next.Started(); err != nil {
		t.Fatal(err)
	}
	next.Confirm(context.Background(), func(context.Context) error { return errors.New("connection refused") })
	if got := r.restarted(); len(got) != 2 {
		t.Fatalf("restarts: %v; want the install's and the rollback's", got)
	}
	checkRolledBack(t, r, "did not answer within 300ms")

	// The old kamar starts again: it resumes the queue, and never installs that version again.
	old := r.updater(oldSHA[:7])
	if err := old.Started(); err != nil {
		t.Fatal(err)
	}
	old.Confirm(context.Background(), func(context.Context) error { return nil })
	if paused, _, events := r.q.state(); paused {
		t.Errorf("the queue stays paused: %v", events)
	}
	before := r.gh.downloads()
	if c, err := old.Check(context.Background()); c != nil || err != nil {
		t.Errorf("Check after the rollback = %+v, %v", c, err)
	}
	if r.gh.downloads() != before {
		t.Error("it downloaded the failed version again")
	}
	if !strings.Contains(r.saidAll(), "kamar does not install "+newSHA[:7]+" again") {
		t.Errorf("the log:\n%s", r.saidAll())
	}
}

func TestRollsBackAVersionSystemdRestartsAgainAndAgain(t *testing.T) {
	r := newRig(t)
	r.install()
	next := r.updater(newSHA[:7])
	for i := 1; i <= 3; i++ {
		if err := next.Started(); err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
	}
	if err := next.Started(); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("the fourth start: %v; want it rolled back", err)
	}
	checkRolledBack(t, r, "started 4 times in a row")
}

func TestRollsBackAVersionThatStopsBeforeServing(t *testing.T) {
	r := newRig(t)
	r.install()
	next := r.updater(newSHA[:7])
	next.Started()
	if err := next.Failed(errors.New("opening the database: no such column")); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("Failed = %v", err)
	}
	checkRolledBack(t, r, "no such column")
}

func TestKeepsAVersionThatServedWhenItStopsLater(t *testing.T) {
	r := newRig(t)
	r.install()
	next := r.updater(newSHA[:7])
	next.Started()
	next.Confirm(context.Background(), func(context.Context) error { return nil })
	if err := next.Failed(errors.New("interrupt")); err != nil {
		t.Fatalf("Failed = %v", err)
	}
	if got := r.exeSays(); got != newSHA[:7] {
		t.Errorf("the program says %q", got)
	}
}

// serveOnce starts u, sees it answer and stops it, as a restart by hand within its trial does.
func serveOnce(t *testing.T, u *Updater) {
	t.Helper()
	if err := u.Started(); err != nil {
		t.Fatal(err)
	}
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	u.Confirm(stopped, func(context.Context) error { return nil })
}

func TestAVersionThatServedKeepsAFailedRestart(t *testing.T) {
	r := newRig(t)
	r.install()
	next := r.updater(newSHA[:7])
	serveOnce(t, next)
	if err := next.Started(); err != nil {
		t.Fatal(err)
	}
	if err := next.Failed(errors.New("--listen 127.0.0.1:7473: address already in use")); err != nil {
		t.Fatalf("Failed = %v; want it kept", err)
	}
	if got := r.exeSays(); got != newSHA[:7] {
		t.Fatalf("after one failed restart, the program says %q", got)
	}
	said := r.saidAll()
	t.Logf("kamar said:\n%s", said)
	if !strings.Contains(said, "address already in use") || !strings.Contains(said, "served before, so kamar keeps it") {
		t.Errorf("the log does not say the failure and why kamar keeps the version:\n%s", said)
	}
	// The next start serves: the failure no longer counts.
	serveOnce(t, next)
	for i := 1; i <= 2; i++ {
		next.Started()
		if err := next.Failed(errors.New("address already in use")); err != nil {
			t.Fatalf("failure %d after it served again: %v", i, err)
		}
	}
	if got := r.exeSays(); got != newSHA[:7] {
		t.Errorf("the program says %q", got)
	}
}

func TestAVersionThatNeverServedRollsBackOnItsFirstFailure(t *testing.T) {
	r := newRig(t)
	r.install()
	next := r.updater(newSHA[:7])
	next.Started()
	if err := next.Failed(errors.New("address already in use")); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("Failed = %v; want it rolled back", err)
	}
	checkRolledBack(t, r, "address already in use")
	if said := r.saidAll(); !strings.Contains(said, "stopped before it ever served") {
		t.Errorf("the log does not say why:\n%s", said)
	}
}

func TestAVersionThatServedRollsBackAfterFailuresInARow(t *testing.T) {
	r := newRig(t)
	r.install()
	next := r.updater(newSHA[:7])
	serveOnce(t, next)
	for i := 1; i <= 2; i++ {
		next.Started()
		if err := next.Failed(errors.New("address already in use")); err != nil {
			t.Fatalf("failure %d: %v", i, err)
		}
	}
	next.Started()
	if err := next.Failed(errors.New("address already in use")); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("the third failure in a row: %v; want it rolled back", err)
	}
	checkRolledBack(t, r, "failed 3 starts in a row")
}

func checkRolledBack(t *testing.T, r *rig, why string) {
	t.Helper()
	if got := r.exeSays(); got != oldSHA[:7] {
		t.Errorf("after the rollback, the program says %q, want %s", got, oldSHA[:7])
	}
	if got := r.read("dist/kamar-darwin-arm64"); got != "darwin "+oldSHA[:7] {
		t.Errorf("after the rollback, dist/kamar-darwin-arm64 = %q", got)
	}
	st := r.updater(oldSHA[:7]).Status()
	t.Logf("status: %+v", st)
	if !strings.Contains(st.Problem, why) || !strings.Contains(st.Problem, "rolled back to "+oldSHA[:7]) || !slices.Contains(st.Failed, newSHA[:7]) {
		t.Errorf("status: %+v", st)
	}
	if !strings.Contains(r.saidAll(), "rolled back to "+oldSHA[:7]+": kamar "+newSHA[:7]) {
		t.Errorf("the log:\n%s", r.saidAll())
	}
}

func TestOnlyWarnsWhenItCannotWriteItsProgram(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	r := newRig(t)
	r.newBuild(buildZip(t, newSHA[:7], nil))
	dir := filepath.Dir(r.exe)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	u := r.updater(oldSHA[:7])
	for range 3 {
		if c, err := u.Check(context.Background()); c != nil || err != nil {
			t.Fatalf("Check = %+v, %v", c, err)
		}
	}
	said := r.saidAll()
	t.Logf("kamar said:\n%s", said)
	if strings.Count(said, "kamar cannot update itself") != 1 || !strings.Contains(said, "ExecStart") || !strings.Contains(said, filepath.Join(".local", "bin", "kamar")) {
		t.Errorf("want it said once, with what to change:\n%s", said)
	}
	if n := r.gh.requests(); n != 0 {
		t.Errorf("%d requests to GitHub", n)
	}
	if got := r.exeSays(); got != oldSHA[:7] {
		t.Errorf("the program says %q", got)
	}
	if st := u.Status(); !strings.Contains(st.Problem, "cannot update itself") {
		t.Errorf("status: %+v", st)
	}
}

func TestDoesNotUpdateABuildOfNoCommit(t *testing.T) {
	r := newRig(t)
	r.newBuild(buildZip(t, newSHA[:7], nil))
	u := r.updater("dev")
	if c, err := u.Check(context.Background()); c != nil || err != nil {
		t.Fatalf("Check = %+v, %v", c, err)
	}
	if r.gh.requests() != 0 {
		t.Error("it asked GitHub")
	}
}

func TestRestartsOfAVersionThatServedDoNotRollItBack(t *testing.T) {
	r := newRig(t)
	r.install()
	next := r.updater(newSHA[:7])
	served, cancel := context.WithCancel(context.Background())
	cancel()
	for i := 1; i <= 5; i++ {
		if err := next.Started(); err != nil {
			t.Fatalf("start %d, after it served: %v", i, err)
		}
		// It serves, and is restarted by hand within its trial.
		next.Confirm(served, func(context.Context) error { return nil })
	}
	if got := r.exeSays(); got != newSHA[:7] {
		t.Fatalf("after five restarts that each served, the program says %q", got)
	}
	for i := 1; i <= 3; i++ {
		if err := next.Started(); err != nil {
			t.Fatalf("start %d without serving: %v", i, err)
		}
	}
	if err := next.Started(); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("the fourth start in a row without serving: %v; want it rolled back", err)
	}
	checkRolledBack(t, r, "started 4 times in a row")
}

func TestWaitsLongerBeforeTryingAFailedUpdateAgain(t *testing.T) {
	r := newRig(t)
	r.newBuild(buildZip(t, newSHA[:7], nil))
	u := r.updater(oldSHA[:7])
	c, _ := u.Check(context.Background())
	r.gh.mu.Lock()
	delete(r.gh.zips, "kamar-"+newSHA[:7])
	r.gh.mu.Unlock()
	if u.attempt(context.Background(), c) {
		t.Fatal("it restarted without the build")
	}
	for range 3 {
		u.attempt(context.Background(), c)
	}
	_, _, events := r.q.state()
	if n := r.gh.downloads(); n != 1 || len(events) != 2 {
		t.Errorf("right after a failure: %d downloads, the queue %v; want one try", n, events)
	}
	first := u.retry.at
	if wait := time.Until(first); wait < 4*time.Minute || wait > 5*time.Minute {
		t.Errorf("the next try in %s, want the interval, 5m", wait)
	}
	u.retry.at = time.Now()
	u.attempt(context.Background(), c)
	if n := r.gh.downloads(); n != 2 {
		t.Errorf("%d downloads once the wait passed, want 2", n)
	}
	if wait := time.Until(u.retry.at); wait < 9*time.Minute || wait > 10*time.Minute {
		t.Errorf("after two failures, the next try in %s, want twice as long, 10m", wait)
	}
	if n := strings.Count(r.saidAll(), "updating kamar to "+newSHA[:7]); n != 1 {
		t.Errorf("the error is said %d times, want once:\n%s", n, r.saidAll())
	}
}

// tokenUpdater is the updater of the kamar of oldSHA whose Client gives a new token on every call, token-1, token-2
// and so on, as kamar's renewed GitHub tokens are, with the tokens it gave in order.
func (r *rig) tokenUpdater() (*Updater, func() []string) {
	u := r.updater(oldSHA[:7])
	r.gh.mu.Lock()
	r.gh.refuse = func(_, token string) bool { return token == "" }
	r.gh.mu.Unlock()
	var mu sync.Mutex
	var given []string
	u.Client = func(_ context.Context, s config.Update, _ github.Repo) (github.Client, error) {
		mu.Lock()
		defer mu.Unlock()
		given = append(given, fmt.Sprintf("token-%d", len(given)+1))
		return github.Client{API: s.API, Token: given[len(given)-1]}, nil
	}
	return u, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(given)
	}
}

func TestDownloadsWithATokenAskedForThen(t *testing.T) {
	r := newRig(t)
	r.newBuild(buildZip(t, newSHA[:7], nil))
	u, given := r.tokenUpdater()
	c, err := u.Check(context.Background())
	if c == nil || err != nil {
		t.Fatalf("Check = %v, %v", c, err)
	}
	search := given()[len(given())-1]
	// The token of the search expired while kamar waited for the tasks.
	r.gh.mu.Lock()
	r.gh.refuse = func(path, token string) bool { return token == "" || token == search }
	r.gh.mu.Unlock()
	if restarted, err := u.Update(context.Background(), c); !restarted || err != nil {
		t.Fatalf("Update = %v, %v; want it installed with a token asked for when it downloads", restarted, err)
	}
	if got := r.exeSays(); got != newSHA[:7] {
		t.Errorf("the program says %q, want %s", got, newSHA[:7])
	}
	if n := r.gh.downloads(); n != 1 {
		t.Errorf("%d downloads, want 1", n)
	}
	t.Logf("tokens given: %v; the search used %s", given(), search)
}

func TestAsksForAnotherTokenOnceWhenTheDownloadGets401(t *testing.T) {
	for name, tc := range map[string]struct {
		refused   int
		installed bool
		downloads int
	}{
		"the first download token": {refused: 1, installed: true, downloads: 2},
		"every token from then on": {refused: 100, installed: false, downloads: 2},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.newBuild(buildZip(t, newSHA[:7], nil))
			u, given := r.tokenUpdater()
			c, err := u.Check(context.Background())
			if c == nil || err != nil {
				t.Fatalf("Check = %v, %v", c, err)
			}
			refused := map[string]bool{}
			for _, tok := range given() {
				refused[tok] = true
			}
			for i := 1; i <= tc.refused; i++ {
				refused[fmt.Sprintf("token-%d", len(given())+i)] = true
			}
			r.gh.mu.Lock()
			r.gh.refuse = func(path, token string) bool { return token == "" || refused[token] }
			r.gh.mu.Unlock()
			restarted, err := u.Update(context.Background(), c)
			t.Logf("Update = %v, %v; tokens given: %v", restarted, err, given())
			if restarted != tc.installed || (err == nil) != tc.installed {
				t.Fatalf("Update = %v, %v; want installed %v", restarted, err, tc.installed)
			}
			if !tc.installed && !strings.Contains(err.Error(), "401") {
				t.Errorf("the error does not say GitHub answered 401: %v", err)
			}
			if want := map[bool]string{true: newSHA[:7], false: oldSHA[:7]}[tc.installed]; r.exeSays() != want {
				t.Errorf("the program says %q, want %s", r.exeSays(), want)
			}
			if n := r.gh.downloads(); n != tc.downloads {
				t.Errorf("%d downloads, want %d", n, tc.downloads)
			}
			if st := u.Status(); slices.Contains(st.Failed, newSHA[:7]) {
				t.Error("a download refused for its token marks the build as one never to install")
			}
		})
	}
}

func TestOnlyTheFirstStartOfANewVersionJustUpdated(t *testing.T) {
	r := newRig(t)
	r.install()
	next := r.updater(newSHA[:7])
	if next.JustUpdated() {
		t.Error("the new version just updated before it started")
	}
	next.Started()
	if !next.JustUpdated() {
		t.Error("the first start of the new version did not just update")
	}
	next.Started()
	if next.JustUpdated() {
		t.Error("a second start on trial, as after a crash, still says it just updated")
	}
	if r.updater(oldSHA[:7]).JustUpdated() {
		t.Error("another version says it just updated")
	}
}
