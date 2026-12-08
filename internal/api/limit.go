package api

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/access"
)

// pairsPerOrigin is how many pairings one origin may ask for while a pairing waits, store.PairingLife: a device that
// pairs asks once, and one that tries again after a mistake a few times more, while nobody reaching kamar's port fills
// store.MaxWaiting on their own.
const pairsPerOrigin = 5

// limiter counts the requests of each origin in the last while, to refuse those past a limit.
type limiter struct {
	mu   sync.Mutex
	seen map[string][]time.Time
}

// allow says whether origin may make one more request at now, with at most n in the last per, and counts it if so.
func (l *limiter) allow(origin string, n int, per time.Duration, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil {
		l.seen = map[string][]time.Time{}
	}
	since := now.Add(-per)
	for o, times := range l.seen {
		kept := times[:0]
		for _, t := range times {
			if t.After(since) {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(l.seen, o)
		} else {
			l.seen[o] = kept
		}
	}
	if len(l.seen[origin]) >= n {
		return false
	}
	l.seen[origin] = append(l.seen[origin], now)
	return true
}

// limited answers 429 to the requests of an origin past n in the last per, and passes the others to h.
func (s *Server) limited(l *limiter, n int, per time.Duration, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !l.allow(clientOf(r), n, per, s.now()) {
			fail(w, http.StatusTooManyRequests, errors.New("too many requests from here: try again in a few minutes"))
			return
		}
		h(w, r)
	}
}

// clientOf is the address a request comes from: the peer's, or, when a proxy on this machine passed it on, the
// client's as that proxy says. Cloudflare's tunnel says it in CF-Connecting-IP, which Cloudflare sets whatever the
// client sent: it counts only when Cloudflare Access let the request in, and so it came through Cloudflare. Any other
// proxy says it last in X-Forwarded-For, which it adds to what the client sent. An IPv6 address counts as its /64,
// the least a network is given, so that one network cannot take a new place with each of its addresses.
func clientOf(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if !fromLoopback(r) {
		return network(host)
	}
	if _, through := access.From(r.Context()); through {
		if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
			return network(ip)
		}
	}
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		hops := strings.Split(fwd, ",")
		if ip := strings.TrimSpace(hops[len(hops)-1]); ip != "" {
			return network(ip)
		}
	}
	return network(host)
}

// network is the origin an address counts as: an IPv4 address whole, an IPv6 one by its /64, and anything that is no
// address as it is.
func network(addr string) string {
	ip := net.ParseIP(addr)
	if ip == nil {
		return addr
	}
	if ip.To4() != nil {
		return ip.String()
	}
	return (&net.IPNet{IP: ip.Mask(net.CIDRMask(64, 128)), Mask: net.CIDRMask(64, 128)}).String()
}
