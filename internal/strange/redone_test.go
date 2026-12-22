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
		{"the same prose over a list", "one\n- a\n- b", "ONE\n- a\n- c", "uno\n- a\n- b\n- d", "ONE\n- a\n- c\n\nuno\n- d"},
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
	if got := addedTo([]byte(head+"- a\n- b\n"), head+"- a\n"); got != "" {
		t.Errorf("a change that only takes out added:\n%s", got)
	}
}
