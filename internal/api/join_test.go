package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/upgrade"
)

func TestAnotherComputerJoinsWithOneCommand(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Version = "abc1234"
	if code, _ := k.do("POST", "/api/machines/join", `{"name":"Work laptop"}`); code != http.StatusOK {
		t.Fatalf("asking for the command = %d", code)
	}
	_, body := k.do("POST", "/api/machines/join", `{"name":"laptop"}`)
	i := strings.Index(body, "/api/join/")
	if i < 0 || !strings.Contains(body, "curl -fsSL '") || !strings.Contains(body, "| sh") {
		t.Fatalf("the command = %s", body)
	}
	code := body[i+len("/api/join/") : i+len("/api/join/")+32]
	get := func(path string) (int, string, http.Header) {
		res, err := http.Get(k.url + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}
	status, script, _ := get("/api/join/" + code)
	if status != http.StatusOK || !strings.Contains(script, "code='"+code+"'") || !strings.Contains(script, `"$bin/kamar" worker join`) {
		t.Fatalf("the script = %d %s", status, script)
	}
	os.MkdirAll(filepath.Join(k.s.Data, "dist"), 0o755)
	os.WriteFile(filepath.Join(k.s.Data, "dist", "kamar-darwin-arm64"), []byte("mac kamar"), 0o755)
	status, bin, h := get("/api/join/" + code + "/kamar?platform=darwin/arm64")
	if status != http.StatusOK || bin != "mac kamar" || h.Get("X-Kamar-Version") != "abc1234" || h.Get("X-Kamar-Sha256") == "" {
		t.Errorf("kamar for a Mac = %d %q %v", status, bin, h)
	}
	if status, _, _ := get("/api/join/" + code + "/kamar?platform=windows/386"); status != http.StatusBadRequest {
		t.Errorf("a platform kamar does not run on = %d", status)
	}
	if got := k.s.platforms(); len(got) != 2 || got[1] != "darwin/arm64" {
		t.Errorf("the platforms the server has kamar for = %v", got)
	}
	res, err := http.Post(k.url+"/api/join/"+code+"/config", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(cfg), `"machine":"laptop"`) || !strings.Contains(string(cfg), `"token":"kamar_`) {
		t.Fatalf("joining = %d %s", res.StatusCode, cfg)
	}
	if ms, _ := k.s.Store.Machines(); len(ms) != 1 || ms[0].Name != "laptop" {
		t.Errorf("the computers = %+v", ms)
	}
	if res, _ := http.Post(k.url+"/api/join/"+code+"/config", "", nil); res.StatusCode != http.StatusGone {
		t.Errorf("the code works twice: %d", res.StatusCode)
	}
	if status, _, _ := get("/api/join/" + code); status != http.StatusGone {
		t.Errorf("the script after joining = %d", status)
	}
	if status, _, _ := get("/api/join/nope"); status != http.StatusGone {
		t.Errorf("a code kamar never gave = %d", status)
	}
}

// Without Cloudflare Access the command carries no Access key, and says so, so that the app does not warn of one.
func TestTheCommandToJoinSaysWhetherItCarriesAnAccessKey(t *testing.T) {
	k := setup(t)
	k.pair()
	code, body := k.do("POST", "/api/machines/join", `{"name":"laptop"}`)
	if code != http.StatusOK || !strings.Contains(body, `"access":false`) || strings.Contains(body, "CF-Access") {
		t.Errorf("the command without Access = %d %s", code, body)
	}
}

// The script runs on the new computer, so these run it: against this server, in a home folder of its own.
func TestTheJoinScriptSaysWhyThereIsNoKamarAndInstallsNothing(t *testing.T) {
	for name, c := range map[string]struct {
		program func(context.Context, string) (string, error)
		want    string
	}{
		"no kamar for its system": {func(_ context.Context, p string) (string, error) {
			return "", upgrade.NoProgram{Platform: p, Why: "it runs kamar abc1234, not a release"}
		}, "kamar: kamar's server has no kamar for plan9/mips: it runs kamar abc1234, not a release"},
		"GitHub does not answer": {func(context.Context, string) (string, error) {
			return "", errors.New("kamar's server could not bring kamar v1.0.0 for a Mac: no route to host")
		}, "kamar: kamar's server could not bring kamar v1.0.0 for a Mac: no route to host"},
	} {
		t.Run(name, func(t *testing.T) {
			k := setup(t)
			k.pair()
			k.s.Program = c.program
			script := joinScriptOf(t, k)
			// uname says another system than the server's, so that the server has to look for its kamar.
			out, home, err := runJoin(t, script, nil)
			if err == nil {
				t.Errorf("the script ended well: %s", out)
			}
			want := strings.Replace(c.want, "plan9/mips", otherPlatform, 1)
			if !strings.Contains(out, want) || !strings.Contains(out, "nothing was installed") {
				t.Errorf("the script says %q, want %q", out, want)
			}
			if left, _ := os.ReadDir(filepath.Join(home, ".local", "bin")); len(left) != 0 {
				t.Errorf("it left %v", left)
			}
		})
	}
}

func TestTheJoinScriptInstallsKamarWhereItIsAsked(t *testing.T) {
	k := setup(t)
	k.pair()
	theirs := filepath.Join(t.TempDir(), "kamar")
	if err := os.WriteFile(theirs, []byte("#!/bin/sh\necho \"$0 $1 $2\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	k.s.Program = func(context.Context, string) (string, error) { return theirs, nil }
	script := joinScriptOf(t, k)
	out, home, err := runJoin(t, script, nil)
	if want := filepath.Join(home, ".local", "bin", "kamar") + " worker join"; err != nil || !strings.Contains(out, want) {
		t.Errorf("the script = %v %q, want it to run %q", err, out, want)
	}
	dir := filepath.Join(t.TempDir(), "my tools")
	out, home, err = runJoin(t, script, []string{"KAMAR_INSTALL_DIR=" + dir})
	if want := filepath.Join(dir, "kamar") + " worker join"; err != nil || !strings.Contains(out, want) {
		t.Errorf("the script = %v %q, want it to run %q", err, out, want)
	}
	if _, err := os.Stat(filepath.Join(home, ".local", "bin")); err == nil {
		t.Error("it made ~/.local/bin too")
	}
}

// A computer that hears of a kamar the server does not have yet would try to update to it in vain.
func TestTheServerSaysOnlyTheKamarItHas(t *testing.T) {
	k, _, token := outdatedDesk(t, "")
	k.s.Version = "v1.2.0"
	has := false
	var brings []string
	k.s.HasProgram = func(p string) bool { return has && p == otherPlatform }
	k.s.BringProgram = func(p string) { brings = append(brings, p) }
	asks := func(version string) claimAnswer {
		return k.claim(token, strings.Replace(deskAsks(version, 1, true), `"`+platform+`"`, `"`+otherPlatform+`"`, 1))
	}
	if got := asks("v1.1.0"); got.Updating || slices.Contains(got.Platforms, otherPlatform) || !slices.Equal(brings, []string{otherPlatform}) {
		t.Errorf("without its kamar, the server says it has that of %v, holds the computer %v, and brings %v", got.Platforms, got.Updating, brings)
	}
	has = true
	if got := asks("v1.1.0"); !got.Updating || !slices.Contains(got.Platforms, otherPlatform) {
		t.Errorf("with its kamar, the server says it has that of %v, holds the computer %v", got.Platforms, got.Updating)
	}
	has, brings = false, nil
	if asks("v1.2.0"); len(brings) != 0 {
		t.Errorf("for a computer that is up to date it brings %v", brings)
	}
}

var otherPlatform = map[bool]string{true: "linux/arm64", false: "darwin/arm64"}[runtime.GOOS == "darwin"]

func joinScriptOf(t *testing.T, k *kit) string {
	t.Helper()
	_, body := k.do("POST", "/api/machines/join", `{"name":"laptop"}`)
	i := strings.Index(body, "/api/join/")
	if i < 0 {
		t.Fatalf("the command = %s", body)
	}
	res, err := http.Get(k.url + body[i:i+len("/api/join/")+32])
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

// runJoin runs the script as on a computer of otherPlatform, and returns what it said and its home folder.
func runJoin(t *testing.T, script string, env []string) (string, string, error) {
	t.Helper()
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl here")
	}
	home, bin := t.TempDir(), t.TempDir()
	system, processor := "Darwin", "arm64"
	if strings.HasPrefix(otherPlatform, "linux") {
		system = "Linux"
	}
	uname := "#!/bin/sh\ncase $1 in -s) echo " + system + " ;; -m) echo " + processor + " ;; esac\n"
	if err := os.WriteFile(filepath.Join(bin, "uname"), []byte(uname), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + bin + ":" + os.Getenv("PATH")}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), home, err
}
