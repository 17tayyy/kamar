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
