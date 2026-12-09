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
	if !machineName.MatchString(in.Name) {
		fail(w, http.StatusBadRequest, errors.New("name the computer with letters, digits, spaces, dots, dashes or underscores, up to 40"))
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
bin="$HOME/.local/bin"
mkdir -p "$bin"
echo "kamar: fetching kamar for $os/$arch"
curl -fsSL%s "$server/api/join/$code/kamar?platform=$os/$arch" -o "$bin/kamar.new"
chmod 755 "$bin/kamar.new"
mv "$bin/kamar.new" "$bin/kamar"
KAMAR_ACCESS_ID=%s KAMAR_ACCESS_SECRET=%s "$bin/kamar" worker join "$server" "$code"
`, shellQuote(s.publicBase(r)), shellQuote(code), headers, shellQuote(accessID), shellQuote(accessSecret))
}

// joinBinary gives the new computer the kamar for its system and processor, while its code works.
func (s *Server) joinBinary(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.joining.get(r.PathValue("code"), false); !ok {
		fail(w, http.StatusGone, errors.New("this command no longer works: ask for a new one in kamar"))
		return
	}
	s.serveKamar(w, r.URL.Query().Get("platform"))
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
	if ms, err := s.Store.Machines(); err == nil {
		for _, m := range ms {
			if strings.EqualFold(m.Name, machine) && m.Device != device.ID {
				_ = s.Store.RemoveDevice(m.Device)
			}
		}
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

// platforms are the systems kamar's server has kamar for: its own and the ones in its dist folder.
func (s *Server) platforms() []string {
	out := []string{platform}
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

// serveKamar sends kamar for a platform, this kamar's own program when it is this one's, with its version and digest.
func (s *Server) serveKamar(w http.ResponseWriter, p string) {
	path := ""
	if p == "" || p == platform {
		exe, err := os.Executable()
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		path, p = exe, platform
	} else if platformName.MatchString(p) {
		path = filepath.Join(s.distDir(), "kamar-"+strings.Replace(p, "/", "-", 1))
	} else {
		fail(w, http.StatusBadRequest, fmt.Errorf("kamar runs on linux or darwin, amd64 or arm64, not %q", p))
		return
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusNotFound, fmt.Errorf("kamar's server has no kamar for %s", p))
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	sum := ""
	if k, ok := kamarSums.Load(path); ok && k.(kamarFile).mod.Equal(info.ModTime()) {
		sum = k.(kamarFile).sum
	} else {
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		sum = hex.EncodeToString(h.Sum(nil))
		kamarSums.Store(path, kamarFile{sum: sum, mod: info.ModTime()})
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Kamar-Version", s.Version)
	w.Header().Set("X-Kamar-Platform", p)
	w.Header().Set("X-Kamar-Sha256", sum)
	_, _ = io.Copy(w, f)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
