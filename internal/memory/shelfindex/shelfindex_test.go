package shelfindex

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/memory/note"
)

func entry(name, description string, kind note.Kind, tags ...string) Entry {
	n := note.New(name, description, kind, "project:acme", "Body.\n")
	n.Tags = tags
	return Entry{File: name + ".md", Note: n}
}

func TestTheIndexHasALinePerNoteGroupedByKind(t *testing.T) {
	local := entry("only-here", "Kept on this computer", note.Pitfall)
	local.Note.Visibility = note.Local
	spaced := entry("x", "Why billing moved to Stripe", note.Decision)
	spaced.Note.Name, spaced.File = "Billing: why Stripe", "billing-why-stripe.md"
	got := Build("", []Entry{
		entry("deploy-flow", "How it ships", note.Project),
		entry("use-uv", "Run Python with uv", note.Preference),
		entry("retries", "Charges   are\nnot retried", note.Pitfall),
		spaced,
		local,
		entry("api-docs", "Where the API docs live", note.Reference),
		entry("ask-first", "Ask before deploying", note.Preference),
	}, 0)
	want := mark(DefaultMaxBytes) + "\n" +
		"## Pitfalls\n- retries — Charges are not retried\n" +
		"## Decisions\n- Billing: why Stripe (billing-why-stripe.md) — Why billing moved to Stripe\n" +
		"## Preferences\n- ask-first — Ask before deploying\n- use-uv — Run Python with uv\n" +
		"## References\n- api-docs — Where the API docs live\n" +
		"## Project\n- deploy-flow — How it ships\n"
	if got != want {
		t.Errorf("index =\n%s\nwant\n%s", got, want)
	}
	if again := Build(got, []Entry{entry("use-uv", "Run Python with uv", note.Preference)}, 0); again != mark(DefaultMaxBytes)+"\n## Preferences\n- use-uv — Run Python with uv\n" {
		t.Errorf("the index of a shelf left with one note =\n%s", again)
	}
	if empty := Build(got, nil, 0); empty != "" {
		t.Errorf("the index of a shelf with no notes = %q", empty)
	}
}

func TestAnIndexOfManyNotesKeepsToItsSizeAndSumsUpTheRestByTag(t *testing.T) {
	long := strings.Repeat("a description far longer than an index line should take, ", 4)
	var entries []Entry
	want := map[string]int{}
	kinds := []note.Kind{note.Pitfall, note.Decision, note.Preference}
	for i := range 30 {
		entries = append(entries, entry(fmt.Sprintf("kept-%02d", i), long, kinds[i%3], "kept"))
	}
	for i := range 270 {
		tag := fmt.Sprintf("topic-%d", i%7)
		entries = append(entries, entry(fmt.Sprintf("project-note-%03d", i), long, note.Project, tag))
	}
	got := Build("# My notes\n\nRead the pitfalls first.\n", entries, 0)
	if len(got) > DefaultMaxBytes || strings.Count(got, "\n") > MaxLines {
		t.Fatalf("the index takes %d bytes and %d lines, over %d and %d", len(got), strings.Count(got, "\n"), DefaultMaxBytes, MaxLines)
	}
	if !strings.HasPrefix(got, "# My notes\n\nRead the pitfalls first.\n\n<!--") {
		t.Errorf("what a person wrote is not on top:\n%s", got)
	}
	for i := range 30 {
		if !strings.Contains(got, fmt.Sprintf("\n- kept-%02d — a description", i)) {
			t.Errorf("kept-%02d is not listed:\n%s", i, got)
		}
	}
	listed := strings.Count(got, "\n- project-note-")
	if listed == 270 {
		t.Fatalf("every note fits, so nothing is summed up:\n%s", got)
	}
	for i := range 270 {
		if !strings.Contains(got, fmt.Sprintf("\n- project-note-%03d ", i)) {
			want[fmt.Sprintf("topic-%d", i%7)]++
		}
	}
	more := fmt.Sprintf("## More notes\n%d more notes, not listed here: find them with search_notes or read_note. By tag: ", 270-listed)
	if !strings.Contains(got, more) {
		t.Fatalf("the notes left out are not summed up as %q:\n%s", more, got)
	}
	for tag, n := range want {
		if !strings.Contains(got, fmt.Sprintf("%s (%d)", tag, n)) {
			t.Errorf("the sum does not say %s has %d notes left out:\n%s", tag, n, got)
		}
	}
	if small := Build(got, entries, 3<<10); len(small) > 3<<10 || !strings.Contains(small, "up to 3072 bytes") || MaxOf(small) != 3<<10 {
		t.Errorf("an index of up to 3 KB takes %d bytes:\n%s", len(small), small)
	} else if again := Build(small, entries, 0); again != small {
		t.Errorf("written again, the index does not keep the size it was written to:\n%s", again)
	}
}

