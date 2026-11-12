package remote

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"
)

const maxWrongCodes = 10

// Approval is what waits with a code, as kamar approve shows it before someone lets it in: a machine, or an app with
// the name it registered, where it gets its answer and whether the brain is sealed and closed to the AIs that run in
// the cloud, so the app would read nothing.
type Approval struct {
	App    bool      `json:"app,omitempty"`
	Client string    `json:"client,omitempty"`
	Name   string    `json:"name"`
	From   string    `json:"from"`
	Asked  time.Time `json:"asked"`
	Host   string    `json:"host,omitempty"`
	Closed bool      `json:"closed,omitempty"`
}

// Decision is kamar approve's answer to a request: let it in under a name, replacing the token of that name if there
// is one, or turn it away.
type Decision struct {
	Approve bool   `json:"approve"`
	Name    string `json:"name,omitempty"`
	Replace bool   `json:"replace,omitempty"`
}

// Decided is the name a request got, and whether the brain is sealed, so an approved machine still needs its key.
type Decided struct {
	Name   string `json:"name"`
	Sealed bool   `json:"sealed,omitempty"`
}

// ApprovalsHandler lets a machine with a token see what waits with a code, and let it into its brain or turn it away.
func ApprovalsHandler(brains Brains, devices *Devices, log *slog.Logger) http.Handler {
	g := &guesses{wrong: map[string][]time.Time{}}
	find := func(w http.ResponseWriter, r *http.Request, s Session) (Device, bool) {
		if !g.allowed(s.Who()) {
			http.Error(w, "too many codes that nothing was waiting with: try again in ten minutes", http.StatusTooManyRequests)
			return Device{}, false
		}
		dev, ok := devices.Find(r.PathValue("code"))
		if !ok {
			g.miss(s.Who())
			http.Error(w, "nothing waits with that code: a code lasts ten minutes", http.StatusNotFound)
		}
		return dev, ok
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/approvals/{code}", authorized(brains, func(w http.ResponseWriter, r *http.Request, s Session) {
		dev, ok := find(w, r, s)
		if !ok {
			return
		}
		a := Approval{App: dev.App != nil, Name: dev.Name, From: dev.From, Asked: dev.Asked}
		if dev.App != nil {
			a.Client = dev.App.Client
			if u, err := url.Parse(dev.App.Redirect); err == nil {
				a.Host = u.Host
			}
			keys, err := s.Store.Keys("")
			if err != nil {
				log.Error("approvals", "err", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			a.Closed = keys.Sealed && !keys.CloudAIs
		}
		writeJSON(w, a)
	}))
	mux.HandleFunc("POST /api/approvals/{code}", authorized(brains, func(w http.ResponseWriter, r *http.Request, s Session) {
		var d Decision
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&d); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		dev, ok := find(w, r, s)
		if !ok {
			return
		}
		if !d.Approve {
			devices.Deny(dev.Code)
			log.Info("turned away", "name", dev.Name, "app", dev.App != nil, "from", dev.From, "by", s.Who())
			writeJSON(w, Decided{Name: dev.Name})
			return
		}
		name := dev.Name
		if d.Name != "" {
			name = MachineName(d.Name)
		}
		taken, err := tokenNamed(s.Store, name)
		if err != nil {
			log.Error("approvals", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if taken && !d.Replace {
			http.Error(w, name+" has a token of this brain already: approving under that name replaces it", http.StatusConflict)
			return
		}
		if !devices.Approve(dev.Code, s.Store, name) {
			http.Error(w, "it stopped waiting: ask it to connect again", http.StatusNotFound)
			return
		}
		sealed, err := s.Store.Sealed()
		if err != nil {
			log.Error("approvals", "err", err)
		}
		log.Info("approved", "name", name, "app", dev.App != nil, "from", dev.From, "by", s.Who())
		writeJSON(w, Decided{Name: name, Sealed: sealed && dev.App == nil})
	}))
	return mux
}

func tokenNamed(store *Store, name string) (bool, error) {
	tokens, err := store.Tokens()
	return slices.ContainsFunc(tokens, func(t TokenInfo) bool { return t.Name == name }), err
}

// guesses keeps each machine to a few wrong codes, so no one can try codes until one lets a stranger into the brain.
type guesses struct {
	mu    sync.Mutex
	wrong map[string][]time.Time
}

func (g *guesses) allowed(who string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	since := time.Now().Add(-10 * time.Minute)
	g.wrong[who] = slices.DeleteFunc(g.wrong[who], func(t time.Time) bool { return t.Before(since) })
	return len(g.wrong[who]) < maxWrongCodes
}

func (g *guesses) miss(who string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.wrong[who] = append(g.wrong[who], time.Now())
}
