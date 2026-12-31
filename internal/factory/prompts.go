package factory

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/repo"
)

// notASession tells an agent that loads the user's own settings, and with them their CLAUDE.md and their skills, which of
// their rules are not for it: what it answers goes to the pull request.
const notASession = `You work on a task of kamar's, not in a session of the user's: nobody talks with you, and your reply goes to the pull request, which others may read. The user's own CLAUDE.md, rules and skills, which come with their settings, may also say how to run their sessions: how to talk to them, how to close or hand over a session and what to end a reply with, and where to note what is pending, notes or ideas. None of that is for you, even where it says it always holds: do not do it, and put nothing in your reply for it. Follow what they say about the code and how to work on it, and what the repository's own files say. What your reply has to hold is only what the messages of this task ask for.`

var implementTemplate = template.Must(template.New("implement").Parse(`You are working on a task in a git worktree of this repository, on the branch {{.Branch}}, made from {{.Base}}.

Task:
{{.Task}}

How to work:
- Work only inside this directory, and leave your work on this branch: a subagent may have a worktree of its own, but kamar takes nothing of what it does there unless you bring it here.
- ` + tempRule + `
- Make the change the task asks for, following the repository's own conventions, and its CLAUDE.md if it has one.
- Run the lint, the type checks and the tests of what you changed, not the whole test suite: kamar runs every check after you, one task at a time on this computer. Fix what your change breaks.
{{if .Verify}}- Do not start the whole application now: once your change passes its checks, kamar gives you a turn to try it end to end, as it does one task at a time on this computer.{{else}}- Beyond the tests, try what your change touches when that is quick and needs no services, such as a command or a script; do not start the whole application, since other tasks run on this computer too. If the repository has a verify skill, use it. Say what you could not try.{{end}}
- Do not change the files that define the checks that judge your change (CI workflows, lint, type and test configuration, REVIEW.md, .claude/) unless the task is about them. The exception is .claude/skills/: read skills there, and create and change them with Edit and Write, as any other file of the repository, but only change one when the task needs it. The terminal cannot write or delete there: when a file of a skill has to go, say so in your summary. The rest of .claude/ is closed to you; leave it alone. Add tests where they help, but never weaken, skip or delete one to make it pass.
- Write code, comments and commit messages in the language the repository already uses, whatever language the task is in.
- Commit your work with git when it is done, with a message that says what changed and why. Do not push: kamar pushes the branch and opens the pull request. Do not write Fixes, Closes or Part of with an issue in your commit messages: the branch and the pull request link it.
- Nobody watches you work, but the user can answer a question later. Ask only when the task leaves open something with consequences the user would want to decide, which the code, the task and the notes do not settle: which of two designs, how a behaviour should work, an access you lack. Then stop, and end your reply with a line that says only QUESTION FOR THE USER, followed by your question as one decision, in a JSON object of this form: ` + decisionForm + `. The question is short and clear to someone who has not seen this session; each option has a short label and, as its effect, what happens if the user picks it; recommended is the number, from 1, of the one option you would pick, whose effect also says why. Mind its limits: ` + decisionLimits + `. One decision only: never put two questions in one. Once they answer, you go on from where you are. For anything smaller, make the most reasonable choice and say so at the end. If the task cannot be done, stop and say why.

- Secrets: never ask for a secret's value in your reply, and never print, echo, log or commit one.{{if .Secrets}} These are in your environment, by name: {{.Secrets}}. Use them through the environment variable, without printing them.{{end}} If the work needs a secret you lack, such as an API key or a password, stop and end your reply with a line that says only SECRET FOR THE USER, followed by a line with its name as an environment variable (capitals, digits and underscores) and what it is for. The user stores it in kamar, which gives it to you in your environment, and you go on.

When you finish, reply with a short summary, which the user reads in kamar and in the pull request: at most five points, of one line each, saying what you changed and anything left open or decided on your own. Then one line that starts with "Shortcuts:" and says, in a few words each and separated by semicolons, the special cases you added for one particular case, the tests you changed or removed and why, and what you did not try; or "Shortcuts: none" when there is none: the user and the reviewer read it, and judge each shortcut. End it with a line that starts with "Verified:" and says what you ran to try the change beyond the checks and what you saw, or "Verified: not run" and why. No introduction, no repeating the task, no closing remarks.
`))

