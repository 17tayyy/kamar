package watch

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/store"
)

func TestWhatKamarHasLeftToDoOnAPullRequest(t *testing.T) {
	now := time.Now()
	const green, red = `{"sha":"abc","total":2,"passed":2}`, `{"sha":"abc","total":2,"failed":1,"passed":1}`
	checks, cifix, notRun, basefix := ChecksRead("acme/api", 7), ciFixFlag("t1"), ciNotRunFlag("t1"), baseFixFlag("t1")
	for _, c := range []struct {
		name  string
		flags map[string]string
		brief string
		held  bool
		ended time.Duration
		noFix bool
		alone bool
		undo  bool
		log   string
		want  string
	}{
		{name: "not briefed", flags: map[string]string{checks: green}, brief: "old", want: LeftBrief},
		{name: "its checks unread", want: LeftChecks},
		{name: "its checks read on another commit", flags: map[string]string{checks: `{"sha":"old","total":1,"passed":1}`}, want: LeftChecks},
		{name: "its CI running", flags: map[string]string{checks: `{"sha":"abc","total":2,"pending":1}`}, want: LeftCI},
		{name: "no checks yet", flags: map[string]string{checks: `{"sha":"abc"}`}, want: LeftCI},
		{name: "no checks at all", flags: map[string]string{checks: `{"sha":"abc"}`}, ended: time.Hour, want: LeftNothing},
		{name: "green", flags: map[string]string{checks: green}, want: LeftNothing},
		{name: "its gates to run on its base", flags: map[string]string{checks: green, BasePending("acme/api", 7): "def"}, want: LeftBase},
		{name: "red, to fix", flags: map[string]string{checks: red}, want: LeftFix},
		{name: "red, fixed before at another commit", flags: map[string]string{checks: red, cifix: "1 old"}, want: LeftFix},
		{name: "red, tried at this commit", flags: map[string]string{checks: red, cifix: "1 abc"}, want: LeftNothing},
		{name: "red, with no tries left", flags: map[string]string{checks: red, cifix: "9 old"}, want: LeftNothing},
		{name: "red as it could not start", flags: map[string]string{checks: red, notRun: "abc billing"}, want: LeftNothing},
		{name: "red, with a person on it", flags: map[string]string{checks: red}, held: true, want: LeftNothing},
		{name: "red, not to fix", flags: map[string]string{checks: red}, noFix: true, alone: true, want: LeftNothing},
		{name: "red, before the fix kamar has yet to read", flags: map[string]string{checks: red, cifix: "1 abc"}, log: `[{"SHA":"abc"},{"SHA":"def"}]`, want: LeftChecks},
		{name: "green, before what its task pushed since", flags: map[string]string{checks: green}, log: `[{"SHA":"abc"},{"SHA":"def"}]`, want: LeftChecks},
		{name: "green at the last commit of its task", flags: map[string]string{checks: green}, log: `[{"SHA":"old"},{"SHA":"abc"}]`, want: LeftNothing},
		{name: "green at a commit somebody else pushed", flags: map[string]string{checks: green}, log: `[{"SHA":"old"},{"SHA":"def"}]`, want: LeftNothing},
		{name: "a clash just worked on", flags: map[string]string{checks: green, basefix: "1 abc def"}, want: LeftConflict},
		{name: "a clash worked on a while ago", flags: map[string]string{checks: green, basefix: "1 abc def"}, ended: 2 * conflictSeen, want: LeftNothing},
		{name: "a clash that waits for its turn", flags: map[string]string{checks: green, BaseWait("acme/api", 7): `{"base":"main","behind":6}`}, want: LeftConflict},
		{name: "a clash that waits for its turn, in red", flags: map[string]string{checks: red, BaseWait("acme/api", 7): `{"base":"main","behind":6}`}, want: LeftConflict},
		{name: "nobody looks at its checks", noFix: true, want: LeftNothing},
		{name: "undoes another", undo: true, want: LeftNothing},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, err := store.Open(filepath.Join(t.TempDir(), "kamar.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			for name, value := range c.flags {
				if err := st.SetFlag(name, value); err != nil {
					t.Fatal(err)
				}
			}
			ended := now.Add(-c.ended)
			task := &store.Task{ID: "t1", State: store.Done, Finished: ended, Report: json.RawMessage(`{"Worktree":{"Dir":"/w/1"},"Log":` + cmp.Or(c.log, "[]") + `}`)}
			if c.held {
				task.State = store.NeedsHuman
			}
			if c.undo {
				task = nil
			}
			p := store.Pull{Repo: "acme/api", TaskID: "t1", BriefSHA: "abc", Pull: github.Pull{Number: 7, State: "open", HeadSHA: "abc"}}
			if c.brief != "" {
				p.BriefSHA = c.brief
			}
			fix := !c.noFix
			cfg, r := config.Config{CIFix: &fix}, config.Repo{Source: "/code/api"}
			if c.alone {
				r.Gates, r.AutoMerge = []string{"go test ./..."}, config.AutoMergeSafe
			}
			if got := Left(st, cfg, r, p, task, "private", ended, now); got != c.want {
				t.Errorf("left %q, want %q", got, c.want)
			}
		})
	}
}
