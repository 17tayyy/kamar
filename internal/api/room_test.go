package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/disk"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
)

// asks is what the desk is answered as it asks for work with more in its claim.
func (k *kit) asks(more string) Claimed {
	k.t.Helper()
	code, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":2,"checks":[],"moves":true`+more+`}`)
	var out Claimed
	if err := json.Unmarshal([]byte(body), &out); code != http.StatusOK || err != nil {
		k.t.Fatalf("the claim: %d %s", code, body)
	}
	return out
}

func TestAComputerWithNoRoomIsHandedNeitherTasksNorChecksNorReposToReadyButPublishes(t *testing.T) {
	k := setup(t)
	k.pair()
	st := k.s.Store
	if err := k.s.Config.Update(func(c *config.Config) error { c.Repos[0].Setup = "make deps"; return nil }); err != nil {
		t.Fatal(err)
	}
	done := k.add(store.Task{Source: "/code/api", Text: "done", Machine: "desk"})
	if got := k.asks(ofDisk(147, 60)); len(got.Tasks) != 1 {
		t.Fatalf("with room it was handed %+v", got)
	}
	// It goes on with what it runs.
	if got := k.asks(ofDisk(147, 5) + `,"running":["` + done.ID + `"]`); len(got.Stop) != 0 || got.Paused != nil {
		t.Errorf("with no room, what it runs is stopped: %+v", got)
	}
	if err := st.Finish(done.ID, store.Done, json.RawMessage(`{}`), ""); err != nil {
		t.Fatal(err)
	}
	if err := st.AskPublish(done.ID); err != nil {
		t.Fatal(err)
	}
	task := k.add(store.Task{Source: "/code/api", Text: "next", Machine: "desk"})
	if _, err := st.AskMergeCheck(done.ID, "desk", []byte(`{"Number":3}`), "mark", time.Now()); err != nil {
		t.Fatal(err)
	}
	got := k.asks(ofDisk(147, 5) + `,"ready":true`)
	if len(got.Tasks) != 0 || len(got.Checks) != 0 || got.Ready != nil || len(got.Publish) != 1 || got.Publish[0].Task.ID != done.ID {
		t.Errorf("with no room it is handed %d tasks, %d checks, to ready %+v, and %d publishes", len(got.Tasks), len(got.Checks), got.Ready, len(got.Publish))
	}
	if got := k.asks(ofDisk(147, 11) + `,"ready":true`); len(got.Tasks)+len(got.Checks) != 0 || got.Ready != nil {
		t.Errorf("between the limits it is handed %+v", got)
	}
	if got := k.asks(ofDisk(147, 12) + `,"ready":true`); len(got.Checks) != 1 || got.Ready == nil {
		t.Errorf("with room again it is handed %d checks and to ready %+v", len(got.Checks), got.Ready)
	}
	if got := k.asks(ofDisk(147, 12)); len(got.Tasks) != 1 || got.Tasks[0].Task.ID != task.ID {
		t.Errorf("with room again it is handed %+v", got.Tasks)
	}
}

// What is left moves all the time: a claim that waits is not cut short for it.
func TestAClaimWithNoRoomWaitsToTheEnd(t *testing.T) {
	k := setup(t)
	k.pair()
	k.asks(ofDisk(147, 5))
	began := time.Now()
	k.asks(ofDisk(147, 3) + `,"wait":2`)
	if took := time.Since(began); took < 1500*time.Millisecond {
		t.Errorf("the claim was answered in %s, not in 2 seconds", took)
	}
}

