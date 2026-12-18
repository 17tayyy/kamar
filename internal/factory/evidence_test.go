package factory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/17tayyy/kamar/internal/gates"
)

// evidenceImplementer is a fake implementer that keeps the KAMAR_EVIDENCE each run gets, commits a change when it
// implements, leaving the outputs it ran beside it, and leaves evidence when it tries the change: a screenshot, a video,
// a log, the events it saw as jsonl, and what may not be kept.
const evidenceImplementer = `n=$(cat "$S/count")
printf '%s' "${KAMAR_EVIDENCE-unset}" > "$S/evidence-$n"
if grep -q "Now try it end to end" "$S/prompt-$n"; then
	printf 'png' > "$KAMAR_EVIDENCE/home.png"
	printf 'webm' > "$KAMAR_EVIDENCE/walk.webm"
	printf '# Log\nOpened the pager with the key sk-live-123.\n' > "$KAMAR_EVIDENCE/log.md"
	printf '{"organization_name":"Acme","key":"sk-live-123"}\n' > "$KAMAR_EVIDENCE/events.jsonl"
	printf 'PK\003\004\000\000' > "$KAMAR_EVIDENCE/trace.zip"
	mkdir -p "$KAMAR_EVIDENCE/more/runs"
	printf 'ok again, key sk-live-123\n' > "$KAMAR_EVIDENCE/more/runs/run-01.txt"
else
	printf 'ok  pager  0.1s, key sk-live-123\n' > "$KAMAR_EVIDENCE/go-test.txt"
	printf 'load 4.2\n' > "$KAMAR_EVIDENCE/uptime.log"
	echo change >> work.txt && git add work.txt && git commit --quiet -m work
fi
`

