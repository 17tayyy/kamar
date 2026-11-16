package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/voice"
)

// With no transcription endpoint of its own, as on a server without a GPU, kamar has one of the user's computers
// transcribe what they say: the computer asks for recordings as it asks for tasks, over the connection it keeps, so
// nothing reaches into it, and sends back the text.

// voiceJob is a recording waiting for a computer to transcribe it.
type voiceJob struct {
	id       string
	audio    []byte
	kind     string
	language string
	done     chan voiceResult
}

type voiceResult struct {
	text string
	err  string
}

// voiceDesk hands recordings to the computers that transcribe, and remembers which of them asked lately.
type voiceDesk struct {
	mu     sync.Mutex
	queue  []*voiceJob
	taken  map[string]*voiceJob
	asking map[string]time.Time
	wake   chan struct{}
}

// voiceQuiet is how long a computer may go without asking for recordings before kamar no longer counts on it.
const voiceQuiet = 45 * time.Second

func (d *voiceDesk) init() {
	if d.taken == nil {
		d.taken, d.asking, d.wake = map[string]*voiceJob{}, map[string]time.Time{}, make(chan struct{})
	}
}

// ready says whether a computer not among without asked for recordings lately: one of only, when given, or any.
func (d *voiceDesk) ready(without []string, only ...string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	for name, at := range d.asking {
		if time.Since(at) >= voiceQuiet || slices.ContainsFunc(without, func(w string) bool { return strings.EqualFold(w, name) }) {
			continue
		}
		if len(only) == 0 || slices.ContainsFunc(only, func(o string) bool { return strings.EqualFold(o, name) }) {
			return true
		}
	}
	return false
}

func (d *voiceDesk) add(j *voiceJob) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	d.queue = append(d.queue, j)
	close(d.wake)
	d.wake = make(chan struct{})
}

func (d *voiceDesk) drop(j *voiceJob) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.queue = slices.DeleteFunc(d.queue, func(q *voiceJob) bool { return q == j })
	delete(d.taken, j.id)
}

// poke wakes the computers waiting for recordings, as when a live one starts.
func (d *voiceDesk) poke() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	close(d.wake)
	d.wake = make(chan struct{})
}

// claim gives the computer called machine the next recording, a whole one or one under way, waiting up to wait for
// one.
func (d *voiceDesk) claim(ctx context.Context, machine string, wait time.Duration, live *liveDesk) (*voiceJob, *liveVoice) {
	deadline := time.After(wait)
	for {
		d.mu.Lock()
		d.init()
		d.asking[machine] = time.Now()
		if len(d.queue) > 0 {
			j := d.queue[0]
			d.queue = d.queue[1:]
			d.taken[j.id] = j
			d.mu.Unlock()
			return j, nil
		}
		wake := d.wake
		d.mu.Unlock()
		if lv := live.next(); lv != nil {
			return nil, lv
		}
		select {
		case <-ctx.Done():
			return nil, nil
		case <-deadline:
			d.mu.Lock()
			d.asking[machine] = time.Now()
			d.mu.Unlock()
			return nil, nil
		case <-wake:
		}
	}
}

func (d *voiceDesk) finish(id string, r voiceResult) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	j, ok := d.taken[id]
	if !ok {
		return false
	}
	delete(d.taken, id)
	j.done <- r
	return true
}

func (d *voiceDesk) forget(machine string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	delete(d.asking, machine)
}

// voiceReady says whether kamar can transcribe now: with Deepgram, with its own endpoint, or through one of the
// user's computers.
func (s *Server) voiceReady() bool {
	if s.Config == nil {
		return false
	}
	if _, ok := s.deepgram(); ok {
		return true
	}
	v := s.Config.Get().Voice
	return v.URL != "" || s.voices.ready(v.Without)
}

// spoken are the language codes Deepgram takes, by the names kamar gives the languages it writes in.
var spoken = map[string]string{"español": "es", "english": "en", "català": "ca", "português": "pt", "français": "fr", "deutsch": "de", "italiano": "it"}

