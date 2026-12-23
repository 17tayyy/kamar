package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

// session is an agent's session that calls the tools of a kamar with the project Bloom, of one repository, and Engine, whose
// issues are in Linear.
type session struct {
	*kit
	id string
}

func setupSession(t *testing.T) session {
	k := setupBloom(t)
	k.s.Tools.Own, k.s.Tools.Data = k.s, k.s.Data
	return session{k, "session-1"}
}

func (c session) call(tool string, in any) (string, error) {
	c.t.Helper()
	args, _ := json.Marshal(in)
	out, err := c.s.Tools.Call(mcp.WithSession(context.Background(), c.id), tool, args)
	data, _ := json.Marshal(out)
	return string(data), err
}

func did[T any](c session, tool string, in any) T {
	c.t.Helper()
	out, err := c.call(tool, in)
	var v T
	if err == nil {
		err = json.Unmarshal([]byte(out), &v)
	}
	if err != nil {
		c.t.Fatalf("%s %v: %v\n%s", tool, in, err, out)
	}
	return v
}

func (c session) refused(tool string, in any, want ...string) {
	c.t.Helper()
	out, err := c.call(tool, in)
	if err == nil {
		c.t.Errorf("%s %v was taken: %s", tool, in, out)
		return
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			c.t.Errorf("%s %v was refused with %q, which lacks %q", tool, in, err, w)
		}
	}
}

func (c session) file(name string, data []byte) string {
	c.t.Helper()
	path := filepath.Join(c.t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		c.t.Fatal(err)
	}
	return path
}

type toldIdea struct {
	ID, Text, Project, State, Issue string
	Cut                             bool
	Captures                        []struct{ ID, Name string }
}

type toldIdeas struct {
	Ideas []toldIdea
	Total int
	Note  string
}

type toldIssue struct {
	Ref, Title, Project, State, Repo, Note, Task string
	NotStarted                                   string `json:"not_started"`
	Position                                     int
	Missing                                      []string
	Own                                          ownCard
}

func defined(more fields) fields {
	in := fields{"title": "Sell gift cards", "project": "Bloom", "why": "Customers ask for them", "what": []string{"The shop sells a card of 20, 50 or 100"},
		"done_when": []fields{{"point": "A card can be bought", "proof": "a test that buys one"}}, "out": []string{"Cards that are posted"},
		"decided": []fields{{"what": "They do not expire", "by": "person"}, {"what": "The code has 12 letters", "by": "agent"}}}
	for k, v := range more {
		if in[k] = v; v == nil {
			delete(in, k)
		}
	}
	return in
}

