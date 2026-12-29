package repo

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Found is a git checkout found on this machine: where it is, the remote its origin names, and when its last commit
// was made.
type Found struct {
	Path   string
	Origin string
	Last   time.Time
}

// skipped are folders that hold tools and dependencies rather than the user's projects.
var skipped = map[string]bool{"node_modules": true, "vendor": true, "venv": true, "target": true, "dist": true,
	"build": true, "__pycache__": true, "go": true, "snap": true, "Library": true, "AppData": true}

// Find lists the git checkouts under root, depth folders down at most, skipping hidden folders and those that hold
// dependencies, newest commit first. It does not look inside a checkout for more.
func Find(ctx context.Context, root string, depth int) []Found {
	var dirs []string
	var walk func(dir string, left int)
	visited := 0
	walk = func(dir string, left int) {
		if visited > 20000 || ctx.Err() != nil {
			return
		}
		visited++
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil && dir != root {
			dirs = append(dirs, dir)
			return
		}
		if left == 0 {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() || strings.HasPrefix(name, ".") || skipped[name] {
				continue
			}
			walk(filepath.Join(dir, name), left-1)
		}
	}
	walk(root, depth)

	out := make([]Found, len(dirs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, dir := range dirs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			f := Found{Path: dir, Origin: Origin(dir)}
			c, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			if s, err := git(c, dir, "log", "-1", "--format=%ct"); err == nil {
				if n, err := strconv.ParseInt(s, 10, 64); err == nil {
					f.Last = time.Unix(n, 0)
				}
			}
			out[i] = f
		}()
	}
	wg.Wait()
	slices.SortStableFunc(out, func(a, b Found) int { return b.Last.Compare(a.Last) })
	return out
}

var urlLine = regexp.MustCompile(`^\s*url\s*=\s*(.+?)\s*$`)

// Origin reads the URL of a checkout's origin from its git config, without running git.
func Origin(dir string) string {
	f, err := os.Open(filepath.Join(dir, ".git", "config"))
	if err != nil {
		return ""
	}
	defer f.Close()
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			in = line == `[remote "origin"]`
			continue
		}
		if m := urlLine.FindStringSubmatch(line); in && m != nil {
			return m[1]
		}
	}
	return ""
}

// IsCheckout reports whether dir is a git checkout.
func IsCheckout(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// Gates suggests the commands that check a checkout's work, from the files it has: its Makefile's test target, or
// the usual test command of its language.
func Gates(dir string) []string {
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		return string(data)
	}
	if regexp.MustCompile(`(?m)^test\s*:`).MatchString(read("Makefile")) {
		return []string{"test=make test"}
	}
	var out []string
	if has("go.mod") {
		out = append(out, "test=go test ./...", "vet=go vet ./...")
	}
	if has("Cargo.toml") {
		out = append(out, "test=cargo test")
	}
	if pkg := read("package.json"); strings.Contains(pkg, `"test"`) {
		pm := "npm"
		switch {
		case has("pnpm-lock.yaml"):
			pm = "pnpm"
		case has("yarn.lock"):
			pm = "yarn"
		case has("bun.lock") || has("bun.lockb"):
			pm = "bun"
		}
		out = append(out, "test="+pm+" test")
	}
	if py := read("pyproject.toml"); strings.Contains(py, "pytest") || has("pytest.ini") {
		if has("uv.lock") {
			out = append(out, "test=uv run pytest")
		} else {
			out = append(out, "test=pytest")
		}
	}
	return out
}

// File is a file of a commit: its path, the hash git gives its content, and its size in bytes.
type File struct {
	Path string
	Hash string
	Size int64
}

// Latest is the commit of a repository's default branch at dir, as its origin has it or, of a checkout of the user's own,
// as it is there.
func Latest(ctx context.Context, dir string, own bool) (string, error) {
	branch := DefaultBranchOf(ctx, dir)
	refs := []string{"refs/remotes/origin/" + branch, "refs/heads/" + branch}
	if own {
		slices.Reverse(refs)
	}
	for _, ref := range refs {
		if commit, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
			return commit, nil
		}
	}
	return "", fmt.Errorf("%s has no commit in %s", dir, branch)
}

// Files are the files a commit has, without links and submodules.
func Files(ctx context.Context, dir, commit string) ([]File, error) {
	out, err := git(ctx, dir, "ls-tree", "-r", "-l", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	var files []File
	for _, line := range strings.Split(out, "\x00") {
		data, path, ok := strings.Cut(line, "\t")
		f := strings.Fields(data)
		if !ok || len(f) != 4 || f[1] != "blob" || !strings.HasPrefix(f[0], "100") {
			continue
		}
		size, _ := strconv.ParseInt(f[3], 10, 64)
		files = append(files, File{Path: path, Hash: f[2], Size: size})
	}
	return files, nil
}

// Content is what a file of a commit has, by its hash. What a partial clone lacks is not asked of its origin.
func Content(ctx context.Context, dir, hash string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", "cat-file", "blob", hash)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1")
	return cmd.Output()
}
