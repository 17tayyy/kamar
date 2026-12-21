package factory

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/wong/memory/secrets"
)

// PatchScan is what kamar found in a task's branch before pushing it: the credentials it adds, by file and line and
// never with their value, which keep it from being pushed; and, for whoever reviews its pull request, the files of CI
// it changes, the lines it adds to the files that declare dependencies, and the URLs it adds.
type PatchScan struct {
	Secrets      []string `json:",omitempty"`
	CI           []string `json:",omitempty"`
	Dependencies []string `json:",omitempty"`
	URLs         []string `json:",omitempty"`
	// Weakened is what the change takes away from its tests, which keeps kamar from merging it by itself.
	Weakened *Weakened `json:",omitempty"`
}

// Warns says the scan has something for the pull request to say.
func (s *PatchScan) Warns() bool {
	return s != nil && len(s.CI)+len(s.Dependencies)+len(s.URLs) > 0
}

// SecretInPatch refuses to push a branch that adds what looks like a credential.
type SecretInPatch struct{ Found []string }

func (e SecretInPatch) Error() string {
	return "the branch adds what looks like a secret, so kamar does not push it: " + strings.Join(e.Found, ", ") +
		"; take it out of the branch's history, or start the task again once it is gone"
}

// CheckPatch scans the branch of r's worktree as it is before kamar pushes it, as ScanBranch does, and refuses a branch
// that adds a credential in any of its commits with SecretInPatch, as one kamar cannot read with that error: kamar
// never pushes what it has not looked at. A report with no worktree folder, which has no branch kamar could push, is
// left as it is.
func CheckPatch(ctx context.Context, r *Report) error {
	if err := ScanBranch(ctx, r); err != nil {
		return fmt.Errorf("reading the branch to check it before pushing: %w", err)
	}
	if r.Scan != nil && len(r.Scan.Secrets) > 0 {
		return SecretInPatch{Found: r.Scan.Secrets}
	}
	return nil
}

// ScanBranch keeps in r.Scan what kamar finds in the branch of r's worktree, for its pull request to say: the
// credentials each of its commits adds, since a push takes every commit to the remote's history, even one a later
// commit took out, and those its whole diff adds that no commit shows, as one a merge brought in resolving a conflict,
// since git shows no diff of a merge; the files of CI, the dependencies and the URLs its whole change adds, from its
// diff over its base; and the tests it weakens. A report with no worktree folder is left as it is.
func ScanBranch(ctx context.Context, r *Report) error {
	if r.Worktree.Dir == "" {
		return nil
	}
	diff, err := r.Worktree.Patch(ctx)
	if err != nil {
		return err
	}
	commits, err := r.Worktree.CommitPatches(ctx)
	if err != nil {
		return err
	}
	scan := ScanPatch(diff)
	scan.Secrets = mergeSecrets(secretsIn(diff), commitSecrets(commits))
	// A branch whose tests kamar cannot read is still pushed: its scan only says what it weakens when it can tell.
	scan.Weakened, _ = WeakenedTests(ctx, r.Worktree.Dir, r.Worktree.Base)
	r.Scan = &scan
	return nil
}

// secretAt is a credential a diff adds: where, as file:line (kind), and what tells it from another wherever its line
// moves, its file, kind and line.
type secretAt struct{ where, key string }

// secretsIn are the credentials the added lines of a diff of no context have, by gitleaks' rules.
func secretsIn(diff string) []secretAt {
	var out []secretAt
	for _, f := range parsePatch(diff) {
		for _, found := range secrets.Scan([]byte(strings.Join(f.added, "\n"))) {
			if found.Line >= 1 && found.Line <= len(f.numbers) {
				out = append(out, secretAt{where: fmt.Sprintf("%s:%d (%s)", f.path, f.numbers[found.Line-1], found.Kind),
					key: f.path + "\x00" + found.Kind + "\x00" + strings.TrimSpace(f.added[found.Line-1])})
			}
		}
	}
	return out
}

// commitSecrets are the credentials each commit of patches, as repo.Worktree.CommitPatches gives them, adds, by file,
// line and commit.
func commitSecrets(patches string) []secretAt {
	var found []secretAt
	for _, part := range strings.Split("\n"+patches, "\n"+repo.CommitMark)[1:] {
		hash, diff, _ := strings.Cut(part, "\n")
		for _, f := range secretsIn(diff) {
			found = append(found, secretAt{where: f.where + " in commit " + strings.TrimSpace(hash), key: f.key})
		}
	}
	return found
}

// mergeSecrets are the credentials each commit adds, and those of the whole diff that none of them adds, in the same
// file, of the same kind and on the same line wherever later commits moved it, once each.
func mergeSecrets(whole, byCommit []secretAt) []string {
	var found []string
	for _, c := range byCommit {
		found = append(found, c.where)
	}
	for _, w := range whole {
		if !slices.ContainsFunc(byCommit, func(c secretAt) bool { return c.key == w.key }) {
			found = append(found, w.where)
		}
	}
	return found
}

// patchFile is what a diff adds to and removes from one file: its added lines with their line numbers in the file as
// the branch has it.
type patchFile struct {
	path    string
	added   []string
	numbers []int
	removed []string
}

