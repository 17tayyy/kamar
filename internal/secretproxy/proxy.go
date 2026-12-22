package secretproxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Leak is a request that carried a secret's marker to a host that is not one of the secret's, which the proxy cut.
type Leak struct {
	Name string    `json:"name"`
	Host string    `json:"host"`
	At   time.Time `json:"at"`
}

// Options are what a proxy may be started with. Direct are the hosts, besides Claude's own, the agent talks to its
// model through: what it says to them is neither read nor cut, since a marker it saw is part of its conversation.
// OnLeak, when set, hears of each request cut. Transport, when set, is what requests go out through.
type Options struct {
	Direct    []string
	OnLeak    func(Leak)
	Transport *http.Transport
}

// Proxy is the proxy of one run, on a port of this computer, with a certificate authority of its own whose key never
// leaves this process.
type Proxy struct {
	opts    Options
	secrets []*route
	ln      net.Listener
	front   *http.Server
	secure  *http.Server
	clear   *http.Server
	tls     *tunnels
	plain   *tunnels
	forward *httputil.ReverseProxy
	out     *http.Transport
	dir     string
	ca      *x509.Certificate
	key     *ecdsa.PrivateKey
	keyFile string

	mu      sync.Mutex
	certs   map[string]*tls.Certificate
	markers map[string]string
	leaks   []Leak
}

// route is a secret as the proxy looks for it. Its first marker is the one its run gets.
type route struct {
	Secret
	targets []string
	header  string
	scheme  string
	markers []string
}

// Start starts the proxy of the run id with secrets, keeping its certificates and the key of the markers under data.
func Start(data, id string, secrets []Secret, opts Options) (*Proxy, error) {
	p := &Proxy{opts: opts, keyFile: data + "/marker.key", certs: map[string]*tls.Certificate{}, markers: map[string]string{}}
	for _, s := range secrets {
		r := &route{Secret: s}
		if err := s.Check(); err != nil {
			return nil, fmt.Errorf("the secret %s: %w", s.Name, err)
		}
		for _, h := range s.Hosts {
			t, _ := ParseHost(h)
			r.targets = append(r.targets, t)
		}
		r.header, r.scheme, _ = parseHeader(s.Header)
		p.secrets = append(p.secrets, r)
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return nil, err
	}
	if err := p.Also(id); err != nil {
		return nil, err
	}
	if err := p.makeCA(data); err != nil {
		return nil, err
	}
	p.out = opts.Transport
	if p.out == nil {
		// Out through the proxy this computer itself has, if any.
		p.out = &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout: 15 * time.Second, IdleConnTimeout: 90 * time.Second}
	}
	p.out.ForceAttemptHTTP2, p.out.DisableCompression = true, true
	quiet := log.New(io.Discard, "", 0)
	p.forward = &httputil.ReverseProxy{Rewrite: p.rewrite, Transport: p.out, FlushInterval: -1, ErrorLog: quiet, ErrorHandler: p.failed}
	var err error
	if p.ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		os.RemoveAll(p.dir)
		return nil, err
	}
	p.tls, p.plain = newTunnels(p.ln.Addr()), newTunnels(p.ln.Addr())
	p.front = &http.Server{Handler: http.HandlerFunc(p.serve), ErrorLog: quiet, ReadHeaderTimeout: time.Minute}
	inner := func() *http.Server {
		return &http.Server{Handler: http.HandlerFunc(p.serveTunnel), ErrorLog: quiet, ConnContext: withTarget}
	}
	p.secure, p.clear = inner(), inner()
	p.secure.TLSConfig = &tls.Config{GetCertificate: p.certificate}
	go p.front.Serve(p.ln)
	go p.secure.ServeTLS(p.tls, "", "")
	go p.clear.Serve(p.plain)
	return p, nil
}

// Close stops the proxy and forgets its certificates. A nil proxy closes too.
func (p *Proxy) Close() {
	if p == nil {
		return
	}
	p.front.Close()
	p.secure.Close()
	p.clear.Close()
	p.out.CloseIdleConnections()
	os.RemoveAll(p.dir)
}

// Leaks are the requests cut so far.
func (p *Proxy) Leaks() []Leak {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.leaks)
}

// Had adds requests cut before this proxy started, as while the run's worktree was made ready, to those it cut.
func (p *Proxy) Had(leaks []Leak) {
	if p == nil || len(leaks) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.leaks = slices.Concat(leaks, p.leaks)
}