func TestTheEvidenceFolderReachesTheRoundsAgentAndItsTrial(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "implementer", "S=\""+fk.state+"\"\n"+evidenceImplementer)
	fk.set(t, "says-2", `Tried it.\nVerified: opened the pager and paged twice; it showed page 2.`)
	f := fk.factory(t, true)
	var told []string
	f.OnEvidence = func(id string, round int, dir string) []string {
		told = append(told, dir)
		return []string{"walk.webm: past what kamar's server keeps of the task's evidence"}
	}
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Fix the pager", Verify: "make dev, then open /pager",
		Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}, Secrets: map[string]string{"KEY": "sk-live-123"}})
	if err != nil {
		t.Fatal(err)
	}
	dir := EvidenceDir(f.Data, r.ID, 1)
	if got := fk.get(t, "evidence-1"); got != dir {
		t.Errorf("the implementing agent got KAMAR_EVIDENCE=%q, not %q", got, dir)
	}
	if args := fk.get(t, "args-1"); !strings.Contains(args, "--add-dir\n"+dir+"\n") {
		t.Errorf("the implementing agent cannot reach its folder: %s", args)
	}
	if prompt := fk.get(t, "prompt-1"); !strings.Contains(prompt, "KAMAR_EVIDENCE, "+dir+",") {
		t.Errorf("the implementing agent is not told of its folder:\n%s", prompt)
	}
	for _, n := range []string{"1", "2"} {
		if prompt := fk.get(t, "prompt-"+n); !strings.Contains(prompt, "before/run-01.txt becomes before-run-01.txt") {
			t.Errorf("agent %s is not told its subfolders are flattened:\n%s", n, prompt)
		}
	}
	if got := fk.get(t, "evidence-2"); got != dir {
		t.Errorf("the agent trying the change got KAMAR_EVIDENCE=%q, not %q", got, dir)
	}
	if args := fk.get(t, "args-2"); !strings.Contains(args, "--add-dir\n"+dir+"\n") {
		t.Errorf("the trial cannot reach its folder: %s", args)
	}
	if strings.HasPrefix(dir, r.Worktree.Dir) || !strings.HasPrefix(dir, f.Data) {
		t.Errorf("the evidence is in %s, with the worktree in %s", dir, r.Worktree.Dir)
	}
	rd := r.Rounds[0]
	var names []string
	for _, e := range rd.Evidence {
		names = append(names, e.Name+":"+e.Kind)
	}
	if !rd.Tried || strings.Join(names, " ") != "events.jsonl:log go-test.txt:log home.png:image log.md:log more-runs-run-01.txt:log uptime.log:log walk.webm:video" ||
		len(rd.Dropped) != 2 || rd.Dropped[1] != "walk.webm: past what kamar's server keeps of the task's evidence" ||
		strings.Join(rd.Flattened, "; ") != "more/runs/run-01.txt: kept as more-runs-run-01.txt" {
		t.Errorf("evidence = %v, dropped = %v, flattened = %v", names, rd.Dropped, rd.Flattened)
	}
	if _, err := os.Stat(filepath.Join(dir, "trace.zip")); !os.IsNotExist(err) {
		t.Errorf("what may not be evidence stays: %v", err)
	}
	for _, name := range []string{"log.md", "go-test.txt", "more-runs-run-01.txt", "events.jsonl"} {
		if log, _ := os.ReadFile(filepath.Join(dir, name)); len(log) == 0 || strings.Contains(string(log), "sk-live-123") {
			t.Errorf("%s keeps a secret, or is gone: %q", name, log)
		}
	}
	if len(told) != 1 || told[0] != dir {
		t.Errorf("OnEvidence heard %v", told)
	}
	review := fk.get(t, "prompt-3")
	for _, want := range []string{dir, "- home.png (image", "- walk.webm (video", "- go-test.txt (log", "- uptime.log (log",
		"opened the pager and paged twice",
		"whether the evidence shows", "trace.zip: binary", "- events.jsonl (log", "- more-runs-run-01.txt (log", "more/runs/run-01.txt: kept as more-runs-run-01.txt"} {
		if !strings.Contains(review, want) {
			t.Errorf("the reviewer's prompt lacks %q:\n%s", want, review)
		}
	}
	if args := fk.get(t, "args-3"); !strings.Contains(args, "--add-dir\n"+dir+"\n") {
		t.Errorf("the reviewer cannot read the evidence: %s", args)
	}
}

func TestTheReviewerFlagsATrialWithoutEvidence(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	f := fk.factory(t, true)
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Fix the pager", Verify: "make dev",
		Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}})
	if err != nil {
		t.Fatal(err)
	}
	review := fk.get(t, "prompt-3")
	if !strings.Contains(review, EvidenceDir(f.Data, r.ID, 1)) || !strings.Contains(review, "it is empty. Say so as a finding") {
		t.Errorf("the reviewer's prompt:\n%s", review)
	}
}

func TestNoTrialNoEvidence(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: src, Text: "Fix the pager",
		Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Rounds[0].Tried || strings.Contains(fk.get(t, "prompt-2"), "evidence") {
		t.Errorf("a repository without verify asks for evidence: %+v", r.Rounds[0])
	}
}

