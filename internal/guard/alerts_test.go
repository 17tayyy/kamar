package guard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
)

// countedTracker answers each request as answer says, and counts them with the search each asked.
type countedTracker struct {
	mu      sync.Mutex
	queries []string
	recent  []string
	answer  func(w http.ResponseWriter, r *http.Request)
}

func (c *countedTracker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	q := r.URL.Query()
	if r.URL.Path != "/api/0/issues/" {
		// kamar reads a new error whole too; only its asking for the list counts here.
		c.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	if q.Get("sort") != byFirstSeen {
		// Nor its asking for the errors last seen latest, which follows each, with the same search.
		c.recent = append(c.recent, q.Get("query"))
		answer := c.answer
		c.mu.Unlock()
		answer(w, r)
		return
	}
	if q.Has("query") {
		c.queries = append(c.queries, q.Get("query"))
	} else {
		c.queries = append(c.queries, "(none)")
	}
	answer := c.answer
	c.mu.Unlock()
	answer(w, r)
}

func (c *countedTracker) asked() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.queries...)
}

func errorsGuard(w *world, tracker config.ErrorTracker) store.Guard {
	w.cfg.Errors = []config.ErrorTracker{tracker}
	w.runner.Secrets = func(string) map[string]string { return map[string]string{"ERRORS_TOKEN": "sekret"} }
	g := store.NewGuard(store.GuardErrors)
	g.Name, g.Source, g.Repos = "New error", tracker.Name, []string{"/src/r"}
	return w.guard(g)
}

// failingPass runs the guards at the fake clock's time, which must fail, and then moves the clock on by d.
func (w *world) failingPass(d time.Duration) error {
	w.t.Helper()
	err := w.runner.Pass(context.Background(), w.now)
	if err == nil {
		w.t.Fatal("the pass did not fail")
	}
	w.now = w.now.Add(d)
	return err
}

// A guard whose tracker refuses its token fails on each look; after three looks over an hour, it raises an alert
// that says what to do, and kamar stops asking the tracker until the alert is cleared.
func TestAGuardThatKeepsFailingRaisesAnAlertAndStopsTrying(t *testing.T) {
	w := newWorld(t)
	tr := &countedTracker{answer: func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }}
	srv := httptest.NewServer(tr)
	t.Cleanup(srv.Close)
	g := errorsGuard(w, config.ErrorTracker{Name: "prod", Kind: config.TrackerSentry, URL: srv.URL, Token: "ERRORS_TOKEN"})
	w.now = g.Created.Add(time.Minute)

	w.failingPass(30 * time.Minute)
	w.failingPass(30 * time.Minute)
	if a, _ := w.store.AlertOf(AlertKey(g.ID)); a != nil {
		t.Fatalf("an alert after two failures within the hour: %+v", a)
	}
	err := w.failingPass(30 * time.Minute)
	if !strings.Contains(err.Error(), "kamar stops it") {
		t.Errorf("the log does not say it stopped: %v", err)
	}
	a, err := w.store.AlertOf(AlertKey(g.ID))
	if err != nil || a == nil {
		t.Fatalf("no alert after three failures over an hour: %v", err)
	}
	if a.Kind != store.AlertGuard || a.Ref != g.ID || a.Name != "New error" || a.Source != "/src/r" || a.Fix != FixToken || a.Times != 3 ||
		!strings.Contains(a.Why, "does not take the token in ERRORS_TOKEN") || a.Since.After(a.At) || a.At.Sub(a.Since) != time.Hour {
		t.Fatalf("alert = %+v", a)
	}
	if all, _ := w.store.Alerts(); len(all) != 1 || all[0].Key != AlertKey(g.ID) {
		t.Fatalf("alerts = %+v", all)
	}
	asked := len(tr.asked())

	// Stopped: a day of passes, and the tracker is not asked once more, nor does the log say anything.
	for range 48 {
		w.pass(30 * time.Minute)
	}
	if n := len(tr.asked()); n != asked {
		t.Fatalf("kamar asked the tracker %d more times once stopped", n-asked)
	}

	// The user fixes the token and clears the alert: the guard looks again, and goes on.
	tr.mu.Lock()
	tr.answer = func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`[]`)) }
	tr.mu.Unlock()
	if cleared, err := w.store.ClearAlert(AlertKey(g.ID)); err != nil || !cleared {
		t.Fatal(cleared, err)
	}
	w.pass(30 * time.Minute)
	if n := len(tr.asked()); n != asked+1 {
		t.Fatalf("asked %d more times after the alert was cleared, want 1", n-asked)
	}
	if p, _, _ := w.store.Flag(Problem(g.ID)); p != "" {
		t.Errorf("problem = %q once it works", p)
	}
}

