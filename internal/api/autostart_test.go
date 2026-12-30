package api

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/push"
	"github.com/17tayyy/kamar/internal/store"
)

func TestATaskBackToManualIsToldAndShown(t *testing.T) {
	k := setup(t)
	k.pair()
	keys, err := push.LoadKeys(filepath.Join(t.TempDir(), "push.key"))
	if err != nil {
		t.Fatal(err)
	}
	ps := newPushService(t)
	k.s.PushKeys, k.s.PushClient = keys, ps.srv.Client()
	sub := `{"endpoint":"` + ps.srv.URL + `/d1","keys":{"p256dh":"` + devicePub + `","auth":"` + deviceAuth + `"},"lang":"es-ES"}`
	if code, body := k.do("POST", "/api/push/subscribe", sub); code != 201 {
		t.Fatalf("subscribing: %d %s", code, body)
	}
	k.s.lookForNews(context.Background())

	first := finish(t, k.s.Store, "Rename the pager", store.Cancelled, true)
	second, err := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Use the pager", State: store.Backlog, Start: store.Auto, After: []string{first.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if code, body := k.do("GET", "/api/autostart", ""); code != 200 || !strings.Contains(body, `"waits":"after_failed"`) || !strings.Contains(body, `"on":false`) {
		t.Fatalf("where the backlog stands: %d %s", code, body)
	}
	if ok, err := k.s.Store.Demote(second.ID, store.Demotion{After: first.ID, State: store.Cancelled, At: time.Now()}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	k.s.lookForNews(context.Background())
	got := ps.take()
	if len(got) != 1 || got[0].Title != "Vuelve a manual · api" ||
		got[0].Body != "Use the pager\n«Rename the pager», que iba antes, acabó cancelado: espera a que lo arranques" || got[0].URL != "/tasks/"+second.ID {
		t.Fatalf("the task back to manual reached the device as %+v", got)
	}
	if code, body := k.do("GET", "/api/status", ""); code != 200 || !strings.Contains(body, `"demoted":[{"id":"`+second.ID+`"`) {
		t.Fatalf("the inbox does not see it: %d %s", code, body)
	}
}

func TestTheFactorySwitchIsASetting(t *testing.T) {
	k := setup(t)
	k.pair()
	if code, body := k.do("GET", "/api/settings", ""); code != 200 || !strings.Contains(body, `"autostart":{"on":false,"manual":false,"linear":false,"github":false,"fallback":""}`) {
		t.Fatalf("by default: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/settings", `{"autostart":{"on":true,"manual":false,"linear":true,"github":true,"fallback":"server"}}`); code != 200 ||
		!strings.Contains(body, `"autostart":{"on":true,"manual":false,"linear":true,"github":true,"fallback":"server"}`) {
		t.Fatalf("turning it on: %d %s", code, body)
	}
	if c := k.s.Config.Get().Autostart; !c.On || !c.Linear || !c.GitHub || c.Fallback != "server" {
		t.Fatalf("kamar.yaml keeps %+v", c)
	}
	if code, body := k.do("POST", "/api/settings", `{"autostart":{"on":true,"fallback":"nowhere"}}`); code != 400 {
		t.Fatalf("a fallback kamar does not know: %d %s", code, body)
	}
}

func TestAQueuedTaskIsPutBackInTheBacklog(t *testing.T) {
	k := setup(t)
	k.pair()
	task, _ := k.s.Store.Add(store.Task{Source: "/code/api", Text: "Use the pager"})
	if code, body := k.do("POST", "/api/tasks/"+task.ID+"/unqueue", "{}"); code != 200 || !strings.Contains(body, `"state":"backlog"`) || !strings.Contains(body, `"start":"manual"`) {
		t.Fatalf("putting it back: %d %s", code, body)
	}
	k.s.Store.Begin(task.ID, "")
	k.s.Store.Start(task.ID)
	if code, body := k.do("POST", "/api/tasks/"+task.ID+"/unqueue", "{}"); code != 409 || !strings.Contains(body, "has already started: to stop it, cancel it") {
		t.Fatalf("one that runs: %d %s", code, body)
	}
	if code, body := k.do("POST", "/api/tasks/nope/unqueue", "{}"); code != 404 {
		t.Fatalf("no task: %d %s", code, body)
	}
}
