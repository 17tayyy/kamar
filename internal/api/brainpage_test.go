package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/wong/memory/graph"
	"github.com/17tayyy/wong/memory/shelfindex"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/store"
)

// brainKit is a kamar at historyNow whose brain has notes on the shelves of two projects, one of them with two, on the
// user's own, and on one of a repository kamar no longer has.
type brainKit struct{ *kit }

func setupBrain(t *testing.T) brainKit {
	t.Helper()
	k := brainKit{setupLists(t)}
	k.at(historyNow)
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Strange.Zone = "UTC"
		c.Repos = []config.Repo{{Source: listSource, Base: "main", Project: "Shop"}, {Source: webSource, Base: "main", Project: "Shop"}, {Source: docsSource, Base: "main"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	k.file("remotes.yaml", "acme/api: {project: backend}\nacme/web: {project: frontend}\nacme/docs: {project: manual}\nacme/gone: {project: old}\n", "laptop", "push", historyNow.AddDate(0, 0, -30))
	return k
}

// file writes a file of the brain as if at that moment.
func (k brainKit) file(path, content, machine, op string, at time.Time) string {
	k.t.Helper()
	base := ""
	if f, err := k.s.Store.BrainFile(path); err == nil {
		base = f.Sha
	}
	var data []byte
	if content != "" {
		data = []byte(content)
	}
	sha, err := k.s.Store.PutBrain(path, data, base, machine, op)
	if err != nil {
		k.t.Fatal(err)
	}
	k.dated(at)
	return sha
}

// dated has the latest version of the brain, with those of its operation, be of that moment.
func (k brainKit) dated(at time.Time) {
	k.t.Helper()
	stamp := at.UTC().Format(time.RFC3339)
	for _, q := range []string{
		`UPDATE brain_files SET updated_at = ? WHERE path IN (SELECT path FROM brain_history WHERE seq = (SELECT MAX(seq) FROM brain_history))`,
		`UPDATE brain_history SET at = ? WHERE seq = (SELECT MAX(seq) FROM brain_history) OR op LIKE '%:%' AND op = (SELECT op FROM brain_history ORDER BY seq DESC LIMIT 1)`,
	} {
		if _, err := k.s.Store.DB().Exec(q, stamp); err != nil {
			k.t.Fatal(err)
		}
	}
}

func brainNote(name, description, kind, body, more string) string {
	if kind != "" {
		kind = "kind: " + kind + "\n"
	}
	return "---\nname: " + name + "\ndescription: " + description + "\n" + kind + more + "---\n\n" + body + "\n"
}

// note writes a note named after its path on a computer, days before now.
func (k brainKit) note(path, kind, body, more string, days int) {
	k.t.Helper()
	name := strings.TrimSuffix(path[strings.LastIndexByte(path, '/')+1:], ".md")
	k.file(path, brainNote(name, "About "+name, kind, body, more), "laptop", "push", historyNow.AddDate(0, 0, -days))
}

func (k brainKit) fill() {
	k.note("me/short.md", "preference", "Keep it short. Always.", "", 1)
	k.note("me/typed.md", "", "Untyped but told by Claude.", "metadata:\n  type: feedback\n", 2)
	k.note("projects/backend/limit.md", "pitfall", "The store reads 100 rows an hour.", "", 0)
	k.note("projects/backend/cents.md", "decision", "Prices go in cents.", "", 1)
	k.note("projects/frontend/cache.md", "pitfall", "The cache lasts a day.", "", 1)
	k.note("projects/frontend/people.md", "reference", "Who to ask.", "", 5)
	k.note("projects/manual/words.md", "reference", "Words to avoid.", "", 3)
	k.note("projects/old/legacy.md", "pitfall", "The cache of before.", "", 4)
	k.note("projects/nowhere/lost.md", "project", "Nobody has it.", "", 6)
	k.note("projects/backend/archive/dusty.md", "pitfall", "A cache nobody uses.", "", 7)
	k.note("projects/backend/home.md", "pitfall", "A cache at home.", "visibility: local\n", 0)
}

func (k brainKit) brain(query string) brainView {
	k.t.Helper()
	code, body := k.do("GET", "/api/brain"+query, "")
	var v brainView
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the brain%s = %d %s", query, code, body)
	}
	return v
}

func (k brainKit) open(ref string) brainNoteView {
	k.t.Helper()
	code, body := k.do("GET", "/api/brain/note?ref="+url.QueryEscape(ref), "")
	var v brainNoteView
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil || v.Path == "" {
		k.t.Fatalf("the note %s = %d %s", ref, code, body)
	}
	return v
}

func (v brainView) paths() string {
	var out []string
	for _, d := range v.Days {
		out = append(out, "|"+d.Day+fmt.Sprint(d.Notes))
		for _, r := range d.Rows {
			out = append(out, r.Path[strings.LastIndexByte(r.Path, '/')+1:len(r.Path)-3])
		}
	}
	for _, r := range v.Rows {
		out = append(out, r.Path[strings.LastIndexByte(r.Path, '/')+1:len(r.Path)-3])
	}
	return strings.Join(out, " ")
}

func (v brainView) cards() string {
	var out []string
	for _, c := range v.Cards {
		out = append(out, fmt.Sprintf("%s%s:%d", c.Place, c.Project, c.Notes))
	}
	return strings.Join(out, " ")
}

func (k brainKit) shown(task string, at time.Time, marks ...store.NoteMark) {
	k.t.Helper()
	for i := range marks {
		marks[i].Task, marks[i].At = task, at
	}
	if err := k.s.Store.SetNoteMarks(task, marks); err != nil {
		k.t.Fatal(err)
	}
}

func TestTheNumbersOfTheBrainWithEachFilter(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	k.shown("t1", historyNow.AddDate(0, 0, -3), store.NoteMark{Path: "projects/backend/limit.md", Kind: "shown"}, store.NoteMark{Path: "projects/backend/limit.md", Kind: "helped"},
		store.NoteMark{Path: "me/short.md", Kind: "shown"})
	k.shown("t2", historyNow.AddDate(0, 0, -2), store.NoteMark{Path: "projects/backend/limit.md", Kind: "shown"})
	if err := k.s.Store.AddNoteReads([]store.NoteRead{{At: historyNow.AddDate(0, 0, -20), Path: "me/short.md", Via: "index"}}); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]struct {
		notes, used int
		kinds       brainKinds
		cards       string
	}{
		"":                              {9, 3, brainKinds{3, 1, 2, 3}, "me:2 projectShop:4 projectdocs:1 others:2"},
		"?project=Shop":                 {4, 2, brainKinds{2, 1, 0, 1}, "projectShop:4"},
		"?project=docs":                 {1, 0, brainKinds{0, 0, 0, 1}, "projectdocs:1"},
		"?card=me":                      {2, 1, brainKinds{0, 0, 2, 0}, "me:2 projectShop:4 projectdocs:1 others:2"},
		"?card=Shop":                    {4, 2, brainKinds{2, 1, 0, 1}, "me:2 projectShop:4 projectdocs:1 others:2"},
		"?card=others":                  {2, 0, brainKinds{1, 0, 0, 1}, "me:2 projectShop:4 projectdocs:1 others:2"},
		"?kind=pitfall":                 {3, 2, brainKinds{3, 1, 2, 3}, "me:2 projectShop:4 projectdocs:1 others:2"},
		"?kind=pitfall&card=others":     {1, 0, brainKinds{1, 0, 0, 1}, "me:2 projectShop:4 projectdocs:1 others:2"},
		"?kind=other&project=Shop":      {1, 0, brainKinds{2, 1, 0, 1}, "projectShop:4"},
		"?limit=1":                      {9, 3, brainKinds{3, 1, 2, 3}, "me:2 projectShop:4 projectdocs:1 others:2"},
		"?q=cache":                      {2, 0, brainKinds{2, 0, 0, 0}, "me:2 projectShop:4 projectdocs:1 others:2"},
		"?q=cache&project=Shop&limit=1": {1, 0, brainKinds{1, 0, 0, 0}, "projectShop:4"},
	} {
		v := k.brain(query)
		if v.Notes != want.notes || v.Used != want.used || v.Kinds != want.kinds || v.cards() != want.cards || v.Since != "2026-12-19" || v.Today != historyNow.Format(time.DateOnly) || !v.Learns {
			t.Errorf("the brain%s has %d notes, used %d since %s, %+v, %s", query, v.Notes, v.Used, v.Since, v.Kinds, v.cards())
		}
	}
	for _, bad := range []string{"?project=nope", "?card=x", "?kind=client", "?limit=0", "?after=x", "?q=a&after=x", "?card=me&project=Shop", "?archived=1"} {
		if code, body := k.do("GET", "/api/brain"+bad, ""); code != http.StatusBadRequest {
			t.Errorf("the brain%s = %d %s", bad, code, body)
		}
	}
}

