package strange

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/check"
	"github.com/17tayyy/wong/memory/note"
	"github.com/17tayyy/wong/memory/shelfindex"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

// librarianDouble stands for claude as the librarian's agents: it keeps each prompt and answers what answer-<kind>
// holds, by what the prompt asks.
const librarianDouble = `#!/bin/sh
S="{{state}}"
n=$(( $(cat "$S/count" 2>/dev/null || echo 0) + 1 )); echo $n > "$S/count"
cat > "$S/prompt-$n"; for a in "$@"; do if [ "$kamar_prev" = --settings ] && [ -f "$a" ]; then cat "$a"; echo; else printf '%s\n' "$a"; fi; kamar_prev=$a; done > "$S/args-$n"
[ -d brain ] && (cd brain && find . -type f | sort) > "$S/files-$n"
kind=none
grep -q "each with what to give it" "$S/prompt-$n" && kind=heads
grep -q "Draw the map of one shelf" "$S/prompt-$n" && kind=map
grep -q "look like they are on one subject" "$S/prompt-$n" && kind=merge
grep -q "The note below tells how work stood" "$S/prompt-$n" && kind=state
grep -q "found what follows" "$S/prompt-$n" && kind=fix
grep -q "Kamar proposes the changes below" "$S/prompt-$n" && kind=review
grep -q "The user corrected a note of their brain" "$S/prompt-$n" && kind=rewrite
grep -q "The user taught their brain something" "$S/prompt-$n" && kind=order
grep -q "Give each of these notes a short name" "$S/prompt-$n" && kind=names
echo $kind >> "$S/kinds"
while [ -f "$S/hold" ]; do sleep 0.05; done
if [ ! -f "$S/answer-$kind" ]; then
  printf '%s\n' '{"type":"result","subtype":"error","is_error":true,"result":"no answer","session_id":"k"}'
  exit 0
fi
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"k","structured_output":'"$(cat "$S/answer-$kind")"'}'
`

// later is how far ahead of the real time the librarian's clock runs in these tests, past the weeks a note goes
// unused before it is archived.
const later = 10 * 7 * 24 * time.Hour

func librarianFixture(t *testing.T, cfg config.Config) (*Strange, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	state := t.TempDir()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte(strings.ReplaceAll(librarianDouble, "{{state}}", state)), 0o755); err != nil {
		t.Fatal(err)
	}
	if cfg.NoteUse.HalfLifeWeeks == 0 {
		cfg.NoteUse.HalfLifeWeeks = 104
	}
	at := time.Now().Add(later)
	s := &Strange{Store: st, Data: t.TempDir(), Runner: agent.Runner{Binary: bin}, Config: config.Fixed(cfg), now: func() time.Time { return at }}
	return s, state
}

func putNote(t *testing.T, st *store.Store, p, content string) {
	t.Helper()
	if _, err := st.PutBrain(p, []byte(content), "", "PC", "edit"); err != nil {
		t.Fatal(err)
	}
}

