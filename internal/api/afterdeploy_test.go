package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/mcp"
	"github.com/17tayyy/kamar/internal/store"
)

const leavesTheCharge = `{"Rounds":[{"Number":1,"Review":{"summary":"Fine.","findings":[],"accepted":[{"what":"It is not timed.","why":"It is short."}],` +
	`"after_deploy":[{"what":"Pay with a real card and see the charge.","why":"Only production has real cards."}]}}]}`

const realCharge = "Pay with a real card and see the charge."

// finished writes a task that is done with a report and its pull request, as its run does.
func (k *kit) finished(id, report, repo string, number int) {
	k.t.Helper()
	k.endedAs(id, store.Done, report, pr(repo, number))
}

func (k *kit) endedAs(id string, state store.State, report string, more map[string]any) {
	k.t.Helper()
	k.addRaw(id, store.Running, "", historyNow, more)
	if err := k.s.Store.Finish(id, state, json.RawMessage(report), ""); err != nil {
		k.t.Fatal(err)
	}
}

// todo is what the history has left to do, each as "repository: what", with the item that marks it.
func (k *kit) todo() (says []string, items []string) {
	k.t.Helper()
	for _, r := range k.toRelease("").Repos {
		for _, l := range r.Todo {
			says, items = append(says, r.Repo+": "+l.What), append(items, l.Item)
		}
	}
	return says, items
}

// ofTask is what the work of a task says is left to do after deploying it.
func (k *kit) ofTask(id string) string {
	k.t.Helper()
	code, body := k.do("GET", "/api/work/"+id, "")
	var v struct {
		Task struct {
			AfterDeploy []struct{ What, Repo, Item string } `json:"after_deploy"`
		} `json:"task"`
	}
	if err := json.Unmarshal([]byte(body), &v); code != http.StatusOK || err != nil {
		k.t.Fatalf("the work = %d %s", code, body)
	}
	if strings.Contains(body, "It is not timed.") {
		k.t.Errorf("the work tells what the reviewer accepted: %s", body)
	}
	var out []string
	for _, d := range v.Task.AfterDeploy {
		out = append(out, strings.TrimSpace(d.What+" "+d.Repo+" "+d.Item))
	}
	return strings.Join(out, ", ")
}

func (k *kit) nextOf(repo string) string {
	k.t.Helper()
	code, body := k.do("GET", "/api/next/"+repo, "")
	if code != http.StatusOK {
		k.t.Fatalf("the next release of %s = %d %s", repo, code, body)
	}
	return body
}

