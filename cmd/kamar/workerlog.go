package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
)

// How large kamar worker's log grows before it starts another, and how many past ones it keeps beside it.
const (
	workerLogMost = 5 << 20
	workerLogKept = 4
)

// workerLog is the log kamar worker keeps of itself on this computer, whatever it was started with: what it says, and
// how it crashed. The past ones are Path with .1, the newest, .2 and so on.
type workerLog struct {
	Path string
	Most int64
	Kept int

	mu   sync.Mutex
	file *os.File
	size int64
}

func workerLogFile() (string, error) {
	dir, err := brainStateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "worker.log"), nil
}

func openWorkerLog() (*workerLog, error) {
	path, err := workerLogFile()
	if err != nil {
		return nil, err
	}
	l := &workerLog{Path: path, Most: workerLogMost, Kept: workerLogKept}
	return l, l.open()
}

func (l *workerLog) open() error {
	if err := os.MkdirAll(filepath.Dir(l.Path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(l.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		return errors.Join(err, f.Close())
	}
	l.file, l.size = f, st.Size()
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	return nil
}

// Say writes a line with when it was said. A nil log, one that could not be opened, says nothing.
func (l *workerLog) Say(line string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	text := time.Now().Format("2006-01-02 15:04:05") + " " + strings.TrimRight(line, "\n") + "\n"
	if l.file != nil && l.size > 0 && l.size+int64(len(text)) > l.Most {
		l.rotate()
	}
	if l.file == nil && l.open() != nil {
		return
	}
	n, _ := l.file.WriteString(text)
	l.size += int64(n)
}

func (l *workerLog) rotate() {
	l.close()
	past := func(n int) string { return l.Path + "." + strconv.Itoa(n) }
	_ = os.Remove(past(l.Kept))
	for n := l.Kept - 1; n >= 1; n-- {
		_ = os.Rename(past(n), past(n+1))
	}
	_ = os.Rename(l.Path, past(1))
}

func (l *workerLog) close() {
	if l.file != nil {
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		_ = l.file.Close()
		l.file = nil
	}
}

func (l *workerLog) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.close()
}

// endedBadly is what to say of the kamar worker that ran here before, when it ended without stopping, as one the kernel
// kills does; empty when it stopped, or this one goes on in its process, as after an update.
func endedBadly() string {
	s, running := readWorkerState()
	if running || s.PID <= 0 || s.PID == os.Getpid() {
		return ""
	}
	said := fmt.Sprintf("the kamar worker that ran here before, pid %d, ended without stopping", s.PID)
	if len(s.Tasks) > 0 {
		said += ", with these tasks running: " + strings.Join(s.Tasks, ", ")
	}
	return said
}