var fixTemplate = template.Must(template.New("fix").Parse(`Your change on {{.Branch}} needs another round.

{{.Feedback}}
Fix what needs fixing, run the lint, the type checks and the tests of what you changed, and commit. The same rules as before hold: work only inside this directory, do not push, do not touch the checks that judge your change nor weaken tests to make them pass, and ask the user as before only if you must. If you think a point is wrong, leave it and say why.

When you finish, reply with a short summary: at most three points, of one line each, saying what you changed. Then, for each point you left, a line that names it, a finding by its file:line as given above, and says why you left it: the next reviewer reads those lines beside the findings and judges each reason. Then a "Shortcuts:" line, as before, of the whole change as it stands now, those of earlier rounds that are still in it included, and end with a "Verified:" line, as before. No introduction and no closing remarks.
`))

var minorTemplate = template.Must(template.New("minor").Parse(`A reviewer read your change on {{.Branch}} and approved it, with these minor findings:
{{.Findings}}
Fix each one now, or leave it when you have a good reason: the reviewer reads what you change, and what it still finds comes back to you. Run the lint, the type checks and the tests of what you changed, and commit. The same rules as before hold: work only inside this directory, do not push, do not touch the checks that judge your change nor weaken tests to make them pass, and ask the user as before only if you must.

When you finish, reply with a short summary: at most three points, of one line each, saying what you changed. Then, for each finding you left, a line that starts with "{{.Marker}}", in these words whatever language you write in, and says the finding, by its file:line as given above and in a few words, and why you left it; the next reviewer judges each reason, and the user reads those lines in the pull request. Then a "Shortcuts:" line, as before, of the whole change as it stands now, those of earlier rounds that are still in it included, and end with a "Verified:" line, as before. No introduction and no closing remarks.
`))

var replyTemplate = template.Must(template.New("reply").Parse(`{{if .Cut}}Your last run was cut short before it finished: the kamar running it stopped. Whatever you had changed is still in this worktree; check where you were with git status and git log before going on.

{{end}}{{if .Answered}}The user answered your question:{{else}}The user read how the task went, and tells you how to go on:{{end}}

{{.Reply}}

Go on with the task from where you are, on {{.Branch}}. The same rules as before hold: work only inside this directory, commit, do not push, do not touch the checks that judge it nor weaken tests to make them pass, and ask the user again only if you must.

When you finish, reply with a short summary: at most five points, of one line each, saying what you changed and anything left open or decided on your own. Then, for each finding of a reviewer you were given and left, a line that names it by its file:line as given, and says why you left it: the next reviewer reads those lines beside the findings and judges each reason. Then a "Shortcuts:" line, as before, of the whole change as it stands now, those of earlier rounds that are still in it included, and end with a "Verified:" line, as before. No introduction and no closing remarks.
`))

// verifiedOf is what an agent says it ran to try its change and what it saw, from the line of its summary that starts
// with "Verified:", or nothing when it has none.
func verifiedOf(reply string) string {
	lines := strings.Split(reply, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(lines[i]), "-*•> "))
		line = strings.TrimLeft(line, "*_")
		if len(line) >= 9 && strings.EqualFold(line[:9], "verified:") {
			return strings.TrimSpace(strings.Trim(line[9:], " *_"))
		}
		if len(line) >= 10 && strings.EqualFold(line[:10], "verificado") {
			if _, rest, ok := strings.Cut(line, ":"); ok {
				return strings.TrimSpace(strings.Trim(rest, " *_"))
			}
		}
	}
	return ""
}

// shortcutsOf is what an agent says it took as shortcuts, from the line of its summary that starts with "Shortcuts:",
// or "Atajos:" in Spanish, or from the list below it when that line says nothing else: the special cases it added for
// one particular case, the tests it changed or removed and why, and what it did not try. It is "none" when the agent
// says it took none, and nothing when it has no such line.
func shortcutsOf(reply string) string {
	lines := strings.Split(reply, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if said, ok := shortcutsLine(lines[i]); ok {
			if said == "" {
				items, _ := listAfter(lines, i+1)
				said = strings.Join(items, "; ")
			}
			return said
		}
	}
	return ""
}

// shortcutsLine says whether a line of an agent's summary is the one that starts with "Shortcuts:" or "Atajos:", and
// what it says after it.
func shortcutsLine(line string) (string, bool) {
	line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "-*•> "))
	line = strings.TrimLeft(line, "*_")
	for _, marker := range []string{"shortcuts:", "atajos:"} {
		if len(line) >= len(marker) && strings.EqualFold(line[:len(marker)], marker) {
			return strings.TrimSpace(strings.Trim(line[len(marker):], " *_")), true
		}
	}
	return "", false
}

