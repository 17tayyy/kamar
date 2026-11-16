package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/17tayyy/kamar/internal/config"
)

// Deepgram writes down what the user says with Deepgram's Nova-3, as they say it: kamar's server streams the
// recording to Deepgram and hears back what was said so far, and in the end all of it. The key stays on the server;
// Deepgram is asked not to keep the audio to train its models.
type Deepgram struct {
	Key string
	// Language is what the user speaks, such as es; empty, Deepgram tells it among the languages Nova-3 knows.
	Language string
	// API is Deepgram's address, which tests change.
	API  string
	HTTP *http.Client
}

// DeepgramKeyFile is where kamar keeps its Deepgram key: deepgram-token in kamar's config folder.
func DeepgramKeyFile() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "deepgram-token"), nil
}

// ReadDeepgramKey reads the key, refusing a file others can read.
func ReadDeepgramKey() (string, error) {
	path, err := DeepgramKeyFile()
	if err != nil {
		return "", err
	}
	return config.ReadSecret(path, "create an API key in Deepgram's console")
}

func (d Deepgram) api() string {
	if d.API != "" {
		return strings.TrimSuffix(d.API, "/")
	}
	return "https://api.deepgram.com"
}

func (d Deepgram) client() *http.Client {
	if d.HTTP != nil {
		return d.HTTP
	}
	return &http.Client{Timeout: 2 * time.Minute}
}

// query is how kamar asks Deepgram to write down speech: Nova-3, with punctuation and formatting, keeping nothing.
func (d Deepgram) query(live bool) url.Values {
	q := url.Values{"model": {"nova-3"}, "smart_format": {"true"}, "punctuate": {"true"}, "mip_opt_out": {"true"}}
	if d.Language != "" {
		q.Set("language", d.Language)
	} else {
		q.Set("language", "multi")
	}
	if live {
		q.Set("interim_results", "true")
	}
	return q
}

// Check says whose the key is, by the name of its first project, which also proves it works.
func (d Deepgram) Check(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.api()+"/v1/projects", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Token "+d.Key)
	res, err := d.client().Do(req)
	if err != nil {
		return "", fmt.Errorf("deepgram: %w", err)
	}
	defer res.Body.Close()
	var out struct {
		Projects []struct {
			Name string `json:"name"`
		} `json:"projects"`
	}
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return "", errors.New("deepgram: the key is not valid")
	}
	if res.StatusCode != http.StatusOK || json.Unmarshal(data, &out) != nil {
		return "", fmt.Errorf("deepgram: %s %s", res.Status, strings.TrimSpace(string(data)))
	}
	if len(out.Projects) == 0 {
		return "Deepgram", nil
	}
	return out.Projects[0].Name, nil
}