func say(t *testing.T, state, kind string, v any) {
	t.Helper()
	data, _ := json.Marshal(v)
	if err := os.WriteFile(filepath.Join(state, "answer-"+kind), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func parsed(t *testing.T, st *store.Store, p string) *note.Note {
	t.Helper()
	f, err := st.BrainFile(p)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	n, err := note.Parse(f.Content)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

const (
	pagerNote = "---\nname: pager-retries\ndescription: The pager retries three times before it gives up\nkind: pitfall\nscope: project:acme\nsources:\n  - file:api/pager.go\n---\n\nThe pager retries three times; `ErrGaveUp` comes after.\n"
	shownNote = "---\nname: deploy-order\ndescription: Notes on deploys\nkind: decision\nscope: project:acme\nkeys: [deploy]\nsources:\n  - file:api/deploy.sh\n---\n\nThe database migrates before the app starts, so that a failed migration stops the deploy.\n"
	idleNote  = "---\nname: old-cron\ndescription: The nightly cron cleans the cache\nkind: pitfall\nscope: project:acme\nkeys: [cron]\nsources:\n  - file:api/cron.go\n---\n\nThe nightly cron cleans the cache.\n"
	likeNote  = "---\nname: short-answers\ndescription: The user likes short answers\nkind: preference\nscope: project:acme\nkeys: [short]\n---\n\nShort answers.\n"
)

// acmeShelf puts on the shelf acme a pitfall with no keys, a decision tasks were given three times and nobody read, a
// pitfall nobody touched since and a preference nobody touched either, and has kamar keep what tasks and sessions did
// from then on.
func acmeShelf(t *testing.T, s *Strange) {
	t.Helper()
	putNote(t, s.Store, "projects/acme/pager-retries.md", pagerNote)
	putNote(t, s.Store, "projects/acme/deploy-order.md", shownNote)
	putNote(t, s.Store, "projects/acme/old-cron.md", idleNote)
	putNote(t, s.Store, "projects/acme/short-answers.md", likeNote)
	now := s.clock().Add(-time.Hour)
	var marks []store.NoteMark
	for i := range 3 {
		for _, p := range []string{"projects/acme/deploy-order.md", "projects/acme/pager-retries.md"} {
			marks = append(marks, store.NoteMark{Task: "t", At: now.Add(-time.Duration(i) * time.Minute), Path: p, Kind: "shown"})
		}
	}
	if err := s.Store.SetNoteMarks("t", marks); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.AddNoteReads([]store.NoteRead{{At: time.Now(), Path: "projects/acme/pager-retries.md", Via: "file"},
		{At: now, Path: "projects/acme/pager-retries.md", Via: "file"}}); err != nil {
		t.Fatal(err)
	}
}

func TestTheLibrarianAppliesWhatIsMechanicalAndItUndoes(t *testing.T) {
	s, state := librarianFixture(t, config.Config{Strange: config.Strange{Language: "español"}})
	acmeShelf(t, s)
	say(t, state, "heads", map[string]any{"notes": []map[string]any{
		{"path": "projects/acme/pager-retries.md", "keys": []string{"reintentos", "retries", "ErrGaveUp", "pager.go", "pager-retries"}},
		{"path": "projects/acme/deploy-order.md", "keys": []string{"despliegue", "migración", "migration"},
			"description": "Por qué la base de datos migra antes de que arranque la app al desplegar"},
	}})
	say(t, state, "map", map[string]any{"topics": []map[string]any{
		{"name": "Despliegues", "summary": "En qué orden se despliega y por qué", "notes": []string{"deploy-order"}},
		{"name": "Pager", "summary": "Cuántas veces reintenta y qué error da", "notes": []string{"pager-retries", "not-a-note"}},
	}})
	before := map[string]string{}
	for _, p := range []string{"projects/acme/pager-retries.md", "projects/acme/deploy-order.md", "projects/acme/MEMORY.md"} {
		f, _ := s.Store.BrainFile(p)
		before[p] = string(f.Content)
	}

	run, err := s.Librarian(context.Background(), store.ByTime)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Shelves) != 1 {
		t.Fatalf("the run = %+v", run)
	}
	k := run.Shelves[0]
	if k.Shelf != "acme" || !slices.Equal(k.Keys, []string{"projects/acme/pager-retries.md"}) ||
		!slices.Equal(k.Described, []string{"projects/acme/deploy-order.md"}) || !slices.Equal(k.Archived, []string{"projects/acme/old-cron.md"}) ||
		k.Topics != 2 || k.Read != 1 || len(k.Ops) != 4 || k.Proposal != "" || len(k.Failed) != 0 {
		t.Fatalf("the librarian did %+v", k)
	}
	pager := parsed(t, s.Store, "projects/acme/pager-retries.md")
	if !slices.Equal(pager.Keys, []string{"reintentos", "retries", "ErrGaveUp", "pager.go"}) || pager.Description != "The pager retries three times before it gives up" {
		t.Errorf("the pitfall's keys = %v, and its description %q", pager.Keys, pager.Description)
	}
	deploy := parsed(t, s.Store, "projects/acme/deploy-order.md")
	if deploy.Description != "Por qué la base de datos migra antes de que arranque la app al desplegar" || !slices.Equal(deploy.Keys, []string{"deploy"}) {
		t.Errorf("the decision given and never read = %+v", deploy)
	}
	if _, err := s.Store.BrainFile("projects/acme/archive/old-cron.md"); err != nil {
		t.Error("the note nobody used in eight weeks was not archived")
	}
	if _, err := s.Store.BrainFile("projects/acme/short-answers.md"); err != nil {
		t.Error("the librarian archived a preference")
	}
	index, _ := s.Store.BrainFile("projects/acme/MEMORY.md")
	if m := shelfindex.Map(string(index.Content)); !strings.Contains(m, "- **Despliegues** (1 note): En qué orden se despliega y por qué") ||
		!strings.Contains(m, "- **Pager** (1 note):") || strings.Contains(string(index.Content), "old-cron") {
		t.Errorf("the shelf's index:\n%s", index.Content)
	}
	prompts := readFile(t, state, "kinds")
	if prompts != "heads\nmap\n" {
		t.Errorf("the agents ran as %q", prompts)
	}
	heads := readFile(t, state, "prompt-1")
	if !strings.Contains(heads, "Give it: description\n<note path=\"projects/acme/deploy-order.md\">") ||
		!strings.Contains(heads, "Give it: keys\n<note path=\"projects/acme/pager-retries.md\">") || strings.Contains(heads, "Give it: keys and description\n<note path=\"projects/acme/pager") || strings.Contains(heads, "short-answers") {
		t.Errorf("the agent of keys and descriptions was told:\n%s", heads)
	}
	if !strings.Contains(readFile(t, state, "prompt-2"), "in español") {
		t.Error("the map was not asked in the user's language")
	}
	for _, op := range k.Ops {
		vs, _ := s.Store.BrainOp(op)
		if len(vs) == 0 || vs[0].Machine != librarianMachine {
			t.Errorf("the operation %s = %+v", op, vs)
		}
	}
	if !strings.HasPrefix(k.Ops[0], OpLibrarianArchive+":") || !strings.HasPrefix(k.Ops[1], OpLibrarianIndex+":") ||
		!strings.HasPrefix(k.Ops[2], OpLibrarianNotes+":") || !strings.HasPrefix(k.Ops[3], OpLibrarianMap+":") {
		t.Errorf("the operations = %v", k.Ops)
	}
	if got := LibrarianRuns(s.Store, time.Time{}); len(got) != 1 || !got[0].At.Equal(run.At) {
		t.Errorf("the runs kept = %+v", got)
	}
	if s.LibrarianDue() {
		t.Error("the librarian is due again the day it ran")
	}

	again, err := s.Librarian(context.Background(), store.ByHand)
	if err != nil || len(again.Shelves) != 0 {
		t.Errorf("a second run did %+v, %v", again, err)
	}

	undone, err := s.UndoLibrarian(run.At, "PC")
	if err != nil || undone.Undone.IsZero() {
		t.Fatalf("undo = %+v, %v", undone, err)
	}
	for p, was := range before {
		if strings.HasSuffix(p, "/MEMORY.md") {
			continue
		}
		if f, _ := s.Store.BrainFile(p); string(f.Content) != was {
			t.Errorf("%s after undoing:\n%s\nwas:\n%s", p, f.Content, was)
		}
	}
	if _, err := s.Store.BrainFile("projects/acme/old-cron.md"); err != nil {
		t.Error("undoing did not bring the archived note back")
	}
	if _, err := s.Store.BrainFile("projects/acme/archive/old-cron.md"); err == nil {
		t.Error("undoing left the note in the archive too")
	}
	if index, _ := s.Store.BrainFile("projects/acme/MEMORY.md"); shelfindex.Map(string(index.Content)) != "" || !strings.Contains(string(index.Content), "## Search\n3 more notes:") {
		t.Errorf("the index once undone, with the note back and no map:\n%s", index.Content)
	}
}

func TestTheLibrarianGoesOnWhileThePlanLetsIt(t *testing.T) {
	s, state := librarianFixture(t, config.Config{Librarian: config.Librarian{At: "00:00"}})
	acmeShelf(t, s)
	why := ""
	s.Held = func() string {
		if strings.Contains(kinds(t, state), "heads") {
			return why
		}
		return ""
	}
	why = "the plan is at 95% of the week"
	say(t, state, "heads", map[string]any{"notes": []map[string]any{
		{"path": "projects/acme/deploy-order.md", "keys": []string{"despliegue"}, "description": "Why the database migrates first"},
		{"path": "projects/acme/pager-retries.md", "keys": []string{"reintentos"}},
	}})
	run, err := s.Librarian(context.Background(), store.ByTime)
	if err != nil {
		t.Fatal(err)
	}
	if k := run.Shelves[0]; !slices.Equal(k.Described, []string{"projects/acme/deploy-order.md"}) || len(k.Keys) == 0 || k.Topics != 0 {
		t.Errorf("the librarian, until the plan held it, did %+v", k)
	}
	if run.Held != why || strings.Contains(kinds(t, state), "map") || !s.LibrarianDue() {
		t.Errorf("held midway by the plan: %q, ran %q, due %v", run.Held, kinds(t, state), s.LibrarianDue())
	}
	why = ""
	if run, err = s.Librarian(context.Background(), store.ByTime); err != nil || run.Held != "" || s.LibrarianDue() {
		t.Errorf("once the plan let it go on: %+v, %v, due %v", run, err, s.LibrarianDue())
	}
	if !strings.Contains(kinds(t, state), "map") {
		t.Errorf("going on, it did not do what was left: %q", kinds(t, state))
	}

	held, state := librarianFixture(t, config.Config{})
	acmeShelf(t, held)
	held.Held = func() string { return "the plan is at 95% of the week" }
	run, err = held.Librarian(context.Background(), store.ByTime)
	if err != nil {
		t.Fatal(err)
	}
	if run.Held == "" || len(run.Shelves) != 1 || len(run.Shelves[0].Archived) != 1 || len(run.Shelves[0].Keys) != 0 {
		t.Errorf("held by the plan, the librarian did %+v", run)
	}
	if _, err := os.Stat(filepath.Join(state, "count")); err == nil {
		t.Error("an agent ran while the plan held")
	}
}

func TestTheLibrarianOrdersTheIndexByUse(t *testing.T) {
	s, _ := librarianFixture(t, config.Config{})
	s.Held = func() string { return "the plan is at 95% of the week" }
	pref := func(name string) string {
		return "---\nname: " + name + "\ndescription: The user wants " + name + "\nkind: preference\nscope: project:acme\nkeys: [x]\n---\n\nBody.\n"
	}
	for _, name := range []string{"a-confuses", "m-untouched", "z-helps"} {
		putNote(t, s.Store, "projects/acme/"+name+".md", pref(name))
	}
	pitfall := func(name string) string {
		return "---\nname: " + name + "\ndescription: What " + name + " breaks\nkind: pitfall\nscope: project:acme\nkeys: [x]\n---\n\nBody.\n"
	}
	for _, name := range []string{"read-once", "read-twice", "never-read"} {
		putNote(t, s.Store, "projects/acme/"+name+".md", pitfall(name))
	}
	b := memory.Brain{Store: s.Store}
	if _, err := b.Reindex("PC", 0); err != nil {
		t.Fatal(err)
	}
	at := s.clock().Add(-time.Hour)
	if err := s.Store.SetNoteMarks("t", []store.NoteMark{
		{Task: "t", At: at, Path: "projects/acme/z-helps.md", Kind: "helped"},
		{Task: "t", At: at, Path: "projects/acme/a-confuses.md", Kind: "confused", Why: "it said the opposite"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.AddNoteReads([]store.NoteRead{{At: at, Path: "projects/acme/read-twice.md", Via: "index"},
		{At: at, Path: "projects/acme/read-twice.md", Via: "search"}, {At: at, Path: "projects/acme/read-once.md", Via: "index"}}); err != nil {
		t.Fatal(err)
	}
	run, err := s.Librarian(context.Background(), store.ByHand)
	if err != nil || len(run.Shelves) != 1 || run.Shelves[0].Core != 3 || run.Shelves[0].Read != 2 || len(run.Shelves[0].Ops) != 1 || !strings.HasPrefix(run.Shelves[0].Ops[0], OpLibrarianIndex+":") {
		t.Fatalf("the run = %+v, %v", run, err)
	}
	index, _ := s.Store.BrainFile("projects/acme/MEMORY.md")
	if !strings.Contains(string(index.Content), "\n- z-helps — The user wants z-helps\n- m-untouched — The user wants m-untouched\n- a-confuses — ") {
		t.Errorf("the core is not by use:\n%s", index.Content)
	}
	if !strings.Contains(string(index.Content), "\n## Most read\n- read-twice — What read-twice breaks\n- read-once — What read-once breaks\n") || strings.Contains(string(index.Content), "- never-read") {
		t.Errorf("the notes the sessions read most are not listed, the most first, or one nobody read is:\n%s", index.Content)
	}
	if again, err := s.Librarian(context.Background(), store.ByHand); err != nil || len(again.Shelves) != 0 {
		t.Errorf("a second run did %+v, %v", again, err)
	}
	s.Config = config.Fixed(config.Config{Brain: config.BrainUpkeep{MostRead: 1}, NoteUse: config.NoteUse{HalfLifeWeeks: 104}})
	if one, err := s.Librarian(context.Background(), store.ByHand); err != nil || len(one.Shelves) != 1 || one.Shelves[0].Read != 1 {
		t.Errorf("with brain.most_read 1 the run = %+v, %v", one, err)
	}
	if index, _ := s.Store.BrainFile("projects/acme/MEMORY.md"); !strings.Contains(string(index.Content), "\n## Most read\n- read-twice — What read-twice breaks\n## ") {
		t.Errorf("with brain.most_read 1 the index lists more:\n%s", index.Content)
	}
	putNote(t, s.Store, "projects/acme/b-new.md", pref("b-new"))
	if _, err := b.Reindex("PC", 0); err != nil {
		t.Fatal(err)
	}
	if index, _ := s.Store.BrainFile("projects/acme/MEMORY.md"); !strings.Contains(string(index.Content), "- a-confuses — The user wants a-confuses\n- b-new — ") {
		t.Errorf("written again from its notes, the index lost the order of its core:\n%s", index.Content)
	}
}

func TestTheLibrarianArchivesNothingBeforeKamarKeptEightWeeksOfUse(t *testing.T) {
	s, _ := librarianFixture(t, config.Config{})
	s.now = time.Now
	acmeShelf(t, s)
	idle := s.idleNotes(time.Now(), 8*7*24*time.Hour)
	if idle("projects/acme/old-cron.md") {
		t.Error("a note counted as unused for eight weeks when kamar has kept what tasks do for an hour")
	}
}

const (
	cacheNote   = "---\nname: cache-is-redis\ndescription: The cache of the api lives in Redis and expires in an hour\nkind: pitfall\nscope: project:acme\nsources:\n  - file:api/cache.go\n---\n\nThe cache lives in Redis.\n"
	cacheAgain  = "---\nname: cache-in-redis\ndescription: The api cache lives in Redis and expires after an hour\nkind: pitfall\nscope: project:acme\nsources:\n  - file:api/cache.go\n---\n\nIt expires after an hour.\n"
	stateNote   = "---\nname: billing-rollout\ndescription: How the billing rollout goes\nkind: project\nscope: project:acme\n---\n\nThe new billing is under way; next steps: migrate the invoices.\n"
	reviewNote  = "---\nname: queue-limits\ndescription: The queue takes 100 jobs at most\nkind: pitfall\nscope: project:acme\nsources:\n  - file:api/queue.go\n---\n\nThe queue takes 100 jobs at most.\n"
	mergedCache = "---\nname: cache-is-redis\ndescription: The cache of the api lives in Redis and expires in an hour\nkind: pitfall\nscope: project:acme\nsources:\n  - file:api/cache.go\n---\n\nThe cache lives in Redis and expires after an hour.\n"
	billingRule = "---\nname: billing-rollout\ndescription: Invoices migrate before the new billing takes them\nkind: decision\nscope: project:acme\nsources:\n  - file:api/billing.go\n---\n\nThe invoices migrate first, because the new billing cannot read the old ones.\n"
	queueFixed  = "---\nname: queue-limits\ndescription: The queue takes 200 jobs at most\nkind: pitfall\nscope: project:acme\nsources:\n  - file:api/queue.go\n---\n\nThe queue takes 200 jobs at most.\n"
)

func TestTheLibrarianProposesMergesFixesAndTheNotesOfState(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	for p, c := range map[string]string{"cache-is-redis": cacheNote, "cache-in-redis": cacheAgain, "billing-rollout": stateNote, "queue-limits": reviewNote} {
		putNote(t, s.Store, "projects/acme/"+p+".md", c)
	}
	if err := s.saveBrainCheck(BrainCheck{At: s.clock().UTC(), Notes: 4, Findings: []check.Finding{
		{Note: "projects/acme/queue-limits.md", Severity: check.Review, Ref: "api/queue.go", Message: "changed on 2026-11-30, after the note was last confirmed on 2026-11-01"},
	}}); err != nil {
		t.Fatal(err)
	}
	keys := map[string]any{"notes": []map[string]any{}}
	for _, p := range []string{"cache-is-redis", "cache-in-redis", "billing-rollout", "queue-limits"} {
		keys["notes"] = append(keys["notes"].([]map[string]any), map[string]any{"path": "projects/acme/" + p + ".md", "keys": []string{p + " key"}})
	}
	say(t, state, "heads", keys)
	say(t, state, "map", map[string]any{"topics": []map[string]any{{"name": "Cache", "summary": "Redis", "notes": []string{"cache-is-redis", "cache-in-redis"}}}})
	say(t, state, "merge", map[string]string{"verdict": "merge", "keep": "projects/acme/cache-is-redis.md", "note": mergedCache, "summary": "Una sola nota de la caché"})
	say(t, state, "state", map[string]string{"verdict": "rewrite", "note": billingRule, "summary": "Queda la decisión de migrar antes"})
	say(t, state, "fix", map[string]string{"verdict": "fixed", "note": queueFixed, "summary": "Ahora son 200"})

	run, err := s.Librarian(context.Background(), store.ByHand)
	if err != nil {
		t.Fatal(err)
	}
	k := run.Shelves[0]
	if k.Proposal == "" || k.Merges != 1 || k.Fixes != 1 || k.States != 1 {
		t.Fatalf("the librarian did %+v", k)
	}
	p, err := s.Store.GetProposal(k.Proposal)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 4 || p.Why != "The librarian went through the shelf acme and proposes merging a group of notes on one subject, fixing a note to review and rewriting or archiving a note of state." {
		t.Fatalf("the card = %+v", p)
	}
	fix, merge, gone, rewrite := p.Items[0], p.Items[1], p.Items[2], p.Items[3]
	if fix.Path != "projects/acme/queue-limits.md" || !strings.Contains(fix.Note, "200 jobs") || fix.Task != "Ahora son 200" {
		t.Errorf("the fix = %+v", fix)
	}
	if merge.Path != "projects/acme/cache-is-redis.md" || !strings.Contains(merge.Note, "supersedes: [cache-in-redis]") || merge.Archive {
		t.Errorf("the merge = %+v", merge)
	}
	if gone.Path != "projects/acme/cache-in-redis.md" || !gone.Archive || gone.Sha == "" {
		t.Errorf("the note the merge supersedes = %+v", gone)
	}
	if rewrite.Path != "projects/acme/billing-rollout.md" || !strings.Contains(rewrite.Note, "kind: decision") || rewrite.Task != "Queda la decisión de migrar antes" {
		t.Errorf("the note of state = %+v", rewrite)
	}
	if bc := s.BrainChecked(); bc.Fixes["projects/acme/queue-limits.md"].Proposal != p.ID {
		t.Errorf("the check does not know the fix went on the card: %+v", bc.Fixes)
	}
	for _, path := range []string{"projects/acme/cache-in-redis.md", "projects/acme/billing-rollout.md"} {
		if _, err := s.Store.BrainFile(path); err != nil {
			t.Errorf("%s changed before the user approved: %v", path, err)
		}
	}

	if len(k.Keys) != 0 {
		t.Errorf("the librarian gave keys to notes its card rewrites or the check found something in: %v", k.Keys)
	}
	decided, err := s.Decide(context.Background(), p.ID, []int{1, 2, 3, 4}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range decided.Items {
		if strings.HasPrefix(it.Outcome, "not ") {
			t.Errorf("%s: %s", it.Path, it.Outcome)
		}
	}
	if n := parsed(t, s.Store, "projects/acme/cache-is-redis.md"); !slices.Equal(n.Supersedes, []string{"cache-in-redis"}) {
		t.Errorf("the merged note = %+v", n)
	}
	if _, err := s.Store.BrainFile("projects/acme/archive/cache-in-redis.md"); err != nil {
		t.Error("approving the merge did not archive the note it supersedes")
	}
	if n := parsed(t, s.Store, "projects/acme/billing-rollout.md"); n.Kind != note.Decision {
		t.Errorf("the note of state = %+v", n)
	}

	before, _ := os.ReadFile(filepath.Join(state, "kinds"))
	if _, err := s.Librarian(context.Background(), store.ByHand); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(state, "kinds"))
	if strings.Contains(string(after[len(before):]), "merge") || strings.Contains(string(after[len(before):]), "state") {
		t.Errorf("the librarian asked again about what it already proposed: %q", after[len(before):])
	}
}

func TestTheLibrarianIsDueOnceADayAtItsTime(t *testing.T) {
	s, _ := librarianFixture(t, config.Config{Librarian: config.Librarian{At: "05:30"}, Strange: config.Strange{Zone: "UTC"}})
	day := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return day }
	if s.LibrarianDue() {
		t.Error("due before its time")
	}
	if next := s.LibrarianNext(); !next.Equal(time.Date(2026, 12, 1, 5, 30, 0, 0, time.UTC)) {
		t.Errorf("next = %v", next)
	}
	day = day.Add(time.Hour)
	if !s.LibrarianDue() {
		t.Error("not due past its time")
	}
	if _, err := s.Librarian(context.Background(), store.ByTime); err != nil {
		t.Fatal(err)
	}
	if s.LibrarianDue() {
		t.Error("due again the same day")
	}
	day = day.Add(24 * time.Hour)
	if !s.LibrarianDue() {
		t.Error("not due the next day")
	}
	off, _ := librarianFixture(t, config.Config{Librarian: config.Librarian{Off: true}})
	if off.LibrarianDue() || !off.LibrarianNext().IsZero() {
		t.Error("the librarian is due while it is off")
	}
}

func TestTheLibrarianMergesNoPreferenceNorNotesOfAnotherKind(t *testing.T) {
	s, state := librarianFixture(t, config.Config{})
	putNote(t, s.Store, "projects/acme/short-answers.md", likeNote)
	putNote(t, s.Store, "projects/acme/short-replies.md", strings.NewReplacer("short-answers", "short-replies", "Short answers.", "Short replies.").Replace(likeNote))
	putNote(t, s.Store, "projects/acme/cache-is-redis.md", cacheNote)
	putNote(t, s.Store, "projects/acme/cache-in-redis.md", strings.Replace(cacheAgain, "kind: pitfall", "kind: decision", 1))
	say(t, state, "merge", map[string]string{"verdict": "merge", "keep": "projects/acme/short-answers.md", "note": likeNote, "summary": "x"})
	if _, err := s.Librarian(context.Background(), store.ByHand); err != nil {
		t.Fatal(err)
	}
	if kinds, _ := os.ReadFile(filepath.Join(state, "kinds")); strings.Contains(string(kinds), "merge") {
		t.Errorf("the librarian asked to merge preferences or notes of two kinds: %q", kinds)
	}
}

func TestAMergedNoteIsArchivedOnlyOnceTheNoteThatStaysIsWritten(t *testing.T) {
	s, _ := librarianFixture(t, config.Config{})
	putNote(t, s.Store, "projects/acme/cache-is-redis.md", cacheNote)
	putNote(t, s.Store, "projects/acme/cache-in-redis.md", cacheAgain)
	stays, _ := s.Store.BrainFile("projects/acme/cache-is-redis.md")
	gone, _ := s.Store.BrainFile("projects/acme/cache-in-redis.md")
	items := []store.Item{
		{Kind: store.ItemNote, Path: stays.Path, Sha: stays.Sha, Note: mergedCache, Task: "merge"},
		{Kind: store.ItemNote, Path: gone.Path, Sha: gone.Sha, Note: cacheAgain, Archive: true, After: stays.Path, Task: "gone"},
	}
	only, err := s.Store.Propose(store.Proposal{Why: "merge", Items: items})
	if err != nil {
		t.Fatal(err)
	}
	decided, err := s.Decide(context.Background(), only.ID, []int{2}, false)
	if err != nil || !strings.HasPrefix(decided.Items[1].Outcome, "not archived:") {
		t.Fatalf("the archive alone = %+v, %v", decided.Items, err)
	}
	if _, err := s.Store.BrainFile(gone.Path); err != nil {
		t.Error("the note was archived though the note that takes its place was not written")
	}

	if _, err := s.Store.PutBrain(stays.Path, []byte(strings.Replace(cacheNote, "The cache lives in Redis.", "Changed meanwhile.", 1)), stays.Sha, "PC", "edit"); err != nil {
		t.Fatal(err)
	}
	both, _ := s.Store.Propose(store.Proposal{Why: "merge", Items: items})
	decided, _ = s.Decide(context.Background(), both.ID, []int{1, 2}, false)
	if !strings.HasPrefix(decided.Items[0].Outcome, "not written") || !strings.HasPrefix(decided.Items[1].Outcome, "not archived:") {
		t.Errorf("with the note that stays changed since = %+v", decided.Items)
	}
	if _, err := s.Store.BrainFile(gone.Path); err != nil {
		t.Error("the note was archived though its merge failed")
	}
}

func TestTheLibrarianArchivesNoNoteACardWaitsOn(t *testing.T) {
	s, _ := librarianFixture(t, config.Config{})
	acmeShelf(t, s)
	f, _ := s.Store.BrainFile("projects/acme/old-cron.md")
	if _, err := s.Store.Propose(store.Proposal{Why: "fix", Items: []store.Item{{Kind: store.ItemNote, Path: f.Path, Sha: f.Sha, Note: idleNote}}}); err != nil {
		t.Fatal(err)
	}
	run, err := s.Librarian(context.Background(), store.ByHand)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Shelves) > 0 && len(run.Shelves[0].Archived) > 0 {
		t.Errorf("the librarian archived %v, which a card waits on", run.Shelves[0].Archived)
	}
	if _, err := s.Store.BrainFile(f.Path); err != nil {
		t.Error("the note a card waits on left the shelf")
	}
}

func TestTheLibrarianChecksTheBrainFirstWhenTheLastCheckIsOld(t *testing.T) {
	s, _ := librarianFixture(t, config.Config{})
	acmeShelf(t, s)
	if !s.BrainChecked().At.IsZero() {
		t.Fatal("the brain was checked before")
	}
	if _, err := s.Librarian(context.Background(), store.ByHand); err != nil {
		t.Fatal(err)
	}
	if s.BrainChecked().At.IsZero() {
		t.Error("the librarian wrote in the brain without checking it first")
	}
}