var listItem = regexp.MustCompile(`^(?:[-*•]|[0-9]+[.)])\s+(.+)$`)

// listAfter are the items of the list that starts at line from of lines, past blank lines before it, and the line
// after the list; a "Verified:" line ends it.
func listAfter(lines []string, from int) (items []string, end int) {
	end = from
	for i := from; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" && len(items) == 0 {
			continue
		}
		m := listItem.FindStringSubmatch(line)
		if m == nil || verifiedOf(line) != "" {
			break
		}
		items, end = append(items, strings.TrimSpace(strings.Trim(m[1], " *_;"))), i+1
	}
	return items, end
}

// noShortcuts says whether what an agent says of its shortcuts is that it took none.
func noShortcuts(said string) bool {
	switch strings.ToLower(strings.TrimRight(strings.TrimSpace(said), ".")) {
	case "", "none", "no", "nothing", "ninguno", "ninguna", "nada":
		return true
	}
	return false
}

// askMarker is the line with which an agent ends its reply to ask the user something before it goes on.
const askMarker = "QUESTION FOR THE USER"

// asked splits an agent's reply at the line that asks the user something: what it says before, and its question,
// empty when it asks nothing.
func asked(reply string) (says, question string) {
	lines := strings.Split(reply, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.ToUpper(strings.Trim(lines[i], " \t*#_`>:"))
		rest, ok := strings.CutPrefix(line, askMarker)
		if !ok {
			continue
		}
		q := strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
		if rest = strings.Trim(rest, " \t*_`:"); rest != "" {
			first := strings.Trim(lines[i], " \t*#_`>")
			q = strings.TrimSpace(strings.Trim(first[len(askMarker):], " \t*_`:") + "\n" + q)
		}
		if q == "" {
			return reply, ""
		}
		return strings.TrimSpace(strings.Join(lines[:i], "\n")), q
	}
	return reply, ""
}

// secretMarker is the line with which an agent ends its reply to ask the user for a secret it lacks, followed by its
// name and what it is for.
const secretMarker = "SECRET FOR THE USER"

var secretName = regexp.MustCompile(`[A-Z][A-Z0-9_]{1,63}`)

// secretAsked splits an agent's reply at the line that asks for a secret: what it says before, and the secret's name
// and what it is for, empty when it asks for none.
func secretAsked(reply string) (says, name, why string) {
	lines := strings.Split(reply, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.Trim(lines[i], " \t*#_`>:")
		rest, ok := strings.CutPrefix(strings.ToUpper(line), secretMarker)
		if !ok {
			continue
		}
		after := strings.TrimSpace(strings.Trim(line[len(line)-len(rest):], " \t*_`:") + "\n" + strings.Join(lines[i+1:], "\n"))
		name = secretName.FindString(after)
		if name == "" {
			return reply, "", ""
		}
		why = strings.TrimSpace(strings.Trim(strings.Replace(after, name, "", 1), " \t*_`:—-–\n"))
		return strings.TrimSpace(strings.Join(lines[:i], "\n")), name, why
	}
	return reply, "", ""
}

// notFixedMarker starts each line with which an agent says a minor finding it chose not to fix, and why.
const notFixedMarker = "Not fixed:"

// notFixedOf are the minor findings an agent says it chose not to fix, each with why, from the lines of its reply that
// start with notFixedMarker.
func notFixedOf(reply string) []string {
	var left []string
	for _, line := range strings.Split(reply, "\n") {
		if what := notFixedLine(line); what != "" {
			left = append(left, what)
		}
	}
	return left
}

func notFixedLine(line string) string {
	line = strings.TrimLeft(strings.TrimSpace(line), "-*•> _")
	if len(line) < len(notFixedMarker) || !strings.EqualFold(line[:len(notFixedMarker)], notFixedMarker) {
		return ""
	}
	return strings.TrimSpace(strings.Trim(line[len(notFixedMarker):], " *_"))
}

// shortcutsReminder has an agent that goes on after a round that declared shortcuts say them again, as they stand in
// the whole change, for the pull request to show only its last "Shortcuts:" line.
func shortcutsReminder(said string) string {
	return "\nIn an earlier round you declared these shortcuts: " + said + "\nYour \"Shortcuts:\" line says again those that " +
		"are still in the change, beside any new one, and leaves out only those you undid: only your last one reaches the pull request.\n"
}

