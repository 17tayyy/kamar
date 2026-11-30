package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/api"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
)

// shelfWorld is a computer with no kamar server, whose repository shop is linked to the brain's project shop, with a
// shelf of notes on many topics; it gives the repository's folder and the brain's.
func shelfWorld(t *testing.T, kamarYAML string) (repo, brain string) {
	t.Helper()
	home, conf := t.TempDir(), t.TempDir()
	for k, v := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": conf, "KAMAR_DATA": t.TempDir(), "TMPDIR": t.TempDir(),
		"WONG_BRAIN": filepath.Join(home, ".wong"), "LINEAR_API_KEY": "", "GIT_CONFIG_GLOBAL": os.DevNull} {
		t.Setenv(k, v)
	}
	brain = filepath.Join(home, ".wong")
	repo = filepath.Join(home, "code", "shop")
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	put := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(conf, "kamar", "repos.yaml"), "shop:\n  - "+repo+"\n")
	if kamarYAML != "" {
		put(filepath.Join(conf, "kamar", "kamar.yaml"), kamarYAML)
	}
	note := func(name, kind, description, extra string) {
		put(filepath.Join(brain, "projects", "shop", name+".md"), "---\nname: "+name+"\ndescription: "+description+
			"\nkind: "+kind+"\nscope: project:shop\n"+extra+"---\n\nThe body of "+name+" stays out of the context.\n")
	}
	topics := []string{"logging", "metrics", "queues", "emails", "search", "exports", "caching", "uploads"}
	for i := range 40 {
		topic := topics[i%len(topics)]
		note(fmt.Sprintf("%s-%02d", topic, i), "pitfall", "Something about "+topic+" in the shop",
			fmt.Sprintf("tags: [%s]\nsources:\n  - file:shop/services/%s/handler%d.go\n", topic, topic, i))
	}
	note("payments-webhook-signature", "pitfall", "The payments webhook answers 401 when the signature secret rotated",
		"tags: [webhooks, payments]\n")
	note("billing-migrations", "decision", "Migrations of the billing models run by hand before a release",
		"applies_to:\n  - app/billing/**\n")
	note("weekly-review", "decision", "The weekly review of production reads seven days of logs and files issues",
		"tags: [review, production]\n")
	put(filepath.Join(brain, "projects", "shop", "MEMORY.md"), "- index\n")
	return repo, brain
}

// say runs the hook of a message in a session, and gives what it adds to the session's context.
func say(t *testing.T, repo, session, message string) string {
	t.Helper()
	in, _ := json.Marshal(map[string]string{"session_id": session, "cwd": repo, "prompt": message})
	out, err := executeIn(t, string(in), "hook", "user-prompt-submit")
	if err != nil {
		t.Fatalf("user-prompt-submit: %v\n%s", err, out)
	}
	if out == "" {
		return ""
	}
	var a struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &a); err != nil || a.HookSpecificOutput.HookEventName != "UserPromptSubmit" {
		t.Fatalf("user-prompt-submit answered %q: %v", out, err)
	}
	return a.HookSpecificOutput.AdditionalContext
}

func TestAMessageBringsTheNotesOfTheTopicItNames(t *testing.T) {
	repo, _ := shelfWorld(t, "")

	got := say(t, repo, "s1", "the payments webhook gives a 401 since this morning")

	want := "- payments-webhook-signature (~/.wong/projects/shop/payments-webhook-signature.md), a pitfall: The payments webhook answers 401 when the signature secret rotated"
	if !strings.Contains(got, `notes of the brain's project "shop"`) || !strings.Contains(got, want) {
		t.Errorf("the context lacks the note on the webhook, %q:\n%s", want, got)
	}
	if strings.Contains(got, "body of") {
		t.Errorf("the context carries the body of a note:\n%s", got)
	}
	if strings.Contains(got, "logging-") || strings.Contains(got, "billing-migrations") {
		t.Errorf("the context names notes on other topics:\n%s", got)
	}
}

func TestAMessageBringsTheNotesOfTheFileItNames(t *testing.T) {
	repo, _ := shelfWorld(t, "")

	got := say(t, repo, "s1", "app/billing/invoice.py breaks on the last line")

	if !strings.Contains(got, "- billing-migrations (") || !strings.Contains(got, ": Migrations of the billing models run by hand before a release") {
		t.Errorf("the context lacks the note that applies to app/billing/:\n%s", got)
	}
	if n := strings.Count(got, "\n- "); n > 5 {
		t.Errorf("a message brought %d notes, more than 5:\n%s", n, got)
	}
}

