package lead

import (
	"strings"
	"testing"

	"github.com/17tayyy/wong/memory/note"
)

func TestTheUsersWordsLeaveTheCodeOfTheNoteAsItWas(t *testing.T) {
	const body = "\nIt links to [[proxy]].\n\n```sh\nserve [[not-a-link]]\n```\n\nAnd to [[port]].\n\n~~~\nmore\n~~~\n\nThe end.\n"
	for _, said := range []string{
		"No.",
		"It is:\n```sh\necho hi\n```",
		"It is:\n```sh\necho hi",
		"It is:\n```\necho hi",
		"It is:\n~~~\necho hi",
		"It is:\n~~~\n```\necho hi",
		"It is:\n```\n~~~\necho hi",
		"One:\n```\na\n```\nand another:\n```\nb",
		"A stray ` and ``` in a line",
	} {
		front := In(false).InBody(said)
		if got := note.WithoutCode(front + body); !strings.HasSuffix(got, note.WithoutCode(body)) {
			t.Errorf("%q in front of the note leaves\n%s\nread as\n%s", said, front+body, got)
		}
		n, had := Without(&note.Note{Body: front + body}, said)
		if !had || n.Body != body {
			t.Errorf("without %q it is\n%s", said, n.Body)
		}
	}
}

func TestANoteIsBareOfTheUsersWordsWhateverTheyWere(t *testing.T) {
	was := note.Note{Description: "How it goes. In short.", Body: "\n> A quote of its own.\n\nThe text.\n"}
	long := "First.\n\n> quoted\n\n" + strings.Repeat("and more ", 40) + "\n```sh\necho hi"
	for _, es := range []bool{true, false} {
		for _, said := range []string{"No.", "By hand", long} {
			l := In(es)
			got := Bare(&note.Note{Description: l.InDescription(said) + was.Description, Body: l.InBody(said) + was.Body})
			if got.Description != was.Description || got.Body != was.Body {
				t.Errorf("without %q it is %q\n%s", said, got.Description, got.Body)
			}
		}
	}
	if got := Bare(&was); got.Description != was.Description || got.Body != was.Body {
		t.Errorf("a note nobody corrected = %+v", got)
	}
}