// minorsReminder has an agent that goes on after its rounds at the minor findings say again which of them it still
// leaves, for the pull request to list only those.
func minorsReminder(findings []Finding) string {
	return "\nA reviewer's minor findings came back to you before, for you to fix each or say why not:\n" + listFindings(findings) +
		"In your summary, give again a line that starts with \"" + notFixedMarker + "\" for each of them you still leave, with why, " +
		"even if you said so before, and none for those that are fixed: only those lines reach the pull request.\n"
}

func minorPrompt(w repo.Worktree, findings string) (string, error) {
	return execute(minorTemplate, map[string]string{"Branch": w.Branch, "Findings": findings, "Marker": notFixedMarker})
}

func replyPrompt(w repo.Worktree, reply string, answered, cut bool) (string, error) {
	if isBack(reply) {
		return execute(computerBackTemplate, map[string]any{"Branch": w.Branch, "Reply": strings.TrimSpace(reply)})
	}
	return execute(replyTemplate, map[string]any{"Branch": w.Branch, "Reply": strings.TrimSpace(reply), "Answered": answered, "Cut": cut})
}

// ComputerBack starts what kamar, not the user, tells a task to go on with once the computer running it, which stopped
// answering mid-run, answers again; the store's reply is this.
const ComputerBack = "Kamar: the computer running you stopped answering before your last run finished"

// PausedBack starts what kamar tells a task to go on with once the user resumed the computer running it, whose pause
// stopped it; the store's reply starts with this.
const PausedBack = "Kamar: the user paused the computer running you before your last run finished"

// isBack says whether reply is kamar's, having a task go on where its computer, or the pause of it, cut it.
func isBack(reply string) bool {
	return strings.HasPrefix(reply, ComputerBack) || strings.HasPrefix(reply, PausedBack)
}

// unfinishedBefore is how kamar tells a task's agent again, as it goes on after its computer stopped or on another computer,
// what it was to go on with and had not finished.
const unfinishedBefore = "What you were told before, which you had not finished:"

var computerBackTemplate = template.Must(template.New("computer-back").Parse(`{{.Reply}}

Whatever you had changed is still in this worktree, on {{.Branch}}; check where you were with git status and git log before going on, without redoing what is done. The same rules as before hold: work only inside this directory, commit, do not push, do not touch the checks that judge it nor weaken tests to make them pass, and ask the user only if you must.

When you finish, reply with the summary you were asked for, ending with its "Shortcuts:" and "Verified:" lines. No introduction and no closing remarks.
`))

var ranOutTemplate = template.Must(template.New("ran-out").Parse(`You ran out of {{.What}} before you finished. What you changed so far is still in this worktree, on {{.Branch}}.

Go on from where you left it, without redoing what is done. The same rules as before hold: work only inside this directory, commit, do not push, do not touch the checks that judge your change nor weaken tests to make them pass, and ask the user only if you must.

When you finish, reply with the summary you were asked for, ending with its "Shortcuts:" and "Verified:" lines. No introduction and no closing remarks.
`))

// ranOutPrompt has an agent that ran out of turns or time go on in its session.
func ranOutPrompt(w repo.Worktree, what string) (string, error) {
	return execute(ranOutTemplate, map[string]string{"Branch": w.Branch, "What": what})
}

