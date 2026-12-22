package repo

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/17tayyy/kamar/internal/repo/repotest"
)

const pushToken = "s3cret-of-the-push"

// trapped is a task's worktree with a commit over main of a clone of the bare repository it returns, which git reaches
// at the address it returns: its folder, or acme/api on GitHub when onGitHub.
func trapped(t *testing.T, onGitHub bool) (c Clone, w Worktree, bare, address string) {
	t.Helper()
	// What an away leaves behind would be here.
	t.Setenv("TMPDIR", t.TempDir())
	root := t.TempDir()
	bare = filepath.Join(root, "acme", "api.git")
	run(t, root, "git", "clone", "--quiet", "--bare", source(t), bare)
	address = bare
	if onGitHub {
		repotest.GitHub(t, repotest.Repos(t, root, pushToken))
		address = "https://github.com/acme/api.git"
	}
	data := t.TempDir()
	c, err := Sync(context.Background(), address, filepath.Join(data, "repos", "api"), pushToken)
	if err != nil {
		t.Fatal(err)
	}
	w, err = c.AddWorktree(context.Background(), filepath.Join(data, "worktrees", "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	commitIn(t, w.Dir, "task.txt")
	return c, w, bare, address
}

func commitIn(t *testing.T, dir, file string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(file+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "-c", "core.hooksPath=/dev/null", "commit", "--quiet", "-m", "add "+file)
	return run(t, dir, "git", "rev-parse", "HEAD")
}

func says(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// both runs f for a remote in a folder and for one on GitHub.
func both(t *testing.T, f func(t *testing.T, onGitHub bool)) {
	t.Run("a folder", func(t *testing.T) { f(t, false) })
	t.Run("GitHub", func(t *testing.T) { f(t, true) })
}

func TestAPushIsOutOfReachOfTheWorktreesHooksAndConfiguration(t *testing.T) {
	both(t, func(t *testing.T, onGitHub bool) {
		ctx := context.Background()
		c, w, bare, address := trapped(t, onGitHub)
		trap := repotest.Set(t, w.Dir, address)
		head := run(t, w.Dir, "git", "rev-parse", "HEAD")
		// The first push asks what the branch is there, the second leases on the first.
		for _, want := range []string{head, ""} {
			if want == "" {
				run(t, w.Dir, "git", "-c", "core.hooksPath=/dev/null", "commit", "--quiet", "--amend", "-m", "reworded")
				want = run(t, w.Dir, "git", "rev-parse", "HEAD")
			}
			err := w.Push(ctx, address, pushToken)
			if err != nil {
				t.Errorf("Push = %v", err)
			}
			if got := run(t, bare, "git", "for-each-ref", "--format=%(objectname)", "refs/heads/kamar"); got != want {
				t.Errorf("the branch there is at %q, not at %s", got, want)
			}
			trap.Check(t, pushToken, says(err), c.Dir, w.Dir, os.Getenv("TMPDIR"))
		}
		if got := run(t, bare, "git", "for-each-ref", "refs/tags"); got != "" {
			t.Errorf("the push took a tag too: %s", got)
		}
		if left, _ := os.ReadDir(os.TempDir()); len(left) != 0 {
			t.Errorf("the pushes left %v", left)
		}
	})
}

func TestAPushRefusedForWhatSomebodyPushedIsOutOfReachOfTheWorktreeToo(t *testing.T) {
	both(t, func(t *testing.T, onGitHub bool) {
		ctx := context.Background()
		c, w, bare, address := trapped(t, onGitHub)
		if err := w.Push(ctx, address, pushToken); err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(t.TempDir(), "other")
		run(t, bare, "git", "clone", "--quiet", "--branch", "kamar/t1", bare, other)
		theirs := commitIn(t, other, "theirs.txt")
		run(t, other, "git", "push", "--quiet", "origin", "kamar/t1")
		trap := repotest.Set(t, w.Dir, address)
		err := w.Push(ctx, address, pushToken)
		if err == nil || !strings.Contains(err.Error(), "kamar/t1 there has commits the branch lacks: ") || !strings.HasSuffix(err.Error(), " add theirs.txt") {
			t.Errorf("Push = %v", err)
		}
		trap.Check(t, pushToken, says(err), c.Dir, w.Dir, os.Getenv("TMPDIR"))
		// With theirs in it, the branch goes on top.
		run(t, w.Dir, "git", "-c", "core.hooksPath=/dev/null", "reset", "--quiet", "--hard", theirs)
		head := commitIn(t, w.Dir, "more.txt")
		if err := w.Push(ctx, address, pushToken); err != nil {
			t.Errorf("Push on top of theirs = %v", err)
		}
		if got := run(t, bare, "git", "rev-parse", "kamar/t1"); got != head {
			t.Errorf("the branch there is at %s, not at %s", got, head)
		}
		trap.Check(t, pushToken, "", c.Dir, w.Dir, os.Getenv("TMPDIR"))
	})
}

func TestTheBaseAReplayMovesToIsFetchedOutOfReachOfTheWorktree(t *testing.T) {
	both(t, func(t *testing.T, onGitHub bool) {
		ctx := context.Background()
		c, w, bare, address := trapped(t, onGitHub)
		merged := run(t, w.Dir, "git", "rev-parse", "HEAD")
		commitIn(t, w.Dir, "more.txt")
		// main squashed the first commit.
		other := filepath.Join(t.TempDir(), "other")
		run(t, bare, "git", "clone", "--quiet", "--branch", "main", bare, other)
		tip := commitIn(t, other, "task.txt")
		run(t, other, "git", "push", "--quiet", "origin", "main")
		trap := repotest.Set(t, w.Dir, address)
		err := w.FetchBase(ctx, address, pushToken, "main")
		if err != nil {
			t.Errorf("FetchBase = %v", err)
		}
		if got := run(t, w.Dir, "git", "rev-parse", "refs/remotes/origin/main"); got != tip {
			t.Errorf("origin/main is at %s, not at %s", got, tip)
		}
		trap.Check(t, pushToken, says(err), c.Dir, w.Dir, os.Getenv("TMPDIR"))
		if err := w.Replay(ctx, "main", merged, Identity{Name: "Ada", Email: "ada@example.com"}); err != nil {
			t.Errorf("Replay = %v", err)
		}
		if got := run(t, w.Dir, "git", "log", "--format=%s", "refs/remotes/origin/main..kamar/t1"); got != "add more.txt" {
			t.Errorf("over main the branch has %q", got)
		}
	})
}

func TestACloneIsFetchedOutOfReachOfTheConfigurationItsWorktreesShare(t *testing.T) {
	ctx := context.Background()
	c, w, bare, address := trapped(t, true)
	run(t, bare, "git", "branch", "gone", "main")
	if _, err := Sync(ctx, address, c.Dir, pushToken); err != nil {
		t.Fatal(err)
	}
	if !c.Has(ctx, "refs/remotes/origin/gone") {
		t.Fatal("a sync did not bring a new branch")
	}
	// A branch has now the name of the folder of the one that went.
	run(t, bare, "git", "branch", "-D", "gone")
	run(t, bare, "git", "branch", "gone/again", "main")
	run(t, bare, "git", "update-ref", "refs/pull/7/head", "main")
	trap := repotest.Set(t, w.Dir, address)
	_, err := Sync(ctx, address, c.Dir, pushToken)
	if err != nil {
		t.Errorf("Sync = %v", err)
	}
	if got := run(t, c.Dir, "git", "for-each-ref", "--format=%(refname)", "refs/remotes"); got != "refs/remotes/origin/HEAD\nrefs/remotes/origin/gone/again\nrefs/remotes/origin/main" {
		t.Errorf("the clone has of origin %q", got)
	}
	ferr := c.Fetch(ctx, address, pushToken, "+refs/pull/7/head:refs/kamar/pull/7")
	if ferr != nil || !c.Has(ctx, "refs/kamar/pull/7") {
		t.Errorf("Fetch = %v", ferr)
	}
	trap.Check(t, pushToken, says(err)+says(ferr), c.Dir, w.Dir, os.Getenv("TMPDIR"))
}

func TestTheTokenGoesToNoHostButTheOneKamarReaches(t *testing.T) {
	args, env := tokenFor("https://github.com/acme/api.git", pushToken)
	for _, c := range []struct {
		scheme, host string
		want         bool
	}{
		{"https", "github.com", true},
		{"https", "example.com", false}, {"https", "api.github.com", false}, {"https", "github.com.example.com", false},
		{"https", "github.com:8443", false}, {"http", "github.com", false},
	} {
		cmd := exec.Command("git", append(args, "credential", "fill")...)
		cmd.Env = append(ownEnv(), env...)
		cmd.Stdin = strings.NewReader("protocol=" + c.scheme + "\nhost=" + c.host + "\n\n")
		out, _ := cmd.CombinedOutput()
		if got := strings.Contains(string(out), "password="+pushToken+"\n"); got != c.want {
			t.Errorf("%s://%s gets the token = %v:\n%s", c.scheme, c.host, got, out)
		}
	}
	if _, env := tokenFor("/a/folder", pushToken); env != nil {
		t.Error("git has the token for a folder")
	}

	// The host kamar reaches sends git on to another, which asks for a password.
	var reached, given bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		_, _, ok := r.BasicAuth()
		given = given || ok
		w.Header().Set("WWW-Authenticate", `Basic realm="elsewhere"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer elsewhere.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.String(), http.StatusFound)
	}))
	defer first.Close()
	w := Worktree{Dir: source(t), Branch: "main"}
	if err := w.Push(context.Background(), first.URL+"/api.git", pushToken); err == nil || strings.Contains(err.Error(), pushToken) {
		t.Errorf("Push = %v", err)
	}
	if !reached || given {
		t.Errorf("the other host was reached %v, and given a password %v", reached, given)
	}
}

func TestABranchOfAShallowFolderIsPushed(t *testing.T) {
	ctx := context.Background()
	src := source(t)
	commitIn(t, src, "second.txt")
	bare := filepath.Join(t.TempDir(), "api.git")
	run(t, src, "git", "clone", "--quiet", "--bare", src, bare)
	folder := filepath.Join(t.TempDir(), "api")
	run(t, src, "git", "clone", "--quiet", "--depth=1", "file://"+bare, folder)
	w, err := Clone{Dir: folder}.AddWorktree(ctx, filepath.Join(t.TempDir(), "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	head := commitIn(t, w.Dir, "task.txt")
	if err := w.Push(ctx, bare, ""); err != nil {
		t.Fatal(err)
	}
	if got := run(t, bare, "git", "rev-parse", "kamar/t1"); got != head {
		t.Errorf("the branch there is at %s, not at %s", got, head)
	}
	tip := commitIn(t, src, "third.txt")
	run(t, src, "git", "push", "--quiet", bare, "main")
	if err := w.FetchBase(ctx, bare, "", "main"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, w.Dir, "git", "log", "-1", "--format=%H", "refs/remotes/origin/main"); got != tip {
		t.Errorf("origin/main is at %s, not at %s", got, tip)
	}
}

func TestABranchOfAPartialCloneIsPushedAndItsBaseFetched(t *testing.T) {
	both(t, func(t *testing.T, onGitHub bool) {
		ctx := context.Background()
		noLFS(t)
		_, _, bare, address := trapped(t, onGitHub)
		run(t, bare, "git", "config", "uploadpack.allowFilter", "true")
		run(t, bare, "git", "config", "uploadpack.allowAnySHA1InWant", "true")
		other := filepath.Join(t.TempDir(), "other")
		run(t, bare, "git", "clone", "--quiet", bare, other)
		// Each version of the file goes as what changed from the one before.
		change := func(line int) string {
			t.Helper()
			lines := make([]string, 2000)
			for i := range lines {
				lines[i] = fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%d %v", i, i <= line)))
			}
			if err := os.WriteFile(filepath.Join(other, "big.txt"), []byte(strings.Join(lines, "\n")), 0o644); err != nil {
				t.Fatal(err)
			}
			tip := commitIn(t, other, fmt.Sprintf("change-%d.txt", line))
			run(t, other, "git", "push", "--quiet", "origin", "main")
			return tip
		}
		change(1)
		folder := filepath.Join(t.TempDir(), "api")
		run(t, bare, "git", "clone", "--quiet", "--filter=blob:none", "file://"+bare, folder)
		w, err := Clone{Dir: folder}.AddWorktree(ctx, filepath.Join(t.TempDir(), "t1"), "kamar/t2", "main")
		if err != nil {
			t.Fatal(err)
		}
		head := commitIn(t, w.Dir, "task.txt")
		// The folder has the commit of this version, and not the file.
		change(2)
		run(t, folder, "git", "fetch", "--quiet", "origin")
		tip := change(3)
		if err := w.FetchBase(ctx, address, pushToken, "main"); err != nil {
			t.Fatalf("FetchBase = %v", err)
		}
		if got := run(t, w.Dir, "git", "rev-parse", "refs/remotes/origin/main"); got != tip {
			t.Errorf("origin/main is at %s, not at %s", got, tip)
		}
		if err := w.Push(ctx, address, pushToken); err != nil {
			t.Fatalf("Push = %v", err)
		}
		if got := run(t, bare, "git", "rev-parse", "kamar/t2"); got != head {
			t.Errorf("the branch there is at %s, not at %s", got, head)
		}
		lfsPointerIn(t, w.Dir, "logo.png", "a logo")
		refused := func(when string) {
			t.Helper()
			if err := w.Push(ctx, address, pushToken); err == nil || !strings.Contains(err.Error(), "files of Git LFS, whose content kamar does not upload: logo.png: ") {
				t.Errorf("%s: Push of a new file of Git LFS = %v", when, err)
			}
			if got := run(t, bare, "git", "rev-parse", "kamar/t2"); got != head {
				t.Errorf("%s: the branch there moved to %s", when, got)
			}
		}
		refused("by kamar, which has all the branches there")
		change(4)
		refusesLFS(t, bare)
		refused("by the repository, whose main is at a commit the folder lacks")
	})
}

// noLFS keeps Git LFS out of a test, where this computer's configuration sets it up: it would look for the content.
func noLFS(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// lfsPointerIn commits in dir, where the images are of Git LFS, what git has of a file whose content is of.
func lfsPointerIn(t *testing.T, dir, file, of string) {
	t.Helper()
	pointer := fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%x\nsize %d\n", sha256.Sum256([]byte(of)), len(of))
	for name, text := range map[string]string{".gitattributes": "*.png filter=lfs diff=lfs merge=lfs -text\n", file: pointer} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commitIn(t, dir, "with-"+file+".txt")
}

func TestABranchWithNewFilesOfGitLFSIsNotPushed(t *testing.T) {
	ctx := context.Background()
	noLFS(t)
	src := source(t)
	lfsPointerIn(t, src, "logo.png", "the first logo")
	lfsPointerIn(t, src, "logo.png", "the second logo")
	bare := filepath.Join(t.TempDir(), "api.git")
	run(t, src, "git", "clone", "--quiet", "--bare", src, bare)
	c, err := Sync(ctx, bare, filepath.Join(t.TempDir(), "api"), "")
	if err != nil {
		t.Fatal(err)
	}
	w, err := c.AddWorktree(ctx, filepath.Join(t.TempDir(), "t1"), "kamar/t1", "main")
	if err != nil {
		t.Fatal(err)
	}
	pushed := func(why string) {
		t.Helper()
		if err := w.Push(ctx, bare, ""); err != nil {
			t.Errorf("%s: Push = %v", why, err)
		}
		if got, want := run(t, bare, "git", "for-each-ref", "--format=%(objectname)", "refs/heads/kamar"), run(t, w.Dir, "git", "rev-parse", "HEAD"); got != want {
			t.Errorf("%s: the branch there is at %q, not at %s", why, got, want)
		}
	}
	run(t, w.Dir, "git", "mv", "logo.png", "brand.png")
	lfsPointerIn(t, w.Dir, "logo.png", "the first logo")
	pushed("a file renamed and another as it once was")
	lfsPointerIn(t, w.Dir, "example.txt", "an example")
	pushed("the text of a pointer in a file that is not of Git LFS")

	was := run(t, bare, "git", "rev-parse", "kamar/t1")
	lfsPointerIn(t, w.Dir, "new one.png", "a new file")
	lfsPointerIn(t, w.Dir, "logo.png", "the third logo")
	commitIn(t, w.Dir, "more.txt")
	err = w.Push(ctx, bare, "")
	if err == nil || !strings.Contains(err.Error(), "kamar/t1 brings files of Git LFS, whose content kamar does not upload: logo.png, new one.png: ") {
		t.Errorf("Push = %v", err)
	}
	if got := run(t, bare, "git", "rev-parse", "kamar/t1"); got != was {
		t.Errorf("the branch there moved from %s to %s", was, got)
	}
	// Somebody pushes them with Git LFS, with the command it says, and the branch goes on.
	_, command, ok := strings.Cut(says(err), "try again: ")
	if want := "git -C '" + w.Dir + "' push '" + bare + "' 'kamar/t1'"; !ok || command != want {
		t.Fatalf("Push says to run %q, not %q", command, want)
	}
	run(t, t.TempDir(), "sh", "-c", command)
	pushed("files somebody pushed")
	commitIn(t, w.Dir, "last.txt")
	pushed("work after them")

	// The agent rewrites what kamar pushed, with a new file: the command goes over that, and over nothing else.
	was = run(t, w.Dir, "git", "rev-parse", "HEAD")
	run(t, w.Dir, "git", "commit", "--quiet", "--amend", "-m", "Rewritten")
	lfsPointerIn(t, w.Dir, "last.png", "the last file")
	_, command, _ = strings.Cut(says(w.Push(ctx, bare, "")), "try again: ")
	if want := "git -C '" + w.Dir + "' push '--force-with-lease=kamar/t1:" + was + "' '" + bare + "' 'kamar/t1'"; command != want {
		t.Fatalf("Push says to run %q, not %q", command, want)
	}
	run(t, t.TempDir(), "sh", "-c", command)
	pushed("a branch rewritten that somebody pushed")

	// What somebody pushed to the branch comes before the files it brings, whether or not its commit is here.
	other := filepath.Join(t.TempDir(), "other")
	run(t, bare, "git", "clone", "--quiet", "--branch", "kamar/t1", bare, other)
	commitIn(t, other, "theirs.txt")
	run(t, other, "git", "push", "--quiet", "origin", "kamar/t1")
	lfsPointerIn(t, w.Dir, "mine.png", "a file of the agent")
	for range 2 {
		if err := w.Push(ctx, bare, ""); err == nil || !strings.Contains(err.Error(), "kamar/t1 there has commits the branch lacks: ") {
			t.Errorf("Push over what somebody pushed = %v", err)
		}
		run(t, w.Dir, "git", "fetch", "--quiet", bare, "kamar/t1")
	}
}

// refusesLFS has the bare repository refuse, as GitHub does, a push with files of Git LFS whose content nobody uploaded.
func refusesLFS(t *testing.T, bare string) {
	t.Helper()
	run(t, bare, "sh", "-c", `mkdir -p hooks lfs && printf '%s' "$1" > hooks/pre-receive && chmod 755 hooks/pre-receive`, "sh", `#!/bin/sh
while read -r old new ref; do
	for id in $(git rev-list --objects "$new" --not --all | cut -d' ' -f1); do
		[ "$(git cat-file -t "$id")" = blob ] || continue
		oid=$(git cat-file blob "$id" | sed -n 's/^oid sha256://p')
		if [ -n "$oid" ] && [ ! -e "lfs/$oid" ]; then
			echo "error: GH008: Your push referenced at least 1 unknown Git LFS object:" >&2
			echo "    $oid" >&2
			exit 1
		fi
	done
done
`)
}

// lfsUploaded puts in the bare repository the content of a file of Git LFS, as its pre-push hook does.
func lfsUploaded(t *testing.T, bare, of string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(bare, "lfs", fmt.Sprintf("%x", sha256.Sum256([]byte(of)))), []byte(of), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestABranchThatBringsFilesOfGitLFSGitHubHasIsPushed(t *testing.T) {
	for _, c := range []struct {
		name, brings string
		how          []string
		movesOn      bool
	}{
		{"somebody brought it up to date and the agent merged that", "kamar/t2", []string{"merge", "--quiet", "--no-edit", "FETCH_HEAD"}, false},
		{"somebody brought it up to date and the agent went on top", "kamar/t2", []string{"rebase", "--quiet", "FETCH_HEAD"}, false},
		{"the agent merged main", "main", []string{"merge", "--quiet", "--no-edit", "FETCH_HEAD"}, false},
		{"the agent merged main, which moved on", "main", []string{"merge", "--quiet", "--no-edit", "FETCH_HEAD"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			both(t, func(t *testing.T, onGitHub bool) {
				ctx := context.Background()
				noLFS(t)
				_, _, bare, address := trapped(t, onGitHub)
				// The clone is of a folder, whose main does not follow GitHub's.
				folder := filepath.Join(t.TempDir(), "folder")
				run(t, bare, "git", "clone", "--quiet", bare, folder)
				clone, err := Sync(ctx, folder, filepath.Join(t.TempDir(), "api"), "")
				if err != nil {
					t.Fatal(err)
				}
				w, err := clone.AddWorktree(ctx, filepath.Join(t.TempDir(), "t2"), "kamar/t2", "main")
				if err != nil {
					t.Fatal(err)
				}
				commitIn(t, w.Dir, "task.txt")
				if err := w.Push(ctx, address, pushToken); err != nil {
					t.Fatal(err)
				}
				other := filepath.Join(t.TempDir(), "other")
				run(t, bare, "git", "clone", "--quiet", bare, other)
				refusesLFS(t, bare)
				lfsUploaded(t, bare, "a logo of main")
				lfsPointerIn(t, other, "logo.png", "a logo of main")
				run(t, other, "git", "push", "--quiet", "origin", "main")
				if c.brings != "main" {
					run(t, other, "git", "checkout", "--quiet", c.brings)
					run(t, other, "git", "merge", "--quiet", "--no-edit", "main")
					run(t, other, "git", "push", "--quiet", "origin", c.brings)
				}
				commitIn(t, w.Dir, "more.txt")
				run(t, w.Dir, "git", "fetch", "--quiet", bare, c.brings)
				run(t, w.Dir, append([]string{"git"}, c.how...)...)
				if c.movesOn {
					commitIn(t, other, "later.txt")
					run(t, other, "git", "push", "--quiet", "origin", "main")
				}
				head := run(t, w.Dir, "git", "rev-parse", "HEAD")
				if err := w.Push(ctx, address, pushToken); err != nil {
					t.Errorf("Push = %v", err)
				}
				if got := run(t, bare, "git", "rev-parse", "kamar/t2"); got != head {
					t.Errorf("the branch there is at %s, not at %s", got, head)
				}
				// Files of its own still stop it.
				lfsPointerIn(t, w.Dir, "new.png", "a logo of the branch")
				if err := w.Push(ctx, address, pushToken); err == nil || !strings.Contains(err.Error(), "does not upload: new.png: ") || !strings.HasSuffix(err.Error(), " push '"+address+"' 'kamar/t2'") {
					t.Errorf("Push of a new file = %v", err)
				}
				if got := run(t, bare, "git", "rev-parse", "kamar/t2"); got != head {
					t.Errorf("the branch there moved to %s", got)
				}
			})
		})
	}
}
