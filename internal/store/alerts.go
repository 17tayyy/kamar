package store

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/secretproxy"
)

// Alert is something of kamar's that runs in the background, such as a guard, that failed again and again, and that
// kamar stopped trying until the user does what Fix says. Key is what it is, such as "guard:<id>"; Kind its sort and
// Ref its id among them; Name and Repo how the user knows it. Fix is a code of what to do, which the app says in the
// user's language, and Why the last error. Times is how many times in a row it failed, since Since; At is when kamar
// stopped trying. Machine, when set, is the computer it waits for, and Source the repository a guard works on, when it
// is only one.
type Alert struct {
	Key     string    `json:"key"`
	Kind    string    `json:"kind"`
	Ref     string    `json:"ref,omitempty"`
	Name    string    `json:"name,omitempty"`
	Repo    string    `json:"repo,omitempty"`
	Source  string    `json:"source,omitempty"`
	Machine string    `json:"machine,omitempty"`
	Fix     string    `json:"fix"`
	Why     string    `json:"why"`
	Times   int       `json:"times"`
	Since   time.Time `json:"since"`
	At      time.Time `json:"at"`
	// Also are, for a disk with no room, the other computers on it, and Disk how much is left.
	Also []string   `json:"also,omitempty"`
	Disk *AlertDisk `json:"disk,omitempty"`
}

// AlertDisk is a disk with no room for new work, in bytes: Enough is what has to be free for the computer to get it again.
type AlertDisk struct {
	Total  int64 `json:"total"`
	Free   int64 `json:"free"`
	Enough int64 `json:"enough"`
}

// The sorts of alert: a guard that failed again and again; the check of a pull request on its moved base that could
// not run again and again; one left to a computer kamar does not know, as one renamed or removed, which waits
// for it, and its pull request to merge, until a computer of that name asks for work; the reviewer of the notes,
// whose runs gave no answer again and again; the setup of the worktree a computer keeps ready for a repository; the
// /usage of Claude Code, which kamar can no longer read for the account in the folder Name on a computer; a token of
// GitHub's, the owner Name's when it says one, about to expire at Ref, in RFC 3339; and a task, its Ref, or with none the
// setup of a repository, that tried to send a secret to a host that is not the secret's, which kamar cut, until the
// user has seen it; and a computer with no room on its disk for new work, which goes on its own once it has it.
const (
	AlertGuard         = "guard"
	AlertMergeCheck    = "merge_check"
	AlertNoComputer    = "no_computer"
	AlertNotesReviewer = "notes_reviewer"
	AlertSetup         = "setup"
	AlertPlanUsage     = "plan_usage"
	AlertGitHubToken   = "github_token"
	AlertSecretLeak    = "secret_leak"
	AlertNoRoom        = "no_room"
)

const alertFlag = "alert:"

// RaiseAlert keeps a, which stops what it names until ClearAlert.
func (s *Store) RaiseAlert(a Alert) error {
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return s.SetFlag(alertFlag+a.Key, string(b))
}

// ClearAlert forgets the alert under key, so that kamar tries again what it names, and says whether there was one.
func (s *Store) ClearAlert(key string) (bool, error) {
	was, err := s.AlertOf(key)
	if err != nil || was == nil {
		return false, err
	}
	return true, s.SetFlag(alertFlag+key, "")
}

// AlertOf is the alert under key, or nil while what it names runs.
func (s *Store) AlertOf(key string) (*Alert, error) {
	v, _, err := s.Flag(alertFlag + key)
	if err != nil || v == "" {
		return nil, err
	}
	var a Alert
	if json.Unmarshal([]byte(v), &a) != nil {
		return nil, nil
	}
	return &a, nil
}

// Alerts are the alerts raised, the newest first.
func (s *Store) Alerts() ([]Alert, error) {
	all, err := s.FlagsWith(alertFlag)
	if err != nil {
		return nil, err
	}
	out := make([]Alert, 0, len(all))
	for _, v := range all {
		var a Alert
		if json.Unmarshal([]byte(v), &a) == nil && a.Key != "" {
			out = append(out, a)
		}
	}
	rooms, err := s.roomAlerts()
	if err != nil {
		return nil, err
	}
	out = append(out, rooms...)
	slices.SortFunc(out, func(a, b Alert) int { return b.At.Compare(a.At) })
	return out, nil
}

