package store

import (
	"fmt"
	"time"
)

// Subscription is where a device takes its notifications while kamar's app is closed: the push service's endpoint
// for it and its keys, as the browser gives them, the language it reads, and how the last one sent went.
type Subscription struct {
	Endpoint string
	Device   string
	P256dh   string
	Auth     string
	Lang     string
	Created  time.Time
	Sent     time.Time
	Error    string
}

// Subscribe keeps a device's subscription, replacing the one it had at the same endpoint.
func (s *Store) Subscribe(sub Subscription) error {
	_, err := s.db.Exec(`INSERT INTO subscriptions (endpoint, device, p256dh, auth, lang, created_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(endpoint) DO UPDATE SET device = excluded.device, p256dh = excluded.p256dh, auth = excluded.auth,
			lang = excluded.lang, error = ''`,
		sub.Endpoint, sub.Device, sub.P256dh, sub.Auth, sub.Lang, stamp(time.Now()))
	return err
}

// Subscriptions returns the subscriptions of one device, or of all when device is empty.
func (s *Store) Subscriptions(device string) ([]Subscription, error) {
	return many(s.read, `SELECT endpoint, device, p256dh, auth, lang, created_at, sent_at, error FROM subscriptions
		WHERE ? = '' OR device = ? ORDER BY created_at`, func(row scanner) (Subscription, error) {
		var sub Subscription
		var created, sent string
		err := row.Scan(&sub.Endpoint, &sub.Device, &sub.P256dh, &sub.Auth, &sub.Lang, &created, &sent, &sub.Error)
		sub.Created, sub.Sent = parse(created), parse(sent)
		return sub, err
	}, device, device)
}

// Unsubscribe forgets a subscription, of the given device only when device is set.
func (s *Store) Unsubscribe(endpoint, device string) error {
	res, err := s.db.Exec(`DELETE FROM subscriptions WHERE endpoint = ? AND (? = '' OR device = ?)`, endpoint, device, device)
	return affected(res, err, fmt.Errorf("no such subscription"))
}

// Sent keeps how sending to a subscription went: failure is empty when it went well.
func (s *Store) Sent(endpoint, failure string) error {
	_, err := s.db.Exec(`UPDATE subscriptions SET sent_at = ?, error = ? WHERE endpoint = ?`, stamp(time.Now()), failure, endpoint)
	return err
}

// FinishedSince returns the tasks that finished at or after since, the earliest first.
func (s *Store) FinishedSince(since time.Time) ([]Task, error) {
	return many(s.read, `SELECT `+lineColumns+` FROM tasks WHERE finished_at != '' AND finished_at >= ? ORDER BY finished_at, rowid`,
		scanLine, stamp(since))
}

// ProposedSince returns the proposals made at or after since, the earliest first.
func (s *Store) ProposedSince(since time.Time) ([]Proposal, error) {
	return many(s.read, `SELECT `+proposalColumns+` FROM proposals WHERE created_at >= ? ORDER BY created_at, rowid`,
		scanProposal, stamp(since))
}
