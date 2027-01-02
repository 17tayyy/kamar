package mcp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	wongmemory "github.com/17tayyy/wong/memory"

	"github.com/17tayyy/kamar/internal/agent"
	"github.com/17tayyy/kamar/internal/config"
	"github.com/17tayyy/kamar/internal/factory"
	"github.com/17tayyy/kamar/internal/gates"
	"github.com/17tayyy/kamar/internal/github"
	"github.com/17tayyy/kamar/internal/intake"
	"github.com/17tayyy/kamar/internal/memory"
	"github.com/17tayyy/kamar/internal/metrics"
	"github.com/17tayyy/kamar/internal/plan"
	"github.com/17tayyy/kamar/internal/queue"
	"github.com/17tayyy/kamar/internal/reason"
	"github.com/17tayyy/kamar/internal/repo"
	"github.com/17tayyy/kamar/internal/secretproxy"
	"github.com/17tayyy/kamar/internal/store"
	"github.com/17tayyy/kamar/internal/strange"
	"github.com/17tayyy/kamar/internal/upgrade"
	"github.com/17tayyy/kamar/internal/watch"
)

type tool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations"`
	scoped      bool
	// sessioned tools take the agent's own session's id in session, ahead of the one the connection has.
	sessioned bool
	run       func(ctx context.Context, s *Server, args json.RawMessage) (any, error)
}

func object(required []string, props map[string]any) map[string]any {
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func integer(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func enum(desc string, values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values, "description": desc}
}

func list(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

func boolean(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

var (
	readOnly = map[string]any{"readOnlyHint": true, "openWorldHint": false}
	writes   = map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false}
	stops    = map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": false}
	pushes   = map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": true}
	// answers may have an agent go on, open a pull request or cancel the task, as the option the user picks says.
	answers = map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": true}

	idempotent = map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
)

const (
	repoArg  = "A repository: owner/name, its name alone, or its source as kamar.yaml lists it."
	taskArg  = "The task's id, or the start of it."
	limitArg = "How many to list at most."
	projArg  = "Only the work of this project, one of the names the status lists for the repositories."

	followedArg = "Only the tasks this session queued or follows."
	sessionArg  = "This session's own id, when the agent knows one; without it, kamar knows the session by the one this " +
		"connection has, such as Claude Code's CLAUDE_CODE_SESSION_ID."

	startArg = "How it starts from the backlog: manual, when the user starts it, as by default; or auto, on its own once " +
		"the factory works alone, the tasks it goes after are in and there is room for it."
	afterArg = "The tasks it goes after, by their ids or the start of them: it starts once each is done with its pull " +
		"request merged, or done with none to open."
)

var followProps = map[string]any{
	"task":    str(taskArg),
	"issue":   str("An issue: its Linear identifier, such as ENG-123, or a GitHub issue as owner/name#123."),
	"repo":    str(repoArg + " It must be one of kamar's repositories."),
	"project": str("One of kamar's projects, as the status names them."),
	"all":     boolean("Every task of kamar's."),
}

var tools = []tool{
	{
		Name:  "status",
		Title: "What is going on",
		Description: "Start here. What kamar is doing now and what needs the user: the tasks running and queued, those " +
			"that ended in the last day and how, the tasks that no longer agree with their issue, for the user to settle " +
			"(drifted_from_issue: one still to finish whose issue is closed, or an open issue whose task merged its pull " +
			"request, found in the 30 days after the merge and kept until it is settled; kamar changes neither on its own), the pull requests waiting for a merge, the latest release of each " +
			"repository and who holds the next one while preparing it (each pull request of one of kamar's tasks says in automerge " +
			"whether kamar merges it by itself, and what it misses), how much of the Claude plan is used, when each " +
			"repository was last read from GitHub. A task that runs says in overlaps the other tasks at work and the open pull " +
			"requests that touch its files. The pull requests of tasks that conflict with their base, or that it breaks, catch up " +
			"with it one at a time: waits_turn, and waiting_turn of all of them, say behind which one each waits, with the " +
			"computer its task goes on on when it is off, which leaves it after the others, and nothing of it waits for the user. What kamar keeps in the user's brain never waits for them while " +
			"review_notes is on, and is not here; with it off, its proposals are, with what the librarian did in the last week. " +
			"With project, only that project's repositories, pull requests and shelves; with followed, only the tasks this " +
			"session follows and what waits for the user, without the pull requests, the releases, the repositories or the librarian. " +
			"It is short, to fit the answer of a tool: the proposals waiting for the user by the names of their items, the " +
			"pull requests waiting for a merge with the first line of their brief's summary and without its why, and the " +
			"review of each task in a line, its verdict and what it found when it did not approve. get_proposal gives a " +
			"proposal whole, get_pull a pull request with its brief, and get_task a task. A proposal with approved is decided " +
			"already and only waits because of the issues in its missing, which were not created or, when their state is " +
			"unsure, may be there already: never offer to approve it.",
		InputSchema: object(nil, map[string]any{"project": str(projArg), "followed": boolean(followedArg),
			"whole": boolean("The proposals, briefs and reviews whole, as kamar's app reads them, instead of in short. " +
				"With many proposals, whole may not fit the answer of a tool.")}),
		Annotations: readOnly,
		scoped:      true,
		run:         status,
	},
	{
		Name:  "what_happened",
		Title: "What happened since a time",
		Description: "What kamar recorded from a time until now, to tell the user what happened: the tasks that " +
			"ended and how, each in a line with its review's verdict, and what the review found when it did not approve; the pull " +
			"requests opened, merged or closed without merging, each once with its state and when it came to it; of both, the " +
			"latest " + strconv.Itoa(shortTasks) + " tasks and " + strconv.Itoa(shortPulls) + " pull requests, with how many there were in all, and list_tasks and list_pulls for the older; the releases and the pull requests each was the first to carry, with why each was made; and as it " +
			"stands now, what runs, what is queued, the proposals waiting for the user, by the names of their items, the pull " +
			"requests waiting for a merge, the longest waiting first, and the plan; the notes the tasks that ended learned: how " +
			"many kamar kept on its own, how many the reviewer of the notes dropped and how many wait for it, or, with " +
			"review_notes off, whole those waiting for the user; and, in next_releases, what main has that is not deployed of each repository with releases: how many pull " +
			"requests since its latest release and since when, the medium and high risks of those kamar's reviewer did not approve, each with its pull request, what is left to do on deploying and " +
			"the page of the next release. It is short, to fit a busy week: get_task gives a task whole, with its review and its " +
			"notes, get_pull a pull request with its brief, and get_proposal a proposal with its items.",
		InputSchema: object([]string{"since"}, map[string]any{
			"project": str(projArg),
			"since":   str("From when: a time such as 2026-11-14T09:00:00+01:00, or how long ago, such as 24h or 7d."),
			"repo":    str(repoArg + " Only this repository's pull requests, releases and tasks."),
			"whole": boolean("Each task ended, pull request, note learned and proposal whole, as kamar's app reads them, " +
				"instead of in short. A busy week whole may not fit the answer of a tool."),
		}),
		Annotations: readOnly,
		scoped:      true,
		run:         whatHappened,
	},
	{
		Name:  "list_tasks",
		Title: "List tasks",
		Description: "The latest tasks, newest first: each with its state, repository, Linear issue, what it asked for, " +
			"its pull request and, when it stopped short, why; and how each starts from the backlog: manual or auto, the tasks " +
			"it goes after, and whether the factory working alone starts it on its own (starts_alone). A task of the backlog has a " +
			"position, which only orders it against the others, the lowest first: it is not its place counted from the first.",
		InputSchema: object(nil, map[string]any{
			"project":  str(projArg),
			"state":    enum("Only tasks in this state; active is those not over yet, all of them, with the done ones whose pull request waits for a merge, and ended the rest.", "active", "ended", "backlog", "queued", "running", "waiting", "done", "not_done", "needs_human", "failed", "cancelled"),
			"repo":     str(repoArg),
			"limit":    integer(limitArg + " Default 20."),
			"followed": boolean(followedArg),
		}),
		Annotations: readOnly,
		scoped:      true,
		run:         listTasks,
	},
	{
		Name:  "get_task",
		Title: "Read a task",
		Description: "A task whole: what it asked for, each round of its agent with what the agent said, what the user told " +
			"it and what it asked the user, the gates and the reviewer's verdict and findings, the evidence its agent left when it tried the change " +
			"(screenshots, videos and a log, each with the URL a paired device reads it at), its commits, its pull request " +
			"and, when it stopped short, why; what its runs cost, an estimate at API prices, in all and by part (cost); and the notes its agent learned for the user's brain (notes), each kept by kamar on its own once the reviewer of the notes approved it, dropped by that reviewer with its reason, or waiting for the user. A task in the state waiting has a question for the user. With short, only where " +
			"it stands: its state, why it stopped, each gate's result, the reviewer's verdict and findings, its pull request, " +
			"the question it waits on and what it cost in all (cost_usd), without the rounds. A task waiting for the user, or " +
			"that needs a person, may have a decision: the question as a short choice of 2 to 4 options numbered from 1, " +
			"with the one recommended; pass the option the user picks to answer_task.",
		InputSchema: object([]string{"id"}, map[string]any{"id": str(taskArg), "short": boolean("Only where the task stands, without its rounds.")}),
		Annotations: readOnly,
		run:         getTask,
	},
	{
		Name:  "add_task",
		Title: "Queue a task",
		Description: "Queue work for kamar's agents on one of its repositories, with that repository's gates; kamar " +
			"serve takes it when an agent is free. Write the task as you would for a developer who knows the code but " +
			"not the conversation: what to change, why, and how to tell it is done. Before adding it, unless it is small or a " +
			"report, have another agent read it with the repository in front of it, as if to build it with nobody to ask, and " +
			"correct what does not fit the code. Ask the user the " +
			"decisions of product and design its agent would otherwise take alone, one per question, each with 2 to 4 " +
			"options and the recommended one first, and write what they answer in a Decided section of the task, which " +
			"its agent follows. For an issue of GitHub or Linear and for a loose job: what is defined with the user in a project whose " +
			"issues are not in Linear goes in create_issue. What asks for an answer and not a change, such as to review, investigate or " +
			"compare something or to say how it stands, goes with report: its text gives the questions it has to answer in a section " +
			"headed It has to answer (Tiene que contestar), and none headed Done when, under which kamar asks its agent for a file of " +
			"evidence for each point. What is to change after goes in another task, which names the report by its id: answering a " +
			"report asks for the report again. Only when the user asked for this work: each task runs agents on their Claude plan.",
		InputSchema: object([]string{"repo", "task"}, map[string]any{
			"repo": str(repoArg + " It must be one of kamar's repositories."),
			"task": str("What to do."),
			"base": str("The branch to start from; default the one kamar.yaml gives, or the repository's default branch."),
			"pr":   map[string]any{"type": "boolean", "description": "Open a draft pull request once it is done. Default true when kamar reaches GitHub, false when it does not or with report."},
			"report": boolean("Whether it ends with its agent's report instead of a change: it only reads the repository, runs no gates " +
				"and opens no pull request, and the issues its report proposes, in Linear or on GitHub, wait for the user's approval on the board. " +
				"It takes neither pr nor issue: name the issue it is about in its text. Default false."),
			"machine": str("Where it runs: \"server\" for kamar's server, the name of one of the user's computers, which " +
				"runs it when it is on, or \"any\" for the first of them, in the user's order, that is on, has a free slot and " +
				"takes the repository. Default the one kamar's settings give. set_machine changes it later."),
			"start": map[string]any{"type": "boolean", "description": "Start it at once. Default false: it goes to the backlog, " +
				"and the user starts it when they want, from the app or with start_task."},
			"issue": str("For a task made from an issue: its Linear identifier, such as ENG-123, or the GitHub issue as " +
				"owner/name#123. Its pull request names the issue, which links them."),
			"kind": enum("The issue's kind, as list_issues gives it: needed only for one of Linear when kamar keeps one of its own called the same.",
				"linear", "github"),
			"start_mode": enum(startArg, "manual", "auto"),
			"after":      list(afterArg),
		}),
		Annotations: writes,
		run:         addTask,
	},
	{
		Name:  "follow",
		Title: "Follow tasks in this session",
		Description: "Have this session follow a task, the tasks of an issue, of a repository or of a project, " +
			"or all of them, so that it hears when one ends, waits for the user or stops: of an issue, a repository, a " +
			"project or all, only from then on, and not of what had ended by then. A session follows the tasks it queues " +
			"already. Name exactly one of task, issue, repo, project or all. It returns what the session follows.",
		InputSchema: object(nil, followProps),
		Annotations: idempotent,
		run:         follow,
	},
	{
		Name:  "unfollow",
		Title: "Stop following tasks in this session",
		Description: "Have this session stop following what follow or add_task had it follow: a task, an issue, " +
			"a repository, a project or all. A task unfollowed stays out even when the session follows its repository. " +
			"Name exactly one of task, issue, repo, project or all. It returns what the session follows.",
		InputSchema: object(nil, followProps),
		Annotations: idempotent,
		run:         unfollow,
	},
	{
		Name:        "following",
		Title:       "What this session follows",
		Description: "What this session follows: the tasks it queued or follows, and the issues, repositories and projects whose tasks it follows.",
		InputSchema: object(nil, map[string]any{}),
		Annotations: readOnly,
		run:         following,
	},
	{
		Name:  "set_machine",
		Title: "Change the computer of a task",
		Description: "Change where a task runs, at any moment before its work is in. One in the backlog or the queue just waits " +
			"there. One that runs is stopped and goes back to the queue on the new computer; with \"any\" it is not stopped, and " +
			"its next round may run on another. One that waits for the user, or ended, has its next round there. On a new " +
			"computer the task goes on with a new agent from its published branch, or, when nothing was published, from what it did there before or anew: " +
			"what it left unpublished stays on the computer before. Only when the user asks.",
		InputSchema: object([]string{"id", "machine"}, map[string]any{
			"id":      str(taskArg),
			"machine": str(machineArg),
			"stop": boolean("False to change nothing when that would stop the task's agent, as when it started since you last " +
				"looked. Default true."),
		}),
		Annotations: writes,
		run:         setMachine,
	},
	{
		Name:  "start_task",
		Title: "Start a task of the backlog",
		Description: "Start a task that waits in the backlog: it is queued to run, on kamar's server or on one of the user's computers. " +
			"When another task at work, or queued, or an open pull request touches the files it names or changed already, overlaps says which: " +
			"tell the user. Only when the user asked to start it.",
		InputSchema: object([]string{"id"}, map[string]any{
			"id":      str(taskArg),
			"machine": str(machineArg + " Default the one the task has."),
		}),
		Annotations: writes,
		run:         startTask,
	},
	{
		Name:  "unqueue_task",
		Title: "Put a queued task back in the backlog",
		Description: "Take a task that has not started yet out of the queue and put it back in the backlog, first and manual, instead " +
			"of cancelling it, as when it was queued by mistake. It keeps its id, what it asks, its computer and the tasks it goes " +
			"after. One that has started already is refused: cancel_task stops it. Only when the user asks.",
		InputSchema: object([]string{"id"}, map[string]any{"id": str(taskArg)}),
		Annotations: writes,
		run:         unqueueTask,
	},
	{
		Name:  "set_start",
		Title: "Say how a task of the backlog starts",
		Description: "Change how a task that waits in the backlog starts, the tasks it goes after, or its place in the " +
			"backlog. An automatic task starts on its own once the factory works alone, which the user turns on in the app, " +
			"the tasks it goes after are in, its computer has a free slot and the plan allows it. Only when the user asks.",
		InputSchema: object([]string{"id"}, map[string]any{
			"id":         str(taskArg),
			"start_mode": enum(startArg, "manual", "auto"),
			"after":      list(afterArg + " Give it to change them; an empty list goes after none."),
			"position":   integer("Its new place in the backlog, from 1 for the first, counting the issues of kamar's own that wait there too; leave it out to keep its place."),
			"move":       enum("Move it in the backlog: to the top, one place up, one place down, or to the bottom.", "top", "up", "down", "bottom"),
			"before":     str("Move it in the backlog just before this other task of the backlog, by its id, or open issue of kamar's own, by its reference."),
			"below":      str("Move it in the backlog just below this other task or issue; it does not wait for it, as with after."),
		}),
		Annotations: idempotent,
		run:         setStart,
	},
	{
		Name:  "edit_task",
		Title: "Change what a task of the backlog asks",
		Description: "Rewrite what a task that waits in the backlog asks, keeping its id, its place and the rest of it. " +
			"Only a task of the backlog: a queued, running or ended one cannot be edited. Show the user the new text " +
			"before, and only change it once they agree.",
		InputSchema: object([]string{"id", "task"}, map[string]any{
			"id":   str(taskArg),
			"task": str("What the task asks now, whole: it replaces the text it had."),
		}),
		Annotations: idempotent,
		run:         editTask,
	},
	{
		Name:  "cancel_task",
		Title: "Cancel or stop a task",
		Description: "Take a queued task out of the queue, stop a running one, or drop one that waits for a person or for the user's answer: " +
			"a running task's agent is stopped within seconds, and the task ends cancelled, with what it did so far left in its worktree and branch. " +
			"The task keeps who stopped it, when, and the reason, if given. A task that has ended cannot be cancelled, " +
			"but for one that failed or was not done and has an issue of kamar's own under way, which is then open again.",
		InputSchema: object([]string{"id"}, map[string]any{
			"id":     str(taskArg),
			"reason": str("Why it is stopped, in the user's words, when they said; optional."),
		}),
		Annotations: stops,
		run:         cancelTask,
	},
	{
		Name:  "answer_task",
		Title: "Answer a task, or tell it how to go on",
		Description: "Pass the user's words to the agent of a task: the answer to the question it asked, for a task " +
			"waiting for the user, whose question status and get_task give; or how to go on, for one that needed a " +
			"person, was not done, failed or was stopped. The same agent goes on where it was, in its worktree and its " +
			"session, where the task ran before. To a task that is running, answer reaches its agent while it works, " +
			"without stopping it, for it to take into account as it goes on. When the task waits on a decision, pass the option the user picked, " +
			"with a note when they add something, or their answer in words when they pick none: an option of the agent's " +
			"own question reaches it as \"The user chose: <label>\"; one of kamar's stops does what its effect says, " +
			"which may be another round, opening the pull request as it is, leaving the task to the user or cancelling " +
			"it. Only the user's own choice and words, when they ask you to pass them on: never answer or pick for the " +
			"user, not even the recommended option, even when you think you know what they would say.",
		InputSchema: object([]string{"id"}, map[string]any{
			"id":     str(taskArg),
			"answer": str("What the user says to the task's agent, in their words. Give answer or option, not both."),
			"option": integer("The option of the task's decision the user picked, from 1 to 4."),
			"note":   str("With option, what the user adds for the task's agent, in their words."),
		}),
		Annotations: answers,
		run:         answerTask,
	},
	{
		Name:  "answer_pull_decision",
		Title: "Answer a decision of a pull request",
		Description: "Pass what the user answered to one of the decisions get_pull lists in decisions, by its id: option 1 " +
			"leaves it as the pull request made it, 2 changes it to what instead says, and 3 leaves it open to talk over. " +
			"Leaving it or changing it proposes what the user decided as a note of their brain, for them to approve; " +
			"changing it has the agent of the pull request's task change it, or, on someone else's pull request, drafts a " +
			"review comment that goes to GitHub only once the user says so in kamar. Show the decision's options as they " +
			"are, the recommended one first and marked so. Only the user's own choice and words, when they ask you to " +
			"pass them on: never pick for the user, not even the recommended option. A decision kamar answered alone " +
			"with the recommended option (by_kamar) may still be answered otherwise once, as the user says. The setting " +
			"pull_decisions.mode says whether kamar answers alone or asks the user: name it when they want that otherwise.",
		InputSchema: object([]string{"number", "id", "option"}, map[string]any{
			"repo":   str(repoArg + " It may be left out when kamar follows one repository."),
			"number": integer("The pull request's number."),
			"id":     str("The id of the decision, as get_pull gives it in decisions."),
			"option": integer("The option the user picked: 1 leaves it, 2 changes it, 3 talks it over."),
			"note":   str("Why, or what the user adds, in their words; optional."),
		}),
		Annotations: answers,
		run:         answerPullDecision,
	},
	{
		Name:  "get_proposal",
		Title: "Read a proposal",
		Description: "A proposal whole, as status lists it short: why it was made, the task it comes from, where it stands, " +
			"and each of its items numbered from 1, with the whole text of each note it would write in the user's brain, or, once " +
			"settled, what came of it and why. An issue with a note fixes the defect of the code that note works around. " +
			"An item with for_reviewer is a note the reviewer of the notes settles, not the user. " +
			"Show the user what they decide on before decide_proposal.",
		InputSchema: object([]string{"id"}, map[string]any{"id": str("The proposal's id, or the start of it.")}),
		Annotations: readOnly,
		run:         getProposal,
	},
	{
		Name:  "decide_proposal",
		Title: "Approve or reject a proposal",
		Description: "Settle a proposal that waits for the user, as they decided it: approve it whole, or only the items " +
			"they name, numbered as get_proposal numbers them, or reject it, and nothing of it runs. Approved notes are " +
			"written in the user's brain and approved tasks go to the backlog, or are queued with start. The note of an " +
			"approved issue is kept until the issue closes; that of a rejected one is judged as any other. Only on the " +
			"user's own words, once they told you what to approve or that they reject it: never decide for the user, " +
			"even when you think you know what they would say. A decision is final.",
		InputSchema: object([]string{"id", "decision"}, map[string]any{
			"id":       str("The proposal's id, or the start of it."),
			"decision": enum("What the user decided.", "approve", "reject"),
			"items": map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 1},
				"description": "To approve only these items, numbered from 1 as get_proposal numbers them; the rest are dropped. Default all."},
			"start": boolean("Queue the tasks it approves at once instead of leaving them in the backlog."),
		}),
		Annotations: writes,
		run:         decideProposal,
	},
	{
		Name:  "publish_task",
		Title: "Open a task's pull request",
		Description: "Push a done task's branch and open its draft pull request on GitHub, as when it did not want one " +
			"or opening it failed. It runs no agent. A task that has one already gets it back. A task another computer " +
			"ran is published by that computer, where its branch is: once it is on, if it is off now.",
		InputSchema: object([]string{"id"}, map[string]any{"id": str(taskArg)}),
		Annotations: pushes,
		run:         publishTask,
	},
	{
		Name:  "list_pulls",
		Title: "List pull requests",
		Description: "The pull requests kamar follows, everyone's and not only kamar's, the most recently updated first, each with its brief " +
			"in short: what it does, why, its high risks, how many risks are new since its brief before, and what it does beyond " +
			"what it was asked. One whose latest commit kamar's reviewer approved has no risks: the review settled them. The open ones are those waiting for a merge, as status counts them: none of a repository " +
			"kamar no longer has, whose merged and closed ones stay. overlaps_with names the open ones of the same " +
			"repository that touch a file it touches. brief_status says whether the brief read its latest commit, stale too when its task stopped with kamar's reviewer no longer approving it. " +
			"merged_alone marks the merged ones kamar merged by itself, with nobody asking.",
		InputSchema: object(nil, map[string]any{
			"project": str(projArg),
			"repo":    str(repoArg),
			"state":   enum("Which pull requests: open (the default), merged, closed without merging, or all.", "open", "merged", "closed", "all"),
			"limit":   integer(limitArg + " Default 20."),
			"author":  str("Only the pull requests of this GitHub login."),
			"q":       str("Only the pull requests whose title, number or branch hold every word of this."),
			"after":   str("The pull request (owner/name#number) the last page ended with, for the next page."),
		}),
		Annotations: readOnly,
		scoped:      true,
		run:         listPulls,
	},
	{
		Name:  "review_pull",
		Title: "Review a pull request now",
		Description: "Have kamar review an open pull request of a person whose pull requests it reviews, reviews_of in list_repos, " +
			"as it is now, without waiting for its commits to stop nor its checks to end, and past the most it reviews in a " +
			"day. It runs as a task does, on one of the user's computers, and spends their plan; it writes nothing on " +
			"GitHub. get_pull has the review once it is done. Only when the user asks.",
		InputSchema: object([]string{"number"}, map[string]any{
			"repo":   str(repoArg + " It may be left out when kamar follows one repository."),
			"number": integer("The pull request's number."),
		}),
		Annotations: writes,
		run:         reviewPull,
	},
	{
		Name:  "get_pull",
		Title: "Read a pull request and its brief",
		Description: "A pull request whole with its brief: what it does and why, its changes by area with their files, the " +
			"choices it made that nobody asked for, its risks with the area each falls in and what to look at before merging, " +
			"but on one whose latest commit kamar's reviewer approved (no_risks), whose review settled them, " +
			"what it does beyond what it was asked and what it mixes in; also the files it touches, the task kamar made it " +
			"for, and the release that carried it. A brief written after an earlier one, compared_with, says what changed " +
			"since, marks its new risks and lists the earlier ones resolved. On an open pull request of one of kamar's tasks, " +
			"automerge says whether kamar merges it by itself, and what it misses when it does not, and waits_turn that it " +
			"conflicts with its base, or that its base breaks it, and waits for its turn to catch up, behind another; its " +
			"computer is the one its task goes on on, when it is off, and until it is back the others go before. On one of a " +
			"person whose pull requests kamar reviews, review has where its review stands, waiting_for_commits, " +
			"waiting_for_ci, queued, reviewing, reviewed or not_reviewed with why, and the last review whole: its verdict, " +
			"merge, change or close, its findings, the comment written for its author, which kamar does not send, and what " +
			"it could not check. When its current is false, it is of an earlier commit or another base.",
		InputSchema: object([]string{"number"}, map[string]any{
			"repo":   str(repoArg + " It may be left out when kamar follows one repository."),
			"number": integer("The pull request's number."),
		}),
		Annotations: readOnly,
		run:         getPull,
	},
	{
		Name:  "list_releases",
		Title: "List what reached production",
		Description: "The releases of the repositories, newest first, each with the pull requests it was the first to " +
			"carry and why each was made: what reached production, and why. The latest of each repository says who holds " +
			"the next one, if anyone; get_next_release says what it carries.",
		InputSchema: object(nil, map[string]any{
			"project": str(projArg),
			"repo":    str(repoArg),
			"limit":   integer(limitArg + " Default 10."),
		}),
		Annotations: readOnly,
		scoped:      true,
		run:         listReleases,
	},
	{
		Name:  "list_issues",
		Title: "List the open issues",
		Description: "The open issues of kamar's repositories, the most recently updated first: on GitHub, all of them; " +
			"in Linear, of the teams kamar.yaml ties to the repositories, those assigned to the user or to nobody (the ones " +
			"assigned to someone else are that person's), or, when kamar.yaml ties no team, those assigned to the user; and " +
			"those kept in kamar itself, whose kind is kamar: read those whole with get_issue and start them with start_issue, not with add_task. " +
			"Each with its reference (ENG-123 or owner/name#12), title, an excerpt of its body, state, labels, priority, " +
			"who created it (creator) and who it is assigned to, the repository it belongs to, and the kamar task it " +
			"already has, if any. Read them to choose what to hand to kamar; read the one you are going to hand whole with " +
			"query set to its reference and full_body, which also gives its address, then queue it with add_task and its issue.",
		InputSchema: object(nil, map[string]any{
			"project":      str(projArg),
			"query":        str("Words that the issues shown must have in their reference, title, body or labels."),
			"without_task": boolean("Only the issues kamar has no task for yet."),
			"full_body":    boolean("The whole body and the address of the issue query names by its reference, such as ENG-123: the issue to read. The other issues shown keep an excerpt."),
			"limit":        integer(limitArg + " Default 25."),
		}),
		Annotations: readOnly,
		scoped:      true,
		run:         listIssues,
	},
}

