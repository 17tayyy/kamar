// Package neutral finds in kamar's tree the names of the environment its owner works in, which names.txt lists with
// what to write instead, and what a fixture recorded from a real Claude Code brings of the user who recorded it. Its
// tests run both over the repository, so go test ./... fails on either.
package neutral

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// List is the file of the rules, from the repository's root.
const List = "scripts/neutral/names.txt"

// own are the files that name what the rules catch to say what they catch, which the rules do not read.
var own = map[string]bool{List: true, "scripts/neutral/neutral_test.go": true}

// Rule is a name the tree must not carry, and what to write instead.
type Rule struct {
	Pattern *regexp.Regexp
	Instead string
}

// Rules are the rules of a list, and the matches it lets through.
type Rules struct {
	Rules []Rule
	Allow []*regexp.Regexp
}

// Parse reads a list: a rule a line, as a regular expression, " => " and what to write instead; "allow <regexp>" for a
// match to let through; # for a comment.
func Parse(data []byte) (Rules, error) {
	var rs Rules
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if a, ok := strings.CutPrefix(line, "allow "); ok {
			re, err := regexp.Compile("^(?:" + strings.TrimSpace(a) + ")$")
			if err != nil {
				return Rules{}, fmt.Errorf("line %d: %v", n, err)
			}
			rs.Allow = append(rs.Allow, re)
			continue
		}
		p, instead, ok := strings.Cut(line, " => ")
		if !ok || strings.TrimSpace(instead) == "" {
			return Rules{}, fmt.Errorf("line %d: write a rule as <regexp> => <what to write instead>", n)
		}
		re, err := regexp.Compile(strings.TrimSpace(p))
		if err != nil {
			return Rules{}, fmt.Errorf("line %d: %v", n, err)
		}
		rs.Rules = append(rs.Rules, Rule{Pattern: re, Instead: strings.TrimSpace(instead)})
	}
	return rs, sc.Err()
}

// Finding is a name found in a file, at a line, with what to write instead.
type Finding struct {
	File    string
	Line    int
	Found   string
	Instead string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: %q names the owner's environment; write %s instead", f.File, f.Line, f.Found, f.Instead)
}

// Scan finds the rules' names in data, the file name of the tree.
func (rs Rules) Scan(name string, data []byte) []Finding {
	var out []Finding
	for i, line := range strings.Split(string(data), "\n") {
		for _, r := range rs.Rules {
			for _, m := range r.Pattern.FindAllString(line, -1) {
				if !rs.allowed(m) {
					out = append(out, Finding{File: name, Line: i + 1, Found: m, Instead: r.Instead})
				}
			}
		}
	}
	return out
}

func (rs Rules) allowed(match string) bool {
	for _, a := range rs.Allow {
		if a.MatchString(match) {
			return true
		}
	}
	return false
}

// Files are the files of the repository at root that git keeps or would add, from the root, without the rules' own. It reads
// the folder of each, so that go test runs again when one of them gains a file.
func Files(root string) ([]string, error) {
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %v", err)
	}
	seen := map[string]bool{}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f == "" || own[f] || seen[f] {
			continue
		}
		seen[f] = true
		files = append(files, f)
	}
	sort.Strings(files)
	dirs := map[string]bool{}
	for _, f := range files {
		if d := path.Dir(f); !dirs[d] {
			dirs[d] = true
			_, _ = os.ReadDir(filepath.Join(root, filepath.FromSlash(d)))
		}
	}
	return files, nil
}

// Text is what file holds when it is text, and false when it is gone or binary.
func Text(root, file string) ([]byte, bool) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
	if err != nil || bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
		return nil, false
	}
	return data, true
}

// initKeys are what the system init line of a fixture keeps of the one Claude Code writes: the rest, such as
// mcp_servers with servers, plugins, slash_commands, agents, skills or apiKeySource, describes the user who recorded it.
var initKeys = map[string]bool{"type": true, "subtype": true, "cwd": true, "session_id": true, "tools": true, "model": true,
	"permissionMode": true, "claude_code_version": true, "uuid": true, "mcp_servers": true}

// FixtureProblems are what a fixture of Claude Code's stream-json lines, the file name, brings of the user who recorded
// it: an init line with more than initKeys or with MCP servers, a working folder outside /home/user, the plan's rate
// limits, or the signatures of its thinking. A file whose lines are not such JSON has none.
func FixtureProblems(name string, data []byte) []string {
	var out []string
	for i, line := range bytes.Split(data, []byte("\n")) {
		var v map[string]any
		if len(bytes.TrimSpace(line)) == 0 || json.Unmarshal(line, &v) != nil {
			continue
		}
		at := fmt.Sprintf("%s:%d: ", name, i+1)
		switch v["type"] {
		case "rate_limit_event":
			out = append(out, at+"a rate_limit_event tells the recording user's plan; drop the line")
		case "system":
			if v["subtype"] != "init" {
				break
			}
			var extra []string
			for k := range v {
				if !initKeys[k] {
					extra = append(extra, k)
				}
			}
			if len(extra) > 0 {
				sort.Strings(extra)
				out = append(out, at+"the init line keeps "+strings.Join(extra, ", ")+" of the recording user; drop them")
			}
			if m, ok := v["mcp_servers"].([]any); ok && len(m) > 0 {
				out = append(out, at+"the init line names the recording user's MCP servers; make mcp_servers []")
			}
		}
		walk(v, func(k string, s string) {
			switch {
			case k == "cwd" && s != "/home/user" && !strings.HasPrefix(s, "/home/user/"):
				out = append(out, at+fmt.Sprintf("the working folder %q is the recording user's; write /home/user/project", s))
			case k == "signature" && len(s) > 16:
				out = append(out, at+"a thinking signature is kept; make it \"\"")
			}
		})
	}
	return out
}

// walk calls f with each string of v under a key, however deep.
func walk(v any, f func(key, s string)) {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			if s, ok := x.(string); ok {
				f(k, s)
			} else {
				walk(x, f)
			}
		}
	case []any:
		for _, x := range v {
			walk(x, f)
		}
	}
}