// Transcribe writes down a whole recording at once.
func (d Deepgram) Transcribe(ctx context.Context, audio []byte, contentType string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.api()+"/v1/listen?"+d.query(false).Encode(), bytes.NewReader(audio))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Token "+d.Key)
	req.Header.Set("Content-Type", strings.TrimSpace(strings.Split(contentType, ";")[0]))
	res, err := d.client().Do(req)
	if err != nil {
		return "", fmt.Errorf("deepgram: %w", err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("deepgram: %s %s", res.Status, strings.TrimSpace(string(data)))
	}
	var out struct {
		Results struct {
			Channels []struct {
				Alternatives []struct {
					Transcript string `json:"transcript"`
				} `json:"alternatives"`
			} `json:"channels"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("deepgram: %w", err)
	}
	if len(out.Results.Channels) == 0 || len(out.Results.Channels[0].Alternatives) == 0 {
		return "", nil
	}
	return strings.TrimSpace(out.Results.Channels[0].Alternatives[0].Transcript), nil
}

// Stream is a recording Deepgram writes down as it comes.
type Stream struct {
	conn   *websocket.Conn
	cancel context.CancelFunc
	said   func(string)

	mu      sync.Mutex
	finals  []string
	interim string
	done    chan struct{}
	err     error
	last    time.Time
}

// Stream opens a recording for Deepgram to write down as it comes; said hears all that was said so far, each time
// it changes. The stream ends with Finish, or Close to drop it.
func (d Deepgram) Stream(ctx context.Context, said func(string)) (*Stream, error) {
	ctx, cancel := context.WithCancel(ctx)
	u := strings.Replace(d.api(), "http", "ws", 1) + "/v1/listen?" + d.query(true).Encode()
	dctx, dcancel := context.WithTimeout(ctx, 15*time.Second)
	defer dcancel()
	conn, res, err := websocket.Dial(dctx, u, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Token " + d.Key}}})
	if err != nil {
		cancel()
		if res != nil && (res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden) {
			return nil, errors.New("deepgram: the key is not valid")
		}
		return nil, fmt.Errorf("deepgram: %w", err)
	}
	conn.SetReadLimit(1 << 20)
	s := &Stream{conn: conn, cancel: cancel, said: said, done: make(chan struct{}), last: time.Now()}
	go s.read(ctx)
	go s.keepAlive(ctx)
	return s, nil
}

// Send streams the next piece of the recording.
func (s *Stream) Send(ctx context.Context, piece []byte) error {
	s.mu.Lock()
	s.last = time.Now()
	s.mu.Unlock()
	return s.conn.Write(ctx, websocket.MessageBinary, piece)
}

// Finish has Deepgram write down what is left and returns all that was said.
func (s *Stream) Finish(ctx context.Context) (string, error) {
	_ = s.conn.Write(ctx, websocket.MessageText, []byte(`{"type":"Finalize"}`))
	_ = s.conn.Write(ctx, websocket.MessageText, []byte(`{"type":"CloseStream"}`))
	select {
	case <-s.done:
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
	}
	s.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	text := s.text()
	if text == "" && s.err != nil {
		return "", s.err
	}
	return text, nil
}

// Close drops the stream.
func (s *Stream) Close() {
	s.cancel()
	_ = s.conn.Close(websocket.StatusNormalClosure, "")
}

// text is all that was said so far; the lock is held.
func (s *Stream) text() string {
	parts := append([]string{}, s.finals...)
	if s.interim != "" {
		parts = append(parts, s.interim)
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func (s *Stream) read(ctx context.Context) {
	defer close(s.done)
	for {
		_, data, err := s.conn.Read(ctx)
		if err != nil {
			var ce websocket.CloseError
			if !errors.As(err, &ce) && ctx.Err() == nil {
				s.mu.Lock()
				s.err = fmt.Errorf("deepgram: %w", err)
				s.mu.Unlock()
			}
			return
		}
		var m struct {
			Type    string `json:"type"`
			IsFinal bool   `json:"is_final"`
			Channel struct {
				Alternatives []struct {
					Transcript string `json:"transcript"`
				} `json:"alternatives"`
			} `json:"channel"`
		}
		if json.Unmarshal(data, &m) != nil || m.Type != "Results" || len(m.Channel.Alternatives) == 0 {
			continue
		}
		heard := strings.TrimSpace(m.Channel.Alternatives[0].Transcript)
		s.mu.Lock()
		if m.IsFinal {
			if heard != "" {
				s.finals = append(s.finals, heard)
			}
			s.interim = ""
		} else {
			s.interim = heard
		}
		text := s.text()
		s.mu.Unlock()
		if s.said != nil {
			s.said(text)
		}
	}
}

// keepAlive tells Deepgram the stream is still there while no audio comes, which it otherwise closes after a while.
func (s *Stream) keepAlive(ctx context.Context) {
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			return
		case <-tick.C:
			s.mu.Lock()
			quiet := time.Since(s.last) > 3*time.Second
			s.mu.Unlock()
			if quiet {
				_ = s.conn.Write(ctx, websocket.MessageText, []byte(`{"type":"KeepAlive"}`))
			}
		}
	}
}
