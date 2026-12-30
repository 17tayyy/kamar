package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/store"
)

// ask does what the app asks and gives what it answers, which has to have status want.
func ask[T any](k *kit, want int, method, path string, in any) T {
	k.t.Helper()
	if in == nil {
		in = fields{}
	}
	body, _ := json.Marshal(in)
	code, out := k.do(method, path, string(body))
	var v T
	if err := json.Unmarshal([]byte(out), &v); code != want || err != nil {
		k.t.Fatalf("%s %s = %d %s, want %d", method, path, code, out, want)
	}
	return v
}

type fields map[string]any

// setupBloom is a kamar with the project Bloom, of one repository, and Engine, whose issues are in Linear.
func setupBloom(t *testing.T) *kit {
	t.Helper()
	k := setupLists(t)
	if err := k.s.Config.Update(func(c *config.Config) error {
		c.Repos = []config.Repo{{Source: listSource, Project: "Bloom", Gates: []string{"go test ./..."}},
			{Source: "https://github.com/acme/engine.git", Project: "Engine", Linear: config.LinearRepo{Team: "BLO"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return k
}

func aCapture(name string, data []byte) fields {
	return fields{"name": name, "type": "image/png", "data": b64(data)}
}

func boardIssueOf(v boardView, ref string) (boardIssue, bool) {
	i := slices.IndexFunc(v.Issues, func(c boardIssue) bool { return c.Issue == ref })
	if i < 0 {
		return boardIssue{}, false
	}
	return v.Issues[i], true
}

func TestAnIdeaBecomesAnIssueThatIsDefinedStartedAndDone(t *testing.T) {
	k := setupBloom(t)
	idea := ask[ideaView](k, 200, "POST", "/api/ideas", fields{"text": "Gift cards\nas in the shop", "files": []fields{aCapture("shot.png", shot)}})
	if len(idea.Files) != 1 || idea.Files[0].Type != "image/png" || idea.From != "app" {
		t.Fatalf("the idea is %+v", idea)
	}
	if code, h, data := k.get("/api/captures/" + idea.Files[0].ID); code != 200 || h.Get("Content-Type") != "image/png" || string(data) != string(shot) {
		t.Errorf("its capture = %d %v", code, h)
	}
	if v := k.board(""); len(v.Ideas) != 1 || v.Ideas[0].ID != idea.ID || v.Ideas[0].Files != 1 || v.Ideas[0].Title != "Gift cards" {
		t.Errorf("the board's ideas are %+v", v.Ideas)
	}
	if code, out := k.do("POST", "/api/ideas/"+idea.ID+"/issue", `{}`); code != http.StatusConflict || !strings.Contains(out, "project") {
		t.Errorf("an idea with no project made an issue = %d %s", code, out)
	}
	ask[ideaView](k, 200, "POST", "/api/ideas/"+idea.ID, fields{"project": "Bloom"})
	made := ask[issueCard](k, 200, "POST", "/api/ideas/"+idea.ID+"/issue", fields{"priority": 2, "labels": []string{"shop"}})
	// BLO is the key of Engine's team in Linear.
	if made.Ref != "BLM-1" || made.Kind != kindOwn || made.Title != "Gift cards" || made.PriorityLabel != "High" || made.Repo != "acme/api" || made.Own.Idea.State != store.IdeaIssue ||
		len(made.Own.Files) != 1 || made.Task != nil || *made.Own.Position != 0 {
		t.Fatalf("the issue is %+v, %+v", made, made.Own)
	}
	if other := ask[issueCard](k, 200, "POST", "/api/issues", fields{"title": "Coupons", "project": "Bloom", "labels": []string{"prices", "shop"}}); !slices.Equal(other.Own.ProjectLabels, []string{"shop", "prices"}) {
		t.Errorf("the labels of its project are %v", other.Own.ProjectLabels)
	}
	v := k.board("")
	if c, ok := boardIssueOf(v, made.Ref); !ok || c.IssueKind != kindOwn || len(v.Ideas) != 0 || c.Kind != kindOwn || c.Defined || c.Files != 1 || c.Starts != startsPerson || c.Task != "" {
		t.Errorf("the board has the issue as %+v, and the ideas %+v", c, v.Ideas)
	}
	definition := fields{"why": "They ask for it", "what": []string{"Sell them"}, "done_when": []fields{{"point": "One can be bought", "proof": "a test"}},
		"decided": []fields{{"what": "They do not expire", "by": "person"}}}
	defined := ask[issueCard](k, 200, "POST", "/api/issues/"+made.Ref, fields{"definition": definition})
	if !strings.Contains(defined.Body, "- They do not expire (decided by the user)") {
		t.Errorf("once defined it says %s", defined.Body)
	}
	if c, _ := boardIssueOf(k.board(""), made.Ref); !c.Defined {
		t.Errorf("the board has the defined issue as %+v", c)
	}
	started := ask[struct{ ID, Issue, State string }](k, 200, "POST", "/api/issues/"+made.Ref+"/start", nil)
	task, err := k.s.Store.Get(started.ID)
	if err != nil || task.State != store.Queued || task.OwnIssue != made.Ref || task.Issue != "" || len(task.Files) != 1 || len(task.Gates) != 1 ||
		!strings.HasPrefix(task.Text, "Gift cards\n\n**Why**\nThey ask for it") {
		t.Fatalf("its task is %+v, %v", task, err)
	}
	v = k.board("")
	if _, ok := boardIssueOf(v, made.Ref); ok || len(v.Working) != 1 || v.Working[0].Issue != made.Ref || v.Working[0].IssueKind != kindOwn {
		t.Errorf("once started the board has it with the issues = %v, and at work %+v", ok, v.Working)
	}
	if code, _ := k.do("POST", "/api/issues/"+made.Ref+"/start", "{}"); code != http.StatusConflict {
		t.Errorf("starting it again = %d", code)
	}
	if code, out := k.do("POST", "/api/issues/"+made.Ref+"/drop", "{}"); code != http.StatusConflict || !strings.Contains(out, task.ID) {
		t.Errorf("dropping it while it runs = %d %s", code, out)
	}
	finish := func(state store.State) {
		t.Helper()
		if err := k.s.Store.Start(task.ID); err != nil {
			t.Fatal(err)
		}
		if err := k.s.Store.Finish(task.ID, state, nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	finish(store.Failed)
	if v = k.board(""); len(v.Ended) != 1 || v.Ended[0].Issue != made.Ref || v.Ended[0].Kind != endedFailed {
		t.Errorf("once it failed the board has %+v", v.Ended)
	}
	if err := k.s.Store.Answer(task.ID, "go on"); err != nil {
		t.Fatal(err)
	}
	finish(store.Done)
	if err := k.s.Store.SetPR(task.ID, 5, "https://github.com/acme/api/pull/5"); err != nil {
		t.Fatal(err)
	}
	pull := github.Pull{Number: 5, State: "closed", URL: "https://github.com/acme/api/pull/5"}
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: task.ID, Pull: pull}); err != nil {
		t.Fatal(err)
	}
	if _, ok := boardIssueOf(k.board(""), made.Ref); !ok {
		t.Error("once its pull request closed the board does not have the issue open")
	}
	now := time.Now()
	pull.Merged = &now
	if err := k.s.Store.SavePull(store.Pull{Repo: "acme/api", TaskID: task.ID, Pull: pull}); err != nil {
		t.Fatal(err)
	}
	if _, ok := boardIssueOf(k.board(""), made.Ref); ok {
		t.Error("once its pull request merged the board has the issue open")
	}
	if got := ask[issueCard](k, 200, "GET", "/api/issues/one?ref="+made.Ref, nil); got.State != string(store.IssueDone) || got.Task == nil || got.Task.ID != task.ID {
		t.Errorf("once done it is %+v", got)
	}
}

func TestAProjectOfLinearKeepsNoIdeasNorIssuesInKamar(t *testing.T) {
	k := setupBloom(t)
	inLinear := map[string]bool{}
	for _, p := range k.frame().Projects {
		inLinear[p.Name] = p.Linear
	}
	if len(inLinear) != 2 || !inLinear["Engine"] || inLinear["Bloom"] {
		t.Errorf("the frame says of each project whether its issues go in Linear: %v", inLinear)
	}
	idea := ask[ideaView](k, 200, "POST", "/api/ideas", fields{"text": "x"})
	for path, in := range map[string]fields{"/api/ideas": {"text": "x", "project": "Engine"}, "/api/issues": {"title": "x", "project": "Engine"},
		"/api/ideas/" + idea.ID: {"project": "Engine"}, "/api/ideas/" + idea.ID + "/issue": {"project": "Engine"}} {
		got := ask[map[string]string](k, http.StatusConflict, "POST", path, in)
		if got["goes_in"] != "linear" || got["team"] != "BLO" || !strings.Contains(got["error"], "Linear") {
			t.Errorf("%s of a project of Linear = %v", path, got)
		}
	}
	if code, _ := k.do("POST", "/api/issues", `{"title":"x","project":"Nowhere"}`); code != http.StatusBadRequest {
		t.Errorf("an issue of a project there is not = %d", code)
	}
}

func TestAnIssueOfLinearSaysTheRepositoryAndTheProjectOfItsCard(t *testing.T) {
	shop := config.Repo{Source: listSource, Project: "Shop"}
	engine := config.Repo{Source: "https://github.com/acme/engine.git", Project: "Engine", Linear: config.LinearRepo{Team: "PAY"}}
	untied := config.Repo{Source: engine.Source, Project: "Engine"}
	for name, c := range map[string]struct {
		repos         []config.Repo
		repo, project string
	}{
		"the only one":              {[]config.Repo{shop}, "acme/api", "Shop"},
		"the one of its team":       {[]config.Repo{shop, engine}, "acme/engine", "Engine"},
		"none kamar can tell to be": {[]config.Repo{shop, untied}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			k := setupLists(t)
			if err := k.s.Config.Update(func(cfg *config.Config) error {
				cfg.Repos = c.repos
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			lin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, _ := io.ReadAll(r.Body)
				if strings.Contains(string(data), "omments") {
					fmt.Fprint(w, `{"data":{"issue":{"comments":{"nodes":[]}}}}`)
					return
				}
				fmt.Fprint(w, `{"data":{"issue":{"identifier":"PAY-1","title":"Pay in two","team":{"key":"PAY"},"project":{"name":"Payments"},"state":{"name":"Todo","type":"unstarted"}}}}`)
			}))
			t.Cleanup(lin.Close)
			t.Cleanup(k.s.Settle)
			k.s.Sources = map[string]Source{"linear": LinearIssues{Config: k.s.Config, Key: func() (string, error) { return "lin", nil }, URL: lin.URL}}
			if err := k.s.Store.SetCached(linearKey(k.s.Config.Get()), store.Cached{Value: []byte(`[{"identifier":"PAY-1","title":"Pay in two","team":"PAY","project":"Payments"}]`), At: time.Now()}); err != nil {
				t.Fatal(err)
			}
			card, ok := boardIssueOf(k.board(""), "PAY-1")
			if !ok || card.Repo != c.repo || card.Project != c.project {
				t.Errorf("its card has %q and %q, %v", card.Repo, card.Project, ok)
			}
			if got := ask[issueCard](k, 200, "GET", "/api/issues/one?ref=PAY-1&kind=linear", nil); got.Repo != c.repo || got.Project != c.project {
				t.Errorf("read whole it has %q and %q", got.Repo, got.Project)
			}
		})
	}
}

// What a pull request of somebody else names in Linear reaches who reviews it only when it is of its project.
func TestTheTextOfAnIssueOfLinearIsGivenOnlyToItsProject(t *testing.T) {
	k := setupLists(t)
	shop := config.Repo{Source: listSource, Project: "Shop", Linear: config.LinearRepo{Team: "SHO"}}
	engine := config.Repo{Source: "https://github.com/acme/engine.git", Project: "Engine", Linear: config.LinearRepo{Team: "PAY"}}
	loose := config.Repo{Source: "https://github.com/acme/loose.git", Project: "Loose"}
	// These two share their team with engine, which goes before them, and one is only for a project of that team.
	till := config.Repo{Source: "https://github.com/acme/till.git", Project: "Till", Linear: config.LinearRepo{Team: "pay"}}
	mobile := config.Repo{Source: "https://github.com/acme/mobile.git", Project: "Mobile", Linear: config.LinearRepo{Team: "PAY", Project: "Apps"}}
	down := false
	lin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		switch {
		case down:
			w.WriteHeader(http.StatusServiceUnavailable)
		case strings.Contains(string(data), "PAY-1"):
			fmt.Fprint(w, `{"data":{"issue":{"identifier":"PAY-1","title":"Pay in two","description":"In two parts.","team":{"key":"PAY"},"state":{"name":"Todo","type":"unstarted"}}}}`)
		case strings.Contains(string(data), "PAY-2"):
			fmt.Fprint(w, `{"data":{"issue":{"identifier":"PAY-2","title":"Pay by phone","description":"With a tap.","team":{"key":"PAY"},"project":{"name":"Apps"},"state":{"name":"Todo","type":"unstarted"}}}}`)
		default:
			fmt.Fprint(w, `{"errors":[{"message":"Entity not found: Issue"}]}`)
		}
	}))
	t.Cleanup(lin.Close)
	key := func() (string, error) { return "lin", nil }
	for name, c := range map[string]struct {
		project, ref, text, fails string
		off, down                 bool
		// only leaves kamar one repository.
		only *config.Repo
	}{
		"the only repository, of another team":    {project: "Shop", ref: "PAY-1", only: &shop, fails: "not of the project"},
		"the only repository, of no team":         {project: "Loose", ref: "PAY-1", only: &loose, text: "PAY-1 Pay in two\n\nIn two parts."},
		"of its project":                          {project: "Engine", ref: "PAY-1", text: "PAY-1 Pay in two\n\nIn two parts."},
		"of another":                              {project: "Shop", ref: "PAY-1", fails: "not of the project"},
		"of a team two projects share":            {project: "Till", ref: "PAY-1", text: "PAY-1 Pay in two\n\nIn two parts."},
		"of a shared team, and its project there": {project: "Mobile", ref: "PAY-2", text: "PAY-2 Pay by phone\n\nWith a tap."},
		"of a shared team, not of its project":    {project: "Mobile", ref: "PAY-1", fails: "not of the project"},
		"no issue at all":                         {project: "Engine", ref: "UTF-8"},
		"with Linear down":                        {project: "Engine", ref: "PAY-1", down: true, fails: "503"},
		"without Linear, in a project of it":      {project: "Engine", ref: "PAY-1", off: true, fails: "connect Linear"},
		"without Linear, in one that has no team": {project: "Loose", ref: "PAY-1", off: true},
	} {
		down = c.down
		if err := k.s.Config.Update(func(cfg *config.Config) error {
			if cfg.Repos = []config.Repo{shop, engine, loose, till, mobile}; c.only != nil {
				cfg.Repos = []config.Repo{*c.only}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		k.s.Sources = map[string]Source{"linear": LinearIssues{Config: k.s.Config, Key: key, URL: lin.URL}}
		if c.off {
			k.s.Sources = map[string]Source{}
		}
		text, err := k.s.LinearText(t.Context(), c.project, c.ref)
		if text != c.text || (err != nil) != (c.fails != "") || err != nil && !strings.Contains(err.Error(), c.fails) {
			t.Errorf("%s: %q, %v", name, text, err)
		}
	}
}

func TestAReferenceOfKamarsOwnIsNotTakenForOneOfLinear(t *testing.T) {
	k := setupBloom(t)
	var asked []string
	lin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		asked = append(asked, string(data))
		if strings.Contains(string(data), "omments") {
			fmt.Fprint(w, `{"data":{"issue":{"comments":{"nodes":[{"body":"I agree","user":{"name":"Ana"}}]}}}}`)
			return
		}
		fmt.Fprint(w, `{"data":{"issue":{"identifier":"BLM-1","title":"Of Linear","description":"theirs","team":{"key":"BLM"},"state":{"name":"Todo","type":"unstarted"}}}}`)
	}))
	t.Cleanup(lin.Close)
	t.Cleanup(k.s.Settle)
	made := ask[issueCard](k, 200, "POST", "/api/issues", fields{"title": "Of kamar", "project": "Bloom"})
	if made.Ref != "BLM-1" {
		t.Fatalf("the issue is %s", made.Ref)
	}
	k.s.Sources = map[string]Source{"linear": LinearIssues{Config: k.s.Config, Key: func() (string, error) { return "lin", nil }, URL: lin.URL}}
	if got := ask[issueCard](k, 200, "GET", "/api/issues/one?ref=blm-1", nil); got.Kind != kindOwn || got.Title != "Of kamar" || len(asked) != 0 {
		t.Errorf("read by its reference it is %+v, and Linear was asked %v", got.issueView, asked)
	}
	if got := ask[issueCard](k, 200, "GET", "/api/issues/one?ref=BLM-1&kind=linear", nil); got.Kind != kindLinear || got.Title != "Of Linear" || got.Body != "theirs" ||
		len(got.Comments) != 1 || got.Own != nil || got.Task != nil {
		t.Errorf("the one of Linear is %+v", got)
	}
	asked = nil
	took := ask[struct{ ID string }](k, 200, "POST", "/api/issues/take", fields{"ref": "BLM-1", "repo": "acme/api", "start": true})
	task, err := k.s.Store.Get(took.ID)
	if err != nil || task.OwnIssue != "BLM-1" || task.Issue != "" || len(asked) != 0 {
		t.Errorf("started it is %+v, %v, and Linear was asked %v", task, err, asked)
	}
	if with, _ := k.s.Store.IssuesWithTask(); len(with) != 0 {
		t.Errorf("the issues of outside with a task are %v", with)
	}
	if _, ok, _ := k.s.Store.ForIssue("BLM-1"); ok {
		t.Error("its task passes for that of the issue of Linear")
	}
	theirs := ask[struct{ ID string }](k, 200, "POST", "/api/issues/take", fields{"ref": "BLM-1", "kind": "linear", "repo": "acme/api"})
	if task, err := k.s.Store.Get(theirs.ID); err != nil || task.Issue != "BLM-1" || task.OwnIssue != "" || !strings.Contains(task.Text, "Of Linear") {
		t.Errorf("that of Linear, taken by its kind, is %+v, %v", task, err)
	}
	if code, out := k.do("POST", "/api/issues/one", "{}"); code == 200 {
		t.Errorf("an issue called one was edited: %s", out)
	}
	if _, err := k.s.Tools.Call(t.Context(), "add_task", json.RawMessage(`{"repo":"acme/api","task":"x","issue":"BLM-1"}`)); err == nil || !strings.Contains(err.Error(), "kind linear") {
		t.Errorf("a task of it, with no word of which = %v, want both named", err)
	}
	if _, err := k.s.Tools.Call(t.Context(), "add_task", json.RawMessage(`{"repo":"acme/api","task":"x","issue":"BLM-1","kind":"linear"}`)); err != nil {
		t.Errorf("a task of the one of Linear = %v", err)
	}
	if of, ok, _ := k.s.Store.ForIssue("BLM-1"); !ok || of.OwnIssue != "" || of.ID == took.ID {
		t.Errorf("the task of the one of Linear is %+v", of)
	}
	if now, err := k.s.Store.GetOwnIssue("BLM-1"); err != nil || now.Task != took.ID {
		t.Errorf("and kamar's own is carried out by %s, %v", now.Task, err)
	}
}

