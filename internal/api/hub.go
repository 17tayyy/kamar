package api

import "sync"

// Event is something that happened, for the clients that listen.
type Event struct {
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

// Hub hands each event to every client listening, dropping it for one too slow to take it: that client fetches
// what it shows again on the next changed event.
type Hub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// Publish hands an event to every listener.
func (h *Hub) Publish(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- e:
		default:
		}
	}
}

// heard says whether anyone listens.
func (h *Hub) heard() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs) > 0
}

// Subscribe listens for events until stop is called.
func (h *Hub) Subscribe() (events <-chan Event, stop func()) {
	c := make(chan Event, 256)
	h.mu.Lock()
	if h.subs == nil {
		h.subs = map[chan Event]struct{}{}
	}
	h.subs[c] = struct{}{}
	h.mu.Unlock()
	return c, func() {
		h.mu.Lock()
		delete(h.subs, c)
		h.mu.Unlock()
	}
}
