// Command commits fails when a commit of the branch, between where it left base and HEAD, has a subject that is not
// type(scope): description, with the description in lower case, the repository's convention; the scope and a ! after
// it are optional. Merge commits pass, and so do the two subjects kamar gives to what an agent left uncommitted. Run
// it from the repository's root; the base is origin/main unless one is given:
//
//	go run ./scripts/commits [base]
package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

const defaultBase = "origin/main"

// convention is a subject the repository takes: its description starts in lower case.
var convention = regexp.MustCompile(`^(feat|fix|docs|chore|refactor|test|perf|build|ci|style|revert)(\([^)]+\))?!?: [^A-Z\s].*$` +
	`|^Uncommitted work of the agent$|^Add remaining changes$|^Merge `)

func main() {
	base := defaultBase
	if len(os.Args) > 1 {
		base = os.Args[1]
	}
	msg, err := check(".", base)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commits:", err)
		os.Exit(1)
	}
	fmt.Println(msg)
}

// check reads the subjects of the commits of the repository at root since it left base, and says how many follow the
// convention, or fails with those that do not and how to write them.
func check(root, base string) (string, error) {
	out, err := exec.Command("git", "-C", root, "log", "--format=%h %s", base+"..HEAD").Output()
	if err != nil {
		return "", fmt.Errorf("cannot read the commits since %s (fetch it, with its history): %v", base, err)
	}
	var n int
	var bad []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		n++
		if _, subject, _ := strings.Cut(line, " "); !convention.MatchString(subject) {
			bad = append(bad, "  "+line)
		}
	}
	if len(bad) > 0 {
		return "", fmt.Errorf("%d of the %d commits since %s do not follow the convention:\n%s\n"+
			"write each subject as type(scope): description, such as \"fix(api): the pager waits for its answer\", "+
			"with a type of feat, fix, docs, chore, refactor, test, perf, build, ci, style or revert and the description in lower case; the scope is optional. "+
			"git rebase -i %s lets you reword them", len(bad), n, base, strings.Join(bad, "\n"), base)
	}
	return fmt.Sprintf("the %d commits since %s follow the convention", n, base), nil
}