func TestAMessageOnNothingOfTheShelfBringsNoNote(t *testing.T) {
	repo, _ := shelfWorld(t, "")

	if got := say(t, repo, "s1", "good morning, how was the weekend?"); got != "" {
		t.Errorf("a message on nothing of the shelf brought:\n%s", got)
	}
	if got := say(t, repo, "s2", "the logging of the shop"); !strings.Contains(got, "- logging-") {
		t.Errorf("a message on a topic of the same shelf brought nothing, so the one above proves nothing:\n%s", got)
	}
}

func TestANoteComesOnceInASession(t *testing.T) {
	repo, _ := shelfWorld(t, "")

	if got := say(t, repo, "s1", "start the weekly review of production"); !strings.Contains(got, "- weekly-review (") {
		t.Fatalf("the first message lacks the note on the review:\n%s", got)
	}
	if got := say(t, repo, "s1", "the weekly review of production again, please"); strings.Contains(got, "weekly-review") {
		t.Errorf("the same session was given the note again:\n%s", got)
	}
	if got := say(t, repo, "s2", "start the weekly review of production"); !strings.Contains(got, "- weekly-review (") {
		t.Errorf("another session lacks the note:\n%s", got)
	}
}

func TestARepeatedMessageDoesNotBringNotesThatShareOneOfItsWords(t *testing.T) {
	repo, brain := shelfWorld(t, "prompt_notes:\n  max: 1\n")
	for name, tag := range map[string]string{"production-logs": "production", "code-review-rules": "review"} {
		if err := os.WriteFile(filepath.Join(brain, "projects", "shop", name+".md"), []byte("---\nname: "+name+"\ndescription: About "+tag+
			"\nkind: decision\nscope: project:shop\ntags: ["+tag+"]\n---\n\nBody.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if got := say(t, repo, "s1", "start the weekly review of production"); !strings.Contains(got, "- weekly-review (") {
		t.Fatalf("the first message lacks the note on the review:\n%s", got)
	}
	if got := say(t, repo, "s1", "start the weekly review of production again"); got != "" {
		t.Errorf("the same message again brought the notes that share only one of its words:\n%s", got)
	}
}

func TestTheMessageIsKeptNowhere(t *testing.T) {
	repo, _ := shelfWorld(t, "")
	secret := fmt.Sprintf("zanzibar-%d-quokka", os.Getpid())

	if got := say(t, repo, "s1", "the payments webhook gives 401 with the key "+secret); !strings.Contains(got, "payments-webhook-signature") {
		t.Fatalf("the message brought no note, so nothing was written:\n%s", got)
	}
	say(t, repo, "s1", "the weekly review of production, key "+secret)

	for _, dir := range []string{os.Getenv("HOME"), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("KAMAR_DATA"), os.TempDir()} {
		var written []string
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			written = append(written, path)
			if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), secret) {
				t.Errorf("%s keeps the user's message", path)
			}
			return nil
		})
		if dir == os.Getenv("HOME") && !strings.Contains(strings.Join(written, "\n"), filepath.Join(".kamar", "shown")) {
			t.Errorf("the hook kept no record of the notes it gave, so this test proves nothing; files: %v", written)
		}
	}
}

func TestKamarYAMLSaysHowManyNotesAMessageBrings(t *testing.T) {
	repo, _ := shelfWorld(t, "prompt_notes:\n  max: 1\n")
	if got := say(t, repo, "s1", "the payments webhook and the weekly review of production"); strings.Count(got, "\n- ") != 1 {
		t.Errorf("max: 1 brought other than one note:\n%s", got)
	}

	repo, _ = shelfWorld(t, "prompt_notes:\n  off: true\n")
	if got := say(t, repo, "s1", "the payments webhook gives a 401"); got != "" {
		t.Errorf("off brought notes:\n%s", got)
	}
}

func TestKamarYAMLSaysHowCloseToTheBestNoteTheOthersHaveToScore(t *testing.T) {
	both := "the payments webhook and the weekly review of production"
	repo, _ := shelfWorld(t, "")
	if got := say(t, repo, "s1", both); strings.Count(got, "\n- ") != 1 || !strings.Contains(got, "- weekly-review (") {
		t.Errorf("without best_share, a message on two notes brought other than the best one:\n%s", got)
	}

	repo, _ = shelfWorld(t, "prompt_notes:\n  best_share: 0.3\n")
	if got := say(t, repo, "s1", both); strings.Count(got, "\n- ") != 2 || !strings.Contains(got, "- payments-webhook-signature (") {
		t.Errorf("best_share: 0.3 did not bring the second note:\n%s", got)
	}

	repo, _ = shelfWorld(t, "prompt_notes:\n  best_share: 0.8\n")
	if got := say(t, repo, "s1", both); strings.Count(got, "\n- ") != 1 {
		t.Errorf("best_share: 0.8, the default, brought other than one note:\n%s", got)
	}
}

