package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/access"
	"github.com/17tayyy/kamar/internal/upgrade"
)

// Another computer of the user's, such as a Mac, joins kamar with one command: the app asks for it, and the command
// fetches the kamar for that computer, connects it and brings kamar's plugin for Claude Code.

// joinFor is how long the command to connect a computer works.
const joinFor = 30 * time.Minute

type joining struct {
	machine string
	expires time.Time
}

type joins struct {
	mu sync.Mutex
	m  map[string]joining
}

func (j *joins) add(code string, machine string, now time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.m == nil {
		j.m = map[string]joining{}
	}
	for c, x := range j.m {
		if now.After(x.expires) {
			delete(j.m, c)
		}
	}
	j.m[code] = joining{machine: machine, expires: now.Add(joinFor)}
}

// get is the computer a code joins, while the code works; take also ends it.
func (j *joins) get(code string, take bool) (string, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	x, ok := j.m[code]
	if !ok || time.Now().After(x.expires) {
		delete(j.m, code)
		return "", false
	}
	if take {
		delete(j.m, code)
	}
	return x.machine, true
}

// startJoin gives the command that connects another computer, named as the user names it. Behind Access, only the
// user signed in can ask, not a computer with the service token, and the command carries that token so that the
// new computer gets through Access too.
func (s *Server) startJoin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := checkMachineName(in.Name); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	headers := ""
	if s.Access != nil {
		id, ok := access.From(r.Context())
		if !ok || !id.Person() {
			fail(w, http.StatusForbidden, errors.New("only you, signed in through Cloudflare Access, can connect another computer"))
			return
		}
		st, ok := readServiceToken()
		if !ok {
			fail(w, http.StatusConflict, errors.New("kamar keeps no service token for your computers yet: connect one from the desktop app first"))
			return
		}
		headers = " -H " + shellQuote("CF-Access-Client-Id: "+st.ID) + " -H " + shellQuote("CF-Access-Client-Secret: "+st.Secret)
	}
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	code := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
	s.joining.add(code, in.Name, time.Now())
	url := s.publicBase(r) + "/api/join/" + code
	reply(w, http.StatusOK, map[string]any{
		"command": "curl -fsSL" + headers + " " + shellQuote(url) + " | sh",
		"expires": time.Now().Add(joinFor),
		// access says the command carries the Access key of the user's computers, which the app warns of.
		"access": headers != "",
	})
}

// publicBase is the address the user reaches kamar at, as the request came: through Access, it is HTTPS.
func (s *Server) publicBase(r *http.Request) string {
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	scheme := "http"
	if s.Access != nil || r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + host
}

// joinScript is the script the command runs on the new computer: it fetches the kamar for that system and processor
// and has it connect the computer, with the code.
func (s *Server) joinScript(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if _, ok := s.joining.get(code, false); !ok {
		http.Error(w, "echo 'kamar: this command no longer works; ask for a new one in kamar, Settings, Computers' >&2; exit 1", http.StatusGone)
		return
	}
	headers, accessID, accessSecret := "", "", ""
	if s.Access != nil {
		if st, ok := readServiceToken(); ok {
			headers = " -H " + shellQuote("CF-Access-Client-Id: "+st.ID) + " -H " + shellQuote("CF-Access-Client-Secret: "+st.Secret)
			accessID, accessSecret = st.ID, st.Secret
		}
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, `#!/bin/sh
# kamar for this computer, connected to kamar's server, with kamar's plugin for Claude Code.
set -eu
server=%s
code=%s
case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) echo "kamar: kamar does not run on $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "kamar: kamar does not run on a $(uname -m) processor" >&2; exit 1 ;;
esac
# As install.sh, it goes in KAMAR_INSTALL_DIR when it is set.
bin="${KAMAR_INSTALL_DIR:-$HOME/.local/bin}"
mkdir -p "$bin"
echo "kamar: fetching kamar for $os/$arch"
new="$bin/.kamar.new"
trap 'rm -f "$new"' EXIT
status=$(curl -sSL%s -o "$new" -w '%%{http_code}' "$server/api/join/$code/kamar?platform=$os/$arch") || {
  echo "kamar: could not bring kamar from $server; nothing was installed" >&2
  exit 1
}
if [ "$status" != 200 ]; then
  # kamar's server says why in a line of its own; what stands in front of it, such as a proxy, answers with a page.
  case "$(head -n 1 "$new" | cut -c 1-7)" in
    "kamar: ") head -n 1 "$new" >&2 ;;
    *) echo "kamar: $server answered $status instead of kamar" >&2 ;;
  esac
  echo "kamar: nothing was installed" >&2
  exit 1
fi
chmod 755 "$new"
mv "$new" "$bin/kamar"
KAMAR_ACCESS_ID=%s KAMAR_ACCESS_SECRET=%s "$bin/kamar" worker join "$server" "$code"
`, shellQuote(s.publicBase(r)), shellQuote(code), headers, shellQuote(accessID), shellQuote(accessSecret))
}