// Direct adds hosts the agent talks to its model through, as Options.Direct.
func (p *Proxy) Direct(hosts ...string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.opts.Direct = append(slices.Clone(p.opts.Direct), hosts...)
}

type targetKey struct{}

// withTarget has every request of a tunnel know the host it is for.
func withTarget(ctx context.Context, c net.Conn) context.Context {
	if t, ok := c.(*tls.Conn); ok {
		c = t.NetConn()
	}
	if t, ok := c.(*tunnel); ok {
		ctx = context.WithValue(ctx, targetKey{}, t.target)
	}
	return ctx
}

// serve takes what clients ask the proxy: a tunnel to a host, or a plain HTTP request for one.
func (p *Proxy) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect {
		if r.URL.Scheme != "http" || r.URL.Host == "" {
			http.Error(w, "this is the proxy of a kamar task: it only takes requests for a proxy", http.StatusBadRequest)
			return
		}
		p.pass(w, r, "http", r.URL.Host)
		return
	}
	to, err := target("https", r.Host)
	if err != nil {
		http.Error(w, "kamar's proxy: "+err.Error(), http.StatusBadRequest)
		return
	}
	var up net.Conn
	if p.model(to) && !p.wanted(to) {
		if up, err = p.dial(r.Context(), r.Host); err != nil {
			http.Error(w, "kamar's proxy: "+err.Error(), http.StatusBadGateway)
			return
		}
	}
	c, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		if up != nil {
			up.Close()
		}
		return
	}
	_ = c.SetDeadline(time.Time{})
	if _, err := io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		c.Close()
		if up != nil {
			up.Close()
		}
		return
	}
	if up != nil {
		splice(c, buf.Reader, up)
		return
	}
	first, err := buf.Reader.Peek(1)
	if err != nil {
		c.Close()
		return
	}
	// A TLS handshake starts with 0x16; anything else in a tunnel has to be plain HTTP.
	if t := (&tunnel{Conn: c, r: buf.Reader, target: to}); first[0] == 0x16 {
		p.tls.put(t)
	} else {
		t.target = "http" + strings.TrimPrefix(to, "https")
		p.plain.put(t)
	}
}

func (p *Proxy) serveTunnel(w http.ResponseWriter, r *http.Request) {
	to, _ := r.Context().Value(targetKey{}).(string)
	scheme, host, ok := strings.Cut(to, "://")
	if !ok {
		http.Error(w, "kamar's proxy: no host", http.StatusBadRequest)
		return
	}
	p.pass(w, r, scheme, host)
}

// maxHeld is the largest body the proxy reads whole before it sends any of the request, and the most it reads of what a
// host left unread, for up to lateWait.
const (
	maxHeld  = 1 << 20
	lateWait = time.Second
)

// pass sends a request on to a host, unless it carries the marker of a secret that is not that host's.
func (p *Proxy) pass(w http.ResponseWriter, r *http.Request, scheme, host string) {
	to, err := target(scheme, host)
	if err != nil {
		http.Error(w, "kamar's proxy: "+err.Error(), http.StatusBadRequest)
		return
	}
	if foreign := p.foreign(to); len(foreign) > 0 {
		if name := carried(r, foreign); name != "" {
			p.note(name, to)
			p.refuse(w, name, to)
			return
		}
		if r.Body != nil && r.Body != http.NoBody {
			body := &scanned{r: r.Body, foreign: foreign, note: func(name string) { p.note(name, to) }}
			r.Body = body
			if r.ContentLength > 0 && r.ContentLength <= maxHeld {
				held, err := io.ReadAll(body)
				if body.found != "" {
					p.refuse(w, body.found, to)
					return
				}
				if err != nil {
					http.Error(w, "kamar's proxy: reading the request: "+err.Error(), http.StatusBadRequest)
					return
				}
				r.Body = io.NopCloser(bytes.NewReader(held))
			} else {
				// A host may answer before it has the whole body: without this the server would read the rest itself, unseen,
				// before it passed the answer on.
				_ = http.NewResponseController(w).EnableFullDuplex()
				defer body.rest(w)
			}
		}
	}
	p.forward.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), targetKey{}, to)))
}

