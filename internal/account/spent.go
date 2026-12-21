package account

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/filelock"
)

// Spent is what kamar's runs cost on an account paid by use here, in dollars, as Claude Code estimates it: in Month,
// such as 2026-12, and since the first.
type Spent struct {
	Month    string  `json:"month"`
	MonthUSD float64 `json:"month_usd"`
	TotalUSD float64 `json:"total_usd"`
}

// spentFile, in kamar's data folder, has what each account spent here.
const spentFile = "claude-spent.json"

// sessionLife is how long a session is remembered after its last run: one that goes on later counts whole again.
const sessionLife = 90 * 24 * time.Hour

// ledger keeps what the runs of this computer cost, by the folder of their account: those of every kamar here, as kamar
// run may go beside kamar serve.
type ledger struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
}

type spentKept struct {
	Accounts map[string]Spent `json:"accounts"`
	// Sessions are what each session cost up to its last run, as Claude Code counts its earlier runs again.
	Sessions map[string]sessionCost `json:"sessions"`
}

type sessionCost struct {
	USD float64   `json:"usd"`
	At  time.Time `json:"at"`
}

// CountSpent has what every Claude Code kamar runs in this process costs be kept in data, kamar's data folder, for the
// Keeper to tell it.
func CountSpent(data string, say func(string)) {
	l := &ledger{path: filepath.Join(data, spentFile), now: time.Now}
	agent.OnSpent = func(folder, session string, usd float64) {
		if err := l.add(folder, session, usd); err != nil && say != nil {
			say("keeping what the Claude accounts spend: " + err.Error())
		}
	}
}

func (l *ledger) read() (spentKept, error) {
	k := spentKept{Accounts: map[string]Spent{}, Sessions: map[string]sessionCost{}}
	raw, err := os.ReadFile(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return k, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &k)
	}
	return k, err
}

// add counts a run whose session cost usd up to its end.
func (l *ledger) add(folder, session string, usd float64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	unlock, err := filelock.Lock(l.path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	k, err := l.read()
	if err != nil {
		return err
	}
	now := l.now().UTC()
	run := usd
	if session != "" {
		// A session that says less than before started its count over.
		if had := k.Sessions[session].USD; had <= usd {
			run = usd - had
		}
		k.Sessions[session] = sessionCost{usd, now}
	}
	for id, s := range k.Sessions {
		if now.Sub(s.At) > sessionLife {
			delete(k.Sessions, id)
		}
	}
	a, month := k.Accounts[folder], now.Format("2006-01")
	if a.Month != month {
		a.Month, a.MonthUSD = month, 0
	}
	a.MonthUSD, a.TotalUSD = a.MonthUSD+run, a.TotalUSD+run
	k.Accounts[folder] = a
	raw, err := json.Marshal(k)
	if err != nil {
		return err
	}
	if err := os.WriteFile(l.path+".new", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(l.path+".new", l.path)
}

// spentHere is what each account spent here, by its folder, as data keeps it; nil when it cannot be read.
func spentHere(data string, now time.Time) map[string]Spent {
	k, err := (&ledger{path: filepath.Join(data, spentFile)}).read()
	if err != nil {
		return nil
	}
	month := now.UTC().Format("2006-01")
	for f, a := range k.Accounts {
		if a.Month != month {
			a.Month, a.MonthUSD = month, 0
			k.Accounts[f] = a
		}
	}
	return k.Accounts
}
