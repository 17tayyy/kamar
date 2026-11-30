package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const limitEvent = `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1796047200,"rateLimitType":"five_hour","overageStatus":"rejected","isUsingOverage":false,"unifiedWindows":{"five_hour":{"utilization":1,"resetsAt":1796047200,"status":"rejected","surpassedThreshold":1},"seven_day":{"utilization":0.2,"resetsAt":1796432400,"status":"allowed"}}},"session_id":"s-1"}`

const limitResult = `{"type":"result","subtype":"success","is_error":true,"num_turns":1,"terminal_reason":"api_error","api_error_status":429,"api_error_type":"rate_limit_error","api_error":"usage_limit_reached","result":"You've hit your 5-hour limit · resets 3pm (Europe/Madrid)","session_id":"s-1"}`

func runStream(t *testing.T, lines string) Result {
	t.Helper()
	bin, dir := fakeClaude(t, `cat "$(dirname "$0")/limited"`)
	if err := os.WriteFile(filepath.Join(dir, "limited"), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Runner{Binary: bin}.Run(context.Background(), Spec{Dir: t.TempDir(), Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestARunThePlansLimitStoppedSaysSoAndWhenThePlanFrees(t *testing.T) {
	res := runStream(t, `{"type":"system","subtype":"init","session_id":"s-1"}
`+limitEvent+"\n"+limitResult+"\n")
	if !res.Limited || !res.Frees.Equal(time.Unix(1796047200, 0)) || res.SessionID != "s-1" {
		t.Errorf("result = %+v", res)
	}
	if res.Usage.Status != "rejected" || res.Usage.FiveHour.Utilization != 1 || res.Usage.SevenDay.Utilization != 0.2 {
		t.Errorf("usage = %+v", res.Usage)
	}
}

func TestThe429AloneSaysTheLimitAndItsTimeFromItsText(t *testing.T) {
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip(err)
	}
	res := runStream(t, limitResult+"\n")
	if !res.Limited || res.Frees.In(madrid).Format("15:04") != "15:00" {
		t.Errorf("result = %+v", res)
	}
	if res.Usage.Status != "rejected" || res.Usage.FiveHour.Utilization != 1 || !res.Usage.FiveHour.ResetsAt.Equal(res.Frees) {
		t.Errorf("usage = %+v", res.Usage)
	}
}

func TestTheWeeklyLimitFillsTheWeek(t *testing.T) {
	res := runStream(t, `{"type":"result","subtype":"success","is_error":true,"api_error_status":429,"api_error":"usage_limit_reached","result":"You've hit your weekly limit · resets Dec 3, 9am (UTC)","session_id":"s-1"}`+"\n")
	if !res.Limited || res.Usage.SevenDay.Utilization != 1 || res.Usage.FiveHour.Utilization != 0 || res.Frees.UTC().Format("Jan 2 15:04") != "Dec 3 09:00" {
		t.Errorf("result = %+v", res)
	}
}

func TestARejectedEventBeforeAnErrorIsTheLimit(t *testing.T) {
	res := runStream(t, limitEvent+"\n"+`{"type":"result","subtype":"error_during_execution","is_error":true,"session_id":"s-1"}`+"\n")
	if !res.Limited || !res.Frees.Equal(time.Unix(1796047200, 0)) {
		t.Errorf("result = %+v", res)
	}
}

func TestARunThatEndsWellIsNotLimited(t *testing.T) {
	res := runStream(t, limitEvent+"\n"+`{"type":"result","subtype":"success","is_error":false,"result":"done","session_id":"s-1"}`+"\n")
	if res.Limited || !res.Frees.IsZero() {
		t.Errorf("result = %+v", res)
	}
	if res := runStream(t, `{"type":"result","subtype":"error_max_turns","is_error":true,"session_id":"s-1"}`+"\n"); res.Limited {
		t.Errorf("a run out of turns = %+v", res)
	}
}

func TestThe429WithoutATimeStillFillsItsWindowAndOnlyIt(t *testing.T) {
	res := runStream(t, `{"type":"result","subtype":"success","is_error":true,"api_error_status":429,"api_error":"usage_limit_reached","result":"Usage limit reached","session_id":"s-1"}`+"\n")
	if !res.Limited || !res.Frees.IsZero() || res.Usage.Status != "rejected" {
		t.Fatalf("result = %+v", res)
	}
	if w := res.Usage.FiveHour; w.Utilization != 1 || w.Status != "rejected" || !w.ResetsAt.IsZero() || res.Usage.SevenDay != (Window{}) {
		t.Errorf("usage = %+v", res.Usage)
	}
}
