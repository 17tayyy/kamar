package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestMetricsThroughTheAPI(t *testing.T) {
	k := setup(t)
	if code, _ := k.do("GET", "/api/metrics", ""); code != http.StatusUnauthorized {
		t.Errorf("metrics without pairing = %d", code)
	}
	k.pair()
	if code, body := k.do("POST", "/api/tasks", `{"repo":"api","task":"Fix the pager","pr":false,"start":true}`); code != http.StatusOK {
		t.Fatalf("add = %d %s", code, body)
	}
	code, body := k.do("GET", "/api/metrics?weeks=3&tasks=true", "")
	var rep struct {
		Weeks     []string
		Summaries []struct{ Tasks, Ended int }
		Tasks     []struct{ Task string }
	}
	if err := json.Unmarshal([]byte(body), &rep); code != http.StatusOK || err != nil || len(rep.Weeks) != 3 ||
		rep.Summaries[0].Tasks != 1 || rep.Summaries[0].Ended != 0 || len(rep.Tasks) != 1 || rep.Tasks[0].Task != "Fix the pager" {
		t.Errorf("metrics = %d %s", code, body)
	}
	if code, _ := k.do("GET", "/api/metrics?weeks=many", ""); code != http.StatusBadRequest {
		t.Errorf("weeks that are not a number = %d", code)
	}
}
