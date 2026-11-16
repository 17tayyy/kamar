// Package selfupdate takes a new version of kamar's desktop app from kamar's page, in pieces, and checks it.
package selfupdate

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"net/url"
	"os"
	"strings"
	"sync"
)

// Message is a message kamar's page sends the app with a new version of it: where it begins, with its version,
// SHA-256 and size; each piece, in order; and where it ends.
type Message struct {
	Kind    string `json:"kind"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Seq     int    `json:"seq"`
	Data    string `json:"data"`
}

// Updater takes a new version of the app from kamar's page, which downloads it from kamar's server with its own
// session, as the app's code cannot pass Cloudflare Access; it takes it only from the page of the server the app
// keeps, and puts it in place only whole and with the SHA-256 the server gave.
type Updater struct {
	mu   sync.Mutex
	file *os.File
	want Message
	sum  hash.Hash
	got  int64
	next int
}

const maxUpdate = 200 << 20

// FromServer reports whether a message came from the main frame of a page of server.
func FromServer(origin, top, server string) bool {
	return sameOrigin(origin, server) && (top == "" || sameOrigin(top, server))
}

func sameOrigin(page, server string) bool {
	p, err1 := url.Parse(page)
	s, err2 := url.Parse(server)
	return err1 == nil && err2 == nil && p.Scheme != "" && strings.EqualFold(p.Scheme, s.Scheme) && strings.EqualFold(p.Host, s.Host)
}

// Take handles one message, for an app at version current,, and returns the path of the new version once it is whole and checked.
func (u *Updater) Take(raw, current string) (string, error) {
	var m Message
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return "", fmt.Errorf("reading the update: %w", err)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	switch m.Kind {
	case "begin":
		u.drop()
		sha, err := hex.DecodeString(m.SHA256)
		switch {
		case m.Version == "" || m.Version == current:
			return "", errors.New("this is the version the app has")
		case err != nil || len(sha) != sha256.Size:
			return "", errors.New("the update has no SHA-256")
		case m.Size <= 0 || m.Size > maxUpdate:
			return "", errors.New("the update's size is not one the app takes")
		}
		f, err := os.CreateTemp("", "kamar-update-*.exe")
		if err != nil {
			return "", err
		}
		u.file, u.want, u.sum, u.got, u.next = f, m, sha256.New(), 0, 0
		return "", nil
	case "chunk":
		if u.file == nil || m.Seq != u.next {
			u.drop()
			return "", errors.New("a piece of the update came out of order")
		}
		data, err := base64.StdEncoding.DecodeString(m.Data)
		if err != nil || u.got+int64(len(data)) > u.want.Size {
			u.drop()
			return "", errors.New("a piece of the update is not right")
		}
		if _, err := u.file.Write(data); err != nil {
			u.drop()
			return "", err
		}
		u.sum.Write(data)
		u.got += int64(len(data))
		u.next++
		return "", nil
	case "end":
		if u.file == nil {
			return "", errors.New("the update ended before it began")
		}
		path := u.file.Name()
		err := u.file.Close()
		u.file = nil
		if err == nil && (u.got != u.want.Size || hex.EncodeToString(u.sum.Sum(nil)) != strings.ToLower(u.want.SHA256)) {
			err = errors.New("the update is not the one kamar's server has: it was not installed")
		}
		if err != nil {
			_ = os.Remove(path)
			return "", err
		}
		return path, nil
	}
	return "", fmt.Errorf("the app does not know %q", m.Kind)
}

func (u *Updater) drop() {
	if u.file != nil {
		path := u.file.Name()
		u.file.Close()
		_ = os.Remove(path)
		u.file = nil
	}
}
