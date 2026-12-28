package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Live is kamar.yaml as it is now, for a program that runs for long: it reads the file again when it changes on
// disk, whoever changed it, and Update writes the changes kamar's apps make.
type Live struct {
	path  string
	mu    sync.Mutex
	c     Config
	stamp stamp
	err   error
	// others is how many times the file changed by another hand.
	others int
	// follows is what Follow was given, and changed what OnChange was.
	follows func(Update) string
	changed func(Config)
}

// stamp tells one writing of the file from another, also two of the same length in the same instant.
type stamp struct{ info fs.FileInfo }

func stampOf(path string) stamp {
	info, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	return stamp{info}
}

func (s stamp) is(of stamp) bool {
	if s.info == nil || of.info == nil {
		return s.info == of.info
	}
	return s.info.ModTime().Equal(of.info.ModTime()) && s.info.Size() == of.info.Size() && os.SameFile(s.info, of.info)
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
		return Config{Linear: Linear{Label: DefaultLabel}, GitHub: OnGitHub{Linear: Linear{Label: DefaultLabel}}}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refresh()
	c := l.c.clone()
	c.follows = l.follows
	return c
}

// Follow tells the config what kamar updates itself from when kamar.yaml leaves update.channel out, which depends on
// the kamar that runs: channel says it for the update settings it is given.
func (l *Live) Follow(channel func(Update) string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.follows = channel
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

// ByOthers is how many times the file changed by another hand than this kamar's: the user's, or a kamar mcp of theirs.
func (l *Live) ByOthers() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refresh()
	return l.others
}

func (l *Live) refresh() {
	if l.path == "" {
		return
	}
	st := stampOf(l.path)
	if st.is(l.stamp) {
		return
	}
	l.stamp = st
	l.others++
	c, err := LoadFile(l.path)
	if err != nil {
		l.err = err
		return
	}
	l.c, l.err = c, nil
	l.tell()
}

// OnChange has do told of the config, now and each time it changes. It must not ask anything of l.
func (l *Live) OnChange(do func(Config)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refresh()
	l.changed = do
	l.tell()
}

func (l *Live) tell() {
	if l.changed != nil {
		l.changed(l.c.clone())
	}
}

// BrokenError is why kamar saves nothing while its file is one it cannot read: Err is what is wrong with it.
type BrokenError struct{ Err error }

func (e *BrokenError) Error() string {
	return fmt.Sprintf("kamar.yaml has to be fixed by hand first: %v", e.Err)
}

func (e *BrokenError) Unwrap() error { return e.Err }

// Update changes the config with change and keeps it, refusing a change that leaves it one kamar cannot work with.
// It starts from the file as it is on disk, so that it never undoes what someone wrote there by hand.
func (l *Live) Update(change func(*Config) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.path != "" {
		// A kamar mcp on this computer saves too, from a process of its own.
		unlock, err := Lock(filepath.Join(filepath.Dir(l.path), "."+filepath.Base(l.path)+".lock"))
		if err != nil {
			return err
		}
		defer unlock()
	}
	l.refresh()
	if l.err != nil {
		return &BrokenError{l.err}
	}
	c := l.c.clone()
	c.follows = l.follows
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
	l.tell()
	return nil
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