func decode(args json.RawMessage, into any) error {
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("the arguments: %v", err)
	}
	return nil
}

func limit(n, def int) int {
	switch {
	case n <= 0:
		return def
	case n > 200:
		return 200
	}
	return n
}

type taskLine struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Repo  string `json:"repo"`
	Issue string `json:"issue,omitempty"`
	// IssueKind is the source of Issue: kamar, github or linear.
	IssueKind string `json:"issue_kind,omitempty"`
	Task      string `json:"task"`
	PR        string `json:"pr,omitempty"`
	// WantsPR says kamar opens a pull request for it once it is done.
	WantsPR bool `json:"wants_pr,omitempty"`
	// Reviews is the pull request it reviews, as owner/name#number, for the review of a person's pull request: it changes
	// nothing and opens none.
	Reviews string `json:"reviews,omitempty"`
	// PRState is where its pull request stands, as kamar last read it: open, draft, merged or closed.
	PRState string     `json:"pr_state,omitempty"`
	Created *time.Time `json:"created"`
	Started *time.Time `json:"started,omitempty"`
	Ended   *time.Time `json:"ended,omitempty"`
	Why     string     `json:"why,omitempty"`
	// WhyCode is the code of the reason Why gives, when kamar wrote it: see reason.CodeOf.
	WhyCode reason.Code `json:"why_code,omitempty"`
	// BackInQueue says kamar queued it again on its own, as when the computer running it stopped answering.
	BackInQueue bool `json:"back_in_queue,omitempty"`
	// QueuedAgain is when kamar did, for a task BackInQueue.
	QueuedAgain *time.Time `json:"queued_again,omitempty"`
	// FollowedSince is since when the session follows what takes the task in, in a list of what it follows; none for one
	// it follows by its id.
	FollowedSince *time.Time `json:"followed_since,omitempty"`
	// Stopped is who stopped it or left it short, when and why: the user from a device, a Claude Code session, kamar's
	// command line on a computer, or kamar on its own, by its part. A task stopped before kamar kept it has none.
	Stopped *store.Stop `json:"stopped,omitempty"`
	// Machine is the user's computer it runs on; empty for kamar's server, and "any" while any of them may take it.
	Machine string `json:"machine,omitempty"`
	// Placed says someone or kamar's settings chose its computer, so an empty one is kamar's server.
	Placed bool `json:"placed,omitempty"`
	// NextMachine is where its next round runs once the user moved it there, "server" for kamar's server; Moving says
	// it is being stopped for that.
	NextMachine string `json:"next_machine,omitempty"`
	// WorkedOn is the computer that has what it did so far, "server" for kamar's server; empty while it did nothing.
	WorkedOn string `json:"worked_on,omitempty"`
	Moving   bool   `json:"moving,omitempty"`
	// Chat is the conversation of kamar's app that asked for it, if one did, from when the app had them.
	Chat string `json:"chat,omitempty"`
	// Publishing says its pull request waits for that computer, which has its branch, to open it once it is on.
	Publishing bool `json:"publishing,omitempty"`
	// Question is what the agent of a task in the state waiting asks the user.
	Question string `json:"question,omitempty"`
	// Decision is what the task waits on as a choice, when it waits for the user or needs a person.
	Decision *decisionView `json:"decision,omitempty"`
	// Secret is the name of a secret its agent asked for, which the user stores in kamar for it to go on.
	Secret string `json:"secret,omitempty"`
	// GatesPassed and Review say how the gates and the reviewer judged its last round, once it ended.
	GatesPassed *bool        `json:"gates_passed,omitempty"`
	Review      *verdictLine `json:"review,omitempty"`
	// Round is the round it runs or the last one it ran, and Phase, while it runs, what that round does now: setup,
	// work, gates, try or review.
	Round int    `json:"round,omitempty"`
	Phase string `json:"phase,omitempty"`
	// PlanUntil, while it runs, says one of its runs hit the plan's usage limit and it waits for the plan until then,
	// to go on with that same run.
	PlanUntil *time.Time `json:"plan_until,omitempty"`
	// Start is how it starts from the backlog, manual or auto; After the tasks it goes after; Position orders it in the
	// backlog, the lowest first, and is not its place counted from the first; and Demoted why an automatic task went back
	// to manual, when it did.
	Start    string   `json:"start"`
	After    []string `json:"after,omitempty"`
	Position int      `json:"position,omitempty"`
	// StartsAlone, for a task of the backlog, says the factory working alone starts it on its own once what holds it
	// now passes, as queue.Autostart.StartsAlone decides it. Without it, only the user starts it, or it never starts.
	StartsAlone bool            `json:"starts_alone,omitempty"`
	Demoted     *store.Demotion `json:"demoted,omitempty"`
	// Scheduled is the scheduled task that made it, when one did.
	Scheduled *scheduledRef `json:"scheduled,omitempty"`
	// Guarded is the guard that made it, when one did.
	Guarded *scheduledRef `json:"guard,omitempty"`
	// ReportOnly says it ends with its agent's report instead of a change; Proposed, once it ended, is how many issues of
	// Linear its report proposes, and Left how many files its agent changed all the same, which kamar does not publish.
	ReportOnly bool `json:"report_only,omitempty"`
	Proposed   int  `json:"proposed_issues,omitempty"`
	Left       int  `json:"left_files,omitempty"`
	// Overlaps, for one that runs, in status and get_task, are the other tasks at work and the open pull requests on the
	// files it touches.
	Overlaps []factory.Overlap `json:"overlaps,omitempty"`
	// WaitsTurn, for one that is done, says its pull request has to catch up with its base and waits for its turn.
	WaitsTurn *watch.Waiting `json:"waits_turn,omitempty"`
}

// decisionView is a decision as the user reads it: its options numbered from 1, as answer_task takes them.
type decisionView struct {
	Question    string       `json:"question"`
	Context     string       `json:"context,omitempty"`
	Options     []optionView `json:"options"`
	Recommended int          `json:"recommended"`
	// NoAgent says the task's agent cannot go on, so only the options that do not reach it can be picked.
	NoAgent bool `json:"no_agent,omitempty"`
}

type optionView struct {
	Option int    `json:"option"`
	Label  string `json:"label"`
	Effect string `json:"effect,omitempty"`
	// Does is what kamar does with it, for kamar's own stops: go_on, publish, look or cancel; only an option that does
	// nothing or go_on takes a note.
	Does string `json:"does,omitempty"`
}

func viewDecision(d factory.Decision) *decisionView {
	v := &decisionView{Question: d.Question, Context: d.Context, Recommended: d.Recommended, Options: []optionView{}}
	for i, o := range d.Options {
		v.Options = append(v.Options, optionView{Option: i + 1, Label: o.Label, Effect: o.Effect, Does: o.Do})
	}
	return v
}

type verdictLine struct {
	Approved bool   `json:"approved"`
	Summary  string `json:"summary,omitempty"`
}

// startsAlone says whether the factory working alone starts t, a task of the backlog, on its own, as
// queue.Autostart.StartsAlone decides it with kamar's settings now.
func (s *Server) startsAlone(t store.Task) bool {
	if s.Config == nil || t.State != store.Backlog {
		return false
	}
	a := queue.Autostart{Store: s.Store, Settings: func() config.Autostart { return s.Config.Get().Autostart }}
	return a.StartsAlone(t)
}

func (s *Server) taskLine(ctx context.Context, t store.Task) taskLine {
	state := string(t.State)
	if t.State == store.Running && !t.StopAsked.IsZero() {
		state = "stopping"
	}
	r, ok := outline(t)
	l := taskLine{ID: t.ID, State: state, Repo: s.repoOf(ctx, t.Source), Issue: t.IssueRef(), IssueKind: t.IssueKind(), Task: clip(firstLine(t.Text), 120),
		PR: t.PRURL, WantsPR: t.WantsPR, Reviews: t.Reviews, Created: at(t.Created), Started: at(t.Started), Ended: at(t.Finished), Machine: t.Machine,
		Placed: t.Placed, NextMachine: t.Next, WorkedOn: workedOn(t), Moving: t.Moving,
		Publishing: t.Publishing && (t.PRURL == "" || t.State == store.NeedsHuman), Stopped: t.Stopped, Start: string(t.Start), After: t.After, Demoted: t.Demoted,
		ReportOnly: t.ReportOnly, Chat: t.Chat}
	if l.Start == "" {
		l.Start = string(store.Manual)
	}
	l.StartsAlone = s.startsAlone(t)
	if t.Schedule != "" {
		l.Scheduled = &scheduledRef{ID: t.Schedule}
		if sc, err := s.Store.GetSchedule(t.Schedule); err == nil {
			l.Scheduled.Name = sc.Name
		}
	}
	if t.Guard != "" {
		l.Guarded = &scheduledRef{ID: t.Guard}
		if g, err := s.Store.GetGuard(t.Guard); err == nil {
			l.Guarded.Name = g.Name
		}
	}
	if t.State == store.Backlog {
		l.Position = t.Position
	}
	l.BackInQueue = t.State == store.Queued && strings.HasPrefix(t.Reply, store.ComputerBack) && !t.Moved()
	if l.BackInQueue {
		if replies, err := s.Store.RepliesOf(t.ID); err == nil && len(replies) > 0 {
			l.QueuedAgain = at(replies[len(replies)-1].At)
		}
	}
	if t.State == store.Done {
		l.Why = t.Error
	} else if s.waitsForPause(t) {
		l.Why = t.Machine + " is paused: it starts there once it is resumed"
		if t.PausedInQueue() {
			l.Why = t.Machine + " is paused, which stopped it: it goes on there, in its session, once it is resumed"
		} else if l.BackInQueue {
			l.Why = t.Machine + ", which stopped answering while it ran it, is paused: it goes on there, in its session, once it is resumed"
		}
	} else if why := s.waitsForRoom(t); why != "" {
		l.Why = why
	} else if l.BackInQueue {
		l.Why = "the computer running it, " + t.Machine + ", stopped answering: it goes on in its session once that computer answers again"
	} else if v := s.staysWorker(t); v != "" {
		l.Why = "kamar on " + t.Machine + " (" + v + ") is too old to go on with a task another computer worked on: it waits until kamar is updated there"
	} else {
		l.Why = t.Error
		if ok && l.Why == "" {
			l.Why = r.Why
		}
	}
	l.WhyCode = reason.CodeOf(l.Why)
	if t.State == store.Waiting {
		if ok {
			l.Question, l.Secret = r.Question, r.Secret
		}
	}
	if ok && r.Decision != nil && (t.State == store.Waiting || t.State == store.NeedsHuman) {
		l.Decision = viewDecision(*r.Decision)
		l.Decision.NoAgent = canGoOn(t, r, "") != nil
	}
	if ok && !t.Finished.IsZero() && len(r.Rounds) > 0 {
		last := r.Judged()
		if len(last.Gates) > 0 {
			passed := !slices.ContainsFunc(last.Gates, func(g gates.Outcome) bool { return !g.OK })
			l.GatesPassed = &passed
		}
		if last.Review != nil && !last.Review.Unfinished() {
			l.Review = &verdictLine{Approved: last.Review.Approved(), Summary: clip(last.Review.Summary, 300)}
		}
	}
	if ok {
		l.Round = len(r.Rounds)
		if t.ReportOnly && !t.Finished.IsZero() {
			l.Proposed, l.Left = len(r.Issues), len(r.Unpublished)
		}
	}
	if t.State == store.Running && s.Data != "" {
		var round int
		if l.Phase, round = phaseOf(s.Data, t.ID); round > 0 {
			l.Round = round
		}
	}
	if ok && t.State == store.Running && !r.PlanWait.IsZero() {
		l.PlanUntil = at(r.PlanWait)
	}
	p, followed := s.pullOf(t)
	if l.PRState = prStateOf(p, followed); t.State == store.Done && (l.PRState == "open" || l.PRState == "draft") {
		l.WaitsTurn = watch.WaitsTurn(s.Store, p)
	}
	return l
}

// prState is where a task's pull request stands, as the pull requests kamar follows say; empty when kamar does not
// follow it.
func (s *Server) prState(t store.Task) string { return prStateOf(s.pullOf(t)) }

// pullOf is a task's pull request, and whether kamar follows it.
func (s *Server) pullOf(t store.Task) (store.Pull, bool) {
	if t.PRNumber == 0 {
		return store.Pull{}, false
	}
	gr, ok := github.ParseRemote(strings.SplitN(t.PRURL, "/pull/", 2)[0])
	if !ok {
		return store.Pull{}, false
	}
	p, err := s.Store.GetPull(gr.String(), t.PRNumber)
	return p, err == nil
}

func prStateOf(p store.Pull, followed bool) string {
	switch {
	case !followed:
		return ""
	case p.Pull.Merged != nil:
		return "merged"
	case p.Pull.State == "closed":
		return "closed"
	case p.Pull.Draft:
		return "draft"
	}
	return "open"
}

