package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/17tayyy/kamar/internal/voice"
)

// What the user says is written down as they say it: the app sends the recording in pieces while it records, the
// computer that transcribes takes each as it comes and writes down all that was said so far, which the apps hear as
// it changes, and once the user stops, it writes down the whole recording once more, for the text to keep.

// liveVoice is a recording under way.
type liveVoice struct {
	id       string
	kind     string
	language string

	mu      sync.Mutex
	audio   []byte
	ended   bool
	taken   bool
	touched time.Time
	grew    chan struct{}
	final   chan voiceResult
	// stream, when kamar has a Deepgram key, is Deepgram writing the recording down, instead of a computer.
	stream *voice.Stream
}

func (v *liveVoice) drop() {
	if v.stream != nil {
		v.stream.Close()
	}
}

// liveQuiet is how long a recording may go without a piece or a word before kamar drops it, as when the app closed.
const liveQuiet = 2 * time.Minute

// liveMax is the most audio a recording may carry.
const liveMax = 25 << 20

func (v *liveVoice) wake() {
	close(v.grew)
	v.grew = make(chan struct{})
}

type liveDesk struct {
	mu   sync.Mutex
	open map[string]*liveVoice
}

func (d *liveDesk) get(id string) (*liveVoice, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	v, ok := d.open[id]
	if ok {
		v.mu.Lock()
		quiet := time.Since(v.touched) > liveQuiet
		v.mu.Unlock()
		if quiet {
			delete(d.open, id)
			v.drop()
			return nil, false
		}
	}
	return v, ok
}

func (d *liveDesk) add(v *liveVoice) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.open == nil {
		d.open = map[string]*liveVoice{}
	}
	for id, o := range d.open {
		o.mu.Lock()
		if time.Since(o.touched) > liveQuiet {
			delete(d.open, id)
			o.drop()
		}
		o.mu.Unlock()
	}
	d.open[v.id] = v
}

func (d *liveDesk) drop(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if v, ok := d.open[id]; ok {
		v.drop()
	}
	delete(d.open, id)
}

// next is the live recording no computer took yet, if any, which the computer that asks now takes.
func (d *liveDesk) next() *liveVoice {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, v := range d.open {
		v.mu.Lock()
		if !v.taken && time.Since(v.touched) <= liveQuiet {
			v.taken = true
			v.mu.Unlock()
			return v
		}
		v.mu.Unlock()
	}
	return nil
}

