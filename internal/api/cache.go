package api

import (
	"bytes"
	"context"
	"errors"
	"log"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// keep answers what key last read from somewhere slow, kept in kamar's store, and reads it again in the background
// once it is older than fresh, telling the apps when it changed. Only when kamar never read it, or never could, does the caller wait.
func (s *Server) keep(ctx context.Context, key string, fresh time.Duration, read func(context.Context) ([]byte, error)) ([]byte, error) {
	c, ok, err := s.Store.Cached(key)
	if err != nil || !ok || c.Error != "" && len(c.Value) == 0 {
		c = s.reread(ctx, key, read)
	} else if time.Since(c.At) > fresh {
		s.rereadLater(key, read)
	}
	if c.Error != "" && len(c.Value) == 0 {
		return nil, errors.New(c.Error)
	}
	return c.Value, nil
}

// errReading marks what kamar never read yet and reads now.
var errReading = errors.New("kamar reads it for the first time")

// last is keep for who cannot wait: it answers errReading when kamar never read key, and reads it in the background. When
// that fails it answers why, and tries again once that is older than fresh.
func (s *Server) last(_ context.Context, key string, fresh time.Duration, read func(context.Context) ([]byte, error)) ([]byte, error) {
	c, ok, err := s.lastKept(key, fresh, read)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return nil, errReading
	case c.Error != "" && len(c.Value) == 0:
		return nil, errors.New(c.Error)
	}
	return c.Value, nil
}

// lastKept is what is kept under key, if anything is, with what went wrong the last time; it is read again in the
// background when it is older than fresh.
func (s *Server) lastKept(key string, fresh time.Duration, read func(context.Context) ([]byte, error)) (store.Cached, bool, error) {
	c, ok, err := s.Store.Cached(key)
	if err == nil && (!ok || time.Since(c.At) > fresh) {
		s.rereadLater(key, read)
	}
	return c, ok, err
}

// reader is keep or last.
type reader func(ctx context.Context, key string, fresh time.Duration, read func(context.Context) ([]byte, error)) ([]byte, error)

// reread reads key from its source and keeps it; a failure, running out of time too, keeps what was read before, with the
// failure. Only a read that its caller left tells nothing.
func (s *Server) reread(ctx context.Context, key string, read func(context.Context) ([]byte, error)) store.Cached {
	old, _, _ := s.Store.Cached(key)
	v, err := read(ctx)
	now := store.Cached{Value: v, At: time.Now().UTC()}
	if err != nil {
		now.Value, now.Error = old.Value, err.Error()
	}
	if now.Value == nil {
		// The store takes no null.
		now.Value = []byte{}
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		if err := s.Store.SetCached(key, now); err != nil {
			log.Printf("keeping %s: %v", key, err)
		}
	}
	return now
}

// rereadLater rereads key in the background, once at a time, and tells the apps when what it holds changed.
func (s *Server) rereadLater(key string, read func(context.Context) ([]byte, error)) {
	s.mu.Lock()
	if s.rereading == nil {
		s.rereading = map[string]bool{}
	}
	if s.rereading[key] {
		s.mu.Unlock()
		return
	}
	s.rereading[key] = true
	s.rereads.Add(1)
	s.mu.Unlock()
	base := s.ctx
	if base == nil {
		base = context.Background()
	}
	go func() {
		defer s.rereads.Done()
		defer func() {
			s.mu.Lock()
			delete(s.rereading, key)
			s.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(base, 30*time.Second)
		defer cancel()
		old, _, _ := s.Store.Cached(key)
		now := s.reread(ctx, key, read)
		if !bytes.Equal(old.Value, now.Value) || old.Error != now.Error {
			s.Hub.Publish(Event{Type: "changed"})
		}
	}()
}

// Settle waits for what is being read again in the background, 30 seconds at most, so that a command that ends right
// after it asked keeps it for the next one before it closes the store.
func (s *Server) Settle() { s.rereads.Wait() }

// stale makes key read again the next time it is asked for, still answering what it holds meanwhile.
func (s *Server) stale(key string) {
	if c, ok, err := s.Store.Cached(key); err == nil && ok {
		c.At = time.Time{}
		_ = s.Store.SetCached(key, c)
	}
}
