package upgrade_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/upgrade"
)

// macKamar stands for the kamar for a Mac of a release: it says what it is asked, and joins with its code.
const macKamar = `#!/bin/sh
echo "kamar v1.0.0 for a Mac: $1 $2"
curl -fsS -X POST "$3/api/join/$4/config" >"$HOME/joined"
`

// A server that install.sh put on Linux has no kamar for a Mac: with the command of Settings, a Mac joins all the same.
func TestAMacJoinsAServerInstalledFromARelease(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("the server of this test is not a Mac")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl here")
	}
	u, downloads := upgrade.ServerOfARelease(t, macKamar, "")
	s := serve(t, u)
	out, home, err := s.join("laptop")
	t.Logf("the Mac says:\n%s", out)
	if err != nil || !strings.Contains(out, "kamar: fetching kamar for darwin/arm64\nkamar v1.0.0 for a Mac: worker join\n") {
		t.Fatalf("joining: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(home, ".local", "bin", "kamar")); string(got) != macKamar {
		t.Errorf("it installed %q", got)
	}
	var joined struct{ Machine, Token string }
	if b, _ := os.ReadFile(filepath.Join(home, "joined")); json.Unmarshal(b, &joined) != nil || joined.Machine != "laptop" || !strings.HasPrefix(joined.Token, "kamar_") {
		t.Errorf("the server did not take it as laptop: %q", joined.Machine)
	}
	before := downloads()
	if before == 0 {
		t.Error("the kamar of the Mac did not come from the release")
	}
	if _, _, err := s.join("another laptop"); err != nil || downloads() != before {
		t.Errorf("for a second Mac: %v, and it downloaded %d files", err, downloads()-before)
	}
}

func TestAMacInstallsNothingThatTheReleaseDidNotSign(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("the server of this test is not a Mac")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl here")
	}
	u, _ := upgrade.ServerOfARelease(t, macKamar, "#!/bin/sh\necho planted\n")
	out, home, err := serve(t, u).join("laptop")
	t.Logf("the Mac says:\n%s", out)
	if err == nil || !strings.Contains(out, "does not match SHA256SUMS") || !strings.Contains(out, "nothing was installed") || strings.Contains(out, "planted") {
		t.Errorf("joining: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(home, ".local", "bin")); len(left) != 0 {
		t.Errorf("it left %v", left)
	}
}

type server struct {
	t          *testing.T
	url, token string
}

// serve is kamar's server with the kamars of u, for the computers of the user.
func serve(t *testing.T, u *upgrade.Updater) server {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg, err := config.Open(filepath.Join(t.TempDir(), "kamar.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := st.AddDevice("phone")
	if err != nil {
		t.Fatal(err)
	}
	s := &api.Server{Store: st, Data: u.Data, Config: cfg, Tools: &mcp.Server{Store: st, Config: cfg}, Version: u.Version,
		Program: u.Program, HasProgram: u.HasProgram, BringProgram: u.BringProgram}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return server{t, srv.URL, token}
}

// join runs the command that Settings gives for a new computer as a Mac would, and returns what it says and its home
// folder.
func (s server) join(name string) (string, string, error) {
	s.t.Helper()
	req, _ := http.NewRequest("POST", s.url+"/api/machines/join", strings.NewReader(`{"name":"`+name+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	var given struct{ Command string }
	if json.Unmarshal(body, &given) != nil || given.Command == "" {
		s.t.Fatalf("asking for the command = %d %s", res.StatusCode, body)
	}
	home, bin := s.t.TempDir(), s.t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "uname"), []byte("#!/bin/sh\ncase $1 in -s) echo Darwin ;; -m) echo arm64 ;; esac\n"), 0o755); err != nil {
		s.t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", given.Command)
	cmd.Env = []string{"HOME=" + home, "PATH=" + bin + ":" + os.Getenv("PATH")}
	out, err := cmd.CombinedOutput()
	return string(out), home, err
}