// deepgram is Deepgram with kamar's key, listening for the language the voice settings say, or else the one kamar
// writes in, if kamar has a key.
func (s *Server) deepgram() (voice.Deepgram, bool) {
	read := s.DeepgramKey
	if read == nil {
		read = voice.ReadDeepgramKey
	}
	key, err := read()
	if err != nil || key == "" {
		return voice.Deepgram{}, false
	}
	d := voice.Deepgram{Key: key, API: s.DeepgramAPI}
	if s.Config != nil {
		c := s.Config.Get()
		d.Language = strings.ToLower(strings.TrimSpace(c.Voice.Language))
		if d.Language == "" {
			d.Language = spoken[strings.ToLower(strings.TrimSpace(c.Strange.Language))]
		}
	}
	return d, true
}

// errNoVoice is how kamar says no computer that transcribes is on, for the apps to suggest the keyboard's dictation.
var errNoVoice = errors.New("no computer that transcribes for kamar is on now: use your keyboard's dictation")

// transcribeOnComputer has one of the user's computers transcribe a recording, waiting for it while it loads its
// model, which takes a while the first time after a pause.
func (s *Server) transcribeOnComputer(ctx context.Context, audio []byte, kind, language string) (string, error) {
	if !s.voices.ready(s.Config.Get().Voice.Without) {
		return "", errNoVoice
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	j := &voiceJob{id: hex.EncodeToString(b), audio: audio, kind: kind, language: language, done: make(chan voiceResult, 1)}
	s.voices.add(j)
	defer s.voices.drop(j)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	select {
	case r := <-j.done:
		if r.err != "" {
			return "", errors.New(r.err)
		}
		return r.text, nil
	case <-ctx.Done():
		return "", errors.New("the computer that transcribes did not answer in time")
	}
}

// claimVoice gives a computer that transcribes the next recording, waiting a while for one, unless the user took
// voice off that computer.
func (s *Server) claimVoice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Machine string `json:"machine"`
		Wait    int    `json:"wait"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !machineName.MatchString(in.Machine) {
		fail(w, http.StatusBadRequest, errors.New("name the computer with letters, digits, spaces, dots, dashes or underscores, up to 40"))
		return
	}
	wait := time.Duration(min(max(in.Wait, 0), 25)) * time.Second
	if slices.ContainsFunc(s.Config.Get().Voice.Without, func(n string) bool { return strings.EqualFold(n, in.Machine) }) {
		s.voices.forget(in.Machine)
		select {
		case <-r.Context().Done():
		case <-time.After(wait):
		}
		reply(w, http.StatusOK, map[string]any{"off": true})
		return
	}
	j, lv := s.voices.claim(r.Context(), in.Machine, wait, &s.live)
	switch {
	case j != nil:
		reply(w, http.StatusOK, map[string]any{"id": j.id, "type": j.kind, "language": j.language, "audio": j.audio})
	case lv != nil:
		lv.mu.Lock()
		defer lv.mu.Unlock()
		reply(w, http.StatusOK, map[string]any{"live": lv.id, "type": lv.kind, "language": lv.language, "audio": lv.audio,
			"have": len(lv.audio), "ended": lv.ended})
	default:
		reply(w, http.StatusOK, map[string]any{})
	}
}

// voiceDone takes what a computer heard in a recording, or why it could not.
func (s *Server) voiceDone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text  string `json:"text"`
		Error string `json:"error"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !s.voices.finish(r.PathValue("id"), voiceResult{text: in.Text, err: in.Error}) {
		fail(w, http.StatusGone, errors.New("nobody waits for that recording any more"))
		return
	}
	reply(w, http.StatusOK, map[string]any{"ok": true})
}

// voiceOn has one of the user's computers transcribe for kamar, or not.
func (s *Server) voiceOn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		On   bool   `json:"on"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !machineName.MatchString(in.Name) {
		fail(w, http.StatusBadRequest, errors.New("name the computer with letters, digits, spaces, dots, dashes or underscores, up to 40"))
		return
	}
	err := s.Config.Update(func(c *config.Config) error {
		c.Voice.Without = slices.DeleteFunc(c.Voice.Without, func(n string) bool { return strings.EqualFold(n, in.Name) })
		if !in.On {
			c.Voice.Without = append(c.Voice.Without, in.Name)
		}
		return nil
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if !in.On {
		s.voices.forget(in.Name)
	}
	s.Hub.Publish(Event{Type: "changed"})
	reply(w, http.StatusOK, map[string]any{"on": in.On})
}