// joinBinary gives the new computer the kamar for its system and processor, while its code works, or says why not in a
// line that the script shows as it comes.
func (s *Server) joinBinary(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.joining.get(r.PathValue("code"), false); !ok {
		http.Error(w, "kamar: this command no longer works: ask for a new one in kamar, Settings, Computers", http.StatusGone)
		return
	}
	if status, err := s.serveKamar(w, r); err != nil {
		http.Error(w, "kamar: "+strings.ReplaceAll(err.Error(), "\n", " "), status)
	}
}

// joinConfig connects the new computer, once: it gets its own token, as a computer of the user's, and the code ends.
func (s *Server) joinConfig(w http.ResponseWriter, r *http.Request) {
	machine, ok := s.joining.get(r.PathValue("code"), true)
	if !ok {
		fail(w, http.StatusGone, errors.New("this command no longer works: ask for a new one in kamar"))
		return
	}
	device, token, err := s.Store.AddDevice(machine + " (worker)")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.replaceMachine(device.ID, machine); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.Store.SetMachine(device.ID, machine, 0); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]string{"machine": machine, "token": token})
}

var platformName = regexp.MustCompile(`^(linux|darwin)/(amd64|arm64)$`)

// distDir is where kamar's server keeps kamar for the systems it does not run on itself, such as macOS, which its
// deploy brings next to it.
func (s *Server) distDir() string { return filepath.Join(s.Data, "dist") }

// platforms are the systems kamar's server has the kamar of its version for: its own, the ones in its dist folder and
// those it brought from its release. Those it could bring do not count until it does: a computer that heard of one the
// server cannot reach would try to update in vain.
func (s *Server) platforms() []string {
	out := []string{platform}
	if s.HasProgram != nil {
		for _, p := range upgrade.Platforms {
			if p != platform && s.HasProgram(p) {
				out = append(out, p)
			}
		}
		return out
	}
	entries, _ := os.ReadDir(s.distDir())
	for _, e := range entries {
		if p, ok := strings.CutPrefix(e.Name(), "kamar-"); ok {
			if p = strings.Replace(p, "-", "/", 1); platformName.MatchString(p) && p != platform {
				out = append(out, p)
			}
		}
	}
	return out
}

type kamarFile struct {
	sum string
	mod time.Time
}

var kamarSums sync.Map

// serveKamar sends the kamar for the platform r asks for, this kamar's own program when it is this one's, with its
// version and digest. When it has none to send, it writes nothing and returns why, with the status to answer.
func (s *Server) serveKamar(w http.ResponseWriter, r *http.Request) (int, error) {
	p := r.URL.Query().Get("platform")
	path := ""
	var err error
	switch {
	case p == "" || p == platform:
		if path, err = os.Executable(); err != nil {
			return http.StatusInternalServerError, err
		}
		p = platform
	case !platformName.MatchString(p):
		return http.StatusBadRequest, fmt.Errorf("kamar runs on linux or darwin, amd64 or arm64, not %q", p)
	case s.Program != nil:
		if path, err = s.Program(r.Context(), p); err != nil {
			if none := (upgrade.NoProgram{}); errors.As(err, &none) {
				return http.StatusNotFound, err
			}
			// Not 502, which a proxy such as Cloudflare's answers with a page of its own.
			return http.StatusInternalServerError, err
		}
	default:
		path = filepath.Join(s.distDir(), "kamar-"+strings.Replace(p, "/", "-", 1))
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return http.StatusNotFound, fmt.Errorf("kamar's server has no kamar for %s", p)
	}
	if err != nil {
		return http.StatusInternalServerError, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return http.StatusInternalServerError, err
	}
	sum := ""
	if k, ok := kamarSums.Load(path); ok && k.(kamarFile).mod.Equal(info.ModTime()) {
		sum = k.(kamarFile).sum
	} else {
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return http.StatusInternalServerError, err
		}
		sum = hex.EncodeToString(h.Sum(nil))
		kamarSums.Store(path, kamarFile{sum: sum, mod: info.ModTime()})
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return http.StatusInternalServerError, err
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Kamar-Version", s.Version)
	w.Header().Set("X-Kamar-Platform", p)
	w.Header().Set("X-Kamar-Sha256", sum)
	_, _ = io.Copy(w, f)
	return http.StatusOK, nil
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
