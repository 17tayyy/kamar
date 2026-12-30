package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/store"
)

func TestACardSaysWhatItsTextIsAbout(t *testing.T) {
	for _, c := range []struct{ name, text, gist string }{
		{"the paragraph after the title", "Retry the webhooks\n\nA webhook that fails is lost.", "A webhook that fails is lost."},
		{"why before what to do", "Retry\n\n**What to do**\n- Retry three times.\n\n**Why**\nA webhook that fails is lost.", "A webhook that fails is lost. Retry three times."},
		{"why in Spanish, on its own line and with a note", "Reintentar\n\nPor qué (visto en main):\n- los avisos que fallan se pierden", "Los avisos que fallan se pierden."},
		{"why at the start of a paragraph", "Retry\n\nThe queue is new.\n\n**Why:** a webhook that fails is lost.", "A webhook that fails is lost. The queue is new."},
		{"what is only for whoever does it goes last", "Retry\n\n## Done when\n- A test covers the third try.\n\n## Context\nThe queue is new.", "The queue is new. A test covers the third try."},
		{"no Markdown, files or addresses", "Retry\n\nThe **worker** of [the queue](https://example.com/q) drops `Send` (`internal/queue/send.go:12`): https://example.com/log",
			"The worker of the queue drops Send."},
		{"no code, tables, quotes or what follows the mark", "Retry\n\n```go\nfunc Send() {}\n```\n| a | b |\n> Someone said so.\n\nIt is lost for good.\n\n+++\nRead the notes first.", "It is lost for good."},
		{"a point starts as a sentence does, but for kamar", "Retry\n\n- the queue is new\n- kamar drops it", "The queue is new. kamar drops it."},
		{"nor when its turn is", "Retry\n\nGoes after 1a2b3c4d, which makes the queue.\n\nIt is lost for good.", "It is lost for good."},
		{"no HTML, but what it holds", "Retry\n\n<p>It is <a href=\"https://example.com/a\">lost</a> for <b title='x > y'>good</b>.<br>See <https://example.com/b> it</p>", "It is lost for good. See it."},
		{"nor what is folded", "Retry\n\nIt is lost for now.\n<details>\n<summary>Notes</summary>\n\n<details><summary>More</summary>Inside.</details>\n\nThe log is long.\n</details>\nFor good and all.", "It is lost for now. For good and all."},
		{"no comments, also over several paragraphs", "Retry\n\n<!-- Say here why.\n\n- [ ] And how it was tried. -->\n\nIt is lost<!-- sure? --> for good.", "It is lost for good."},
		{"what is code is said as it is", "Retry\n\nThe `<details>` of a note and its `<!-- mark -->` are lost.", "The <details> of a note and its <!-- mark --> are lost."},
		{"nothing of a title alone", "Retry the webhooks", ""},
	} {
		var x texts
		if got := x.of(c.text, true).gist(false, nil); got != c.gist {
			t.Errorf("%s: %q, not %q", c.name, got, c.gist)
		}
	}
	var x texts
	long := x.of("Retry\n\n"+strings.Repeat("Señales perdidas otra vez. ", 60), true).gist(false, nil)
	if n := utf8.RuneCountInString(long); n > gistMost || n < gistMost-20 || !strings.HasSuffix(long, "…") || strings.Contains(long, " …") {
		t.Errorf("a long one is cut to %d: %q", n, long)
	}
	if got := x.of("Retry\n\n**Why**\nIt is lost for good.\n\n**What to do**\n- Retry three times.", true).gist(true, nil); got != "Retry three times. It is lost for good." {
		t.Errorf("once done it says %q", got)
	}
}

func TestACardSaysWhatAPullRequestOpensWith(t *testing.T) {
	for _, c := range []struct{ name, body, gist string }{
		{"a bot's", "Bumps [left-pad](https://example.com/left-pad) from 1.0.0 to 1.1.0.\n<details>\n<summary>Release notes</summary>\n<p><em>Sourced from <a href=\"https://example.com/r\">left-pad's releases</a>.</em></p>\n</details>\n\nMore.",
			"Bumps left-pad from 1.0.0 to 1.1.0."},
		{"a template's", "<!-- Thanks!\n\nSay first what changes. -->\r\n\r\n## What\r\n\r\nThe search is fast.\r\n\r\n## How\r\n\r\nWith an index.", "The search is fast."},
	} {
		var x texts
		if got := x.of(openingOf(c.body), false).gist(false, nil); got != c.gist {
			t.Errorf("%s: %q, not %q", c.name, got, c.gist)
		}
	}
}

