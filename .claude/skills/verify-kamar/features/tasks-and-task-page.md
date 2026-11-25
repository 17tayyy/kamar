# Tasks and a task's page

The user sees every task grouped by where it stands, opens one, and reviews it in its Review tab: what was asked, each
point of when it is done with its proof beside it, the reviewer's verdict, findings and the risk of its pull request,
and who did what and when; beside it, what to do next with its button, the properties, the runs with their cost and
what it learned. Changes and Session are the other two tabs.

## Sub-features

- `tasks-list` lists the tasks in groups: Backlog, Needs you, In review, Stopped short.
- `tasks-search` narrows the list by text.
- `tasks-board` shows the same tasks, under the same tabs and filter, as a board by where they stand.
- `task-rounds` shows in the activity each round: what the agent said (folded), the gates passed or failed, the review
  approved or not, with the time of what has one.
- `task-done-when` shows each point of when the task is done with the files that prove it, and its screenshots inline.
- `task-findings` shows the last reviewer's verdict and findings with severity, file and line.
- `task-evidence` shows the evidence of a task without a «Done when»: screenshots that open large, the log as Markdown.
- `task-next` shows what to do now: start, stop, answer the agent's question (the only place the page shows it), open
  or merge the pull request, ask for changes, go on or try again, with why it stopped.
- `task-props` shows status, repository, where it runs, branch, gates, CI, pull request, and the runs: cost, tokens,
  agents' time and a bar by part.
- `tasks-cli` lists and shows tasks with `kamar tasks` and `kamar task <id>`.
- `tasks-mcp` gives the same with the MCP tools `list_tasks` and `get_task`.

## How to get to it (user POV)

- The rail's Work, at `/tasks`, then a row.
- A task's address, `/tasks/<id>`.
- `kamar tasks` and `kamar task <id>` in a terminal.
- `list_tasks` and `get_task` from a Claude Code session with kamar's plugin.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`.
- `D`, `G`, `A`, `F` and `H` hold the ids of the seeded `done`, `alone` (done, with a «Done when»), `asks`, `failed`
  and `needs_human` tasks:
  `D=$($V seed | python3 -c 'import json,sys;print(json.load(sys.stdin)["tasks"]["done"])')`, and the same with the others.

- **List and open.** Open Tasks and the done task. Run
  `$V browse tasks-page goto=/tasks "expect=.scroll::Greet in Spanish" "expect=.scroll::Needs you" shot=list "click=a.row[href=\"/tasks/$D\"]" url=/tasks/$D "expect=h1::Greet in Spanish" shot=done`.
  The list shows the five seeded tasks in their groups, and the page opens on the task.
- **Rounds, gates and review.** In the same journey, add
  `"expect=.feed::finished round 1" "expect=.feed::test fails" "expect=.feed::asked for changes" "click=text=asked for changes" "expect=.feed::the second greeting still says hello" "expect=.feed::finished round 2" "expect=.feed::approved the change" "expect=.scroll::approved the change with 1 minor finding"`.
  Round 1 failed its gate `test` and the review asked for changes with a Major finding on `greet.sh:3`, folded under its
  line until the click opens it; round 2 passed and was approved, which the Review section shows. Each line of the
  activity has its time.
- **Evidence.** Add `"expect=.feed::tried the change end to end" "wait=.evidence-shot img[alt=\"greeting.png\"]" "expect=.evidence::hola otra vez" "click=.evidence-shot" "wait=.evidence-view img" shot=evidence-open press=Escape`.
  The round shows `2 files of evidence`, the screenshot opens large, and the log reads `hola otra vez`.
- **Properties.** Add `"expect=.props::Done" "expect=.props::verify-kamar-seed/demo" "expect=.props::#7" "expect=.props::Runs"`.
  The sidebar says Done, the repository, pull request #7 and what its runs cost.
- **Done when, with its proofs.** `$V browse task-done-when goto=/tasks/$G "expect=.scroll::Done when" "expect=.scroll::2 of 2 with their proof" "wait=.tk-shot img[alt=\"greeting.png\"]" "expect=.scroll::log.md" "expect=.scroll::Approved at the first try" shot=done-when`.
  Each point has its file beside it, the screenshot inline.
- **Why it stopped, and what next.** Add `"goto=/tasks/$H" "expect=.props::The reviewer still blocks it after 2 rounds" shot=needs-human`,
  and for the failed task `"goto=/tasks/$F" "expect=.props::The computer running it stopped answering" "expect=.props::Try again" shot=failed`.
- **The question, once.** `$V browse task-asks goto=/tasks/$A "expect=.props::Should the farewell say adiós" "expect=.feed::asks you: answer in Next" shot=asks`;
  the page's text has the question once (`document.querySelector(".scroll").innerText` counts one «hasta luego»).
- **Search.** The search is behind Filter: `$V browse tasks-search goto=/tasks click=.wb-filter "fill=input[type=search]::French" "expect=.scroll::Greet in French" "gone=text=Greet in Spanish" shot=search`.
- **Board.** `$V browse tasks-board goto=/tasks "click=button[aria-label=Board]" "wait=.wb-board" "expect=.wb-board::Greet in Spanish" sleep=400 shot=board "click=.wb-folded" "wait=section[aria-label=\"Stopped short\"]" sleep=400 shot=stopped`.
  The board has Backlog, Running, Needs you, In review and Done, with Stopped short folded on the right; the choice
  of view stays after a reload. Compare with `docs/rediseno/tablero.png`.
- **Terminal.** `$V cli tasks -- kamar tasks` lists the five tasks with their states and `#7` on the done one;
  `$V cli task-done -- kamar task $D` shows both rounds, `FAIL test`, `review: changes asked`, `ok   test`,
  `review: approved` and the draft pull request #7.
- **MCP.** `$V mcp get-task get_task "{\"id\":\"$D\"}"` returns `"state":"done"`, two rounds and two evidence files
  with their `url`; `$V mcp list-tasks list_tasks '{"state":"needs_human"}'` returns the needs_human task.

## Gotchas

- The page's content scrolls inside `.scroll`: a `shot` shows the top only; use `scroll=<selector>` first for the lower
  part, or rely on the video.
- The activity folds what more a line has (what the agent said, a gate's output, an earlier review) in a closed
  `<details>`: `expect` reads only what shows, so click the line before expecting its text.
- The seed has no GitHub: the CI and the merge buttons of an open pull request need its activity, so the sidebar says
  kamar could not read the CI and Next offers to open the pull request instead of merging it.
- The seeded tasks have reports but no worktrees: the Session and Changes tabs show what the report keeps, not a diff
  read from git.
- Times are relative to the launch.
- `kamar task` prints the source as the demo checkout's path; the web shows `verify-kamar-seed/demo`, from its origin.