// parsePatch splits a diff of no context, as repo.Worktree.Patch gives, by file. A removed file is named by the path
// it had.
func parsePatch(diff string) []*patchFile {
	var files []*patchFile
	var cur *patchFile
	var previous string
	inHunk, next := false, 0
	for _, l := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			cur, previous, inHunk = &patchFile{}, "", false
			files = append(files, cur)
		case cur == nil:
		case inHunk && strings.HasPrefix(l, "+"):
			cur.added, cur.numbers = append(cur.added, l[1:]), append(cur.numbers, next)
			next++
		case inHunk && strings.HasPrefix(l, "-"):
			cur.removed = append(cur.removed, l[1:])
		case inHunk && !strings.HasPrefix(l, "@@"):
		case strings.HasPrefix(l, "--- "):
			previous = strings.TrimPrefix(headerPath(l, "--- "), "a/")
		case l == "+++ /dev/null":
			cur.path = previous
		case strings.HasPrefix(l, "+++ "):
			cur.path = strings.TrimPrefix(headerPath(l, "+++ "), "b/")
		case strings.HasPrefix(l, "rename from "):
			cur.path = headerPath(l, "rename from ")
		case strings.HasPrefix(l, "rename to "):
			cur.path = headerPath(l, "rename to ")
		default:
			if m := hunkStart.FindStringSubmatch(l); m != nil {
				inHunk = true
				next, _ = strconv.Atoi(m[1])
			}
		}
	}
	return slices.DeleteFunc(files, func(f *patchFile) bool { return f.path == "" })
}

var hunkStart = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

// headerPath is the path a line of a diff's header names after prefix: quoted, with C escapes, when it has characters
// git quotes, and followed by a tab when it has spaces.
func headerPath(line, prefix string) string {
	rest := strings.TrimRight(strings.TrimPrefix(line, prefix), "\t")
	if strings.HasPrefix(rest, `"`) {
		if unquoted, err := strconv.Unquote(rest); err == nil {
			return unquoted
		}
		return ""
	}
	return rest
}

// maxListed is how many of each kind of thing a pull request lists, so that a large change does not bury its text.
const maxListed = 20

// ScanPatch is what a diff of no context adds that kamar looks at before pushing it: the credentials in its added
// lines, by gitleaks' rules as the brain finds them; the files of CI it adds, changes or removes; the lines it adds to
// the files that declare dependencies; and the URLs it adds that none of its removed lines had.
func ScanPatch(diff string) PatchScan {
	var s PatchScan
	// The list of secrets is not cut short: each is a reason not to push.
	for _, f := range secretsIn(diff) {
		s.Secrets = append(s.Secrets, f.where)
	}
	removedURLs := map[string]bool{}
	files := parsePatch(diff)
	for _, f := range files {
		for _, l := range f.removed {
			for _, u := range urlsIn(l) {
				removedURLs[u] = true
			}
		}
	}
	add := func(list *[]string, item string) {
		if !slices.Contains(*list, item) && len(*list) < maxListed {
			*list = append(*list, item)
		}
	}
	for _, f := range files {
		if isCI(f.path) {
			add(&s.CI, f.path)
		}
		if isManifest(f.path) {
			for _, l := range f.added {
				if l = strings.TrimSpace(l); dependencyLine(l) {
					add(&s.Dependencies, f.path+": "+clip(l, 120))
				}
			}
		}
		for _, l := range f.added {
			for _, u := range urlsIn(l) {
				if !removedURLs[u] && !placeholderURL(u) {
					add(&s.URLs, u)
				}
			}
		}
	}
	return s
}

// isCI says a path is one of the files that tell a CI service what to run, whose change runs on the next push.
func isCI(p string) bool {
	switch {
	case strings.HasPrefix(p, ".github/workflows/"), strings.HasPrefix(p, ".github/actions/"),
		strings.HasPrefix(p, ".circleci/"), strings.HasPrefix(p, ".buildkite/"), strings.HasPrefix(p, ".gitlab/ci/"),
		strings.HasPrefix(p, ".woodpecker/"):
		return true
	}
	switch p {
	case ".gitlab-ci.yml", ".travis.yml", ".drone.yml", ".woodpecker.yml", "Jenkinsfile", "azure-pipelines.yml",
		"bitbucket-pipelines.yml", "cloudbuild.yaml", "cloudbuild.yml", ".github/dependabot.yml":
		return true
	}
	return false
}

// isManifest says a path is a file that declares a project's dependencies, at any depth. Lockfiles are left out: what
// they add follows from the manifest.
func isManifest(p string) bool {
	base := path.Base(p)
	switch base {
	case "go.mod", "package.json", "pyproject.toml", "Pipfile", "setup.py", "setup.cfg", "Cargo.toml", "Gemfile",
		"composer.json", "pom.xml", "build.gradle", "build.gradle.kts", "mix.exs", "Package.swift", "deno.json":
		return true
	}
	return strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt") || strings.HasSuffix(base, ".gemspec")
}

// dependencyLine says an added line of a manifest says something, not only a bracket or a comment.
func dependencyLine(l string) bool {
	if strings.Trim(l, "{}[](),; \t") == "" {
		return false
	}
	return !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "//")
}

var urlPattern = regexp.MustCompile(`\b(?:https?|wss?|ftp)://[^\s"'<>` + "`" + `)\]}]+`)

// urlsIn are the URLs a line has, without the punctuation that ends a sentence.
func urlsIn(line string) []string {
	var out []string
	for _, u := range urlPattern.FindAllString(line, -1) {
		out = append(out, strings.TrimRight(u, ".,;:!?*"))
	}
	return out
}

// placeholderURL says a URL reaches nothing outside the computer, or no one: localhost and the names kept for
// examples.
func placeholderURL(u string) bool {
	_, rest, _ := strings.Cut(u, "://")
	host := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host = rest[:i]
	}
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = host[i+1:]
	}
	if h, _, ok := strings.Cut(host, ":"); ok && !strings.HasPrefix(host, "[") {
		host = h
	}
	host = strings.ToLower(host)
	switch host {
	case "localhost", "127.0.0.1", "0.0.0.0", "[::1]", "example.com", "example.org", "example.net":
		return true
	}
	for _, suffix := range []string{".localhost", ".example", ".test", ".invalid", ".example.com", ".example.org", ".example.net"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}