func TestWhatTheAgentLeavesWithoutATrialIsKept(t *testing.T) {
	src := source(t)
	fk := newFake(t)
	fk.set(t, "implementer", `n=$(cat "`+fk.state+`/count")
if [ "$n" = 1 ]; then printf 'FAIL before, key sk-live-123\n' > "$KAMAR_EVIDENCE/before.txt"; printf 'PK\003\004\000' > "$KAMAR_EVIDENCE/a.zip"; fi
echo change >> work.txt && git add work.txt && git commit --quiet -m work
`)
	fk.set(t, "verdict-1", "major")
	f := fk.factory(t, true)
	r, err := f.Run(context.Background(), Task{Source: src, Text: "Fix the pager",
		Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}, Secrets: map[string]string{"KEY": "sk-live-123"}})
	if err != nil {
		t.Fatal(err)
	}
	first := r.Rounds[0]
	if first.Tried || len(first.Evidence) != 1 || first.Evidence[0].Name != "before.txt" || first.Evidence[0].Kind != "log" ||
		len(first.Dropped) != 1 || !strings.Contains(first.Dropped[0], "a.zip: binary") {
		t.Errorf("the first round's evidence = %+v, dropped = %v", first.Evidence, first.Dropped)
	}
	dir := EvidenceDir(f.Data, r.ID, 1)
	if log, _ := os.ReadFile(filepath.Join(dir, "before.txt")); !strings.Contains(string(log), "FAIL before") || strings.Contains(string(log), "sk-live-123") {
		t.Errorf("before.txt = %q", log)
	}
	if len(r.Rounds) < 2 || len(r.Rounds[1].Evidence) != 0 {
		t.Errorf("the next round carries the first one's evidence: %+v", r.Rounds)
	}
}

func TestEvidenceKeepsItsTypesAndSizes(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"a.png": strings.Repeat("\x00", 10), "b.JPG": strings.Repeat("\x00", 10),
		"c.mp4": strings.Repeat("\x00", 30), "d.json": "{}\n", "d.txt": "", "d.LOG": "", "e.svg": "<svg/>", "f.html": "<b>x</b>",
		".hidden.png": "x", "g.webm": strings.Repeat("\x00", 60), "h.zip": "PK\x03\x04\x00", "i.txt": "caf\xe9"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	os.Symlink("/etc/passwd", filepath.Join(dir, "link.md"))
	kept, dropped := Evidence(dir, 75)
	var names []string
	var total int64
	for _, f := range kept {
		names = append(names, f.Name+":"+f.Kind)
		total += f.Size
	}
	if strings.Join(names, " ") != "a.png:image b.JPG:image c.mp4:video d.LOG:log d.json:log d.txt:log e.svg:log f.html:log" || total != 67 {
		t.Errorf("kept %v, %d bytes", names, total)
	}
	joined := strings.Join(dropped, "\n")
	for _, want := range []string{"h.zip: binary, and only images (png, jpg), videos (webm, mp4) and text files are kept", "i.txt: binary",
		".hidden.png: only names", "g.webm: 1 KB", "past the 200 MB", "link.md: not a file"} {
		if !strings.Contains(joined, want) {
			t.Errorf("dropped lacks %q:\n%s", want, joined)
		}
	}
	big := filepath.Join(t.TempDir(), "big.mp4")
	f, _ := os.Create(big)
	f.Truncate(EvidenceFileMax + 1)
	f.Close()
	if kept, dropped := Evidence(filepath.Dir(big), EvidenceTaskMax); len(kept) != 0 || len(dropped) != 1 || !strings.Contains(dropped[0], "more than the 100 MB") {
		t.Errorf("a file too big: %v %v", kept, dropped)
	}
}

func TestAnyTextFileIsALog(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"events.jsonl":  `{"organization_name":"Acme","key":"sk-live-123"}` + "\n",
		"events.ndjson": "{}\n{}\n",
		"rows.csv":      "a,b\n1,2\n",
		"config.yaml":   "key: sk-live-123\n",
		"page.html":     "<script>alert(1)</script>",
		"change.diff":   "--- a\n+++ b\n",
		"query.sql":     "select 1;\n",
		"README":        "sin extensión, ñ y 日本語\n",
		"trace.har":     strings.Repeat("{\"log\":\"ü\"}", 10000),
		"core":          "\x7fELF\x02\x01\x01\x00",
		"latin1.txt":    "ma\xf1ana",
		"cut.txt":       "\xe6\x97",
	}
	for name, body := range files {
		write(t, filepath.Join(dir, name), body)
	}
	kept, dropped, _ := keepEvidence(dir, EvidenceTaskMax, map[string]string{"KEY": "sk-live-123"})
	var names []string
	for _, f := range kept {
		names = append(names, f.Name+":"+f.Kind)
	}
	if strings.Join(names, " ") != "README:log change.diff:log config.yaml:log events.jsonl:log events.ndjson:log page.html:log query.sql:log rows.csv:log trace.har:log" {
		t.Errorf("kept %v", names)
	}
	if strings.Join(dropped, "\n") != "core: "+binary+"\ncut.txt: "+binary+"\nlatin1.txt: "+binary {
		t.Errorf("dropped %q", dropped)
	}
	for _, name := range []string{"core", "latin1.txt", "cut.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("the binary %s stays: %v", name, err)
		}
	}
	for _, name := range []string{"events.jsonl", "config.yaml"} {
		if log, _ := os.ReadFile(filepath.Join(dir, name)); strings.Contains(string(log), "sk-live-123") || !strings.Contains(string(log), "[secret KEY]") {
			t.Errorf("%s = %q", name, log)
		}
	}
}

