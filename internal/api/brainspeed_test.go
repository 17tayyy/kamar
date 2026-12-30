package api

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// With a thousand notes and five thousand versions, the page, a search and a note answer each in less than 200 ms once
// the first request read the brain. KAMAR_SPEED has it hold them to that: a computer busy with other tests says little.
func TestTheBrainAnswersFastWithAThousandNotes(t *testing.T) {
	const notes, versions = 1000, 5000
	k := setupBrain(t)
	words := strings.Fields("cache store price order stock mail queue retry index search limit token page board release worker server note brain task")
	text := func(i, v int) string {
		var b strings.Builder
		for j := range 400 {
			b.WriteString(words[(i*7+j*(i%5+1)+v)%len(words)] + " ")
		}
		return fmt.Sprintf("Fact %d, version %d. See [[note-%04d]].\n\n%s", i, v, (i+1)%notes, b.String())
	}
	tx, err := k.s.Store.DB().Begin()
	if err != nil {
		t.Fatal(err)
	}
	shelves, kinds := []string{"backend", "frontend", "manual", "old"}, []string{"pitfall", "decision", "preference", "reference"}
	exec := func(q string, args ...any) {
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for v := range versions / notes {
		for i := range notes {
			name := fmt.Sprintf("note-%04d", i)
			p := "projects/" + shelves[i%4] + "/" + name + ".md"
			content := brainNote(name, "About "+words[i%len(words)]+" "+name, kinds[i/4%4], text(i, v), fmt.Sprintf("tags: [%s, %s]\nsources:\n  - file:api/internal/%s.go\n", words[i%20], words[(i+3)%20], words[i%20]))
			at := historyNow.AddDate(0, 0, v-90).Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
			by, op := "laptop", "push"
			if i%10 == 1 {
				by, op = "reviewer", fmt.Sprintf("%s:%d", []string{"create", "reviewed"}[min(v, 1)], v*notes+i)
			}
			exec(`INSERT INTO brain_history (path, sha, base, content, at, machine, op) VALUES (?, ?, '', ?, ?, ?, ?)`, p, store.Sha([]byte(content)), []byte(content), at, by, op)
			if v == 0 && i%10 == 1 {
				exec(`INSERT INTO flags (name, value, updated_at) VALUES (?, ?, ?)`, fmt.Sprintf("learned:%08x", i), fmt.Sprintf(`[{"name":%q,"shelf":%q,"outcome":"kept","path":%q,"at":%q}]`, name, shelves[i%4], p, at), at)
			}
			if v == versions/notes-1 {
				exec(`INSERT INTO brain_files (path, sha, content, updated_at, machine) VALUES (?, ?, ?, ?, 'laptop')`, p, store.Sha([]byte(content)), []byte(content), at)
			}
		}
	}
	for i := range 400 {
		id, at := fmt.Sprintf("%08x", i), historyNow.AddDate(0, 0, -i/10).Format(time.RFC3339)
		var given []string
		for j := range 20 {
			n := (i*j + j) % 50
			given = append(given, fmt.Sprintf("%q", fmt.Sprintf("projects/%s/note-%04d.md", shelves[n%4], n)))
		}
		exec(`INSERT INTO tasks (id, source, text, state, report, created_at, started_at, finished_at) VALUES (?, ?, 'Do it', 'done', ?, ?, ?, ?)`,
			id, listSource, `{"Received":{"block":[`+strings.Join(given, ",")+`]}}`, at, at, at)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	times := 3
	if os.Getenv("KAMAR_SPEED") != "" {
		times = 20
	}
	ask := func(path string) time.Duration {
		t.Helper()
		from := time.Now()
		code, body := k.do("GET", path, "")
		took := time.Since(from)
		if code != http.StatusOK || strings.HasPrefix(body, `{"notes":0,`) || strings.HasPrefix(path, "/api/brain?") && strings.Contains(body, `"used":0,"since"`) {
			t.Fatalf("%s = %d %.300s", path, code, body)
		}
		return took
	}
	t.Logf("the first request, that reads the brain: %v", ask("/api/brain").Round(time.Millisecond))
	if o := k.open("note-0021").Origin; o == nil || o.Task != "00000015" {
		t.Fatalf("the note a task learned comes from %+v", o)
	}
	came := 0
	changed := func(i int) {
		came++
		k.note(fmt.Sprintf("projects/backend/later-%d.md", i), "pitfall", fmt.Sprintf("It came later, the %d.", came), "", 0)
	}
	for _, m := range []struct {
		what, path string
		before     func(int)
	}{
		{"the page", "/api/brain", nil},
		{"the folders and the graph", "/api/brain/vault", nil},
		{"the page of a project", "/api/brain?project=Shop&kind=pitfall", nil},
		{"a search", "/api/brain?q=cache+retry", nil},
		{"a search as one types", "/api/brain?q=relea", nil},
		{"a note of a computer", "/api/brain/note?ref=note-0008", nil},
		{"a note a task learned", "/api/brain/note?ref=note-0021", nil},
		{"the page after a note changed", "/api/brain", changed},
		{"what changed", "/api/brain?view=changes", nil},
		{"what changed in a project", "/api/brain?view=changes&project=Shop&kind=pitfall", nil},
		{"what changed after a note did", "/api/brain?view=changes", changed},
	} {
		var all []time.Duration
		for i := range times {
			if m.before != nil {
				m.before(i)
			}
			all = append(all, ask(m.path))
		}
		slices.Sort(all)
		t.Logf("%s: %v in the middle, %v at most", m.what, all[times/2].Round(100*time.Microsecond), all[times-1].Round(100*time.Microsecond))
		if os.Getenv("KAMAR_SPEED") != "" && all[times-1] > 200*time.Millisecond {
			t.Errorf("%s took %v", m.what, all[times-1])
		}
	}
}
