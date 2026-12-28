package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/17tayyy/kamar/internal/address"
	"github.com/17tayyy/kamar/internal/config"
)

// hookNotice is a notice as the webhook gets it: enough to understand it without opening kamar. Type is the one its
// switch in the settings goes by.
type hookNotice struct {
	Kind     string `json:"kind"`
	Group    string `json:"group"`
	Type     string `json:"type,omitempty"`
	Key      string `json:"key"`
	Repo     string `json:"repo,omitempty"`
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	Question string `json:"question,omitempty"`
	Task     string `json:"task,omitempty"`
	Pull     string `json:"pull_request,omitempty"`
	URL      string `json:"url,omitempty"`
	Urgent   bool   `json:"urgent"`
	Text     string `json:"text"`
}

// hookOf is h as the webhook and the system notifications tell it, in the language the user set for Strange, English
// when none.
func (s *Server) hookOf(h happening) hookNotice {
	lang := ""
	if s.Config != nil {
		lang = s.Config.Get().Strange.Language
	}
	n := h.notice(lang)
	out := hookNotice{Kind: h.Kind, Group: h.group(), Type: h.typ(), Key: h.Key, Repo: h.Repo, Title: n.Title, Body: n.Body, Task: h.Task, Pull: h.Pull,
		Urgent: h.urgent()}
	if h.Kind == hWaiting || h.Kind == hChatAsk {
		out.Question = h.Subject
	}
	if h.URL != "" {
		out.URL = address.Of(s.Address(), h.URL)
	}
	lines := []string{n.Title}
	for _, l := range []string{n.Body, out.Pull, out.URL} {
		if l != "" {
			lines = append(lines, l)
		}
	}
	if out.Task != "" {
		lines = append(lines, fmt.Sprintf(noticeTitles[langOf(lang)]["task"], out.Task))
	}
	out.Text = strings.Join(lines, "\n")
	return out
}

// tellChannels tells h on the webhook and, through the workers, on the system's notifications of their computers,
// when the user turned them on. The webhook goes on its own, so that a receiver that is down holds nothing up.
func (s *Server) tellChannels(ctx context.Context, h happening, want config.Notify) {
	if want.Webhook.URL == "" && !want.Desktop.On {
		return
	}
	k := s.hookOf(h)
	if want.Desktop.On {
		title, body := desktopText(k)
		s.Hub.Publish(Event{Type: "desktop", Data: desktopNotice{Title: title, Body: body, Key: k.Key, Path: h.URL, Command: want.Desktop.Command}})
	}
	if want.Webhook.URL != "" {
		s.news.out.Add(1)
		go func() {
			defer s.news.out.Done()
			if err := s.postHook(ctx, want.Webhook, k); err != nil {
				log.Printf("notifications: webhook: %v", err)
			}
		}()
	}
}

// desktopNotice is a system notification on its way to the workers, with the notifier of Settings, if any. Path is what
// it is about in kamar, for the desktop app to open it.
type desktopNotice struct {
	Title   string `json:"title"`
	Body    string `json:"body"`
	Key     string `json:"key"`
	Path    string `json:"path,omitempty"`
	Command string `json:"command,omitempty"`
}

// sign is the signature of body with secret, as the X-Kamar-Signature header carries it.
func sign(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func (s *Server) postHook(ctx context.Context, w config.Webhook, k hookNotice) error {
	body, err := json.Marshal(k)
	if err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "kamar")
	if w.Secret != "" {
		req.Header.Set("X-Kamar-Signature", sign(w.Secret, body))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("%s answered %s", req.URL.Host, res.Status)
	}
	return nil
}

// desktopText is the title and body of a system notification of k.
func desktopText(k hookNotice) (string, string) {
	body := k.Body
	if extra := strings.TrimSpace(strings.Join([]string{k.Pull, k.URL}, " ")); extra != "" {
		body = strings.TrimSpace(body + "\n" + extra)
	}
	return k.Title, body
}