type statusView struct {
	Now     time.Time  `json:"now"`
	Running []taskLine `json:"running"`
	Queued  []taskLine `json:"queued"`
	Waiting []taskLine `json:"waiting_for_user"`
	Backlog int        `json:"backlog"`
	// Demoted are the automatic tasks of the backlog that went back to manual in the last week, as one they went after
	// ended without getting in.
	Demoted []taskLine `json:"demoted,omitempty"`
	// PausedComputers are the user's computers they paused, which start no task until they are resumed.
	PausedComputers []pausedLine `json:"paused_computers,omitempty"`
	// NoRoom are the computers, kamar's server among them, whose disks have no room for new work: they start no task until
	// they have it, and go on by themselves then.
	NoRoom []noRoomLine `json:"computers_without_room,omitempty"`
	// Asking are the tasks scheduled tasks and guards made that wait for the user's OK to start.
	Asking []taskLine `json:"asking_ok,omitempty"`
	// Guarded are the times the guards went off in the last week, newest first.
	Guarded []guardNotice `json:"guard_notices,omitempty"`
	// Alerts are what kamar stopped trying on its own after it failed again and again, until the user sees to it.
	Alerts []store.Alert `json:"alerts,omitempty"`
	Ended  []taskLine    `json:"ended_last_day"`
	// Drifted are the tasks that no longer agree with their issue, as kamar last compared them.
	Drifted   []driftLine    `json:"drifted_from_issue,omitempty"`
	Proposals []proposalLine `json:"proposals_waiting,omitempty"`
	Pending   pendingView    `json:"pending_merge"`
	Releases  []releaseLine  `json:"latest_releases"`
	Held      []heldLine     `json:"releases_held,omitempty"`
	Plan      *planView      `json:"plan,omitempty"`
	// ChatPlans are the plans of the accounts the user's computers run Remote Control with, when they are not that of the
	// tasks, which is Plan, the only one that holds the queue.
	ChatPlans []*planView `json:"chat_plans,omitempty"`
	Repos     []repoView  `json:"repos"`
	Paused    *time.Time  `json:"queue_paused_since,omitempty"`
	PausedWhy string      `json:"queue_paused_why,omitempty"`
	// Update is the new version of kamar that waits for what runs on its server to end, while it does.
	Update *updateView `json:"update,omitempty"`
	// Librarian are the times the librarian kept the brain in the last week, newest first, but those it did nothing in,
	// while review_notes leaves the brain to the user.
	Librarian []strange.LibrarianRun `json:"librarian_runs,omitempty"`
}

// driftLine is a task that no longer agrees with its issue, and how: it is still to finish and its issue is closed, or
// its pull request merged and its issue is open. The user settles it: kamar moves neither.
type driftLine struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Repo  string `json:"repo"`
	Task  string `json:"task"`
	PR    string `json:"pr,omitempty"`
	intake.Drift
	Why string `json:"why"`
}

func (s *Server) drifted(ctx context.Context, takes func(store.Task) bool) ([]driftLine, error) {
	ds, err := intake.Drifted(s.Store)
	if err != nil {
		return nil, err
	}
	var out []driftLine
	for _, d := range ds {
		t, err := s.Store.Get(d.Task)
		if err != nil || !takes(t) {
			continue
		}
		l := driftLine{ID: t.ID, State: string(t.State), Repo: s.repoOf(ctx, t.Source), Task: clip(firstLine(t.Text), 120), PR: t.PRURL, Drift: d}
		// Linear's teams name their own states; GitHub's say no more than closed and open.
		in := ""
		if !strings.Contains(d.Issue, "#") {
			in = ", " + d.State
		}
		if d.What == intake.IssueClosed {
			still := strings.ReplaceAll(l.State, "_", " ")
			if t.State == store.Backlog {
				still = "in the backlog"
			}
			if in != "" {
				in += ","
			}
			l.Why = "its issue " + d.Issue + " is closed" + in + " and the task is still " + still
		} else {
			l.Why = "its pull request merged and its issue " + d.Issue + " is still open" + in
		}
		out = append(out, l)
	}
	return out, nil
}

// updateView is a new version of kamar waiting to be installed: since when, what it waits for on kamar's server, by
// kind, and since when that holds what would start there; the user's computers take their tasks all along.
type updateView struct {
	Version      string         `json:"version"`
	Since        *time.Time     `json:"since,omitempty"`
	Here         map[string]int `json:"here,omitempty"`
	WaitsFor     string         `json:"waits_for"`
	HoldingSince *time.Time     `json:"holding_since,omitempty"`
	MaxHold      string         `json:"max_hold,omitempty"`
}

type proposalLine struct {
	ID           string     `json:"id"`
	Conversation string     `json:"conversation,omitempty"`
	Task         string     `json:"task,omitempty"`
	Why          string     `json:"why"`
	Created      *time.Time `json:"created"`
	Items        []itemLine `json:"items"`
	// Approved is when the user approved one that waits for them again, as the issues in Missing were not created or may be
	// there, and Todo what is left to do: there is nothing in it to decide.
	Approved *time.Time    `json:"approved,omitempty"`
	Missing  []missingLine `json:"missing,omitempty"`
	Todo     string        `json:"to_do,omitempty"`
}

// missingLine is an issue the user approved that was not created, with State failed, or that may be there, unsure.
type missingLine struct {
	N     int    `json:"n"`
	Title string `json:"title"`
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

// todoMissing says what is left to do with a proposal whose issues were not all created.
const todoMissing = "already approved, nothing to decide: the user tries its missing issues again, or leaves them as they are, in kamar's app"

func missingLines(p store.Proposal) []missingLine {
	var out []missingLine
	for i, it := range p.Items {
		if it.Missing() {
			out = append(out, missingLine{N: i + 1, Title: clip(firstLine(it.Title), 120), State: it.Made.State, Why: clip(firstLine(it.Outcome), 200)})
		}
	}
	return out
}

// itemLine is an item of a proposal in short: a note by its name and description, without its text.
type itemLine struct {
	N           int    `json:"n"`
	Kind        string `json:"kind"`
	Repo        string `json:"repo,omitempty"`
	Issue       string `json:"issue,omitempty"`
	Task        string `json:"task,omitempty"`
	Target      string `json:"target,omitempty"`
	Shelf       string `json:"shelf,omitempty"`
	Path        string `json:"path,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	// Title and Team are an issue's, and WithNote the note that works around the defect it fixes, which kamar keeps only
	// with it.
	Title    string    `json:"title,omitempty"`
	Team     string    `json:"team,omitempty"`
	WithNote *withNote `json:"with_note,omitempty"`
}

// withNote is the note that goes with an issue, by its name and description.
type withNote struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Shelf       string `json:"shelf,omitempty"`
}

func shortItem(i int, it store.Item) itemLine {
	l := itemLine{N: i + 1, Kind: it.Kind, Repo: it.Repo, Issue: it.Issue, Target: it.Target, Shelf: it.Shelf, Path: it.Path}
	switch it.Kind {
	case store.ItemNote:
		l.Name, l.Description = strange.NoteHead(it)
		l.Description = clip(firstLine(l.Description), 300)
		return l
	case store.ItemIssue:
		l.Title, l.Team = clip(firstLine(it.Title), 120), it.Team
		if it.Note != "" {
			name, description := strange.NoteHead(it)
			l.WithNote = &withNote{Name: name, Description: clip(firstLine(description), 300), Shelf: it.Shelf}
			l.Shelf, l.Path = "", ""
		}
	}
	l.Task = clip(firstLine(it.Task), 120)
	return l
}

// waiting are the proposals of proposalsWaiting as status gives them.
func (s *Server) waiting(ctx context.Context) ([]proposalLine, error) {
	ps, err := s.proposalsWaiting(ctx)
	var out []proposalLine
	for _, p := range ps {
		l := proposalLine{ID: p.ID, Conversation: p.Conversation, Task: p.Task, Why: p.Why, Created: at(p.Created), Items: []itemLine{}}
		for i, it := range p.Items {
			l.Items = append(l.Items, shortItem(i, it))
		}
		if p.Back() {
			l.Approved, l.Missing, l.Todo = at(p.Decided), missingLines(p), todoMissing
		}
		out = append(out, l)
	}
	return out, err
}

// ProposalsWaiting are the proposals that wait for the user as status gives them, of a project when one is named.
func (s *Server) ProposalsWaiting(ctx context.Context, project string) ([]store.Proposal, error) {
	if project != "" {
		s = s.scoped(project)
	}
	return s.proposalsWaiting(ctx)
}

// proposalsWaiting are the latest proposals that wait for the user: not those of the brain, which the reviewer of the
// notes settles, unless kamar.yaml leaves them to the user. Those they approved with issues that were not created go first.
func (s *Server) proposalsWaiting(ctx context.Context) ([]store.Proposal, error) {
	ps, err := strange.Waiting(s.Store, s.Config.Get())
	var out []store.Proposal
	for _, p := range ps {
		if len(out) == 50 {
			break
		}
		if s.proposalInScope(ctx, p) {
			out = append(out, p)
		}
	}
	return out, err
}

// proposalInScope says whether a proposal asks for work on the server's project, or comes from a task of it.
func (s *Server) proposalInScope(ctx context.Context, p store.Proposal) bool {
	if s.Project == "" {
		return true
	}
	if p.Task != "" {
		if t, err := s.Store.Glance(p.Task); err == nil && s.inScope(ctx, t.Source, "") {
			return true
		}
	}
	for _, it := range p.Items {
		if it.Source != "" && s.inScope(ctx, it.Source, "") {
			return true
		}
	}
	return false
}

type pendingView struct {
	Open              int        `json:"open"`
	WithoutFreshBrief int        `json:"without_fresh_brief"`
	Overlapping       int        `json:"overlapping"`
	Newest            []pullLine `json:"newest"`
	// WaitingTurn are those that have to catch up with their base and wait for their turn, among all the open ones.
	WaitingTurn []turnLine `json:"waiting_turn,omitempty"`
}

// turnLine is a pull request of a task that waits for its turn to catch up with its base.
type turnLine struct {
	Pull string `json:"pull"`
	Task string `json:"task"`
	watch.Waiting
}

type releaseLine struct {
	Repo  string     `json:"repo"`
	Name  string     `json:"name"`
	At    *time.Time `json:"at"`
	Pulls []int      `json:"pulls"`
}

// heldLine is a repository whose next release someone holds while preparing it.
type heldLine struct {
	Repo   string      `json:"repo"`
	Holder *holderView `json:"holder"`
}

type planView struct {
	// Account is whose plan it is, when Remote Control has an account of its own.
	Account string `json:"account,omitempty"`
	// NoData says kamar could not read how much of it is used, so that its percents say nothing.
	NoData         bool       `json:"no_data,omitempty"`
	FiveHour       int        `json:"five_hour_used_percent"`
	FiveHourResets *time.Time `json:"five_hour_resets,omitempty"`
	Week           int        `json:"week_used_percent"`
	WeekResets     *time.Time `json:"week_resets,omitempty"`
	AsOf           *time.Time `json:"as_of"`
	// FiveHourStartedOver and WeekStartedOver say the window started over after AsOf: its used percent is 0 and its
	// reset unknown until kamar reads the usage again, instead of what it had used before. Stale says AsOf is over
	// StaleAfter old.
	FiveHourStartedOver bool `json:"five_hour_started_over,omitempty"`
	WeekStartedOver     bool `json:"week_started_over,omitempty"`
	Stale               bool `json:"stale,omitempty"`
	// FiveHourPause and WeekPause are the percent of each window at which kamar starts no new task, when it stops at one.
	FiveHourPause int `json:"five_hour_pause_percent,omitempty"`
	WeekPause     int `json:"week_pause_percent,omitempty"`
	// HeldUntil and HeldWhy say until when, and why, the plan holds the queue, by the usage of AsOf; NextRead is when
	// kamar reads the usage again meanwhile.
	HeldUntil *time.Time `json:"held_until,omitempty"`
	HeldWhy   string     `json:"held_why,omitempty"`
	NextRead  *time.Time `json:"next_read,omitempty"`
}

// StaleAfter is how old the plan's usage kamar keeps may be before status says it is old.
const StaleAfter = time.Hour

// usageView is where a plan stands, whatever holds the queue.
func (s *Server) usageView(u agent.Usage, read time.Time) *planView {
	now := s.clock()
	v := &planView{FiveHour: percent(u.FiveHour.Utilization), FiveHourResets: at(u.FiveHour.ResetsAt),
		Week: percent(u.SevenDay.Utilization), WeekResets: at(u.SevenDay.ResetsAt), AsOf: at(read),
		Stale: now.Sub(read) > StaleAfter}
	// A window whose reset is past no longer holds what it had used: it says it started over until the next reading.
	if startedOver(u.FiveHour, now) {
		v.FiveHour, v.FiveHourResets, v.FiveHourStartedOver = 0, nil, true
	}
	if startedOver(u.SevenDay, now) {
		v.Week, v.WeekResets, v.WeekStartedOver = 0, nil, true
	}
	return v
}

// planView is where the plan of the tasks stands, and whether it holds the queue.
func (s *Server) planView(u agent.Usage, read time.Time) *planView {
	now, v, limits := s.clock(), s.usageView(u, read), s.Limits()
	v.FiveHourPause, v.WeekPause = percent(limits.FiveHour), percent(limits.SevenDay)
	if until, why := limits.Wait(u, now); !until.IsZero() {
		v.HeldUntil, v.HeldWhy = at(until), why
		if next, _, err := s.Store.Flag(plan.NextRead); err == nil && next != "" {
			// A reading long past, or while the queue is paused by hand, is one no worker will make.
			manual, _, _ := s.Store.Paused()
			if t, err := time.Parse(time.RFC3339, next); err == nil && !t.Before(read) && !manual && now.Before(t.Add(2*time.Minute)) {
				v.NextRead = at(t)
			}
		}
	}
	return v
}

// chatPlans are the plans of the accounts of Remote Control, each once though several computers use it, by its latest
// reading, and whether Remote Control has an account of its own anywhere.
func (s *Server) chatPlans() ([]*planView, bool) {
	as, err := s.Store.ChatAccounts()
	if err != nil {
		return nil, false
	}
	slices.SortStableFunc(as, func(a, b store.ChatAccount) int { return b.Read.Compare(a.Read) })
	var out []*planView
	apart, seen := false, map[string]bool{}
	for _, a := range as {
		if a.State.Folder == "" {
			continue
		}
		apart = true
		who := a.State.Chats.Email
		read := a.Usage.Status != ""
		if !read && !a.State.Chats.SignedIn || seen[who] {
			continue
		}
		seen[who] = true
		v := &planView{NoData: true}
		if read {
			v = s.usageView(a.Usage, a.Read)
		}
		v.Account = who
		out = append(out, v)
	}
	return out, apart
}

// startedOver says a window's reset, which kamar knew, is past at now.
func startedOver(w agent.Window, now time.Time) bool {
	return !w.ResetsAt.IsZero() && !now.Before(w.ResetsAt)
}

type repoView struct {
	Repo    string     `json:"repo"`
	Source  string     `json:"source"`
	Project string     `json:"project,omitempty"`
	Synced  *time.Time `json:"last_read_from_github,omitempty"`
	// CI is how the CI of its main branch went, as kamar last read it, when kamar read it.
	CI *store.BranchCI `json:"ci,omitempty"`
	// OnMerge says each merge reaches production on its own: the repository has no next release.
	OnMerge bool `json:"on_merge,omitempty"`
}

func status(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Followed bool `json:"followed"`
		Whole    bool `json:"whole"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	var fs followSet
	if a.Followed {
		var err error
		if fs, err = s.followSetOf(ctx); err != nil {
			return nil, err
		}
	}
	now := s.clock()
	v := statusView{Now: now.Local().Truncate(time.Second), Running: []taskLine{}, Queued: []taskLine{}, Waiting: []taskLine{}, Ended: []taskLine{},
		Releases: []releaseLine{}, Repos: []repoView{}}
	if paused, since, err := s.Store.Paused(); err == nil && paused {
		v.Paused = at(since)
		v.PausedWhy, _ = s.Store.PausedWhy()
	}
	var err error
	if v.PausedComputers, err = s.pausedComputers(); err != nil {
		return nil, err
	}
	if v.NoRoom, err = s.withoutRoom(); err != nil {
		return nil, err
	}
	if s.Update != nil {
		if u := s.Update(); u.Waiting != "" {
			v.Update = &updateView{Version: u.Waiting, Since: u.WaitingSince, Here: u.Here, WaitsFor: upgrade.Describe(u.Here),
				HoldingSince: u.HoldingSince, MaxHold: u.MaxHold}
		}
	}
	tasks, err := s.Store.List(500)
	if err != nil {
		return nil, err
	}
	takes := func(t store.Task) bool {
		return s.inScope(ctx, t.Source, s.repoOf(ctx, t.Source)) && (!a.Followed || s.takes(ctx, fs, t))
	}
	work, err := watch.ReadAtWork(s.Store)
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		if !takes(t) {
			continue
		}
		switch {
		case t.State == store.Running:
			l := s.taskLine(ctx, t)
			if l.Overlaps, err = work.Overlaps(l.Repo, t); err != nil {
				return nil, err
			}
			v.Running = append(v.Running, l)
		case t.State == store.Queued:
			v.Queued = append(v.Queued, s.taskLine(ctx, t))
		case t.State == store.Backlog:
			v.Backlog++
			if t.Demoted != nil && now.Sub(t.Demoted.At) < 7*24*time.Hour {
				v.Demoted = append(v.Demoted, s.taskLine(ctx, t))
			}
			if t.Start == store.Ask {
				v.Asking = append(v.Asking, s.taskLine(ctx, t))
			}
		case t.State == store.Waiting:
			v.Waiting = append(v.Waiting, s.taskLine(ctx, t))
		case !t.Finished.IsZero() && now.Sub(t.Finished) < 24*time.Hour:
			v.Ended = append(v.Ended, s.taskLine(ctx, t))
		}
	}
	slices.Reverse(v.Queued)
	if v.Drifted, err = s.drifted(ctx, takes); err != nil {
		return nil, err
	}
	if v.Proposals, err = s.waiting(ctx); err != nil {
		return nil, err
	}
	// What follows is the user's and kamar's, not a task's: the status of what a session follows leaves it out, but
	// for the plan and why the queue does not start.
	v.Pending.Newest = []pullLine{}
	if a.Followed {
		if u, read, err := s.Store.Usage(); err == nil && u.Status != "" {
			v.Plan = s.planView(u, read)
		}
		return v.short(a.Whole), nil
	}
	if v.Guarded, err = s.guardNotices(ctx, now.Add(-7*24*time.Hour)); err != nil {
		return nil, err
	}
	if v.Alerts, err = s.alerts(ctx); err != nil {
		return nil, err
	}
	shelves := s.shelves(ctx)
	// What the librarian did is news for the user only while the brain is theirs to settle.
	var runs []strange.LibrarianRun
	if !s.Config.Get().ReviewsNotes() {
		runs = strange.LibrarianRuns(s.Store, now.Add(-7*24*time.Hour))
	}
	for _, r := range runs {
		if shelves != nil {
			r.Shelves = slices.DeleteFunc(slices.Clone(r.Shelves), func(k strange.ShelfKept) bool { return !slices.Contains(shelves, k.Shelf) })
		}
		if len(r.Shelves) > 0 {
			v.Librarian = append(v.Librarian, r)
		}
	}
	open, err := s.Store.Pulls("", true, 1000)
	if err != nil {
		return nil, err
	}
	open = s.configuredPulls(ctx, s.scopedPulls(ctx, open))
	overlaps, b := watch.Overlaps(open), s.briefing(ctx)
	v.Pending.Open = len(open)
	for i, p := range open {
		turn := watch.WaitsTurn(s.Store, p)
		if turn != nil {
			v.Pending.WaitingTurn = append(v.Pending.WaitingTurn, turnLine{Pull: key(p), Task: p.TaskID, Waiting: *turn})
		}
		if b.status(p) != "fresh" {
			v.Pending.WithoutFreshBrief++
		}
		if len(overlaps[key(p)]) > 0 {
			v.Pending.Overlapping++
		}
		if i < 10 {
			l := pullLineOf(p, overlaps, b)
			l.AutoMerge, l.WaitsTurn = s.verdict(ctx, p), turn
			v.Pending.Newest = append(v.Pending.Newest, l)
		}
	}
	rels, err := s.Store.Releases("", 1000)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, r := range rels {
		if !s.inScope(ctx, "", r.Repo) || !s.isConfigured(ctx, r.Repo) {
			continue
		}
		if !seen[r.Repo] {
			seen[r.Repo] = true
			v.Releases = append(v.Releases, releaseLine{Repo: r.Repo, Name: r.Name, At: at(r.At), Pulls: r.Pulls})
		}
	}
	holds, err := s.Store.ReleaseHolds()
	if err != nil {
		return nil, err
	}
	for _, h := range holds {
		if s.inScope(ctx, "", h.Repo) && s.isConfigured(ctx, h.Repo) {
			v.Held = append(v.Held, heldLine{Repo: h.Repo, Holder: s.holderView(ctx, h)})
		}
	}
	if u, read, err := s.Store.Usage(); err == nil && u.Status != "" {
		v.Plan = s.planView(u, read)
	}
	apart := false
	if v.ChatPlans, apart = s.chatPlans(); apart && v.Plan != nil {
		if v.Plan.Account, err = s.Store.UsageAccount(); err != nil {
			return nil, err
		}
	}
	for _, r := range s.repos() {
		rv := repoView{Repo: s.repoOf(ctx, r.Source), Source: r.Source, Project: r.InProject()}
		rv.OnMerge = s.Config.Get().ShipsOnMerge(r, rv.Repo)
		if synced, err := s.Store.Synced(rv.Repo); err == nil {
			rv.Synced = at(synced)
		}
		if ci, ok, err := s.Store.BranchCIOf(rv.Repo); err == nil && ok {
			rv.CI = &ci
		}
		v.Repos = append(v.Repos, rv)
	}
	return v.short(a.Whole), nil
}