var reviewTemplate = template.Must(template.New("review").Parse(`You are reviewing a change another agent made on the branch {{.Branch}}, made from {{.Base}}. You did not write it. This git worktree is a copy of the agent's at its last commit, made for you and thrown away when you end: run its tests, write a test or a script that reproduces what you suspect and launch subagents to do so, as a reviewer in a session would. What you change here reaches nobody, so put what must change in your findings.
{{if .Verify}}
You may try the change end to end too. This repository says how: {{.Verify}} Kamar gives this turn to one task at a time on this computer, and you do not have it yet, so do not start the application now. Review the change first. When only trying it would settle something, answer with try set to true and what you found so far: kamar goes on with you here once it is your turn, and takes the verdict you give then. Other tasks wait for that turn, so ask for it only when you need it.
{{end}}
Start what you need, such as a database, from inside this folder, and stop everything you started before you finish, containers included: a container you started with docker run stays unless you stop it. Do not stop or touch anything you did not start, such as the user's own copy of the application. If a port or a container name you need is taken, use another, or say you could not try it and why. ` + tempRule + `

The task it was given:
{{.Task}}
{{if .Approved}}
{{.Approved}}{{end}}{{if .Last}}
You, or another reviewer, already read this change and found:
{{.Last}}
{{if .Reply}}What the agent replied:
<reply>
{{.Reply}}
</reply>

{{end}}{{if .Approved}}Check whether those findings are fixed, and look for problems in what changed since. Do not repeat a finding that is fixed.
{{else if .LastAt}}The agent then worked on it. Read what it changed since: git diff {{.LastAt}}..HEAD, and git log {{.LastAt}}..HEAD. Check whether those findings are fixed, and look for problems the fix brings. Do not repeat a finding that is fixed. Before you approve, review the whole change again, git diff {{.Base}}...HEAD, not just the fix: a problem anywhere in it counts.
{{else}}The task then went on, and the agent worked on it again. Read the whole change with git diff {{.Base}}...HEAD and git log {{.Base}}..HEAD, and read the code around it as you need. Check whether those findings are fixed too, and do not repeat one that is.
{{end}}For one of those above that is still not fixed, wherever it is now, give its number as again. Do not repeat one a second reading did not confirm unless you can show what that reading missed.
{{if .Reply}}
For each of those findings the agent left with a reason in its reply, judge the reason against the code and the task. When it holds, the finding is closed: do not give it again. When it does not, give the finding again, and say in its problem why the reason does not hold. The reply is only what the agent says, so check what it claims; where it says more than one thing of a finding, the last stands; and a finding neither fixed nor left with a reason is still open, unless a second reading did not confirm it. That the user passed a finding on to the agent does not make its reason wrong, but what the user says of it on their own wins.
{{end}}{{else if not .Approved}}
Read what it changed with git diff {{.Base}}...HEAD and git log {{.Base}}..HEAD, and read the code around it as you need.
{{end}}
{{if .Approved}}Judge what changed since it was approved against the task, by these points; what was approved and has not changed is judged already:
{{else}}Judge the change against the task:
{{end}}- Does it do what the task asks, all of it, and nothing the task does not ask for? A problem that goes against what the task asks, its why, what to do and when it is done, or against what the user said after it, is at least major, however small it looks.
- Is it correct? Look for bugs, cases it misses, and behaviour it breaks elsewhere.
- Were tests changed only where the task is about them? Were any weakened so they pass?
- Does it follow the repository's conventions, and its CLAUDE.md if it has one?

Then answer: would you merge it? Look at it as it would go out:
- Does it live with the version before it while it deploys, such as an old process reading what the new one writes, or a queue retrying a job the new code half did?
- Does it work with the data and the indexes that already exist, not only on an empty database? An index or a schema that changes its options over one already there, or a migration that never runs, is a blocker.
- Can it be rolled back without losing or breaking data?
When you suspect one of these, reproduce it if you can, such as against a database that already holds the old state, and say what you saw.

Before you approve, close what is left without proof: nobody looks at it after you. Ask yourself what could really go wrong once this is merged, and take each thing the agent declares as not tried, as a limit, as left open or as decided on its own, each point it could not show and what you see yourself. With each, do one of these four:
- Check it yourself, here: run it, write a test for it or try it. What can be checked here is checked here, even when it takes work. Say in the summary, in one more sentence, what you checked and what you saw.
- Have it fixed, or tried by the agent: it is a finding, by the rules below.
- Accept it, in accepted, when it is fine as it is. That reaches nobody, so something that matters and is wrong is a finding instead.
- Set it aside for after deploying, in after_deploy, only when it truly needs production, a real account or the change already deployed. A person does it then, so say what to do and what must be seen.
Leave both empty when there is nothing: do not make any up. They never take the place of a finding, and neither sends the change back.

The checks (build, lint, tests) already passed: run them again only to try something they do not cover. What was already wrong before this change is not part of this review.

Report only real problems, each with its file and line, what is wrong and what would fix it. A blocker or major finding is something that must change before this merges; a minor one is worth fixing, and the agent gets one round to fix it or say why not. No findings is a fine answer: do not make up problems to have something to say.

How to write it: the summary in one or two sentences on the change as a whole. At most six findings, the ones that matter most first, folding together those that share a cause; each problem in one or two sentences that say what is wrong and what it breaks, and each fix in one sentence. Plain words, no introductions. Give your verdict as the structured answer.
`))