func TestACardSaysWhatItsShelvesAreAbout(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	index := func(shelf string, topics ...shelfindex.Topic) {
		k.file("projects/"+shelf+"/MEMORY.md", shelfindex.WithMap("", shelfindex.MapOf(topics, 4000)), "librarian", "librarian-map:1", historyNow)
	}
	index("backend", shelfindex.Topic{Name: "store", Summary: "s", Notes: 5}, shelfindex.Topic{Name: "prices", Summary: "p", Notes: 4}, shelfindex.Topic{Name: "mail", Summary: "m", Notes: 1})
	index("frontend", shelfindex.Topic{Name: "looks", Summary: "l", Notes: 3}, shelfindex.Topic{Name: "mail", Summary: "m", Notes: 5})
	about := map[string]string{}
	for _, c := range k.brain("").Cards {
		about[c.Place+c.Project] = strings.Join(c.About, ",")
	}
	if about["projectShop"] != "mail,store,prices" || about["others"] != "" || about["me"] != "" {
		t.Errorf("%v", about)
	}
	// A shelf named as a project is not its own when remotes.yaml gives it to another repository.
	k.note("projects/docs/x.md", "pitfall", "Text.", "", 0)
	if v := k.brain(""); v.cards() != "me:2 projectShop:4 projectdocs:1 others:3" {
		t.Errorf("%s", v.cards())
	}
}

