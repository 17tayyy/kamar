package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/disk"
	"github.com/17tayyy/kamar/internal/store"
)

func (k *kit) claims(disk string) {
	k.t.Helper()
	if code, body := k.do("POST", "/api/worker/claim", `{"machine":"desk","slots":1`+disk+`}`); code != http.StatusOK {
		k.t.Fatalf("the claim: %d %s", code, body)
	}
}

func ofDisk(total, free float64) string {
	return fmt.Sprintf(`,"disk":{"total":%d,"free":%d}`, int64(total*(1<<30)), int64(free*(1<<30)))
}

func TestTheAppsHearOfAComputersDiskOnlyWhatTheyShow(t *testing.T) {
	k := setup(t)
	k.pair()
	events, stop := k.s.Hub.Subscribe()
	defer stop()
	heard := func() int {
		n := 0
		for {
			select {
			case <-events:
				n++
			default:
				return n
			}
		}
	}
	shown := func() *diskView {
		ms, err := k.s.Store.Machines()
		if err != nil || len(ms) != 1 {
			t.Fatal(ms, err)
		}
		return k.s.machineNow(ms[0], store.Device{}, time.Now()).Disk
	}

	// An older kamar says nothing of its disk.
	k.claims("")
	k.claims("")
	if d := shown(); d != nil {
		t.Errorf("with nothing said, the disk is %+v", d)
	}
	heard()
	k.claims(ofDisk(147, 60.5))
	if d := shown(); heard() != 1 || d == nil || d.Total != 147<<30 || d.Free>>30 != 60 || d.Low {
		t.Errorf("once it says its disk, it is %+v", d)
	}
	for _, free := range []float64{60.5, 60.1, 60.9, 59.9} {
		k.claims(ofDisk(147, free))
	}
	if n := heard(); n != 0 || shown().Free>>30 != 60 {
		t.Errorf("the apps heard %d times of changes they do not show, and the disk is %+v", n, shown())
	}
	k.claims(ofDisk(147, 19.5))
	if d := shown(); heard() != 1 || d.Free>>30 != 19 || !d.Low {
		t.Errorf("with little room, the disk is %+v", d)
	}
	k.claims(ofDisk(147, 20.1))
	if n := heard(); n != 0 {
		t.Errorf("going up and down around the limit, the apps heard %d times", n)
	}
	// Going back to an older kamar, or saying what no disk has, shows nothing of it.
	k.claims(ofDisk(0, 5))
	if d := shown(); heard() != 1 || d != nil {
		t.Errorf("with a disk that cannot be, it is %+v", d)
	}
	k.claims("")
	if n := heard(); n != 0 || shown() != nil {
		t.Errorf("with nothing said again, the apps heard %d times and the disk is %+v", n, shown())
	}
}

func TestTheWindowHasTheDisks(t *testing.T) {
	k := setup(t)
	k.pair()
	k.claims("")
	if v, _ := k.window(); v.Computers.Server.Disk != nil || v.Computers.called("desk").Disk != nil {
		t.Errorf("a server that cannot tell has %+v, and an older kamar %+v", v.Computers.Server.Disk, v.Computers.called("desk").Disk)
	}
	k.claims(ofDisk(147, 60.5))
	if v, _ := k.window(); v.Computers.called("desk").Disk == nil || v.Computers.called("desk").Disk.Free>>30 != 60 {
		t.Errorf("the computer's disk is %+v", v.Computers.called("desk").Disk)
	}
	k.s.Disk = func() *disk.Space { return &disk.Space{Total: 147 << 30, Free: 12 << 30} }
	if v, _ := k.window(); v.Computers.Server.Disk == nil || v.Computers.Server.Disk.Free != 12<<30 || !v.Computers.Server.Disk.Low {
		t.Errorf("the server's disk is %+v", v.Computers.Server.Disk)
	}
}
