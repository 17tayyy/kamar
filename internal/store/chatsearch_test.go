package store

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSearchingTheConversationsFindsTheirMessages(t *testing.T) {
	s, _ := open(t)
	a, _ := s.AddChat(ClaudeChat{Title: "Login"})
	b, _ := s.AddChat(ClaudeChat{Title: "Release"})
	at := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	add := func(id, kind string, data any, minutes int) int64 {
		raw, _ := json.Marshal(data)
		seq, err := s.AddChatEvent(id, kind, raw, at.Add(time.Duration(minutes)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return seq
	}
	asked := add(a.ID, "user", map[string]string{"text": "Why does the LOGIN page fail with 100% of users?"}, 0)
	add(a.ID, "tool_use", map[string]string{"tool": "Read", "text": "login page"}, 1)
	add(a.ID, "thinking", map[string]string{"text": "the login page"}, 2)
	add(a.ID, "text", map[string]string{"text": "Subagent: login page", "parent": "t1"}, 3)
	said := add(b.ID, "text", map[string]string{"text": "The release notes mention the login page."}, 4)

	hits, err := s.SearchChats("login page", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].Chat != b.ID || hits[0].Seq != said || hits[0].Title != "Release" || hits[1].Chat != a.ID || hits[1].Seq != asked {
		t.Fatalf("hits = %+v", hits)
	}
	if hits, _ := s.SearchChats("100%", 10); len(hits) != 1 || hits[0].Seq != asked {
		t.Errorf("a search with %% = %+v", hits)
	}
	if hits, _ := s.SearchChats("login page", 1); len(hits) != 1 {
		t.Errorf("past the limit: %+v", hits)
	}
	arrow := add(b.ID, "user", map[string]string{"text": "Use a -> b in <Button> and \"quotes\""}, 5)
	for _, q := range []string{"a -> b", "<Button>", `"quotes"`} {
		if hits, _ := s.SearchChats(q, 10); len(hits) != 1 || hits[0].Seq != arrow {
			t.Errorf("a search for %s, which JSON escapes: %+v", q, hits)
		}
	}
	tree := add(a.ID, "text", map[string]string{"text": "El árbol del repositorio"}, 6)
	if hits, _ := s.SearchChats("ÁRBOL", 10); len(hits) != 1 || hits[0].Seq != tree {
		t.Errorf("a search whatever the case of a letter beyond ASCII: %+v", hits)
	}
	if hits, _ := s.SearchChats("  ", 10); len(hits) != 0 {
		t.Errorf("an empty search: %+v", hits)
	}
}

func TestAroundKeepsThePartOfTheTextWithTheWords(t *testing.T) {
	if got := around("one two three four five", "three", 5); got != "…two three four…" {
		t.Errorf("around = %q", got)
	}
	if got := around("short", "short", 10); got != "short" {
		t.Errorf("around = %q", got)
	}
}

func TestLongestASCIIIsWhatLikeLooksFor(t *testing.T) {
	for q, want := range map[string]string{"migración": "migraci", "migración de datos": "n de datos", "año": "a", "plain": "plain", "ñ": ""} {
		if got := longestASCII(q); got != want {
			t.Errorf("longestASCII(%q) = %q, want %q", q, got, want)
		}
	}
}

func TestSearchingWithAccentsFindsTheMessages(t *testing.T) {
	s, _ := open(t)
	c, _ := s.AddChat(ClaudeChat{Title: "Datos"})
	raw, _ := json.Marshal(map[string]string{"text": "Prepara la MIGRACIÓN de datos"})
	seq, _ := s.AddChatEvent(c.ID, "user", raw, time.Now())
	other, _ := json.Marshal(map[string]string{"text": "La migracion sin tilde"})
	s.AddChatEvent(c.ID, "text", other, time.Now())
	if hits, err := s.SearchChats("migración", 10); err != nil || len(hits) != 1 || hits[0].Seq != seq {
		t.Errorf("hits = %+v, %v", hits, err)
	}
}

func TestWhenAConversationLastSettled(t *testing.T) {
	s, _ := open(t)
	c, _ := s.AddChat(ClaudeChat{Title: "a"})
	quiet, _ := s.AddChat(ClaudeChat{Title: "b"})
	at := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	add := func(id, kind string, data map[string]string, minutes int) int64 {
		raw, _ := json.Marshal(data)
		seq, err := s.AddChatEvent(id, kind, raw, at.Add(time.Duration(minutes)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return seq
	}
	add(c.ID, "user", map[string]string{"text": "hi"}, 0)
	add(c.ID, "turn_end", map[string]string{}, 1)
	ended := add(c.ID, "notice", map[string]string{"code": "ended"}, 2)
	add(c.ID, "notice", map[string]string{"code": "model_kept"}, 3)
	add(quiet.ID, "user", map[string]string{"text": "hi"}, 0)
	got, err := s.LastChatSettles([]string{c.ID, quiet.ID}, "ended", "lost")
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := got[c.ID]; !ok || e.Seq != ended || !e.At.Equal(at.Add(2*time.Minute)) {
		t.Errorf("a turn kamar cut: %+v", got)
	}
	if _, ok := got[quiet.ID]; ok {
		t.Errorf("one that never settled: %+v", got)
	}
	asked := add(quiet.ID, "permission", map[string]string{"request": "r"}, 4)
	if got, _ := s.LastChatSettles([]string{quiet.ID}); got[quiet.ID].Seq != asked {
		t.Errorf("one that asks: %+v", got)
	}
}
