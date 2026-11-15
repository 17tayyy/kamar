// Package voice turns what the user says into text for Strange: it sends a recording to a transcription endpoint
// that speaks OpenAI's API, and keeps running the command that serves one on this machine.
package voice

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/17tayyy/kamar/internal/config"
)

// Whisper is a transcription service that runs on this machine with faster-whisper, on its GPU when it has one.
//
//go:embed whisper.py
var Whisper []byte

// LocalURL is where kamar whisper listens by default.
const LocalURL = "http://127.0.0.1:8178/v1/audio/transcriptions"

// extensions name a recording's file after the formats browsers record in, so that the decoder knows it.
var extensions = map[string]string{"audio/webm": ".webm", "video/webm": ".webm", "audio/mp4": ".m4a", "audio/ogg": ".ogg",
	"audio/wav": ".wav", "audio/x-wav": ".wav", "audio/mpeg": ".mp3"}

// Transcribe sends audio, of the given content type, to the endpoint at url and returns what it heard.
func Transcribe(ctx context.Context, url string, audio []byte, contentType, language string) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	ext, ok := extensions[strings.TrimSpace(strings.Split(contentType, ";")[0])]
	if !ok {
		ext = ".webm"
	}
	part, err := w.CreateFormFile("file", "speech"+ext)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(audio); err != nil {
		return "", err
	}
	_ = w.WriteField("model", "whisper-1")
	if language != "" {
		_ = w.WriteField("language", language)
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("the transcription service does not answer at %s: is it running?", url)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		Text  string          `json:"text"`
		Error json.RawMessage `json:"error"`
	}
	_ = json.Unmarshal(data, &out)
	if resp.StatusCode != http.StatusOK {
		var why struct {
			Message string `json:"message"`
		}
		var plain string
		switch {
		case json.Unmarshal(out.Error, &plain) == nil && plain != "":
			return "", fmt.Errorf("transcribing: %s", plain)
		case json.Unmarshal(out.Error, &why) == nil && why.Message != "":
			return "", fmt.Errorf("transcribing: %s", why.Message)
		}
		return "", fmt.Errorf("transcribing: %d %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return strings.TrimSpace(out.Text), nil
}

// Keep runs the command of the voice settings until ctx ends, starting it again when it stops, after a pause that
// grows while it keeps failing, and when the settings name another. Its output goes to log.
func Keep(ctx context.Context, cfg *config.Live, log io.Writer, say func(string)) {
	var cmd *exec.Cmd
	var current string
	exited := make(chan error, 1)
	wait := time.Second
	stop := func() {
		if cmd == nil {
			return
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-exited
		}
		cmd = nil
	}
	defer stop()
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	var retryAt time.Time
	for {
		want := strings.TrimSpace(cfg.Get().Voice.Command)
		if want != current {
			stop()
			current, retryAt, wait = want, time.Time{}, time.Second
		}
		if cmd == nil && want != "" && time.Now().After(retryAt) {
			c := exec.Command("sh", "-c", want)
			c.Stdout, c.Stderr = log, log
			c.Env = os.Environ()
			c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := c.Start(); err != nil {
				say("voice: " + err.Error())
				retryAt = time.Now().Add(wait)
			} else {
				cmd = c
				say("voice: serving transcription with " + want)
				go func() { exited <- c.Wait() }()
			}
		}
		select {
		case <-ctx.Done():
			return
		case err := <-exited:
			say(fmt.Sprintf("voice: the transcription command stopped (%v); starting it again in %s", err, wait))
			cmd = nil
			retryAt = time.Now().Add(wait)
			wait = min(wait*2, time.Minute)
		case <-tick.C:
		}
	}
}