func TestTheIssuesOfKamarAreOneMoreSource(t *testing.T) {
	k := setupBloom(t)
	first := k.add(store.Task{Text: "waits", State: store.Backlog, Issue: "acme/api#3"})
	k.issueSources(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/engine/") {
			fmt.Fprint(w, `[]`)
			return
		}
		if strings.Contains(r.URL.Path, "comments") {
			fmt.Fprint(w, `[{"body":"me too","user":{"login":"ana"}}]`)
			return
		}
		one := `{"number":%d,"title":"%s","body":"in detail","state":"open","comments":1,"html_url":"https://github.com/acme/api/issues/%d","user":{"login":"bea"},"updated_at":"2026-01-02T03:04:05Z"}`
		if strings.HasSuffix(r.URL.Path, "/issues/4") {
			fmt.Fprintf(w, one, 4, "of GitHub", 4)
			return
		}
		fmt.Fprintf(w, "["+one+","+one+"]", 3, "taken", 3, 4, "of GitHub", 4)
	})
	urgent := ask[issueCard](k, 200, "POST", "/api/issues", fields{"title": "urgent", "project": "Bloom", "priority": 1, "start_mode": "auto", "after": []string{first.ID}})
	later := ask[issueCard](k, 200, "POST", "/api/issues", fields{"title": "later", "project": "Bloom", "after": []string{urgent.Ref}})
	kinds := func() string {
		t.Helper()
		var out []string
		for _, i := range ask[struct{ Issues []issueView }](k, 200, "GET", "/api/issues", nil).Issues {
			out = append(out, i.Kind+":"+i.Title)
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	if got := kinds(); got != "github:of GitHub, github:taken, kamar:later, kamar:urgent" {
		t.Errorf("the issues are %s", got)
	}
	order := func() string {
		return titles(k.board("").Issues, func(c boardIssue) string { return c.Kind + ":" + c.Title })
	}
	if got := order(); got != "kamar:urgent, github:waits, kamar:later, github:of GitHub" {
		t.Errorf("the board has them as %s", got)
	}
	ask[map[string]any](k, 200, "POST", "/api/issues/order", fields{"item": first.ID, "position": 0})
	ask[map[string]any](k, 200, "POST", "/api/issues/order", fields{"item": later.Ref, "position": 1})
	if got := order(); got != "github:waits, kamar:later, kamar:urgent, github:of GitHub" {
		t.Errorf("once moved the board has them as %s", got)
	}
	if c, _ := boardIssueOf(k.board(""), later.Ref); len(c.After) != 1 || c.After[0].Issue != urgent.Ref || c.After[0].Title != "urgent" {
		t.Errorf("the one after another is %+v", c)
	}
	if got := ask[issueCard](k, 200, "GET", "/api/issues/one?ref=acme/api%234", nil); got.Kind != kindGitHub || got.Body != "in detail" || len(got.Comments) != 1 || got.Task != nil {
		t.Errorf("the one of GitHub whole is %+v", got)
	}
	k.s.Tools.Issues = k.s.Issues
	if said, err := k.s.Tools.Call(t.Context(), "list_issues", json.RawMessage(`{"query":"urgent"}`)); err != nil || !strings.Contains(fmt.Sprint(said), "kind:kamar") {
		t.Errorf("list_issues gives %v, %v", said, err)
	}
	ask[issueCard](k, 200, "POST", "/api/issues/"+later.Ref+"/drop", nil)
	idea := ask[ideaView](k, 200, "POST", "/api/ideas", map[string]any{"text": "later, perhaps"})
	ask[ideaView](k, 200, "POST", "/api/ideas/"+idea.ID+"/drop", nil)
	found := ask[struct{ Items []Candidate }](k, 200, "GET", "/api/search?q=later", nil).Items
	if got := titles(found, func(c Candidate) string { return c.Kind + ":" + c.Title + ":" + c.State }); got != "kamar:later:dropped, idea:later, perhaps:dropped" {
		t.Errorf("the search finds %s", got)
	}
	if got := ask[issueCard](k, 200, "POST", "/api/issues/"+later.Ref+"/restore", nil); got.State != string(store.IssueOpen) {
		t.Errorf("taken back it is %s", got.State)
	}
	if got := ask[ideaView](k, 200, "POST", "/api/ideas/"+idea.ID+"/restore", nil); got.State != store.IdeaOpen {
		t.Errorf("the idea taken back is %s", got.State)
	}
	if v := k.board("?project=Engine"); len(v.Issues) != 0 || len(v.Ideas) != 0 {
		t.Errorf("the board of Engine has %+v and %+v", v.Issues, v.Ideas)
	}
}

func TestCapturesAreCheckedAndGoWithWhatHasThem(t *testing.T) {
	k := setupBloom(t)
	if code, out := k.do("POST", "/api/ideas", `{"text":"x","files":[{"name":"empty.png","data":""}]}`); code != http.StatusBadRequest || !strings.Contains(out, "empty") {
		t.Errorf("an empty capture = %d %s", code, out)
	}
	big := aCapture("big.png", make([]byte, 11<<20))
	idea := ask[ideaView](k, 200, "POST", "/api/ideas", fields{"text": "x", "files": []fields{big, aCapture("../fake.png", []byte("no image"))}})
	if idea.Files[1].Name != "fake.png" || strings.HasPrefix(idea.Files[1].Type, "image/") {
		t.Errorf("the captures are %+v", idea.Files)
	}
	for name, size := range map[string]int{"over the limit along with those it has": 11 << 20, "over the limit alone": 21 << 20, "past what kamar reads": 30 << 20} {
		code, out := k.do("POST", "/api/ideas/"+idea.ID, fmt.Sprintf(`{"files":[{"name":"more.png","data":%q}]}`, b64(make([]byte, size))))
		if code != http.StatusBadRequest || !strings.Contains(out, "up to 20 MB in all") || strings.Contains(out, "attach_mb") {
			t.Errorf("%s = %d %s", name, code, out)
		}
	}
	path := func(c store.Capture) string { return filepath.Join(store.CapturesDir(k.s.Data), c.ID) }
	made := ask[issueCard](k, 200, "POST", "/api/ideas/"+idea.ID+"/issue", fields{"project": "Bloom", "keep": []string{idea.Files[0].ID}})
	if len(made.Own.Files) != 1 {
		t.Errorf("the issue keeps %+v", made.Own.Files)
	}
	ask[issueCard](k, 200, "POST", "/api/issues/"+made.Ref, fields{"keep": []string{}, "files": []fields{aCapture("new.png", shot)}})
	if _, err := os.Stat(path(idea.Files[0])); err != nil {
		t.Errorf("a capture the idea still has is gone: %v", err)
	}
	files := ask[issueCard](k, 200, "GET", "/api/issues/one?ref="+made.Ref, nil).Own.Files
	ask[issueCard](k, 200, "POST", "/api/issues/"+made.Ref, fields{"keep": []string{}})
	if _, err := os.Stat(path(files[0])); !os.IsNotExist(err) {
		t.Errorf("a capture nothing has stays: %v", err)
	}
}

func TestAComputerTakesOnlyTheCapturesOfTheTaskItRuns(t *testing.T) {
	k := setupBloom(t)
	desk := k.worker("desk", 1)
	made := ask[issueCard](k, 200, "POST", "/api/issues", fields{"title": "Gift cards", "project": "Bloom", "machine": "desk", "files": []fields{aCapture("shot.png", shot)}})
	other := ask[ideaView](k, 200, "POST", "/api/ideas", fields{"text": "x", "files": []fields{aCapture("other.png", shot)}})
	started := ask[struct{ ID string }](k, 200, "POST", "/api/issues/"+made.Ref+"/start", nil)
	if claimed := desk.claim("desk", 1, nil); !strings.Contains(claimed, started.ID) || !strings.Contains(claimed, made.Own.Files[0].ID) {
		t.Fatalf("the computer got %s", claimed)
	}
	path := "/api/worker/tasks/" + started.ID + "/captures/"
	if code, got := desk.do("GET", path+made.Own.Files[0].ID, ""); code != 200 || got != string(shot) {
		t.Errorf("the capture of its task = %d, %d bytes", code, len(got))
	}
	if code, _ := desk.do("GET", path+other.Files[0].ID, ""); code != http.StatusNotFound {
		t.Errorf("a capture of something else = %d", code)
	}
	if code, _ := k.do("GET", path+made.Own.Files[0].ID, ""); code != http.StatusForbidden {
		t.Errorf("the capture for a device that does not run the task = %d", code)
	}
}

func TestIdeasAndIssuesFollowAProjectThatChangesItsName(t *testing.T) {
	k := setupBloom(t)
	idea := ask[ideaView](k, 200, "POST", "/api/ideas", fields{"text": "x", "project": "Bloom"})
	made := ask[issueCard](k, 200, "POST", "/api/issues", fields{"title": "first", "project": "Bloom"})
	if err := k.s.Config.Update(func(c *config.Config) error { c.Repos[0].Project = "Garden"; return nil }); err != nil {
		t.Fatal(err)
	}
	if v := k.board("?project=Garden"); len(v.Ideas) != 1 || v.Ideas[0].ID != idea.ID || len(v.Issues) != 1 || v.Issues[0].Issue != made.Ref {
		t.Errorf("the board of the new name has %+v and %+v", v.Ideas, v.Issues)
	}
	if next := ask[issueCard](k, 200, "POST", "/api/issues", fields{"title": "second", "project": "Garden"}); next.Ref != "BLM-2" {
		t.Errorf("the next issue is %s", next.Ref)
	}
	ask[struct{ ID string }](k, 200, "POST", "/api/issues/"+made.Ref+"/start", nil)
}

func TestAnIssueGoesWithItsRepositoryToAnotherProject(t *testing.T) {
	k := setupBloom(t)
	repos := func(change func(rs []config.Repo) []config.Repo) {
		t.Helper()
		if err := k.s.Config.Update(func(c *config.Config) error { c.Repos = change(c.Repos); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	// Bloom has two, so that it goes on once one of them moves.
	repos(func(rs []config.Repo) []config.Repo {
		return append(rs, config.Repo{Source: "https://github.com/acme/web.git", Project: "Bloom"})
	})
	var refs []string
	for _, title := range []string{"first", "second"} {
		refs = append(refs, ask[issueCard](k, 200, "POST", "/api/issues", fields{"title": title, "project": "Bloom", "repo": "acme/api"}).Ref)
	}
	if got := ask[issueCard](k, 200, "POST", "/api/issues", fields{"title": "third", "project": "Bloom", "repo": "Web"}); got.Repo != "acme/web" {
		t.Errorf("one of web is of %s", got.Repo)
	}
	repos(func(rs []config.Repo) []config.Repo {
		return append(rs, config.Repo{Source: "https://github.com/other/web.git", Project: "Bloom"})
	})
	if got := ask[map[string]string](k, 400, "POST", "/api/issues", fields{"title": "x", "project": "Bloom", "repo": "web"}); !strings.Contains(got["error"], "owner/name") {
		t.Errorf("one of web, once there are two = %v", got)
	}
	repos(func(rs []config.Repo) []config.Repo { rs[0].Project = "Garden"; return rs })
	if got := ask[issueCard](k, 200, "POST", "/api/issues/"+refs[0], fields{"title": "renamed"}); got.Title != "renamed" || got.Project != "Garden" || got.Repo != "acme/api" {
		t.Errorf("edited once its repository moved it is %+v", got.issueView)
	}
	ask[struct{ ID string }](k, 200, "POST", "/api/issues/take", fields{"ref": refs[0], "repo": "acme/api", "start": true})
	repos(func(rs []config.Repo) []config.Repo { return rs[1:] })
	ask[issueCard](k, 200, "POST", "/api/issues/"+refs[1], fields{"start_mode": "auto"})
	if c, ok := boardIssueOf(k.board(""), refs[1]); !ok || c.Waits != queue.WaitsNoRepo || c.Starts != startsPerson {
		t.Errorf("with its repository gone from kamar the board has it as %+v", c)
	}
}

var shot = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)

func b64(data []byte) string { return base64.StdEncoding.EncodeToString(data) }

// get fetches path as the paired device, with the headers of the answer.
func (k *kit) get(path string) (int, http.Header, []byte) {
	k.t.Helper()
	req, _ := http.NewRequest("GET", k.url+path, nil)
	req.AddCookie(&http.Cookie{Name: cookie, Value: k.token})
	res, err := k.client.Do(req)
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, data
}
