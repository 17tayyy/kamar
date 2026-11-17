package memory

import "testing"

func TestTwoCopiesOfAnIndexThatChangedApartAreJoined(t *testing.T) {
	here := "- [a](a.md) — A, rewritten here\n- [b](b.md) — B\n- [mine](mine.md) — written here\n"
	there := "- [a](a.md) — A\n- [b](b.md) — B\n- [approved](approved.md) — approved in the app\n- [gone](gone.md) — removed\n"
	files := map[string]bool{"a.md": true, "b.md": true, "mine.md": true, "approved.md": true}
	got := string(MergeIndex([]byte(here), []byte(there), func(f string) bool { return files[f] }))
	want := "- [a](a.md) — A, rewritten here\n- [b](b.md) — B\n- [mine](mine.md) — written here\n- [approved](approved.md) — approved in the app\n"
	if got != want {
		t.Errorf("joined index =\n%s\nwant\n%s", got, want)
	}
}
