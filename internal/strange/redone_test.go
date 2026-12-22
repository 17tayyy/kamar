package strange

import (
	"strings"
	"testing"
)

func TestAChangeIsDoneAgainPartByPart(t *testing.T) {
	const head = "---\nname: n\ndescription: d\nkind: pitfall\nscope: project:api\nsources: ['file:api/log.go']\n---\n\n"
	for _, c := range []struct{ name, base, now, change, want string }{
		{"an item each", "- a\n- b", "- a\n- b\n- c", "- a\n- b\n- d", "- a\n- b\n- c\n- d"},
		{"an item each, with no base", "", "L:\n- a\n- b\n- c", "L:\n- a\n- b\n- d", "L:\n- a\n- b\n- c\n- d"},
		{"the same item", "- a", "- c\n- a", "- a\n- c", "- c\n- a"},
		{"an item in its place", "- a\n- b", "- a\n- b, still", "- a\n- x\n- b", "- a\n- b, still\n- x"},
		{"one takes out what the other leaves", "- a\n- b\n- c", "- a, still\n- b\n- c", "- a\n- b", "- a, still\n- b"},
		{"one takes out what the other wrote again", "- a\n- b", "- a\n- b, still", "- a", "- a\n- b, still"},
		{"an item that goes on in the next line", "- a\n  one\n- b", "- a\n  one\n- b\n- c", "- a\n  two\n- b", "- a\n  two\n- b\n- c"},
		{"the same detail of two items", "- a\n  - x\n- b", "- a\n  - x\n- b\n- c", "- a\n  - x\n- b\n  - x", "- a\n  - x\n- b\n- c\n  - x"},
		{"a row each", "| k | v |\n|---|---|\n| a | 1 |", "| k | v |\n|---|---|\n| a | 1 |\n| b | 2 |", "| k | v |\n|---|---|\n| a | 1 |\n| c | 3 |", "| k | v |\n|---|---|\n| a | 1 |\n| b | 2 |\n| c | 3 |"},
		{"a line each of a paragraph", "one\ntwo\nthree\nfour", "ONE\ntwo\nthree\nfour", "one\ntwo\nthree\nFOUR", "ONE\ntwo\nthree\nFOUR"},
		{"the same prose", "one\ntwo\nthree", "one\nTWO\nthree", "one\nzwei\nthree", "one\nTWO\nthree\n\none\nzwei\nthree"},
		{"the same prose over a list", "one\n- a\n- b", "ONE\n- a\n- c", "uno\n- a\n- b\n- d", "ONE\n- a\n- c\n\nuno\n- a\n- b\n- d"},
		{"a line over a list they head alike", "one\ntwo:\n- a\n- b", "ONE\ntwo:\n- a\n- c", "uno\ntwo:\n- a\n- b\n- d", "ONE\ntwo:\n- a\n- c\n\nuno\ntwo:\n- d"},
		{"two lists with an item in common", "", "Before a release:\n- tests\n- team", "Before a rollback:\n- team\n- queue", "Before a release:\n- tests\n- team\n\nBefore a rollback:\n- team\n- queue"},
		{"two lists headed by the paragraph before", "", "Before a release:\n\n- tests\n- team", "Before a rollback:\n\n- team\n- queue", "Before a release:\n\n- tests\n- team\n\nBefore a rollback:\n\n- team\n- queue"},
		{"the same list under two headings", "", "Before a release:\n\n- team", "Before a rollback:\n\n- team", "Before a release:\n\n- team\n\nBefore a rollback:\n\n- team"},
		{"two lists in each, one with the same heading", "", "Before a release:\n- tests\n- team\n\nBefore a rollback:\n- team", "Before a rollback:\n- queue\n\nBefore a release:\n- log", "Before a release:\n- tests\n- team\n- log\n\nBefore a rollback:\n- team\n- queue"},
		{"two headings in one paragraph", "", "A:\n- a\nB:\n- b", "A:\n- c\nB:\n- b", "A:\n- a\n- c\n\nB:\n- b"},
		{"the heading apart in one of them", "", "A:\n\n- a", "A:\n- a\n- b", "A:\n\n- a\n- b"},
		{"a list nothing heads", "", "A:\n- a\n- b", "- b\n- c", "A:\n- a\n- b\n\nd:\n- b\n- c"},
		{"a new list with an item of another", "A:\n- a\n- b", "A:\n- a\n- b\n- d", "B:\n- b\n- c\n\nA:\n- a\n- b", "A:\n- a\n- b\n- d\n\nB:\n- b\n- c"},
		{"a heading written again", "A:\n\n- a\n- b\n- c", "A:\n\n- a\n- b\n- c\n- d", "AA:\n\n- a\n- b\n- c", "AA:\n\n- a\n- b\n- c\n- d"},
		{"an item each, with blank lines between them", "- a\n\n- b", "- a\n\n- b\n\n- c", "- a\n\n- b\n\n- d", "- a\n\n- b\n\n- c\n\n- d"},
		{"two tables with a row in common", "", "| k | v |\n|---|---|\n| a | 1 |", "| k | w |\n|---|---|\n| a | 1 |", "| k | v |\n|---|---|\n| a | 1 |\n\n| k | w |\n|---|---|\n| a | 1 |"},
		{"a list after the line of an issue", "", "Once OPS-1 is closed, delete what this note says of the defect that issue fixes.\n\n- a", "- a\n- b", "Once OPS-1 is closed, delete what this note says of the defect that issue fixes.\n\n- a\n- b"},
		{"a paragraph each", "one", "one\n\ntwo", "one\n\nthree", "one\n\ntwo\n\nthree"},
		{"a list the change splits", "- a\n- b\n- c", "- a\n- b\n- c\n- d", "- a\n- b\n\nThen:\n- c", "- a\n- b\n- d\n\nThen:\n- c"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var base []byte
			if c.base != "" {
				base = []byte(head + c.base + "\n")
			}
			got, err := redone(base, []byte(head+c.now+"\n"), []byte(head+c.change+"\n"))
			if err != nil {
				t.Fatal(err)
			}
			if _, body, _ := strings.Cut(string(got), "---\n\n"); strings.TrimSpace(body) != c.want {
				t.Errorf("it reads:\n%s\nwant:\n%s", body, c.want)
			}
		})
	}
}

func TestWhatAChangeAddedToAListIsItsNewItems(t *testing.T) {
	const head = "---\nname: n\ndescription: d\nkind: pitfall\nscope: project:api\nsources: ['file:api/log.go']\n---\n\n"
	got := addedTo([]byte(head+"Before a release:\n- a\n- b\n"), head+"Before a release:\n- a\n- b\n- c\n")
	if _, body, _ := strings.Cut(got, "---\n\n"); strings.TrimSpace(body) != "Before a release:\n- c" {
		t.Errorf("it added:\n%s", body)
	}
	got = addedTo([]byte(head+"Before a release:\n- a\n- b\n"), head+"Before a release:\n- a\n- b\n\nBefore a rollback:\n- b\n- c\n")
	if _, body, _ := strings.Cut(got, "---\n\n"); strings.TrimSpace(body) != "Before a rollback:\n- b\n- c" {
		t.Errorf("the list under another heading that it added:\n%s", body)
	}
	if got := addedTo([]byte(head+"- a\n- b\n"), head+"- a\n"); got != "" {
		t.Errorf("a change that only takes out added:\n%s", got)
	}
}
