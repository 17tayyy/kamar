package repo

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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
	out, err := git(ctx, w.Dir, "--no-optional-locks", "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "-M", from)
	if err != nil {
		return Live{}, err
	}
	var files []Touched
	for _, c := range parseDiff(out, math.MaxInt) {
		f := Touched{Change: c}
		if info, err := os.Lstat(filepath.Join(w.Dir, c.Path)); err == nil && c.Status != "removed" {
			f.At = info.ModTime().UTC().Truncate(time.Second)
		}
		files = append(files, f)
	}
	news, err := w.untracked(ctx)
	if err != nil {
		return Live{}, err
	}
	// A new file is read only once its turn comes, for its diff to be read only when it fits.
	isNew := map[string]os.FileInfo{}
	for _, n := range news {
		isNew[n.name] = n.info
		files = append(files, Touched{Change: Change{Path: n.name, Status: "added"}, At: n.info.ModTime().UTC().Truncate(time.Second)})
	}
	sort.SliceStable(files, func(i, j int) bool {
		if !files[i].At.Equal(files[j].At) {
			return files[i].At.After(files[j].At)
		}
		return files[i].Path < files[j].Path
	})
	used := 0
	for i := range files {
		if info, ok := isNew[files[i].Path]; ok && files[i].Status == "added" && files[i].Patch == "" {
			files[i].Change = newFile(filepath.Join(w.Dir, files[i].Path), files[i].Path, info, limit-used)
		}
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

type untrackedFile struct {
	name string
	info os.FileInfo
}

// untracked are the files git does not track yet, as many as Live lists, those written last.
func (w Worktree) untracked(ctx context.Context) ([]untrackedFile, error) {
	out, err := git(ctx, w.Dir, "-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	var files []untrackedFile
	for _, p := range strings.Split(strings.TrimRight(out, "\x00"), "\x00") {
		if p == "" {
			continue
		}
		if info, err := os.Lstat(filepath.Join(w.Dir, p)); err == nil && info.Mode().IsRegular() {
			files = append(files, untrackedFile{p, info})
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].info.ModTime().After(files[j].info.ModTime()) })
	return files[:min(len(files), liveUntracked)], nil
}

// Stamp is cheap to read and changes whenever what Live reads may have: the commit the worktree is at, what git's
// status says of it, and the size and time of each file it names.
func (w Worktree) Stamp(ctx context.Context) (string, error) {
	head, err := git(ctx, w.Dir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	status, err := git(ctx, w.Dir, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00", head, status)
	entries := strings.Split(strings.TrimRight(status, "\x00"), "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		if e[0] == 'R' || e[0] == 'C' {
			// A rename or a copy names where it came from next.
			i++
		}
		if info, err := os.Lstat(filepath.Join(w.Dir, e[3:])); err == nil {
			fmt.Fprintf(h, "%s %d %d\x00", e[3:], info.Size(), info.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// newFile is a file git does not track yet as a change that adds it, with its diff when it is text whose diff fits in
// room bytes, or else only how many lines it has, when it is text not too big to count them.
func newFile(path, name string, info os.FileInfo, room int) Change {
	c := Change{Path: name, Status: "added"}
	f, err := os.Open(path)
	if err != nil {
		return c
	}
	defer f.Close()
	head := make([]byte, 8000)
	n, _ := io.ReadFull(f, head)
	if bytes.IndexByte(head[:n], 0) >= 0 {
		return c
	}
	// Its diff takes at least the text, so one bigger than room does not fit.
	if info.Size() > int64(max(room, 0)) {
		if info.Size() <= countedBytes {
			c.Additions = countLines(io.MultiReader(bytes.NewReader(head[:n]), f))
		}
		return c
	}
	rest, err := io.ReadAll(f)
	if err != nil {
		return c
	}
	text := string(head[:n]) + string(rest)
	if text == "" {
		return c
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
	return c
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
