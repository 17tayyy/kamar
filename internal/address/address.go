// Package address is where kamar's app shows each thing. Everything kamar's server writes for the user to open, in a
// notification, a pull request, an issue or what a tool answers, is built here and nowhere else, so that the app and the
// server agree: ui/src/data/addresses.test.ts opens each one, and fails when the app has no place for it. What was already
// sent stays as it is, and the app still opens it: ui/src/data/addresses.ts says where.
package address

import (
	"net/url"
	"strconv"
	"strings"
)

// Of is a path of the app as an address from anywhere, at the one the user reaches kamar by; empty when kamar has none.
func Of(kamar, path string) string {
	kamar = strings.TrimRight(strings.TrimSpace(kamar), "/")
	if kamar == "" {
		return ""
	}
	return kamar + path
}

// Task is a task's work, with how it stands.
func Task(id string) string { return "/tasks/" + id }

// Pull is a pull request, by its repository's owner/name, beside all of them.
func Pull(repo string, number int) string {
	return "/tasks?pulls=all&work=" + repo + "/" + strconv.Itoa(number)
}

// Page is a page an agent published, on its own.
func Page(id string) string { return "/pages/" + id }

// Guard is a guard, open.
func Guard(id string) string { return "/guards?open=" + id }

// Proposal is something kamar proposes, for the user to decide it.
func Proposal(id string) string { return "/?work=wait:proposal:" + id }

// Yesterday is the last day of the history that is over, which the summary of the morning tells of.
func Yesterday() string { return "/tasks?day=yesterday" }

// NextRelease is what went in and is not out yet, of the project chosen in the app.
func NextRelease() string { return "/tasks?filter=to_release" }

// Notices are the settings of the notifications.
func Notices() string { return "/?settings=notices" }

// GitHub is the connection with GitHub, in the settings.
func GitHub() string { return "/?settings=connections/github" }

// Computers is where the app shows the user's computers.
func Computers() string { return "/?settings=computers" }

// Keys are the keys of a repository, by its source, in the settings of its project.
func Keys(source string) string {
	return "/?settings=projects&settings-repo=" + url.QueryEscape(source) + "#opt-keys"
}