func TestASessionNotesListsEditsAndDropsIdeas(t *testing.T) {
	c := setupSession(t)
	made := did[toldIdea](c, "add_idea", fields{"text": "Sell gift cards in the shop", "captures": []string{c.file("shop.png", shot)}})
	if made.Project != "" || len(made.Captures) != 1 || made.Captures[0].Name != "shop.png" {
		t.Fatalf("the idea is %+v", made)
	}
	kept, err := c.s.Store.GetIdea(made.ID)
	if err != nil || kept.Origin != store.FromSession || kept.Session != c.id {
		t.Errorf("it is kept as %+v, %v", kept, err)
	}
	if data, err := os.ReadFile(filepath.Join(store.CapturesDir(c.s.Data), made.Captures[0].ID)); err != nil || string(data) != string(shot) {
		t.Errorf("its capture is not kept: %v", err)
	}
	did[toldIdea](c, "add_idea", fields{"text": strings.Repeat("A calendar for the gardeners. ", 40), "project": "bloom"})

	if got := did[toldIdeas](c, "list_ideas", nil); got.Total != 2 || got.Ideas[1].ID != made.ID || !got.Ideas[0].Cut || got.Ideas[0].Project != "Bloom" {
		t.Errorf("the ideas are %+v", got)
	}
	for _, in := range []fields{{"project": "Bloom"}, {"query": "calendar GARDENERS"}, {"limit": 1}} {
		if got := did[toldIdeas](c, "list_ideas", in); len(got.Ideas) != 1 || !strings.HasPrefix(got.Ideas[0].Text, "A calendar") {
			t.Errorf("the ideas of %v are %+v", in, got)
		}
	}
	if got := did[toldIdeas](c, "list_ideas", fields{"id": did[toldIdeas](c, "list_ideas", nil).Ideas[0].ID}); got.Ideas[0].Cut || len(got.Ideas[0].Text) < 1000 {
		t.Errorf("one idea alone is %+v", got)
	}

	edited := did[toldIdea](c, "edit_idea", fields{"id": made.ID, "add": "Also by email", "project": "Bloom", "captures": []string{c.file("mail.png", shot)}})
	if edited.Text != "Sell gift cards in the shop\n\nAlso by email" || edited.Project != "Bloom" || len(edited.Captures) != 2 {
		t.Errorf("once added to, it is %+v", edited)
	}
	edited = did[toldIdea](c, "edit_idea", fields{"id": made.ID, "text": "Gift cards", "project": "", "remove_captures": []string{edited.Captures[0].ID}})
	if edited.Text != "Gift cards" || edited.Project != "" || len(edited.Captures) != 1 || edited.Captures[0].Name != "mail.png" {
		t.Errorf("once rewritten, it is %+v", edited)
	}
	c.refused("edit_idea", fields{"id": made.ID}, "say what changes")
	c.refused("edit_idea", fields{"id": made.ID, "add": "a", "text": "b"}, "not both")
	c.refused("edit_idea", fields{"id": made.ID, "remove_captures": []string{"none"}}, "no capture none")
	c.refused("edit_idea", fields{"id": "nope", "add": "a"}, "no such idea")

	if got := did[toldIdea](c, "drop_idea", fields{"id": made.ID}); got.State != "dropped" {
		t.Errorf("once dropped, it is %+v", got)
	}
	c.refused("drop_idea", fields{"id": made.ID}, "dropped")
	if got := did[toldIdeas](c, "list_ideas", nil); got.Total != 1 {
		t.Errorf("with one dropped, the ideas are %+v", got)
	}
	if got := did[toldIdeas](c, "list_ideas", fields{"all": true}); got.Total != 2 {
		t.Errorf("all the ideas are %+v", got)
	}
	c.refused("add_idea", fields{"text": "  "}, "what the idea is")
	c.refused("add_idea", fields{"text": "x", "project": "Nowhere"}, "Bloom", "leave project out")
}

func TestAnIdeaLikeAnOpenOneIsNotNotedTwice(t *testing.T) {
	c := setupSession(t)
	first := did[toldIdea](c, "add_idea", fields{"text": "Exportar las facturas a PDF", "project": "Bloom"})
	c.refused("add_idea", fields{"text": "exportar facturas en pdf, por cliente"}, first.ID, "edit_idea")
	did[toldIdea](c, "add_idea", fields{"text": "Exportar las facturas a PDF", "apart": true})
	did[toldIdea](c, "add_idea", fields{"text": "Exportar los clientes a una hoja"})
	did[toldIdea](c, "drop_idea", fields{"id": first.ID})
	if got := did[toldIdeas](c, "list_ideas", nil); got.Total != 2 {
		t.Errorf("the ideas are %+v", got)
	}
}

