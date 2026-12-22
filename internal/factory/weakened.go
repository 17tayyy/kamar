package factory

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// Weakened is what a change takes away from its tests, as its diff over its base shows it: the test files it deletes,
// the tests it removes, the tests left with fewer assertions and the skips it adds. A test renamed or moved, or an
// assertion changed for another, is none of them. Unread is why kamar could not read them, which counts as weakening
// them: kamar does not merge by itself what it could not look at. Each list has maxListed at most, and More says how
// many it leaves out.
type Weakened struct {
	Deleted []string     `json:",omitempty"`
	Removed []string     `json:",omitempty"`
	Fewer   []string     `json:",omitempty"`
	Skips   []string     `json:",omitempty"`
	More    WeakenedMore `json:",omitzero"`
	Unread  string       `json:",omitempty"`
}

// WeakenedMore is how many of each kind a Weakened found and does not list.
type WeakenedMore struct {
	Deleted, Removed, Fewer, Skips int `json:",omitempty"`
}

// Any says the change weakens a test, or kamar could not tell.
func (w *Weakened) Any() bool {
	return w != nil && (len(w.Deleted)+len(w.Removed)+len(w.Fewer)+len(w.Skips) > 0 || w.Unread != "")
}

// CheckTests keeps in r.Weakened what the change of r's worktree takes away from its tests, or why kamar could not
// read them. A report with no worktree folder is left as it is.
func CheckTests(ctx context.Context, r *Report) {
	if r.Worktree.Dir == "" {
		return
	}
	w, err := WeakenedTests(ctx, r.Worktree.Dir, r.Worktree.Base)
	if err != nil {
		w = &Weakened{Unread: clip(err.Error(), 200)}
	}
	r.Weakened = w
}

// Lines are the findings, each in a line, as a reviewer reads them.
func (w *Weakened) Lines() []string {
	if w == nil {
		return nil
	}
	var out []string
	if w.Unread != "" {
		out = append(out, "tests kamar could not read: "+w.Unread)
	}
	for _, kind := range []struct {
		name  string
		items []string
		more  int
	}{{"test file deleted", w.Deleted, w.More.Deleted}, {"test removed", w.Removed, w.More.Removed},
		{"assertions removed", w.Fewer, w.More.Fewer}, {"skip added", w.Skips, w.More.Skips}} {
		for _, item := range kind.items {
			out = append(out, kind.name+": "+item)
		}
		if kind.more > 0 {
			out = append(out, fmt.Sprintf("%s: %d more, not listed", kind.name, kind.more))
		}
	}
	return out
}

// WeakenedTests finds what the change in dir takes away from its tests, from git diff base...HEAD.
func WeakenedTests(ctx context.Context, dir, base string) (*Weakened, error) {
	git := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.quotePath=false"}, args...)...).Output()
		return string(out), err
	}
	from, err := git("merge-base", base, "HEAD")
	if err != nil {
		return nil, fmt.Errorf("finding where the change starts from %s: %w", base, err)
	}
	from = strings.TrimSpace(from)
	status, err := git("diff", "--name-status", "-M", "--no-color", base+"...HEAD")
	if err != nil {
		return nil, err
	}
	var changes []testChange
	for _, line := range strings.Split(strings.TrimSpace(status), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		var c testChange
		switch kind := fields[0]; {
		case strings.HasPrefix(kind, "R") && len(fields) == 3:
			c.Old, c.New = fields[1], fields[2]
		case kind == "D":
			c.Old = fields[1]
		case kind == "A":
			c.New = fields[1]
		default:
			c.Old, c.New = fields[1], fields[1]
		}
		if testLanguage(c.Old) == "" && testLanguage(c.New) == "" {
			continue
		}
		if c.Old != "" {
			if c.Before, err = git("show", from+":"+c.Old); err != nil {
				return nil, err
			}
		}
		if c.New != "" {
			if c.After, err = git("show", "HEAD:"+c.New); err != nil {
				return nil, err
			}
		}
		changes = append(changes, c)
	}
	return weakenedIn(changes), nil
}

// testChange is a test file as the base has it, at Old, and as the change leaves it, at New; a path is empty when the
// file is not on that side.
type testChange struct {
	Old, New      string
	Before, After string
}

// move is where a test moved from and to.
type move struct{ from, to string }

