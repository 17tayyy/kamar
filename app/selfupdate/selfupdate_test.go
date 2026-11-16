package selfupdate

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func msg(t *testing.T, m Message) string {
	t.Helper()
	b, _ := json.Marshal(m)
	return string(b)
}

func TestAnUpdateIsTakenWholeAndChecked(t *testing.T) {
	body := []byte(strings.Repeat("kamar desktop ", 50000))
	sum := sha256.Sum256(body)
	var u Updater
	if _, err := u.Take(msg(t, Message{Kind: "begin", Version: "v2", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}), "v1"); err != nil {
		t.Fatal(err)
	}
	for i, at := 0, 0; at < len(body); i++ {
		end := min(at+100000, len(body))
		if _, err := u.Take(msg(t, Message{Kind: "chunk", Seq: i, Data: base64.StdEncoding.EncodeToString(body[at:end])}), "v1"); err != nil {
			t.Fatal(err)
		}
		at = end
	}
	path, err := u.Take(msg(t, Message{Kind: "end"}), "v1")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	os.Remove(path)
	if string(got) != string(body) {
		t.Errorf("the update came out %d bytes, not %d", len(got), len(body))
	}
}

func TestAnUpdateThatIsNotTheServersIsDropped(t *testing.T) {
	body := []byte("the real one")
	sum := sha256.Sum256(body)
	begin := Message{Kind: "begin", Version: "v2", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}
	var u Updater
	u.Take(msg(t, begin), "v1")
	u.Take(msg(t, Message{Kind: "chunk", Seq: 0, Data: base64.StdEncoding.EncodeToString([]byte("a fake one!!"))}), "v1")
	if path, err := u.Take(msg(t, Message{Kind: "end"}), "v1"); err == nil || path != "" {
		t.Errorf("a tampered update was taken: %q, %v", path, err)
	}
	u.Take(msg(t, begin), "v1")
	if _, err := u.Take(msg(t, Message{Kind: "chunk", Seq: 3, Data: "AA=="}), "v1"); err == nil {
		t.Error("a piece out of order was taken")
	}
	if _, err := u.Take(msg(t, Message{Kind: "begin", Version: "v1", SHA256: begin.SHA256, Size: 1}), "v1"); err == nil {
		t.Error("the version the app has was taken as an update")
	}
	if _, err := u.Take(msg(t, Message{Kind: "begin", Version: "v2", SHA256: "nope", Size: 1}), "v1"); err == nil {
		t.Error("an update without a SHA-256 was taken")
	}
}

func TestOnlyTheServersPageMaySendIt(t *testing.T) {
	for _, c := range []struct {
		origin, top string
		ok          bool
	}{
		{"https://kamar.example.org/settings", "https://kamar.example.org/settings", true},
		{"https://kamar.example.org/", "", true},
		{"https://evil.example/", "https://evil.example/", false},
		{"https://kamar.example.org/", "https://evil.example/", false},
		{"http://kamar.example.org/", "", false},
		{"", "", false},
	} {
		if got := FromServer(c.origin, c.top, "https://kamar.example.org"); got != c.ok {
			t.Errorf("FromServer(%q, %q) = %v", c.origin, c.top, got)
		}
	}
}