func TestAnIssueIsCreatedOnlyWithItsWholeDefinition(t *testing.T) {
	c := setupSession(t)
	idea := did[toldIdea](c, "add_idea", fields{"text": "Gift cards"})
	for _, x := range []struct {
		without fields
		lacks   string
	}{
		{fields{"title": nil}, "title"},
		{fields{"why": nil}, "why"},
		{fields{"why": "  "}, "why"},
		{fields{"what": nil}, "what: what changes"},
		{fields{"what": []string{" "}}, "what: what changes"},
		{fields{"done_when": nil}, "done_when: when it is done"},
		{fields{"done_when": []fields{{"point": "It sells", "proof": ""}}}, `the proof of "It sells"`},
		{fields{"done_when": []fields{{"point": "", "proof": "a test"}}}, `the point that "a test" proves`},
		{fields{"out": nil}, "out: what it leaves out"},
		{fields{"decided": nil}, "decided: what is decided"},
		{fields{"decided": []fields{{"what": "Blue"}}}, `who decided "Blue"`},
		{fields{"decided": []fields{{"what": "Blue", "by": "someone"}}}, `who decided "Blue"`},
	} {
		in := defined(x.without)
		in["idea"], in["start"] = idea.ID, true
		c.refused("create_issue", in, "not created", x.lacks)
	}
	c.refused("create_issue", fields{"idea": idea.ID}, "title", "project", "why", "what", "done_when", "out", "decided", "stays an idea", "add what is known to the idea "+idea.ID+" with edit_idea")
	// With no idea, nothing of what was said is kept yet.
	c.refused("create_issue", defined(fields{"why": nil}), "why", "note what is known with add_idea", "nothing of this call is kept")
	if all, err := c.s.Store.OwnIssues(); err != nil || len(all) != 0 {
		t.Errorf("a definition that lacks a part made %+v, %v", all, err)
	}
	if got := did[toldIdeas](c, "list_ideas", nil); got.Total != 1 {
		t.Errorf("the idea is no longer open: %+v", got)
	}
}

func TestASessionCreatesReadsEditsOrdersAndDropsIssues(t *testing.T) {
	c := setupSession(t)
	idea := did[toldIdea](c, "add_idea", fields{"text": "Gift cards", "captures": []string{c.file("shop.png", shot)}})
	first := did[toldIssue](c, "create_issue", defined(fields{"idea": idea.ID, "priority": 2, "labels": []string{"shop"}}))
	if first.Ref != "BLM-1" || first.State != "open" || first.Repo != "acme/api" || first.Task != "" || !strings.Contains(first.Note, "start_issue BLM-1") {
		t.Fatalf("the issue is %+v", first)
	}
	got := did[toldIssue](c, "get_issue", fields{"ref": "blm-1"})
	d := got.Own.Definition
	if len(got.Missing) != 0 || got.Own.Idea.ID != idea.ID || len(got.Own.Files) != 1 || d.Why != "Customers ask for them" || len(d.What) != 1 ||
		d.DoneWhen[0].Proof != "a test that buys one" || d.Out[0] != "Cards that are posted" || d.Decided[1].By != store.ByAgent {
		t.Errorf("read, it is %+v", got)
	}
	if i := did[toldIdeas](c, "list_ideas", fields{"id": idea.ID}).Ideas[0]; i.State != "issue" || i.Issue != "BLM-1" {
		t.Errorf("its idea is %+v", i)
	}

	edited := did[toldIssue](c, "edit_issue", fields{"ref": "BLM-1", "title": "Sell cards", "out": []string{"Paper"}, "remove_captures": []string{got.Own.Files[0].ID},
		"captures": []string{c.file("new.png", shot)}})
	if d := edited.Own.Definition; edited.Title != "Sell cards" || d.Out[0] != "Paper" || d.Why != "Customers ask for them" || len(edited.Own.Files) != 1 || edited.Own.Files[0].Name != "new.png" {
		t.Errorf("edited, it is %+v", edited)
	}
	c.refused("edit_issue", fields{"ref": "BLM-1", "out": []string{}}, "not changed", "out: what it leaves out")
	c.refused("get_issue", fields{"ref": "BLM-9"}, "BLM-9", "list_issues")

	second := did[toldIssue](c, "create_issue", defined(fields{"project": nil, "repo": "api", "title": "Second", "start_mode": "auto", "after": []string{"BLM-1"}}))
	if second.Project != "Bloom" || !strings.Contains(second.Note, "on its own") {
		t.Errorf("the issue of a repository is %+v", second)
	}
	task, err := c.s.Store.Add(store.Task{Source: listSource, Text: "x", State: store.Backlog})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		to   fields
		want int
	}{{fields{"position": 1}, 1}, {fields{"move": "bottom"}, 3}, {fields{"before": task.ID}, 2}, {fields{"below": task.ID}, 3}, {fields{"before": "blm-1"}, 1}, {fields{"move": "down"}, 2}} {
		x.to["ref"] = second.Ref
		if at := did[toldIssue](c, "order_issue", x.to); at.Position != x.want {
			// The one below fills the place it leaves.
			t.Errorf("moved with %v it is at %d, want %d", x.to, at.Position, x.want)
		}
		if at := did[toldIssue](c, "get_issue", fields{"ref": second.Ref}).Own.Position; at == nil || *at != x.want {
			t.Errorf("moved with %v, get_issue does not say it is at %d, as order_issue does", x.to, x.want)
		}
	}
	c.refused("order_issue", fields{"ref": "BLM-1"}, "say its place")
	c.refused("order_issue", fields{"ref": "BLM-1", "before": "BLM-1"}, "BLM-1")
	c.refused("order_issue", fields{"ref": "BLM-1", "before": "BLM-2", "below": task.ID}, "not both")

	if got := did[toldIssue](c, "drop_issue", fields{"ref": "BLM-1"}); got.State != "dropped" {
		t.Errorf("dropped, it is %+v", got)
	}
	c.refused("drop_issue", fields{"ref": "BLM-1"}, "dropped")
	c.refused("order_issue", fields{"ref": "BLM-1", "move": "top"}, "only an open issue")
	c.refused("start_issue", fields{"ref": "BLM-1"}, "only an open issue")
}