func TestWhyAWorkIsAskedIsWhatItsTextSaysOfIt(t *testing.T) {
	var x texts
	for text, want := range map[string]string{
		"Retry\n\nThe queue is new.\n\n## Why\nA webhook that fails is **lost**.\n\n## What to do\nRetry.": "A webhook that fails is lost.",
		"Reintentar\n\n## Qué pasa\n\n- los avisos se pierden\n- nadie lo sabe":                            "Los avisos se pierden. Nadie lo sabe.",
		"Retry\n\nRetry three times.": "",
		// Where its turn goes is not a reason.
		"Reintentar\n\n**Por qué**\nSe pierde. Va detrás de la cola: parte de main. Nadie se entera.": "Se pierde. Nadie se entera.",
		// Whole sentences, while there is room.
		"Retry\n\n## Why\n" + strings.Repeat("It is lost for good. ", 30): strings.TrimSpace(strings.Repeat("It is lost for good. ", reasonMost/21)),
	} {
		if got := x.of(text, true).reason(); got != want {
			t.Errorf("%q says %q, not %q", text, got, want)
		}
	}
}

func TestWhatAWorkChangesIsHowEachPointOfItsTextStarts(t *testing.T) {
	var x texts
	for text, want := range map[string]string{
		"Retry\n\n## Why\nIt is lost.\n\n## What to do\n- Retry `three` times. Wait a minute between them.\n- The queue shows it; in red.\n\n## Out\nThe rest.": "Retry three times. The queue shows it; in red.",
		// The name a point starts with, and what only heads others, say nothing by themselves.
		"Reintentar\n\nQué cambiar:\n\n1. **No perder nada.** Sin sitio no arranca nada. Lo demás sigue.\n2. Estados:\n   - En cola;\n   - En marcha.": "Sin sitio no arranca nada.",
		// After the first point, those about the code are for whoever does it.
		"Retry\n\n## What to do\n- `Retry` tries it again.\n- It waits for `QuietFor` first.\n- The queue says so.": "Retry tries it again. The queue says so.",
		"Retry\n\nThe queue is new.": "",
		"Retry\n\n## What to do\n" + strings.Repeat("- It is tried again.\n", 40): strings.TrimSpace(strings.Repeat("It is tried again. ", changeMost/19)),
	} {
		if got := x.of(text, true).change(); got != want {
			t.Errorf("%q changes %q, not %q", text, got, want)
		}
	}
}

