package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestInboxMarksAreTheSameOnEveryDevice(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("POST", "/api/inbox/marks", `{}`); code != http.StatusBadRequest {
		t.Fatalf("an empty change = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/inbox/marks", `{"read":["notice:end:a","notice:end:b"],"gone":["notice:end:b"]}`); code != http.StatusOK || !strings.Contains(body, `"gone":["notice:end:b"]`) {
		t.Fatalf("marking = %d %s", code, body)
	}
	// Another device reads what this one marked.
	other := k.token
	k.pair()
	if k.token == other {
		t.Fatal("the second device has the first one's token")
	}
	code, body := k.do("GET", "/api/inbox/marks", "")
	if code != http.StatusOK || body != `{"read":["notice:end:a","notice:end:b"],"gone":["notice:end:b"]}`+"\n" {
		t.Fatalf("GET /api/inbox/marks = %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/inbox/marks", `{"unread":["notice:end:a"],"back":["notice:end:b"]}`); code != http.StatusOK || body != `{"read":["notice:end:b"],"gone":[]}`+"\n" {
		t.Fatalf("unread and back = %d %s", code, body)
	}
}