func TestAnIssueStartsWithItsWholeDefinitionAndItsCaptures(t *testing.T) {
	c := setupSession(t)
	check := func(how string, got toldIssue) {
		t.Helper()
		task, err := c.s.Store.Get(got.Task)
		if err != nil || task.State != store.Queued || task.OwnIssue != got.Ref || len(task.Files) != 1 {
			t.Fatalf("%s: its task is %+v, %v", how, task, err)
		}
		for _, want := range []string{"Sell gift cards", "Customers ask for them", "The shop sells a card of 20, 50 or 100", "A card can be bought", "a test that buys one",
			"Cards that are posted", "They do not expire (decided by the user)", "The code has 12 letters"} {
			if !strings.Contains(task.Text, want) {
				t.Errorf("%s: its task lacks %q:\n%s", how, want, task.Text)
			}
		}
		if f := did[mcp.FollowingView](c, "following", nil); !slices.Contains(f.Tasks, got.Task) {
			t.Errorf("%s: the session follows %+v", how, f)
		}
	}
	captures := []string{c.file("shop.png", shot)}
	made := did[toldIssue](c, "create_issue", defined(fields{"captures": captures}))
	check("started apart", did[toldIssue](c, "start_issue", fields{"ref": made.Ref}))
	c.refused("start_issue", fields{"ref": made.Ref}, "only an open issue starts")
	c.refused("edit_issue", fields{"ref": made.Ref, "title": "x"}, "only an open issue")
	check("created and started", did[toldIssue](c, "create_issue", defined(fields{"captures": captures, "start": true})))
}