// short is the status as the status tool gives it unless asked for the whole, which kamar's app reads: the proposals by
// the names of their items, the pull requests waiting for a merge without the why of their briefs and with the first
// line of their summary, and the review of each task in a line: its verdict, with what it found when it did not approve.
func (v statusView) short(whole bool) statusView {
	if whole {
		return v
	}
	v.Proposals = shortProposals(v.Proposals)
	newest := make([]pullLine, len(v.Pending.Newest))
	for i, l := range v.Pending.Newest {
		if l.Brief != nil {
			b := *l.Brief
			b.Summary, b.Why = clip(firstLine(b.Summary), 120), ""
			l.Brief = &b
		}
		newest[i] = l
	}
	v.Pending.Newest = newest
	for _, lines := range [][]taskLine{v.Running, v.Queued, v.Waiting, v.Demoted, v.Asking, v.Ended} {
		for i := range lines {
			if r := lines[i].Review; r != nil {
				lines[i].Review = &verdictLine{Approved: r.Approved}
				if !r.Approved {
					lines[i].Review.Summary = clip(firstLine(r.Summary), 100)
				}
			}
		}
	}
	return v
}

// shortProposals are proposals by the names of their items, the notes without their descriptions and paths,
// and with the first line of why each was made; get_proposal gives one whole.
func shortProposals(ps []proposalLine) []proposalLine {
	var out []proposalLine
	for _, p := range ps {
		p.Why = clip(firstLine(p.Why), 80)
		items := make([]itemLine, len(p.Items))
		for i, it := range p.Items {
			it.Description = ""
			if it.Kind == store.ItemNote {
				it.Path = ""
			}
			if it.WithNote != nil {
				it.WithNote = &withNote{Name: it.WithNote.Name, Shelf: it.WithNote.Shelf}
			}
			items[i] = it
		}
		p.Items = items
		out = append(out, p)
	}
	return out
}

func listTasks(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		State    string `json:"state"`
		Repo     string `json:"repo"`
		Limit    int    `json:"limit"`
		Query    string `json:"q"`
		After    string `json:"after"`
		Followed bool   `json:"followed"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	var fs followSet
	if a.Followed {
		var err error
		if fs, err = s.followSetOf(ctx); err != nil {
			return nil, err
		}
	}
	tasks, err := s.Store.List(5000)
	if err != nil {
		return nil, err
	}
	in := func(t store.Task) bool { return a.State == "" || string(t.State) == a.State }
	most := limit(a.Limit, 20)
	if a.State == "active" || a.State == "ended" {
		open, err := s.openPulls()
		if err != nil {
			return nil, err
		}
		in = func(t store.Task) bool { return active(t, open) == (a.State == "active") }
		if a.State == "active" {
			most = len(tasks)
		}
	}
	words := strings.Fields(strings.ToLower(a.Query))
	out := []taskLine{}
	skipping := a.After != ""
	for _, t := range tasks {
		if len(out) == most {
			break
		}
		if !(in(t) && (a.Repo == "" || refers(a.Repo, t.Source, s.repoOf(ctx, t.Source))) && s.inScope(ctx, t.Source, s.repoOf(ctx, t.Source))) {
			continue
		}
		var since time.Time
		if a.Followed {
			var ok bool
			if since, ok = s.followedSince(ctx, fs, t); !ok {
				continue
			}
		}
		if len(words) > 0 {
			text := strings.ToLower(t.ID + " " + t.Text + " " + t.IssueRef())
			if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
				continue
			}
		}
		if skipping {
			skipping = t.ID != a.After
			continue
		}
		l := s.taskLine(ctx, t)
		l.FollowedSince = at(since)
		out = append(out, l)
	}
	return out, nil
}

// active says whether a task is not over: it has yet to start, runs, waits for the user or is done with its pull request
// open. One whose pull request kamar does not have is not taken for open.
func active(t store.Task, open map[string]bool) bool {
	switch t.State {
	case store.Backlog, store.Queued, store.Running, store.Waiting, store.NeedsHuman:
		return true
	case store.Done:
		if t.PRNumber == 0 {
			return false
		}
		gr, ok := github.ParseRemote(strings.SplitN(t.PRURL, "/pull/", 2)[0])
		return ok && open[pullKey(gr.String(), t.PRNumber)]
	}
	return false
}

func pullKey(repo string, number int) string { return fmt.Sprintf("%s#%d", repo, number) }

// openPulls are the open pull requests kamar follows, by their repository and number.
func (s *Server) openPulls() (map[string]bool, error) {
	pulls, err := s.Store.Pulls("", true, 5000)
	if err != nil {
		return nil, err
	}
	open := map[string]bool{}
	for _, p := range pulls {
		open[pullKey(p.Repo, p.Pull.Number)] = true
	}
	return open, nil
}

type taskView struct {
	taskLine
	Source   string      `json:"source"`
	Base     string      `json:"base,omitempty"`
	Asked    string      `json:"asked"`
	Gates    []string    `json:"gates,omitempty"`
	Rounds   []roundView `json:"rounds,omitempty"`
	Commits  []string    `json:"commits,omitempty"`
	Changes  string      `json:"changes,omitempty"`
	Worktree string      `json:"worktree,omitempty"`
	// Branch is the branch its agent works on.
	Branch string `json:"branch,omitempty"`
	// AfterDeploy is what its reviewer left to do once it is deployed, until each is checked, which takes its pull request
	// to have merged.
	AfterDeploy []taskAfterDeploy `json:"after_deploy,omitempty"`
	// Resume is the command that goes on with the task's agent in Claude Code, in its worktree, on ResumeOn: the
	// computer that ran it, or kamar's server.
	Resume   string `json:"resume,omitempty"`
	ResumeOn string `json:"resume_on,omitempty"`
	// CanGoOn says whether answer_task can have its agent go on.
	CanGoOn bool `json:"can_go_on,omitempty"`
	// Unheard is what the user told it to go on with that no agent got, as it could no longer go on where it ran.
	Unheard string `json:"unheard,omitempty"`
	// JudgedRound is the round whose review stands, when the last one changed nothing and the task stopped there.
	JudgedRound int `json:"judged_round,omitempty"`
	// Setup is how the repository's setup command went in the task's new worktree, when it has one.
	Setup *gateView `json:"setup,omitempty"`
	// Cost is what its runs cost, an estimate, in all and by part, with CostNote saying what it is.
	Cost     *metrics.Cost `json:"cost,omitempty"`
	CostNote string        `json:"cost_note,omitempty"`
	// Notes are the notes its agent learned for the user's brain, and what came of each.
	Notes []learnedView `json:"notes,omitempty"`
	// ReportOnly says the task ends with its agent's report instead of a change; Report is that report, Issues the issues
	// of Linear it proposes, which wait for the user on the board, and Unpublished the files its agent changed all the
	// same, which kamar does not publish.
	ReportOnly  bool                 `json:"report_only,omitempty"`
	Report      string               `json:"report,omitempty"`
	Issues      []factory.IssueDraft `json:"issues,omitempty"`
	Unpublished []string             `json:"unpublished,omitempty"`
	// Closed is what kamar did with the error the report investigated once the user picked an option of its decision,
	// and ClosedFailed what of it failed.
	Closed       string `json:"closed,omitempty"`
	ClosedFailed string `json:"closed_failed,omitempty"`
	// SecretsRead are the names of the secrets whose value its agent could read, SecretsHosted those it only had a marker
	// of, and SecretLeaks the requests that carried such a marker to a host that is not the secret's, which kamar cut.
	SecretsRead   []string           `json:"secrets_read,omitempty"`
	SecretsHosted []string           `json:"secrets_hosted,omitempty"`
	SecretLeaks   []secretproxy.Leak `json:"secret_leaks,omitempty"`
	// Unpushed says the task needs a person because kamar could not push its branch: publish_task pushes it again.
	Unpushed bool `json:"unpushed,omitempty"`
	// Unopened says GitHub failed as kamar opened its pull request, which it lacks: publish_task opens it.
	Unopened bool `json:"unopened,omitempty"`
}

// What a task that ended lacks because kamar could not publish it.
const (
	LacksPull   = "pull"
	LacksBranch = "branch"
)

// Lacks is what a task that ended lacks on GitHub and publish_task gives it: its pull request, or its branch when kamar
// could not push it; nothing for one that lacks neither.
func (s *Server) Lacks(t store.Task) string {
	opening := reason.Is(t.Error, reason.Publishing)
	if t.State == store.Done && opening && t.PRURL == "" {
		return LacksPull
	}
	if t.State != store.NeedsHuman || !opening && !reason.Is(t.Error, reason.UpdatingPull) {
		return ""
	}
	if len(t.Report) == 0 {
		// A list has no report, and only it says whether the push failed.
		whole, err := s.Store.Get(t.ID)
		if err != nil {
			return ""
		}
		t = whole
	}
	switch r, _ := report(t); {
	case r.Unpushed != nil:
		return LacksBranch
	case opening && t.PRURL == "":
		return LacksPull
	}
	return ""
}

// learnedView is a note a task learned and what came of it: kept, written in the brain at path by kamar on its own
// once the reviewer of the notes approved it; dropped by that reviewer for reason; waiting on proposal, reason saying
// why, for that reviewer or, with review_notes off, for the user, who then accepted or rejected it; or, before kamar
// settled it, approved by the reviewer or proposed.
type learnedView struct {
	Task        string `json:"task,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Shelf       string `json:"shelf,omitempty"`
	Outcome     string `json:"outcome"`
	Reason      string `json:"reason,omitempty"`
	Why         string `json:"why,omitempty"`
	Path        string `json:"path,omitempty"`
	Proposal    string `json:"proposal,omitempty"`
	// Stale says kamar's check of the brain found the note it kept out of date since.
	Stale bool `json:"stale,omitempty"`
	// forUser says the note, when it waits, waits for the user rather than for the reviewer of the notes.
	forUser bool
}

// learned is what came of the notes a task learned, as kamar settled them, or as its report has them before.
func (s *Server) learned(t store.Task, r factory.Report) []learnedView {
	var out []learnedView
	settled, _ := s.Store.LearnedOf(t.ID)
	seen := map[string]bool{}
	for _, n := range settled {
		seen[n.Name] = true
		out = append(out, learnedView{Name: n.Name, Description: n.Description, Shelf: n.Shelf, Outcome: n.Outcome, Reason: n.Reason,
			Why: n.Why, Path: n.Path, Proposal: n.Proposal, Stale: !n.Stale.IsZero(), forUser: !s.Config.Get().ReviewsNotes() || n.Reason == memory.Defect})
	}
	for _, l := range r.Learned {
		stem, err := memory.Stem(strings.TrimSpace(l.Name))
		if err != nil || seen[stem] {
			continue
		}
		v := learnedView{Name: stem, Description: l.Description, Outcome: "proposed"}
		if l.Everywhere {
			v.Shelf = "me"
		}
		for _, vd := range r.NoteVerdicts {
			if vd.Name == strings.TrimSpace(l.Name) {
				v.Outcome, v.Reason, v.Why = "approved", vd.Reason, vd.Why
				if !vd.Keep {
					v.Outcome = store.NoteDropped
				}
				break
			}
		}
		out = append(out, v)
	}
	return out
}

// said is what kamar and what the user told the agent that started a round, of told.
func said(told string, byKamar bool) (kamar, user string) {
	for _, v := range store.Voices(told, byKamar) {
		to := &user
		if v.By == store.ByKamar {
			to = &kamar
		}
		if *to != "" {
			*to += "\n\n"
		}
		*to += v.Text
	}
	return kamar, user
}

type roundView struct {
	Number int `json:"number"`
	// Machine is the computer that ran it, "server" for kamar's server.
	Machine          string      `json:"machine,omitempty"`
	AgentSaid        string      `json:"agent_said,omitempty"`
	AgentStopped     string      `json:"agent_stopped,omitempty"`
	Turns            int         `json:"turns"`
	CommittedByKamar bool        `json:"committed_by_kamar,omitempty"`
	Gates            []gateView  `json:"gates,omitempty"`
	Review           *reviewView `json:"review,omitempty"`
	// KamarSaid is what kamar itself told the agent that started the round, as that its CI failed, and UserSaid what the
	// user did, which may come after it; AgentAsked is what it asked the user at its end.
	KamarSaid  string `json:"kamar_said,omitempty"`
	UserSaid   string `json:"user_said,omitempty"`
	AgentAsked string `json:"agent_asked,omitempty"`
	// QuestionUnread is why kamar could not take the decision the agent asked for: it sent the agent back to write it
	// again or, the second time, asked it in AgentAsked as well as it could.
	QuestionUnread string `json:"question_unread,omitempty"`
	// Verified is what the agent says it ran to try its change end to end, and what it saw.
	Verified string `json:"verified,omitempty"`
	// Tried says the agent had a turn to try its change end to end; Evidence is what it left to show it, and
	// EvidenceDropped what kamar did not keep of it, and why, and EvidenceFlattened what it moved out of a subfolder or renamed.
	Tried bool `json:"tried,omitempty"`
	// TrialStands says nothing that may run changed since the commit in Review's Since, so that the trial of then stands;
	// not when there was none.
	TrialStands       bool           `json:"trial_stands,omitempty"`
	Evidence          []evidenceView `json:"evidence,omitempty"`
	EvidenceDropped   []string       `json:"evidence_dropped,omitempty"`
	EvidenceFlattened []string       `json:"evidence_flattened,omitempty"`
	// Cut says the round was cut short before it ended, as when the computer running it stopped.
	Cut bool `json:"cut,omitempty"`
	// Proofs is the agent's evidence map, each point of when the task is done with the files that show it or why it
	// could not, and Unproven what kamar found it lacks, which sent the round back to the agent without a review.
	Proofs   []factory.Proof `json:"proofs,omitempty"`
	Unproven []string        `json:"unproven,omitempty"`
	// Work is the agent's work map, each point of what the task says to do with where its change does it or why not;
	// Removes is what it says its change removes, each with why, and RemovesNothing that it says it removes nothing;
	// Undone is what kamar found they lack, which sent the round back to the agent without a review.
	Work           []factory.WorkPoint `json:"work,omitempty"`
	Removes        []string            `json:"removes,omitempty"`
	RemovesNothing bool                `json:"removes_nothing,omitempty"`
	Undone         []string            `json:"undone,omitempty"`
	// Started, Worked, TriedAt and Ended are when the round started, its agent finished, its trial did and it ended,
	// when kamar kept them.
	Started *time.Time `json:"started,omitempty"`
	Worked  *time.Time `json:"worked,omitempty"`
	TriedAt *time.Time `json:"tried_at,omitempty"`
	Ended   *time.Time `json:"ended,omitempty"`
	// Harness is what each agent of the round ran with: the task's, its trial's, its reviewer's and, as confirm,
	// that of the second reading of what the reviewer found.
	Harness []harnessView `json:"harness,omitempty"`
}

// harnessView is what one agent of a round ran with: its model and effort, its tools, the uses denied it and the MCP
// servers it reached.
type harnessView struct {
	Agent  string   `json:"agent"`
	Model  string   `json:"model,omitempty"`
	Effort string   `json:"effort,omitempty"`
	Tools  []string `json:"tools,omitempty"`
	Denied []string `json:"denied,omitempty"`
	MCP    []string `json:"mcp,omitempty"`
	// MissingMCP are the user's MCP servers chosen for it that its computer does not have.
	MissingMCP []string `json:"missing_mcp,omitempty"`
	// UserSettings is the folder whose Claude Code settings, skills and plugins it loaded as the user's, and
	// OtherSettings says they are not those of the user's own sessions: the tasks run with another account.
	UserSettings  string `json:"user_settings,omitempty"`
	OtherSettings bool   `json:"other_settings,omitempty"`
}

// harnessOf is what the agents of a round ran with, of those kamar kept it of.
func harnessOf(rd factory.Round) []harnessView {
	runs := []agent.Result{rd.Agent}
	if rd.Trial != nil {
		runs = append(runs, *rd.Trial)
	}
	if rd.Review != nil {
		runs = append(runs, rd.Review.Agent)
		if rd.Review.Confirm != nil {
			// It runs as the reviewer, but with only what reads and none of the user's MCP servers.
			second := *rd.Review.Confirm
			second.Agent, second.MissingMCP = "confirm", nil
			runs = append(runs, second)
		}
	}
	var out []harnessView
	for _, r := range runs {
		if r.Agent == "" || r.Model == "" && len(r.Tools) == 0 {
			continue
		}
		out = append(out, harnessView{Agent: r.Agent, Model: r.Model, Effort: r.Effort, Tools: r.Tools, Denied: r.Denied, MCP: r.MCP, MissingMCP: r.MissingMCP,
			UserSettings: r.UserSettings, OtherSettings: r.OtherSettings})
	}
	return out
}

// evidenceView is a file of a round's evidence, with where a paired device reads it.
type evidenceView struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
	URL  string `json:"url"`
}

// evidence is what kamar keeps of a round's evidence here, as its trial left it or as the computer that ran it sent it.
func (s *Server) evidence(id string, round int) []evidenceView {
	if s.Data == "" {
		return nil
	}
	address := ""
	if s.Address != nil {
		address = strings.TrimRight(s.Address(), "/")
	}
	kept := factory.KeptEvidence(factory.EvidenceDir(s.Data, id, round))
	out := make([]evidenceView, 0, len(kept))
	for _, f := range kept {
		out = append(out, evidenceView{Name: f.Name, Kind: f.Kind, Size: f.Size,
			URL: fmt.Sprintf("%s/api/tasks/%s/evidence/%d/%s", address, id, round, f.Name)})
	}
	return out
}

type gateView struct {
	Name string `json:"name"`
	// Command is what a round of get_task ran, which its repository may no longer have.
	Command  string `json:"command,omitempty"`
	Passed   bool   `json:"passed"`
	TimedOut bool   `json:"timed_out,omitempty"`
	Output   string `json:"output,omitempty"`
	// Flaky says it failed, then passed when kamar ran it again on the same change.
	Flaky bool `json:"flaky,omitempty"`
	// Skipped says why it did not run: the change touched none of its paths. It counts as passed.
	Skipped string   `json:"skipped,omitempty"`
	Paths   []string `json:"paths,omitempty"`
}

// taskAfterDeploy is something left to do once a task's change is deployed, with the repository and the item that
// check_release_item takes for it once it merged.
type taskAfterDeploy struct {
	What string `json:"what"`
	Why  string `json:"why,omitempty"`
	Repo string `json:"repo,omitempty"`
	Item string `json:"item,omitempty"`
}

