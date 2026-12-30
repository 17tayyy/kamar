package factory

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

const todoTask = `feat: the pager pages

Por qué: it does not.

Qué hacer:
- Add page 2.
- Add page 3.
- Say the page count.

Hecho cuando:
- The pager shows page 2.

Fuera: the footer.`

func TestThePointsOfWhatToDoAreItsList(t *testing.T) {
	if got, want := todoPoints(todoTask), []string{"Add page 2.", "Add page 3.", "Say the page count."}; !slices.Equal(got, want) {
		t.Errorf("todoPoints = %q, want %q", got, want)
	}
	if got := todoPoints("## What to do\n1. one\n2. two\n\n## Done when\n- three"); !slices.Equal(got, []string{"one", "two"}) {
		t.Errorf("todoPoints in English = %q", got)
	}
	if got := todoPoints("**Que hacer**\n- one"); !slices.Equal(got, []string{"one"}) {
		t.Errorf("todoPoints without its accent = %q", got)
	}
	if got := todoPoints(doneTask); got != nil {
		t.Errorf("a task that does not say what to do has points: %q", got)
	}
}

func TestTheWorkMapAndWhatItRemovesAreReadFromTheReply(t *testing.T) {
	reply := "Did it.\n\nEVIDENCE MAP\n1: go-test.txt\n\nWORK MAP\n1: `work.txt:2`, a/b.go:10-12\n- 2. web/x.tsx:4 (the new page)\n3: not done: the count needs the API\n\n" +
		"**REMOVED**\n- the --all option: nothing reads it\n- `Old()`: replaced by New\n\nVerified: ran it."
	says, proofs := proofsOf(reply)
	says, said := workOf(says)
	if says != "Did it.\n\nVerified: ran it." || len(proofs) != 1 {
		t.Errorf("says %q, proofs %+v", says, proofs)
	}
	if len(said.Map) != 3 || !slices.Equal(said.Map[1].Where, []string{"work.txt:2", "a/b.go:10-12"}) || !slices.Equal(said.Map[2].Where, []string{"web/x.tsx:4"}) ||
		said.Map[3].NotDone != "the count needs the API" {
		t.Errorf("map = %+v", said.Map)
	}
	if !slices.Equal(said.Removes, []string{"the --all option: nothing reads it", "`Old()`: replaced by New"}) || said.Nothing {
		t.Errorf("removes = %q, nothing %v", said.Removes, said.Nothing)
	}
	if _, said := workOf("Did it.\nWORK MAP\n1: `docs/my notes.md:4`\n2: `web/a b.tsx:3-5`, café.go:2\nREMOVED\n- nothing\nVerified: ran it."); !slices.Equal(said.Map[1].Where, []string{"docs/my notes.md:4"}) ||
		!slices.Equal(said.Map[2].Where, []string{"web/a b.tsx:3-5", "café.go:2"}) {
		t.Errorf("paths with spaces = %+v", said.Map)
	} else if lacks := undone(mapWork([]string{"one", "two"}, said.Map, ""), true, map[string][]repo.Lines{"docs/my notes.md": {{First: 4, Last: 4}}, "web/a b.tsx": {{First: 5, Last: 6}}, "café.go": {{First: 2, Last: 2}}}, false); lacks != nil {
		t.Errorf("places with spaces and accents in the diff count as not done: %q", lacks)
	}
	if _, said := workOf("Did it.\nWORK MAP\n1: a.go:1\nREMOVED\n- nothing\nVerified: ran it."); !said.Nothing || said.Removes != nil {
		t.Errorf("nothing removed = %+v", said)
	}
	if says, said := workOf("Did it.\nVerified: ran it."); said.Map != nil || said.listed() || says != "Did it.\nVerified: ran it." {
		t.Errorf("a reply without a map has one: %+v", said)
	}
}

func TestAFileLineThatIsNotInTheDiffCountsAsNotDone(t *testing.T) {
	changed := map[string][]repo.Lines{"work.txt": {{First: 2, Last: 3}}, "gone.go": {{First: 0, Last: -1}}}
	work := mapWork([]string{"one", "two", "three", "four"}, map[int]WorkPoint{
		1: {Where: []string{"/wt/work.txt:3"}},
		2: {Where: []string{"work.txt:2", "work.txt:9"}},
		3: {Where: []string{"other.go:1"}},
		4: {Where: []string{"gone.go:40"}},
	}, "/wt")
	if work[0].Where[0] != "work.txt:3" {
		t.Errorf("the path keeps the worktree's: %q", work[0].Where)
	}
	lacks := undone(work, true, changed, false)
	if len(lacks) != 2 || !strings.Contains(lacks[0], `point 2, "two": work.txt:9 is not a line the branch's diff adds or changes, so the point counts as not done`) ||
		!strings.Contains(lacks[1], `point 3, "three": other.go:1 is not a line`) {
		t.Errorf("undone = %q", lacks)
	}
	if lacks := undone(work[:1], false, changed, false); len(lacks) != 1 || !strings.Contains(lacks[0], "no REMOVED list") {
		t.Errorf("a reply without the list = %q", lacks)
	}
}

