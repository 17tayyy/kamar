package factory

import (
	"regexp"
	"strings"
)

var linearIssue = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*-[0-9]+$`)

// BranchOf is the branch of a task: kamar/<id>, with the id of its Linear issue after it, when it has one, so that
// Linear links the pull request to the issue.
func BranchOf(id, issue string) string {
	issue = strings.TrimSpace(issue)
	if linearIssue.MatchString(issue) {
		return "kamar/" + id + "-" + strings.ToLower(issue)
	}
	return "kamar/" + id
}

// TaskOfBranch is the id of the task a branch of kamar's is of, and whether it is one.
func TaskOfBranch(branch string) (string, bool) {
	rest, ok := strings.CutPrefix(branch, "kamar/")
	if !ok {
		return "", false
	}
	id, _, _ := strings.Cut(rest, "-")
	return id, id != ""
}
