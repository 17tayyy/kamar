package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWithoutTheInterfaceItSaysHowToBuildIt(t *testing.T) {
	if dist() != nil {
		t.Skip("built with the interface")
	}
	w := httptest.NewRecorder()
	Handler().ServeHTTP(w, httptest.NewRequest("GET", "/strange", nil))
	if !strings.Contains(w.Body.String(), "webui") {
		t.Errorf("the page = %s", w.Body.String())
	}
}
