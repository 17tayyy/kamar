// Package push sends Web Push messages, the notifications a phone or a browser shows while kamar's app is closed.
// Each message is encrypted for the one device that subscribed (RFC 8291) and signed as kamar's server (VAPID,
// RFC 8292), so the push service that carries it, Apple's, Google's or Mozilla's, cannot read it.
package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// DefaultContact is who the push services may write to about kamar's messages when the user has not said: they
// ask every server for one, and Apple refuses messages without it.
const DefaultContact = "mailto:push@example.com"

// Keys are the server's own keys, which sign every message: devices subscribe with the public one, and only
// messages signed with the private one reach them.
type Keys struct {
	private *ecdsa.PrivateKey
}

// LoadKeys reads the server's keys from path, making them the first time, readable only by the user.
func LoadKeys(path string) (*Keys, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return makeKeys(path)
	}
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("%s holds no key", path)
	}
	k, err := x509.ParseECPrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return &Keys{k}, nil
}

func makeKeys(path string) (*Keys, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return LoadKeys(path)
	}
	if err != nil {
		return nil, err
	}
	if err := pem.Encode(f, &pem.Block{Type: "EC PRIVATE KEY", Bytes: der}); err != nil {
		f.Close()
		return nil, err
	}
	return &Keys{k}, f.Close()
}

// Public is the key devices subscribe with, as the browser's applicationServerKey takes it.
func (k *Keys) Public() string {
	pub, _ := k.private.PublicKey.Bytes()
	return b64(pub)
}

// Subscription is where one device takes its messages: the push service's endpoint for it, and the keys its
// messages are encrypted with, as the browser gives them.
type Subscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// ErrGone marks a subscription the push service no longer has, such as when the user turned notifications off on
// the device: there is no point sending to it again.
var ErrGone = errors.New("the device no longer takes notifications")

// Sender sends messages as the server with Keys, giving Contact to the push services.
type Sender struct {
	Keys    *Keys
	Contact string
	Client  *http.Client
}

// Message is what to send: Payload, which the device reads, how long the push service may keep it while the
// device is off, and its Urgency, "normal" or "high".
type Message struct {
	Payload []byte
	TTL     time.Duration
	Urgency string
}

// Send delivers a message to one device.
func (s *Sender) Send(ctx context.Context, sub Subscription, m Message) error {
	u, err := url.Parse(sub.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("the device gave no push service to send to: %q", sub.Endpoint)
	}
	body, err := encrypt(sub, m.Payload, nil, nil)
	if err != nil {
		return err
	}
	contact := s.Contact
	if contact == "" {
		contact = DefaultContact
	}
	token, err := s.Keys.token(u.Scheme+"://"+u.Host, contact, time.Now().Add(12*time.Hour))
	if err != nil {
		return err
	}
	ttl := m.TTL
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", strconv.Itoa(int(ttl.Seconds())))
	if m.Urgency != "" {
		req.Header.Set("Urgency", m.Urgency)
	}
	req.Header.Set("Authorization", "vapid t="+token+", k="+s.Keys.Public())
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	said, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode >= 300:
		return fmt.Errorf("%s answered %s%s", u.Host, res.Status, reason(said))
	}
	return nil
}

// reason is what a push service said when it refused a message, such as Apple's {"reason":"BadJwtToken"}.
func reason(body []byte) string {
	var r struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal(body, &r) == nil && r.Reason != "" {
		return ": " + r.Reason
	}
	if s := strings.TrimSpace(string(body)); s != "" {
		if len(s) > 200 {
			s = s[:200]
		}
		return ": " + s
	}
	return ""
}

// token is the VAPID token that signs a message for the push service at audience.
func (k *Keys) token(audience, contact string, expires time.Time) (string, error) {
	head := b64([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(map[string]any{"aud": audience, "exp": expires.Unix(), "sub": contact})
	if err != nil {
		return "", err
	}
	unsigned := head + "." + b64(claims)
	sum := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, k.private, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return unsigned + "." + b64(sig), nil
}

// encrypt encrypts a payload for one device, as RFC 8291 says, in a single record. salt and local are random when
// nil; the tests give them to check against the RFC's example.
func encrypt(sub Subscription, payload, salt []byte, local *ecdh.PrivateKey) ([]byte, error) {
	theirs, err := unb64(sub.P256dh)
	if err != nil {
		return nil, fmt.Errorf("the device's key: %w", err)
	}
	auth, err := unb64(sub.Auth)
	if err != nil || len(auth) < 16 {
		return nil, errors.New("the device gave no proper secret")
	}
	device, err := ecdh.P256().NewPublicKey(theirs)
	if err != nil {
		return nil, fmt.Errorf("the device's key: %w", err)
	}
	if local == nil {
		if local, err = ecdh.P256().GenerateKey(rand.Reader); err != nil {
			return nil, err
		}
	}
	if salt == nil {
		salt = make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
	}
	shared, err := local.ECDH(device)
	if err != nil {
		return nil, err
	}
	ours := local.PublicKey().Bytes()
	info := append(append([]byte("WebPush: info\x00"), theirs...), ours...)
	mac := hmac.New(sha256.New, auth)
	mac.Write(shared)
	ikm, err := hkdf.Expand(sha256.New, mac.Sum(nil), string(info), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	const record = 4096
	if len(payload)+1+gcm.Overhead() > record {
		return nil, fmt.Errorf("a notification holds at most %d bytes", record-1-gcm.Overhead())
	}
	out := make([]byte, 0, 21+len(ours)+len(payload)+1+gcm.Overhead())
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, record)
	out = append(out, byte(len(ours)))
	out = append(out, ours...)
	return gcm.Seal(out, nonce, append(append([]byte{}, payload...), 2), nil), nil
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// unb64 reads base64 as browsers write it: URL-safe, with or without padding.
func unb64(s string) ([]byte, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	s = strings.NewReplacer("+", "-", "/", "_").Replace(s)
	return base64.RawURLEncoding.DecodeString(s)
}
