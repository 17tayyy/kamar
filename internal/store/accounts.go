package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
)

// MachineAccounts are the Claude accounts of a computer of the user's, kamar's server when Machine is empty: Tasks is
// the folder Settings name for its tasks, or account.MostRoom, nil when they name none, and Accounts what the computer
// said last of every account it knows, at Told, without their usage, which AccountUsage keeps by account.
type MachineAccounts struct {
	Machine  string
	Tasks    *string
	Accounts account.Accounts
	Told     time.Time
}

// MachineAccountsOf is what kamar knows of the accounts of the computer called machine, kamar's server when empty.
func (s *Store) MachineAccountsOf(machine string) (MachineAccounts, error) {
	a := MachineAccounts{Machine: machine}
	var named bool
	var folder, accounts, at string
	err := s.read.QueryRow(`SELECT tasks_named, tasks_folder, accounts, accounts_at FROM machine_accounts WHERE machine = ?`, machine).
		Scan(&named, &folder, &accounts, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	if named {
		a.Tasks = &folder
	}
	if accounts != "" {
		if err := json.Unmarshal([]byte(accounts), &a.Accounts); err != nil {
			return a, err
		}
	}
	a.Told = parse(at)
	return a, nil
}

// SetTasksFolder keeps the folder Settings name for the tasks of the computer called machine, or account.MostRoom; nil
// names none, which leaves them to the computer.
func (s *Store) SetTasksFolder(machine string, folder *string) error {
	name := ""
	if folder != nil {
		name = *folder
	}
	_, err := s.db.Exec(`INSERT INTO machine_accounts (machine, tasks_named, tasks_folder) VALUES (?, ?, ?)
		ON CONFLICT(machine) DO UPDATE SET tasks_named = excluded.tasks_named, tasks_folder = excluded.tasks_folder`, machine, folder != nil, name)
	return err
}

// SetMachineAccounts keeps what the computer called machine says of the accounts it knows, and the usage of each it
// read, by account.
func (s *Store) SetMachineAccounts(machine string, a account.Accounts, at time.Time) error {
	kept := a
	kept.Known = make([]account.Known, len(a.Known))
	for i, k := range a.Known {
		if k.Usage != nil && k.Email != "" {
			if err := s.SetAccountUsage(k.Email, *k.Usage, at); err != nil {
				return err
			}
		}
		k.Usage = nil
		kept.Known[i] = k
	}
	data, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO machine_accounts (machine, accounts, accounts_at) VALUES (?, ?, ?)
		ON CONFLICT(machine) DO UPDATE SET accounts = excluded.accounts, accounts_at = excluded.accounts_at`, machine, string(data), stamp(at))
	return err
}

// AccountsAnswer keeps that what the computer called machine said last of its accounts was after a task ended there at
// ended, for the processes that know it only by the times, which are of whole seconds.
func (s *Store) AccountsAnswer(machine string, ended time.Time) error {
	_, err := s.db.Exec(`UPDATE machine_accounts SET accounts_at = ? WHERE machine = ? AND accounts_at != '' AND accounts_at <= ?`,
		stamp(ended.Add(time.Second)), machine, stamp(ended))
	return err
}

// TasksAccount is whose account the tasks of the computer called machine, kamar's server when empty, run with, as it
// said last; empty while kamar does not know.
func (s *Store) TasksAccount(machine string) (string, error) {
	a, err := s.MachineAccountsOf(machine)
	if err != nil {
		return "", err
	}
	for _, k := range a.Accounts.Known {
		if k.Folder == a.Accounts.Tasks && k.SignedIn {
			return k.Email, nil
		}
	}
	c, err := s.ChatAccountOf(machine)
	return c.State.Tasks.Email, err
}

// AccountUsage is the plan's usage of the account whose email is whose, as kamar read it last, and when; zero before.
func (s *Store) AccountUsage(whose string) (agent.Usage, time.Time, error) {
	var data, at string
	err := s.read.QueryRow(`SELECT usage, updated_at FROM account_usage WHERE account = ?`, whose).Scan(&data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return agent.Usage{}, time.Time{}, nil
	}
	if err != nil {
		return agent.Usage{}, time.Time{}, err
	}
	var u agent.Usage
	if err := json.Unmarshal([]byte(data), &u); err != nil {
		return agent.Usage{}, time.Time{}, err
	}
	return u, parse(at), nil
}

// SetAccountUsage keeps the plan's usage of the account whose email is whose, read at at. A usage the plan's limit
// reported, which may know only the window that is full, keeps what kamar had of the other.
func (s *Store) SetAccountUsage(whose string, u agent.Usage, at time.Time) error {
	if whose == "" {
		return nil
	}
	// The folder is the computer's, not the account's.
	u.Folder = ""
	if u.Status == "rejected" && (u.FiveHour == (agent.Window{}) || u.SevenDay == (agent.Window{})) {
		if had, _, err := s.AccountUsage(whose); err == nil {
			if u.FiveHour == (agent.Window{}) {
				u.FiveHour = had.FiveHour
			}
			if u.SevenDay == (agent.Window{}) {
				u.SevenDay = had.SevenDay
			}
		}
	}
	data, err := json.Marshal(u)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO account_usage (account, usage, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(account) DO UPDATE SET usage = excluded.usage, updated_at = excluded.updated_at`, whose, string(data), stamp(at))
	return err
}
