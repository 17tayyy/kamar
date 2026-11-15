package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"
)

// Live is kamar.yaml as it is now, for a program that runs for long: it reads the file again when it changes on
// disk, whoever changed it, and Update writes the changes kamar's apps make.
type Live struct {
	path  string
	mu    sync.Mutex
	c     Config
	stamp stamp
	err   error
}

type stamp struct {
	mod  time.Time
	size int64
}

func stampOf(path string) stamp {
	info, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	return stamp{mod: info.ModTime(), size: info.Size()}
}

// Open reads kamar.yaml from path, or from the config folder when path is empty.
func Open(path string) (*Live, error) {
	if path == "" {
		dir, err := Dir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(dir, "kamar.yaml")
	}
	st := stampOf(path)
	c, err := LoadFile(path)
	if err != nil {
		return nil, err
	}
	return &Live{path: path, c: c, stamp: st}, nil
}

// Fixed is a config that never changes on its own and is kept in no file, for tests and commands that run once.
func Fixed(c Config) *Live {
	_ = c.normalize()
	return &Live{c: c.clone()}
}

// Path is the file the config lives in, empty for a fixed one.
func (l *Live) Path() string { return l.path }

// Get is the config as it is now. When the file changed into one kamar cannot read, the last good one stays and
// Err says what is wrong.
func (l *Live) Get() Config {
	if l == nil {
		return Config{Linear: Linear{Label: "kamar"}}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refresh()
	return l.c.clone()
}

// Err is what kept the file from being read the last time it changed, if anything did.
func (l *Live) Err() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refresh()
	return l.err
}

func (l *Live) refresh() {
	if l.path == "" {
		return
	}
	st := stampOf(l.path)
	if st == l.stamp {
		return
	}
	l.stamp = st
	c, err := LoadFile(l.path)
	if err != nil {
		l.err = err
		return
	}
	l.c, l.err = c, nil
}

// Update changes the config with change and keeps it, refusing a change that leaves it one kamar cannot work with.
// It starts from the file as it is on disk, so that it never undoes what someone wrote there by hand.
func (l *Live) Update(change func(*Config) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refresh()
	if l.err != nil {
		return fmt.Errorf("kamar.yaml has to be fixed by hand first: %w", l.err)
	}
	c := l.c.clone()
	if err := change(&c); err != nil {
		return err
	}
	if err := c.normalize(); err != nil {
		return err
	}
	if err := c.check(); err != nil {
		return err
	}
	if l.path != "" {
		if err := save(l.path, c); err != nil {
			return err
		}
		l.stamp = stampOf(l.path)
	}
	l.c = c
	return nil
}

const header = "# kamar's settings. Its apps change them in Settings; what you write here by hand counts too.\n"

func save(path string, c Config) error {
	c = c.clone()
	if c.Linear.Label == "kamar" {
		c.Linear.Label = ""
	}
	if home, err := os.UserHomeDir(); err == nil {
		for i, r := range c.Repos {
			if rest, ok := strings.CutPrefix(r.Source, home+string(filepath.Separator)); ok {
				c.Repos[i].Source = "~/" + filepath.ToSlash(rest)
			}
		}
	}
	var buf bytes.Buffer
	buf.WriteString(header)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	data := buf.Bytes()
	if bytes.Equal(bytes.TrimSpace(data[len(header):]), []byte("{}")) {
		data = []byte(header)
	}
	return WriteFile(path, data, 0o600)
}

// WriteFile replaces the file at path with data in one step, so that a reader never sees half of it, creating
// kamar's folder when it is missing.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// WriteSecret keeps a secret in a file only its owner can read.
func WriteSecret(path, secret string) error {
	secret = strings.TrimSpace(secret)
	switch {
	case secret == "":
		return errors.New("the key is empty")
	case len(secret) > 1024 || strings.ContainsAny(secret, " \t\r\n"):
		return errors.New("that does not look like a key: paste it alone, in one line")
	}
	return WriteFile(path, []byte(secret+"\n"), 0o600)
}
