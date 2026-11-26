package repo

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Touched is a file the worktree changes over its base, with when it was last written: zero for one it removed.
type Touched struct {
	Change
	At time.Time `json:"touched,omitzero"`
}

// Live is what a worktree changes over its base as it is now, committed or not: its files, the ones written last
// first, and the commits the branch has.
type Live struct {
	Files   []Touched `json:"files"`
	Commits []Made    `json:"commits"`
}

// The most new files Live lists, and the biggest whose lines it counts.
const (
	liveUntracked = 300
	countedBytes  = 64 << 20
)

// Live reads what the worktree changes over its base now, new files included, with the diffs of about limit bytes in
// all, those of the files written last first. A binary file, or one whose diff does not fit, goes with no diff.
func (w Worktree) Live(ctx context.Context, limit int) (Live, error) {
	from, err := git(ctx, w.Dir, "merge-base", w.Base, "HEAD")
	if err != nil {
		return Live{}, err
	}
	out, err := git(ctx, w.Dir, "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "-M", from)
	if err != nil {
		return Live{}, err
	}
	var files []Touched
	for _, c := range parseDiff(out, math.MaxInt) {
		files = append(files, Touched{Change: c})
	}
	untracked, err := git(ctx, w.Dir, "-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return Live{}, err
	}
	for i, p := range strings.Split(strings.TrimRight(untracked, "\x00"), "\x00") {
		if p == "" || i >= liveUntracked {
			break
		}
		if c, ok := newFile(filepath.Join(w.Dir, p), p, limit); ok {
			files = append(files, Touched{Change: c})
		}
	}
	for i := range files {
		if info, err := os.Lstat(filepath.Join(w.Dir, files[i].Path)); err == nil && files[i].Status != "removed" {
			files[i].At = info.ModTime().UTC().Truncate(time.Second)
		}
	}
	sort.SliceStable(files, func(i, j int) bool {
		if !files[i].At.Equal(files[j].At) {
			return files[i].At.After(files[j].At)
		}
		return files[i].Path < files[j].Path
	})
	used := 0
	for i := range files {
		if used+len(files[i].Patch) > limit {
			files[i].Patch = ""
		}
		used += len(files[i].Patch)
	}
	commits, err := w.Log(ctx)
	if err != nil {
		return Live{}, err
	}
	if files == nil {
		files = []Touched{}
	}
	if commits == nil {
		commits = []Made{}
	}
	return Live{Files: files, Commits: commits}, nil
}

// newFile is a file git does not track yet as a change that adds it, with its diff when it is text of at most limit
// bytes, or else only how many lines it has, when it is text not too big to count them.
func newFile(path, name string, limit int) (Change, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return Change{}, false
	}
	c := Change{Path: name, Status: "added"}
	f, err := os.Open(path)
	if err != nil {
		return c, true
	}
	defer f.Close()
	head := make([]byte, 8000)
	n, _ := io.ReadFull(f, head)
	if bytes.IndexByte(head[:n], 0) >= 0 {
		return c, true
	}
	if info.Size() > int64(limit) {
		if info.Size() <= countedBytes {
			c.Additions = countLines(io.MultiReader(bytes.NewReader(head[:n]), f))
		}
		return c, true
	}
	rest, err := io.ReadAll(f)
	if err != nil {
		return c, true
	}
	text := string(head[:n]) + string(rest)
	if text == "" {
		return c, true
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	var b strings.Builder
	b.WriteString("@@ -0,0 +1")
	if len(lines) != 1 {
		b.WriteString("," + strconv.Itoa(len(lines)))
	}
	b.WriteString(" @@")
	for _, l := range lines {
		b.WriteString("\n+" + l)
	}
	if !strings.HasSuffix(text, "\n") {
		b.WriteString("\n\\ No newline at end of file")
	}
	c.Additions, c.Patch = len(lines), b.String()
	return c, true
}

func countLines(r io.Reader) int {
	n, last := 0, byte('\n')
	br := bufio.NewReaderSize(r, 64<<10)
	buf := make([]byte, 64<<10)
	for {
		k, err := br.Read(buf)
		if k > 0 {
			n += bytes.Count(buf[:k], []byte{'\n'})
			last = buf[k-1]
		}
		if err != nil {
			break
		}
	}
	if last != '\n' {
		n++
	}
	return n
}
