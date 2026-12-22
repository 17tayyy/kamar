package repo

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// away is a bare repository of kamar's own, for as long as git reaches url for the clone or worktree at from: an agent
// may have changed that one's configuration and hooks, which would get the token. It has from's refs, copied, and none
// of its configuration, its hooks or this computer's configuration. Its objects are from's own, so what it fetches is
// there already.
type away struct {
	from  string
	url   string
	token string
	dir   string
	env   []string
	refs  map[string]string
}

// reachEnv starts the names of git's variables that say how to reach the network, the only ones of this computer away
// keeps.
var reachEnv = []string{"GIT_SSL_", "GIT_PROXY_SSL_", "GIT_HTTP_", "GIT_SSH", "GIT_ALLOW_PROTOCOL", "GIT_EXEC_PATH"}

// ownEnv is kamar's environment without the configuration of this computer, nor what git would ask somebody for.
func ownEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_") && !slices.ContainsFunc(reachEnv, func(p string) bool { return strings.HasPrefix(kv, p) })
	})
	return append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "LC_ALL=C")
}

// tokenFor are the options and the variable that have git give token as the password to address's scheme and host, and
// to no other: none when address is not reached over HTTP.
func tokenFor(address, token string) (args, env []string) {
	args = []string{"-c", "credential.helper="}
	u, err := url.Parse(address)
	if err != nil || token == "" || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return args, nil
	}
	return append(args, "-c", "credential."+u.Scheme+"://"+u.Host+".helper="+pushHelper), []string{"KAMAR_PUSH_TOKEN=" + token}
}

var shallowCommit = regexp.MustCompile(`(?m)^[0-9a-f]{40,64}$`)

// goAway makes the away of the repository at from that reaches url with token. Whoever calls it calls its end.
func goAway(ctx context.Context, from, url, token string) (*away, error) {
	out, err := git(ctx, from, "rev-parse", "--path-format=absolute", "--show-object-format", "--git-path", "objects", "--git-path", "shallow")
	if err != nil {
		return nil, err
	}
	said := strings.Split(out, "\n")
	if len(said) != 3 {
		return nil, fmt.Errorf("git rev-parse in %s: %q is not where its objects are", from, out)
	}
	format, objects, shallow := said[0], said[1], said[2]
	a := &away{from: from, url: url, token: token}
	if a.refs, err = refsOf(ctx, from, nil); err != nil {
		return nil, err
	}
	if a.dir, err = os.MkdirTemp("", "kamar-away-"); err != nil {
		return nil, err
	}
	made := func() error {
		if out, err := gitWith(ctx, a.dir, ownEnv(), "", "init", "--quiet", "--bare", "--template=", "--object-format="+format, a.dir); err != nil {
			return fmt.Errorf("%w %s", err, out)
		}
		var packed strings.Builder
		for _, ref := range slices.Sorted(maps.Keys(a.refs)) {
			fmt.Fprintf(&packed, "%s %s\n", a.refs[ref], ref)
		}
		if err := os.WriteFile(filepath.Join(a.dir, "packed-refs"), []byte(packed.String()), 0o600); err != nil {
			return err
		}
		if err := a.askForMissing(ctx); err != nil {
			return err
		}
		// Where the history of a shallow clone starts.
		if data, err := os.ReadFile(shallow); err == nil {
			starts := strings.Join(shallowCommit.FindAllString(string(data), -1), "\n") + "\n"
			return os.WriteFile(filepath.Join(a.dir, "shallow"), []byte(starts), 0o600)
		}
		return nil
	}
	if err := made(); err != nil {
		a.end()
		return nil, err
	}
	a.env = append(ownEnv(), "GIT_DIR="+a.dir, "GIT_OBJECT_DIRECTORY="+objects)
	return a, nil
}