func TestTheAppsSayWhichComputerHasNoRoomAndWhatWaitsForIt(t *testing.T) {
	k := setup(t)
	k.pair()
	k.s.Autostart = &queue.Autostart{Store: k.s.Store, Settings: func() config.Autostart { return config.Autostart{} }, Agents: 1}
	k.s.Disk = func() *disk.Space { return &disk.Space{Total: 200 << 30, Free: 7 << 30} }
	k.asks(ofDisk(147, 5.25))
	desk, server, anyone := k.add(store.Task{Source: "/code/api", Text: "desk's", Machine: "desk"}), k.add(store.Task{Source: "/code/api", Text: "server's"}),
		k.add(store.Task{Source: "/code/api", Text: "any's", Machine: store.AnyMachine})
	if _, _, err := k.s.Store.SetRoom(store.ServerMachine, k.s.Disk()); err != nil {
		t.Fatal(err)
	}
	waits := func() map[string]string {
		out := map[string]string{}
		for _, w := range k.board("").Working {
			out[w.Task] = w.Waits
		}
		return out
	}
	if got := waits(); got[desk.ID] != queue.WaitsRoom || got[server.ID] != queue.WaitsRoom || got[anyone.ID] != queue.WaitsRoom {
		t.Errorf("on the board they wait for %v", got)
	}
	for id, want := range map[string]string{desk.ID: "computerNoRoom", server.ID: "serverNoRoom", anyone.ID: "anyNoRoom"} {
		var got struct {
			WhyCode string `json:"why_code"`
		}
		if _, body := k.do("GET", "/api/tasks/"+id, ""); json.Unmarshal([]byte(body), &got) != nil || got.WhyCode != want {
			t.Errorf("the page of %s says %q, not %s", id, got.WhyCode, want)
		}
	}
	v, _ := k.window()
	for name, d := range map[string]*diskView{"desk": v.Computers.called("desk").Disk, "the server": v.Computers.Server.Disk} {
		if d == nil || !d.None || !d.Low || d.Enough != 12<<30 || d.ID != "" {
			t.Errorf("in the settings, the disk of %s is %+v", name, d)
		}
	}
	f := k.frame()
	if len(f.Computers) != 2 || !f.Computers[0].NoRoom || !f.Computers[1].NoRoom || len(f.Alerts) != 2 {
		t.Fatalf("the frame has %+v and %+v", f.Computers, f.Alerts)
	}
	i := slices.IndexFunc(f.Alerts, func(a store.Alert) bool { return a.Machine == "desk" })
	if i < 0 || f.Alerts[i].Disk == nil || f.Alerts[i].Disk.Free>>30 != 5 || f.Alerts[i].Disk.Enough != 12<<30 {
		t.Fatalf("the alerts are %+v", f.Alerts)
	}
	// Nobody takes it off by hand.
	if code, body := k.do("POST", "/api/alerts/retry", `{"key":"`+f.Alerts[i].Key+`"}`); code == http.StatusOK {
		t.Errorf("the alert was tried again: %d %s", code, body)
	}

	k.asks(ofDisk(147, 60) + `,"slots":0`)
	if _, _, err := k.s.Store.SetRoom(store.ServerMachine, &disk.Space{Total: 200 << 30, Free: 60 << 30}); err != nil {
		t.Fatal(err)
	}
	if f := k.frame(); len(f.Alerts) != 0 || f.Computers[0].NoRoom {
		t.Errorf("with room again, the frame has %+v and %+v", f.Computers, f.Alerts)
	}
	if got := waits(); strings.Contains(strings.Join([]string{got[desk.ID], got[server.ID], got[anyone.ID]}, " "), queue.WaitsRoom) {
		t.Errorf("with room again, on the board they wait for %v", got)
	}
}

