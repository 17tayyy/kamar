// Command pluginversion fails when the branch changes something under plugin/ and plugin.json's version is not greater
// than the base's: claude plugin update compares that version, and a computer that installed the plugin from a
// marketplace keeps the old files under the same one. When marketplace.json gives the plugin a version, it has to be
// plugin.json's. Run it from the repository's root; the base is origin/main unless one is given:
//
//	go run ./scripts/pluginversion [base]
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"
)

const (
	pluginDir    = "plugin"
	manifest     = "plugin/.claude-plugin/plugin.json"
	marketplace  = ".claude-plugin/marketplace.json"
	defaultBase  = "origin/main"
	maxFilesShow = 20
)

func main() {
	base := defaultBase
	if len(os.Args) > 1 {
		base = os.Args[1]
	}
	msg, err := check(".", base)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pluginversion:", err)
		os.Exit(1)
	}
	fmt.Println(msg)
}

// check compares the working tree of the repository at root with the point where it left base, and says why it passes,
// or fails with what to do.
func check(root, base string) (string, error) {
	head, err := readManifest(root)
	if err != nil {
		return "", err
	}
	if err := checkMarketplace(root, head); err != nil {
		return "", err
	}
	fork, err := git(root, "merge-base", base, "HEAD")
	if err != nil {
		return "", fmt.Errorf("cannot find where HEAD left %s (fetch it, with its history): %w", base, err)
	}
	fork = strings.TrimSpace(fork)
	changed, err := changedFiles(root, fork)
	if err != nil {
		return "", err
	}
	if len(changed) == 0 {
		return fmt.Sprintf("plugin/ is as in %s; version %s", base, head.Version), nil
	}
	headV, err := parseVersion(head.Version)
	if err != nil {
		return "", fmt.Errorf("%s: %w", manifest, err)
	}
	old, err := git(root, "show", fork+":"+manifest)
	if err != nil {
		return fmt.Sprintf("%s is new against %s; version %s", manifest, base, head.Version), nil
	}
	var was plugin
	if err := json.Unmarshal([]byte(old), &was); err != nil {
		return "", fmt.Errorf("%s in %s: %w", manifest, base, err)
	}
	baseV, err := parseVersion(was.Version)
	if err != nil {
		return "", fmt.Errorf("%s in %s: %w", manifest, base, err)
	}
	if compare(headV, baseV) > 0 {
		return fmt.Sprintf("plugin/ changed and its version went from %s to %s", was.Version, head.Version), nil
	}
	return "", fmt.Errorf("these files under plugin/ changed against %s, but the version in %s is %s and in %s it was %s:\n%s\n"+
		"claude plugin update keeps a plugin whose version did not grow, so set \"version\": %q in %s (or a greater one)",
		base, manifest, head.Version, base, was.Version, list(changed), next(baseV, headV), manifest)
}

type plugin struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

func readManifest(root string) (plugin, error) {
	var p plugin
	data, err := os.ReadFile(path.Join(root, manifest))
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("%s: %w", manifest, err)
	}
	if p.Version == "" {
		return p, fmt.Errorf("%s has no version", manifest)
	}
	return p, nil
}

func checkMarketplace(root string, p plugin) error {
	data, err := os.ReadFile(path.Join(root, marketplace))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var m struct {
		Plugins []struct {
			Name    string `json:"name"`
			Source  any    `json:"source"`
			Version string `json:"version"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("%s: %w", marketplace, err)
	}
	for _, e := range m.Plugins {
		src, _ := e.Source.(string)
		if e.Name != p.Name && path.Clean(src) != pluginDir {
			continue
		}
		if e.Version != "" && e.Version != p.Version {
			return fmt.Errorf("%s gives the plugin %s version %s, but %s says %s: set both to the same",
				marketplace, e.Name, e.Version, manifest, p.Version)
		}
	}
	return nil
}

// changedFiles lists what differs under plugin/ between fork and the working tree, commits and uncommitted changes
// alike, and the new files git does not ignore.
func changedFiles(root, fork string) ([]string, error) {
	diff, err := git(root, "diff", "--name-only", "--no-renames", fork, "--", pluginDir)
	if err != nil {
		return nil, err
	}
	untracked, err := git(root, "ls-files", "--others", "--exclude-standard", "--", pluginDir)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var files []string
	for _, f := range strings.Fields(diff + "\n" + untracked) {
		if !seen[f] {
			seen[f] = true
			files = append(files, f)
		}
	}
	sort.Strings(files)
	return files, nil
}

func list(files []string) string {
	var b strings.Builder
	for i, f := range files {
		if i == maxFilesShow {
			fmt.Fprintf(&b, "  … and %d more\n", len(files)-i)
			break
		}
		fmt.Fprintf(&b, "  %s\n", f)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func git(root string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("git %s: %s", args[0], msg)
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}

// version is a semantic version; build metadata does not count in its order.
type version struct {
	core [3]int
	pre  []string
}

func parseVersion(s string) (version, error) {
	var v version
	rest, _, _ := strings.Cut(s, "+")
	rest, pre, hasPre := strings.Cut(rest, "-")
	parts := strings.Split(rest, ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("version %q is not MAJOR.MINOR.PATCH", s)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || (len(p) > 1 && p[0] == '0') {
			return v, fmt.Errorf("version %q is not MAJOR.MINOR.PATCH", s)
		}
		v.core[i] = n
	}
	if hasPre {
		if pre == "" {
			return v, fmt.Errorf("version %q has an empty pre-release", s)
		}
		v.pre = strings.Split(pre, ".")
	}
	return v, nil
}

func compare(a, b version) int {
	for i := range a.core {
		if a.core[i] != b.core[i] {
			return sign(a.core[i] - b.core[i])
		}
	}
	switch {
	case len(a.pre) == 0 && len(b.pre) == 0:
		return 0
	case len(a.pre) == 0:
		return 1
	case len(b.pre) == 0:
		return -1
	}
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		x, y := a.pre[i], b.pre[i]
		if x == y {
			continue
		}
		nx, ex := strconv.Atoi(x)
		ny, ey := strconv.Atoi(y)
		switch {
		case ex == nil && ey == nil:
			return sign(nx - ny)
		case ex == nil:
			return -1
		case ey == nil:
			return 1
		}
		return strings.Compare(x, y)
	}
	return sign(len(a.pre) - len(b.pre))
}

func sign(n int) int {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	}
	return 0
}

// next is the patch after the greater of the two versions.
func next(a, b version) string {
	v := a
	if compare(b, a) > 0 {
		v = b
	}
	if len(v.pre) > 0 {
		return fmt.Sprintf("%d.%d.%d", v.core[0], v.core[1], v.core[2])
	}
	return fmt.Sprintf("%d.%d.%d", v.core[0], v.core[1], v.core[2]+1)
}
