package scripts

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeCosign stands in for cosign verify-blob. Its bundles are two lines, the identity that signed and the sha256 of
// what it signed; it accepts one when that identity matches --certificate-identity-regexp, the issuer is GitHub's and
// the sha256 is that of the blob, and logs how it was called.
const fakeCosign = `#!/bin/sh
echo "cosign $*" >> "$FAKE/cosign.log"
[ "$1" = verify-blob ] || exit 2
shift
while [ $# -gt 1 ]; do
	case $1 in
	--bundle) bundle=$2; shift 2 ;;
	--certificate-identity-regexp) identity=$2; shift 2 ;;
	--certificate-oidc-issuer) issuer=$2; shift 2 ;;
	*) echo "unknown flag $1"; exit 2 ;;
	esac
done
[ "$issuer" = https://token.actions.githubusercontent.com ] || { echo "error: wrong issuer $issuer"; exit 1; }
sed -n 1p "$bundle" | grep -Eq "$identity" || { echo "error: none of the expected identities matched"; exit 1; }
[ "$(sed -n 2p "$bundle")" = "$(sha256sum "$1" | cut -d ' ' -f 1)" ] || { echo "error: invalid signature when validating ASN.1 encoded signature"; exit 1; }
echo Verified OK`

const tag = "v1.2.3"

// release is a fake GitHub with one release of owner/kamar, whose files are in dir: kamar for every system, a kamar
// that prints its version, SHA256SUMS and its bundle, signed by release.yml at the tag.
type release struct {
	dir, fake, install string
	server             *httptest.Server
}

func newRelease(t *testing.T) *release {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("install.sh runs on a Unix shell")
	}
	// Reading the script makes go test's cache depend on it, since it does not see what a test runs.
	if _, err := os.ReadFile("../install.sh"); err != nil {
		t.Fatal(err)
	}
	r := &release{dir: t.TempDir(), fake: t.TempDir()}
	r.install = filepath.Join(r.fake, "home", "bin")
	download := filepath.Join(r.dir, "owner", "kamar", "releases", "download", tag)
	os.MkdirAll(download, 0o755)
	os.MkdirAll(filepath.Join(r.fake, "bin"), 0o755)
	if err := os.WriteFile(filepath.Join(r.fake, "bin", "cosign"), []byte(fakeCosign+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var sums strings.Builder
	sums.WriteString("# kamar " + tag + "\n")
	for _, p := range []string{"linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64"} {
		body := "#!/bin/sh\necho kamar " + tag + "\n"
		r.write(t, "kamar-"+p, body)
		fmt.Fprintf(&sums, "%s  kamar-%s\n", digest(body), p)
	}
	r.write(t, "SHA256SUMS", sums.String())
	r.sign(t, "https://github.com/owner/kamar/.github/workflows/release.yml@refs/tags/"+tag)

	files := http.FileServer(http.Dir(r.dir))
	r.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/owner/kamar/releases/latest":
			http.Redirect(w, req, "/owner/kamar/releases/tag/"+tag, http.StatusFound)
		case "/owner/kamar/releases/tag/" + tag:
			fmt.Fprintln(w, "release "+tag)
		default:
			files.ServeHTTP(w, req)
		}
	}))
	t.Cleanup(r.server.Close)
	return r
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// write leaves name among the files of the release.
func (r *release) write(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, "owner", "kamar", "releases", "download", tag, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *release) read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.dir, "owner", "kamar", "releases", "download", tag, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// sign signs the release's SHA256SUMS as identity, the workflow that ran.
func (r *release) sign(t *testing.T, identity string) {
	t.Helper()
	r.write(t, "SHA256SUMS.sigstore.json", identity+"\n"+digest(r.read(t, "SHA256SUMS"))+"\n")
}

func (r *release) run(t *testing.T, env ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", "../install.sh")
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(r.fake, "bin")+":"+os.Getenv("PATH"), "FAKE="+r.fake,
		"HOME="+filepath.Join(r.fake, "home"), "KAMAR_GITHUB="+r.server.URL, "KAMAR_REPO=owner/kamar",
		"KAMAR_INSTALL_DIR="+r.install, "KAMAR_VERSION=", "KAMAR_COSIGN=")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *release) cosignLog() string {
	b, _ := os.ReadFile(filepath.Join(r.fake, "cosign.log"))
	return string(b)
}

// installed returns what kamar in the install folder says it is, or "" when there is none.
func (r *release) installed(t *testing.T) string {
	t.Helper()
	path := filepath.Join(r.install, "kamar")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return versionOf(t, path)
}