func TestTextIsReadAPieceAtATime(t *testing.T) {
	// A rune cut by the end of one 64 KB piece is whole once the next one comes.
	body := strings.Repeat("a", 64<<10-1) + "日本" + strings.Repeat("ü", 70<<10)
	if !isText(iotest.OneByteReader(strings.NewReader(body))) || !isText(strings.NewReader(body)) {
		t.Error("UTF-8 text across pieces is not text")
	}
	if isText(strings.NewReader(body+"\x00")) || isText(strings.NewReader(body[:len(body)-1])) {
		t.Error("a null byte or a cut rune at the end is text")
	}
}

func TestATaskKeepsAtMostItsShareOfEvidence(t *testing.T) {
	data := t.TempDir()
	for round, n := range map[int]int64{1: 90 << 20, 2: 70 << 20} {
		dir := EvidenceDir(data, "t1", round)
		os.MkdirAll(dir, 0o700)
		f, _ := os.Create(filepath.Join(dir, "walk.mp4"))
		f.Truncate(n)
		f.Close()
	}
	if left := EvidenceLeft(data, "t1", 3); left != 40<<20 {
		t.Errorf("left = %d MB", left>>20)
	}
	if left := EvidenceLeft(data, "t1", 1); left != 130<<20 {
		t.Errorf("left besides round 1 = %d MB", left>>20)
	}
}

func TestThePullRequestSaysWhatWasVerifiedAndLinksTheTask(t *testing.T) {
	r := doneReport()
	r.Rounds[0].Agent.Text = "Added x.\nVerified: opened the page; it says hello."
	r.Rounds[0].Verified = "opened the page; it says hello."
	pr := Factory{Address: func() string { return "https://kamar.example.com/" }}.PullRequest(r, Task{Text: "Add x"}, false)
	for _, want := range []string{"## What the agent says\n\nAdded x.\n", "## Verified\n\nopened the page; it says hello.",
		"in kamar: https://kamar.example.com/tasks/ab12"} {
		if !strings.Contains(pr.Body, want) {
			t.Errorf("the body lacks %q:\n%s", want, pr.Body)
		}
	}
	if strings.Count(pr.Body, "it says hello") != 1 || strings.Contains(pr.Body, ".png") {
		t.Errorf("the body:\n%s", pr.Body)
	}
	if body := (Factory{}).PullRequest(r, Task{Text: "Add x"}, false).Body; strings.Contains(body, "/tasks/") {
		t.Errorf("without an address, the body links:\n%s", body)
	}
	es := prBody(r, Task{Text: "Añade x"}, "español", "https://k.example", nil)
	if !strings.Contains(es, "## Verificado") || !strings.Contains(es, "en kamar: https://k.example/tasks/ab12") {
		t.Errorf("in Spanish:\n%s", es)
	}
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestEvidenceInSubfoldersIsFlattened(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "before", "run-01.txt"), "FAIL with sk-live-123\n")
	write(t, filepath.Join(dir, "by-package", "factory", "run-02.log"), "ok\n")
	write(t, filepath.Join(dir, "log.md"), "# Log\n")
	kept, dropped, flattened := keepEvidence(dir, EvidenceTaskMax, map[string]string{"KEY": "sk-live-123"})
	var names []string
	for _, f := range kept {
		names = append(names, f.Name+":"+f.Kind)
	}
	if strings.Join(names, " ") != "before-run-01.txt:log by-package-factory-run-02.log:log log.md:log" || len(dropped) != 0 {
		t.Errorf("kept %v, dropped %v", names, dropped)
	}
	if strings.Join(flattened, "\n") != "before/run-01.txt: kept as before-run-01.txt\nby-package/factory/run-02.log: kept as by-package-factory-run-02.log" {
		t.Errorf("flattened %q", flattened)
	}
	if log, _ := os.ReadFile(filepath.Join(dir, "before-run-01.txt")); !strings.Contains(string(log), "FAIL with") || strings.Contains(string(log), "sk-live-123") {
		t.Errorf("before-run-01.txt = %q", log)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() {
			t.Errorf("the subfolder %s stays", e.Name())
		}
	}
}

