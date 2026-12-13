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

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/notifier"
)

// hookNotice is a notice as the webhook gets it: enough to understand it without opening kamar.
type hookNotice struct {
	Kind     string `json:"kind"`
	Group    string `json:"group"`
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

func (s *Server) hookOf(h happening) hookNotice {
	n := h.notice("en")
	out := hookNotice{Kind: h.Kind, Group: h.group(), Key: h.Key, Repo: h.Repo, Title: n.Title, Body: n.Body, Task: h.Task, Pull: h.Pull,
		Urgent: h.urgent()}
	if h.Kind == hWaiting || h.Kind == hChatAsk {
		out.Question = h.Subject
	}
	if a := s.knownAddress(); a != "" && h.URL != "" {
		out.URL = strings.TrimRight(a, "/") + h.URL
	}
	lines := []string{n.Title}
	for _, l := range []string{n.Body, out.Pull, out.URL} {
		if l != "" {
			lines = append(lines, l)
		}
	}
	if out.Task != "" {
		lines = append(lines, "task "+out.Task)
	}
	out.Text = strings.Join(lines, "\n")
	return out
}

func (s *Server) knownAddress() string {
	if s.Config == nil {
		return ""
	}
	return s.Config.Get().Address
}

// tellChannels tells h on the webhook and the system's notifications the user turned on.
func (s *Server) tellChannels(ctx context.Context, h happening, want config.Notify) {
	if want.Webhook.URL == "" && !want.Desktop.On {
		return
	}
	k := s.hookOf(h)
	if want.Webhook.URL != "" {
		if err := s.postHook(ctx, want.Webhook, k); err != nil {
			log.Printf("notifications: webhook: %v", err)
		}
	}
	if want.Desktop.On {
		// The workers show it on their computers too.
		title, body := desktopText(k)
		s.Hub.Publish(Event{Type: "desktop", Data: map[string]string{"title": title, "body": body, "key": k.Key}})
		if err := notifyDesktop(ctx, want.Desktop, k); err != nil {
			log.Printf("notifications: system notification: %v", err)
		}
	}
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

func notifyDesktop(ctx context.Context, d config.Desktop, k hookNotice) error {
	title, body := desktopText(k)
	return notifier.Show(ctx, d.Command, title, body)
}
