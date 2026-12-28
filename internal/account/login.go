package account

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/proc"
)

// The stages of signing in to an account: Claude Code starts, it waits for the code of its page at URL, it checks the
// code, and it ended well or badly.
const (
	Opening  = "opening"
	Waiting  = "code"
	Checking = "checking"
	Done     = "done"
	Failed   = "failed"
)

// LoginLife is how long signing in waits for the user.
const LoginLife = 10 * time.Minute

// Login is how signing in to an account goes: Folder is where it is kept, URL Claude's page that gives the code, and
// Error why it failed. For is AddAccount for another account of the computer's, empty for that of its Remote Control.
type Login struct {
	Stage  string    `json:"stage"`
	For    string    `json:"for,omitempty"`
	Folder string    `json:"folder,omitempty"`
	URL    string    `json:"url,omitempty"`
	Error  string    `json:"error,omitempty"`
	At     time.Time `json:"at"`
}

// AddAccount is what a Login or an Order is for when it signs in to another account of the computer's, which nothing
// uses until the user chooses it, instead of to that of its Remote Control.
const AddAccount = "add"

// Order is what a computer is to do about signing in: start it, in Folder, give Claude Code the code of its page, or
// cancel it; For as Login's.
type Order struct {
	Do     string `json:"do"`
	For    string `json:"for,omitempty"`
	Folder string `json:"folder,omitempty"`
	Code   string `json:"code,omitempty"`
}

var loginURL = regexp.MustCompile(`https://[^\s\x1b]+`)

// signIn is one claude auth login that runs.
type signIn struct {
	mu        sync.Mutex
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	cancelled bool
	// over says the process ended, so that its number is no longer its own to stop.
	over bool
}

// startSignIn runs claude auth login at bin for the account of dir, telling on how it goes, until it ends or ctx does.
func startSignIn(ctx context.Context, bin, dir, folder string, on func(Login)) (*signIn, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, "auth", "login", "--claudeai")
	cmd.Env = proc.ClaudeEnvIn(dir)
	cmd.Dir = dir
	proc.OwnGroup(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	on(Login{Stage: Opening, Folder: folder})
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s := &signIn{cmd: cmd, stdin: stdin}
	ctx, done := context.WithTimeout(ctx, LoginLife)
	context.AfterFunc(ctx, s.stop)
	go func() {
		defer done()
		// The question for the code ends in no newline, so what it says is read as it comes.
		var said []byte
		buf, asked := make([]byte, 4096), false
		for {
			n, err := stdout.Read(buf)
			said = append(said, buf[:n]...)
			if at := loginURL.FindIndex(said); !asked && at != nil && at[1] < len(said) {
				asked = true
				on(Login{Stage: Waiting, Folder: folder, URL: string(said[at[0]:at[1]])})
			}
			if err != nil {
				break
			}
		}
		err := cmd.Wait()
		s.mu.Lock()
		s.over = true
		cancelled := s.cancelled
		s.mu.Unlock()
		switch {
		case cancelled:
			return
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			on(Login{Stage: Failed, Folder: folder, Error: "nobody finished signing in within " + LoginLife.String()})
			return
		case err != nil && errors.Is(ctx.Err(), context.Canceled):
			on(Login{Stage: Failed, Folder: folder, Error: "kamar stopped there before the account connected"})
			return
		case err != nil:
			why := strings.TrimSpace(stderr.String())
			if why == "" {
				why = err.Error()
			}
			on(Login{Stage: Failed, Folder: folder, Error: why})
			return
		}
		who, err := Identify(context.WithoutCancel(ctx), bin, dir)
		if err == nil && !who.SignedIn {
			err = errors.New("Claude Code ended without signing in")
		}
		if err != nil {
			on(Login{Stage: Failed, Folder: folder, Error: err.Error()})
			return
		}
		on(Login{Stage: Done, Folder: folder})
	}()
	return s, nil
}

func (s *signIn) give(code string) error {
	code = strings.TrimSpace(code)
	if code == "" || strings.ContainsAny(code, "\r\n") {
		return errors.New("give the code Claude's page shows, in one line")
	}
	_, err := fmt.Fprintln(s.stdin, code)
	return err
}

func (s *signIn) cancel() {
	s.mu.Lock()
	s.cancelled = true
	s.mu.Unlock()
	s.stop()
}

func (s *signIn) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.over {
		proc.Terminate(s.cmd)
	}
}
