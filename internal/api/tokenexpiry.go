package api

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

const fixRenew = "renew"

// tokensEvery is how often kamar asks GitHub when its tokens end, unless one of them, the notice of the settings or
// their alerts change: it looks for that every tokensLook, which asks GitHub nothing.
const (
	tokensEvery = 6 * time.Hour
	tokensLook  = 20 * time.Second
)

// KeepTokens raises an alert of each GitHub token of kamar's some days before it ends, as the settings say, until ctx
// ends. One that is renewed clears its alert, and one tried again is asked about at once.
func (s *Server) KeepTokens(ctx context.Context, say func(string)) {
	seen, checked := "", time.Time{}
	for ctx.Err() == nil {
		if s.tokensSeen() != seen || time.Since(checked) >= tokensEvery {
			if err := s.CheckTokens(ctx); err != nil && ctx.Err() == nil {
				say("asking GitHub when kamar's tokens end: " + err.Error())
			}
			seen, checked = s.tokensSeen(), time.Now()
		}
		select {
		case <-ctx.Done():
		case <-time.After(tokensLook):
		}
	}
}

// tokensSeen changes with what CheckTokens goes by that is on this computer: the files of the tokens, the notice of the
// settings and the alerts up.
func (s *Server) tokensSeen() string {
	var b strings.Builder
	if dir, err := config.Dir(); err == nil {
		files, _ := filepath.Glob(filepath.Join(dir, "github-*"))
		for _, f := range files {
			if st, err := os.Stat(f); err == nil && !strings.HasSuffix(f, ".lock") {
				fmt.Fprintln(&b, f, st.ModTime().UnixNano())
			}
		}
	}
	fmt.Fprintln(&b, s.tokenNotice())
	up, _ := s.alertsOn("", store.AlertGitHubToken)
	for _, a := range up {
		fmt.Fprintln(&b, a.Key, a.Ref)
	}
	return b.String()
}

func (s *Server) tokenNotice() time.Duration {
	if s.Config == nil {
		return config.Config{}.TokenNotice()
	}
	return s.Config.Get().TokenNotice()
}

// CheckTokens asks GitHub when each of kamar's tokens ends, and raises or clears its alert.
func (s *Server) CheckTokens(ctx context.Context) error {
	up, err := s.alertsOn("", store.AlertGitHubToken)
	if err != nil {
		return err
	}
	was := map[string]store.Alert{}
	for _, a := range up {
		was[a.Key] = a
	}
	now := s.now()
	var errs []error
	for _, e := range github.TokenExpiries(ctx) {
		file := filepath.Base(e.File)
		key := store.AlertGitHubToken + ":" + file
		had, raised := was[key]
		if e.Err != nil {
			// GitHub may be down, or the token ended by now: what its alert said still holds.
			errs = append(errs, fmt.Errorf("%s: %w", file, e.Err))
			delete(was, key)
			continue
		}
		if e.At.IsZero() || e.At.Sub(now) > s.tokenNotice() {
			continue
		}
		delete(was, key)
		ends := e.At.UTC().Format(time.RFC3339)
		if raised && had.Ref == ends {
			continue
		}
		if err := s.Store.RaiseAlert(store.Alert{Key: key, Kind: store.AlertGitHubToken, Ref: ends, Name: e.Owner, Fix: fixRenew,
			Why: file + ": " + ends, Times: 1, Since: now, At: now}); err != nil {
			errs = append(errs, err)
		}
	}
	// What is left was renewed, or is gone.
	for key := range was {
		if _, err := s.Store.ClearAlert(key); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