func TestAnIssueOfSeveralRepositoriesSaysWhichBeforeItStarts(t *testing.T) {
	c := setupSession(t)
	if err := c.s.Config.Update(func(cfg *config.Config) error {
		cfg.Repos = append(cfg.Repos, config.Repo{Source: "https://github.com/acme/web.git", Project: "Bloom"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	c.refused("create_issue", defined(fields{"start": true}), "repo", "acme/api", "acme/web")
	c.refused("create_issue", defined(fields{"repo": "engine"}), "Engine", "Bloom")
	c.refused("create_issue", defined(fields{"project": nil}), "say which", "Bloom")
	if all, _ := c.s.Store.OwnIssues(); len(all) != 0 {
		t.Errorf("a refused call kept %+v", all)
	}
	made := did[toldIssue](c, "create_issue", defined(nil))
	c.refused("start_issue", fields{"ref": made.Ref}, "which repository")
	if got := did[toldIssue](c, "start_issue", fields{"ref": made.Ref, "repo": "web"}); got.Repo != "acme/web" || got.Task == "" {
		t.Errorf("started, it is %+v", got)
	}
}

func TestTheToolsFollowAProjectThatChangedItsName(t *testing.T) {
	c := setupSession(t)
	// With two repositories, an issue may have none yet: only the name of its project says whose it is.
	called := func(name string) {
		t.Helper()
		if err := c.s.Config.Update(func(cfg *config.Config) error {
			if len(cfg.Repos) == 2 {
				cfg.Repos = append(cfg.Repos, config.Repo{Source: "https://github.com/acme/web.git"})
			}
			cfg.Repos[0].Project, cfg.Repos[2].Project = name, name
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	called("Bloom")
	made := did[toldIssue](c, "create_issue", defined(nil))
	idea := did[toldIdea](c, "add_idea", fields{"text": "A calendar for the gardeners", "project": "Bloom"})
	if made.Repo != "" {
		t.Fatalf("of a project with two repositories, it is of %s", made.Repo)
	}
	// The name changes ahead of each call, for no other to have caught up with it.
	for i, x := range []struct {
		tool string
		in   fields
	}{
		{"edit_issue", fields{"ref": made.Ref, "title": "Sell gift cards by email"}},
		{"edit_issue", fields{"ref": made.Ref, "out": []string{"Cards sent by post"}}},
		{"get_issue", fields{"ref": made.Ref}},
		{"edit_idea", fields{"id": idea.ID, "add": "With the dates to sow"}},
		{"create_issue", defined(fields{"idea": idea.ID, "project": nil})},
	} {
		name := fmt.Sprintf("Garden %d", i+1)
		called(name)
		if got, err := c.call(x.tool, x.in); err != nil || !strings.Contains(got, `"project":"`+name+`"`) {
			t.Errorf("%s once its project is called %s = %s, %v", x.tool, name, got, err)
		}
	}
	// The server of the one project knows it by its new name, and what it had as its own.
	called("Orchard")
	c.s.Tools.Project = "Orchard"
	if got := did[toldIssue](c, "start_issue", fields{"ref": made.Ref, "repo": "web"}); got.Repo != "acme/web" || got.Task == "" {
		t.Errorf("started once its project is called otherwise, it is %+v", got)
	}
}

func TestAnIssueNotDefinedInTheAppSaysWhatItLacks(t *testing.T) {
	c := setupSession(t)
	ref := ask[issueCard](c.kit, 200, "POST", "/api/issues", fields{"title": "Gift cards", "project": "Bloom"}).Ref
	if got := did[toldIssue](c, "get_issue", fields{"ref": ref}); len(got.Missing) != 5 {
		t.Errorf("it lacks %q", got.Missing)
	}
	c.refused("edit_issue", fields{"ref": ref, "why": "They ask"}, "not changed", "what", "decided")
	in := defined(fields{"ref": ref, "title": nil, "project": nil})
	if got := did[toldIssue](c, "edit_issue", in); len(got.Missing) != 0 || got.Own.Definition.Why == "" {
		t.Errorf("defined, it is %+v", got)
	}
}

func TestTheToolsKeepNothingOfAProjectOfLinear(t *testing.T) {
	c := setupSession(t)
	idea := did[toldIdea](c, "add_idea", fields{"text": "Faster engine"})
	made := did[toldIssue](c, "create_issue", defined(nil))
	for tool, in := range map[string]fields{"add_idea": {"text": "Louder", "project": "Engine"}, "edit_idea": {"id": idea.ID, "project": "Engine"},
		"create_issue": defined(fields{"project": "Engine", "start": true}), "edit_issue": {"ref": made.Ref, "project": "Engine"}} {
		c.refused(tool, in, "go in Linear", "BLO")
	}
	c.refused("create_issue", defined(fields{"project": nil, "repo": "acme/engine"}), "go in Linear")
	// It says so before it asks for anything: what it lacks is not to be settled with the user for nothing.
	open := did[toldIdea](c, "add_idea", fields{"text": "Quieter engine for the night"})
	for tool, in := range map[string]fields{"create_issue": {"title": "Louder", "project": "Engine"}, "edit_issue": {"ref": made.Ref, "project": "Engine", "out": []string{}},
		"add_idea": {"text": open.Text, "project": "Engine", "captures": []string{"/no/such.png"}}, "edit_idea": {"id": idea.ID, "project": "Engine", "captures": []string{"/no/such.png"}}} {
		out, err := c.call(tool, in)
		if err == nil || !strings.Contains(err.Error(), "go in Linear") || strings.Contains(err.Error(), "lacks") {
			t.Errorf("%s %v of a project of Linear = %s, %v", tool, in, out, err)
		}
	}
	for _, in := range []fields{{"repo": "acme/engine"}, {"repo": "acme/engine", "idea": idea.ID, "start": true}} {
		if out, err := c.call("create_issue", in); err == nil || !strings.Contains(err.Error(), "go in Linear") || strings.Contains(err.Error(), "lacks") {
			t.Errorf("create_issue %v, half defined, of a project of Linear = %s, %v", in, out, err)
		}
	}
	did[toldIdea](c, "drop_idea", fields{"id": open.ID})
	if got := did[toldIdeas](c, "list_ideas", fields{"project": "Engine"}); got.Total != 0 || !strings.Contains(got.Note, "go in Linear") {
		t.Errorf("the ideas of a project of Linear are %+v", got)
	}
	if got := did[toldIdeas](c, "list_ideas", fields{"project": "Bloom"}); got.Note != "" {
		t.Errorf("the ideas of a project of kamar's say %q", got.Note)
	}
	ideas, _ := c.s.Store.Ideas()
	issues, _ := c.s.Store.OwnIssues()
	if len(ideas) != 2 || ideas[0].Project != "" || ideas[1].Project != "" || len(issues) != 1 || issues[0].Project != "Bloom" {
		t.Errorf("kamar keeps %+v and %+v", ideas, issues)
	}
}

func TestACaptureThatIsNoneKeepsNothing(t *testing.T) {
	c := setupSession(t)
	idea := did[toldIdea](c, "add_idea", fields{"text": "Gift cards"})
	made := did[toldIssue](c, "create_issue", defined(nil))
	good := c.file("shop.png", shot)
	for path, why := range map[string]string{c.file("notes.png", []byte("only text")): "is no capture", c.file("empty.png", nil): "is empty", "shop.png": "absolute path",
		filepath.Dir(good): "is no file", "/no/such.png": "/no/such.png"} {
		captures := []string{good, path}
		for tool, in := range map[string]fields{"add_idea": {"text": "Calendar"}, "edit_idea": {"id": idea.ID}, "create_issue": defined(nil), "edit_issue": {"ref": made.Ref}} {
			in["captures"] = captures
			c.refused(tool, in, why)
		}
	}
	kept, _ := os.ReadDir(store.CapturesDir(c.s.Data))
	ideas, _ := c.s.Store.Ideas()
	issues, _ := c.s.Store.OwnIssues()
	if len(kept) != 0 || len(ideas) != 1 || len(issues) != 1 {
		t.Errorf("kamar keeps %v, %+v and %+v", kept, ideas, issues)
	}
}

func TestAnotherComputerSendsTheCapturesItsSessionNames(t *testing.T) {
	c := setupSession(t)
	here := c.file("shop.png", shot)
	far := mcp.WithMachine(mcp.WithSession(context.Background(), c.id), "laptop")
	send := func(line string) string {
		t.Helper()
		out, err := c.s.Tools.Handle(far, []byte(line))
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	line := func(path string) string {
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"add_idea","arguments":{"text":"Gift cards","captures":[%q]}}}`, path)
	}
	// A path of the other computer is never read here.
	if got := send(line(here)); !strings.Contains(got, "did not come from laptop") {
		t.Errorf("without its file, the capture of another computer = %s", got)
	}
	if got := send(string(mcp.WithCaptures([]byte(line("/no/such.png"))))); !strings.Contains(got, "on laptop: reading /no/such.png") {
		t.Errorf("a capture the other computer cannot read = %s", got)
	}
	carried := mcp.WithCaptures([]byte(line(here)))
	if err := os.Remove(here); err != nil {
		t.Fatal(err)
	}
	if got := send(string(carried)); strings.Contains(got, `"isError":true`) || !strings.Contains(got, "shop.png") {
		t.Errorf("a capture that came with the call = %s", got)
	}
}
