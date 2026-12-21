package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAComputerReadsTheOverlapsOfItsTaskFromTheServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/worker/tasks/ab12/overlaps" || r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"overlaps":[{"pull":8,"title":"Pager","files":["b.go"],"more_files":2}]}`))
	}))
	defer srv.Close()
	got, err := Client{Server: srv.URL, Token: "tok"}.TaskOverlaps(context.Background(), "ab12")
	if err != nil || len(got) != 1 || got[0].Pull != 8 || got[0].Files[0] != "b.go" || got[0].More != 2 {
		t.Errorf("the overlaps = %+v, %v", got, err)
	}
}