func TestFlattenedEvidenceKeepsTheRules(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a", "trace.zip"), "PK\x03\x04\x00")
	write(t, filepath.Join(dir, "b", "walk.mp4"), strings.Repeat("v", 50))
	write(t, filepath.Join(dir, "c", "out.txt"), strings.Repeat("o", 20))
	kept, dropped, flattened := keepEvidence(dir, 30, nil)
	if len(kept) != 1 || kept[0].Name != "c-out.txt" || len(flattened) != 1 {
		t.Errorf("kept %+v, flattened %v", kept, flattened)
	}
	joined := strings.Join(dropped, "\n")
	for _, want := range []string{"a/trace.zip: binary", "b/walk.mp4: 1 KB, past the 200 MB"} {
		if !strings.Contains(joined, want) {
			t.Errorf("dropped lacks %q:\n%s", want, joined)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("the folder keeps %d entries", len(entries))
	}
	big := t.TempDir()
	write(t, filepath.Join(big, "sub", "keep.txt"), "")
	g, _ := os.Create(filepath.Join(big, "sub", "big.mp4"))
	g.Truncate(EvidenceFileMax + 1)
	g.Close()
	if kept, dropped, _ := keepEvidence(big, EvidenceTaskMax, nil); len(kept) != 1 || len(dropped) != 1 || !strings.HasPrefix(dropped[0], "sub/big.mp4: ") ||
		!strings.Contains(dropped[0], "more than the 100 MB") {
		t.Errorf("a file too big in a subfolder: %v %v", kept, dropped)
	}
}

func TestFlattenedNamesDoNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a-b.txt"), "top")
	write(t, filepath.Join(dir, "a", "b.txt"), "a/b")
	write(t, filepath.Join(dir, "a-b", ".keep"), "")
	write(t, filepath.Join(dir, "x", "y-z.txt"), "x/y-z")
	write(t, filepath.Join(dir, "x-y", "z.txt"), "x-y/z")
	kept, _, flattened := keepEvidence(dir, EvidenceTaskMax, nil)
	got := map[string]string{}
	for _, f := range kept {
		b, _ := os.ReadFile(filepath.Join(dir, f.Name))
		got[f.Name] = string(b)
	}
	want := map[string]string{"a-b.txt": "top", "a-b-2.txt": "a/b", "x-y-z.txt": "x/y-z", "x-y-z-2.txt": "x-y/z"}
	if len(got) != len(want) {
		t.Errorf("kept %v", got)
	}
	for name, body := range want {
		if got[name] != body {
			t.Errorf("%s = %q, want %q (kept %v)", name, got[name], body, got)
		}
	}
	if len(flattened) != 3 {
		t.Errorf("flattened %v", flattened)
	}
}

