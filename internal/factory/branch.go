package factory

import (
	"crypto/sha256"
	"encoding/hex"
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

// PublicBranchOf is the branch of a task on a public repository, which names neither kamar nor the task:
// change/<token>, with the id of its Linear issue before the token, when it has one, so that Linear links the pull
// request to the issue. The token comes from the task's id, but does not show it.
func PublicBranchOf(id, issue string) string {
	issue = strings.TrimSpace(issue)
	if linearIssue.MatchString(issue) {
		return publicPrefix + strings.ToLower(issue) + "-" + branchToken(id)
	}
	return publicPrefix + branchToken(id)
}

const publicPrefix = "change/"

func branchToken(id string) string {
	sum := sha256.Sum256([]byte("branch of task " + id))
	return hex.EncodeToString(sum[:])[:10]
}

var publicBranch = regexp.MustCompile(`^change/(?:[a-z][a-z0-9]*-[0-9]+-)?[0-9a-f]{10}$`)

// PublicBranch says whether a branch may be the branch of a task on a public repository, whose task only the store
// knows, by the branch its report is on.
func PublicBranch(branch string) bool {
	return publicBranch.MatchString(branch)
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
