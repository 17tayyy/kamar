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
		{"the same detail of two items", "- a\n  - x\n- b", "- a\n  - x\n- b\n- c", "- a\n  - x\n- b\n  - x", "- a\n  - x\n- b\n  - x\n- c"},
		{"a row each", "| k | v |\n|---|---|\n| a | 1 |", "| k | v |\n|---|---|\n| a | 1 |\n| b | 2 |", "| k | v |\n|---|---|\n| a | 1 |\n| c | 3 |", "| k | v |\n|---|---|\n| a | 1 |\n| b | 2 |\n| c | 3 |"},
		{"a line each of a paragraph", "one\ntwo\nthree\nfour", "ONE\ntwo\nthree\nfour", "one\ntwo\nthree\nFOUR", "ONE\ntwo\nthree\nFOUR"},
		{"the same prose", "one\ntwo\nthree", "one\nTWO\nthree", "one\nzwei\nthree", "one\nTWO\nthree\n\none\nzwei\nthree"},
		{"the same prose over a list", "one\n- a\n- b", "ONE\n- a\n- c", "uno\n- a\n- b\n- d", "ONE\n- a\n- c\n\nuno\n- a\n- b\n- d"},
		{"a line over a list they head alike", "one\ntwo:\n- a\n- b", "ONE\ntwo:\n- a\n- c", "uno\ntwo:\n- a\n- b\n- d", "ONE\ntwo:\n- a\n- c\n\nuno\ntwo:\n- a\n- b\n- d"},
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
		{"two sections whose lists are headed alike", "", "## Before a release\n\nSteps:\n- tests\n- team", "## Before a rollback\n\nSteps:\n- team\n- queue", "## Before a release\n\nSteps:\n- tests\n- team\n\n## Before a rollback\n\nSteps:\n- team\n- queue"},
		{"two sections with no blank line", "", "## Before a release\nSteps:\n- tests\n- team", "## Before a rollback\nSteps:\n- team\n- queue", "## Before a release\nSteps:\n- tests\n- team\n\n## Before a rollback\nSteps:\n- team\n- queue"},
		{"two sections in each", "", "## Before a release\n\nSteps:\n- tests\n\n## Before a rollback\n\nSteps:\n- team", "Read both.\n\n## Before a rollback\n\nSteps:\n- team\n- queue\n\n## Before a release\n\nAsk first.", "Read both.\n\n## Before a release\n\nSteps:\n- tests\n\nAsk first.\n\n## Before a rollback\n\nSteps:\n- team\n- queue"},
		{"a section inside another", "", "## Release\n\n### Before\n\n- tests\n\n## Rollback\n\n### Before\n\n- team", "## Rollback\n\n### Before\n\n- team\n- queue", "## Release\n\n### Before\n\n- tests\n\n## Rollback\n\n### Before\n\n- team\n- queue"},
		{"a section one takes out and one the other does", "## A\n\n- a\n\n## B\n\n- b\n\n## C\n\n- c", "## B\n\n- b\n\n## C\n\n- c", "## A\n\n- a\n\n## C\n\n- c\n- d", "## C\n\n- c\n- d"},
		{"lists headed alike under two paragraphs", "", "Before a release.\n\nSteps:\n- tests\n- team", "Before a rollback.\n\nSteps:\n- team\n- queue", "Before a release.\n\nSteps:\n- tests\n- team\n\nBefore a rollback.\n\nSteps:\n- team\n- queue"},
		{"the same list under two paragraphs", "", "Before a release.\n\nSteps:\n- team", "Before a rollback.\n\nSteps:\n- team", "Before a release.\n\nSteps:\n- team\n\nBefore a rollback.\n\nSteps:\n- team"},
		{"lists headed by two lines", "", "Before a release\nSteps:\n- tests\n- team", "Before a rollback\nSteps:\n- team\n- queue", "Before a release\nSteps:\n- tests\n- team\n\nBefore a rollback\nSteps:\n- team\n- queue"},
		{"a list under a paragraph that is elsewhere", "", "Before a rollback.\n\nTell the team.\n\nSteps:\n- a", "Before a rollback.\n\nSteps:\n- b", "Before a rollback.\n\nTell the team.\n\nSteps:\n- a\n\nBefore a rollback.\n\nSteps:\n- b"},
		{"the same line under two headings", "", "Before a release:\n\nTell the team.", "Before a rollback:\n\nTell the team.", "Before a release:\n\nTell the team.\n\nBefore a rollback:\n\nTell the team."},
		{"the same line under two headings in bold", "", "**Before a release:**\n\nTell the team.", "**Before a rollback:**\n\nTell the team.", "**Before a release:**\n\nTell the team.\n\n**Before a rollback:**\n\nTell the team."},
		{"the same line under two that are bold with no colon", "", "**Before a release**\n\nTell the team.", "**Before a rollback**\n\nTell the team.", "**Before a release**\n\nTell the team.\n\n**Before a rollback**\n\nTell the team."},
		{"the same line under two that end in bold", "", "Before a **release:**\n\nTell the team.", "Before a **rollback:**\n\nTell the team.", "Before a **release:**\n\nTell the team.\n\nBefore a **rollback:**\n\nTell the team."},
		{"the same two lines under two headings", "", "Before a release:\n\nTell the team.\n\nStop the queue.", "Before a rollback:\n\nTell the team.\n\nStop the queue.", "Before a release:\n\nTell the team.\n\nStop the queue.\n\nBefore a rollback:\n\nTell the team.\n\nStop the queue."},
		{"the same line under two levels of bold", "", "**Before a release**\n\n**First:**\n\nTell the team.", "**Before a rollback**\n\n**First:**\n\nTell the team.", "**Before a release**\n\n**First:**\n\nTell the team.\n\n**Before a rollback**\n\n**First:**\n\nTell the team."},
		{"lists under two headings in bold", "", "**Before a release:**\n- tests\n- team", "**Before a rollback:**\n- team\n- queue", "**Before a release:**\n- tests\n- team\n\n**Before a rollback:**\n- team\n- queue"},
		{"two headings in bold in one paragraph", "", "**A:**\n- a\n**B:**\n- b", "**B:**\n- b\n- c", "**A:**\n- a\n\n**B:**\n- b\n- c"},
		{"what is under the same heading in bold", "", "One.\n\n**Decided:**\n- a\n\nTell the team.", "Two.\n\n**Decided:**\n- a\n- b\n\nStop the queue.", "One.\n\nTwo.\n\n**Decided:**\n- a\n- b\n\nTell the team.\n\nStop the queue."},
		{"a list below one more paragraph", "", "In order.\n\nSteps:\n- a", "In order.\n\nAsk first.\n\nSteps:\n- b", "In order.\n\nSteps:\n- a\n\nIn order.\n\nAsk first.\n\nSteps:\n- b"},
		{"a heading in bold with a section after it", "", "One.\n\n## Release\n\n- tests", "**Decided:**\n\n- team", "One.\n\n**Decided:**\n\n- team\n\n## Release\n\n- tests"},
		{"a heading right after another", "", "**Before a release**\nIn order:\n\nTell the team.", "**Before a rollback**\nIn order:\n\nTell the team.", "**Before a release**\n\nIn order:\n\nTell the team.\n\n**Before a rollback**\n\nIn order:\n\nTell the team."},
		{"a list under the paragraph the note ends in", "", "It fails.", "It fails.\n\nSteps:\n- a", "It fails.\n\nSteps:\n- a"},
		{"lists inside two items", "", "- Before a release:\n  - tests\n  - team", "- Before a rollback:\n  - team\n  - queue", "- Before a release:\n  - tests\n  - team\n- Before a rollback:\n  - team\n  - queue"},
		{"lists inside two items, with a blank line", "", "- Before a release:\n\n  - tests\n  - team", "- Before a rollback:\n\n  - team\n  - queue", "- Before a release:\n\n  - tests\n  - team\n- Before a rollback:\n\n  - team\n  - queue"},
		{"a list inside the same item", "", "- Before a release:\n  - tests\n- Before a rollback:\n  - team", "- Before a rollback:\n  - team\n  - queue", "- Before a release:\n  - tests\n- Before a rollback:\n  - team\n  - queue"},
		{"an item each inside the same one", "- a\n  - x", "- a\n  - x\n  - y\n- b", "- a\n  - z", "- a\n  - y\n  - z\n- b"},
		{"what leads to a list, written again", "Before a release.\n\nSteps:\n- a\n\nMore.", "Before a release.\n\nSteps:\n- a\n- b\n\nMore.", "Before any release.\n\nSteps:\n- a\n\nMore.", "Before any release.\n\nSteps:\n- a\n- b\n\nMore."},
		{"a paragraph written again in its place", "one\n\ntwo\n\nthree", "one\n\ntwo\n\nthree\n\nfour", "one\n\nTWO\n\nthree", "one\n\nTWO\n\nthree\n\nfour"},
		{"a list under what leads to another", "", "Before a release:\n\nSteps:\n- a", "Before a release:\n\n- b", "Before a release:\n\nSteps:\n- a\n\nBefore a release:\n\n- b"},
		{"a list the change makes two of", "One.\n\nSteps:\n\n- b\n- c", "One.\n\nSteps:\n\n- b\n- c\n- d", "One.\n\nSteps:\n- e\n\nThen.\n\n- b\n- c", "One.\n\nSteps:\n\n- d\n- e\n\nThen.\n\n- b\n- c"},
		{"two items that start alike", "- a:\n  - x\n  - y", "- a:\n  - x\n  - y\n  - n", "- a:\n  - x\n  - y\n- a:\n  - z", "- a:\n  - x\n  - y\n  - n\n- a:\n  - z"},
		{"a piece of code", "", "Run:\n\n```\n# first\n\n- a\n```", "Run:\n\n```\n# first\n\n- b\n```", "Run:\n\n```\n# first\n\n- a\n```\n\nRun:\n\n```\n# first\n\n- b\n```"},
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