func weakenedIn(changes []testChange) *Weakened {
	var w Weakened
	var before, after []testFunc
	var skipsBefore, skipsAfter []testSkip
	had, has := map[testScope]bool{}, map[testScope]bool{}
	for _, c := range changes {
		if l := testLanguage(c.Old); l != "" {
			// A test of a file renamed is where the file is now.
			file := c.Old
			if c.New != "" {
				file = c.New
			}
			tests, skips, scopes := readTests(l, file, c.Before)
			before, skipsBefore = append(before, tests...), append(skipsBefore, skips...)
			for _, s := range scopes {
				had[s] = true
			}
		}
		if l := testLanguage(c.New); l != "" {
			tests, skips, scopes := readTests(l, c.New, c.After)
			after, skipsAfter = append(after, tests...), append(skipsAfter, skips...)
			for _, s := range scopes {
				has[s] = true
			}
		}
	}
	fewer, gone, added, moved := pairNamed(before, after)
	for _, f := range fewer {
		addOnce(&w.Fewer, f)
	}
	for _, s := range newSkips(skipsBefore, skipsAfter, had, has, moved) {
		addOnce(&w.Skips, s.of.file+": "+s.line)
	}
	sum := func(fs []testFunc) int {
		n := 0
		for _, f := range fs {
			n += f.asserts
		}
		return n
	}
	without := func(fs, taken []testFunc) []testFunc {
		fs = slices.Clone(fs)
		for _, t := range taken {
			if i := slices.Index(fs, t); i >= 0 {
				fs = slices.Delete(fs, i, i+1)
			}
		}
		return fs
	}
	deletedFiles := map[string]bool{}
	for _, c := range changes {
		if c.New == "" && testLanguage(c.Old) != "" {
			deletedFiles[c.Old] = false
		}
	}
	// A table stands for the tests it has a case for: a new one for as many as its cases, one renamed for those it gains.
	// One that keeps its name stands for none: a case more says nothing of a test gone.
	var tables []testFunc
	added = slices.DeleteFunc(added, func(a testFunc) bool {
		if a.table {
			tables = append(tables, a)
		}
		return a.table
	})
	fresh := len(tables)
	// The first fresh ones are new, and one taken for anything is no longer.
	use := func(i, cases int) {
		t := tables[i]
		t.cases = cases
		if i < fresh {
			fresh--
		}
		tables = append(slices.Delete(tables, i, i+1), t)
	}
	// Each table gone takes a new one of its file that has as many assertions, those of most first; then, one that is left
	// with fewer, which is still not one more.
	slices.SortStableFunc(gone, func(a, b testFunc) int { return byAsserts(b, a) })
	for _, whole := range []bool{true, false} {
		gone = slices.DeleteFunc(gone, func(g testFunc) bool {
			i := slices.IndexFunc(tables[:fresh], func(a testFunc) bool { return a.file == g.file && (a.asserts >= g.asserts || !whole) })
			if !g.table || i < 0 {
				return false
			}
			cases := 0
			if whole {
				cases = gained(g, tables[i])
			}
			use(i, cases)
			return whole
		})
	}
	slices.SortStableFunc(gone, byAsserts)
	// A test renamed, split into several or joined with others in a table tends to stay in its file: each test gone
	// takes first, of the new tests of its file, the one with fewest assertions that has as many, or a table that has
	// and has cases left for it, which a table gone looks for before, or else the largest of them that make as many
	// together; then, of the new tests left anywhere, the one with fewest that has as many.
	var unpaired []testFunc
	for _, g := range gone {
		inTest := func() bool {
			i := slices.IndexFunc(added, func(a testFunc) bool { return a.file == g.file && a.asserts >= g.asserts })
			if i >= 0 {
				added = slices.Delete(added, i, i+1)
			}
			return i >= 0
		}
		inTable := func() bool {
			cases := 1
			if g.table {
				cases = g.cases
			}
			i := slices.IndexFunc(tables, func(a testFunc) bool {
				return a.file == g.file && a.cases > 0 && a.cases >= cases && a.asserts >= g.asserts
			})
			if i >= 0 {
				use(i, tables[i].cases-cases)
			}
			return i >= 0
		}
		if g.table && inTable() || inTest() || !g.table && inTable() {
			continue
		}
		var parts []testFunc
		for _, a := range slices.Backward(slices.SortedStableFunc(slices.Values(slices.Concat(tables[:fresh], added)), byAsserts)) {
			if a.file == g.file && sum(parts) < g.asserts {
				parts = append(parts, a)
			}
		}
		if len(parts) > 0 && sum(parts) >= g.asserts {
			added = without(added, parts)
			for _, p := range parts {
				if i := slices.Index(tables[:fresh], p); i >= 0 {
					use(i, 0)
				}
			}
			continue
		}
		unpaired = append(unpaired, g)
	}
	added = append(added, tables[:fresh]...)
	slices.SortStableFunc(added, byAsserts)
	for _, g := range unpaired {
		if i := slices.IndexFunc(added, func(a testFunc) bool { return a.asserts >= g.asserts }); i >= 0 {
			added = slices.Delete(added, i, i+1)
			continue
		}
		if _, ok := deletedFiles[g.file]; ok {
			deletedFiles[g.file] = true
			continue
		}
		addOnce(&w.Removed, g.file+": "+g.name)
	}
	for _, c := range changes {
		if lost, ok := deletedFiles[c.Old]; ok && (lost || !slices.ContainsFunc(before, func(f testFunc) bool { return f.file == c.Old })) {
			addOnce(&w.Deleted, c.Old)
		}
	}
	if !w.Any() {
		return nil
	}
	w.Deleted, w.More.Deleted = cutList(w.Deleted)
	w.Removed, w.More.Removed = cutList(w.Removed)
	w.Fewer, w.More.Fewer = cutList(w.Fewer)
	w.Skips, w.More.Skips = cutList(w.Skips)
	return &w
}

