package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHasHostsAsksTheServer(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   bool
		fails  bool
	}{
		{"with hosts", http.StatusOK, `{"hosts":true}`, true, false},
		{"without", http.StatusOK, `{"hosts":false}`, false, false},
		{"an older server", http.StatusNotFound, `{"error":"no such path"}`, false, false},
		{"a server that fails", http.StatusInternalServerError, `{"error":"oops"}`, false, true},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/secrets/hosts" || r.URL.Query().Get("repo") != "acme/shop" {
				t.Errorf("%s: it asked %s", c.name, r.URL)
			}
			w.WriteHeader(c.status)
			w.Write([]byte(c.body))
		}))
		got, err := Client{Server: srv.URL}.HasHosts(context.Background(), "acme/shop")
		srv.Close()
		if got != c.want || (err != nil) != c.fails {
			t.Errorf("%s: HasHosts = %v, %v", c.name, got, err)
		}
	}
}