func TestWhatAPersonWroteInTheIndexStaysOnTop(t *testing.T) {
	old := "# Memory Index\n\nRead [the guide](https://example.com/guide.md) before a deploy.\n\n" +
		"## Work\n- [Deploy](deploy-flow.md) · [Uv](use-uv.md) — two notes\n- [Gone](gone.md) — a note no longer there\n\n" +
		"## Team\n- Ana reviews the billing code\n- [Docs](docs/team.md) — lines of notes go\n\n## Empty\n"
	notes := []Entry{entry("use-uv", "Run Python with uv", note.Preference), entry("deploy-flow", "How it ships", note.Project)}
	got := Build(old, notes, 0)
	want := "# Memory Index\n\nRead [the guide](https://example.com/guide.md) before a deploy.\n\n## Team\n- Ana reviews the billing code\n\n" +
		mark(DefaultMaxBytes) + "\n## Preferences\n- use-uv — Run Python with uv\n## Project\n- deploy-flow — How it ships\n"
	if got != want {
		t.Errorf("index =\n%s\nwant\n%s", got, want)
	}
	if again := Build(got, notes, 0); again != got {
		t.Errorf("written again, the index changed:\n%s", again)
	}
	edited := strings.Replace(got, "## Team\n", "## Team\n- Luis owns the deploys\n", 1) + "- [Added by hand](added.md) — under kamar's part\n"
	if again := Build(edited, notes, 0); again != strings.Replace(got, "## Team\n", "## Team\n- Luis owns the deploys\n", 1) {
		t.Errorf("a line added above kamar's part does not stay, or one below it does:\n%s", again)
	}
}

func TestWhatAPersonWroteIsCutWhenItLeavesNoRoomWithinTheSize(t *testing.T) {
	var hand strings.Builder
	hand.WriteString("# My notes\n")
	for i := range 300 {
		fmt.Fprintf(&hand, "Line %d written by hand, about something the agent should know before it starts.\n", i)
	}
	notes := []Entry{entry("retries", "Charges are not retried", note.Pitfall, "billing"), entry("deploy-flow", "How it ships", note.Project, "deploy")}
	got := Build(hand.String(), notes, 0)
	if len(got) > DefaultMaxBytes || strings.Count(got, "\n") > MaxLines {
		t.Fatalf("the index takes %d bytes and %d lines, over %d and %d:\n%s", len(got), strings.Count(got, "\n"), DefaultMaxBytes, MaxLines, got)
	}
	if !strings.HasPrefix(got, "# My notes\nLine 0 written by hand") || !regexp.MustCompile(`\n<!-- kamar cut \d+ lines written here`).MatchString(got) {
		t.Errorf("the start of what a person wrote is not kept, or the cut is not said:\n%s", got)
	}
	if !strings.Contains(got, "\n## Pitfalls\n- retries — Charges are not retried\n") || !strings.Contains(got, "\n- deploy-flow — How it ships\n") {
		t.Errorf("the notes have no room left:\n%s", got)
	}
	if hand := got[:strings.Index(got, "<!-- kamar writes")]; len(hand) > DefaultMaxBytes/2 {
		t.Errorf("what a person wrote takes %d bytes, over half the index", len(hand))
	}
	if again := Build(got, notes, 0); again != got {
		t.Errorf("written again, the cut index changed:\n%s", again)
	}
	if more := Build(got, append(notes, entry("use-uv", "Run Python with uv", note.Preference, "python")), 0); len(more) > DefaultMaxBytes {
		t.Errorf("with one more note the cut index takes %d bytes", len(more))
	} else if n := strings.Count(more, "<!-- kamar cut "); n != 1 {
		t.Errorf("the cut is said %d times:\n%s", n, more)
	}
}