func byAsserts(a, b testFunc) int { return a.asserts - b.asserts }

// gained is how many cases a table has over those of the one it was, or none when a file does not say either.
func gained(before, after testFunc) int {
	if before.cases == uncounted || after.cases == uncounted {
		return 0
	}
	return max(0, after.cases-before.cases)
}

// pairNamed pairs the tests a change had before it with those of their name after it, and gives those left with fewer
// assertions, each with its own count, those with no pair on either side, the ones of fewest assertions first, and the
// files a test moved between. A test is looked for in its own file, and in the others only when the change leaves its
// file with more or fewer tests of its name: what one file loses, another that gains does not make up for.
func pairNamed(before, after []testFunc) (fewer []string, gone, added []testFunc, moved map[move]bool) {
	moved = map[move]bool{}
	order := func(a, b testFunc) int {
		if a.asserts != b.asserts {
			return a.asserts - b.asserts
		}
		return strings.Compare(a.file+"\x00"+a.name, b.file+"\x00"+b.name)
	}
	gone, added = slices.SortedFunc(slices.Values(before), order), slices.SortedFunc(slices.Values(after), order)
	type place struct{ file, name string }
	more := map[place]int{}
	for _, f := range after {
		more[place{f.file, f.name}]++
	}
	for _, f := range before {
		more[place{f.file, f.name}]--
	}
	anywhere := func(b, a testFunc) bool { return a.name == b.name }
	inFile := func(b, a testFunc) bool { return a.name == b.name && a.file == b.file }
	inFileOfAsMany := func(b, a testFunc) bool { return inFile(b, a) && more[place{b.file, b.name}] == 0 }
	for _, pass := range []struct {
		fits  func(b, a testFunc) bool
		whole bool // only the pairs that lose no assertion
	}{{inFile, true}, {inFileOfAsMany, false}, {anywhere, true}, {inFile, false}, {anywhere, false}} {
		// From the test of most assertions, each takes the one of fewest that has as many, or else the largest.
		for i := len(gone) - 1; i >= 0; i-- {
			b, to := gone[i], -1
			for j, a := range added {
				if !pass.fits(b, a) || pass.whole && a.asserts < b.asserts {
					continue
				}
				to = j
				if pass.whole {
					break
				}
			}
			if to < 0 {
				continue
			}
			a, from := added[to], ""
			if a.file != b.file {
				moved[move{b.file, a.file}] = true
				from = ", from " + b.file
			}
			if a.asserts < b.asserts {
				fewer = append(fewer, fmt.Sprintf("%s: %s%s (%d → %d)", a.file, a.name, from, b.asserts, a.asserts))
			}
			gone, added = slices.Delete(gone, i, i+1), slices.Delete(added, to, to+1)
		}
	}
	slices.Sort(fewer)
	return fewer, gone, added, moved
}

func addOnce(list *[]string, item string) {
	if !slices.Contains(*list, item) {
		*list = append(*list, item)
	}
}

// cutList is the start of a list, as much of it as kamar lists, and how many it leaves out.
func cutList(list []string) ([]string, int) {
	n := min(len(list), maxListed)
	return list[:n], len(list) - n
}
