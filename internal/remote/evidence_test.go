package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
)

func sized(t *testing.T, path string, n int64) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(n); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestAComputerSendsTheEvidenceTheServerMayKeep(t *testing.T) {
	s, st, url, token := server(t)
	task, _ := st.Add(store.Task{Source: "/code/api", Text: "Fix the pager", Machine: "desk"})
	c := Client{Server: url, Token: token}
	if got, err := c.Claim(context.Background(), Ask{Machine: "desk", Slots: 1}); err != nil || len(got.Tasks) != 1 {
		t.Fatalf("claim = %+v, %v", got, err)
	}
	// The server keeps 180 MB of the task's evidence already, from round 1.
	sized(t, filepath.Join(factory.EvidenceDir(s.Data, task.ID, 1), "walk.mp4"), 90<<20)
	sized(t, filepath.Join(factory.EvidenceDir(s.Data, task.ID, 1), "again.mp4"), 90<<20)

	data := t.TempDir()
	dir := factory.EvidenceDir(data, task.ID, 2)
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "home.png"), []byte("png"), 0o600)
	os.WriteFile(filepath.Join(dir, "log.md"), []byte("# Log\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(`{"organization_name":"Acme"}`+"\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "trace.zip"), []byte("PK\x03\x04\x00"), 0o600)
	sized(t, filepath.Join(dir, "long.webm"), 30<<20)
	var lines []string
	w := &Worker{Client: c, Machine: "desk", Exec: queue.Exec{Factory: factory.Factory{Data: data}},
		Say: func(l string) { lines = append(lines, l) }}
	dropped := w.sendEvidence(context.Background(), &evidenceSent{sent: map[string]int64{}}, task.ID, 2, dir)
	// trace.zip stands for a binary file kamar did not filter out on this computer, as an older kamar would leave.
	if len(dropped) != 2 || dropped[0] != "long.webm: 30 MB, past the 200 MB kamar's server keeps of a task" ||
		dropped[1] != "trace.zip: "+ErrNotEvidence.Error() {
		t.Errorf("what the server would not keep, for the round to say = %q", dropped)
	}

	kept, _ := factory.Evidence(factory.EvidenceDir(s.Data, task.ID, 2), factory.EvidenceTaskMax)
	var names []string
	for _, f := range kept {
		names = append(names, f.Name)
	}
	if strings.Join(names, " ") != "events.jsonl home.png log.md" {
		t.Errorf("the server keeps %v", names)
	}
	if said := strings.Join(lines, "\n"); !strings.Contains(said, "keeps no more of its evidence, so long.webm stays here only") ||
		!strings.Contains(said, "does not keep trace.zip, so it stays here only") {
		t.Errorf("the worker said %v", lines)
	}
	if err := c.PutEvidence(context.Background(), task.ID, 2, "trace.zip", strings.NewReader("PK\x03\x04\x00"), 5); !errors.Is(err, ErrNotEvidence) {
		t.Errorf("a binary file that is not an image nor a video = %v", err)
	}
	if err := c.PutEvidence(context.Background(), task.ID, 2, ".hidden.txt", strings.NewReader("x"), 1); err == nil || errors.Is(err, ErrNotEvidence) {
		t.Errorf("a file whose name may not be evidence's = %v", err)
	}
	if _, err := os.Stat(filepath.Join(factory.EvidenceDir(s.Data, task.ID, 2), "trace.zip")); !os.IsNotExist(err) {
		t.Errorf("the server kept a binary file: %v", err)
	}
	if entries, _ := os.ReadDir(factory.EvidenceDir(s.Data, task.ID, 2)); len(entries) != 3 {
		t.Errorf("the server's folder holds %d entries, an upload left behind", len(entries))
	}
	other, _ := st.Add(store.Task{Source: "/code/api", Text: "Fix the menu", Machine: "desk"})
	if got, err := c.Claim(context.Background(), Ask{Machine: "desk", Slots: 2, Running: []string{task.ID}}); err != nil || len(got.Tasks) != 1 {
		t.Fatalf("claim = %+v, %v", got, err)
	}
	big := filepath.Join(t.TempDir(), "big.png")
	sized(t, big, factory.EvidenceFileMax+1)
	f, _ := os.Open(big)
	defer f.Close()
	if err := c.PutEvidence(context.Background(), other.ID, 1, "big.png", f, factory.EvidenceFileMax+1); !errors.Is(err, ErrTooBig) {
		t.Errorf("a file bigger than one may be = %v", err)
	}
	if _, err := os.Stat(filepath.Join(factory.EvidenceDir(s.Data, other.ID, 1), "big.png")); !os.IsNotExist(err) {
		t.Errorf("the server kept a file too big: %v", err)
	}
}

func TestAPullRequestLinksTheTaskOnlyWhereOthersReachKamar(t *testing.T) {
	for _, c := range []struct{ given, server, want string }{
		{"https://kamar.example.com", "http://127.0.0.1:7473", "https://kamar.example.com"},
		{"", "https://kamar.example.com/", "https://kamar.example.com"},
		{"", "http://127.0.0.1:7473", ""},
		{"", "http://192.168.1.20:7473", ""},
		{"", "http://workstation:7473", ""},
	} {
		w := &Worker{Client: Client{Server: c.server}}
		if got := w.address(ClaimedTask{Address: c.given}); got != c.want {
			t.Errorf("given %q, with the server at %q: %q, not %q", c.given, c.server, got, c.want)
		}
	}
}
