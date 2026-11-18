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
	if got, err := c.Claim(context.Background(), "desk", 1, nil, 0); err != nil || len(got.Tasks) != 1 {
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
	os.WriteFile(filepath.Join(dir, "trace.zip"), []byte("zip"), 0o600)
	sized(t, filepath.Join(dir, "long.webm"), 30<<20)
	var lines []string
	w := &Worker{Client: c, Machine: "desk", Exec: queue.Exec{Factory: factory.Factory{Data: data}},
		Say: func(l string) { lines = append(lines, l) }}
	w.sendEvidence(context.Background(), &evidenceSent{sent: map[string]int64{}}, task.ID, 2, dir)

	kept, _ := factory.Evidence(factory.EvidenceDir(s.Data, task.ID, 2), factory.EvidenceTaskMax)
	var names []string
	for _, f := range kept {
		names = append(names, f.Name)
	}
	if strings.Join(names, " ") != "home.png log.md" {
		t.Errorf("the server keeps %v", names)
	}
	if said := strings.Join(lines, "\n"); !strings.Contains(said, "keeps no more of its evidence, so long.webm stays here only") {
		t.Errorf("the worker said %v", lines)
	}
	if err := c.PutEvidence(context.Background(), task.ID, 2, "trace.zip", strings.NewReader("zip"), 3); err == nil || errors.Is(err, ErrTooBig) {
		t.Errorf("a file of another type = %v", err)
	}
	other, _ := st.Add(store.Task{Source: "/code/api", Text: "Fix the menu", Machine: "desk"})
	if got, err := c.Claim(context.Background(), "desk", 2, []string{task.ID}, 0); err != nil || len(got.Tasks) != 1 {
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