// startLive starts a recording that one of the user's computers writes down as it goes. Without a computer to do it,
// or with a transcription endpoint of kamar's own, the app records first and sends it whole.
func (s *Server) startLive(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type string `json:"type"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	v := s.Config.Get().Voice
	dg, deepgram := s.deepgram()
	if v.URL != "" && !deepgram {
		reply(w, http.StatusConflict, map[string]string{"error": "kamar transcribes whole recordings with its own endpoint", "code": "no_live"})
		return
	}
	if !deepgram && !s.voices.ready(v.Without) {
		reply(w, http.StatusServiceUnavailable, map[string]string{"error": errNoVoice.Error(), "code": "voice_off"})
		return
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	lv := &liveVoice{id: hex.EncodeToString(b), kind: in.Type, language: v.Language, touched: time.Now(), grew: make(chan struct{}),
		final: make(chan voiceResult, 1)}
	if deepgram {
		base := s.ctx
		if base == nil {
			base = context.Background()
		}
		stream, err := dg.Stream(base, func(text string) {
			s.Hub.Publish(Event{Type: "voice", Data: map[string]string{"session": lv.id, "text": text}})
		})
		if err != nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
		lv.stream, lv.taken = stream, true
	}
	s.live.add(lv)
	if !deepgram {
		s.voices.poke()
	}
	reply(w, http.StatusOK, map[string]any{"session": lv.id})
}

// liveAudio takes the next piece of a recording under way.
func (s *Server) liveAudio(w http.ResponseWriter, r *http.Request) {
	lv, ok := s.live.get(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusGone, errors.New("that recording is over"))
		return
	}
	piece, err := io.ReadAll(http.MaxBytesReader(w, r.Body, liveMax))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, errors.New("a piece of up to 25 MB"))
		return
	}
	lv.mu.Lock()
	defer lv.mu.Unlock()
	if lv.ended || len(lv.audio)+len(piece) > liveMax {
		fail(w, http.StatusConflict, errors.New("that recording is over, or too long"))
		return
	}
	lv.audio = append(lv.audio, piece...)
	lv.touched = time.Now()
	lv.wake()
	if lv.stream != nil {
		if err := lv.stream.Send(r.Context(), piece); err != nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
	}
	reply(w, http.StatusOK, map[string]any{"size": len(lv.audio)})
}

// endLive ends a recording and waits for what the computer writes down of all of it; cancel drops it.
func (s *Server) endLive(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Cancel bool `json:"cancel"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	lv, ok := s.live.get(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusGone, errors.New("that recording is over"))
		return
	}
	lv.mu.Lock()
	lv.ended, lv.touched = true, time.Now()
	lv.wake()
	lv.mu.Unlock()
	if in.Cancel {
		s.live.drop(lv.id)
		reply(w, http.StatusOK, map[string]any{"cancelled": true})
		return
	}
	defer s.live.drop(lv.id)
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	if lv.stream != nil {
		text, err := lv.stream.Finish(ctx)
		// A format Deepgram cannot read as it streams, such as the one some phones record in, it reads whole.
		if dg, ok := s.deepgram(); ok && text == "" && len(lv.audio) > 0 {
			lv.mu.Lock()
			audio := append([]byte(nil), lv.audio...)
			lv.mu.Unlock()
			text, err = dg.Transcribe(ctx, audio, lv.kind)
		}
		if err != nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"text": text})
		return
	}
	select {
	case res := <-lv.final:
		if res.err != "" {
			fail(w, http.StatusBadGateway, errors.New(res.err))
			return
		}
		reply(w, http.StatusOK, map[string]any{"text": res.text})
	case <-ctx.Done():
		fail(w, http.StatusGatewayTimeout, errors.New("the computer that transcribes did not finish in time"))
	}
}

// liveNext gives the computer writing down a recording what it has of it beyond have, waiting a while for more.
func (s *Server) liveNext(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Have int `json:"have"`
		Wait int `json:"wait"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	lv, ok := s.live.get(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusGone, errors.New("that recording is over"))
		return
	}
	deadline := time.After(time.Duration(min(max(in.Wait, 0), 10)) * time.Second)
	for {
		lv.mu.Lock()
		if len(lv.audio) > in.Have || lv.ended {
			out := map[string]any{"audio": lv.audio[min(max(in.Have, 0), len(lv.audio)):], "have": len(lv.audio), "ended": lv.ended}
			lv.mu.Unlock()
			reply(w, http.StatusOK, out)
			return
		}
		grew := lv.grew
		lv.mu.Unlock()
		select {
		case <-r.Context().Done():
			return
		case <-deadline:
			reply(w, http.StatusOK, map[string]any{"have": in.Have})
			return
		case <-grew:
		}
	}
}

// liveText takes what the computer wrote down of a recording so far, which the apps hear, or of all of it, once it
// ended.
func (s *Server) liveText(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text  string `json:"text"`
		Final bool   `json:"final"`
		Error string `json:"error"`
	}
	if err := read(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	lv, ok := s.live.get(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusGone, errors.New("that recording is over"))
		return
	}
	lv.mu.Lock()
	lv.touched = time.Now()
	lv.mu.Unlock()
	if in.Final {
		select {
		case lv.final <- voiceResult{text: in.Text, err: in.Error}:
		default:
		}
	} else if in.Error == "" {
		s.Hub.Publish(Event{Type: "voice", Data: map[string]string{"session": lv.id, "text": in.Text}})
	}
	reply(w, http.StatusOK, map[string]any{"ok": true})
}