func TestTheDaysOfTheBrain(t *testing.T) {
	k := setupBrain(t)
	for i := range 25 {
		k.file(fmt.Sprintf("projects/manual/first-%02d.md", i), brainNote(fmt.Sprintf("first-%02d", i), "First", "pitfall", "Text.", ""), "workstation", "push", historyNow.AddDate(0, 0, -40).Add(time.Duration(i)*time.Second))
	}
	k.fill()
	v := k.brain("?limit=9")
	if got := v.paths(); got != "|2026-12-221 limit |2026-12-213 cache cents short |2026-12-201 typed |2026-12-191 words |2026-12-181 legacy |2026-12-171 people |2026-12-161 lost" {
		t.Errorf("%s", got)
	}
	r := v.Days[0].Rows[0]
	if r.Title != "About limit" || r.Says != "The store reads 100 rows an hour." || r.Kind != "pitfall" || r.Place != "project" || r.Project != "Shop" || r.Day != "2026-12-22" {
		t.Errorf("%+v", r)
	}
	before := k.brain("?limit=9&after=" + url.QueryEscape(v.Next))
	if len(before.Days) != 1 || !before.Days[0].Before || before.Days[0].Notes != 25 || before.Days[0].Day != "" || before.Days[0].Rows[0].Day != "" || !before.Days[0].Rows[0].At.IsZero() {
		t.Errorf("the notes of a computer just connected: %+v", before.Days)
	}
	// Its text gives one of them a day; its tags do not.
	k.file("projects/manual/first-03.md", brainNote("first-03", "First, retitled", "pitfall", "Text.", "tags: [x]\n"), "workstation", "push", historyNow)
	k.file("projects/manual/first-04.md", brainNote("first-04", "First", "pitfall", "New text.", ""), "workstation", "push", historyNow)
	if v := k.brain("?limit=2"); v.paths() != "|2026-12-222 first-04 limit" {
		t.Errorf("%s", v.paths())
	}
	if n := k.open("first-03"); !n.Before || n.Day != "" || n.Title != "First, retitled" || n.Origin == nil || n.Origin.Machine != "workstation" || n.Origin.Day != "" {
		t.Errorf("%+v %+v", n.brainRow, n.Origin)
	}
	// The days are those of the user's zone.
	if err := k.s.Config.Update(func(c *config.Config) error { c.Strange.Zone = "Pacific/Auckland"; return nil }); err != nil {
		t.Fatal(err)
	}
	if day := k.brain("?limit=1").Days[0].Day; day != "2026-12-23" {
		t.Errorf("in Auckland it is %s", day)
	}
}

// Whoever goes on asking for rows gets each once, whatever comes in meanwhile.
func TestTheRowsOfTheBrainGoOnWhileNotesComeIn(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	all := strings.Fields(k.brain("").paths())
	for _, query := range []string{"?limit=2", "?limit=2&q=about"} {
		var want, got []string
		for _, w := range all {
			if !strings.HasPrefix(w, "|") {
				want = append(want, w)
			}
		}
		if strings.Contains(query, "q=") {
			want = strings.Fields(k.brain("?q=about").paths())
		}
		v := k.brain(query)
		for i := 0; ; i++ {
			for _, w := range strings.Fields(v.paths()) {
				if !strings.HasPrefix(w, "|") {
					got = append(got, w)
				}
			}
			if v.Next == "" || i > 20 {
				break
			}
			k.note(fmt.Sprintf("projects/backend/new-%d-%d.md", len(query), i), "pitfall", "About about about.", "", 0)
			v = k.brain(query + "&after=" + url.QueryEscape(v.Next))
		}
		if !slices.Equal(got, want) || len(want) < 9 {
			t.Errorf("%s gave\n%v\nand not\n%v", query, got, want)
		}
		for i := 0; ; i++ {
			p := fmt.Sprintf("projects/backend/new-%d-%d.md", len(query), i)
			if _, err := k.s.Store.BrainFile(p); err != nil {
				break
			}
			k.file(p, "", "laptop", "remove", historyNow)
		}
	}
}

func TestTheBrainAnswersWordsWithTheArchivedApart(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	v := k.brain("?q=" + url.QueryEscape("cache lasts"))
	if v.Rows[0].Path != "projects/frontend/cache.md" || v.Notes != 2 || v.Days != nil {
		t.Errorf("%d: %s", v.Notes, v.paths())
	}
	if v.Archived == nil || v.Archived.Notes != 1 || v.Archived.Rows[0].Path != "projects/backend/archive/dusty.md" || !v.Archived.Rows[0].Archived {
		t.Errorf("archived: %+v", v.Archived)
	}
	if v := k.brain("?q=cach"); v.Notes != 2 || v.Archived.Notes != 1 {
		t.Errorf("a word being typed finds %d and %d", v.Notes, v.Archived.Notes)
	}
	if v := k.brain("?q=cache&card=me"); v.Notes != 0 || v.Rows == nil || v.Archived.Notes != 0 {
		t.Errorf("%+v", v)
	}
	k.note("projects/backend/archive/dustier.md", "pitfall", "Another cache.", "", 7)
	first := k.brain("?q=cache&limit=1")
	next := k.brain("?q=cache&limit=1&archived=1&after=" + url.QueryEscape(first.Archived.Next))
	if first.Archived.Notes != 2 || len(next.Archived.Rows) != 1 || next.Archived.Rows[0].Path == first.Archived.Rows[0].Path || next.Archived.Next != "" || next.Rows != nil {
		t.Errorf("%+v then %+v", first.Archived, next.Archived)
	}
	if v := k.brain(""); v.Archived != nil || v.Notes != 9 || strings.Contains(v.paths(), "dust") {
		t.Errorf("with no words: %d %s", v.Notes, v.paths())
	}
}

