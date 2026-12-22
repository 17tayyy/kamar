package factory

import (
	"strings"
	"testing"
)

func TestThePullRequestNamesTheOtherWorkOnTheSameFiles(t *testing.T) {
	var asked string
	var public bool
	f := Factory{Overlaps: func(id string, open bool) []Overlap {
		asked, public = id, open
		return []Overlap{{Pull: 8, Title: "Pager", Files: []string{"a.go", "b.go"}}, {Task: "cd34", Title: "Rework the retries", Files: []string{"a.go"}, More: 3},
			{Task: "ef56", Pull: 9, Title: "Secret plans", Files: []string{"b.go"}}}
	}}
	r := doneReport()
	body := f.PullRequest(r, Task{Text: "Add x"}, false).Body
	want := "\n## Other work on the same files\n\n- #8: `a.go`, `b.go`\n- kamar task cd34, at work (`Rework the retries`): `a.go`, 3 more\n- #9, which kamar task ef56 goes on with: `b.go`\n"
	if asked != r.ID || public || !strings.Contains(body, want) {
		t.Errorf("the body, of task %q:\n%s", asked, body)
	}
	t.Logf("the pull request:\n%s", body)

	f.Language = func() string { return "español" }
	es := f.PullRequest(r, Task{Text: "Añade x"}, false).Body
	if !strings.Contains(es, "\n## Otro trabajo en los mismos ficheros\n\n- #8: `a.go`, `b.go`\n- la tarea de kamar cd34, en marcha (`Rework the retries`): `a.go`, 3 más\n") {
		t.Errorf("in Spanish:\n%s", es)
	}
	// Anyone can see the open pull requests, and nobody the rest.
	open := f.PullRequest(r, Task{Text: "Add x"}, true).Body
	if !public || !strings.Contains(open, "\n## Other work on the same files\n\n- #8: `a.go`, `b.go`\n- #9: `b.go`\n") ||
		strings.Contains(open, "kamar") || strings.Contains(open, "Rework") || strings.Contains(open, "3 more") {
		t.Errorf("on a public repository:\n%s", open)
	}

	// The next round writes the section anew, or takes it away once there is no other work.
	f.Overlaps = func(string, bool) []Overlap { return nil }
	again, _ := keepWritten(es, f.PullRequest(r, Task{Text: "Añade x"}, false).Body, "")
	if strings.Contains(again, "mismos ficheros") || strings.Contains(again, "b.go") {
		t.Errorf("with no other work any more:\n%s", again)
	}
}