type reviewView struct {
	Approved bool              `json:"approved"`
	Summary  string            `json:"summary"`
	Findings []factory.Finding `json:"findings,omitempty"`
	Problem  string            `json:"problem,omitempty"`
	At       *time.Time        `json:"at,omitempty"`
	// Decisions are the decisions of the user's brain the reviewer judged the change against.
	Decisions []string `json:"decisions,omitempty"`
	// Since is the commit an earlier review had approved, when this one judged only what changed since.
	Since string `json:"since,omitempty"`
}

// resumeOf is how to go on with a task's agent in Claude Code by hand: in its worktree, with its latest session, on
// the computer that has both, which one the user moved, and has not run elsewhere yet, left behind.
func resumeOf(t store.Task, r factory.Report) (command, on string) {
	session := r.LeftSession()
	if session == "" || r.Worktree.Dir == "" {
		return "", ""
	}
	on = cmp.Or(t.RanOn, store.MachineKey(t.Machine))
	return "cd '" + strings.ReplaceAll(r.Worktree.Dir, "'", `'\''`) + "' && claude --resume " + session, on
}

func getTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID    string `json:"id"`
		Short bool   `json:"short"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	if a.Short {
		return s.short(ctx, t), nil
	}
	v := taskView{taskLine: s.taskLine(ctx, t), Source: t.Source, Base: t.Base, Asked: t.Text, ReportOnly: t.ReportOnly}
	for _, g := range t.GatesNow(s.Config.Get().GatesOf) {
		v.Gates = append(v.Gates, g.Name+": "+g.Command)
	}
	if t.State == store.Running {
		if v.Overlaps, err = watch.OverlapsOf(s.Store, s.repoOf(ctx, t.Source), t); err != nil {
			return nil, err
		}
	}
	r, ok := report(t)
	v.CanGoOn = goesOn(t, r, ok, s.prState(t))
	if !ok {
		return v, nil
	}
	left, err := s.Store.AfterDeployOf(t.ID)
	if err != nil {
		return nil, err
	}
	// A change that will not go in is never deployed: its pull request closed, or its task was cancelled with none open.
	dropped := v.PRState == "closed" || t.State == store.Cancelled && v.PRState != "open" && v.PRState != "draft"
	for _, d := range left {
		if dropped && d.Repo == "" {
			continue
		}
		one := taskAfterDeploy{What: d.What, Why: d.Why, Repo: d.Repo}
		if d.Repo != "" {
			one.Item = leftOf(d).Item
		}
		v.AfterDeploy = append(v.AfterDeploy, one)
	}
	v.Commits, v.Changes, v.Worktree, v.Branch = r.Commits, r.DiffStat, r.Worktree.Dir, r.Worktree.Branch
	v.Report, v.Issues, v.Unpublished = r.Written, r.Issues, r.Unpublished
	v.Closed, v.ClosedFailed = r.Closed, r.ClosedFailed
	v.Unheard = store.SaidByUser(r.Unheard)
	v.SecretsRead, v.SecretsHosted, v.SecretLeaks = r.ReadSecrets, r.HostedSecrets, r.Leaks
	// A task cancelled after its push failed has no branch to push again.
	v.Unpushed = r.Unpushed != nil && t.State == store.NeedsHuman
	v.Unopened = s.Lacks(t) == LacksPull
	var byKamar map[int]bool
	if replies, err := s.Store.RepliesOf(t.ID); err == nil {
		byKamar = metrics.ByKamar(r.Rounds, replies)
		if c := metrics.CostOf(metrics.Input{Task: t, Replies: replies}); len(c.Parts) > 0 {
			v.Cost, v.CostNote = &c, metrics.CostNote
		}
	}
	v.Resume, v.ResumeOn = resumeOf(t, r)
	if r.Setup != nil {
		v.Setup = &gateView{Name: "setup", Passed: r.Setup.OK, TimedOut: r.Setup.TimedOut}
		if !r.Setup.OK {
			v.Setup.Output = tail(r.Setup.Output, 2000)
		}
	}
	if n := r.Judged().Number; n != r.Last().Number {
		v.JudgedRound = n
	}
	for i, rd := range r.Rounds {
		byItself, byUser := said(rd.Told, byKamar[i])
		rv := roundView{Number: rd.Number, Machine: rd.Machine, AgentSaid: strings.TrimSpace(rd.Agent.Text), Turns: rd.Agent.Turns, CommittedByKamar: rd.CommittedBy,
			KamarSaid: byItself, UserSaid: byUser, AgentAsked: rd.Asked, QuestionUnread: rd.UnreadWhy, Verified: rd.Verified, Tried: rd.Tried, TrialStands: r.TrialStands(i), EvidenceDropped: rd.Dropped, EvidenceFlattened: rd.Flattened,
			Cut: rd.Cut && t.State != store.Running, Proofs: rd.Proofs, Unproven: rd.Unproven,
			Work: rd.Work, Removes: rd.Removes, RemovesNothing: rd.RemovesNothing, Undone: rd.Undone,
			Started: at(rd.Started), Worked: at(rd.Worked), TriedAt: at(rd.TriedAt), Ended: at(rd.Ended), Harness: harnessOf(rd)}
		if rd.Tried || len(rd.Evidence) > 0 {
			rv.Evidence = s.evidence(t.ID, rd.Number)
		}
		if rd.Agent.IsError {
			rv.AgentStopped = rd.Agent.Subtype
		}
		for _, g := range rd.Gates {
			gv := gateView{Name: g.Gate.Name, Command: strings.TrimSpace(g.Gate.Command), Passed: g.OK, TimedOut: g.TimedOut, Flaky: g.Flaky, Skipped: g.Skipped, Paths: g.Gate.Paths}
			if !g.OK {
				gv.Output = tail(g.Output, 2000)
			}
			rv.Gates = append(rv.Gates, gv)
		}
		if rev := rd.Review; rev != nil {
			rv.Review = &reviewView{Approved: rev.Approved() && !rev.Unfinished(), Summary: rev.Summary, Findings: rev.Findings, Problem: rev.Problem(), At: at(rev.At), Decisions: rev.Decisions, Since: rev.Since}
		}
		v.Rounds = append(v.Rounds, rv)
	}
	v.Notes = s.learned(t, r)
	return v, nil
}

func addTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo    string   `json:"repo"`
		Task    string   `json:"task"`
		Base    string   `json:"base"`
		PR      *bool    `json:"pr"`
		Report  bool     `json:"report"`
		Machine *string  `json:"machine"`
		Start   bool     `json:"start"`
		Issue   string   `json:"issue"`
		Kind    string   `json:"kind"`
		Mode    string   `json:"start_mode"`
		After   []string `json:"after"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	mode, err := store.ParseStart(a.Mode)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(a.Task) == "" {
		return nil, errors.New("say what to do in task")
	}
	if a.Report && a.PR != nil && *a.PR {
		return nil, errors.New("a report opens no pull request: its task changes nothing; leave out pr, or report if the task is to change code")
	}
	if a.Report && a.Issue != "" {
		return nil, fmt.Errorf("a report does not carry out an issue: name %s in the task's text and leave out issue, or leave out report if the task is to do it", a.Issue)
	}
	if a.Issue != "" && !issueRef.MatchString(a.Issue) {
		return nil, fmt.Errorf("issue is a Linear identifier, such as ENG-123, or a GitHub issue as owner/name#123, not %q", a.Issue)
	}
	if a.Kind != "linear" && s.Store.IsOwn(a.Issue) {
		return nil, fmt.Errorf("kamar keeps an issue of its own called %s, which start_issue starts; if you mean the one Linear calls the same, say it with kind linear", a.Issue)
	}
	machine := s.Config.Get().Machine
	if a.Machine != nil {
		if machine, err = s.Machine(*a.Machine); err != nil {
			return nil, err
		}
	}
	r, err := s.configured(ctx, a.Repo)
	if err != nil {
		return nil, err
	}
	if machine, err = s.Store.PlaceFor(machine, a.Machine != nil, r.Source); err != nil {
		return nil, err
	}
	base := a.Base
	if base == "" {
		base = r.Base
	}
	wantsPR := a.PR == nil || *a.PR
	if a.PR == nil && s.GitHub != nil && !s.GitHub() {
		wantsPR = false
	}
	checks := gates.Parse(r.Gates)
	if a.Report {
		wantsPR, checks = false, nil
	}
	t, err := s.Store.Add(store.Task{Source: r.Source, Base: base, Text: strings.TrimSpace(a.Task), Gates: checks,
		WantsPR: wantsPR, ReportOnly: a.Report, Machine: machine, Placed: true, Issue: a.Issue, Start: mode, After: a.After,
		State: map[bool]store.State{true: store.Queued, false: store.Backlog}[a.Start]})
	if err != nil {
		return nil, err
	}
	if session := s.session(ctx); session != "" {
		if err := s.Store.Follow(session, store.FollowTask, t.ID); err != nil {
			return nil, err
		}
	}
	ahead := 0
	if tasks, err := s.Store.List(1000); err == nil {
		for _, q := range tasks {
			if q.State == store.Queued && q.ID != t.ID {
				ahead++
			}
		}
	}
	out := map[string]any{"id": t.ID, "state": t.State, "repo": s.repoOf(ctx, t.Source)}
	ends := ""
	if t.ReportOnly {
		out["report_only"], ends = true, "it ends with its agent's report, with no change nor pull request; "
	}
	if !a.Start && t.Start == store.Auto {
		// Nobody is there to read the overlaps when it starts.
		out["start_mode"], out["after"] = t.Start, t.After
		out["note"] = ends + "it starts on its own once the factory works alone and what it goes after is in; the user can start it before, from the app or with start_task " + t.ID
		return s.warned(ctx, t, watch.OverlapsInTurn, out), nil
	}
	if !a.Start {
		out["after"] = t.After
		out["note"] = ends + "it waits in the backlog until the user starts it, from the app or with start_task " + t.ID
		return out, nil
	}
	runs := "kamar serve runs it when an agent is free"
	if t.Machine == store.AnyMachine {
		runs = "the first computer that can take it runs it"
	}
	out["queued_ahead"], out["note"] = ahead, ends+runs+"; get_task "+t.ID+" says how it goes"+s.updating(t.Machine)
	return s.warned(ctx, t, watch.OverlapsAtStart, out), nil
}

// warned is out, the answer to starting a task or to adding one that starts on its own, with the other work on the files
// it is to touch, as of gives it, if any, for the user.
func (s *Server) warned(ctx context.Context, t store.Task, of func(*store.Store, string, store.Task) ([]factory.Overlap, error), out map[string]any) map[string]any {
	overlaps, err := of(s.Store, s.repoOf(ctx, t.Source), t)
	if err != nil || len(overlaps) == 0 {
		return out
	}
	out["overlaps"], out["warning"] = overlaps, overlapsWarning
	return out
}

const overlapsWarning = "other work touches the files this task names or changed already: tell the user, who may rather have it go after that"

func startTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID      string  `json:"id"`
		Machine *string `json:"machine"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	if !s.inScope(ctx, t.Source, "") {
		return nil, fmt.Errorf("%w: %s", store.ErrNotFound, a.ID)
	}
	machine := t.Machine
	if !t.Placed {
		machine = s.Config.Get().Machine
	}
	if a.Machine != nil {
		if machine, err = s.Machine(*a.Machine); err != nil {
			return nil, err
		}
	}
	if machine, err = s.Store.PlaceFor(machine, a.Machine != nil || t.Placed, t.Source); err != nil {
		return nil, err
	}
	if err := s.Store.Begin(t.ID, machine); err != nil {
		return nil, err
	}
	return s.warned(ctx, t, watch.OverlapsAtStart, map[string]any{"id": t.ID, "state": store.Queued, "machine": machine, "note": "get_task " + t.ID + " says how it goes" + s.updating(machine)}), nil
}

func unqueueTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	if !s.inScope(ctx, t.Source, "") {
		return nil, fmt.Errorf("%w: %s", store.ErrNotFound, a.ID)
	}
	if err := s.Store.BackToBacklog(t.ID); err != nil {
		return nil, err
	}
	if t, err = s.Store.Get(t.ID); err != nil {
		return nil, err
	}
	out := struct {
		taskLine
		Note string `json:"note"`
	}{s.taskLine(ctx, t), "it waits first in the backlog until the user starts it, from the app or with start_task " + t.ID}
	if out.StartsAlone {
		out.Note = "it waits first in the backlog, but the factory working alone takes manual tasks too (autostart.manual), so it starts again on its own: tell the user"
	}
	return out, nil
}

func setStart(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID    string    `json:"id"`
		Mode  *string   `json:"start_mode"`
		After *[]string `json:"after"`
		place
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.Before != "" && a.Below != "" {
		return nil, errBothSides
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	if !s.inScope(ctx, t.Source, "") {
		return nil, fmt.Errorf("%w: %s", store.ErrNotFound, a.ID)
	}
	if t.State != store.Backlog {
		return nil, fmt.Errorf("task %s is %s: only a task of the backlog says how it starts", t.ID, strings.ReplaceAll(string(t.State), "_", " "))
	}
	mode, after := t.Start, t.After
	if a.Mode != nil {
		if mode, err = store.ParseStart(*a.Mode); err != nil {
			return nil, err
		}
	}
	if a.After != nil {
		after = *a.After
	}
	if a.Mode != nil || a.After != nil {
		if err := s.Store.SetStart(t.ID, mode, after); err != nil {
			return nil, err
		}
	}
	if _, err := s.move(t.ID, a.place); err != nil {
		return nil, err
	}
	if t, err = s.Store.Get(t.ID); err != nil {
		return nil, err
	}
	return s.taskLine(ctx, t), nil
}

// place is where a call moves what waits to start: a task of the backlog or an open issue of kamar's own.
type place struct {
	Position *int   `json:"position"`
	Move     string `json:"move"`
	Before   string `json:"before"`
	Below    string `json:"below"`
}

var errBothSides = errors.New("say the one it goes before or the one it goes below, not both")

// move puts key, a task by its id or an issue by its reference, where to says among all that waits, and says whether to says a place.
func (s *Server) move(key string, to place) (bool, error) {
	if to.Before != "" && to.Below != "" {
		return false, errBothSides
	}
	beside := cmp.Or(to.Before, to.Below)
	if to.Move != "" || beside != "" {
		at, err := s.Store.PlaceOf(key)
		if err != nil {
			return false, err
		}
		index, ok := map[string]int{"top": 0, "up": at - 1, "down": at + 1, "bottom": math.MaxInt - 1}[to.Move]
		if beside != "" {
			other, isOwn := store.OwnRef(beside)
			if !isOwn {
				t, err := s.Store.Get(beside)
				if err != nil {
					return false, err
				}
				other = t.ID
			}
			if index, err = s.Store.PlaceOf(other); err != nil {
				return false, err
			}
			if index < 0 || other == key {
				return false, fmt.Errorf("%s is not in the backlog, or is the one to move", other)
			}
			// Taking it from ahead of the other leaves that one place up.
			if ok = true; at < index {
				index--
			}
			if to.Below != "" {
				index++
			}
		}
		if !ok {
			return false, fmt.Errorf("move %q: say top, up, down or bottom", to.Move)
		}
		to.Position = new(index + 1)
	}
	if to.Position == nil {
		return false, nil
	}
	return true, s.Store.Move(key, *to.Position-1)
}

// updating is what to say of a task for machine while that computer is paused, has no room on its disk or updates kamar, when it
// does: the task waits in its queue until then.
func (s *Server) updating(machine string) string {
	room := ""
	if r, err := s.Store.NoRoomOn(store.MachineKey(machine)); err == nil && r != nil {
		room = "; " + placeName(machine) + " has no room on its disk, " + r.Left() + ": this task waits in its queue until then"
	}
	if machine == "" {
		return room
	}
	ms, err := s.Store.Machines()
	if err != nil {
		return ""
	}
	if _, paused, err := s.Store.MachinePaused(machine, s.clock()); err == nil && paused {
		return "; " + machine + " is paused, so it starts no task: this one waits in its queue until it is resumed"
	}
	for _, m := range ms {
		if m.Name == machine && m.UpdatingNow(time.Now()) {
			return "; " + m.Name + " is updating kamar, so it takes no new tasks for now: this one waits in its queue and starts there once it is updated"
		}
	}
	return room
}

// waitsForPause says whether a queued task waits for its computer, which the user paused.
func (s *Server) waitsForPause(t store.Task) bool {
	if t.State != store.Queued || t.Machine == "" || t.Machine == store.AnyMachine {
		return false
	}
	_, paused, err := s.Store.MachinePaused(t.Machine, s.clock())
	return err == nil && paused
}

// waitsForRoom is why a queued task waits for room on the disk of its computer, or of those that could take it when any may
// run it; empty when it does not.
func (s *Server) waitsForRoom(t store.Task) string {
	if t.State != store.Queued {
		return ""
	}
	rooms, err := s.Store.NoRooms()
	if err != nil || len(rooms) == 0 {
		return ""
	}
	places, err := s.Store.Places(s.clock())
	if err != nil {
		return ""
	}
	if t.Machine == store.AnyMachine {
		anew := t.Moved()
		if !slices.ContainsFunc(places, func(p store.Place) bool { return p.On && p.TakesAny(t.Source) && p.Follows(t.RanOn, anew) }) &&
			queue.WaitsForAny(places, t.Source, t.RanOn, anew) == queue.WaitsRoom {
			return reason.AnyNoRoom.Text()
		}
		return ""
	}
	if !slices.ContainsFunc(places, func(p store.Place) bool { return p.Name == store.MachineKey(t.Machine) && p.NoRoom }) {
		return ""
	}
	if t.Machine == "" {
		return reason.ServerNoRoom.Text()
	}
	return reason.ComputerNoRoom.Text("name", t.Machine)
}

// staysWorker is the version of kamar on the computer a queued task moved to, when it is of before tasks changed
// computer, so that the task waits for it to be updated.
func (s *Server) staysWorker(t store.Task) string {
	if t.State != store.Queued || !t.Moved() || t.Machine == "" || t.Machine == store.AnyMachine {
		return ""
	}
	v, _, _ := s.Store.Flag(store.StaysWorker(t.Machine))
	return v
}

func editTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID   string `json:"id"`
		Task string `json:"task"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	text := strings.TrimSpace(a.Task)
	if text == "" {
		return nil, errors.New("say what the task asks")
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	if !s.inScope(ctx, t.Source, "") {
		return nil, fmt.Errorf("%w: %s", store.ErrNotFound, a.ID)
	}
	if err := s.Store.SetText(t.ID, text); err != nil {
		return nil, err
	}
	if t, err = s.Store.Get(t.ID); err != nil {
		return nil, err
	}
	return s.taskLine(ctx, t), nil
}

// machineArg is how the tools take where a task runs.
const machineArg = "Where it runs: \"server\" for kamar's server, the name of one of the user's computers, or \"any\" for the first " +
	"of them, in the user's order, that is on, has a free slot and takes the task's repository."

