// Package vault keeps the secrets the user gives kamar's agents, such as an API key a task needs, encrypted at rest
// with a key of the server's own, and hands them only to the runs that use them, as environment variables.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Name is what a secret may be called: an environment variable's name, as its runs get it.
var Name = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

// Vault is the secrets of each repository, in kamar's database, sealed with the key in KeyFile.
type Vault struct {
	DB      *sql.DB
	KeyFile string
	key     []byte
}

// Secret is a secret's name and when it was last set, never its value, with the hosts and the header it goes in when
// kamar.yaml gives it any.
type Secret struct {
	Name    string    `json:"name"`
	Updated time.Time `json:"updated"`
	Hosts   []string  `json:"hosts,omitempty"`
	Header  string    `json:"header,omitempty"`
}

const schema = `CREATE TABLE IF NOT EXISTS secrets (
	scope      TEXT NOT NULL,
	name       TEXT NOT NULL,
	value      BLOB NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (scope, name)
)`

func (v *Vault) aead() (cipher.AEAD, error) {
	if v.key == nil {
		key, err := os.ReadFile(v.KeyFile)
		if errors.Is(err, os.ErrNotExist) {
			key = make([]byte, 32)
			if _, err := rand.Read(key); err != nil {
				return nil, err
			}
			if err := os.MkdirAll(filepath.Dir(v.KeyFile), 0o700); err != nil {
				return nil, err
			}
			if err := os.WriteFile(v.KeyFile, key, 0o600); err != nil {
				return nil, err
			}
		} else if err != nil {
			return nil, err
		}
		if len(key) != 32 {
			return nil, fmt.Errorf("%s is not a key of kamar's vault", v.KeyFile)
		}
		v.key = key
	}
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (v *Vault) ready() error {
	_, err := v.DB.Exec(schema)
	return err
}

// Set keeps a secret of a repository, sealed, replacing the one of that name.
func (v *Vault) Set(scope, name, value string) error {
	if !Name.MatchString(name) {
		return fmt.Errorf("%q is not a name for a secret: capitals, digits and underscores, as an environment variable", name)
	}
	if value == "" {
		return errors.New("the secret is empty")
	}
	if err := v.ready(); err != nil {
		return err
	}
	a, err := v.aead()
	if err != nil {
		return err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := a.Seal(nonce, nonce, []byte(value), []byte(scope+"\x00"+name))
	_, err = v.DB.Exec(`INSERT INTO secrets (scope, name, value, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (scope, name) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		scope, name, sealed, time.Now().UTC().Format(time.RFC3339))
	return err
}

// Delete forgets a secret.
func (v *Vault) Delete(scope, name string) error {
	if err := v.ready(); err != nil {
		return err
	}
	_, err := v.DB.Exec(`DELETE FROM secrets WHERE scope = ? AND name = ?`, scope, name)
	return err
}

// List names a repository's secrets, without their values.
func (v *Vault) List(scope string) ([]Secret, error) {
	if err := v.ready(); err != nil {
		return nil, err
	}
	rows, err := v.DB.Query(`SELECT name, updated_at FROM secrets WHERE scope = ? ORDER BY name`, scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Secret{}
	for rows.Next() {
		var s Secret
		var at string
		if err := rows.Scan(&s.Name, &at); err != nil {
			return nil, err
		}
		s.Updated, _ = time.Parse(time.RFC3339, at)
		out = append(out, s)
	}
	return out, rows.Err()
}

// Env is a repository's secrets as its runs get them, name to value.
func (v *Vault) Env(scope string) (map[string]string, error) {
	if err := v.ready(); err != nil {
		return nil, err
	}
	rows, err := v.DB.Query(`SELECT name, value FROM secrets WHERE scope = ?`, scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	a, err := v.aead()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for rows.Next() {
		var name string
		var sealed []byte
		if err := rows.Scan(&name, &sealed); err != nil {
			return nil, err
		}
		if len(sealed) < a.NonceSize() {
			continue
		}
		plain, err := a.Open(nil, sealed[:a.NonceSize()], sealed[a.NonceSize():], []byte(scope+"\x00"+name))
		if err != nil {
			return nil, fmt.Errorf("the secret %s cannot be opened with this vault's key", name)
		}
		out[name] = string(plain)
	}
	return out, rows.Err()
}

// Redact hides the values of secrets in text, each as [secret NAME]: what a run writes stays in logs and reports.
func Redact(text string, secrets map[string]string) string {
	for name, value := range secrets {
		// A value this short would hide ordinary words: it is not one anyone pastes as a key.
		if len(value) >= 6 {
			text = strings.ReplaceAll(text, value, "[secret "+name+"]")
		}
	}
	return text
}