// Failures that a success breaks never add up to an alert; a failing streak starts again after it.
func TestAGuardThatFailsNowAndThenRaisesNoAlert(t *testing.T) {
	w := newWorld(t)
	var fail bool
	var mu sync.Mutex
	tr := &countedTracker{answer: func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Write([]byte(`[]`))
	}}
	srv := httptest.NewServer(tr)
	t.Cleanup(srv.Close)
	g := errorsGuard(w, config.ErrorTracker{Name: "prod", Kind: config.TrackerSentry, URL: srv.URL, Token: "ERRORS_TOKEN"})
	w.now = g.Created.Add(time.Minute)
	for i := range 12 {
		mu.Lock()
		fail = i%3 != 2
		mu.Unlock()
		w.runner.Pass(context.Background(), w.now)
		w.now = w.now.Add(30 * time.Minute)
	}
	if a, _ := w.store.AlertOf(AlertKey(g.ID)); a != nil {
		t.Fatalf("an alert from failures a success broke: %+v", a)
	}
	if n := len(tr.asked()); n != 12 {
		t.Fatalf("asked %d times, want each of the 12", n)
	}
}

// An errors guard whose tracker kamar.yaml does not have says to add it; one without its secret, to add the secret.
func TestAnAlertSaysWhatToDo(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"no tracker", fix(FixTracker, errors.New("kamar.yaml has no error tracker called \"prod\"")), FixTracker},
		{"no secret", fix(FixSecret, errors.New("no secret")), FixSecret},
		{"token", fix(FixToken, trackerStatus{401, "no"}), FixToken},
		{"search", fix(FixSearch, trackerStatus{400, "bad query"}), FixSearch},
		{"wrapped", fmt.Errorf("guard x: %w", fix(FixGuard, errors.New("gone"))), FixGuard},
		{"github token", errors.New("o/r: github: the token is not valid, or it expired"), FixGitHub},
		{"other", errors.New("dial tcp: i/o timeout"), FixRetry},
	} {
		if got := FixOf(c.err); got != c.want {
			t.Errorf("%s: FixOf = %q, want %q", c.name, got, c.want)
		}
	}
	w := newWorld(t)
	g := errorsGuard(w, config.ErrorTracker{Name: "prod", URL: "https://errors.example", Token: "ERRORS_TOKEN"})
	w.runner.Secrets = nil
	w.now = g.Created
	for range 3 {
		w.failingPass(time.Hour)
	}
	if a, _ := w.store.AlertOf(AlertKey(g.ID)); a == nil || a.Fix != FixSecret {
		t.Fatalf("alert = %+v, want one that says to add the secret", a)
	}
}