func TestTheBoardSaysWhatEachIssueIsAbout(t *testing.T) {
	k := setupLists(t)
	k.issueSources(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `[{"number":13,"title":"The search is slow","body":"It takes four seconds.\n\n- [ ] One second at most","state":"open","html_url":"u13",
			"user":{"login":"ann"},"created_at":"2026-10-01T09:00:00Z","updated_at":"2026-11-15T09:00:00Z"}]`)
	})
	long := "Send the webhooks that fail again " + strings.Repeat("and again ", 30)
	first := k.add(store.Task{Text: long + "\n\nThe same pasted note.\n\n**Why**\nA webhook that fails is lost.\n\n**Done when**\n- The third try is the last.\n- A test covers it.",
		State: store.Backlog})
	k.add(store.Task{Text: "Say which ones failed\n\nThe same pasted note.\n\nNobody knows which were lost.", State: store.Backlog, After: []string{first.ID}})
	k.add(store.Task{Text: "Only a title", State: store.Backlog})
	if _, err := k.s.Store.AddOwnIssue(store.OwnIssue{Title: "A page of its own", Project: "api", Source: listSource, Definition: store.Definition{Why: "The list is long.",
		What: []string{"A page for each."}, DoneWhen: []store.Point{{Point: "It opens", Proof: "A test"}}}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	k.board("")
	k.s.Settle()
	v := k.board("")
	if len(v.Issues) != 5 {
		t.Fatalf("%d issues, not 5", len(v.Issues))
	}
	c := v.Issues[0]
	if c.Gist != "A webhook that fails is lost. The third try is the last. A test covers it." || c.Points != 2 || c.Behind != 1 {
		t.Errorf("a task with no reference, priority or labels says %q, with %d points and %d behind", c.Gist, c.Points, c.Behind)
	}
	if n := utf8.RuneCountInString(c.Title); n > headlineMost || !strings.HasSuffix(c.Title, "again…") && !strings.HasSuffix(c.Title, "and…") {
		t.Errorf("a long title is cut to %d: %q", n, c.Title)
	}
	if c := v.Issues[1]; c.Gist != "Nobody knows which were lost." || c.Points != 0 || c.Behind != 0 || len(c.After) != 1 {
		t.Errorf("the one behind says %q: %+v", c.Gist, c)
	}
	if c := v.Issues[2]; c.Gist != "" {
		t.Errorf("one that is only a title says %q", c.Gist)
	}
	if c := v.Issues[3]; c.IssueKind != kindOwn || !strings.HasPrefix(c.Gist, "The list is long. A page for each.") || c.Points != 1 {
		t.Errorf("kamar's own says %q, with %d points", c.Gist, c.Points)
	}
	if c := v.Issues[4]; c.Gist != "It takes four seconds. One second at most." || c.By != "ann" || c.Opened == nil || c.Opened.Year() != 2026 || c.Opened.Month() != 10 {
		t.Errorf("GitHub's says %q, by %q at %v", c.Gist, c.By, c.Opened)
	}
	// Who signs the pull requests of the tasks is the user, whose own issues need no name.
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: "0000000a", Pull: github.Pull{Number: 5, State: "open", Author: "Ann", Updated: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	if c := k.board("").Issues[4]; c.By != "" || c.Opened == nil {
		t.Errorf("one the user opened says it is by %q", c.By)
	}
}

func TestTheBoardSaysWhatAnIssueOfLinearIsAPartOf(t *testing.T) {
	k := setupLists(t)
	lin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		one := func(id, assignee, creator, parent string) string {
			return fmt.Sprintf(`{"id":%q,"identifier":%q,"title":"Issue %s","description":"About it, at length.","url":"u","createdAt":"2026-11-01T10:00:00Z",
				"updatedAt":"2026-12-01T10:00:00Z","team":{"key":"ENG"},"state":{"name":"Todo","type":"unstarted"},"labels":{"nodes":[]},"creator":{"name":%q},"assignee":%s,"parent":%s}`,
				id, id, id, creator, assignee, parent)
		}
		me, parent := `{"name":"Me"}`, `{"identifier":"ENG-1","title":"The help centre"}`
		fmt.Fprintf(w, `{"data":{"issues":{"nodes":[%s,%s,%s],"pageInfo":{"hasNextPage":false}}}}`,
			one("ENG-1", me, "Me", "null"), one("ENG-2", me, "Ann", parent), one("ENG-3", "null", "Me", parent))
	}))
	t.Cleanup(lin.Close)
	t.Cleanup(k.s.Settle)
	k.s.Sources = map[string]Source{"linear": LinearIssues{Config: k.s.Config, Key: func() (string, error) { return "lin", nil }, URL: lin.URL}}
	if err := k.s.Config.Update(func(c *config.Config) error { c.Repos[0].Linear.Team = "ENG"; return nil }); err != nil {
		t.Fatal(err)
	}
	k.board("")
	k.s.Settle()
	v := k.board("")
	say := func(c boardIssue) string {
		part := ""
		if c.PartOf != nil {
			part = c.PartOf.Issue + " " + c.PartOf.Title
		}
		return fmt.Sprintf("%s|%d|%s|%s|%s", c.Issue, c.Parts, part, c.By, c.Opened.Format(time.DateOnly))
	}
	if got, want := titles(v.Issues, say), "ENG-1|2|||2026-11-01, ENG-2|0|ENG-1 The help centre|Ann|2026-11-01, ENG-3|0|ENG-1 The help centre||2026-11-01"; got != want {
		t.Errorf("the issues are\n%s\nnot\n%s", got, want)
	}
}