func TestAWorkMapThatMissesAPointGoesBackToTheAgentWithoutAReview(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", `printf 'ok  pager\n' > "$KAMAR_EVIDENCE/go-test.txt"
echo "line $(cat "`+fk.state+`/count")" >> work.txt && git add work.txt && git commit --quiet -m work
`)
	fk.set(t, "says-1", `Did it.\n\nEVIDENCE MAP\n1: go-test.txt\n\nWORK MAP\n1: work.txt:1\n2: work.txt:1\n\nREMOVED\n- nothing\n\nVerified: ran go test.`)
	fk.set(t, "says-2", `Did it.\n\nEVIDENCE MAP\n1: go-test.txt\n\nWORK MAP\n1: work.txt:1\n2: work.txt:1\n3: work.txt:2\n\nREMOVED\n- nothing\n\nVerified: ran go test.`)
	f := fk.factory(t, true)
	r, err := f.Run(context.Background(), Task{Source: source(t), Text: todoTask, Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 2 || fk.get(t, "reviews") != "1\n" {
		t.Fatalf("report = %+v", r)
	}
	first := r.Rounds[0]
	if first.Review != nil || first.Unproven != nil || len(first.Undone) != 1 ||
		!strings.Contains(first.Undone[0], `what to do, point 3, "Say the page count.": the map says neither where`) {
		t.Errorf("first round = review %v, undone %q", first.Review, first.Undone)
	}
	if first.Agent.Text != "Did it.\n\nVerified: ran go test." || first.Verified != "ran go test." || !first.RemovesNothing {
		t.Errorf("the agent's summary keeps its maps: %q", first.Agent.Text)
	}
	for _, n := range []string{"1", "2"} {
		if p := fk.get(t, "prompt-"+n); !strings.Contains(p, "The task says what to do:\n1. Add page 2.\n2. Add page 3.\n3. Say the page count.\n") ||
			!strings.Contains(p, "WORK MAP") || !strings.Contains(p, "REMOVED") {
			t.Errorf("agent %s was not asked for its work map:\n%s", n, p)
		}
	}
	if fix := fk.get(t, "prompt-2"); !strings.Contains(fix, "kamar checked your work map against the branch's diff") || !strings.Contains(fix, "point 3") ||
		strings.Contains(fix, "kamar checked your evidence map") {
		t.Errorf("the round went back as:\n%s", fix)
	}
	second := r.Rounds[1]
	if second.Review == nil || second.Undone != nil || len(second.Work) != 3 || !slices.Equal(second.Work[2].Where, []string{"work.txt:2"}) {
		t.Errorf("second round = %+v", second)
	}
	rev := fk.get(t, "prompt-3")
	for _, s := range []string{"The agent's work map", "1. Add page 2.\n   work.txt:1\n", "3. Say the page count.\n   work.txt:2\n",
		"says its change removes nothing", "Check both against the diff", "that the list does not name"} {
		if !strings.Contains(rev, s) {
			t.Errorf("the reviewer's prompt lacks %q:\n%s", s, rev)
		}
	}
}

func TestAWorkMapCitingALineOutOfTheDiffGoesBack(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", `printf 'ok\n' > "$KAMAR_EVIDENCE/go-test.txt"
echo "line $(cat "`+fk.state+`/count")" >> work.txt && git add work.txt && git commit --quiet -m work
`)
	fk.set(t, "says-1", `Did it.\nEVIDENCE MAP\n1: go-test.txt\nWORK MAP\n1: work.txt:1\n2: README.md:1\n3: not done: no API for it\nREMOVED\n- nothing\nVerified: ran it.`)
	fk.set(t, "says-2", `Did it.\nEVIDENCE MAP\n1: go-test.txt\nWORK MAP\n1: work.txt:1\n2: work.txt:2\n3: not done: no API for it\nREMOVED\n- the old pager: the new one replaces it\nVerified: ran it.`)
	r, err := fk.factory(t, true).Run(context.Background(), Task{Source: source(t), Text: todoTask, Gates: []gates.Gate{{Name: "file", Command: "test -f work.txt"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 2 || r.Rounds[0].Review != nil {
		t.Fatalf("report = %+v", r)
	}
	if got := r.Rounds[0].Undone; len(got) != 1 || !strings.HasSuffix(got[0], "README.md:1 is not a line the branch's diff adds or changes, so the point counts as not done") {
		t.Errorf("undone = %q", got)
	}
	second := r.Rounds[1]
	if second.Work[2].NotDone != "no API for it" || !slices.Equal(second.Removes, []string{"the old pager: the new one replaces it"}) || second.RemovesNothing {
		t.Errorf("second round = %+v", second)
	}
	rev := fk.get(t, "prompt-3")
	for _, s := range []string{"   not done: no API for it\n", "removes that existed before, each with why:\n- the old pager: the new one replaces it\n"} {
		if !strings.Contains(rev, s) {
			t.Errorf("the reviewer's prompt lacks %q:\n%s", s, rev)
		}
	}
}

func TestATaskThatDoesNotSayWhatToDoGoesAsBefore(t *testing.T) {
	fk := newFake(t)
	fk.set(t, "implementer", proofsImplementer)
	fk.set(t, "says-1", fullMap)
	r, err := fk.factory(t, true).Run(context.Background(), proofsTask(t))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Done() || len(r.Rounds) != 1 || r.Rounds[0].Work != nil || r.Rounds[0].Undone != nil || r.Rounds[0].Review == nil {
		t.Fatalf("report = %+v", r)
	}
	if p := fk.get(t, "prompt-1"); strings.Contains(p, "WORK MAP") || strings.Contains(p, "REMOVED") {
		t.Errorf("the agent was asked for a work map:\n%s", p)
	}
	if p := fk.get(t, "prompt-2"); strings.Contains(p, "work map") {
		t.Errorf("the reviewer got a work map:\n%s", p)
	}
}