func TestFlatteningDoesNotFollowLinks(t *testing.T) {
	outside := t.TempDir()
	write(t, filepath.Join(outside, "secret.txt"), "outside")
	dir := t.TempDir()
	write(t, filepath.Join(dir, "sub", "ok.txt"), "ok")
	os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "sub", "link.txt"))
	os.Symlink(outside, filepath.Join(dir, "sub", "out"))
	os.Symlink(outside, filepath.Join(dir, "away"))
	kept, dropped, _ := keepEvidence(dir, EvidenceTaskMax, nil)
	if len(kept) != 1 || kept[0].Name != "sub-ok.txt" {
		t.Errorf("kept %+v", kept)
	}
	joined := strings.Join(dropped, "\n")
	for _, want := range []string{"sub/link.txt: not a file", "sub/out: not a file", "away: not a file"} {
		if !strings.Contains(joined, want) {
			t.Errorf("dropped lacks %q:\n%s", want, joined)
		}
	}
	if b, err := os.ReadFile(filepath.Join(outside, "secret.txt")); err != nil || string(b) != "outside" {
		t.Errorf("what is outside the folder changed: %q, %v", b, err)
	}
}

func TestKeptEvidenceDoesNotReadTheFilesAgain(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "home.png"), "png")
	write(t, filepath.Join(dir, "events.jsonl"), "{}\n")
	write(t, filepath.Join(dir, "unreadable.log"), "secret")
	os.Chmod(filepath.Join(dir, "unreadable.log"), 0o200)
	write(t, filepath.Join(dir, ".upload-123"), "half")
	var names []string
	for _, f := range KeptEvidence(dir) {
		names = append(names, f.Name+":"+f.Kind)
	}
	if strings.Join(names, " ") != "events.jsonl:log home.png:image unreadable.log:log" {
		t.Errorf("kept %v", names)
	}
}

func TestALongNameIsCut(t *testing.T) {
	dir := t.TempDir()
	orig := "flujos/capturas/20261122-131411-404-entrar-ir-dashboard-ai-agent-workflows-6b02ea9eb5a586132c62aba6-esperar-captura.webm"
	write(t, filepath.Join(dir, orig), "video")
	kept, dropped, flattened := keepEvidence(dir, EvidenceTaskMax, nil)
	if len(kept) != 1 || len(dropped) != 0 || len(flattened) != 1 {
		t.Fatalf("kept %+v, dropped %v, flattened %v", kept, dropped, flattened)
	}
	name := kept[0].Name
	t.Logf("%s kept as %s (%d)", orig, name, len(name))
	if !EvidenceName(name) || len(name) > 100 || kept[0].Kind != "video" || !strings.HasSuffix(name, "-esperar-captura-"+name[len(name)-13:len(name)-5]+".webm") ||
		!strings.HasPrefix(name, "flujos-capturas-20261122-131411") {
		t.Errorf("kept as %q", name)
	}
	if flattened[0] != orig+": kept as "+name {
		t.Errorf("flattened %q", flattened)
	}
	if again := fitName(strings.ReplaceAll(orig, "/", "-"), orig); again != name {
		t.Errorf("the name is not stable: %q, then %q", name, again)
	}
	rd := Round{Evidence: kept, Flattened: flattened}
	if got := evidenceNameOf(orig, dir, flattenedNames(rd)); got != name {
		t.Errorf("citing %s finds %q", orig, got)
	}
}