func TestAMidSizedTextByHandStaysWholeWhileTheNotesFit(t *testing.T) {
	var hand strings.Builder
	hand.WriteString("# My notes\n")
	for i := range 50 {
		fmt.Fprintf(&hand, "Line %d written by hand, about something the agent should know before it starts.\n", i)
	}
	notes := []Entry{entry("retries", "Charges are not retried", note.Pitfall), entry("use-uv", "Run Python with uv", note.Preference)}
	got := Build(hand.String(), notes, 0)
	if !strings.HasPrefix(got, strings.TrimSpace(hand.String())+"\n\n<!-- kamar writes") || strings.Contains(got, "kamar cut") {
		t.Errorf("a text by hand of %d bytes, over half the index, was cut though the notes fit:\n%s", hand.Len(), got)
	}
	if len(got) > DefaultMaxBytes || !strings.Contains(got, "\n- retries — Charges are not retried\n") || !strings.Contains(got, "\n- use-uv — Run Python with uv\n") {
		t.Errorf("index of %d bytes =\n%s", len(got), got)
	}
}

func TestTheMapOfTheShelfStaysAsTheIndexIsWrittenAgain(t *testing.T) {
	topics := MapOf([]Topic{{Name: "Deploys", Summary: "In what   order it ships", Notes: 2}, {Name: "Billing", Summary: "Why Stripe", Notes: 1}, {Name: " "}}, 1000)
	if topics != "## Map\n- **Deploys** (2 notes): In what order it ships\n- **Billing** (1 note): Why Stripe" {
		t.Fatalf("map =\n%s", topics)
	}
	notes := []Entry{entry("retries", "Charges are not retried", note.Pitfall)}
	index := Build(WithMap("# Mine\n\nWritten by hand.\n", topics), notes, 0)
	if !strings.HasPrefix(index, "# Mine\n\nWritten by hand.\n\n"+mapStart+"\n"+topics+"\n"+mapEnd+"\n\n"+mark(DefaultMaxBytes)) {
		t.Errorf("index =\n%s", index)
	}
	if Hand(index) != "# Mine\n\nWritten by hand." || Map(index) != topics {
		t.Errorf("hand = %q, map = %q", Hand(index), Map(index))
	}
	again := Build(index, append(notes, entry("deploy-flow", "How it ships", note.Decision)), 0)
	if Map(again) != topics || !strings.Contains(again, "- deploy-flow — How it ships") {
		t.Errorf("written again, the index =\n%s", again)
	}
	if Build(again, notes, 0) != index {
		t.Error("the index is not the same from the same notes")
	}
	other := WithMap(again, "## Map\n- **Billing** (1 note): Why Stripe")
	if Map(other) != "## Map\n- **Billing** (1 note): Why Stripe" || strings.Count(other, mapStart) != 1 {
		t.Errorf("a new map =\n%s", other)
	}
	if gone := Build(WithMap(again, ""), notes, 0); strings.Contains(gone, mapStart) || strings.Contains(gone, "Deploys") {
		t.Errorf("without its map =\n%s", gone)
	}
	tight := Build(WithMap("", strings.Repeat("- **x** (1 note): y\n", 200)), notes, MinMaxBytes)
	if strings.Contains(tight, mapStart) || !strings.Contains(tight, "- retries") {
		t.Errorf("a map that leaves no room for the pitfalls stayed:\n%s", tight)
	}
}
