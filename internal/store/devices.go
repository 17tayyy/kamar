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
	if err := s.read.QueryRow(`SELECT count(*) FROM pairings WHERE token = ''`).Scan(&waiting); err != nil {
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
	err := s.read.QueryRow(`SELECT id, code, name, created_at, token FROM pairings WHERE code = ?`, c).Scan(&p.ID, &p.Code, &p.Name, &created, &token)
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
	err := s.read.QueryRow(`SELECT created_at, token FROM pairings WHERE id = ?`, id).Scan(&created, &token)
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
	err := s.read.QueryRow(`SELECT id, name, created_at, seen_at FROM devices WHERE token_hash = ?`, hash(token)).Scan(&d.ID, &d.Name, &created, &seen)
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
	return many(s.read, `SELECT id, name, created_at, seen_at FROM devices ORDER BY created_at DESC, rowid DESC`, func(row scanner) (Device, error) {
		var d Device
		var created, seen string
		err := row.Scan(&d.ID, &d.Name, &created, &seen)
		d.Created, d.Seen = parse(created), parse(seen)
		return d, err
	})
}

// RemoveDevice unpairs a device: its token stops working, and it gets no more notifications. What kamar stopped on the
// computer it was goes too.
func (s *Store) RemoveDevice(id string) error {
	machine, err := s.machineOfDevice(id)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`DELETE FROM devices WHERE id = ?`, id)
	if err := affected(res, err, fmt.Errorf("no such device: %s", id)); err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM subscriptions WHERE device = ?`, id)
	return errors.Join(err, s.dropAlertsOn(machine))
}

// machineOfDevice is the name of the computer a paired device is, empty when it is none.
func (s *Store) machineOfDevice(id string) (string, error) {
	var machine string
	err := s.db.QueryRow(`SELECT machine FROM devices WHERE id = ?`, id).Scan(&machine)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return machine, err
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

// Machine is one of the user's computers that runs tasks for kamar: its name, the paired device that is kamar there,
// how many tasks it runs at once, when it last asked for work, and the version of kamar it said it runs, if it did.
// Updating says its kamar worker takes no new tasks for now, to update kamar there once those it runs end; one with no
// slots that is not updating is connected only for Claude Code's sessions.
type Machine struct {
	Name     string
	Device   string
	Slots    int
	Seen     time.Time
	Version  string
	Updating bool
	// Memory is how its kamar worker said it holds its tasks to a memory limit, as JSON; empty when it did not say.
	Memory string
	// Disk is the size of its disk and the room left on it, as JSON, as its kamar worker said; empty when it did not say.
	Disk string
}

// Worker says whether a kamar worker runs on the machine, as one updating does though it takes no tasks for now.
func (m Machine) Worker() bool { return m.Slots > 0 || m.Updating }

// Online reports whether the machine asked for work lately, as one that is on does every few seconds.
func (m Machine) Online(now time.Time) bool { return now.Sub(m.Seen) < MachineGone }

// UpdatingNow says whether the machine updates kamar at now: it said so when it last asked for work, lately enough
// for it to be stopped only to swap its kamar.
func (m Machine) UpdatingNow(now time.Time) bool { return m.Updating && now.Sub(m.Seen) < UpdateGone }

// UpdateGone is how long a machine that said it updates kamar may go without asking for work before kamar takes it
// for off.
const UpdateGone = 10 * time.Minute

// MachineGone is how long a machine may go without asking for work before kamar takes it for off.
const MachineGone = time.Minute

// SetMachine records that the paired device is kamar on the computer called name, running up to slots tasks at once,
// and that it just asked for work. A computer's name belongs to one device: another that took it gives it up. What kamar
// stopped on it under another name goes with that name.
func (s *Store) SetMachine(device, name string, slots int) error {
	was, err := s.machineOfDevice(device)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE devices SET machine = '', slots = 0, updating = 0 WHERE machine = ? AND id != ?`, name, device); err != nil {
		return err
	}
	res, err := tx.Exec(`UPDATE devices SET machine = ?, slots = ?, worked_at = ?, asked_at = ? WHERE id = ?`, name, slots, stamp(time.Now()), stamp(time.Now()), device)
	if err := affected(res, err, fmt.Errorf("no such device: %s", device)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil || was == name {
		return err
	}
	return s.dropAlertsOn(was)
}

