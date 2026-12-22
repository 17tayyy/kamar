package factory

import (
	"cmp"
	"context"
	"fmt"
	"maps"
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
	// deleted are the files of tests that go, and whether one of their tests is lost with them.
	deleted := map[string]bool{}
	for _, c := range changes {
		old, now := testLanguage(c.Old), testLanguage(c.New)
		if !namedAsTest(c.Old) && !namedAsTest(c.New) && !hasTests(old, c.Before) && !hasTests(now, c.After) {
			continue
		}
		if old != "" {
			// A test of a file renamed is where the file is now.
			file := c.Old
			if c.New != "" {
				file = c.New
			}
			tests, skips, scopes := readTests(old, file, c.Before)
			before, skipsBefore = append(before, tests...), append(skipsBefore, skips...)
			for _, s := range scopes {
				had[s] = true
			}
			if c.New == "" {
				deleted[c.Old] = len(tests) == 0
			}
		}
		if now != "" {
			tests, skips, scopes := readTests(now, c.New, c.After)
			after, skipsAfter = append(after, tests...), append(skipsAfter, skips...)
			for _, s := range scopes {
				has[s] = true
			}
		}
	}
	all := kinOf(slices.Concat(before, after))
	fewer, gone, added, moved := pairNamed(before, after, all)
	for _, g := range gone {
		maps.Copy(all.gone, g.says.words)
	}
	for _, f := range fewer {
		addOnce(&w.Fewer, f)
	}
	for _, s := range newSkips(skipsBefore, skipsAfter, had, has, moved) {
		addOnce(&w.Skips, s.of.file+": "+s.line)
	}
	// A table gone may be still a table or be now a test: it is read the way that leaves fewer tests removed.
	lost := removedOf(gone, added, all, nil)
	if made := all.madeTests(gone, added); len(made) > 0 {
		if other := removedOf(gone, added, all, made); len(other) < len(lost) {
			lost = other
		}
	}
	for _, g := range lost {
		if _, ok := deleted[g.file]; ok {
			deleted[g.file] = true
			continue
		}
		addOnce(&w.Removed, g.file+": "+g.name)
	}
	for _, c := range changes {
		if deleted[c.Old] {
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

// removedOf are the tests gone, of those with no other of their name, that none of the new ones added stands for. The
// tables gone in made are read as made tests, which look for no table.
func removedOf(gone, added []testFunc, all kin, made []testFunc) []testFunc {
	lost, won := gone, added
	gone, added = slices.Clone(gone), slices.Clone(added)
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
	// Each table gone takes a new one of its file that is like it and has as many assertions, those of most first and, of
	// those of as many, the two nearest; then, one that is left with fewer, which is still not one more.
	for _, whole := range []bool{true, false} {
		type couple struct {
			gone, added testFunc
			near        []float64
		}
		var couples []couple
		for _, g := range gone {
			for _, a := range tables[:fresh] {
				if g.table && !slices.Contains(made, g) && a.file == g.file && (a.asserts >= g.asserts) == whole && all.tableLike(g, a) >= sameTest {
					couples = append(couples, couple{g, a, append(all.near(g, a), all.like(g, a))})
				}
			}
		}
		slices.SortStableFunc(couples, func(a, b couple) int { return cmp.Or(byAsserts(b.gone, a.gone), slices.Compare(b.near, a.near)) })
		alone := slices.Clone(gone)
		for _, c := range couples {
			i := slices.Index(tables[:fresh], c.added)
			if i < 0 || !slices.Contains(alone, c.gone) {
				continue
			}
			alone = without(alone, []testFunc{c.gone})
			if whole {
				gone = without(gone, []testFunc{c.gone})
				use(i, gained(c.gone, c.added))
			} else {
				won = without(won, []testFunc{c.added})
				use(i, 0)
			}
		}
	}
	slices.SortStableFunc(gone, byAsserts)
	// A test renamed, split into several or joined with others in a table tends to stay in its file, and to say there what
	// it said. A table gone looks first for another that has cases left for it, and any other for a new test; then each
	// looks for the other thing, for the new tests that say most of it and make as many assertions together, and for one
	// in another file. pair takes the likest first and, of those as like, the ones of fewest assertions.
	pair := func(fits func(g, a testFunc) bool) {
		type couple struct {
			gone, added testFunc
			like        float64
		}
		var couples []couple
		for _, g := range gone {
			for _, a := range added {
				like := all.like(g, a)
				if slices.Contains(made, g) && all.named(g, a) >= sameNames {
					near := all.near(g, a)
					like = sameTest + (near[0]+near[1])/2*(1-sameTest)
				}
				if a.asserts >= g.asserts && like >= sameTest && fits(g, a) {
					couples = append(couples, couple{g, a, like})
				}
			}
		}
		slices.SortStableFunc(couples, func(a, b couple) int { return cmp.Compare(b.like, a.like) })
		for _, c := range couples {
			if slices.Contains(gone, c.gone) && slices.Contains(added, c.added) {
				gone, added = without(gone, []testFunc{c.gone}), without(added, []testFunc{c.added})
			}
		}
	}
	join := func(g testFunc) bool {
		cases := 1
		if g.table {
			cases = g.cases
		}
		i := slices.IndexFunc(tables, func(a testFunc) bool {
			return a.file == g.file && a.cases > 0 && a.cases >= cases && a.asserts >= g.asserts && all.joined(g, a) >= sameNames
		})
		if i >= 0 {
			use(i, tables[i].cases-cases)
		}
		return i >= 0
	}
	gone = slices.DeleteFunc(gone, func(g testFunc) bool { return g.table && !slices.Contains(made, g) && join(g) })
	pair(func(g, a testFunc) bool { return a.file == g.file })
	gone = slices.DeleteFunc(gone, func(g testFunc) bool { return !g.table && join(g) })
	gone = slices.DeleteFunc(gone, func(g testFunc) bool {
		var near, parts []testFunc
		for _, a := range slices.Backward(slices.SortedStableFunc(slices.Values(slices.Concat(tables[:fresh], added)), byAsserts)) {
			if a.file == g.file && all.like(g, a) > 0 {
				near = append(near, a)
			}
		}
		slices.SortStableFunc(near, func(a, b testFunc) int { return cmp.Compare(all.like(g, b), all.like(g, a)) })
		for _, a := range near {
			if sum(parts) < g.asserts {
				parts = append(parts, a)
			}
		}
		if len(parts) < 2 || sum(parts) < g.asserts || all.like(g, parts...) < sameTest {
			return false
		}
		added = without(added, parts)
		for _, p := range parts {
			if i := slices.Index(tables[:fresh], p); i >= 0 {
				use(i, 0)
			}
		}
		return true
	})
	added = append(added, tables[:fresh]...)
	slices.SortStableFunc(added, byAsserts)
	pair(func(g, a testFunc) bool { return true })
	// Any new test with as many assertions stands for one gone, whatever it says: one renamed and written anew is not one
	// removed. When that leaves some, the new tests are given out again with no look at what they say, so that none is
	// left for want of one that another took for being like it.
	gone = unmatched(gone, added)
	if all := unmatched(lost, won); len(all) < len(gone) {
		return all
	}
	return gone
}

func byAsserts(a, b testFunc) int { return a.asserts - b.asserts }

// unmatched are the fewest of the tests gone that can be left with no new one that makes as many assertions, each new one
// standing for one. A test takes one of its file when that leaves no other without: it is likelier to be itself.
func unmatched(gone, added []testFunc) []testFunc {
	gone, added = slices.SortedStableFunc(slices.Values(gone), byAsserts), slices.SortedStableFunc(slices.Values(added), byAsserts)
	// From the tests of most assertions, each takes the new one of most.
	left := func(gone, added []testFunc) []testFunc {
		var out []testFunc
		for _, g := range slices.Backward(gone) {
			if n := len(added); n > 0 && added[n-1].asserts >= g.asserts {
				added = added[:n-1]
			} else {
				out = append(out, g)
			}
		}
		return out
	}
	fewest := len(left(gone, added))
	for i := len(gone) - 1; i >= 0; i-- {
		j := slices.IndexFunc(added, func(a testFunc) bool { return a.file == gone[i].file && a.asserts >= gone[i].asserts })
		if j < 0 {
			continue
		}
		others, rest := slices.Delete(slices.Clone(gone), i, i+1), slices.Delete(slices.Clone(added), j, j+1)
		if len(left(others, rest)) == fewest {
			gone, added = others, rest
		}
	}
	return left(gone, added)
}

// sameTest is how much of what a test said must be in others of its name, or in those it is split into, and sameNames how
// much of what it named must be in a table it is joined in.
const (
	sameTest  = 0.5
	sameNames = 0.6
)

// kin tells how much two tests of a change are alike: it is in how many of its tests each line and each word is, as what
// many say, such as how they start a server, tells little. known are the words but for the names that only tables have and
// do not call, which may be only what holds each case, and gone those of the tests gone.
type kin struct {
	lines, words map[string]int
	known, gone  map[string]bool
}

func kinOf(tests []testFunc) kin {
	k := kin{map[string]int{}, map[string]int{}, map[string]bool{}, map[string]bool{}}
	for _, t := range tests {
		for line := range t.says.lines {
			k.lines[line]++
		}
		for word := range t.says.words {
			k.words[word]++
			k.known[word] = k.known[word] || !t.table || !t.says.names[word]
		}
		for line := range t.says.lines {
			for _, name := range called.FindAllStringSubmatch(line, -1) {
				k.known[name[1]] = true
			}
		}
	}
	return k
}

// like is how much of what g says is in the tests in, together, from 0 to 1.
func (k kin) like(g testFunc, in ...testFunc) float64 {
	if slices.ContainsFunc(in, func(a testFunc) bool { return a.table != g.table }) {
		return k.joined(g, in...) * sameTest / sameNames
	}
	var lines, words []map[string]bool
	for _, a := range in {
		lines, words = append(lines, a.says.lines), append(words, a.says.words)
	}
	return (said(k.lines, g.says.lines, lines...) + said(k.words, g.says.words, words...)) / 2
}

// joined is how much of what g names is in the tests in, together, some of them tables: a test joined in one does not
// keep its lines, and its texts and numbers may be cases that are elsewhere.
func (k kin) joined(g testFunc, in ...testFunc) float64 {
	var words []map[string]bool
	for _, a := range in {
		words = append(words, a.says.words)
	}
	return said(k.words, g.says.names, words...)
}

// said is how much of what a test says is in any of in, or 1 when it says nothing. Each thing counts less the more
// tests say it, as tests has them, beside that one and those in.
func said(tests map[string]int, what map[string]bool, in ...map[string]bool) float64 {
	some, all := 0.0, 0.0
	for _, one := range slices.Sorted(maps.Keys(what)) {
		others, is := tests[one], false
		for _, m := range in {
			if m[one] {
				others, is = others-1, true
			}
		}
		n := 1 / float64(others*others)
		all += n
		if is {
			some += n
		}
	}
	if all == 0 {
		return 1
	}
	return some / all
}

// named is how much of what the table g names is in a, but for what may be only what holds each case. It is none when g
// names nothing else.
func (k kin) named(g, a testFunc) float64 {
	names := only(g.says.names, k.known)
	if len(names) == 0 {
		return 0
	}
	return said(k.words, names, a.says.words)
}

// only are the words that are also in in.
func only(words, in map[string]bool) map[string]bool {
	words = maps.Clone(words)
	maps.DeleteFunc(words, func(word string, _ bool) bool { return !in[word] })
	return words
}

// tableLike is how much the table g is like a, also when they only name the same.
func (k kin) tableLike(g, a testFunc) float64 {
	return max(k.like(g, a), k.named(g, a)*sameTest/sameNames)
}

// near tells which of several tests a table gone is now, the nearest being the one of most, first by what they name and then
// by all they say, the cases among it: how much of what g says is in a, and how much of what a says is in g. Of a, only
// what some test gone said counts, as what g did not say is of another that a took in, and the rest is only new.
func (k kin) near(g, a testFunc) []float64 {
	both := func(of, in map[string]bool) (float64, float64) {
		return said(k.words, only(of, k.known), a.says.words), said(k.words, only(only(in, k.known), k.gone), g.says.words)
	}
	named, back := both(g.says.names, a.says.names)
	says, from := both(g.says.words, a.says.words)
	return []float64{min(named, back), (says + from) / 2}
}

// madeTests are the tables gone that are now a test: a new one of their file has most of what they name and is nearer than
// any new table there, as one that is only renamed is still a table and has no cases for the tests gone beside it.
func (k kin) madeTests(gone, added []testFunc) []testFunc {
	var made []testFunc
	for _, g := range gone {
		nearest := map[bool][]float64{}
		for _, a := range added {
			if !g.table || a.file != g.file || !a.table && (a.asserts < g.asserts || k.named(g, a) < sameNames) {
				continue
			}
			if near := k.near(g, a); slices.Compare(near, nearest[a.table]) > 0 {
				nearest[a.table] = near
			}
		}
		if slices.Compare(nearest[false], nearest[true]) > 0 {
			made = append(made, g)
		}
	}
	return made
}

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
// file with more or fewer tests of its name: what one file loses, another that gains does not make up for. Nor does a
// test of that name that says nothing of what it said.
func pairNamed(before, after []testFunc, all kin) (fewer []string, gone, added []testFunc, moved map[move]bool) {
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
	anywhere := func(b, a testFunc) bool { return a.name == b.name && all.like(b, a) >= sameTest }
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