func TestWhereANoteComesFrom(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	made := historyNow.AddDate(0, 0, -2)
	learned := func(task, path string, at time.Time) {
		t.Helper()
		if err := k.s.Store.SetLearned(task, []store.LearnedNote{{Name: "n", Shelf: "backend", Outcome: store.NoteKept, Path: path, At: at}}); err != nil {
			t.Fatal(err)
		}
	}
	k.ended("aaaa0001", store.Done, made, nil)
	for _, name := range []string{"found", "orphan", "unsaid"} {
		k.file("projects/backend/"+name+".md", brainNote(name, "About "+name, "pitfall", "Text of "+name+".", ""), "reviewer", "create:"+name, made)
	}
	learned("aaaa0001", "projects/backend/found.md", made)
	learned("aaaa0002", "projects/backend/orphan.md", made)
	learned("aaaa0003", "projects/backend/limit.md", historyNow)

	pull := func(number int, id, name, title string, byKamar, wrote bool, at time.Time) {
		t.Helper()
		p := "projects/backend/" + name + ".md"
		text := brainNote(name, title, "decision", "What "+title+" says.", "tags: [decisions]\nsources:\n  - https://github.com/acme/api/pull/4\n")
		op := "create:" + id
		outcome := "wrote the note " + p
		if !wrote {
			op, outcome = "reviewed:"+id, "rewrote the note "+p
			text += "\nSaid again on pull request " + fmt.Sprint(number) + ".\n"
		}
		k.file(p, text, "reviewer", op, at)
		prop, err := k.s.Store.Propose(store.Proposal{Why: "w", Items: []store.Item{{Kind: store.ItemNote, Shelf: "backend", Path: map[bool]string{false: p}[wrote], Note: text}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.Decide(prop.ID, store.Approved); err != nil {
			t.Fatal(err)
		}
		prop.Items[0].Kept, prop.Items[0].Outcome = true, outcome
		if err := k.s.Store.SetItems(prop.ID, prop.Items); err != nil {
			t.Fatal(err)
		}
		if _, err := k.s.Store.DB().Exec(`UPDATE proposals SET decided_at = ? WHERE id = ?`, at.Format(time.RFC3339), prop.ID); err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.AnswerPull(store.PullAnswer{Repo: "acme/api", Number: number, ID: id, What: title, Choice: store.AnswerKeep, Proposal: prop.ID, ByKamar: byKamar, At: at}); err != nil {
			t.Fatal(err)
		}
	}
	k.closed("acme/api", 4, "", "ana", "main", made)
	pull(4, "alone", "alone", "Prices in cents", true, true, made)
	pull(4, "mine", "mine", "Dates in UTC", false, true, made)
	pull(4, "first", "again", "Names in English", true, true, made)
	pull(5, "second", "again", "Names in Spanish", false, false, made.Add(3*time.Hour))
	// This one only confirms it.
	pull(6, "third", "again", "Names in Spanish", true, false, made.Add(3*time.Hour+time.Minute))

	for name, want := range map[string]brainOrigin{
		"found":  {From: "task", Task: "aaaa0001", Title: "Do number aaaa0001", State: store.Done},
		"orphan": {From: "task", Task: "aaaa0002", Gone: true},
		"alone":  {From: "pull", Pull: "acme/api#4", Title: "Pull 4", URL: "https://github.com/acme/api/pull/4", By: "kamar"},
		"mine":   {From: "pull", Pull: "acme/api#4", Title: "Pull 4", URL: "https://github.com/acme/api/pull/4", By: "user"},
		"again":  {From: "pull", Pull: "acme/api#5", URL: "https://github.com/acme/api/pull/5", By: "user"},
		"short":  {From: "computer", Machine: "laptop", Day: "2026-12-21"},
		"limit":  {From: "computer", Machine: "laptop", Day: "2026-12-22"},
	} {
		got := k.open(name).Origin
		if got == nil {
			t.Errorf("%s comes from nowhere", name)
			continue
		}
		if want.Day == "" {
			want.Day = "2026-12-20"
		}
		got.At = time.Time{}
		if *got != want {
			t.Errorf("%s comes from %+v, not %+v", name, *got, want)
		}
	}
	if o := k.open("unsaid").Origin; o != nil {
		t.Errorf("nothing says where unsaid comes from, and it says %+v", o)
	}
	// Decisions no proposal has, which cite a pull request with answers: one a task learned, one that says it was decided
	// there, one an answer there settled, and one that only cites it.
	if err := k.s.Store.AnswerPull(store.PullAnswer{Repo: "acme/api", Number: 4, ID: "left", What: "Logs in JSON", Choice: store.AnswerKeep, ByKamar: true, At: made}); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"taught": "Learned as it was built.",
		"told":   "Decided on reviewing https://github.com/acme/api/pull/4 (\"Pull 4\").\n\nIt stays: another way to say it",
		"logs":   "As the others.",
		"cites":  "Confirmed on reviewing https://github.com/acme/api/pull/4 (\"Pull 4\").",
	} {
		title := map[bool]string{true: "Logs in JSON", false: "About " + name}[name == "logs"]
		k.file("projects/backend/"+name+".md", brainNote(name, title, "decision", body, "tags: [decisions]\nsources:\n  - https://github.com/acme/api/pull/4\n"), "reviewer", "create:"+name, made)
	}
	k.ended("aaaa0004", store.Done, made, nil)
	learned("aaaa0004", "projects/backend/taught.md", made)
	for name, want := range map[string]string{"taught": "task aaaa0004  ", "told": "pull  acme/api#4 ", "logs": "pull  acme/api#4 kamar", "cites": "nowhere"} {
		got := "nowhere"
		if o := k.open(name).Origin; o != nil {
			got = fmt.Sprintf("%s %s %s %s", o.From, o.Task, o.Pull, o.By)
		}
		if got != want {
			t.Errorf("the decision %s comes from %q, not %q", name, got, want)
		}
	}
	// A task that is deleted leaves what it learned, and the note says that it came from one that is gone.
	if err := k.s.Store.Delete("aaaa0001"); err != nil {
		t.Fatal(err)
	}
	if o := k.open("found").Origin; o == nil || !o.Gone || o.Task != "aaaa0001" || o.Title != "" {
		t.Errorf("of a deleted task: %+v", o)
	}
}

func TestTheTasksThatHadANote(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	p := "projects/backend/limit.md"
	report := func(served string) string {
		return `{"Received":{"block":["` + p + `"],"files":["` + p + `","me/short.md"]},"Served":[` + served + `],"Rounds":[]}`
	}
	at := historyNow.AddDate(0, 0, -1)
	say := func(verdict, why string) string {
		return fmt.Sprintf(`{"path":%q,"verdict":%q,"why":%q}`, p, verdict, why)
	}
	k.addRaw("bbbb0001", store.Done, report(say("helped", "it held")), at, nil)
	k.addRaw("bbbb0002", store.Done, report(say("confused", "it is 200 now")), at.Add(time.Hour), nil)
	k.addRaw("bbbb0003", store.Failed, report(say("unused", "")), at.Add(2*time.Hour), nil)
	k.addRaw("bbbb0004", store.Done, strings.Replace(report(""), `"Rounds":[]`, `"Rounds":[{"Review":{"findings":[{"problem":"It reads 200 rows","note":"limit"}]}}]`, 1), at.Add(3*time.Hour), nil)
	k.addRaw("bbbb0005", store.Running, report(""), historyNow.Add(-time.Hour), nil)
	k.addRaw("bbbb0006", store.Running, `{"Rounds":[]}`, historyNow.Add(-time.Hour), nil)
	k.addRaw("bbbb0007", store.Running, `not a report`, historyNow.Add(-time.Hour), nil)
	if err := k.s.Store.AddNoteReads([]store.NoteRead{{At: at, Path: p, Via: "file"}, {At: at, Path: p, Via: "file"}, {At: at, Path: p, Via: "prompt"}, {At: at, Path: "me/short.md", Via: "index"}}); err != nil {
		t.Fatal(err)
	}
	k.brain("")
	if err := k.s.Store.Delete("bbbb0001"); err != nil {
		t.Fatal(err)
	}
	n := k.open("limit")
	var got []string
	for _, x := range n.Tasks {
		got = append(got, fmt.Sprintf("%s %s %s %q %v %v", x.Task, x.State, x.Said, x.Why, x.Running, x.Gone))
	}
	want := []string{`bbbb0005 running  "" true false`, `bbbb0004 done  "" false false`, `bbbb0003 failed unused "" false false`, `bbbb0002 done confused "it is 200 now" false false`, `bbbb0001  helped "it held" false true`}
	if !slices.Equal(got, want) || n.Used != 5 || n.Said != (brainSaid{1, 1, 1, 1}) || !n.Tasks[1].Repeated || n.Tasks[1].RepeatedWhy != "It reads 200 rows" {
		t.Errorf("%d used, %+v\n%s", n.Used, n.Said, strings.Join(got, "\n"))
	}
	if n.Reads["file"] != 2 || n.Reads["prompt"] != 1 || len(n.Reads) != 2 {
		t.Errorf("reads %v", n.Reads)
	}
	if v := k.brain("?project=Shop"); v.Used != 5 || v.Days[0].Rows[0].Used != 5 {
		t.Errorf("the page says %d", v.Used)
	}
	// The running one ends: it is counted once still.
	if _, err := k.s.Store.DB().Exec(`UPDATE tasks SET state = 'done', finished_at = ? WHERE id = 'bbbb0005'`, historyNow.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if n := k.open("limit"); n.Used != 5 || n.Tasks[0].Running || n.Tasks[0].Task != "bbbb0005" {
		t.Errorf("%d used, %+v", n.Used, n.Tasks[0])
	}
}

func TestANoteThatMovedKeepsWhatIsKnownOfIt(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	k.shown("t1", historyNow.AddDate(0, 0, 0), store.NoteMark{Path: "projects/backend/limit.md", Kind: "shown"})
	step := func(want string, do func() (string, string, error)) {
		t.Helper()
		if _, _, err := do(); err != nil {
			t.Fatal(err)
		}
		k.dated(historyNow.Add(time.Minute))
		n := k.open("projects/backend/limit.md")
		if n.Path != want || n.Used != 1 || n.Day != "2026-12-22" || n.Origin == nil || n.Origin.Machine != "laptop" {
			t.Errorf("by its path of before: %s, used %d, %s, %+v", n.Path, n.Used, n.Day, n.Origin)
		}
	}
	step("projects/backend/rows.md", func() (string, string, error) { return b.RenameNote("laptop", "limit", "rows") })
	step("projects/manual/rows.md", func() (string, string, error) { return b.MoveNote("laptop", "rows", "manual") })
	step("projects/manual/archive/rows.md", func() (string, string, error) { return b.ArchiveNote("librarian", "rows", false) })
	n := k.open("rows")
	var did []string
	for _, c := range n.Changes {
		did = append(did, c.What)
	}
	if strings.Join(did, " ") != "archived moved renamed created" || !n.Changes[0].ByKamar || n.Changes[1].ByKamar || n.Changes[2].From != "projects/backend/limit.md" || !n.Archived || n.Given.To != "nobody" {
		t.Errorf("%v %+v", did, n.Given)
	}
	// Another note that takes its first path is not it.
	k.note("projects/backend/limit.md", "pitfall", "Something else.", "", 0)
	k.dated(historyNow.Add(time.Hour))
	if other := k.open("projects/backend/limit.md"); other.Used != 0 || other.Path != "projects/backend/limit.md" || k.open("rows").Used != 1 {
		t.Errorf("the other: %+v", other.brainRow)
	}
}

func TestANoteThatIsGoneSaysSo(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	b := memory.Brain{Store: k.s.Store}
	if _, _, err := b.RenameNote("laptop", "limit", "rows"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.DeleteNote("laptop", "rows"); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"rows", "projects/backend/rows.md", "projects/backend/limit.md"} {
		code, body := k.do("GET", "/api/brain/note?ref="+url.QueryEscape(ref), "")
		var g brainGone
		if err := json.Unmarshal([]byte(body), &g); code != http.StatusOK || err != nil || !g.Gone || g.Title != "About limit" || g.Path != "projects/backend/rows.md" || g.By != "laptop" || g.Changes[0].What != "deleted" {
			t.Errorf("%s = %d %s", ref, code, body)
		}
	}
	for _, ref := range []string{"never", "", "home", "projects/backend/home.md"} {
		if code, body := k.do("GET", "/api/brain/note?ref="+url.QueryEscape(ref), ""); code != http.StatusNotFound {
			t.Errorf("%q = %d %s", ref, code, body)
		}
	}
}

// Links use the name of a note, which need not be that of its file: one with spaces is found by it once renamed or gone.
func TestANoteIsFoundByTheNamesItHad(t *testing.T) {
	k := setupBrain(t)
	k.file("projects/backend/the-big-box.md", brainNote("The big box", "Where it all runs", "pitfall", "It has two disks.", ""), "laptop", "push", historyNow)
	b := memory.Brain{Store: k.s.Store}
	if n := k.open("The big box"); n.Path != "projects/backend/the-big-box.md" || n.Name != "The big box" {
		t.Errorf("by its name: %s %q", n.Path, n.Name)
	}
	if _, _, err := b.RenameNote("laptop", "The big box", "The old box"); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"The old box", "The big box", "the-big-box", "projects/backend/the-big-box.md"} {
		if n := k.open(ref); n.Path != "projects/backend/the-old-box.md" {
			t.Errorf("%s, once renamed, is %s", ref, n.Path)
		}
	}
	if _, err := b.DeleteNote("laptop", "The old box"); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"The old box", "The big box", "the-old-box", "the-big-box"} {
		code, body := k.do("GET", "/api/brain/note?ref="+url.QueryEscape(ref), "")
		var g brainGone
		if err := json.Unmarshal([]byte(body), &g); code != http.StatusOK || err != nil || !g.Gone || g.Title != "Where it all runs" || g.Path != "projects/backend/the-old-box.md" {
			t.Errorf("%s, once gone = %d %s", ref, code, body)
		}
	}
	if code, body := k.do("GET", "/api/brain/note?ref="+url.QueryEscape("The small box"), ""); code != http.StatusNotFound {
		t.Errorf("a name no note had = %d %s", code, body)
	}
}

// Who a note is given to is what the tasks of each repository get, and not all its project: one of two with a shelf each,
// and one remotes.yaml ties to none, whose tasks get the shelf of its name on its files.
func TestANoteSaysWhichRepositoriesGetIt(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Repos = append(c.Repos, config.Repo{Source: "https://github.com/acme/tools.git", Base: "main"}, config.Repo{Source: "https://github.com/acme/shared.git", Base: "main", Project: "Kit"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	k.file("remotes.yaml", "acme/api: {project: backend}\nacme/web: {project: frontend}\nacme/docs: {project: manual}\nacme/shared: {project: backend}\n", "laptop", "push", historyNow)
	k.note("projects/tools/build.md", "pitfall", "Build it twice.", "sources:\n  - file:tools/build.sh\n", 0)
	k.note("projects/tools/hands.md", "reference", "Who keeps it.", "", 0)
	for ref, want := range map[string]string{
		"limit": "{repos [{acme/api Shop true} {acme/shared Kit true}] true [] false}",
		"cache": "{repos [{acme/web Shop true}] true [] false}",
		"build": "{repos [{acme/tools tools false}] false [tools/build.sh] false}",
		"hands": "{repos [{acme/tools tools false}] false [] false}",
		"words": "{repos [{acme/docs docs false}] false [] false}",
		"lost":  "{nobody [] false [] false}",
		"short": "{all [] true [] false}",
	} {
		if got := fmt.Sprint(k.open(ref).Given); got != want {
			t.Errorf("%s is given to %s, not %s", ref, got, want)
		}
	}
	// A note is on the card of the project whose tasks get it.
	if v := k.brain(""); v.cards() != "me:2 projectShop:4 projectdocs:1 projecttools:2 projectKit:2 others:2" {
		t.Errorf("%s", v.cards())
	}
	// Of a project that shares a shelf with another, the numbers are its own, with no card of the other.
	for query, want := range map[string]struct {
		cards string
		notes int
	}{
		"?project=Kit":              {"projectKit:2", 2},
		"?project=Shop":             {"projectShop:4", 4},
		"?project=Kit&kind=pitfall": {"projectKit:2", 1},
		"?project=Kit&q=rows":       {"projectKit:2", 1},
	} {
		if v := k.brain(query); v.cards() != want.cards || v.Notes != want.notes {
			t.Errorf("%s has %d notes in %s, not %+v", query, v.Notes, v.cards(), want)
		}
	}
	// Each note says what the tasks of each repository are given, the ones they start with and the ones on their files.
	for _, rp := range k.s.Config.Get().Repos {
		task := store.Task{Source: rp.Source, Text: "Do it"}
		start, files := k.s.Strange.NotesFor(t.Context(), task).Paths, k.s.Strange.ShelfNotesFor(t.Context(), task)
		for _, d := range k.brain("?limit=200").Days {
			for _, row := range d.Rows {
				g := k.open(row.Path).Given
				i := slices.IndexFunc(g.Repos, func(r brainGivenRepo) bool { return "https://github.com/"+r.Repo+".git" == rp.Source })
				starts := g.To == "all" || i >= 0 && g.Repos[i].Start
				if _, onFiles := files[row.Path]; starts != slices.Contains(start, row.Path) || row.Place != "me" && onFiles != (i >= 0) {
					t.Errorf("%s says %+v, and a task of %s starts with %v and has on its files %v", row.Path, g, rp.Source, start, onFiles)
				}
			}
		}
	}
}

func TestASharedDecisionStartsNoTaskOfAProjectThatReplacesIt(t *testing.T) {
	k := setupBrain(t)
	k.file("remotes.yaml", "acme/api: {project: backend, also: [common]}\nacme/web: {project: frontend, also: [common]}\n", "laptop", "push", historyNow)
	k.note("projects/common/round-down.md", "decision", "Charges round down.", "applies_to: ['pay/**']\n", 0)
	k.note("projects/common/quotes.md", "pitfall", "Quote it.", "applies_to: ['pay/**']\n", 0)
	k.note("projects/backend/round-up.md", "decision", "Charges round up.", "applies_to: ['pay/**']\nsupersedes: [round-down]\n", 0)
	for ref, want := range map[string]string{
		"round-down": "{repos [{acme/api Shop false} {acme/web Shop true}] true [pay/**] false}",
		"quotes":     "{repos [{acme/api Shop true} {acme/web Shop true}] true [pay/**] false}",
		"round-up":   "{repos [{acme/api Shop true}] true [pay/**] false}",
	} {
		g := k.open(ref).Given
		if got := fmt.Sprint(g); got != want {
			t.Errorf("%s is given to %s, not %s", ref, got, want)
		}
		for _, rp := range g.Repos {
			task := store.Task{Source: "https://github.com/" + rp.Repo + ".git", Text: "Do it"}
			paths := k.s.Strange.NotesFor(t.Context(), task).Paths
			if starts := slices.ContainsFunc(paths, func(p string) bool { return strings.HasSuffix(p, "/"+ref+".md") }); starts != rp.Start {
				t.Errorf("%s says %+v, and a task of %s starts with %v", ref, g, rp.Repo, paths)
			}
		}
	}
}

func TestTheNotesRelatedToOne(t *testing.T) {
	k := setupBrain(t)
	k.note("projects/backend/one.md", "pitfall", "It reads `internal/store/x.go`, as [[linked]] says.", "tags: [db, limits]\nsources:\n  - file:api/store.go\n", 0)
	k.note("projects/backend/linked.md", "pitfall", "Linked.", "tags: [db]\nsources:\n  - file:api/store.go\n", 0)
	k.note("projects/backend/twin.md", "pitfall", "A tag.", "tags: [DB]\n", 0)
	k.note("projects/frontend/twin.md", "pitfall", "A file and a tag.", "tags: [limits]\nsources:\n  - file:api/store.go\n", 0)
	k.note("projects/frontend/text.md", "pitfall", "It is in `internal/store/x.go`.", "", 0)
	k.note("projects/frontend/other.md", "pitfall", "It is in `internal/store/y.go`.", "tags: [colors]\n", 0)
	k.note("projects/frontend/archive/past.md", "pitfall", "Past.", "tags: [db, limits]\n", 0)
	k.file("projects/backend/broken.md", "tags: [db]", "laptop", "push", historyNow)
	related := func() string {
		var out []string
		for _, a := range k.open("one").Around {
			out = append(out, a.How+" "+a.Path)
		}
		return strings.Join(out, ", ")
	}
	if got := related(); got != "links projects/backend/linked.md, related projects/frontend/twin.md, related projects/frontend/text.md, related projects/backend/twin.md" {
		t.Errorf("around: %s", got)
	}
	k.note("projects/frontend/text.md", "pitfall", "It is nowhere now.", "", 0)
	k.note("projects/frontend/other.md", "pitfall", "It is in `internal/store/x.go`.", "", 0)
	if got := related(); got != "links projects/backend/linked.md, related projects/frontend/twin.md, related projects/frontend/other.md, related projects/backend/twin.md" {
		t.Errorf("around once two changed: %s", got)
	}
	for i := range 8 {
		k.note(fmt.Sprintf("projects/frontend/more-%d.md", i), "pitfall", "One more.", "tags: [db]\n", 0)
	}
	if n := len(k.open("one").Around); n != 1+brainRelated {
		t.Errorf("%d around", n)
	}
}

// The page keeps what each note cites to find those related to one, and the core reads it each time: both give the same.
func TestTheRelatedNotesAreThoseOfTheCore(t *testing.T) {
	k := setupBrain(t)
	tags := []string{"db", "DB", "limits", "colors", "words"}
	for i := range 60 {
		name := fmt.Sprintf("n-%02d", i)
		k.note("projects/"+[]string{"backend", "frontend", "backend/archive"}[i%3]+"/"+name+".md", "pitfall",
			fmt.Sprintf("In `internal/x%d.go` and `api/s%d.go`, for ABC-%d, as [[n-%02d]] says.", i*7%6, i*5%9, i*11%8, (i*13+1)%60),
			fmt.Sprintf("tags: [%s, %s]\nsources:\n  - file:api/s%d.go\n", tags[i%5], tags[(i*3+1)%5], i*i%9), 0)
	}
	now, err := k.s.brainNow()
	if err != nil {
		t.Fatal(err)
	}
	path, some := regexp.MustCompile(`\]\] \(([^,]+), shares `), 0
	for p, n := range now.notes {
		var want []string
		for _, line := range now.sn.Graph().Related(graph.Note{Path: p, Note: n.note}, brainRelated) {
			want = append(want, path.FindStringSubmatch(line)[1])
		}
		// The core leaves out the notes this one names, and the page those too that name it, which it says apart.
		got := (&brainReads{brainNow: now}).related(n, func(o *keptNote) bool { return o == n || slices.Contains(now.lib[p].Links, o.path) })
		if !slices.Equal(got, want) {
			t.Errorf("related to %s: %v, and the core says %v", p, got, want)
		}
		some += len(got)
	}
	if some < 60 {
		t.Errorf("only %d related in all", some)
	}
}

func TestANoteWhole(t *testing.T) {
	k := setupBrain(t)
	k.fill()
	k.note("projects/backend/whole.md", "pitfall", "It says [[limit]] and names `internal/store/x.go`, not `/api/x`.",
		"tags: [db, limits]\napplies_to: [\"*.sql\"]\nsources:\n  - file:api/store.go\n  - https://example.com/a\nverified: 2026-12-10\n", 0)
	k.note("me/talk.md", "preference", "Talk plainly.", "audience: sessions\n", 0)
	k.note("me/odd.md", "pitfall", "Mine.", "applies_to: [\"*.go\"]\n", 0)
	k.file("projects/backend/broken.md", "no frontmatter here", "laptop", "push", historyNow)
	n := k.open("whole")
	if n.File != "whole.md" || !slices.Equal(n.Tags, []string{"db", "limits"}) || len(n.Sources) != 2 || n.Verified.Format(time.DateOnly) != "2026-12-10" || !strings.HasPrefix(n.Content, "---\nname: whole") ||
		!strings.Contains(n.Body, "It says") || strings.Contains(n.Body, "tags:") || n.Sha == "" {
		t.Errorf("%+v", n)
	}
	if len(n.Around) == 0 || n.Around[0].Path != "projects/backend/limit.md" || n.Around[0].How != "links" || n.Around[0].Title != "About limit" {
		t.Errorf("around: %+v", n.Around)
	}
	if around := k.open("limit").Around; len(around) == 0 || around[0].How != "mentions" {
		t.Errorf("around the one it links to: %+v", around)
	}
	for ref, want := range map[string]string{
		"whole":  "{repos [{acme/api Shop true}] true [*.sql api/store.go internal/store/x.go] false}",
		"people": "{repos [{acme/web Shop false}] false [] false}",
		"legacy": "{nobody [] false [] false}",
		"short":  "{all [] true [] false}",
		"typed":  "{nobody [] false [] false}",
		"talk":   "{nobody [] false [] true}",
		"odd":    "{nobody [] false [] false}",
		"dusty":  "{nobody [] false [] false}",
	} {
		if got := fmt.Sprint(k.open(ref).Given); got != want {
			t.Errorf("%s is given to %s, not %s", ref, got, want)
		}
	}
	if b := k.open("broken"); b.Error == "" || b.Title != "broken" || b.Kind != "other" {
		t.Errorf("one with no frontmatter: %+v", b)
	}
}
