package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/17tayyy/kamar/internal/account"
	"github.com/17tayyy/kamar/internal/agent"
)

// ChatAccount is the Claude account Remote Control runs with on a computer of the user's, kamar's server when Machine is
// empty, which has none of its own: Folder is the one Settings name for it, nil when they name none, and State what the computer last
// said of it, with the plan's usage of that account and when it was read.
type ChatAccount struct {
	Machine string
	Folder  *string
	State   account.State
	Usage   agent.Usage
	Read    time.Time
}

// ChatAccounts are those of kamar's server and the user's computers that ever had one, the server's first.
func (s *Store) ChatAccounts() ([]ChatAccount, error) {
	return many(s.read, chatAccountQuery+` WHERE machine = '' OR machine IN (SELECT machine FROM devices) ORDER BY machine`, scanChatAccount)
}

// ChatAccountOf is the one of the computer called machine, kamar's server when empty.
func (s *Store) ChatAccountOf(machine string) (ChatAccount, error) {
	a, err := scanChatAccount(s.read.QueryRow(chatAccountQuery+` WHERE machine = ?`, machine))
	if errors.Is(err, sql.ErrNoRows) {
		return ChatAccount{Machine: machine}, nil
	}
	return a, err
}

const chatAccountQuery = `SELECT machine, named, folder, state, usage, usage_at FROM chat_accounts`

func scanChatAccount(row scanner) (ChatAccount, error) {
	var a ChatAccount
	var named bool
	var folder, state, usage, at string
	if err := row.Scan(&a.Machine, &named, &folder, &state, &usage, &at); err != nil {
		return a, err
	}
	if named {
		a.Folder = &folder
	}
	if state != "" {
		if err := json.Unmarshal([]byte(state), &a.State); err != nil {
			return a, err
		}
	}
	if usage != "" {
		if err := json.Unmarshal([]byte(usage), &a.Usage); err != nil {
			return a, err
		}
	}
	a.Read = parse(at)
	return a, nil
}

// SetChatFolder keeps the folder Settings name for the Remote Control of the computer called machine, nil for none,
// which leaves it to its worker.yaml.
func (s *Store) SetChatFolder(machine string, folder *string) error {
	name := ""
	if folder != nil {
		name = *folder
	}
	_, err := s.db.Exec(`INSERT INTO chat_accounts (machine, named, folder) VALUES (?, ?, ?)
		ON CONFLICT(machine) DO UPDATE SET named = excluded.named, folder = excluded.folder`, machine, folder != nil, name)
	return err
}

// SetChatAccount keeps what the computer called machine says of the account of its Remote Control, with the plan's usage
// of that account when it read it. The usage it had stays while the account is the same.
func (s *Store) SetChatAccount(machine string, st account.State, u *agent.Usage, at time.Time) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	was, err := s.ChatAccountOf(machine)
	if err != nil {
		return err
	}
	usage, read := "", ""
	if u == nil && was.State.Folder == st.Folder && was.State.Chats == st.Chats && st.Folder != "" && was.Usage.Status != "" {
		u, at = &was.Usage, was.Read
	}
	if u != nil {
		raw, err := json.Marshal(u)
		if err != nil {
			return err
		}
		usage, read = string(raw), stamp(at)
	}
	_, err = s.db.Exec(`INSERT INTO chat_accounts (machine, state, usage, usage_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(machine) DO UPDATE SET state = excluded.state, usage = excluded.usage, usage_at = excluded.usage_at`, machine, string(data), usage, read)
	return err
}