func TestTheBoardSaysWhatWhatEndedChanged(t *testing.T) {
	k := setupLists(t)
	now := time.Now().UTC().Truncate(time.Second)
	k.s.Now = func() time.Time { return now }
	at := now.Add(-time.Minute)
	pull := func(number int, task, body string, files ...github.File) {
		if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: task, Files: files, Pull: github.Pull{Number: number, Title: fmt.Sprintf("Pull %d", number), Body: body,
			State: "closed", Merged: &at, Created: at, Updated: at, URL: "u"}}); err != nil {
			t.Fatal(err)
		}
	}
	of := func(n int) map[string]any {
		return map[string]any{"pr_number": n, "pr_url": fmt.Sprintf("https://github.com/acme/api/pull/%d", n)}
	}
	k.addRaw("00000001", store.Done, "", at, of(1))
	pull(1, "00000001", "", github.File{Path: "a.go", Additions: 30, Deletions: 4}, github.File{Path: "b.go", Additions: 1})
	brief, _ := json.Marshal(factory.Brief{Summary: "Failed `webhooks` go again."})
	if err := k.s.Store.SetBrief("acme/api", 1, "", brief); err != nil {
		t.Fatal(err)
	}
	k.addRaw("00000002", store.Done, "", at, of(2))
	pull(2, "00000002", "")
	pull(3, "", "## What\n\nThe search answers in a second.\n\n## How\nEach word has its own index.", github.File{Path: "c.go", Deletions: 9})
	left := reportJSON(t, factory.Report{Changes: []repo.Change{{Path: "a.go", Additions: 5, Deletions: 1}}, Rounds: []factory.Round{{Number: 1}}})
	k.addRaw("00000004", store.Failed, left, at, map[string]any{"error": "the agent did not finish"})
	got := map[string]string{}
	for _, c := range k.board("").Ended {
		got[c.Title] = fmt.Sprintf("%s %d +%d -%d", c.Gist, c.Files, c.Additions, c.Deletions)
	}
	for title, want := range map[string]string{
		"Do number 1": "Failed webhooks go again. 2 +31 -4",
		// "In detail." says nothing.
		"Do number 2": " 0 +0 -0",
		"Pull 3":      "The search answers in a second. 1 +0 -9",
		// Why it did not make it is what its card says.
		"Do number 4": " 1 +5 -1",
	} {
		if got[title] != want {
			t.Errorf("%s says %q, not %q", title, got[title], want)
		}
	}
}

func TestTheBoardSaysHowFarWhatWaitsGot(t *testing.T) {
	k := setupLists(t)
	now := time.Now().UTC().Truncate(time.Second)
	k.addRaw("00000001", store.Waiting, reportJSON(t, factory.Report{Question: "Which way?", Rounds: []factory.Round{{Number: 1}, {Number: 2}},
		Changes: []repo.Change{{Path: "a.go", Additions: 40, Deletions: 6}, {Path: "b.go", Additions: 2}}}), now, nil)
	// One opened by hand has no task to say what it is about.
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", Pull: github.Pull{Number: 8, Title: "Keep the cart", State: "open", HeadSHA: "abc", Author: "ann",
		Body: "## Why\n\nWhoever signs in loses their cart.\n\n## How\nIt goes with the account.", Created: now, Updated: now, URL: "u8"}}); err != nil {
		t.Fatal(err)
	}
	got := map[string]boardWait{}
	for _, c := range k.board("").Waiting {
		got[c.Kind] = c
	}
	if c := got[boardQuestion]; c.Round != 2 || c.Additions != 42 || c.Deletions != 6 {
		t.Errorf("the task that asks is on round %d with +%d -%d, not on 2 with +42 -6", c.Round, c.Additions, c.Deletions)
	}
	if c := got["pull"]; c.Gist != "Whoever signs in loses their cart." {
		t.Errorf("the pull request opened by hand says %q", c.Gist)
	}
}