func TestAComputerWithNoRoomIsToldOnceEachTime(t *testing.T) {
	k, ps, now := newsKit(t)
	st := k.s.Store
	d, _, err := st.AddDevice("desk")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMachine(d.ID, "desk", 1); err != nil {
		t.Fatal(err)
	}
	has := func(name string, free float64) {
		t.Helper()
		if _, _, err := st.SetRoom(name, &disk.Space{Total: 147 << 30, Free: int64(free * (1 << 30)), ID: "one"}); err != nil {
			t.Fatal(err)
		}
	}
	minute := 0
	look := func() []notice {
		minute++
		return k.look(ps, now.Add(time.Duration(minute)*time.Minute))
	}
	has("desk", 5.5)
	// The server is on the same disk: it says so in one notice.
	has(store.ServerMachine, 5.5)
	only(t, look(), config.NoticeFailed, "Sin sitio en el disco · Servidor de kamar y desk",
		"Quedan 5,5 GB de 147 GB: no empieza trabajos hasta que haya 12 GB libres\nLibera sitio ahí: kamar sigue solo", "/?settings=computers")
	for _, free := range []float64{4, 11, 7} {
		has("desk", free)
		if got := look(); len(got) != 0 {
			t.Errorf("with %v GB the phone got %+v", free, got)
		}
	}
	k.restart()
	if got := look(); len(got) != 0 {
		t.Errorf("started again, the phone got %+v", got)
	}
	// Told a day later neither, though what else was told is forgotten by then.
	minute += 48 * 60
	if got := look(); len(got) != 0 {
		t.Errorf("two days later, the phone got %+v", got)
	}
	has("desk", 60)
	has(store.ServerMachine, 60)
	if got := look(); len(got) != 0 {
		t.Errorf("with room again, the phone got %+v", got)
	}
	has("desk", 5.5)
	if got := look(); len(got) != 1 || got[0].Title != "Sin sitio en el disco · desk" {
		t.Errorf("without room once more, the phone got %+v", got)
	}

	// With the notices of what did not work out turned off, none comes.
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Notify.Off = append(c.Notify.Off, config.NoticeFailed)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	has("desk", 60)
	look()
	has("desk", 5)
	if got := look(); len(got) != 0 {
		t.Errorf("turned off, the phone got %+v", got)
	}
}

// The disk with no room may be that of kamar's own database, which then keeps neither that nor that it was told.
func TestWhatWasToldOnAFullDatabaseIsKeptOnceItFits(t *testing.T) {
	k, ps, now := newsKit(t)
	exec := func(q string) {
		t.Helper()
		if _, err := k.s.Store.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE filler (b)`)
	exec(`CREATE TRIGGER fill BEFORE INSERT ON flags BEGIN INSERT INTO filler VALUES (zeroblob(4000000)); END`)
	exec(`PRAGMA max_page_count = 1`)
	none := &disk.Space{Total: 147 << 30, ID: "one"}
	if _, _, err := k.s.Store.SetRoom(store.ServerMachine, none); !store.IsFull(err) {
		t.Fatalf("on a full disk it is kept: %v", err)
	}
	for i, want := range []int{1, 0} {
		if got := k.look(ps, now.Add(time.Duration(i+1)*time.Minute)); len(got) != want {
			t.Fatalf("on look %d the phone got %+v", i+1, got)
		}
	}
	exec(`PRAGMA max_page_count = 1000000`)
	if _, _, err := k.s.Store.SetRoom(store.ServerMachine, none); err != nil {
		t.Fatal(err)
	}
	if got := k.look(ps, now.Add(3*time.Minute)); len(got) != 0 {
		t.Errorf("once it fits, the phone got %+v", got)
	}
	k.restart()
	if got := k.look(ps, now.Add(4*time.Minute)); len(got) != 0 {
		t.Errorf("started again, the phone got %+v", got)
	}
}

func TestTheNoticeOfRoomIsUrgentAndGoesWithThoseOfTheTasks(t *testing.T) {
	h := happening{Kind: hNoRoom, Computers: []string{store.ServerMachine}, Disk: &store.AlertDisk{Total: 50 << 30, Free: 2 << 30, Enough: 9 << 29}}
	if !h.urgent() || h.group() != "tasks" {
		t.Errorf("it is urgent %v, of %q", h.urgent(), h.group())
	}
	n := h.notice("en")
	if n.Title != "No room on the disk · kamar's server" || n.Body != "2 GB of 50 GB left: it starts no work until there are 4.5 GB free\nFree some room there: kamar goes on by itself" {
		t.Errorf("in English it says %q\n%s", n.Title, n.Body)
	}
}