func TestTheListsOfTwoSubjectsAreNotMadeOne(t *testing.T) {
	about := func(description, body string) []byte {
		return []byte("---\nname: n\ndescription: " + description + "\nkind: pitfall\nscope: project:api\nsources: ['file:api/log.go']\n---\n\n" + body + "\n")
	}
	for _, c := range []struct{ name, now, change, want string }{
		{"lists nothing heads", "- tests\n- team", "- team\n- queue", "- tests\n- team\n\nBefore a rollback:\n\n- team\n- queue"},
		{"lists headed alike", "Steps:\n- tests\n- team", "Steps:\n- team\n- queue", "Steps:\n- tests\n- team\n\nBefore a rollback:\n\nSteps:\n- team\n- queue"},
		{"lists under the same paragraph", "Do it in order.\n\nSteps:\n- tests\n- team", "Do it in order.\n\nSteps:\n- team\n- queue", "Do it in order.\n\nSteps:\n- tests\n- team\n\nBefore a rollback:\n\nDo it in order.\n\nSteps:\n- team\n- queue"},
		{"sections titled alike", "## Steps\n\n- tests\n- team", "## Steps\n\n- team\n- queue", "## Steps\n\n- tests\n- team\n\nBefore a rollback:\n\n- team\n- queue"},
		{"two lists", "- tests", "Steps:\n- team\n\nChecks:\n- queue", "- tests\n\nBefore a rollback:\n\nSteps:\n- team\n\nChecks:\n- queue"},
		{"two lists, each under a paragraph", "- tests", "It fails.\n\nSteps:\n- team\n\nIt also hangs.\n\nChecks:\n- queue", "- tests\n\nBefore a rollback:\n\nIt fails.\n\nSteps:\n- team\n\nIt also hangs.\n\nChecks:\n- queue"},
		{"two lists, the second under a paragraph the note has", "It also hangs.\n\nSteps:\n- tests", "Steps:\n- team\n\nIt also hangs.\n\nChecks:\n- queue", "It also hangs.\n\nSteps:\n- tests\n\nBefore a rollback:\n\nSteps:\n- team\n\nIt also hangs.\n\nChecks:\n- queue"},
		{"what is under the same line in a colon", "In order:\n\nAsk first.\n\n- tests", "In order:\n\nAsk first.\n\nSteps:\n- team", "In order:\n\nAsk first.\n\n- tests\n\nBefore a rollback:\n\nIn order:\n\nAsk first.\n\nSteps:\n- team"},
		{"lists under the same heading in bold", "**How to apply:**\n- tests\n- team", "**How to apply:**\n- team\n- queue", "**How to apply:**\n- tests\n- team\n\nBefore a rollback:\n\n- team\n- queue"},
		{"prose", "It fails.", "It fails.\n\nTry again.", "It fails.\n\nTry again."},
	} {
		got, err := redone(nil, about("Before a release", c.now), about("Before a rollback", c.change))
		if err != nil {
			t.Fatal(err)
		}
		if _, body, _ := strings.Cut(string(got), "---\n\n"); strings.TrimSpace(body) != c.want {
			t.Errorf("%s: it reads:\n%s\nwant:\n%s", c.name, body, c.want)
		}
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
	got = addedTo([]byte(head+"One.\n\nSteps:\n- a\n\n## Rollback\n\nSteps:\n- b\n"), head+"One.\n\nSteps:\n- a\n\n## Rollback\n\nSteps:\n- b\n- c\n\n## Release\n\n- b\n")
	if _, body, _ := strings.Cut(got, "---\n\n"); strings.TrimSpace(body) != "## Rollback\n\nSteps:\n- c\n\n## Release\n\n- b" {
		t.Errorf("what it added to its sections:\n%s", body)
	}
	if got := addedTo([]byte(head+"- a\n- b\n"), head+"- a\n"); got != "" {
		t.Errorf("a change that only takes out added:\n%s", got)
	}
}