// old leaves a kamar that says it is kamar old in the install folder, which a refused install has to leave alone.
func (r *release) old(t *testing.T) {
	t.Helper()
	os.MkdirAll(r.install, 0o755)
	if err := os.WriteFile(filepath.Join(r.install, "kamar"), []byte("#!/bin/sh\necho kamar old\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestInstallChecksTheSignatureAndTheChecksum(t *testing.T) {
	r := newRelease(t)
	r.old(t)
	out, err := r.run(t)
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if got := r.installed(t); got != "kamar "+tag {
		t.Errorf("installed kamar says %q, want kamar %s\n%s", got, tag, out)
	}
	for _, want := range []string{
		"downloading kamar-" + runtime.GOOS + "-",
		"checking the signature of SHA256SUMS: signed by release.yml of owner/kamar, at " + tag,
		"checking the checksum of kamar-",
		"installed owner/kamar " + tag + " for " + runtime.GOOS + "-",
		"as " + filepath.Join(r.install, "kamar") + ", its signature and checksum checked",
		"is not on your PATH",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	// The signature is checked for the release's workflow at the tag, with GitHub's issuer, wherever the files come from.
	identity := `^https://github\.com/owner/kamar/\.github/workflows/release\.yml@refs/(tags/v1\.2\.3|heads/main)$`
	if log := r.cosignLog(); !strings.Contains(log, "--certificate-identity-regexp "+identity+" --certificate-oidc-issuer https://token.actions.githubusercontent.com") {
		t.Errorf("cosign was called as:\n%s", log)
	}
	if _, err := os.Stat(filepath.Join(r.install, ".kamar.new")); err == nil {
		t.Error("install.sh left .kamar.new behind")
	}
}

func TestInstallTakesTheReleaseAsked(t *testing.T) {
	r := newRelease(t)
	if out, err := r.run(t, "KAMAR_VERSION="+tag); err != nil || r.installed(t) != "kamar "+tag {
		t.Fatalf("install %s: %v\n%s", tag, err, out)
	}
	out, err := r.run(t, "KAMAR_VERSION=v9.9.9")
	if err == nil || !strings.Contains(out, "could not download") || !strings.Contains(out, "nothing was installed") {
		t.Errorf("a release that does not exist: %v\n%s", err, out)
	}
	out, err = r.run(t, "KAMAR_VERSION=v1;rm")
	if err == nil || !strings.Contains(out, "has characters a release tag does not take") {
		t.Errorf("a tag with a ;: %v\n%s", err, out)
	}
}

// The files of a release signed for another version, such as a pre-release of workflow_dispatch, which release.yml
// signs on main, are not taken for the version asked.
func TestInstallRefusesAnotherVersionsFiles(t *testing.T) {
	for _, identity := range []string{
		"https://github.com/owner/kamar/.github/workflows/release.yml@refs/heads/main",
		"https://github.com/owner/kamar/.github/workflows/release.yml@refs/tags/" + tag,
	} {
		r := newRelease(t)
		r.old(t)
		r.write(t, "SHA256SUMS", strings.Replace(r.read(t, "SHA256SUMS"), "# kamar "+tag, "# kamar v0.0.0-test.1", 1))
		r.sign(t, identity)
		out, err := r.run(t)
		if err == nil || !strings.Contains(out, `SHA256SUMS was signed for another version: its first line is not "# kamar `+tag+`"`) ||
			!strings.Contains(out, "nothing was installed") {
			t.Errorf("signed by %s for v0.0.0-test.1: %v\n%s", identity, err, out)
		}
		if got := r.installed(t); got != "kamar old" {
			t.Errorf("after refusing, kamar says %q, want kamar old", got)
		}
	}
}

// A workflow_dispatch release is signed by release.yml on main, and is installed too.
func TestInstallTakesAReleaseSignedOnMain(t *testing.T) {
	r := newRelease(t)
	r.sign(t, "https://github.com/owner/kamar/.github/workflows/release.yml@refs/heads/main")
	if out, err := r.run(t); err != nil || r.installed(t) != "kamar "+tag {
		t.Fatalf("install: %v\n%s", err, out)
	}
}

func TestInstallRefusesABadChecksum(t *testing.T) {
	r := newRelease(t)
	r.old(t)
	file := "kamar-" + runtime.GOOS + "-" + runtime.GOARCH
	r.write(t, file, "#!/bin/sh\necho kamar tampered\n")
	out, err := r.run(t)
	if err == nil || !strings.Contains(out, "the checksum of "+file+" does not match SHA256SUMS") ||
		!strings.Contains(out, "nothing was installed") {
		t.Errorf("a build that is not the one SHA256SUMS names: %v\n%s", err, out)
	}
	if got := r.installed(t); got != "kamar old" {
		t.Errorf("after refusing, kamar says %q, want kamar old", got)
	}
}

func TestInstallRefusesABadSignature(t *testing.T) {
	r := newRelease(t)
	r.old(t)
	// Someone who replaces a build and its line in SHA256SUMS cannot sign it again.
	file := "kamar-" + runtime.GOOS + "-" + runtime.GOARCH
	body := "#!/bin/sh\necho kamar tampered\n"
	r.write(t, file, body)
	r.write(t, "SHA256SUMS", "# kamar "+tag+"\n"+digest(body)+"  "+file+"\n")
	out, err := r.run(t)
	if err == nil || !strings.Contains(out, "the signature of SHA256SUMS does not match") ||
		!strings.Contains(out, "invalid signature") || !strings.Contains(out, "nothing was installed") {
		t.Errorf("SHA256SUMS changed after it was signed: %v\n%s", err, out)
	}
	if got := r.installed(t); got != "kamar old" {
		t.Errorf("after refusing, kamar says %q, want kamar old", got)
	}
}

func TestInstallRefusesAnotherSigner(t *testing.T) {
	for _, identity := range []string{
		"https://github.com/someone/kamar/.github/workflows/release.yml@refs/tags/" + tag, // a fork
		"https://github.com/owner/kamar/.github/workflows/ci.yml@refs/tags/" + tag,        // another workflow
		"https://github.com/owner/kamar/.github/workflows/release.yml@refs/tags/v1.2.4",   // another tag
		"https://github.com/owner/kamar/.github/workflows/release.yml@refs/pull/7/merge",  // a pull request
		"https://github.com/owner/kamar/.github/workflows/release.yml@refs/heads/other",   // another branch
		"https://github.com/owner/kamar/.github/workflows/release.yml@refs/heads/main2",   // a branch named like main
	} {
		r := newRelease(t)
		r.sign(t, identity)
		out, err := r.run(t)
		if err == nil || !strings.Contains(out, "the signature of SHA256SUMS does not match") || r.installed(t) != "" {
			t.Errorf("signed by %s: %v\n%s", identity, err, out)
		}
	}
}

// withWget runs install.sh against the fake GitHub over TLS, served by handler, with wget and no curl. Its wget logs
// how it was called, takes the test's certificate, and, as busybox's does, knows no --https-only.
func (r *release) withWget(t *testing.T, handler http.Handler) (out, log string, err error) {
	t.Helper()
	real, lookErr := exec.LookPath("wget")
	if lookErr != nil {
		t.Skip("no wget on this computer")
	}
	tls := httptest.NewTLSServer(handler)
	t.Cleanup(tls.Close)
	// Only the tools install.sh and the fake cosign use, so that there is no curl.
	tools := filepath.Join(r.fake, "tools")
	os.MkdirAll(tools, 0o755)
	for _, name := range []string{"sh", "uname", "mktemp", "rm", "sed", "grep", "awk", "cut", "tr", "tail", "head",
		"sha256sum", "mkdir", "chmod", "cp", "mv", "cat"} {
		path, lookErr := exec.LookPath(name)
		if lookErr != nil {
			t.Skipf("no %s on this computer", name)
		}
		os.Remove(filepath.Join(tools, name))
		if err := os.Symlink(path, filepath.Join(tools, name)); err != nil {
			t.Fatal(err)
		}
	}
	wget := "#!/bin/sh\necho \"wget $*\" >> \"$FAKE/wget.log\"\n" +
		"case \" $* \" in *\" --https-only \"*) echo \"wget: unrecognized option: https-only\" >&2; exit 1 ;; esac\n" +
		"exec " + real + " --no-check-certificate \"$@\"\n"
	if err := os.WriteFile(filepath.Join(tools, "wget"), []byte(wget), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err = r.run(t, "PATH="+filepath.Join(r.fake, "bin")+":"+tools, "KAMAR_GITHUB="+tls.URL)
	b, _ := os.ReadFile(filepath.Join(r.fake, "wget.log"))
	return out, strings.TrimSpace(string(b)), err
}

// Without curl, install.sh downloads with wget: the latest release, then the build, SHA256SUMS and its signature.
func TestInstallWithWgetOnly(t *testing.T) {
	r := newRelease(t)
	out, log, err := r.withWget(t, r.server.Config.Handler)
	if err != nil || r.installed(t) != "kamar "+tag {
		t.Fatalf("install with wget: %v\n%s\nwget:\n%s", err, out, log)
	}
	if lines := strings.Split(log, "\n"); len(lines) != 4 || !strings.Contains(lines[0], "/releases/latest") {
		t.Errorf("wget was called as:\n%s", log)
	}
}

// wget follows a redirect to http, which curl's --proto refuses: install.sh refuses it from what wget shows.
func TestInstallWithWgetRefusesARedirectToHTTP(t *testing.T) {
	r := newRelease(t)
	r.old(t)
	file := "/kamar-" + runtime.GOOS + "-" + runtime.GOARCH
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, file) {
			http.Redirect(w, req, r.server.URL+req.URL.Path, http.StatusFound)
			return
		}
		r.server.Config.Handler.ServeHTTP(w, req)
	})
	out, log, err := r.withWget(t, handler)
	if err == nil || !strings.Contains(out, "sent the download to "+r.server.URL+"/owner/kamar/releases/download/"+tag+file+", which is not https") ||
		!strings.Contains(out, "could not download") || !strings.Contains(out, "nothing was installed") {
		t.Errorf("a redirect to http: %v\n%s\nwget:\n%s", err, out, log)
	}
	if got := r.installed(t); got != "kamar old" {
		t.Errorf("after refusing, kamar says %q, want kamar old", got)
	}
}