// SetMachineVersion records the version of kamar the paired device runs.
func (s *Store) SetMachineVersion(device, version string) error {
	_, err := s.db.Exec(`UPDATE devices SET version = ? WHERE id = ?`, version, device)
	return err
}

// SetUpdating records whether the paired device's kamar worker takes no new tasks for now, to update kamar there; it
// reports whether that changed.
func (s *Store) SetUpdating(device string, updating bool) (bool, error) {
	res, err := s.db.Exec(`UPDATE devices SET updating = ? WHERE id = ? AND updating != ?`, updating, device, updating)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Outdated records that the paired device runs version, older than the server's kamar, and returns since when it has
// run that version while outdated, now if it just began to.
func (s *Store) Outdated(device, version string, now time.Time) (time.Time, error) {
	if _, err := s.db.Exec(`UPDATE devices SET outdated_at = ?, outdated_version = ? WHERE id = ? AND (outdated_at = '' OR outdated_version != ?)`,
		stamp(now), version, device, version); err != nil {
		return time.Time{}, err
	}
	var at string
	if err := s.read.QueryRow(`SELECT outdated_at FROM devices WHERE id = ?`, device).Scan(&at); err != nil {
		return time.Time{}, err
	}
	return parse(at), nil
}

// Current records that the paired device runs the server's kamar, or one it cannot update to.
func (s *Store) Current(device string) error {
	_, err := s.db.Exec(`UPDATE devices SET outdated_at = '', outdated_version = '' WHERE id = ? AND outdated_at != ''`, device)
	return err
}

// TouchMachine records that kamar on one of the user's computers used kamar's server just now, as a Claude Code session
// on it does, though it asked for no work.
func (s *Store) TouchMachine(device string) error {
	_, err := s.db.Exec(`UPDATE devices SET worked_at = ? WHERE id = ? AND machine != ''`, stamp(time.Now()), device)
	return err
}

// SetMachineMemory records how the paired device's kamar worker holds its tasks to a memory limit, as JSON, and
// reports whether that changed.
func (s *Store) SetMachineMemory(device, memory string) (bool, error) {
	res, err := s.db.Exec(`UPDATE devices SET memory = ? WHERE id = ? AND memory != ?`, memory, device, memory)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// MachineDisk is what was last recorded of the disk of the paired device's kamar worker, as JSON.
func (s *Store) MachineDisk(device string) (string, error) {
	var disk string
	err := s.read.QueryRow(`SELECT disk FROM devices WHERE id = ?`, device).Scan(&disk)
	return disk, err
}

// SetMachineDisk records the disk of the paired device's kamar worker, as JSON, or that it says nothing of it when empty.
func (s *Store) SetMachineDisk(device, disk string) error {
	_, err := s.db.Exec(`UPDATE devices SET disk = ? WHERE id = ?`, disk, device)
	return err
}

// MachineSettings are how a computer of the user's runs tasks as Settings say, over its worker.yaml: how many at once,
// and the most memory they take together, such as 10G, or none when empty. OwnSlots and OwnMemory say that Settings say
// nothing of that one, which stays as its worker.yaml says.
type MachineSettings struct {
	Slots     int    `json:"slots"`
	Memory    string `json:"memory"`
	OwnSlots  bool   `json:"own_slots,omitempty"`
	OwnMemory bool   `json:"own_memory,omitempty"`
}

// Over is ms with what it says nothing of as slots and memory, which are how the computer runs tasks now.
func (ms MachineSettings) Over(slots int, memory string) MachineSettings {
	if ms.OwnSlots {
		ms.Slots = slots
	}
	if ms.OwnMemory {
		ms.Memory = memory
	}
	return ms
}

// MachineSettingsOf returns what Settings say of the computer called name, if they say anything.
func (s *Store) MachineSettingsOf(name string) (MachineSettings, bool, error) {
	var ms MachineSettings
	err := s.read.QueryRow(`SELECT slots, memory, own_slots, own_memory FROM machine_settings WHERE name = ?`, name).
		Scan(&ms.Slots, &ms.Memory, &ms.OwnSlots, &ms.OwnMemory)
	if errors.Is(err, sql.ErrNoRows) {
		return ms, false, nil
	}
	return ms, err == nil, err
}

// ChangeMachineSettings keeps only what comes, slots or memory, of what Settings say of the computer called name. The
// other stays as they said it or, when they said nothing, as its worker.yaml does.
func (s *Store) ChangeMachineSettings(name string, slots *int, memory *string) error {
	ms := MachineSettings{OwnSlots: slots == nil, OwnMemory: memory == nil}
	if slots != nil {
		ms.Slots = *slots
	}
	if memory != nil {
		ms.Memory = *memory
	}
	_, err := s.db.Exec(`INSERT INTO machine_settings (name, slots, memory, own_slots, own_memory) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			slots = CASE WHEN excluded.own_slots THEN slots ELSE excluded.slots END, own_slots = own_slots AND excluded.own_slots,
			memory = CASE WHEN excluded.own_memory THEN memory ELSE excluded.memory END, own_memory = own_memory AND excluded.own_memory`,
		name, ms.Slots, ms.Memory, ms.OwnSlots, ms.OwnMemory)
	return err
}

// ForgetMachineSettings drops what Settings say of the computer called name, which then runs tasks as its worker.yaml
// says. Until it was told so and asks again, how it runs them is what was forgotten: GoingBack says it.
func (s *Store) ForgetMachineSettings(name string) error {
	res, err := s.db.Exec(`DELETE FROM machine_settings WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	return s.SetFlag(goingBack(name), newID())
}

// goingBack is the flag that keeps, by computer, that what Settings said of it was forgotten: an id of that time until
// the computer is told, and told until it asks again.
func goingBack(machine string) string { return "going-back:" + machine }

const toldBack = "told"

// GoingBack says whether the computer called name has yet to say how it runs tasks by its own worker.yaml, since what
// Settings said of it was forgotten; untold is the time it was, for ToldBack, while the computer was not told.
func (s *Store) GoingBack(name string) (going bool, untold string, err error) {
	v, _, err := s.Flag(goingBack(name))
	if v == toldBack {
		return true, "", err
	}
	return v != "", v, err
}

// ToldBack keeps that the computer called name was told what was forgotten at untold, unless more was since.
func (s *Store) ToldBack(name, untold string) error {
	_, err := s.db.Exec(`UPDATE flags SET value = ?, updated_at = ? WHERE name = ? AND value = ?`, toldBack, stamp(time.Now()), goingBack(name), untold)
	return err
}

// WentBack keeps that the computer called name, told already, asked again: what it says now is its own. It reports
// whether that changed.
func (s *Store) WentBack(name string) (bool, error) {
	res, err := s.db.Exec(`UPDATE flags SET value = '', updated_at = ? WHERE name = ? AND value = ?`, stamp(time.Now()), goingBack(name), toldBack)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Machines returns the user's computers that run tasks, by name.
func (s *Store) Machines() ([]Machine, error) {
	return many(s.read, `SELECT machine, id, slots, worked_at, version, updating, memory, disk FROM devices WHERE machine != '' ORDER BY machine`, func(row scanner) (Machine, error) {
		var m Machine
		var seen string
		err := row.Scan(&m.Name, &m.Device, &m.Slots, &seen, &m.Version, &m.Updating, &m.Memory, &m.Disk)
		m.Seen = parse(seen)
		return m, err
	})
}

// AddDevice pairs a device at once, without a code: kamar on one of the user's computers, which a paired device asks
// for, or a browser of the person Cloudflare Access signed in. It adds the device by name and returns its token.
func (s *Store) AddDevice(name string) (Device, string, error) {
	token := "kamar_" + secret(32)
	d := Device{ID: newID(), Name: name, Created: time.Now().UTC().Truncate(time.Second)}
	_, err := s.db.Exec(`INSERT INTO devices (id, name, token_hash, created_at) VALUES (?, ?, ?, ?)`, d.ID, d.Name, hash(token), stamp(d.Created))
	return d, token, err
}