func TestLongNamesAlikeDoNotClash(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("paso-largo-", 12)
	write(t, filepath.Join(dir, long+"uno.txt"), "uno")
	write(t, filepath.Join(dir, long+"dos.txt"), "dos")
	write(t, filepath.Join(dir, "sub", long+"uno.txt"), "sub uno")
	kept, dropped, flattened := keepEvidence(dir, EvidenceTaskMax, nil)
	if len(kept) != 3 || len(dropped) != 0 || len(flattened) != 3 {
		t.Fatalf("kept %+v, dropped %v, flattened %v", kept, dropped, flattened)
	}
	got := map[string]string{}
	for _, f := range kept {
		b, _ := os.ReadFile(filepath.Join(dir, f.Name))
		got[string(b)] = f.Name
		t.Logf("%s: %q", f.Name, b)
		if !EvidenceName(f.Name) || !strings.HasSuffix(f.Name, ".txt") {
			t.Errorf("kept as %q", f.Name)
		}
	}
	if len(got) != 3 || got["uno"] == got["dos"] || got["uno"] == got["sub uno"] {
		t.Errorf("kept %v", got)
	}
	for _, f := range flattened {
		t.Log(f)
	}
}

func TestANameWithOddCharactersIsFixed(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "¿captura del menú? (1).png"), "png")
	write(t, filepath.Join(dir, "_salida tests.txt"), "ok\n")
	write(t, filepath.Join(dir, ".oculto.txt"), "no")
	kept, dropped, flattened := keepEvidence(dir, EvidenceTaskMax, nil)
	names := map[string]string{}
	for _, f := range kept {
		names[f.Kind] = f.Name
		if !EvidenceName(f.Name) {
			t.Errorf("kept as %q", f.Name)
		}
	}
	t.Logf("kept %+v\ndropped %v\nflattened %v", kept, dropped, flattened)
	if len(kept) != 2 || !strings.HasPrefix(names["image"], "captura-del-men-1-") || !strings.HasSuffix(names["image"], ".png") ||
		!strings.HasPrefix(names["log"], "salida-tests-") || !strings.HasSuffix(names["log"], ".txt") {
		t.Errorf("kept %+v", kept)
	}
	if len(flattened) != 2 || !strings.Contains(strings.Join(flattened, "\n"), "¿captura del menú? (1).png: kept as "+names["image"]) {
		t.Errorf("flattened %v", flattened)
	}
	if len(dropped) != 1 || !strings.HasPrefix(dropped[0], ".oculto.txt: only names") {
		t.Errorf("dropped %v", dropped)
	}
}

func TestARenamedFileOfAKindNotKeptIsStillDropped(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, strings.Repeat("traza-", 20)+"playwright.zip"), "PK\x03\x04\x00")
	write(t, filepath.Join(dir, "sub", "mi traza.bin"), "\x00\x01")
	kept, dropped, flattened := keepEvidence(dir, EvidenceTaskMax, nil)
	t.Logf("kept %+v\ndropped %v\nflattened %v", kept, dropped, flattened)
	if len(kept) != 0 || len(flattened) != 0 || len(dropped) != 2 {
		t.Fatalf("kept %+v, dropped %v, flattened %v", kept, dropped, flattened)
	}
	joined := strings.Join(dropped, "\n")
	for _, want := range []string{strings.Repeat("traza-", 20) + "playwright.zip: binary", "sub/mi traza.bin: binary"} {
		if !strings.Contains(joined, want) {
			t.Errorf("dropped lacks %q:\n%s", want, joined)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("the folder keeps %d entries", len(entries))
	}
}

func TestFitName(t *testing.T) {
	for _, name := range []string{"ok.txt", strings.Repeat("a", 100)} {
		if got := fitName(name, name); got != name {
			t.Errorf("fitName(%q) = %q", name, got)
		}
	}
	for _, name := range []string{"???", "...", strings.Repeat("a", 101), "x." + strings.Repeat("e", 200), "a b.tar gz"} {
		got := fitName(name, name)
		t.Logf("%q -> %q", name, got)
		if !EvidenceName(got) || len(got) > fitMax {
			t.Errorf("fitName(%q) = %q", name, got)
		}
	}
}

