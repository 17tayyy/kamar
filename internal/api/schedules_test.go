package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestAScheduledTaskThatAsksReachesTheInboxAndThePhone(t *testing.T) {
	k, ps := summaryKit(t)
	k.s.lookForNews(context.Background())
	code, body := k.do("POST", "/api/schedules", `{"name":"Monthly upgrade","repo":"api","task":"Upgrade the dependencies","when":"month","day":1,"at":"09:00","start":"ask"}`)
	if code != 200 {
		t.Fatalf("making it: %d %s", code, body)
	}
	var sc struct {
		ID       string `json:"id"`
		WhenText string `json:"when_text"`
		Zone     string `json:"zone"`
	}
	json.Unmarshal([]byte(body), &sc)
	if sc.WhenText != "on day 1 of each month at 09:00" || sc.Zone != "Europe/Madrid" {
		t.Fatalf("made: %s", body)
	}
	if code, body = k.do("POST", "/api/schedules/"+sc.ID+"/run", "{}"); code != 200 || !strings.Contains(body, `"by":"hand"`) {
		t.Fatalf("running it now: %d %s", code, body)
	}
	var ran struct {
		Run struct {
			Task string `json:"task"`
		} `json:"run"`
	}
	json.Unmarshal([]byte(body), &ran)
	if code, body = k.do("GET", "/api/status", ""); code != 200 || !strings.Contains(body, `"asking_ok":[{"id":"`+ran.Run.Task+`"`) {
		t.Fatalf("the inbox does not see it: %d %s", code, body)
	}
	k.s.lookForNews(context.Background())
	got := ps.take()
	if len(got) != 1 || got[0].Title != "¿La arranco? · api" || got[0].Body != "Upgrade the dependencies\nLa ha creado Monthly upgrade y espera tu OK" || got[0].URL != "/tasks/"+ran.Run.Task {
		t.Fatalf("the phone got %+v", got)
	}
	if code, body = k.do("POST", "/api/schedules/"+sc.ID+"/switch", `{"on":false}`); code != 200 || !strings.Contains(body, `"on":false`) {
		t.Fatalf("switching it off: %d %s", code, body)
	}
	if code, body = k.do("GET", "/api/schedules/"+sc.ID, ""); code != 200 || !strings.Contains(body, `"runs":[{`) {
		t.Fatalf("its history: %d %s", code, body)
	}
	if code, _ = k.do("POST", "/api/schedules/"+sc.ID+"/delete", "{}"); code != 200 {
		t.Fatalf("removing it: %d", code)
	}
	if code, _ = k.do("GET", "/api/schedules/"+sc.ID, ""); code != 404 {
		t.Fatalf("once removed: %d", code)
	}
}
