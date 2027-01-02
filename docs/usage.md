# Use kamar

## Run one task now

`kamar run` takes one task through an agent and the gates, in a clone and worktree of its own, so your
checkout is never touched:

```sh
kamar run --repo ~/code/myproject \
  --task "Fix the off-by-one in the pager" \
  --gate vet="go vet ./..." --gate test="go test ./..." \
  --pr
```

Each `--gate` is a command run in the worktree after the agent, as `NAME=COMMAND` or `COMMAND`. With `--pr`, a
done task's branch is pushed and gets a draft pull request. The GitHub access that takes is in [Configure
kamar](configuration.md#github). `kamar run --help` has the rest.

When you want an answer and not a change, such as a review or a comparison, `--report` takes the place of
`--gate` and `--pr`: the agent only reads, the reviewer judges its report, and `kamar run` prints it with the
issues it proposes.

## The queue

Only what you mark starts on its own. Tasks made in the app or Claude Code, or taken from GitHub or Linear,
wait in the backlog until you start each, on the server or one of your computers; the app and Claude Code can
also create and start at once. A task you mark automatic, with the tasks it goes after, starts by itself once
"Start automatic work on its own" is on (`autostart.on` in `kamar.yaml`, off by default), each task it goes
after is merged into main or done with no pull request, its computer has a free slot and the plan is below
`--pause-5h` and `--pause-week`; the backlog's order, which "Put it first" on the board and `kamar start-mode`
change, says which goes first, and if a task it goes after fails or is cancelled it goes back to manual and
kamar tells you. `kamar add --start auto --after <id>` makes one, and `kamar start-mode <id>` changes one
already in the backlog, and `kamar edit <id> --task` what it asks.

`kamar start <id>` starts one, and `kamar unqueue <id>`, or `unqueue_task` in Claude Code, puts one that is
queued and has not started back in the backlog, first, to start by hand and with the id it had. `kamar add`
queues a task at once, `kamar tasks` and `kamar task <id>` show how they went, and `kamar cancel <id>` drops one
or stops it while it runs, with `--reason` saying why. With `kamar add --report`, or `report` in `add_task`, a
task ends with its agent's report and not with a change, as those of a scheduled task of report do.

Every stopped task keeps who stopped it, when and why, kamar too when it stops one on its own.

`kamar pause` keeps queued tasks from starting, and `kamar resume` lets them go on; while the queue is paused
the app says so at the foot of its sidebar, with a button to resume it. To pause only one of your computers,
the others going on, use `kamar pause --machine <name>`: its tasks end first, or stop at once with `--now` to
free its memory; `--for 1h`, `--until tomorrow` or `--until 18:30` say when it ends, or else
`kamar resume --machine <name>` does. What it stopped goes on there in its session, tasks for any computer go
to the others meanwhile and those of only that one wait for it, even with `autostart.fallback`. Settings,
Computers, the tray of the desktop app on that computer and the MCP tools `pause_machine` and `resume_machine`
do the same.

## Scheduled tasks

Work that repeats can be scheduled: each week on some days at a time, each month on a day at a time, or every
so many hours or days, in the time zone of Settings, General. Each time it comes due kamar makes its task
first in the backlog, and first in the queue once started; it starts on its own as an automatic task does, or
waits for your OK in the inbox. While the task it made last has not ended it makes none and its history says
so, and after the server was off it runs once, not once for each time it missed. One of report (`--report`)
makes tasks that only read: no gates and no pull request, the reviewer judges the report, what the agent
changed in the repository stays unpublished and the task says so, and the issues the report proposes wait in
the inbox, each created only once you approve it: in Linear, in its team or else the repository's
`linear.team`, or on GitHub, in the repository. When you have kamar try again one it could not create in
Linear, it looks there first for one of that title made since you approved it, and links it instead of making
another. Scheduled tasks live in kamar's database: the Automatic page, in the app; `kamar schedules` and
`kamar schedule add|edit|on|off|run|show|rm` at a terminal; and the `*_schedule` tools of `kamar mcp`.

## Guards

Guards have kamar act when something happens. When the CI of a main branch goes red it runs the failed jobs
again once: green again, its history keeps it as flaky, with the test the log names; still red, it makes the
task to fix it, with the log and the commit that broke it, the first red one after the last green. A run that
GitHub cancelled as another push came does not count: the newer run says how the branch goes. When GitHub did
not start the CI for billing, it only tells.

A new error in an error tracker makes a task that investigates it and changes nothing, following the skill
`investigate-error` of kamar's plugin, waiting for your OK by default: its report opens with its verdict, and
ends with one decision on what kamar does with the error, the task that fixes it, the report as a comment on
it, a state in the tracker, or nothing. `kamar guard investigate <tracker> <issue>`, or the
`investigate_error` tool, does the same with any issue of a tracker, past ones too; and an open pull request
of someone else's that sits idle for some days reaches you with kamar's brief. Each goes off once for the same
thing, makes as many tasks a day in each repository as its cap at most and none while the plan is over kamar's
threshold, and tells you by push. They live with the scheduled tasks: the Automatic page, in the app;
`kamar guards` and `kamar guard add|edit|on|off|show|rm`; and the `*_guard` tools of `kamar mcp`.

Error trackers go in `kamar.yaml`, or in Settings, Connections, Errors in production; kamar asks them every
few minutes, as their webhooks may not reach a server behind a login, with the issues API of trackers
compatible with Sentry, and reads their token from a secret of the repository. Its kind sets the search kamar
asks unless it has its own: `is:unresolved` for `sentry`, none for `other`; with no kind, kamar asks Sentry's
and, if the tracker answers as another does or refuses it, asks with none from then on:

```yaml
error_trackers:
  - name: production
    kind: other              # sentry, or another tracker with Sentry's issues API
    url: https://errors.example.com
    token: ERRORS_TOKEN      # a secret of the repository the guard's tasks work on
    project: "1"             # optional, as are environment, query and every (5m)
    environment: production
```

A guard that fails three times in a row over an hour, such as one whose tracker does not take its token, stops
trying: the app tells what failed and what to do, and it looks again once you try it again there, change its
tracker or its repositories, or turn it off and on. So does other work kamar does on its own: the setup of the
worktree a computer keeps ready, after three failures in a row whatever its base brings, until you try it
again or change the setup or its secrets; and reading the plan's usage, once kamar cannot make sense of Claude
Code's `/usage`, on the server or on a computer, until you try it again or Claude Code or kamar is another
version there. A GitHub token of kamar's that is about to expire is told seven days before, or
`github_token_notice` in `kamar.yaml`, also in Settings, Connections, GitHub.

## Issues and tasks that no longer agree

Every hour kamar compares its tasks with their issues, on Linear and GitHub, and `status` lists those that no
longer agree: a task still to finish whose issue is closed, and an open issue whose task merged its pull
request. It looks for the second in the 30 days after the merge, and keeps one it found until it is settled or
its tracker no longer has the issue. It changes neither: you settle them.

## Tasks on the same files

Starting a task says which other tasks, at work or in the queue, and which open pull requests touch the files
its text names or that it changed already; for those tasks count too the files they changed so far and those
their texts name. A name with no folder that only two texts say counts when kamar's clone has that file at the
root. One that starts on its own says it as it is added, by `kamar add` and `add_task`, and in the server's
log. Trying one again from the app counts also those the attempt before changed, with its pull request while
it is open. `status`, for those running, and its pull request, by what it changed, say it too, without those
in the queue.

## Pull requests

`kamar prs` lists the pull requests waiting for a merge, yours, your teammates' and kamar's, each with a
brief: what it does, why, its risks by area of the code and what it does beyond what it was asked. When a pull
request gets new commits, its next brief says what they changed, which risks are new and which went away. One whose
last commit kamar's reviewer approved has no risks nor things to look at before merging, there or anywhere else: the
review settled them. Any other keeps them: a teammate's or a bot's, a task's with no reviewer or that stopped without
its approval, and one with somebody's commits after it. When the reviewer reads the same commit again and the
task stops without its approval, the brief is written again, with its risks.
Kamar briefs a private repository's pull requests on its own, and a public one's, where anyone can open one,
only when you ask on its page; each repository's settings change that. `kamar pr owner/name#7` shows a brief
whole, and `kamar releases` shows what reached production and why. `kamar sync` reads the pull requests and
releases and briefs them at once, as `kamar serve` does every few minutes; it was called `kamar watch` before,
a name that now follows tasks.

### Reviews of your teammates' pull requests

Choose the people of a project whose pull requests kamar reviews, by their GitHub logins, with `edit_repo`'s
`reviews_of` or in `kamar.yaml` ([Projects](configuration.md#projects)); nobody is chosen at first, and a bot
cannot be. kamar then reviews each open one of theirs, in every repository of the project, but for drafts and
those of its own tasks:

- It waits until 30 minutes have passed without a new commit, as briefs do (`brief_wait` in `kamar.yaml`), and
  until its checks on GitHub end.
  With no checks it does not wait for them; when they still run an hour later it reviews it anyway and says so;
  when they fail, that is something to change.
- The review runs as a task does, on a computer that takes the repository: it takes a slot, spends the tasks'
  account of that computer and keeps to its limits and pauses. One runs at a time. While it waits or runs it is
  among the tasks, named as the review of that pull request, and it leaves them once it ends.
- The agent reads the pull request, the issues of its project it links on GitHub (`Fixes #12`, `Fixes owner/name#12`
  or their address) and names in Linear (`ENG-12`), what was said of it, kamar's brief of that commit, the notes that
  bear on it and the `REVIEW.md` of its base, and is told whether it conflicts with that base, which is something to
  change, and which issues kamar could not read or are of another project; it runs the tests and writes its own, and checks that the pull request's fail
  without its change. What it changes is thrown away. A second agent reads again each finding that blocks, and
  the ones it shows wrong do not count. [The agents' boundary](agent-boundary.md#someone-elses-pull-request)
  says what it can reach.
- `get_pull` gives the review whole: merge it, change something or close it, what it found, a comment ready to
  send to its author, what is yours to decide, what to do when deploying it and what it could not check. kamar
  writes nothing on GitHub: it does not send the comment, approve, close nor merge.
- New commits or another base bring another review, after the same wait, which checks first whether what the
  last one asked is fixed. kamar reviews a pull request on its own up to three times a day, as many as briefs
  (`briefs_per_day`).
- When it cannot, `get_pull` says not reviewed and why: the plan of the computer it goes to is at its limit, the
  day's reviews are spent, no computer that is on takes the repository, or its review failed twice. It goes on once
  that passes; after two failures it tries again an hour later, and then ever less often. One in the queue whose
  computer goes off leaves it, and the next pull request's review goes on.

`review_pull` asks for the review of one now, without the wait nor the day's limit.

`get_metrics` also counts, 14 and 30 days after a task's pull request merged, the fixes that changed lines it
wrote and its reverts, by the titles of the commits that came after it: each in the week its days ended,
whenever the task was created. One whose base is gone counts in none.

## Releases

Each repository's next release is prepared from Claude Code with kamar's tools (`get_next_release`,
`take_release`, `check_release_item`, `drop_release`): the pull requests merged since its latest release with
their briefs, the risks of those kamar's reviewer did not approve, the sections of their descriptions and the
files that `release.sections` and `release.files` pick, the brain's notes with `pending: release`, and a
checklist that records who checked each thing and when. One Claude Code session holds the release while
preparing it; another that tries gets told who holds it and since when. It is let go by hand, or on its own when
the new tag appears. Kamar never tags nor deploys.

A repository with `release.on_merge`, on by default for the one kamar updates itself from unless it takes its
releases, ships on each merge and has no next release: `get_next_release` says the commit that runs instead,
and since when.

What only the deployed change can show, such as a payment with a real card, the reviewer of a task sets aside
for then. From when its pull request merges it is in `after_deploy` of `get_next_release` and under Left to do in
the History, by its repository, whether that has releases, ships on each merge or has none. A new release does not
take it away: it stays there, and in the task, until you or a session mark it as done, with no release taken. A task
whose change will not go in says nothing of it: one cancelled with no pull request open, or whose pull request closed
without merging.

Kamar tells you on its own, with a notification, what the next release of each repository with releases carries:
how many pull requests since its latest tag and since when, the medium and high risks of those kamar's reviewer
did not approve, each with its pull request, and what is left to do on deploying. It does each week on the day
and time of `notify.release`, once when the release passes its pull requests or its days without deploying, and
as soon as a pull request with a high risk comes into main; each of those once until the next release.
`release.notify: false` turns it off for a repository, and `what_happened` carries the same in `next_releases`.

## The history

The history is a diary: each day says what it was about, which projects it was of and how many pull requests,
reports, reviews and failures it had. A day goes from seven in the morning to seven of the next one, in your time zone,
so that a night of work is of the day it began in; the board, the inbox and the weeks of the performance go by the same
days. Open one to see all that ended in it, by topic. When you come back after
some hours, "While you were away" says what ended meanwhile, with what waits for you first. An agent writes the
summary of yesterday, which is one run of Claude a day on your plan, once the plan lets agents start and kamar is not
paused. That of any other day is written when you ask for it.

"All pull requests", over the days, has every one of your repositories, of anybody: the open ones first, with where
each is, and then by days those that merged or closed. Search them, or choose the open, the merged or the closed, a
project, a repository or a person. What asks something of you is in the inbox.

## From Claude Code

Kamar's plugin for Claude Code (`kamar plugin install`) gives every session the same: what is going on, the
tasks, the pull requests and their briefs, the releases, and work to queue, answer, stop or publish, through
`kamar mcp`, which on a computer connected with `kamar worker connect` reaches your kamar server. Its
`strange` skill delegates the way kamar's agents need: ready tasks only, shown to you before they are queued.
Unless a task is small, another agent reads it first against the code, and you are asked then what the task's own
agent would have had to decide alone.
It also keeps Claude Code's memory in the brain. Without the plugin,
`claude mcp add --scope user kamar -- kamar mcp` adds the tools.

A session can also add a repository (a GitHub one kamar's access reaches, or a checkout on the server) and set
its gates, setup, base branch or project, mark it public, or accept the setup kamar proposed, with
`list_repos`, `add_repo` and `edit_repo`, each change once you agree to it; removing a repository, its secrets
and its automerge stay in Settings.

An idea you mention while you work is noted in kamar (`add_idea`), with its captures, and what you want done
is defined with you before anyone starts it: `create_issue` keeps an issue only with why, what changes, when
it is done and how each point is proved, what is left out and who decided what. The plugin's skill
`kamar:define-issue` has the method. A project whose issues are in Linear keeps both there.

Each Claude Code session hears only of the tasks it queued or chose to follow: `kamar watch`, run from the
session, prints a line when one of them is done, asks you something, stops short or is cancelled, and nothing
for the rounds in between. `--task`, `--repo`, `--project` and `--all` watch something else, and `--on` picks
which of those lines to print. It remembers where it was, so that started again it prints what happened
meanwhile, once. Of a repository, a project, an issue or all, the session hears what changes once it follows
them, not what had ended before. While a session has none running, what `add_task`, `start_task`,
`start_issue`, `answer_task` and `follow` give back reminds it to start one with Monitor. Without a watch
running, the plugin's hooks add the same lines to the session's context with your next message, and say how its
tasks stand when it starts or resumes; neither repeats what the other told. If kamar does not answer within two
seconds, they add nothing.

## What kamar proposes

What kamar proposes on its own waits for you in the app, or with `kamar proposals`, `kamar approve` and
`kamar reject`. What it proposes for the brain does not: [a reviewer settles
it](brain.md#who-decides-what-it-keeps).

When an issue you approved is not created, or its answer is lost, the proposal waits for you again, with
which are missing and why, in the app, in `kamar proposals` and in what your agents read with `status`. It is
tried again, or taken off the inbox with those left uncreated, in the app. Kamar does not propose again what
you left uncreated.
