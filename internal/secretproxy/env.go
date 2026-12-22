package secretproxy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/proc"
)

// MarkerPrefix is what every marker starts with.
const MarkerPrefix = "kamar_secret_"

// Also has the proxy take the markers of another run, such as the one whose setup made this run's worktree ready, as
// its own. The markers of a run are always the same on a computer: what a setup wrote of them still works when the
// task goes on.
func (p *Proxy) Also(id string) error {
	if p == nil {
		return nil
	}
	key, err := markerKey(p.keyFile)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.secrets {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(id + "\x00" + s.Name))
		m := MarkerPrefix + hex.EncodeToString(mac.Sum(nil))[:40]
		if !slices.Contains(s.markers, m) {
			s.markers = append(s.markers, m)
		}
		if p.markers[s.Name] == "" {
			p.markers[s.Name] = m
		}
	}
	return nil
}

func markerKey(file string) ([]byte, error) {
	key, err := os.ReadFile(file)
	if err == nil && len(key) == 32 {
		return key, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key = make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "marker-*.tmp")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(key)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return nil, err
	}
	// The first of two tasks that start at once makes it, and the other reads it.
	if err := os.Link(tmp.Name(), file); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	if key, err = os.ReadFile(file); err == nil && len(key) != 32 {
		err = errors.New(file + " is not a key of markers")
	}
	return key, err
}

// Markers are what a run gets in place of each secret, by name.
func (p *Proxy) Markers() map[string]string {
	if p == nil {
		return nil
	}
	return p.markers
}

// Direct are the variables that take a process of kamar's own, started by a run's agent, off the proxy.
func Direct() map[string]string {
	out := map[string]string{}
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "SSL_CERT_FILE"} {
		out[k] = ""
	}
	return out
}

// Env is what a run gets in its environment: the marker of each secret under its name, the proxy, and its certificate
// authority where curl, Git, Go, Node.js, Python and others look for it.
func (p *Proxy) Env() []string {
	if p == nil {
		return nil
	}
	var env []string
	for name, m := range p.markers {
		env = append(env, name+"="+m)
	}
	slices.Sort(env)
	at := "http://" + p.ln.Addr().String()
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		env = append(env, k+"="+at)
	}
	// What a test starts on this computer is reached as ever, unless a secret goes there.
	var local []string
	for _, h := range []string{"localhost", "127.0.0.1", "::1"} {
		if !slices.ContainsFunc(p.secrets, func(s *route) bool {
			return slices.ContainsFunc(s.targets, func(t string) bool { u, err := url.Parse(t); return err == nil && u.Hostname() == h })
		}) {
			local = append(local, h)
		}
	}
	for _, k := range []string{"NO_PROXY", "no_proxy"} {
		env = append(env, k+"="+strings.Join(local, ","))
	}
	bundle := filepath.Join(p.dir, "bundle.pem")
	for _, k := range []string{"SSL_CERT_FILE", "CURL_CA_BUNDLE", "GIT_SSL_CAINFO", "REQUESTS_CA_BUNDLE", "PIP_CERT", "AWS_CA_BUNDLE", "CARGO_HTTP_CAINFO"} {
		env = append(env, k+"="+bundle)
	}
	ca := filepath.Join(p.dir, "ca.pem")
	// Node.js reads the proxy of its environment only when told to.
	return append(env, "NODE_EXTRA_CA_CERTS="+ca, "DENO_CERT="+ca, "NODE_USE_ENV_PROXY=1")
}

// systemRoots are where systems keep the certificate authorities they trust, in one file.
var systemRoots = []string{"/etc/ssl/certs/ca-certificates.crt", "/etc/pki/tls/certs/ca-bundle.crt", "/etc/ssl/ca-bundle.pem",
	"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem", "/etc/ssl/cert.pem"}

// makeCA makes the proxy's certificate authority and writes its certificate, never its key: alone, and in a bundle with
// those the system trusts.
func (p *Proxy) makeCA(data string) error {
	var err error
	if p.key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
		return err
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "kamar task proxy"}, NotBefore: now.Add(-time.Hour),
		NotAfter: now.AddDate(0, 1, 0), IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &p.key.PublicKey, p.key)
	if err != nil {
		return err
	}
	if p.ca, err = x509.ParseCertificate(der); err != nil {
		return err
	}
	sweep(data)
	if p.dir, err = os.MkdirTemp(data, fmt.Sprintf("ca-%d-", os.Getpid())); err != nil {
		return err
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	var roots []byte
	for _, f := range append([]string{os.Getenv("SSL_CERT_FILE")}, systemRoots...) {
		if f == "" {
			continue
		}
		if roots, err = os.ReadFile(f); err == nil {
			break
		}
	}
	extra, _ := os.ReadFile(os.Getenv("NODE_EXTRA_CA_CERTS"))
	err = errors.Join(os.WriteFile(filepath.Join(p.dir, "ca.pem"), slices.Concat(ca, extra), 0o600),
		os.WriteFile(filepath.Join(p.dir, "bundle.pem"), slices.Concat(ca, extra, []byte("\n"), roots), 0o600))
	if err != nil {
		os.RemoveAll(p.dir)
	}
	return err
}

// sweep removes the certificates a process no longer running left.
func sweep(data string) {
	dirs, _ := filepath.Glob(filepath.Join(data, "ca-*-*"))
	for _, d := range dirs {
		pid, _, _ := strings.Cut(strings.TrimPrefix(filepath.Base(d), "ca-"), "-")
		if n, err := strconv.Atoi(pid); err == nil && n != os.Getpid() && !proc.Alive(n) {
			_ = os.RemoveAll(d)
		}
	}
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	return n
}

// certificate is the one a tunnel's client sees, of the host it asked the proxy for.
func (p *Proxy) certificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	t, ok := hello.Conn.(*tunnel)
	if !ok {
		return nil, errors.New("not a tunnel of the proxy")
	}
	u, err := url.Parse(t.target)
	if err != nil {
		return nil, err
	}
	host := u.Hostname()
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := p.certs[host]; c != nil {
		return c, nil
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "kamar"}, NotBefore: now.Add(-time.Hour), NotAfter: p.ca.NotAfter,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if ip := net.ParseIP(host); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{host}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.ca, &p.key.PublicKey, p.key)
	if err != nil {
		return nil, err
	}
	c := &tls.Certificate{Certificate: [][]byte{der, p.ca.Raw}, PrivateKey: p.key}
	p.certs[host] = c
	return c, nil
}