// A tracker of no kind is asked with Sentry's search; when it answers as another tracker does, inside {"data": [...]},
// kamar asks it again with no search at once, and from then on, so that its errors are not lost to a search it reads
// as words.
func TestATrackerOfNoKindThatIsNotSentryIsAskedWithNoSearch(t *testing.T) {
	w := newWorld(t)
	var seen string
	tr := &countedTracker{answer: func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("query") {
			rw.Write([]byte(`{"data": []}`))
			return
		}
		json.NewEncoder(rw).Encode(map[string]any{"data": []map[string]any{{"id": 7, "title": "KeyError: plan", "count": 2,
			"first_seen": seen, "last_seen": seen}}})
	}}
	srv := httptest.NewServer(tr)
	t.Cleanup(srv.Close)
	g := errorsGuard(w, config.ErrorTracker{Name: "prod", URL: srv.URL, Token: "ERRORS_TOKEN"})
	seen = g.Created.Add(time.Second).Format(time.RFC3339Nano)
	w.now = g.Created.Add(time.Minute)
	w.pass(10 * time.Minute)
	if got := tr.asked(); len(got) != 2 || got[0] != config.SentrySearch || got[1] != "(none)" {
		t.Fatalf("asked %v, want Sentry's search and then none", got)
	}
	if runs := w.runs(g.ID); len(runs) != 1 || runs[0].Key != "error:prod:7" {
		t.Fatalf("runs = %+v, want the error found with no search", runs)
	}
	w.pass(10 * time.Minute)
	if got := tr.asked(); len(got) != 3 || got[2] != "(none)" {
		t.Fatalf("asked %v, want no search from then on", got)
	}
	if got := tr.recent; len(got) != 2 || got[0] != "" || got[1] != "" {
		t.Fatalf("asked for the errors last seen latest with %v, want no search each time", got)
	}
}

// A tracker of no kind that refuses Sentry's search is asked again with none too.
func TestATrackerOfNoKindThatRefusesSentrysSearchIsAskedWithNone(t *testing.T) {
	w := newWorld(t)
	tr := &countedTracker{answer: func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("query") {
			rw.WriteHeader(http.StatusBadRequest)
			rw.Write([]byte(`{"detail": "unknown filter is"}`))
			return
		}
		rw.Write([]byte(`{"data": []}`))
	}}
	srv := httptest.NewServer(tr)
	t.Cleanup(srv.Close)
	g := errorsGuard(w, config.ErrorTracker{Name: "prod", URL: srv.URL, Token: "ERRORS_TOKEN"})
	w.now = g.Created.Add(time.Minute)
	w.pass(10 * time.Minute)
	if got := tr.asked(); len(got) != 2 || got[1] != "(none)" {
		t.Fatalf("asked %v", got)
	}
	if p, _, _ := w.store.Flag(Problem(g.ID)); p != "" {
		t.Fatalf("problem = %q", p)
	}
}

// The search kamar asks depends on the tracker's kind: Sentry's for Sentry, none for another, and the user's own
// whatever its kind. A tracker of kind sentry that refuses the search says to change it.
func TestTheSearchDependsOnTheTrackersKind(t *testing.T) {
	for _, c := range []struct {
		t    config.ErrorTracker
		want string
	}{
		{config.ErrorTracker{}, config.SentrySearch},
		{config.ErrorTracker{Kind: config.TrackerSentry}, config.SentrySearch},
		{config.ErrorTracker{Kind: config.TrackerOther}, ""},
		{config.ErrorTracker{Kind: config.TrackerOther, Query: " status:open "}, "status:open"},
	} {
		if got := c.t.Search(); got != c.want {
			t.Errorf("%+v: Search = %q, want %q", c.t, got, c.want)
		}
	}
	for _, kind := range []string{config.TrackerOther, config.TrackerSentry} {
		w := newWorld(t)
		tr := &countedTracker{answer: func(rw http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Has("query") {
				rw.WriteHeader(http.StatusBadRequest)
				return
			}
			rw.Write([]byte(`[]`))
		}}
		srv := httptest.NewServer(tr)
		t.Cleanup(srv.Close)
		g := errorsGuard(w, config.ErrorTracker{Name: "prod", Kind: kind, URL: srv.URL, Token: "ERRORS_TOKEN"})
		w.now = g.Created.Add(time.Minute)
		err := w.runner.Pass(context.Background(), w.now)
		got := tr.asked()
		switch kind {
		case config.TrackerOther:
			if err != nil || len(got) != 1 || got[0] != "(none)" {
				t.Errorf("other: asked %v, %v", got, err)
			}
		case config.TrackerSentry:
			if err == nil || len(got) != 1 || got[0] != config.SentrySearch {
				t.Errorf("sentry: asked %v, %v", got, err)
			}
			if FixOf(err) != FixSearch {
				t.Errorf("sentry: refusing the search says %q", FixOf(err))
			}
		}
	}
}
