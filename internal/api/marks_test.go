package api

import (
	"strings"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/store"
)

// What a notification says of a task has no marks of Markdown, and keeps the names it has as they are written.
func TestANoticeHasNoMarks(t *testing.T) {
	for title, want := range map[string]string{
		"Fix the CI of `main` in **acme/shop**":              "Fix the CI of main in acme/shop",
		"# Fix *it* and __that__":                            "Fix it and that",
		"Read KAMAR_RELEASE_TEST_TOKEN from task_replies":    "Read KAMAR_RELEASE_TEST_TOKEN from task_replies",
		"Read `KAMAR_RELEASE_TEST_TOKEN` and _task_replies_": "Read KAMAR_RELEASE_TEST_TOKEN and task_replies",
		"Keep `_private_` and `**` as they are":              "Keep _private_ and ** as they are",
		"See [the guide](https://example.com/a_b) ~~now~~":   "See the guide now",
		"*a* *b* _c_ **d `e` f**":                            "a b c d e f",
		"2 * 3 * 4 and a_b_c":                                "2 * 3 * 4 and a_b_c",
		"- one\nand another line":                            "- one",
	} {
		if got := titleLine(title, 120); got != want {
			t.Errorf("%q shows as %q, not %q", title, got, want)
		}
	}
	// The marks go before it is cut, so that none is left alone.
	if got := titleLine("Fix `"+strings.Repeat("a", 200)+"` now", 120); strings.Contains(got, "`") || len([]rune(got)) != 120 {
		t.Errorf("cut, it shows as %q", got)
	}
	if got := plain("# Why\n\n- `task_replies` is **slow**\n- it _is_", 160); got != "Why task_replies is slow it is" {
		t.Errorf("a text shows as %q", got)
	}
	h, ok := taskNews(store.Task{ID: "t1", Source: "/code/shop", Text: "Fix the CI of `main`\n\nNow.", State: store.Failed, Finished: time.Now()}, time.Now())
	if !ok || h.Subject != "Fix the CI of main" {
		t.Errorf("a task that failed is told as %q", h.Subject)
	}
	h, ok = taskNews(store.Task{ID: "t2", Source: "/code/shop", Text: "x", State: store.Waiting, Finished: time.Now(),
		Report: []byte(`{"Decision":{"question":"Keep ` + "`task_replies`" + `?","options":[{"label":"Keep ` + "`it`" + `"},{"label":"No"}],"recommended":1}}`)}, time.Now())
	if !ok || h.Subject != "Keep task_replies?" || h.Recommended != "Keep it" {
		t.Errorf("a question is told as %q, with %q", h.Subject, h.Recommended)
	}
}
