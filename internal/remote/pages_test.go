package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAComputerReadsThePagesOfItsTaskFromTheServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/pages" || r.URL.Query().Get("task") != "ab12" || r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"pages":[{"id":"p1","title":"Plan","task":"ab12","version":2}]}`))
	}))
	defer srv.Close()
	pages, err := Client{Server: srv.URL, Token: "tok"}.TaskPages(context.Background(), "ab12")
	if err != nil || len(pages) != 1 || pages[0].ID != "p1" || pages[0].Title != "Plan" || pages[0].Version != 2 {
		t.Errorf("the pages = %+v, %v", pages, err)
	}
}
