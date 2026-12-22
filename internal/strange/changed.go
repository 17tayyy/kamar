package strange

import (
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/17tayyy/wong/memory/check"
)

// lastChanges keeps when each file of kamar's clones last changed in git, by clone, until its origin's main branch
// moves: one read of the clone's history serves every note of every task, instead of one for each file a note cites.
type lastChanges struct {
	mu     sync.Mutex
	clones map[string]cloneChanges
}

type cloneChanges struct {
	head string
	// when is the last change of each file and folder, in Unix seconds, those deleted since included; has says which are
	// still there.
	when map[string]int64
	has  map[string]bool
}

// of are the changes of the clone at dir as origin/HEAD is now; none when git cannot tell.
func (l *lastChanges) of(ctx context.Context, dir string) cloneChanges {
	head, err := gitRead(ctx, dir, "rev-parse", "--verify", "-q", "origin/HEAD^{commit}")
	if err != nil {
		return cloneChanges{}
	}
	head = strings.TrimSpace(head)
	l.mu.Lock()
	defer l.mu.Unlock()
	if c, ok := l.clones[dir]; ok && c.head == head {
		return c
	}
	c, err := readChanges(ctx, dir, head)
	if err != nil {
		return cloneChanges{}
	}
	if l.clones == nil {
		l.clones = map[string]cloneChanges{}
	}
	l.clones[dir] = c
	return c
}

func readChanges(ctx context.Context, dir, head string) (cloneChanges, error) {
	c := cloneChanges{head: head, when: map[string]int64{}, has: map[string]bool{}}
	// A renamed file counts as changed under both names, and a merge changes what it has unlike all its parents.
	history, err := gitRead(ctx, dir, "log", "-c", "--no-renames", "--name-only", "--format=%x00%ct", head)
	if err != nil {
		return c, err
	}
	for commit := range strings.SplitSeq(history, "\x00") {
		at, files, _ := strings.Cut(commit, "\n")
		unix, err := strconv.ParseInt(at, 10, 64)
		if err != nil {
			continue
		}
		for f := range strings.SplitSeq(files, "\n") {
			// The log goes from the newest commit: the first one that names a file is its last change, and its folders'.
			for ; f != "" && f != "."; f = filepath.ToSlash(filepath.Dir(f)) {
				if _, ok := c.when[f]; ok {
					continue
				}
				c.when[f] = unix
			}
		}
	}
	tree, err := gitRead(ctx, dir, "ls-tree", "-r", "-t", "-z", "--name-only", head)
	if err != nil {
		return c, err
	}
	for f := range strings.SplitSeq(tree, "\x00") {
		c.has[f] = true
	}
	return c, nil
}

func gitRead(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.quotePath=false"}, args...)...).Output()
	return string(out), err
}

// fileAnchor is the line or the heading a source points at within its file.
var fileAnchor = regexp.MustCompile(`(:\d+)+$|#.*$`)

// citedChanges are the files a note cites in its sources, as file:<repo>/<path>, that changed after since, as
// check.Cache.Changes gives them; changes has those of each repository by the name the notes cite it by.
func citedChanges(sources []string, changes func(repo string) cloneChanges, since time.Time) []check.Change {
	if since.IsZero() {
		return nil
	}
	var out []check.Change
	for _, src := range sources {
		path, ok := strings.CutPrefix(src, "file:")
		if !ok {
			continue
		}
		name, rel, ok := strings.Cut(fileAnchor.ReplaceAllString(strings.TrimSpace(path), ""), "/")
		rel = strings.TrimSuffix(rel, "/")
		if !ok || rel == "" {
			continue
		}
		c := changes(name)
		unix, ok := c.when[rel]
		if when := time.Unix(unix, 0); ok && when.After(since) {
			out = append(out, check.Change{File: strings.TrimSuffix(path, "/"), When: when, Gone: !c.has[rel]})
		}
	}
	return out
}