// askForMissing has a's git ask url for the objects from lacks, as from's own would, when from is a partial clone: url
// may send a file as what changed from one of them. The git that asks collects no garbage either.
func (a *away) askForMissing(ctx context.Context) error {
	if out, err := git(ctx, a.from, "config", "--get-regexp", `^(remote\..*\.promisor|extensions\.partialclone)$`); err != nil || out == "" {
		return nil
	}
	for _, kv := range [][2]string{
		{"remote.kamar.url", a.url}, {"remote.kamar.promisor", "true"}, {"gc.auto", "0"}, {"maintenance.auto", "false"},
	} {
		if _, err := gitWith(ctx, a.dir, ownEnv(), "", "config", "--file", filepath.Join(a.dir, "config"), kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

func (a *away) end() { _ = os.RemoveAll(a.dir) }

// git runs git in a, with no token.
func (a *away) git(ctx context.Context, args ...string) (string, error) {
	return gitWith(ctx, a.dir, a.env, "", args...)
}

// remote runs a git that reaches a's url, and returns what it printed. It never collects garbage: the objects are of
// another repository, whose index and worktrees a knows nothing of. Nor does it ask the repositories that one borrows
// objects from for their refs, which would run git with their configuration.
func (a *away) remote(ctx context.Context, args ...string) (string, error) {
	auth, token := tokenFor(a.url, a.token)
	own := append(auth, "-c", "core.hooksPath="+os.DevNull, "-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "core.alternateRefsCommand=true")
	return remoteGit(ctx, a.dir, slices.Concat(a.env, token), append(own, args...)...)
}

// push sends commit to ref of a's url, and nothing else, with options such as a lease.
func (a *away) push(ctx context.Context, commit, ref string, options ...string) (string, error) {
	return a.remote(ctx, slices.Concat([]string{"push", "--quiet", "--no-verify", "--no-follow-tags"}, options, []string{a.url, commit + ":" + ref})...)
}

// fetch brings from a's url what args says, options and refspecs, into the repository a is of: its refs change as
// a's do.
func (a *away) fetch(ctx context.Context, options []string, refspecs ...string) error {
	out, err := a.remote(ctx, slices.Concat([]string{"fetch", "--quiet"}, options, []string{a.url}, refspecs)...)
	if err != nil {
		return fmt.Errorf("git fetch %s: %w: %s", a.url, err, strings.TrimSpace(out))
	}
	now, err := refsOf(ctx, a.dir, a.env)
	if err != nil {
		return err
	}
	var gone, moved strings.Builder
	for ref := range a.refs {
		if now[ref] == "" {
			fmt.Fprintf(&gone, "delete %s\n", ref)
		}
	}
	for ref, sha := range now {
		if a.refs[ref] != sha {
			fmt.Fprintf(&moved, "update %s %s\n", ref, sha)
		}
	}
	// Those gone go first: a branch may have the name of the folder of another that went.
	for _, changes := range []string{gone.String(), moved.String()} {
		if changes == "" {
			continue
		}
		if _, err := gitWith(ctx, a.from, append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), changes, "update-ref", "--stdin"); err != nil {
			return err
		}
	}
	a.refs = now
	// As a git fetch there would.
	_, _ = git(ctx, a.from, "gc", "--auto", "--quiet")
	return nil
}

// fetchAway fetches refspecs from url into the repository at dir, from an away of it, with token as the password when url
// asks for one.
func fetchAway(ctx context.Context, dir, url, token string, options []string, refspecs ...string) error {
	a, err := goAway(ctx, dir, url, token)
	if err != nil {
		return err
	}
	defer a.end()
	return a.fetch(ctx, options, refspecs...)
}

// refsOf are the refs of the repository at dir with the object each names, but the symbolic ones. With env nil git runs
// with kamar's environment.
func refsOf(ctx context.Context, dir string, env []string) (map[string]string, error) {
	if env == nil {
		env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	}
	out, err := gitWith(ctx, dir, env, "", "for-each-ref", "--format=%(objectname) %(refname) %(symref)")
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) == 2 {
			refs[f[1]] = f[0]
		}
	}
	return refs, nil
}

// gitWith runs git in dir with env, all of its environment, and in as its input.
func gitWith(ctx context.Context, dir string, env []string, in string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, env, strings.NewReader(in)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errOut.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// lfsPointer starts what git has of a file of Git LFS, whose content is elsewhere.
const lfsPointer = "version https://git-lfs.github.com/spec/v1"

// maxLFS is how many files of Git LFS newLFS names.
const maxLFS = 10

// newLFS are the files of Git LFS in the commits of head, of the worktree w, that neither origin nor the commits there
// ever had where they are. Only the pre-push hook of Git LFS sends their content, and kamar's push runs none, so GitHub
// would refuse the branch.
func (a *away) newLFS(ctx context.Context, w Worktree, head string, there ...string) ([]string, error) {
	had := append([]string{"--remotes=origin"}, there...)
	// A pointer takes less than 1 KiB. What a partial clone lacks came from its origin.
	out, err := a.git(ctx, slices.Concat([]string{"rev-list", "--objects", "--missing=allow-any", "--filter=blob:limit=1k", head, "--not"}, had)...)
	if err != nil {
		return nil, err
	}
	var ids strings.Builder
	paths := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if id, path, _ := strings.Cut(l, " "); path != "" {
			paths[id] = path
			ids.WriteString(id + "\n")
		}
	}
	if len(paths) == 0 {
		return nil, nil
	}
	said, err := gitWith(ctx, a.dir, a.env, ids.String(), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	var files []string
	for before, rest, ok := strings.Cut(said, "\n"+lfsPointer); ok && len(files) < maxLFS; before, rest, ok = strings.Cut(rest, "\n"+lfsPointer) {
		id, _, _ := strings.Cut(before[strings.LastIndexByte(before, '\n')+1:], " ")
		path := paths[id]
		if path == "" {
			continue
		}
		attr, err := git(ctx, w.Dir, "check-attr", "filter", "--", path)
		if err != nil {
			return nil, err
		}
		if !strings.HasSuffix(attr, ": filter: lfs") {
			continue
		}
		// One that comes back as it once was is there already. This reads no file, which a partial clone would ask for.
		was, err := a.git(ctx, slices.Concat([]string{"--literal-pathspecs", "log", "-m", "--no-renames", "--raw", "--no-abbrev", "--format="}, had, []string{"--", path})...)
		if err != nil {
			return nil, err
		}
		if !strings.Contains(was, id) {
			files = append(files, path)
		}
	}
	slices.Sort(files)
	return files, nil
}

// lfsUnknown is in what GitHub says as it refuses a branch for files of Git LFS whose content it lacks.
const lfsUnknown = "GH008"

// lfsFiles are the files of Git LFS a branch brings that url may lack, with the commit url has the branch at, if any.
// They are sure when url lacks them and would take the branch otherwise.
type lfsFiles struct {
	files []string
	tip   string
	sure  bool
}

// unsentLFS says which files of Git LFS the branch of w, at head, brings to a's url, where kamar left it at last. What
// it cannot tell is for url to say as it refuses the branch: when one of url's branches is at a commit that is not
// here, the files may have come from it.
func (a *away) unsentLFS(ctx context.Context, w Worktree, head, last string) lfsFiles {
	var there []string
	if last != "" {
		there = []string{last}
	}
	files, err := a.newLFS(ctx, w, head, there...)
	if err != nil || len(files) == 0 {
		return lfsFiles{}
	}
	// They may be there since: somebody pushed the branch, or merged main into it, or the agent did that here.
	tips, err := a.tips(ctx)
	if err != nil {
		return lfsFiles{files: files, tip: last}
	}
	u := lfsFiles{files: files, tip: tips["refs/heads/"+w.Branch]}
	all := slices.Compact(slices.Sorted(maps.Values(tips)))
	here, err := a.here(ctx, all)
	if err != nil {
		return u
	}
	if u.files, err = a.newLFS(ctx, w, head, append(there, here...)...); err != nil {
		return lfsFiles{}
	}
	// A branch that lacks what somebody pushed to url's is refused for that.
	u.sure = len(u.files) > 0 && len(here) == len(all) && (u.tip == "" || u.tip == last || a.isIn(ctx, u.tip, head))
	return u
}

// refused is why the branch of w, at head, does not go to a's url without the content of u's files, with the command
// that sends both.
func (u lfsFiles) refused(ctx context.Context, a *away, w Worktree, head string) error {
	command := []string{"git -C", shellQuote(w.Dir), "push"}
	if u.tip != "" && !a.isIn(ctx, u.tip, head) {
		command = append(command, shellQuote("--force-with-lease="+w.Branch+":"+u.tip))
	}
	command = append(command, shellQuote(a.url), shellQuote(w.Branch))
	return fmt.Errorf("git push to %s: %s brings files of Git LFS, whose content kamar does not upload: %s: push it with Git LFS, and then try again: %s",
		a.url, w.Branch, strings.Join(u.files, ", "), strings.Join(command, " "))
}

// isIn says whether head has the commit id in its history.
func (a *away) isIn(ctx context.Context, id, head string) bool {
	_, err := a.git(ctx, "merge-base", "--is-ancestor", id, head)
	return err == nil
}

// tips are the branches of a's url, with the commit each is at.
func (a *away) tips(ctx context.Context) (map[string]string, error) {
	out, err := a.remote(ctx, "ls-remote", "--heads", a.url)
	if err != nil {
		return nil, err
	}
	tips := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if id, ref, _ := strings.Cut(strings.TrimSpace(l), "\t"); strings.HasPrefix(ref, "refs/heads/") {
			tips[ref] = id
		}
	}
	return tips, nil
}

// here are the commits of ids that a has.
func (a *away) here(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// With --missing, a partial clone does not ask for those it lacks.
	out, err := gitWith(ctx, a.dir, a.env, strings.Join(ids, "\n")+"\n", "rev-list", "--no-walk", "--missing=allow-any", "--ignore-missing", "--stdin")
	return strings.Fields(out), err
}
