package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Device is a client paired with kamar, such as the desktop app or a phone, by the token it holds.
type Device struct {
	ID      string
	Name    string
	Created time.Time
	Seen    time.Time
}

// Pairing is a device asking to be paired: the code the user approves it with at a terminal, and the secret id the
// device claims its token with once they have.
type Pairing struct {
	ID      string
	Code    string
	Name    string
	Created time.Time
}

// PairingLife is how long a pairing waits for the user's approval.
const PairingLife = 10 * time.Minute

// ErrPending marks a pairing the user has not approved yet.
var ErrPending = errors.New("not approved yet")

// codeLetters are consonants only, as RFC 8628 advises: no digits or vowels to misread, and no words spelled by
// chance.
const codeLetters = "BCDFGHJKLMNPQRSTVWXZ"

// MaxWaiting is how many devices may wait to be paired at once, so that nobody fills kamar's database with them.
const MaxWaiting = 10

// ErrTooManyWaiting is StartPairing's answer when MaxWaiting devices already wait.
var ErrTooManyWaiting = errors.New("too many devices are waiting to be paired: try again in a few minutes")

// StartPairing records a device's request to be paired, by its name.
func (s *Store) StartPairing(name string) (Pairing, error) {
	if _, err := s.db.Exec(`DELETE FROM pairings WHERE created_at < ?`, stamp(time.Now().Add(-PairingLife))); err != nil {
		return Pairing{}, err
	}
	var waiting int
	if err := s.db.QueryRow(`SELECT count(*) FROM pairings WHERE token = ''`).Scan(&waiting); err != nil {
		return Pairing{}, err
	}
	if waiting >= MaxWaiting {
		return Pairing{}, ErrTooManyWaiting
	}
	p := Pairing{Name: name, Created: time.Now().UTC().Truncate(time.Second)}
	var err error
	for range 5 {
		p.ID, p.Code = secret(16), code()
		_, err = s.db.Exec(`INSERT INTO pairings (id, code, name, created_at) VALUES (?, ?, ?, ?)`, p.ID, p.Code, p.Name, stamp(p.Created))
		if err == nil || !isUnique(err) {
			break
		}
	}
	return p, err
}

// WaitingPairing is the pairing that waits with a code, to show the user which device it is before they approve it.
func (s *Store) WaitingPairing(given string) (Pairing, error) {
	p, token, err := s.pairing(given)
	switch {
	case err != nil:
		return p, err
	case token != "":
		return p, fmt.Errorf("the code %s was approved already", given)
	case time.Since(p.Created) > PairingLife:
		return p, fmt.Errorf("the code %s expired: ask the device for a new one", given)
	}
	return p, nil
}

func (s *Store) pairing(given string) (Pairing, string, error) {
	c := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(given)))
	if len(c) == 8 {
		c = c[:4] + "-" + c[4:]
	}
	var p Pairing
	var created, token string
	err := s.db.QueryRow(`SELECT id, code, name, created_at, token FROM pairings WHERE code = ?`, c).Scan(&p.ID, &p.Code, &p.Name, &created, &token)
	p.Created = parse(created)
	if errors.Is(err, sql.ErrNoRows) {
		return p, "", fmt.Errorf("no device waits with the code %s", given)
	}
	return p, token, err
}

// ApprovePairing pairs the device that shows a code: it gets a device and a token, which it claims next.
func (s *Store) ApprovePairing(given string) (Device, error) {
	p, token, err := s.pairing(given)
	created := p.Created
	switch {
	case err != nil:
		return Device{}, err
	case token != "":
		return Device{}, fmt.Errorf("the code %s was approved already", given)
	case time.Since(created) > PairingLife:
		return Device{}, fmt.Errorf("the code %s expired: ask the device for a new one", given)
	}
	token = "kamar_" + secret(32)
	d := Device{ID: newID(), Name: p.Name, Created: time.Now().UTC().Truncate(time.Second)}
	tx, err := s.db.Begin()
	if err != nil {
		return d, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO devices (id, name, token_hash, created_at) VALUES (?, ?, ?, ?)`, d.ID, d.Name, hash(token), stamp(d.Created)); err != nil {
		return d, err
	}
	if _, err := tx.Exec(`UPDATE pairings SET token = ? WHERE id = ?`, token, p.ID); err != nil {
		return d, err
	}
	return d, tx.Commit()
}

// ClaimPairing gives a paired device its token, once: ErrPending until the user approves it.
func (s *Store) ClaimPairing(id string) (string, error) {
	var created, token string
	err := s.db.QueryRow(`SELECT created_at, token FROM pairings WHERE id = ?`, id).Scan(&created, &token)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", errors.New("no such pairing: start again")
	case err != nil:
		return "", err
	case token == "" && time.Since(parse(created)) > PairingLife:
		_, _ = s.db.Exec(`DELETE FROM pairings WHERE id = ?`, id)
		return "", errors.New("the pairing expired: start again")
	case token == "":
		return "", ErrPending
	}
	_, err = s.db.Exec(`DELETE FROM pairings WHERE id = ?`, id)
	return token, err
}

// DeviceByToken is the device that holds a token, which is now seen.
func (s *Store) DeviceByToken(token string) (Device, error) {
	var d Device
	var created, seen string
	err := s.db.QueryRow(`SELECT id, name, created_at, seen_at FROM devices WHERE token_hash = ?`, hash(token)).Scan(&d.ID, &d.Name, &created, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return d, errors.New("no device holds this token")
	}
	if err != nil {
		return d, err
	}
	d.Created, d.Seen = parse(created), parse(seen)
	if now := time.Now(); now.Sub(d.Seen) > time.Minute {
		_, _ = s.db.Exec(`UPDATE devices SET seen_at = ? WHERE id = ?`, stamp(now), d.ID)
		d.Seen = now.UTC().Truncate(time.Second)
	}
	return d, nil
}

// Devices returns the paired devices, the latest paired first.
func (s *Store) Devices() ([]Device, error) {
	return many(s.db, `SELECT id, name, created_at, seen_at FROM devices ORDER BY created_at DESC, rowid DESC`, func(row scanner) (Device, error) {
		var d Device
		var created, seen string
		err := row.Scan(&d.ID, &d.Name, &created, &seen)
		d.Created, d.Seen = parse(created), parse(seen)
		return d, err
	})
}

// RemoveDevice unpairs a device: its token stops working, and it gets no more notifications.
func (s *Store) RemoveDevice(id string) error {
	res, err := s.db.Exec(`DELETE FROM devices WHERE id = ?`, id)
	if err := affected(res, err, fmt.Errorf("no such device: %s", id)); err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM subscriptions WHERE device = ?`, id)
	return err
}

func secret(n int) string {
	raw := make([]byte, n)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

func code() string {
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	b := make([]byte, 0, 9)
	for i, r := range raw {
		if i == 4 {
			b = append(b, '-')
		}
		b = append(b, codeLetters[int(r)%len(codeLetters)])
	}
	return string(b)
}

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