func TestWhatIsInAHiddenFolderIsNotKept(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, ".auth", "state.json"), `{"cookies":[]}`)
	write(t, filepath.Join(dir, "sub", ".cache", "session.txt"), "token")
	write(t, filepath.Join(dir, "sub", ".env"), "KEY=1")
	write(t, filepath.Join(dir, "sub", "ok.txt"), "ok")
	kept, dropped, flattened := keepEvidence(dir, EvidenceTaskMax, nil)
	t.Logf("kept %+v\ndropped %v\nflattened %v", kept, dropped, flattened)
	if len(kept) != 1 || kept[0].Name != "sub-ok.txt" || len(flattened) != 1 {
		t.Errorf("kept %+v, flattened %v", kept, flattened)
	}
	joined := strings.Join(dropped, "\n")
	for _, want := range []string{".auth/state.json: only names", "sub/.cache/session.txt: only names", "sub/.env: only names"} {
		if !strings.Contains(joined, want) {
			t.Errorf("dropped lacks %q:\n%s", want, joined)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("the folder keeps %d entries", len(entries))
	}
}

func TestThePullRequestLinksThePagesTheTaskPublished(t *testing.T) {
	r := Report{ID: "ab12", Rounds: []Round{{Number: 1}}}
	f := Factory{Address: func() string { return "https://k.example" }, Pages: func(id string) []PageLink {
		if id != "ab12" {
			return nil
		}
		return []PageLink{{Title: "The [plan]", URL: "https://k.example/next/pages/p1"}, {Title: "Chart", URL: "https://k.example/next/pages/p2"}}
	}}
	body := f.PullRequest(r, Task{Text: "Draw the plan"}, false).Body
	line := "The pages it published, in kamar: [The plan](https://k.example/next/pages/p1), [Chart](https://k.example/next/pages/p2)"
	if !strings.Contains(body, line) || !kamarFooter(line) {
		t.Errorf("the body:\n%s", body)
	}
	if body := (Factory{}).PullRequest(r, Task{Text: "Draw the plan"}, false).Body; strings.Contains(body, "pages it published") {
		t.Errorf("a task with no pages links some:\n%s", body)
	}
}

func TestATasksAgentGetsKamarsMCPForItsPages(t *testing.T) {
	for _, k := range []string{"KAMAR_DATA", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "WONG_BRAIN"} {
		t.Setenv(k, "")
	}
	t.Setenv("XDG_CONFIG_HOME", "/home/u/conf")
	f := Factory{Data: t.TempDir(), Kamar: "/bin/kamar"}
	path, err := f.writeMCP("ab12", Task{})
	if err != nil || path == "" {
		t.Fatalf("the config = %q, %v", path, err)
	}
	data, _ := os.ReadFile(path)
	var cfg struct {
		MCPServers map[string]struct {
			Command string
			Args    []string
			Env     map[string]string
		}
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	k := cfg.MCPServers[kamarMCP]
	if k.Command != "/bin/kamar" || strings.Join(k.Args, " ") != "mcp --task ab12" {
		t.Errorf("kamar's server = %+v", cfg)
	}
	// The agent starts it with its clean environment: these say which kamar it is.
	if k.Env["KAMAR_DATA"] != f.Data || k.Env["XDG_CONFIG_HOME"] != "/home/u/conf" || k.Env["WONG_BRAIN"] != "" || len(k.Env) != 2 {
		t.Errorf("kamar's server's environment = %v", k.Env)
	}
	allowed := mcpAllowed(nil, true)
	if !slices.Contains(allowed, "mcp__kamar__publish_page") || !slices.Contains(allowed, "mcp__kamar__get_page_comments") || len(allowed) != 2 {
		t.Errorf("allowed = %v", allowed)
	}
	if path, _ := (Factory{Data: t.TempDir()}).writeMCP("ab12", Task{}); path != "" {
		t.Errorf("without kamar's binary nor servers, a config: %s", path)
	}
}