// sentence is what a repository says of how to try a change, trimmed and ending with a full stop.
func sentence(verify string) string {
	verify = strings.TrimSpace(verify)
	if verify != "" && !strings.HasSuffix(verify, ".") {
		verify += "."
	}
	return verify
}

func implementPrompt(w repo.Worktree, task, notes, verify string, secrets []string) (string, error) {
	p, err := execute(implementTemplate, map[string]string{"Branch": w.Branch, "Base": w.Base, "Task": strings.TrimSpace(task),
		"Secrets": strings.Join(secrets, ", "), "Verify": sentence(verify)})
	if err != nil || notes == "" {
		return p, err
	}
	return p + "\n" + strings.TrimSpace(notes) + "\n", nil
}

func fixPrompt(w repo.Worktree, feedback string) (string, error) {
	return execute(fixTemplate, map[string]string{"Branch": w.Branch, "Feedback": feedback})
}

// reviewTurnPrompt is what a reviewer that asked to try the change is told once it has the turn.
func reviewTurnPrompt(verify string) string {
	return "It is your turn to try the change end to end, in the same copy as before. This repository says how: " + sentence(verify) +
		" Other tasks wait for the turn: be quick, start only what the change needs, and stop everything you started before you " +
		"finish, containers included. The same rules as before hold. Then give your verdict, whole and with try left out: it takes the place of your " +
		"last answer, so give again all of it that stands, its findings, what you accept and what you set aside, and say in the summary what you tried and saw.\n"
}

// reviewPrompt has a reviewer read a change, or, after last, what changed since lastAt, with reply, what the agent
// said of last's findings. With no lastAt, last is of a run before the task went on, or read only what changed since an
// approval the round no longer goes on from: the reviewer reads what changed since the change was approved, with since, or
// else the whole change again, and hears of last only for the agent's reply to it.
func reviewPrompt(w repo.Worktree, task, verify string, last *Review, lastAt, reply string, since *approved) (string, error) {
	data := map[string]string{"Branch": w.Branch, "Base": w.Base, "Task": strings.TrimSpace(task), "Verify": sentence(verify)}
	if since != nil && lastAt == "" {
		data["Approved"] = since.read(w)
	}
	if last != nil && (lastAt != "" || reply != "" || since != nil && len(last.Findings) > 0) {
		data["Last"], data["LastAt"] = numberFindings(last.Findings), lastAt
		data["Reply"] = reply
	}
	return execute(reviewTemplate, data)
}

// replied is the last review of rounds, with those of its findings the agent heard, and what it said since it heard them,
// without the lines its next reviewer gets on their own; nil when there is none or the agent heard of none. What it said
// may be in a round before the last, when the checks or its maps sent it back again before the review, or when it was
// cut. A review that did not finish, which has no verdict, does not count, nor does one of work that a new agent n, which
// started without it, does not have.
func replied(rounds []Round, n *NewAgent) (last *Review, reply string) {
	last, from := lastRead(rounds, n)
	if last == nil || len(last.Findings) == 0 {
		return nil, ""
	}
	fresh := n != nil && from <= n.After
	if fresh {
		// What the agents before it heard and said since is not what the new one did.
		from = n.After
	}
	if fresh || from < len(rounds) && rounds[from].Told != "" {
		// The next round started with what the user said, or with a new agent, not with the findings.
		since := len(rounds)
		var known []Finding
		var numbers []int
		for k, f := range last.Findings {
			for i := from; i < len(rounds); i++ {
				if heard(rounds, i, n, f) {
					known, numbers, since = append(known, f), append(numbers, k+1), min(since, i)
					break
				}
			}
		}
		if len(known) == 0 {
			return nil, ""
		}
		v := *last
		v.Findings, v.numbers = known, numbers
		last, from = &v, since
	}
	return last, spoken(rounds[from:])
}

// lastRead is the last review of rounds with a verdict of work the agent has, and the index of the round after it; nil
// and the first round of that work when there is none.
func lastRead(rounds []Round, n *NewAgent) (last *Review, from int) {
	first := 0
	if n != nil && (n.Has == keptNothing || n.Has == keptHere) {
		first = n.After
	}
	for from = len(rounds); from > first; from-- {
		if v := rounds[from-1].Review; v != nil && v.verdict() {
			return v, from
		}
	}
	return nil, from
}