func TestAComputerOfAServerTakesHowManyNotesFromItsKamarYAML(t *testing.T) {
	repo, _ := shelfWorld(t, "prompt_notes:\n  off: true\n")
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	conf := config.Fixed(config.Config{PromptNotes: config.PromptNotes{Max: 1}})
	srv := httptest.NewServer((&api.Server{Store: st, Data: t.TempDir(), Config: conf, Strange: &strange.Strange{Store: st, Config: conf}}).Handler())
	defer srv.Close()
	_, token, _ := st.AddDevice("desk (worker)")
	if err := os.WriteFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kamar", "worker.yaml"),
		[]byte("server: "+srv.URL+"\nmachine: desk\nslots: 1\ntoken: "+token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := executeIn(t, `{"session_id": "s1", "cwd": "`+repo+`"}`, "hook", "session-start"); err != nil {
		t.Fatalf("session start: %v\n%s", err, out)
	}

	if got := say(t, repo, "s1", "the payments webhook and the weekly review of production"); strings.Count(got, "\n- ") != 1 {
		t.Errorf("the server's max: 1 brought other than one note:\n%s", got)
	}

	conf.Update(func(c *config.Config) error {
		c.PromptNotes = config.PromptNotes{BestShare: 0.3}
		return nil
	})
	if out, err := executeIn(t, `{"session_id": "s2", "cwd": "`+repo+`"}`, "hook", "session-start"); err != nil {
		t.Fatalf("session start: %v\n%s", err, out)
	}
	if got := say(t, repo, "s2", "the payments webhook and the weekly review of production"); strings.Count(got, "\n- ") != 2 {
		t.Errorf("the server's best_share: 0.3 brought other than two notes:\n%s", got)
	}
}

func TestAMessageOnAShelfOf300NotesTakesLessThan300ms(t *testing.T) {
	repo, brain := shelfWorld(t, "")
	words := strings.Fields("deploy worker queue retry webhook invoice cache index migration session token upload export report " +
		"agente tarea rama revisión despliegue migración búsqueda caché índice factura usuario permiso")
	for i := range 260 {
		var body strings.Builder
		for j := range 200 {
			body.WriteString(words[(i*7+j*3)%len(words)] + " ")
		}
		name := fmt.Sprintf("note-%03d", i)
		if err := os.WriteFile(filepath.Join(brain, "projects", "shop", name+".md"), []byte("---\nname: "+name+"\ndescription: "+
			words[i%len(words)]+" and "+words[(i+5)%len(words)]+"\nkind: pitfall\nscope: project:shop\ntags: ["+words[(i+3)%len(words)]+
			"]\n---\n\n"+body.String()+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	say(t, repo, "s0", "the payments webhook gives a 401")

	start := time.Now()
	got := say(t, repo, "s1", "the payments webhook gives a 401 since the migration of the worker")
	if took := time.Since(start); took > 300*time.Millisecond {
		t.Errorf("a message took %v", took)
	}
	if !strings.Contains(got, "payments-webhook-signature") {
		t.Errorf("the message lacks the note on the webhook:\n%s", got)
	}
}

func TestAMessageBringsANoteWhoseSourceChangedMarked(t *testing.T) {
	repo, brain := shelfWorld(t, "")
	if err := os.MkdirAll(filepath.Join(repo, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(repo, "app", "refunds.py"), []byte("pass\n"), 0o644)
	for _, args := range [][]string{{"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "refunds"}} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE=2026-10-20T12:00:00Z", "GIT_AUTHOR_DATE=2026-10-20T12:00:00Z")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(brain, "projects", "shop", "refunds-are-partial.md"), []byte("---\nname: refunds-are-partial\n"+
		"description: Refunds of the shop are partial, never whole\nkind: pitfall\nscope: project:shop\nsources:\n"+
		"  - file:shop/app/refunds.py\nverified: 2026-10-01\n---\n\nA refund takes back what was not shipped.\n"), 0o644)

	got := say(t, repo, "s1", "why are the refunds of the shop partial")
	if want := "  - to review: shop/app/refunds.py changed on 2026-10-20"; !strings.Contains(got, want) {
		t.Errorf("the note whose source changed since it was verified is not marked, %q:\n%s", want, got)
	}
}