// rewrite sends the request to the host it asked the proxy for, whatever Host it carries, so that no other site behind
// the same address gets it, with each secret of that host in place of its marker.
func (p *Proxy) rewrite(pr *httputil.ProxyRequest) {
	to, _ := pr.In.Context().Value(targetKey{}).(string)
	u, _ := url.Parse(to)
	pr.Out.URL.Scheme, pr.Out.URL.Host, pr.Out.URL.RawQuery = u.Scheme, u.Host, pr.In.URL.RawQuery
	pr.Out.Host = strings.TrimPrefix(strings.TrimPrefix(place(to), "http://"), "https://")
	for _, k := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"} {
		if v, ok := pr.In.Header[k]; ok {
			pr.Out.Header[k] = v
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.secrets {
		if !slices.Contains(s.targets, to) {
			continue
		}
		vals := slices.Clone(pr.Out.Header[s.header])
		for i, v := range vals {
			vals[i] = swap(v, s.scheme, s.Value, s.markers)
		}
		if len(vals) > 0 {
			pr.Out.Header[s.header] = vals
		}
	}
}

func (p *Proxy) failed(w http.ResponseWriter, r *http.Request, err error) {
	var c *carries
	if errors.As(err, &c) {
		to, _ := r.Context().Value(targetKey{}).(string)
		p.refuse(w, c.name, to)
		return
	}
	http.Error(w, "kamar's proxy: "+err.Error(), http.StatusBadGateway)
}

// note keeps that a request carried a secret to a host that is not its own.
func (p *Proxy) note(name, to string) {
	l := Leak{Name: name, Host: place(to), At: time.Now().UTC()}
	p.mu.Lock()
	p.leaks = append(p.leaks, l)
	p.mu.Unlock()
	if p.opts.OnLeak != nil {
		p.opts.OnLeak(l)
	}
}

// refuse answers a request the proxy does not send.
func (p *Proxy) refuse(w http.ResponseWriter, name, to string) {
	w.Header().Set("Connection", "close")
	http.Error(w, fmt.Sprintf("kamar cut this request: it carried the secret %s to %s, which is not one of its hosts", name, place(to)), http.StatusForbidden)
}

// marked is a marker and the secret it stands for.
type marked struct{ marker, name string }

// foreign are the markers a request to a host may not carry.
func (p *Proxy) foreign(to string) []marked {
	if p.model(to) {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []marked
	for _, s := range p.secrets {
		if !slices.Contains(s.targets, to) {
			for _, m := range s.markers {
				out = append(out, marked{m, s.Name})
			}
		}
	}
	return out
}

// wanted says whether any secret goes to a host.
func (p *Proxy) wanted(to string) bool {
	return slices.ContainsFunc(p.secrets, func(s *route) bool { return slices.Contains(s.targets, to) })
}

// model says whether a host is one an agent talks to its model or its account through.
func (p *Proxy) model(to string) bool {
	p.mu.Lock()
	direct := p.opts.Direct
	p.mu.Unlock()
	if slices.ContainsFunc(direct, func(d string) bool { t, err := ParseHost(d); return err == nil && t == to }) {
		return true
	}
	u, err := url.Parse(to)
	if err != nil || u.Scheme != "https" {
		return false
	}
	h := u.Hostname()
	for _, d := range []string{"anthropic.com", "claude.ai", "claude.com"} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	// Claude Code on Amazon Bedrock and on Google's Vertex AI.
	return strings.HasPrefix(h, "bedrock-runtime.") && strings.HasSuffix(h, ".amazonaws.com") || strings.HasSuffix(h, "aiplatform.googleapis.com")
}

// carried is the secret whose marker a request carries in its address or its headers, if any.
func carried(r *http.Request, foreign []marked) string {
	in := []string{r.RequestURI, r.URL.Path, r.URL.RawQuery, r.Host}
	for k, vals := range r.Header {
		in = append(in, k)
		for _, v := range vals {
			in = append(in, v)
			if scheme, rest, ok := strings.Cut(v, " "); ok && strings.EqualFold(scheme, "Basic") {
				plain, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(rest))
				in = append(in, string(plain))
			}
		}
	}
	for _, m := range foreign {
		for _, s := range in {
			// Without regard to case, as a header's name or a host reaches the proxy in another.
			if strings.Contains(strings.ToLower(s), m.marker) {
				return m.name
			}
		}
	}
	return ""
}

// carries is why a request's body stops halfway: it had the marker of a secret of another host.
type carries struct{ name string }

func (c *carries) Error() string { return "the request carried the secret " + c.name }

// scanned is a request's body that fails before it gives the end of a marker it may not carry, which note hears of.
type scanned struct {
	r       io.Reader
	foreign []marked
	note    func(name string)
	ended   atomic.Bool

	mu     sync.Mutex
	closed bool
	tail   []byte
	found  string
}

func (s *scanned) Read(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, http.ErrBodyReadAfterClose
	}
	return s.read(b)
}

