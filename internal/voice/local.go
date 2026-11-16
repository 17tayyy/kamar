package voice

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Local is kamar whisper on this machine, run only while it is needed: it starts with the first recording and stops
// once none came for Idle, which gives the GPU's memory back to whatever else the user does.
type Local struct {
	Command []string
	URL     string
	Idle    time.Duration
	Say     func(string)
	// Log, when set, takes what the transcriber prints.
	Log io.Writer

	mu    sync.Mutex
	cmd   *exec.Cmd
	last  time.Time
	timer *time.Timer
}

// Transcribe starts the transcriber if it is not running, and has it transcribe audio.
func (l *Local) Transcribe(ctx context.Context, audio []byte, contentType, language string) (string, error) {
	if err := l.ensure(ctx); err != nil {
		return "", err
	}
	text, err := Transcribe(ctx, l.url(), audio, contentType, language)
	l.mu.Lock()
	l.last = time.Now()
	l.mu.Unlock()
	return text, err
}

// Stop stops the transcriber, if it runs.
func (l *Local) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stop()
}

func (l *Local) url() string {
	if l.URL != "" {
		return l.URL
	}
	return LocalURL
}

func (l *Local) idle() time.Duration {
	if l.Idle > 0 {
		return l.Idle
	}
	return 10 * time.Minute
}

func (l *Local) health() string {
	return strings.TrimSuffix(l.url(), "/v1/audio/transcriptions") + "/health"
}

func (l *Local) healthy(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.health(), nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

func (l *Local) ensure(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last = time.Now()
	if l.cmd != nil && l.healthy(ctx) {
		return nil
	}
	if l.cmd == nil {
		if len(l.Command) == 0 {
			return errors.New("there is no transcriber to start on this computer")
		}
		cmd := exec.Command(l.Command[0], l.Command[1:]...)
		cmd.SysProcAttr = procAttr()
		if l.Log != nil {
			cmd.Stdout, cmd.Stderr = l.Log, l.Log
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		l.cmd = cmd
		l.say("starting the transcriber, for a recording")
		go func() {
			_ = cmd.Wait()
			l.mu.Lock()
			if l.cmd == cmd {
				l.cmd = nil
			}
			l.mu.Unlock()
		}()
	}
	// The first start downloads the model, which takes minutes; later ones load it from disk in seconds.
	deadline := time.Now().Add(5 * time.Minute)
	for !l.healthy(ctx) {
		if l.cmd == nil {
			return errors.New("the transcriber on this computer stopped as it started")
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			l.stop()
			return errors.New("the transcriber on this computer did not start in time")
		}
		l.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
		l.mu.Lock()
	}
	if l.timer == nil {
		l.timer = time.AfterFunc(l.idle(), l.idleCheck)
	}
	return nil
}

func (l *Local) idleCheck() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.timer = nil
	if l.cmd == nil {
		return
	}
	if left := l.idle() - time.Since(l.last); left > 0 {
		l.timer = time.AfterFunc(left, l.idleCheck)
		return
	}
	l.say("stopping the transcriber, unused for a while")
	l.stop()
}

// stop stops the transcriber and all it started; the lock is held.
func (l *Local) stop() {
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	cmd := l.cmd
	l.cmd = nil
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	go func() {
		time.Sleep(5 * time.Second)
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}()
}

func (l *Local) say(line string) {
	if l.Say != nil {
		l.Say(line)
	}
}