// noteLeaks raises the alert of a task whose report says kamar cut requests that carried a secret elsewhere, again only
// when there are more than it last told.
func (s *Store) noteLeaks(id string, report json.RawMessage) error {
	if !bytes.Contains(report, []byte(`"Leaks"`)) {
		return nil
	}
	var r struct{ Leaks []secretproxy.Leak }
	if json.Unmarshal(report, &r) != nil || len(r.Leaks) == 0 {
		return nil
	}
	flag, n := "leaks:"+id, strconv.Itoa(len(r.Leaks))
	if told, _, err := s.Flag(flag); err != nil || told == n {
		return err
	}
	if err := s.RaiseLeaks(id, r.Leaks); err != nil {
		return err
	}
	return s.SetFlag(flag, n)
}

// RaiseLeaks tells the user that kamar cut requests of a task, or of the checks of its pull request, that carried a
// secret to a host that is not the secret's. With none it raises nothing.
func (s *Store) RaiseLeaks(id string, leaks []secretproxy.Leak) error {
	if len(leaks) == 0 {
		return nil
	}
	t, err := s.Glance(id)
	if err != nil {
		return err
	}
	return s.raiseLeaks(Alert{Key: AlertSecretLeak + ":" + id, Ref: id, Name: id, Source: t.Source}, leaks)
}

// RaiseReadyLeaks tells the user that kamar cut requests of the setup of source, called name, that carried a secret
// elsewhere while a worktree of it was made ready, with no task yet to tell it.
func (s *Store) RaiseReadyLeaks(source, name string, leaks []secretproxy.Leak) error {
	if len(leaks) == 0 {
		return nil
	}
	return s.raiseLeaks(Alert{Key: AlertSecretLeak + ":ready:" + source, Name: name, Source: source}, leaks)
}

func (s *Store) raiseLeaks(a Alert, leaks []secretproxy.Leak) error {
	var where []string
	for _, l := range leaks {
		if w := l.Name + " to " + l.Host; !slices.Contains(where, w) {
			where = append(where, w)
		}
	}
	a.Kind, a.Fix, a.Why, a.Times, a.Since, a.At = AlertSecretLeak, "leak", strings.Join(where, ", "), len(leaks), leaks[0].At, leaks[len(leaks)-1].At
	return s.RaiseAlert(a)
}

// dropAlertsOn clears what kamar stopped on the computer called machine once no paired device goes by that name: only
// that computer tries it again, and so only it clears its alert.
func (s *Store) dropAlertsOn(machine string) error {
	if machine == "" {
		return nil
	}
	ms, err := s.Machines()
	if err != nil || slices.ContainsFunc(ms, func(m Machine) bool { return m.Name == machine }) {
		return err
	}
	if err := s.forgetRoom(machine); err != nil {
		return err
	}
	all, err := s.Alerts()
	if err != nil {
		return err
	}
	for _, a := range all {
		if a.Machine == machine && (a.Kind == AlertSetup || a.Kind == AlertPlanUsage) {
			if _, err := s.ClearAlert(a.Key); err != nil {
				return err
			}
		}
	}
	return nil
}

// Streak counts, in memory, how many times in a row each thing failed and since when, to tell a failure that passes
// from one that will not go away by trying again: it is Due once it failed at least Times times over at least For.
// A restart forgets the counts, which only delays an alert.
type Streak struct {
	Times int
	For   time.Duration
	mu    sync.Mutex
	runs  map[string]streakRun
}

type streakRun struct {
	times int
	since time.Time
}

// DefaultStreak is the streak after which a guard stops: three failures in a row over an hour at least, so that a
// blip in a network or a service does not stop it.
func DefaultStreak() *Streak { return &Streak{Times: 3, For: time.Hour} }

// Fail counts a failure of key at now, and says how many there were in a row, since when, and whether that is Due.
func (s *Streak) Fail(key string, now time.Time) (int, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs == nil {
		s.runs = map[string]streakRun{}
	}
	r := s.runs[key]
	if r.times == 0 {
		r.since = now
	}
	r.times++
	s.runs[key] = r
	return r.times, r.since, r.times >= s.Times && now.Sub(r.since) >= s.For
}

// Clear forgets the failures of key, after it went well or once its alert is raised.
func (s *Streak) Clear(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.runs, key)
}