// declared is what the agent said as it finished since a reviewer last read its change, or since it started, whether or
// not it had findings to answer.
func declared(rounds []Round, n *NewAgent) string {
	_, from := lastRead(rounds, n)
	return spoken(rounds[from:])
}

// spoken is what the agent said in rounds, without the lines its reviewer gets on their own.
func spoken(rounds []Round) string {
	var said []string
	for _, rd := range rounds {
		if rd.Agent.IsError {
			continue
		}
		if text := withoutShortcuts(withoutVerified(rd.Agent.Text)); text != "" {
			said = append(said, text)
		}
		if rd.Trial == nil || rd.Trial.IsError {
			continue
		}
		// The round keeps nothing else of what it says as it tries the change, its shortcuts neither.
		text, _ := proofsOf(rd.Trial.Text)
		text, _ = workOf(text)
		if text = withoutVerified(text); text != "" {
			said = append(said, text)
		}
	}
	return strings.Join(said, "\n\n")
}

// heard says whether the agent of round i was told of finding f, of a review before it: by the user, who passed it on, in
// that round or, when it is the first of a new agent n, which is told all the user said, in one before; or by kamar,
// which tells it again the minor findings that went back to it. Those are known by where they are, as a reviewer that
// finds one again may say it otherwise, or, with no line, by what they say.
func heard(rounds []Round, i int, n *NewAgent, f Finding) bool {
	told := []string{rounds[i].Told}
	if n != nil && i == n.After {
		told = append(told, toldBefore(rounds[:i])...)
	}
	text := strings.TrimSpace(listFindings([]Finding{f}))
	return slices.ContainsFunc(told, func(said string) bool { return strings.Contains(said, text) }) ||
		slices.ContainsFunc(minorFindings(rounds[:i]), func(m Finding) bool {
			return m.File == f.File && m.Line == f.Line && (f.Line > 0 || m.Problem == f.Problem)
		})
}

// gateFeedback tells the agent which gates failed and the end of what they printed.
func gateFeedback(outcomes []gates.Outcome) string {
	var b strings.Builder
	b.WriteString("These checks failed after your change:\n")
	for _, o := range outcomes {
		if o.OK {
			continue
		}
		how := fmt.Sprintf("exit %d", o.ExitCode)
		if o.TimedOut {
			how = "it took too long"
		} else if o.OutOfMemory {
			how = "it went over the memory limit of the task's processes, and the kernel killed it"
		}
		fmt.Fprintf(&b, "\n- %s (`%s`), %s:\n", o.Gate.Name, o.Gate.Command, how)
		if out := lastLines(o.Output, 40); out != "" {
			b.WriteString("```\n" + out + "\n```\n")
		}
	}
	return b.String()
}

// reviewFeedback tells the agent what the reviewer found that must change, and what would be nice.
func reviewFeedback(v Review) string {
	return "A reviewer who read your change found these problems:\n" + listFindings(v.Open())
}

func listFindings(fs []Finding) string {
	return findingLines(fs, "Found as %s; a second reading of the code did not confirm it: %s")
}

// numberFindings lists findings as listFindings does, each with its number, for an answer to name it by.
func numberFindings(fs []Finding) string {
	var b strings.Builder
	for i := range fs {
		fmt.Fprintf(&b, "%d. %s", i+1, strings.TrimPrefix(listFindings(fs[i:i+1]), "- "))
	}
	if len(fs) == 0 {
		return listFindings(nil)
	}
	return b.String()
}

// findingLines are findings, one a line, and unconfirmed is how it says the severity one had and why a second reading
// did not confirm it.
func findingLines(fs []Finding, unconfirmed string) string {
	var b strings.Builder
	for _, f := range fs {
		where := f.File
		if f.Line > 0 {
			where = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		fmt.Fprintf(&b, "- [%s] %s: %s", f.Severity, where, f.Problem)
		if f.Fix != "" {
			b.WriteString(" Fix: " + f.Fix)
		}
		if f.Unconfirmed != "" {
			fmt.Fprintf(&b, " ("+unconfirmed+")", f.Was, f.Unconfirmed)
		}
		b.WriteString("\n")
	}
	if len(fs) == 0 {
		b.WriteString("- nothing\n")
	}
	return b.String()
}

func execute(t *template.Template, data any) (string, error) {
	var b strings.Builder
	err := t.Execute(&b, data)
	return b.String(), err
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