// setMachine changes where a task runs, whatever it is doing.
func setMachine(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID      string `json:"id"`
		Machine string `json:"machine"`
		Stop    *bool  `json:"stop"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if strings.TrimSpace(a.Machine) == "" {
		return nil, errors.New("say where it runs in machine: \"server\", one of the user's computers, or \"any\"")
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	if !s.inScope(ctx, t.Source, "") {
		return nil, fmt.Errorf("%w: %s", store.ErrNotFound, a.ID)
	}
	machine, err := s.Machine(a.Machine)
	if err != nil {
		return nil, err
	}
	if err := s.Store.CheckTakes(machine, t.Source); err != nil {
		return nil, err
	}
	if state := s.prState(t); t.State == store.Done && (state == "merged" || state == "closed") {
		return nil, fmt.Errorf("task %s is done and its pull request is %s: it runs no more", t.ID, state)
	}
	stopping := false
	if a.Stop != nil && !*a.Stop {
		err = s.Store.ChangeMachineOfIdle(t.ID, machine)
	} else {
		stopping, err = s.Store.ChangeMachine(t.ID, machine)
	}
	if err != nil {
		return nil, err
	}
	if t, err = s.Store.Get(t.ID); err != nil {
		return nil, err
	}
	where := machine
	switch machine {
	case "":
		where = "kamar's server"
	case store.AnyMachine:
		where = "the first computer that can take it"
	}
	note := "it runs on " + where
	switch {
	case stopping:
		note = "it is being stopped, and goes back to the queue to run on " + where
	case t.State == store.Running && t.Next != "":
		note = "it goes on where it is, and its next round runs on " + where
	case t.State != store.Backlog && t.State != store.Queued && t.State != store.Running:
		note = "its next round runs on " + where
	}
	note += startsAnew(t, machine)
	return map[string]any{"id": t.ID, "state": s.taskLine(ctx, t).State, "machine": store.MachineKey(machine), "note": note + s.updating(machine)}, nil
}

// workedOn is the computer that has what a task did so far, as store.MachineKey names it, or nothing while it did none.
func workedOn(t store.Task) string {
	if r, ok := outline(t); t.State == store.Running || ok && len(r.Rounds) > 0 {
		// Where it was moved has nothing of it until an agent starts there.
		return cmp.Or(r.LeftOn(), t.RanOn)
	}
	return ""
}

// startsAnew says, for a task that worked on another computer than machine, where it is to run now, and published
// nothing, that it starts from the beginning there, or from what it did there before.
func startsAnew(t store.Task, machine string) string {
	had := workedOn(t)
	if t.PRURL != "" || had == "" || had == store.MachineKey(machine) {
		return ""
	}
	if had == store.ServerMachine {
		had = "kamar's server"
	}
	if machine == store.AnyMachine {
		return ", from the start if that is not " + had + ", as nothing of it is published"
	}
	if r, ok := report(t); ok && slices.ContainsFunc(r.Rounds, func(rd factory.Round) bool { return rd.Machine == store.MachineKey(machine) }) {
		return ", from what it did there before, as nothing of it is published: what it did since stays on " + had
	}
	return ", from the start, as nothing of it is published: what it did so far stays on " + had
}

// Machine reads where a task is to run: "" or "server" for kamar's server, "any" for any computer, or the name of one
// of the user's computers that kamar knows.
func (s *Server) Machine(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.EqualFold(name, "server") {
		return "", nil
	}
	if strings.EqualFold(name, store.AnyMachine) {
		return store.AnyMachine, nil
	}
	ms, err := s.Store.Machines()
	if err != nil {
		return "", err
	}
	var names []string
	for _, m := range ms {
		if strings.EqualFold(m.Name, name) {
			if !m.Worker() {
				return "", fmt.Errorf("%s takes no tasks: it is connected for Claude Code's sessions, and runs no kamar worker", m.Name)
			}
			return m.Name, nil
		}
		if m.Worker() {
			names = append(names, m.Name)
		}
	}
	if len(names) == 0 {
		return "", fmt.Errorf("kamar knows no computer named %q: none has connected yet, so tasks run on its server", name)
	}
	return "", fmt.Errorf("kamar knows no computer named %q; it knows %s", name, strings.Join(names, ", "))
}

func cancelTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if len([]rune(a.Reason)) > store.MaxStopReason {
		return nil, fmt.Errorf("the reason is too long: keep it under %d characters", store.MaxStopReason)
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	stopping, err := s.Store.Cancel(t.ID, s.stopper(ctx, a.Reason))
	if err != nil {
		return nil, err
	}
	if stopping {
		return map[string]any{"id": t.ID, "state": "stopping", "note": "the kamar that runs it stops its agent within seconds"}, nil
	}
	return map[string]any{"id": t.ID, "state": store.Cancelled}, nil
}

func answerTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID     string `json:"id"`
		Answer string `json:"answer"`
		Option int    `json:"option"`
		Note   string `json:"note"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	a.Answer, a.Note = strings.TrimSpace(a.Answer), strings.TrimSpace(a.Note)
	switch {
	case a.Option != 0 && a.Answer != "":
		return nil, errors.New("give the option the user picked or their answer in words, not both: what they add to an option goes in note")
	case a.Option != 0 && (a.Option < 1 || a.Option > 4):
		return nil, fmt.Errorf("option %d is not one of a decision's: they go from 1 to 4", a.Option)
	case a.Option == 0 && a.Note != "":
		return nil, errors.New("a note goes with an option: without one, say it all in answer")
	case a.Option == 0 && a.Answer == "":
		return nil, errors.New("say in answer what to tell the task's agent, or in option which of its decision's options the user picked")
	case len(a.Answer) > 20000 || len(a.Note) > 20000:
		return nil, errors.New("the answer is too long: keep it under 20000 characters")
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	if !s.inScope(ctx, t.Source, "") {
		return nil, fmt.Errorf("%w: %s", store.ErrNotFound, a.ID)
	}
	r, _ := report(t)
	if a.Option != 0 {
		return s.choose(ctx, t, r, a.Option, a.Note)
	}
	if t.State == store.Running {
		return s.sayTo(ctx, t, a.Answer)
	}
	return s.goOn(ctx, t, r, a.Answer)
}

// choose does what the option n of the decision a task waits on says, with what the user adds in note.
func (s *Server) choose(ctx context.Context, t store.Task, r factory.Report, n int, note string) (any, error) {
	d := r.Decision
	switch {
	case d == nil:
		return nil, fmt.Errorf("task %s waits on no decision: pass the user's answer in words", t.ID)
	case t.State != store.Waiting && t.State != store.NeedsHuman:
		return nil, fmt.Errorf("task %s is %s: its decision no longer waits for the user", t.ID, strings.ReplaceAll(string(t.State), "_", " "))
	case n > len(d.Options):
		return nil, fmt.Errorf("task %s's decision has %d options: pick one from 1 to %d", t.ID, len(d.Options), len(d.Options))
	}
	o := d.Options[n-1]
	if note != "" && o.Do != "" && o.Do != factory.DoGoOn && o.Do != factory.DoFix {
		return nil, fmt.Errorf("option %d, %q, has no agent go on, so a note would reach nobody: pick it without one", n, o.Label)
	}
	if o.Closes() {
		return s.closeError(ctx, t, r, o, note)
	}
	switch o.Do {
	case "", factory.DoGoOn:
		out, err := s.goOn(ctx, t, r, d.Chosen(n, note))
		if m, ok := out.(map[string]any); ok {
			m["chose"] = o.Label
		}
		return out, err
	case factory.DoPublish:
		return publishTask(ctx, s, json.RawMessage(fmt.Sprintf(`{"id":%q}`, t.ID)))
	case factory.DoLook:
		resume, on := resumeOf(t, r)
		out := map[string]any{"id": t.ID, "state": t.State, "chose": o.Label,
			"note": "the task waits as it is; its agent goes on only with what the user tells it with answer_task"}
		if resume != "" {
			out["resume"], out["resume_on"] = resume, on
		}
		return out, nil
	case factory.DoCancel:
		if err := s.Store.Drop(t.ID, s.stopper(ctx, "")); err != nil {
			return nil, err
		}
		return map[string]any{"id": t.ID, "state": store.Cancelled, "chose": o.Label}, nil
	}
	return nil, fmt.Errorf("option %d of task %s does what kamar does not know: %s", n, t.ID, o.Do)
}

// sayTo passes what the user says, or kamar itself when AsKamar says so, to the agent of a running task, which reads it as
// it works, without stopping it.
func (s *Server) sayTo(ctx context.Context, t store.Task, say string) (any, error) {
	var seq int64
	if byKamar(ctx) {
		var told bool
		var err error
		if seq, told, err = s.Store.TellTaskForKamar(t.ID, say); err != nil {
			return nil, err
		} else if !told {
			return nil, fmt.Errorf("%w: task %s ended meanwhile", store.ErrBusy, t.ID)
		}
	} else {
		m, err := s.Store.SayToTask(t.ID, say)
		if err != nil {
			return nil, err
		}
		seq = m.Seq
	}
	return map[string]any{"id": t.ID, "state": store.Running, "message": seq,
		"note": "its agent reads it as it works, and goes on with it in mind"}, nil
}

// goOn has the agent of a task go on with what the user says, or kamar itself when AsKamar says so.
func (s *Server) goOn(ctx context.Context, t store.Task, r factory.Report, say string) (any, error) {
	if err := canGoOn(t, r, s.prState(t)); err != nil {
		return nil, err
	}
	answer := s.Store.Answer
	if byKamar(ctx) {
		answer = s.Store.GoOnForKamar
	}
	if err := answer(t.ID, say); err != nil {
		return nil, err
	}
	t, err := s.Store.Get(t.ID)
	if err != nil {
		return nil, err
	}
	how, where := "its agent goes on where it was, on ", "kamar's server"
	switch {
	case t.Machine == store.AnyMachine:
		how, where = "it goes on on ", "the first computer that can take it"
	case t.Machine != "":
		where = t.Machine + ", when it is on"
	}
	if had := cmp.Or(r.LeftOn(), t.RanOn); t.Machine != store.AnyMachine && had != "" && had != store.MachineKey(t.Machine) {
		how = "it goes on with a new agent on "
	}
	return map[string]any{"id": t.ID, "state": store.Queued, "machine": t.Machine,
		"note": how + where + "; get_task " + t.ID + " says how it goes"}, nil
}

// goesOn says whether a task can go on with what the user says. One with no report, ok false, as when its computer went
// off before it said anything, does where the user moved it.
func goesOn(t store.Task, r factory.Report, ok bool, prState string) bool {
	return (ok || t.Next != "") && canGoOn(t, r, prState) == nil
}

// GoesOn says whether the agent of a task that waits for an answer or ended short can go on, as answer_task takes it, from
// what lists have of its report.
func GoesOn(t store.Task) bool {
	r, ok := outline(t)
	return goesOn(t, r, ok, "")
}

// canGoOn says why the agent of a task cannot go on with what the user says, or nothing when it can: the task ended
// short, even cut before its first round ended, and its agent left a session and a worktree, which it goes on in on
// the computer that has them; or its planner did not make its task yet, and makes it again with what the user says.
func canGoOn(t store.Task, r factory.Report, prState string) error {
	switch t.State {
	case store.Waiting, store.NeedsHuman, store.NotDone, store.Failed, store.Cancelled:
	case store.Done:
		// A done task goes on with the user's review until its pull request is merged or closed.
		if prState == "merged" || prState == "closed" {
			return newTask(NewTaskClosed, fmt.Errorf("task %s is done and its pull request is %s: more work on it is a new task", t.ID, prState))
		}
	default:
		return fmt.Errorf("task %s is %s: only a task that waits for an answer or ended short can go on", t.ID, strings.ReplaceAll(string(t.State), "_", " "))
	}
	switch {
	case t.Next != "" && t.RanOn != "":
		// The user moved it: a new agent goes on there, from what it published.
		return nil
	case r.Lost != "":
		return newTask(NewTaskLost, fmt.Errorf("task %s cannot go on: %s, so a new task is the way", t.ID, r.Lost))
	case t.Plan && len(r.Rounds) == 0 && !r.Plan.Ready():
		// Its planner makes the task again with what the user says.
		return nil
	case r.Worktree.Dir == "":
		return newTask(NewTaskNoWorktree, fmt.Errorf("task %s has no agent to go on: it never got to work, as it ended before it had a worktree, so a new task is the way", t.ID))
	case r.NeedsHuman && agent.Said(r.Why):
		// Claude Code could not run, missing or signed out: once the user fixed it, the task starts again in its
		// worktree, or goes on in the session a round before left.
		return nil
	case r.NewAgent != nil:
		// Its new agent goes on in its session, or starts again when it left none.
		return nil
	case r.Session() == "":
		return newTask(NewTaskNoSession, fmt.Errorf("task %s has no agent to go on: it never got to work, as it ended before its agent started in its worktree, so a new task is the way", t.ID))
	}
	return nil
}

// ErrNewTask is what canGoOn says when no waiting lets the task go on, as when its worktree is gone: more work on it
// is a new task.
var ErrNewTask = errors.New("more work on the task is a new task")

// Why no waiting lets a task go on, as NewTaskWhy says it for the apps to word.
const (
	NewTaskClosed     = "closed"      // it is done and its pull request is merged or closed
	NewTaskLost       = "lost"        // it can no longer go on where it ran, as when its worktree is gone
	NewTaskNoWorktree = "no_worktree" // it ended before it had a worktree
	NewTaskNoSession  = "no_session"  // it ended before its agent started in its worktree
)

type newTaskError struct {
	error
	why string
}

func (e newTaskError) Unwrap() []error { return []error{e.error, ErrNewTask} }

func newTask(why string, err error) error { return newTaskError{err, why} }

// NewTaskWhy says why no waiting lets task t go on with what it is told, as one of the NewTask codes, or nothing when
// it can go on, or will once it ends.
func (s *Server) NewTaskWhy(t store.Task) string {
	r, _ := outline(t)
	var e newTaskError
	if errors.As(canGoOn(t, r, s.prState(t)), &e) {
		return e.why
	}
	return ""
}

// newTaskWords say each NewTask code in words, for get_pull.
var newTaskWords = map[string]string{
	NewTaskClosed:     "its task is done and its pull request closed",
	NewTaskLost:       "its task can no longer go on where it ran, as when its worktree is gone",
	NewTaskNoWorktree: "its task ended before it had a worktree",
	NewTaskNoSession:  "its task ended before its agent started in its worktree",
}

type proposalView struct {
	ID           string       `json:"id"`
	State        string       `json:"state"`
	Conversation string       `json:"conversation,omitempty"`
	Task         string       `json:"task,omitempty"`
	ReplacedBy   string       `json:"replaced_by,omitempty"`
	Why          string       `json:"why"`
	Created      *time.Time   `json:"created"`
	Decided      *time.Time   `json:"decided,omitempty"`
	Items        []itemDetail `json:"items"`
	// Todo is what is left to do with an approved one whose issues were not all created, which decide_proposal does not take.
	Todo string `json:"to_do,omitempty"`
}

type itemDetail struct {
	N int `json:"n"`
	// ForReviewer says the user does not decide it: a note the reviewer of the notes settles, whatever becomes of the rest.
	ForReviewer bool `json:"for_reviewer,omitempty"`
	store.Item
}

func (s *Server) proposal(ctx context.Context, id string) (store.Proposal, error) {
	p, err := s.Store.GetProposal(strings.TrimSpace(id))
	if err != nil {
		return p, err
	}
	if !s.proposalInScope(ctx, p) {
		return p, fmt.Errorf("no such proposal: %s", id)
	}
	return p, nil
}

func (s *Server) viewProposal(p store.Proposal) proposalView {
	v := proposalView{ID: p.ID, State: string(p.State), Conversation: p.Conversation, Task: p.Task, ReplacedBy: p.ReplacedBy,
		Why: p.Why, Created: at(p.Created), Decided: at(p.Decided), Items: []itemDetail{}}
	for i, it := range p.Items {
		it.Source = ""
		v.Items = append(v.Items, itemDetail{N: i + 1, ForReviewer: strange.ForReviewer(s.Config.Get(), p, it), Item: it})
	}
	if p.Back() {
		v.Todo = todoMissing
	}
	return v
}

func getProposal(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	p, err := s.proposal(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	return s.viewProposal(p), nil
}

func decideProposal(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID       string `json:"id"`
		Decision string `json:"decision"`
		Items    []int  `json:"items"`
		Start    bool   `json:"start"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if s.Decide == nil {
		return nil, errors.New("this kamar cannot decide proposals here: decide it in kamar's app")
	}
	p, err := s.proposal(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if p.Back() {
		return nil, fmt.Errorf("proposal %s is %s", p.ID, todoMissing)
	}
	var keep []int
	switch a.Decision {
	case "approve":
		keep = slices.Clone(a.Items)
		if len(keep) == 0 {
			for i := range p.Items {
				keep = append(keep, i+1)
			}
		}
		slices.Sort(keep)
		keep = slices.Compact(keep)
	case "reject":
		if len(a.Items) > 0 {
			return nil, errors.New("a rejected proposal runs none of its items: to keep only some, approve those")
		}
	default:
		return nil, errors.New("decision is approve or reject")
	}
	decided, err := s.Decide(store.WithStopper(ctx, s.stopper(ctx, "")), p.ID, keep, a.Start)
	if err != nil {
		return nil, err
	}
	v := s.viewProposal(decided)
	for i := range v.Items {
		if v.Items[i].Kind == store.ItemNote || v.Items[i].Kind == store.ItemIssue {
			v.Items[i].Note = ""
		}
	}
	return v, nil
}

func publishTask(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if s.Publish == nil {
		return nil, errors.New("this kamar cannot publish: it has no way to reach GitHub")
	}
	t, err := s.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	pr, err := s.Publish(ctx, t)
	var away store.Elsewhere
	if errors.As(err, &away) {
		return s.publishedElsewhere(ctx, t, away.Machine)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": t.ID, "pr": pr.Number, "url": pr.URL}, nil
}

// publishWait is how long publish_task waits for a computer that is on to open the pull request of a task it ran.
const publishWait = time.Minute

// publishedElsewhere waits a while for the computer that ran a task to open its pull request, or to push its branch when
// t, the task as it was before it was asked to, had one already, when that computer is on. It says how that stands: done,
// failed, or to be done once that computer is on.
func (s *Server) publishedElsewhere(ctx context.Context, t store.Task, machine string) (any, error) {
	on := false
	if ms, err := s.Store.Machines(); err == nil {
		for _, m := range ms {
			on = on || m.Name == machine && m.Online(s.clock())
		}
	}
	id, had := t.ID, t.PRURL != ""
	does, failed, tells := "opens the pull request", "open its pull request", "get_task "+id+" says when it is open"
	if had {
		does, failed, tells = "updates its pull request", "update its pull request", "get_task "+id+" says unpushed while it is not"
	}
	pending := map[string]any{"id": id, "machine": machine, "publishing": true,
		"note": "its branch is on " + machine + ", which is off: " + machine + " pushes it and " + does + " once it is on; " + tells}
	if !on {
		return pending, nil
	}
	pending["note"] = machine + " pushes its branch and " + does + "; " + tells
	wait := s.PublishWait
	if wait <= 0 {
		wait = publishWait
	}
	tick := time.NewTicker(min(wait/10, time.Second))
	defer tick.Stop()
	deadline := time.After(wait)
	for {
		select {
		case <-ctx.Done():
			return pending, nil
		case <-deadline:
			return pending, nil
		case <-tick.C:
		}
		t, err := s.Store.Get(id)
		if err != nil {
			return nil, err
		}
		if had && t.Publishing {
			continue
		}
		// A pull request there already says nothing of the push: only the report does, which keeps the mark of one that failed.
		r, _ := report(t)
		switch {
		case t.PRURL != "" && (!had || r.Unpushed == nil):
			return map[string]any{"id": t.ID, "pr": t.PRNumber, "url": t.PRURL, "machine": machine}, nil
		case !t.Publishing:
			return nil, fmt.Errorf("task %s: %s could not %s: %s", id, machine, failed, t.Error)
		}
	}
}

type pullLine struct {
	Pull        string     `json:"pull"`
	Title       string     `json:"title"`
	Author      string     `json:"author"`
	State       string     `json:"state"`
	Created     *time.Time `json:"created"`
	Merged      *time.Time `json:"merged,omitempty"`
	URL         string     `json:"url"`
	HeadSHA     string     `json:"head_sha"`
	Task        string     `json:"task,omitempty"`
	Files       int        `json:"files"`
	Additions   int        `json:"additions"`
	Deletions   int        `json:"deletions"`
	Overlaps    []int      `json:"overlaps_with,omitempty"`
	BriefStatus string     `json:"brief_status"`
	BriefAsked  bool       `json:"brief_asked,omitempty"`
	Brief       *briefLine `json:"brief,omitempty"`
	// AutoMerge, on an open pull request of one of kamar's tasks, says whether kamar merges it by itself, and if not,
	// what it misses; MergedAlone, on a merged one, that kamar merged it with nobody asking.
	AutoMerge   *watch.Verdict `json:"automerge,omitempty"`
	MergedAlone bool           `json:"merged_alone,omitempty"`
	// WaitsTurn, on an open one of a task, says it has to catch up with its base and waits for its turn, behind which one.
	WaitsTurn *watch.Waiting `json:"waits_turn,omitempty"`
	// RevertedBy, on one kamar merged by itself, is the pull request that undoes it; Reverts, on that one, the one it
	// undoes.
	RevertedBy int `json:"reverted_by,omitempty"`
	Reverts    int `json:"reverts,omitempty"`
}

// undoing says, of a pull request, whether kamar merged it by itself and which pull request undoes it or it undoes.
func (l *pullLine) undoing(p store.Pull, alone bool, u undoFlags) {
	l.MergedAlone = p.Pull.Merged != nil && alone
	l.RevertedBy, _ = strconv.Atoi(u.by[key(p)])
	l.Reverts, _ = strconv.Atoi(u.of[key(p)])
}

// undoFlags are, by owner/name#number, the pull requests that undo others, while they do still, and the ones they undo.
type undoFlags struct{ by, of map[string]string }

func (s *Server) undoFlags() (undoFlags, error) {
	by, err := s.Store.FlagsWith(watch.Undone)
	if err != nil {
		return undoFlags{}, err
	}
	for pull := range by {
		name, number, _ := strings.Cut(pull, "#")
		n, _ := strconv.Atoi(number)
		if _, ok := watch.UndoneBy(s.Store, name, n); !ok {
			delete(by, pull)
		}
	}
	of, err := s.Store.FlagsWith(watch.Undoing)
	return undoFlags{by: by, of: of}, err
}

type briefLine struct {
	Summary   string   `json:"summary"`
	Why       string   `json:"why"`
	HighRisks []string `json:"high_risks,omitempty"`
	NewRisks  int      `json:"new_risks,omitempty"`
	Beyond    string   `json:"beyond,omitempty"`
	Mixed     string   `json:"mixed,omitempty"`
}

func pullLineOf(p store.Pull, overlaps map[string][]int, b briefing) pullLine {
	l := pullLine{Pull: key(p), Title: p.Pull.Title, Author: p.Pull.Author, State: pullState(p.Pull), Created: at(p.Pull.Created),
		URL: p.Pull.URL, HeadSHA: p.Pull.HeadSHA, Task: p.TaskID, Files: len(p.Files), Overlaps: overlaps[key(p)], BriefStatus: b.status(p)}
	l.BriefAsked = p.AskedNow() && l.BriefStatus != "fresh"
	if p.Pull.Merged != nil {
		l.Merged = at(*p.Pull.Merged)
	}
	for _, f := range p.Files {
		l.Additions += f.Additions
		l.Deletions += f.Deletions
	}
	if b, ok := brief(p); ok && b.Error == "" {
		l.Brief = &briefLine{Summary: b.Summary, Why: b.Why, Beyond: b.Beyond, Mixed: b.Mixed}
		for _, r := range b.Risks {
			if r.Level == "high" {
				l.Brief.HighRisks = append(l.Brief.HighRisks, r.What)
			}
			if r.New {
				l.Brief.NewRisks++
			}
		}
	}
	return l
}

// verdict is whether kamar merges an open pull request of one of its tasks by itself; nil on any other.
func (s *Server) verdict(ctx context.Context, p store.Pull) *watch.Verdict {
	if p.TaskID == "" || !p.Pull.Open() {
		return nil
	}
	for _, r := range s.Config.Get().Repos {
		if s.repoOf(ctx, r.Source) == p.Repo {
			return new(watch.Assess(s.Store, r, p))
		}
	}
	return nil
}

func listPulls(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo   string `json:"repo"`
		State  string `json:"state"`
		Limit  int    `json:"limit"`
		Author string `json:"author"`
		Query  string `json:"q"`
		After  string `json:"after"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.State == "" {
		a.State = "open"
	}
	pulls, err := s.Store.Pulls("", a.State == "open", 5000)
	if err != nil {
		return nil, err
	}
	overlaps, b := watch.Overlaps(pulls), s.briefing(ctx)
	alone, err := s.Store.FlagsWith(watch.MergedAlone)
	if err != nil {
		return nil, err
	}
	byKamar := map[string]bool{}
	for _, pull := range alone {
		byKamar[pull] = true
	}
	undo, err := s.undoFlags()
	if err != nil {
		return nil, err
	}
	words := strings.Fields(strings.ToLower(a.Query))
	out := []pullLine{}
	skipping := a.After != ""
	for _, p := range pulls {
		if len(out) == limit(a.Limit, 20) {
			break
		}
		state := pullState(p.Pull)
		wanted := a.State == "all" || state == a.State || (a.State == "open" && state == "draft")
		if !wanted || (a.Repo != "" && !refers(a.Repo, p.Repo, p.Repo)) || !s.inScope(ctx, "", p.Repo) {
			continue
		}
		// As in status: one still open in a repository taken out of the configuration waits for nobody.
		if p.Pull.Open() && !s.isConfigured(ctx, p.Repo) {
			continue
		}
		if a.Author != "" && !strings.EqualFold(p.Pull.Author, a.Author) {
			continue
		}
		if len(words) > 0 {
			text := strings.ToLower(p.Pull.Title + " " + key(p) + " " + p.Pull.Head)
			if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
				continue
			}
		}
		if skipping {
			if key(p) == a.After {
				skipping = false
			}
			continue
		}
		l := pullLineOf(p, overlaps, b)
		l.WaitsTurn = watch.WaitsTurn(s.Store, p)
		l.undoing(p, byKamar[key(p)], undo)
		out = append(out, l)
	}
	return out, nil
}

type pullView struct {
	pullLine
	Body    string        `json:"body"`
	Head    string        `json:"head"`
	Base    string        `json:"base"`
	Touched []github.File `json:"files_touched"`
	Brief   *briefView    `json:"brief,omitempty"`
	// Decisions are the decisions of the brief kamar asks the user about, for answer_pull_decision.
	Decisions []pullDecisionView `json:"decisions,omitempty"`
	// NoRisks says nobody looks for risks in it, as kamar's reviewer approved its latest commit.
	NoRisks bool `json:"no_risks,omitempty"`
	// Review is kamar's review of a pull request of a person it reviews those of: where it stands, and the last one whole.
	Review     *watch.ReviewNow `json:"review,omitempty"`
	ReleasedIn string           `json:"released_in,omitempty"`
	ReleasedAt *time.Time       `json:"released_at,omitempty"`
}

type briefView struct {
	Summary   string                  `json:"summary"`
	Why       string                  `json:"why"`
	Changes   []factory.BriefChange   `json:"changes,omitempty"`
	Decisions []factory.BriefDecision `json:"decisions,omitempty"`
	Risks     []factory.BriefRisk     `json:"risks,omitempty"`
	Check     []string                `json:"check,omitempty"`
	Beyond    string                  `json:"beyond,omitempty"`
	Mixed     string                  `json:"mixed,omitempty"`
	Before    string                  `json:"compared_with,omitempty"`
	Since     string                  `json:"since,omitempty"`
	Resolved  []factory.BriefResolved `json:"resolved,omitempty"`
	Read      string                  `json:"read_commit"`
	// Approved says kamar's reviewer had approved the commit it read, so it looked for no risks.
	Approved bool   `json:"approved,omitempty"`
	Error    string `json:"error,omitempty"`
}

// onePull is the pull request a tool names, with all those kamar follows.
func (s *Server) onePull(repo string, number int) (store.Pull, []store.Pull, error) {
	all, err := s.Store.Pulls("", false, 5000)
	if err != nil {
		return store.Pull{}, nil, err
	}
	var found []store.Pull
	repos := map[string]bool{}
	for _, p := range all {
		if repo == "" || refers(repo, p.Repo, p.Repo) {
			repos[p.Repo] = true
			if p.Pull.Number == number {
				found = append(found, p)
			}
		}
	}
	switch {
	case len(found) == 0:
		return store.Pull{}, nil, fmt.Errorf("kamar follows no pull request #%d%s", number, in(repo))
	case len(found) > 1:
		return store.Pull{}, nil, fmt.Errorf("more than one repository has a pull request #%d: say which in repo", number)
	}
	return found[0], all, nil
}

// reviewPull has kamar review an open pull request of a person it reviews those of, without the wait nor the day's most.
func reviewPull(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo   string `json:"repo"`
		Number int    `json:"number"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	p, _, err := s.onePull(a.Repo, a.Number)
	if err != nil {
		return nil, err
	}
	source := ""
	for _, rp := range s.repos() {
		if strings.EqualFold(s.repoOf(ctx, rp.Source), p.Repo) {
			source = rp.Source
		}
	}
	if err := watch.AskReview(s.Store, s.Config.Get(), source, p); err != nil {
		return nil, err
	}
	if s.WakeWatcher != nil {
		s.WakeWatcher()
	}
	v, err := watch.ReviewOf(s.Store, p)
	return map[string]any{"repo": p.Repo, "number": p.Pull.Number, "review": v}, err
}

func getPull(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo   string `json:"repo"`
		Number int    `json:"number"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	p, all, err := s.onePull(a.Repo, a.Number)
	if err != nil {
		return nil, err
	}
	v := pullView{pullLine: pullLineOf(p, watch.Overlaps(all), s.briefing(ctx)), Body: p.Pull.Body, Head: p.Pull.Head, Base: p.Pull.Base,
		Touched: p.Files}
	b, ok := brief(p)
	// A brief of before, with the risks it found, stays as it is until it is written again.
	v.NoRisks = (!ok || b.Error != "" && len(b.Risks) == 0 || b.Approved()) && watch.ApprovedHead(s.Store, p)
	if ok {
		v.Brief = &briefView{Summary: b.Summary, Why: b.Why, Changes: b.Changes, Decisions: b.Decisions, Risks: b.Risks,
			Check: b.Check, Beyond: b.Beyond, Mixed: b.Mixed, Before: b.Before, Since: b.Since, Resolved: b.Resolved, Read: b.SHA, Approved: b.Approved(), Error: b.Error}
	}
	if s.PullQuestions != nil {
		qs, err := s.PullQuestions(ctx, p)
		if err != nil {
			return nil, err
		}
		for _, q := range qs {
			v.Decisions = append(v.Decisions, pullDecisionOf(q))
		}
	}
	v.AutoMerge, v.WaitsTurn = s.verdict(ctx, p), watch.WaitsTurn(s.Store, p)
	if v.Review, err = watch.ReviewOf(s.Store, p); err != nil {
		return nil, err
	}
	undo, err := s.undoFlags()
	if err != nil {
		return nil, err
	}
	v.undoing(p, watch.MergedAloneBy(s.Store, p), undo)
	if p.Pull.Merged != nil {
		rels, err := s.Store.Releases(p.Repo, 1000)
		if err != nil {
			return nil, err
		}
		for i := len(rels) - 1; i >= 0; i-- {
			if slices.Contains(rels[i].Pulls, p.Pull.Number) {
				v.ReleasedIn, v.ReleasedAt = rels[i].Name, at(rels[i].At)
				break
			}
		}
	}
	return v, nil
}

// pullDecisionView is a decision of a pull request's brief as the user is asked about it: its options numbered from 1,
// as answer_pull_decision takes them, and what the user answered, when they did.
type pullDecisionView struct {
	ID          string       `json:"id"`
	What        string       `json:"what"`
	Instead     string       `json:"instead,omitempty"`
	Kind        string       `json:"kind,omitempty"`
	Question    string       `json:"question"`
	Options     []optionView `json:"options"`
	Recommended int          `json:"recommended,omitempty"`
	Cites       string       `json:"cites_note,omitempty"`
	Open        bool         `json:"open"`
	Answered    string       `json:"answered,omitempty"`
	Note        string       `json:"note,omitempty"`
	Proposal    string       `json:"proposal,omitempty"`
	Draft       string       `json:"draft_comment,omitempty"`
	ByKamar     bool         `json:"by_kamar,omitempty"`
	// NewTask is why the task cannot change it, when no waiting fixes it: changing it takes a new task.
	NewTask string `json:"takes_a_new_task,omitempty"`
}

func pullDecisionOf(q watch.Question) pullDecisionView {
	v := pullDecisionView{ID: q.ID, What: q.Decision.What, Instead: q.Decision.Instead, Kind: q.Decision.Kind, NewTask: newTaskWords[q.Stuck],
		Question: q.Ask.Question, Recommended: q.Ask.Recommended, Open: q.Open(), Options: []optionView{}}
	for i, o := range q.Ask.Options {
		v.Options = append(v.Options, optionView{Option: i + 1, Label: o.Label, Effect: o.Effect})
	}
	if q.Cites != nil {
		v.Cites = q.Cites.Name
	}
	if a := q.Answer; a != nil {
		v.Answered, v.Note, v.Proposal, v.ByKamar = string(a.Choice), a.Note, a.Proposal, a.ByKamar
		if a.Drafted() {
			v.Draft = a.Draft
		}
	}
	return v
}

func answerPullDecision(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo   string `json:"repo"`
		Number int    `json:"number"`
		ID     string `json:"id"`
		Option int    `json:"option"`
		Note   string `json:"note"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if s.AnswerPull == nil {
		return nil, errors.New("this kamar cannot answer a pull request's decisions: answer it from kamar's server")
	}
	all, err := s.Store.Pulls("", false, 5000)
	if err != nil {
		return nil, err
	}
	var found []store.Pull
	for _, p := range all {
		if (a.Repo == "" || refers(a.Repo, p.Repo, p.Repo)) && p.Pull.Number == a.Number {
			found = append(found, p)
		}
	}
	switch {
	case len(found) == 0:
		return nil, fmt.Errorf("kamar follows no pull request #%d%s", a.Number, in(a.Repo))
	case len(found) > 1:
		return nil, fmt.Errorf("more than one repository has a pull request #%d: say which in repo", a.Number)
	}
	p := found[0]
	if !s.inScope(ctx, "", p.Repo) {
		return nil, fmt.Errorf("kamar follows no pull request #%d%s", a.Number, in(a.Repo))
	}
	ans, err := s.AnswerPull(ctx, p.Repo, p.Pull.Number, strings.TrimSpace(a.ID), a.Option, a.Note)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"pull": fmt.Sprintf("%s#%d", p.Repo, p.Pull.Number), "id": ans.ID, "answered": ans.Choice}
	if ans.Task != "" {
		out["task"] = ans.Task
	}
	if ans.Proposal != "" {
		out["proposal"] = ans.Proposal
	}
	if ans.Draft != "" {
		out["draft_comment"] = ans.Draft
		out["note"] = "the review comment waits for the user's OK in kamar before it goes to GitHub"
	}
	return out, nil
}

type releaseView struct {
	Repo  string         `json:"repo"`
	Name  string         `json:"name"`
	At    *time.Time     `json:"at"`
	SHA   string         `json:"sha"`
	Pulls []releasedPull `json:"pulls"`
	// NextHolder, on the latest release of each repository, is who holds the next one while preparing it.
	NextHolder *holderView `json:"next_release_held_by,omitempty"`
}

type releasedPull struct {
	Number  int    `json:"number"`
	Title   string `json:"title"`
	Author  string `json:"author"`
	Task    string `json:"task,omitempty"`
	Summary string `json:"summary,omitempty"`
	Why     string `json:"why,omitempty"`
}

func listReleases(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Repo  string `json:"repo"`
		Limit int    `json:"limit"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	rels, err := s.Store.Releases("", 5000)
	if err != nil {
		return nil, err
	}
	out := []releaseView{}
	seen := map[string]bool{}
	for _, r := range rels {
		if len(out) == limit(a.Limit, 10) {
			break
		}
		if (a.Repo != "" && !refers(a.Repo, r.Repo, r.Repo)) || !s.inScope(ctx, "", r.Repo) {
			continue
		}
		v := s.releaseView(r)
		if !seen[r.Repo] {
			seen[r.Repo] = true
			if h, held, err := s.Store.ReleaseHolder(r.Repo); err != nil {
				return nil, err
			} else if held {
				v.NextHolder = s.holderView(ctx, h)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) releaseView(r store.Release) releaseView {
	v := releaseView{Repo: r.Repo, Name: r.Name, At: at(r.At), SHA: r.SHA, Pulls: []releasedPull{}}
	for _, n := range r.Pulls {
		rp := releasedPull{Number: n}
		if p, err := s.Store.GetPull(r.Repo, n); err == nil {
			rp.Title, rp.Author, rp.Task = p.Pull.Title, p.Pull.Author, p.TaskID
			if b, ok := brief(p); ok && b.Error == "" {
				rp.Summary, rp.Why = b.Summary, b.Why
			}
		}
		v.Pulls = append(v.Pulls, rp)
	}
	return v
}

// happenedView is what happened from a time until now, whole: what the web reads, and what what_happened gives with
// whole; without it, what_happened gives its short form, happenedShort.
type happenedView struct {
	From  *time.Time `json:"from"`
	To    *time.Time `json:"to"`
	Ended []taskLine `json:"tasks_ended"`
	// Pulls are the pull requests opened, merged or closed without merging from the time on, each once, with its state.
	Pulls     []pullLine     `json:"pulls"`
	Releases  []releaseView  `json:"releases"`
	Running   []taskLine     `json:"running_now"`
	Queued    int            `json:"queued_now"`
	Proposals []proposalLine `json:"proposals_waiting,omitempty"`
	// Notes are the notes the tasks that ended learned, and what came of each: kept by kamar on its own, dropped by
	// the reviewer of the notes with why, or waiting for the user.
	Notes   []learnedView `json:"notes_learned,omitempty"`
	Waiting waitingView   `json:"waiting_for_merge"`
	Plan    *planView     `json:"plan,omitempty"`
	// NextReleases are the next releases of the repositories with releases, in short.
	NextReleases []ReleaseDigest `json:"next_releases"`
	// closed is when each pull request of Pulls closed without merging was closed, by owner/name#number.
	closed map[string]*time.Time
}

type waitingView struct {
	Open              int        `json:"open"`
	WithoutFreshBrief int        `json:"without_fresh_brief"`
	Overlapping       int        `json:"overlapping"`
	Longest           []pullLine `json:"longest_waiting"`
}

// happenedShort is what happened as what_happened gives it unless asked for the whole: small enough for the answer of
// a tool after a busy week. Each task ended and each pull request in a line, the notes learned that wait for the user
// whole and the rest counted, and the proposals without the descriptions of their items; More says where the rest is.
type happenedShort struct {
	From *time.Time `json:"from"`
	To   *time.Time `json:"to"`
	// Ended are the latest tasks ended, oldest first, and Pulls the latest pull requests, newest first: at most
	// shortTasks and shortPulls; TasksCount and PullsCount say how many there were in all.
	Ended      []endedLine   `json:"tasks_ended"`
	TasksCount int           `json:"tasks_ended_count"`
	Pulls      []pulledLine  `json:"pulls"`
	PullsCount int           `json:"pulls_count"`
	Releases   []releaseView `json:"releases"`
	Running    []taskLine    `json:"running_now"`
	Queued     int           `json:"queued_now"`
	// Proposals are the proposals waiting for the user, each item by its name, without its description.
	Proposals []proposalLine `json:"proposals_waiting,omitempty"`
	// Notes are the notes learned that wait for the user, whole; Counted, how many of the rest came to each outcome:
	// kept, dropped and, before kamar settled them, approved or proposed, or accepted and rejected by the user.
	Notes        []learnedView   `json:"notes_learned,omitempty"`
	Counted      map[string]int  `json:"notes_learned_by_outcome,omitempty"`
	Waiting      waitingShort    `json:"waiting_for_merge"`
	Plan         *planView       `json:"plan,omitempty"`
	NextReleases []ReleaseDigest `json:"next_releases"`
	More         string          `json:"more"`
}

type waitingShort struct {
	Open              int          `json:"open"`
	WithoutFreshBrief int          `json:"without_fresh_brief"`
	Overlapping       int          `json:"overlapping"`
	Longest           []pulledLine `json:"longest_waiting"`
}

// endedLine is a task that ended, in a line: its review too.
type endedLine struct {
	ID    string `json:"id"`
	State string `json:"state"`
	// Repo is its repository, when its pull request does not say it.
	Repo  string `json:"repo,omitempty"`
	Issue string `json:"issue,omitempty"`
	// Task is the first line of what it asked for, left out when the title of its pull request in pulls says the same.
	Task string `json:"task,omitempty"`
	// Pull is its pull request as owner/name#number, as pulls and get_pull name it, and PRState where it stands when
	// pulls does not list it.
	Pull    string     `json:"pull,omitempty"`
	PRState string     `json:"pr_state,omitempty"`
	Ended   *time.Time `json:"ended,omitempty"`
	Why     string     `json:"why,omitempty"`
	// GatesFailed says a gate failed on its last round. Review is the reviewer's verdict on it in a line: approved, or
	// not approved with the first line of what it found.
	GatesFailed bool   `json:"gates_failed,omitempty"`
	Review      string `json:"review,omitempty"`
	ReportOnly  bool   `json:"report_only,omitempty"`
	Proposed    int    `json:"proposed_issues,omitempty"`
	Scheduled   string `json:"scheduled,omitempty"`
}

// pulledLine is a pull request in a line: its state, open, draft, merged or closed without merging, and At when it
// came to it: opened, merged or closed; its author, but on one of kamar's tasks; and how many high risks its brief found.
type pulledLine struct {
	Pull      string     `json:"pull"`
	Title     string     `json:"title"`
	Author    string     `json:"author,omitempty"`
	State     string     `json:"state"`
	At        *time.Time `json:"at"`
	Task      string     `json:"task,omitempty"`
	HighRisks int        `json:"high_risks,omitempty"`
}

// shortMore is where the short form of what_happened says the rest is.
const shortMore = "In short: get_task gives a task whole, with its review and the notes it learned; get_pull a pull request " +
	"with its brief; get_proposal a proposal with its items whole. When tasks_ended_count or pulls_count is more than the " +
	"lines given, list_tasks and list_pulls, newest first, have the older ones."

// How many tasks ended and pull requests the short form of what_happened gives at most, the latest: with them, a week
// of a busy kamar fits the answer of a tool.
const (
	shortTasks = 40
	shortPulls = 50
)

func endedOf(l taskLine) endedLine {
	e := endedLine{ID: l.ID, State: l.State, Repo: l.Repo, Issue: l.Issue, Task: clip(l.Task, 80), Pull: pullKeyOf(l.PR), PRState: l.PRState,
		Ended: l.Ended, Why: clip(firstLine(l.Why), 80), GatesFailed: l.GatesPassed != nil && !*l.GatesPassed, ReportOnly: l.ReportOnly,
		Proposed: l.Proposed}
	if strings.HasPrefix(e.Pull, l.Repo+"#") {
		e.Repo = ""
	}
	if l.Review != nil {
		// An approval says it all in its verdict; what a review that did not approve found is why the task stopped.
		e.Review = "approved"
		if !l.Review.Approved {
			e.Review = "not approved: " + clip(firstLine(l.Review.Summary), 100)
		}
	}
	if l.Scheduled != nil {
		e.Scheduled = l.Scheduled.Name
	}
	return e
}

// pulledOf is a pull request in a line; closed is when it was closed without merging, when it was.
func pulledOf(l pullLine, closed *time.Time) pulledLine {
	p := pulledLine{Pull: l.Pull, Title: clip(l.Title, 80), State: l.State, At: l.Created, Task: l.Task}
	switch {
	case l.Merged != nil:
		p.At = l.Merged
	case closed != nil:
		p.At = closed
	}
	if l.Task == "" {
		p.Author = l.Author
	}
	if l.Brief != nil {
		p.HighRisks = len(l.Brief.HighRisks)
	}
	return p
}

// pullKeyOf is a pull request's address on GitHub as owner/name#number; the address itself when it is not one.
func pullKeyOf(url string) string {
	repoURL, number, ok := strings.Cut(url, "/pull/")
	if gr, isGitHub := github.ParseRemote(repoURL); ok && isGitHub {
		return gr.String() + "#" + number
	}
	return url
}

// short is what happened in short, as what_happened gives it by default.
func (v happenedView) short() happenedShort {
	out := happenedShort{From: v.From, To: v.To, Ended: []endedLine{}, Pulls: []pulledLine{}, Releases: v.Releases, Running: v.Running,
		Queued: v.Queued, Plan: v.Plan, NextReleases: v.NextReleases, More: shortMore,
		Waiting: waitingShort{Open: v.Waiting.Open, WithoutFreshBrief: v.Waiting.WithoutFreshBrief, Overlapping: v.Waiting.Overlapping, Longest: []pulledLine{}}}
	listed := map[string]pulledLine{}
	out.TasksCount, out.PullsCount = len(v.Ended), len(v.Pulls)
	for _, l := range v.Pulls[:min(len(v.Pulls), shortPulls)] {
		p := pulledOf(l, v.closed[l.Pull])
		out.Pulls = append(out.Pulls, p)
		listed[l.Pull] = p
	}
	for _, l := range v.Ended[max(0, len(v.Ended)-shortTasks):] {
		e := endedOf(l)
		// A pull request comes once: pulls says where one it lists stands, and its title when it is the task's.
		if p, ok := listed[e.Pull]; ok {
			e.PRState = ""
			if p.Title == e.Task {
				e.Task = ""
			}
		}
		out.Ended = append(out.Ended, e)
	}
	for _, l := range v.Waiting.Longest {
		out.Waiting.Longest = append(out.Waiting.Longest, pulledOf(l, nil))
	}
	out.Proposals = shortProposals(v.Proposals)
	for _, n := range v.Notes {
		if n.Outcome == store.NoteWaiting && n.forUser {
			out.Notes = append(out.Notes, n)
			continue
		}
		if out.Counted == nil {
			out.Counted = map[string]int{}
		}
		out.Counted[n.Outcome]++
	}
	return out
}

func whatHappened(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Since string `json:"since"`
		Repo  string `json:"repo"`
		Whole bool   `json:"whole"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	since, err := Since(a.Since, s.clock())
	if err != nil {
		return nil, err
	}
	got, err := s.Happened(ctx, since, a.Repo)
	if err != nil {
		return nil, err
	}
	v := got.(happenedView)
	// What happened does not hang on the next releases: without them, it says the rest.
	if v.NextReleases, err = s.ReleaseDigests(ctx, a.Repo); err != nil {
		log.Printf("what_happened: next releases: %v", err)
		v.NextReleases = []ReleaseDigest{}
	}
	if a.Whole {
		return v, nil
	}
	return v.short(), nil
}

// Since reads a time as what_happened takes it: RFC 3339, or a duration back from now in hours, minutes or days.
func Since(text string, now time.Time) (time.Time, error) {
	text = strings.TrimSpace(text)
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return t, nil
	}
	if days, ok := strings.CutSuffix(text, "d"); ok {
		var n int
		if _, err := fmt.Sscanf(days, "%d", &n); err == nil && n > 0 && fmt.Sprint(n) == days {
			return now.AddDate(0, 0, -n), nil
		}
	}
	if d, err := time.ParseDuration(text); err == nil && d > 0 {
		return now.Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("since %q: give a time such as 2026-11-14T09:00:00+01:00, or how long ago, such as 24h or 7d", text)
}

// Happened is what kamar recorded from since until now, of one repository or of all when repo is empty, and what
// stands now.
func (s *Server) Happened(ctx context.Context, since time.Time, repoRef string) (any, error) {
	var rows happenedRows
	var err error
	if rows.tasks, err = s.Store.Happening(since, 2000); err != nil {
		return nil, err
	}
	if rows.pulls, err = s.Store.PullsSince(since, 5000); err != nil {
		return nil, err
	}
	if rows.releases, err = s.Store.ReleasesSince(since, 5000); err != nil {
		return nil, err
	}
	v, err := s.happened(ctx, since, repoRef, rows)
	if err != nil {
		return nil, err
	}
	return v, nil
}

// happenedRows are what Happened reads of the store: the tasks, pull requests and releases that may count from since
// on, and at least all that do.
type happenedRows struct {
	tasks    []store.Task
	pulls    []store.Pull
	releases []store.Release
}

func (s *Server) happened(ctx context.Context, since time.Time, repoRef string, rows happenedRows) (happenedView, error) {
	now := s.clock()
	v := happenedView{From: at(since), To: at(now), Ended: []taskLine{}, Pulls: []pullLine{}, Releases: []releaseView{}, Running: []taskLine{}}
	ofRepo := func(source, name string) bool {
		return (repoRef == "" || refers(repoRef, source, name)) && s.inScope(ctx, source, name)
	}
	var err error
	for _, t := range rows.tasks {
		if !ofRepo(t.Source, s.repoOf(ctx, t.Source)) {
			continue
		}
		switch {
		case t.State == store.Running:
			v.Running = append(v.Running, s.taskLine(ctx, t))
		case t.State == store.Queued:
			v.Queued++
		case !t.Finished.Before(since) && !t.Finished.IsZero():
			v.Ended = append(v.Ended, s.taskLine(ctx, t))
			if r, ok := outline(t); ok {
				for _, n := range s.learned(t, r) {
					n.Task = t.ID
					v.Notes = append(v.Notes, n)
				}
			}
		}
	}
	slices.Reverse(v.Ended)
	if v.Proposals, err = s.waiting(ctx); err != nil {
		return v, err
	}
	var open []store.Pull
	for _, p := range rows.pulls {
		if p.Pull.Open() {
			open = append(open, p)
		}
	}
	open = s.configuredPulls(ctx, open)
	overlaps, b := watch.Overlaps(open), s.briefing(ctx)
	for _, p := range rows.pulls {
		// Kamar no longer follows the pull requests of a repository taken out of its configuration: one it has as open may
		// be long closed, while those merged or closed are what happened.
		if !ofRepo(p.Repo, p.Repo) || (p.Pull.Open() && !s.isConfigured(ctx, p.Repo)) {
			continue
		}
		l := pullLineOf(p, overlaps, b)
		// Each pull request once, with its state: opened, merged or closed without merging from since on.
		opened := !p.Pull.Created.Before(since)
		merged := p.Pull.Merged != nil && !p.Pull.Merged.Before(since)
		closed := p.Pull.Merged == nil && !p.Pull.Open() && !p.Pull.Updated.Before(since)
		if opened || merged || closed {
			v.Pulls = append(v.Pulls, l)
		}
		if closed {
			if v.closed == nil {
				v.closed = map[string]*time.Time{}
			}
			v.closed[l.Pull] = at(p.Pull.Updated)
		}
		if p.Pull.Open() {
			v.Waiting.Open++
			if b.status(p) != "fresh" {
				v.Waiting.WithoutFreshBrief++
			}
			if len(overlaps[key(p)]) > 0 {
				v.Waiting.Overlapping++
			}
			v.Waiting.Longest = append(v.Waiting.Longest, l)
		}
	}
	slices.SortFunc(v.Waiting.Longest, func(a, b pullLine) int { return a.Created.Compare(*b.Created) })
	v.Waiting.Longest = v.Waiting.Longest[:min(len(v.Waiting.Longest), 5)]
	if v.Waiting.Longest == nil {
		v.Waiting.Longest = []pullLine{}
	}
	for _, r := range rows.releases {
		if !r.At.Before(since) && ofRepo(r.Repo, r.Repo) {
			v.Releases = append(v.Releases, s.releaseView(r))
		}
	}
	if u, read, err := s.Store.Usage(); err == nil && u.Status != "" {
		v.Plan = s.planView(u, read)
	}
	return v, nil
}

// issueRef is an issue a task may come from: in Linear, such as ENG-123, or on GitHub, such as acme/api#12.
var issueRef = regexp.MustCompile(`^([A-Z][A-Z0-9]*-[0-9]+|[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}#[0-9]+)$`)

func alsoPR(t store.Task) string {
	if t.PRURL != "" {
		return " with pull request " + t.PRURL
	}
	return ""
}

// configured finds the repository of kamar's a reference names.
func (s *Server) configured(ctx context.Context, ref string) (config.Repo, error) {
	repos := s.repos()
	if len(repos) == 0 && s.Project != "" {
		return config.Repo{}, fmt.Errorf("the project %s has no repositories", s.Project)
	}
	if len(repos) == 0 {
		return config.Repo{}, errors.New("kamar has no repositories yet: add one with add_repo, once the user agrees, or in kamar's Settings")
	}
	var found []config.Repo
	var names []string
	for _, r := range repos {
		name := s.repoOf(ctx, r.Source)
		names = append(names, name)
		if refers(ref, r.Source, name) {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 0:
		return config.Repo{}, fmt.Errorf("%q is not one of kamar's repositories, which are %s; add it with add_repo, once the user agrees, or in kamar's Settings", ref, strings.Join(names, ", "))
	case 1:
		return found[0], nil
	}
	return config.Repo{}, fmt.Errorf("%q names more than one of kamar's repositories: say it as owner/name", ref)
}

// RepoOf is the GitHub repository a source stands for, as owner/name, or the source's name when it stands for none.
func (s *Server) RepoOf(ctx context.Context, source string) string { return s.repoOf(ctx, source) }

// Configured finds one of kamar's repositories by its owner/name, name or source.
func (s *Server) Configured(ctx context.Context, ref string) (config.Repo, error) {
	return s.configured(ctx, ref)
}

// shelves are the shelves of the brain of the server's project: those the brain's remotes.yaml gives its repositories,
// and the one named as the project; nil without a project, when every shelf is the server's.
func (s *Server) shelves(ctx context.Context) []string {
	if s.Project == "" {
		return nil
	}
	var names []string
	for _, r := range s.repos() {
		names = append(names, s.repoOf(ctx, r.Source))
	}
	out := append([]string{}, memory.Brain{Store: s.Store}.ShelvesOf(names)...)
	if id, err := memory.Stem(strings.ToLower(s.Project)); err == nil && !slices.Contains(out, id) {
		if _, err := wongmemory.Folder(id); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// repos are the repositories the server answers for: its project's, or all of them.
func (s *Server) repos() []config.Repo {
	return s.Config.Get().ReposOf(s.Project)
}

// inScope says whether work on a repository, by its source or its owner/name, belongs to the server's project; all
// of it does without one.
func (s *Server) inScope(ctx context.Context, source, name string) bool {
	if s.Project == "" {
		return true
	}
	for _, r := range s.repos() {
		if (source != "" && r.Source == source) || (name != "" && strings.EqualFold(s.repoOf(ctx, r.Source), name)) {
			return true
		}
	}
	return false
}

// isConfigured says whether a repository, by its owner/name, is still one of kamar's: what kamar keeps of one taken
// out of its configuration is history, not something for the user to act on.
func (s *Server) isConfigured(ctx context.Context, name string) bool {
	for _, r := range s.Config.Get().Repos {
		if strings.EqualFold(s.repoOf(ctx, r.Source), name) {
			return true
		}
	}
	return false
}

// configuredPulls are the pull requests of the repositories still in kamar's configuration.
func (s *Server) configuredPulls(ctx context.Context, pulls []store.Pull) []store.Pull {
	var out []store.Pull
	for _, p := range pulls {
		if s.isConfigured(ctx, p.Repo) {
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) scopedPulls(ctx context.Context, pulls []store.Pull) []store.Pull {
	if s.Project == "" {
		return pulls
	}
	var out []store.Pull
	for _, p := range pulls {
		if s.inScope(ctx, "", p.Repo) {
			out = append(out, p)
		}
	}
	return out
}

// repoOf is the GitHub repository a source stands for, as owner/name, or the source's name when it stands for none.
func (s *Server) repoOf(ctx context.Context, source string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n, ok := s.names[source]; ok {
		return n
	}
	if s.names == nil {
		s.names = map[string]string{}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	n := repo.Name(source)
	if r, err := github.Upstream(ctx, source); err == nil {
		n = r.String()
	}
	s.names[source] = n
	return n
}

// refers reports whether a reference names a repository: by its source, its owner/name or its name alone.
func refers(ref, source, name string) bool {
	ref = strings.TrimSpace(ref)
	return ref != "" && (ref == source || strings.EqualFold(ref, name) || strings.EqualFold(ref, path.Base(name)) ||
		strings.EqualFold(ref, repo.Name(source)))
}

func report(t store.Task) (factory.Report, bool) {
	var r factory.Report
	return r, len(t.Report) > 0 && json.Unmarshal(t.Report, &r) == nil
}

// outline is what lists show of a task's report: all a task of a list has of it, and in the whole report of one that
// Get gave. A field a list is to show anew goes in the outline too, which the triggers of the store's tasks make.
func outline(t store.Task) (factory.Report, bool) {
	t.Report = t.Outlined()
	return report(t)
}

func brief(p store.Pull) (factory.Brief, bool) {
	var b factory.Brief
	return b, len(p.Brief) > 0 && json.Unmarshal(p.Brief, &b) == nil
}

// briefing is what decides whether kamar briefs a pull request on its own: how each repository, by "owner/name",
// is set to be briefed, and whether it is public.
type briefing struct {
	modes, seen map[string]string
}

func (s *Server) briefing(ctx context.Context) briefing {
	b := briefing{modes: map[string]string{}}
	for _, r := range s.Config.Get().Repos {
		if name := s.repoOf(ctx, r.Source); name != "" {
			b.modes[name] = r.Briefs
		}
	}
	b.seen, _ = s.Store.Visibilities()
	return b
}

// Briefs says how the brief of each of some pull requests stands, by owner/name#number, as list_pulls does.
func (s *Server) Briefs(ctx context.Context, pulls []store.Pull) map[string]string {
	b, out := s.briefing(ctx), make(map[string]string, len(pulls))
	for _, p := range pulls {
		out[key(p)] = b.status(p)
	}
	return out
}

// status is briefStatus, or "ask" for a pull request that wants a brief kamar does not write on its own, as one
// of a public repository, until the user asks for it.
func (b briefing) status(p store.Pull) string {
	st := briefStatus(p)
	if (st == "none" || st == "stale") && !p.AskedNow() && !watch.Automatic(b.modes[p.Repo], b.seen[p.Repo]) {
		return "ask"
	}
	return st
}

func briefStatus(p store.Pull) string {
	b, ok := brief(p)
	switch {
	case !ok:
		return "none"
	case b.Error != "":
		return "failed"
	case p.Stale():
		return "stale"
	}
	return "fresh"
}

func pullState(p github.Pull) string {
	switch {
	case p.Merged != nil:
		return "merged"
	case p.Open() && p.Draft:
		return "draft"
	case p.Open():
		return "open"
	}
	return "closed"
}

func key(p store.Pull) string { return fmt.Sprintf("%s#%d", p.Repo, p.Pull.Number) }

func in(repo string) string {
	if repo == "" {
		return ""
	}
	return " in " + repo
}

func at(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	l := t.Local().Truncate(time.Second)
	return &l
}

func percent(f float64) int { return int(f*100 + 0.5) }

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

// issueExcerpt is how much of an issue's body list_issues gives unless asked for the whole: enough to tell what the
// issue is about, so that a list of many issues fits what a session reads of a tool's reply.
const issueExcerpt = 160

// excerpt is the start of a text, its spaces and lines run together, cut at n characters.
func excerpt(s string, n int) string {
	return clip(strings.Join(strings.Fields(s), " "), n)
}

func listIssues(ctx context.Context, s *Server, args json.RawMessage) (any, error) {
	var a struct {
		Query       string `json:"query"`
		WithoutTask bool   `json:"without_task"`
		FullBody    bool   `json:"full_body"`
		Limit       int    `json:"limit"`
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if s.Issues == nil {
		return nil, errors.New("this kamar reads no issues: kamar's server does, with its Linear key or its GitHub access")
	}
	whole := ""
	if a.FullBody {
		whole = strings.TrimSpace(a.Query)
	}
	got, err := s.Issues(ctx, s.Project, whole)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(got)
	if err != nil {
		return nil, err
	}
	var all struct {
		Issues []map[string]any `json:"issues"`
		GitHub map[string]any   `json:"github"`
		Linear map[string]any   `json:"linear"`
	}
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(a.Query))
	out := []map[string]any{}
	for _, i := range all.Issues {
		if a.WithoutTask && i["task"] != nil {
			continue
		}
		if q != "" {
			text, _ := json.Marshal([]any{i["ref"], i["title"], i["body"], i["labels"]})
			if !strings.Contains(strings.ToLower(string(text)), q) {
				continue
			}
		}
		// Only the issue query names by its reference comes whole: the others, even those that mention it, stay short.
		if ref, _ := i["ref"].(string); whole == "" || !strings.EqualFold(ref, whole) {
			if body, ok := i["body"].(string); ok {
				i["body"] = excerpt(body, issueExcerpt)
			}
			delete(i, "url")
		}
		// The reference already says where the issue is, and the state's name what its type says: the web wants them, a
		// session reading many issues does not; nor the address of each, which comes with the issue read whole. The kind
		// stays: one of kamar's own is called as one of Linear's.
		delete(i, "where")
		delete(i, "state_type")
		out = append(out, i)
		if len(out) == limit(a.Limit, 25) {
			break
		}
	}
	return map[string]any{"issues": out, "github": all.GitHub, "linear": all.Linear}, nil
}