func TestWhatNeedsProductionStaysAfterTheReleaseUntilItIsMarked(t *testing.T) {
	for name, repo := range map[string]string{"with releases": "acme/api", "that ships on each merge": "acme/web", "without releases": "acme/docs"} {
		t.Run(name, func(t *testing.T) {
			k := setupHistory(t)
			day := historyNow
			if repo == "acme/api" {
				k.closed(repo, 1, "", "ann", "main", day.AddDate(0, 0, -9))
				k.release(repo, "v1", day.AddDate(0, 0, -8), 1)
			}
			k.finished("00000007", leavesTheCharge, repo, 7)
			if says, _ := k.todo(); len(says) != 0 {
				t.Fatalf("before it merges there is %q", says)
			}
			if got := k.ofTask("00000007"); got != realCharge {
				t.Errorf("before it merges its work says %q", got)
			}

			k.closed(repo, 7, "00000007", "kamar", "main", day.AddDate(0, 0, -1))
			waits := func(when string) string {
				t.Helper()
				says, items := k.todo()
				if len(says) != 1 || says[0] != repo+": #7 "+realCharge {
					t.Fatalf("%s there is %q", when, says)
				}
				if got := k.nextOf(repo); !strings.Contains(got, `"after_deploy":[{"item":"`+items[0]+`"`) || !strings.Contains(got, `"left_to_do":1`) {
					t.Errorf("%s the next release says %s", when, got)
				}
				if got, want := k.ofTask("00000007"), realCharge+" "+repo+" "+items[0]; got != want {
					t.Errorf("%s its work says %q, not %q", when, got, want)
				}
				return items[0]
			}
			item := waits("once merged")
			if repo == "acme/api" {
				k.release(repo, "v2", day, 7)
				waits("once released")
			}

			// A session marks it with no release taken.
			body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"check_release_item","arguments":{"repo":"` + repo + `","item":"` + item + `"}}}`
			if _, got := k.do("POST", "/api/mcp", body, mcp.SessionHeader, "s-1"); strings.Contains(got, `"isError":true`) {
				t.Fatalf("a session could not mark it: %s", got)
			}
			gone := func(when string) {
				t.Helper()
				if says, _ := k.todo(); len(says) != 0 {
					t.Errorf("%s there is %q", when, says)
				}
				if got := k.nextOf(repo); strings.Contains(got, realCharge) || !strings.Contains(got, `"left_to_do":0`) {
					t.Errorf("%s the next release says %s", when, got)
				}
				if got := k.ofTask("00000007"); got != "" {
					t.Errorf("%s its work says %q", when, got)
				}
			}
			gone("once marked")
			if repo == "acme/api" {
				k.release(repo, "v3", day.AddDate(0, 0, 1))
				gone("once another version is out")
			}

			// The user undoes it from the app, and does it again.
			check := func(done string) {
				t.Helper()
				if code, got := k.do("POST", "/api/next/"+repo+"/check", `{"item":"`+item+`","done":`+done+`}`); code != http.StatusOK {
					t.Fatalf("marking it as done %s = %d %s", done, code, got)
				}
			}
			check("false")
			waits("undone")
			check("true")
			gone("done again")
			if code, _ := k.do("POST", "/api/next/"+repo+"/check", `{"item":"deploy:999"}`); code != http.StatusBadRequest {
				t.Errorf("marking what is not there = %d", code)
			}
		})
	}
}

// What will not go in leaves nothing to do once deployed, unless it may still merge or did.
func TestTheWorkSaysWhatIsLeftToDoOnlyOfAChangeThatMayBeDeployed(t *testing.T) {
	const id, repo = "00000007", "acme/api"
	day := historyNow.AddDate(0, 0, -1)
	for name, c := range map[string]struct {
		state store.State
		more  map[string]any
		// pull has kamar follow its pull request, when it has one.
		pull func(*kit)
		want string
	}{
		"cancelled with no pull request":         {store.Cancelled, nil, nil, ""},
		"cancelled with its pull request open":   {store.Cancelled, pr(repo, 7), func(k *kit) { k.pull(7, id, "abc") }, realCharge},
		"cancelled with its pull request merged": {store.Cancelled, pr(repo, 7), func(k *kit) { k.closed(repo, 7, id, "kamar", "main", day) }, realCharge + " acme/api deploy:1"},
		"cancelled with its pull request closed": {store.Cancelled, pr(repo, 7), func(k *kit) { k.closed(repo, 7, id, "kamar", "", day) }, ""},
		"done with its pull request closed":      {store.Done, pr(repo, 7), func(k *kit) { k.closed(repo, 7, id, "kamar", "", day) }, ""},
		"done with its pull request open again":  {store.Done, pr(repo, 7), func(k *kit) { k.closed(repo, 7, id, "kamar", "", day); k.pull(7, id, "abc") }, realCharge},
	} {
		t.Run(name, func(t *testing.T) {
			k := setupHistory(t)
			k.endedAs(id, c.state, leavesTheCharge, c.more)
			if c.pull != nil {
				c.pull(k)
			}
			if got := k.ofTask(id); got != c.want {
				t.Errorf("its work says %q, not %q", got, c.want)
			}
		})
	}
}

// The history offers what is left to do from its own page, which has no filter in its address: the number of the filter says
// there is something, though no pull request waits for a release, and its list has it by its repository.
func TestTheHistorySaysThatSomethingIsLeftToDoOnceDeployed(t *testing.T) {
	others := map[string]string{"acme/api": "docs", "acme/web": "docs", "acme/docs": "api"}
	for name, repo := range map[string]string{"once released": "acme/api", "that ships on each merge": "acme/web", "without releases": "acme/docs"} {
		t.Run(name, func(t *testing.T) {
			k := setupHistory(t)
			k.finished("00000007", leavesTheCharge, repo, 7)
			k.closed(repo, 7, "00000007", "kamar", "main", historyNow.AddDate(0, 0, -1))
			after := ""
			if repo == "acme/api" {
				after = "v2"
				k.release(repo, after, historyNow, 7)
			}
			_, items := k.todo()
			v := k.history("")
			if v.Counts.ToRelease != 0 || v.Counts.AfterDeploy != 1 {
				t.Errorf("the numbers of the filters are %+v", v.Counts)
			}
			if v := k.toRelease(""); len(v.Repos) != 1 || v.Repos[0].Repo != repo || v.Repos[0].After != after || len(v.Repos[0].Rows) != 0 || len(v.Repos[0].Todo) != 1 || v.Repos[0].Since != nil {
				t.Errorf("its list has %+v", v.Repos)
			}
			other := "?project=" + others[repo]
			if v, list := k.history(other), k.toRelease(other); v.Counts.AfterDeploy != 0 || len(list.Repos) != 0 {
				t.Errorf("another project has %+v and %+v", v.Counts, list.Repos)
			}
			if code, got := k.do("POST", "/api/next/"+repo+"/check", `{"item":"`+items[0]+`"}`); code != http.StatusOK {
				t.Fatalf("marking it as done = %d %s", code, got)
			}
			if v, list := k.history(""), k.toRelease(""); v.Counts.AfterDeploy != 0 || len(list.Repos) != 0 {
				t.Errorf("once marked there is %+v and %+v", v.Counts, list.Repos)
			}
		})
	}
}

// What is left to do goes with the pull requests that wait where there are any, and is counted apart only where there are none.
func TestWhatIsLeftToDoIsCountedOnlyWhereNothingWaits(t *testing.T) {
	k := setupHistory(t)
	k.release("acme/api", "v1", historyNow.AddDate(0, 0, -8))
	for id, repo := range map[string]string{"00000007": "acme/api", "00000008": "acme/docs"} {
		k.finished(id, leavesTheCharge, repo, 7)
		k.closed(repo, 7, id, "kamar", "main", historyNow.AddDate(0, 0, -1))
	}
	if v := k.history(""); v.Counts.ToRelease != 1 || v.Counts.AfterDeploy != 1 {
		t.Errorf("the numbers of the filters are %+v", v.Counts)
	}
	if says, _ := k.todo(); len(says) != 2 {
		t.Errorf("its list has %q", says)
	}
}

func TestSearchingWhatIsLeftToDo(t *testing.T) {
	k := setupHistory(t)
	k.finished("00000007", leavesTheCharge, "acme/docs", 7)
	k.closed("acme/docs", 7, "00000007", "kamar", "main", historyNow)
	for query, want := range map[string]int{"?q=real+card": 1, "?q=nothing+like+it": 0, "?repo=acme/docs": 1, "?repo=acme/api": 0, "?project=docs": 1, "?project=api": 0} {
		if v := k.toRelease(query); len(v.Repos) != want || v.Count != 0 {
			t.Errorf("%s has %d repositories, and %d waiting: %+v", query, len(v.Repos), v.Count, v.Repos)
		}
	}
	if v := k.history("?filter=to_release&by=repo"); len(v.Releases) != 1 || len(v.Releases[0].Todo) != 1 {
		t.Errorf("the page has %+v", v.Releases)
	}
}