func (s *scanned) read(b []byte) (int, error) {
	if s.found != "" {
		return 0, &carries{s.found}
	}
	n, err := s.r.Read(b)
	if err != nil {
		s.ended.Store(true)
	}
	if n > 0 {
		seen := append(s.tail, b[:n]...)
		longest := 0
		for _, m := range s.foreign {
			if bytes.Contains(seen, []byte(m.marker)) {
				s.found = m.name
				s.note(m.name)
				return 0, &carries{m.name}
			}
			longest = max(longest, len(m.marker))
		}
		s.tail = bytes.Clone(seen[max(0, len(seen)-longest+1):])
	}
	return n, err
}

// Close leaves the body to rest: the server closes it once the request ends.
func (s *scanned) Close() error { return nil }

// rest looks for markers in what the host left unread of the body: it may have answered at once for none to be seen.
func (s *scanned) rest(w http.ResponseWriter) {
	if !s.ended.Load() {
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(lateWait))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	b := make([]byte, 32<<10)
	for left := maxHeld; left > 0; {
		n, err := s.read(b)
		if err != nil {
			return
		}
		left -= n
	}
}

// dial reaches a host as the proxy's own requests do, through this computer's proxy when it has one.
func (p *Proxy) dial(ctx context.Context, host string) (net.Conn, error) {
	d := p.out.DialContext
	if d == nil {
		d = (&net.Dialer{Timeout: 30 * time.Second}).DialContext
	}
	var via *url.URL
	if p.out.Proxy != nil {
		var err error
		if via, err = p.out.Proxy(&http.Request{URL: &url.URL{Scheme: "https", Host: host}}); err != nil {
			return nil, err
		}
	}
	if via == nil {
		return d(ctx, "tcp", host)
	}
	at := via.Host
	if via.Port() == "" {
		at = net.JoinHostPort(via.Hostname(), map[string]string{"https": "443"}[via.Scheme])
		if via.Scheme != "https" {
			at = net.JoinHostPort(via.Hostname(), "80")
		}
	}
	c, err := d(ctx, "tcp", at)
	if err != nil {
		return nil, err
	}
	if via.Scheme == "https" {
		c = tls.Client(c, &tls.Config{ServerName: via.Hostname()})
	}
	ask := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: host}, Host: host, Header: http.Header{}}
	if u := via.User; u != nil {
		pass, _ := u.Password()
		ask.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(u.Username()+":"+pass)))
	}
	if err := ask.Write(c); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReader(c)
	res, err := http.ReadResponse(br, ask)
	if err != nil {
		c.Close()
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		c.Close()
		return nil, fmt.Errorf("this computer's proxy answered %s for %s", res.Status, host)
	}
	return &tunnel{Conn: c, r: br}, nil
}

// splice carries bytes both ways until either side ends.
func splice(c net.Conn, from io.Reader, up net.Conn) {
	defer c.Close()
	defer up.Close()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(up, from); done <- struct{}{} }()
	go func() { _, _ = io.Copy(c, up); done <- struct{}{} }()
	<-done
}

// tunnel is a client's connection to a target, whose first bytes may be in r already.
type tunnel struct {
	net.Conn
	r      *bufio.Reader
	target string
}

func (t *tunnel) Read(b []byte) (int, error) { return t.r.Read(b) }

// tunnels is a listener of the tunnels the proxy opens, for an http.Server to serve.
type tunnels struct {
	addr net.Addr
	in   chan net.Conn
	done chan struct{}
	once sync.Once
}

func newTunnels(addr net.Addr) *tunnels {
	return &tunnels{addr: addr, in: make(chan net.Conn), done: make(chan struct{})}
}

func (t *tunnels) put(c net.Conn) {
	select {
	case t.in <- c:
	case <-t.done:
		c.Close()
	}
}

func (t *tunnels) Accept() (net.Conn, error) {
	select {
	case c := <-t.in:
		return c, nil
	case <-t.done:
		return nil, net.ErrClosed
	}
}

func (t *tunnels) Close() error   { t.once.Do(func() { close(t.done) }); return nil }
func (t *tunnels) Addr() net.Addr { return t.addr }
