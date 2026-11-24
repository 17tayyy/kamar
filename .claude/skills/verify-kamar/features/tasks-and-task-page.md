# Tasks and a task's page

The user sees every task grouped by where it stands, opens one, and reads how it went: what was asked, each round of
the agent, the gates, the reviewer's verdict and findings, the evidence the agent left when it tried its change, the
pull request and the properties.

## Sub-features

- `tasks-list` lists the tasks in groups: Backlog, Needs you, In review, Stopped short.
- `tasks-search` narrows the list by text.
- `tasks-board` shows the same tasks, under the same tabs and filter, as a board by where they stand.
- `task-rounds` shows each round: what the agent said, the gates passed or failed, the review approved or not.
- `task-findings` shows the reviewer's findings with severity, file and line.
- `task-evidence` shows the evidence of a round: screenshots in a gallery that opens one large, the log as Markdown.
- `task-props` shows status, repository, where it runs, pull request, changes and times.
- `task-why` shows why a task stopped short, such as needing a person.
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
- `D` and `H` hold the ids of the seeded `done` and `needs_human` tasks:
  `D=$($V seed | python3 -c 'import json,sys;print(json.load(sys.stdin)["tasks"]["done"])')`, and the same with `needs_human`.

- **List and open.** Open Tasks and the done task. Run
  `$V browse tasks-page goto=/tasks "expect=.scroll::Greet in Spanish" "expect=.scroll::Needs you" shot=list "click=a.row[href=\"/tasks/$D\"]" url=/tasks/$D "expect=h1::Greet in Spanish" shot=done`.
  The list shows the five seeded tasks in their groups, and the page opens on the task.
- **Rounds, gates and review.** In the same journey, add
  `"expect=.feed::finished round 1" "expect=.feed::failed" "expect=.feed::asked for changes" "expect=.feed::the second greeting still says hello" "expect=.feed::finished round 2" "expect=.feed::approved the change"`.
  Round 1 failed its gate `test` and the review asked for changes with a Major finding on `greet.sh:3`; round 2
  passed and was approved.
- **Evidence.** Add `"expect=.feed::Tried end to end" "wait=.evidence-shot img[alt=\"greeting.png\"]" "expect=.evidence::hola otra vez" "click=.evidence-shot" "wait=.evidence-view img" shot=evidence-open press=Escape`.
  The round shows `2 files of evidence`, the screenshot opens large, and the log reads `hola otra vez`.
- **Properties.** Add `"expect=.props::Done" "expect=.props::verify-kamar-seed/demo" "expect=.props::#7"`. The
  sidebar says Done, the repository and pull request #7.
- **Why it stopped.** Add `"goto=/tasks/$H" "expect=.feed::the reviewer still blocks it after 2 rounds" shot=needs-human`.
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
- The seeded tasks have reports but no worktrees: the Session and Changes tabs show what the report keeps, not a diff
  read from git.
- Times are relative to the launch.
- `kamar task` prints the source as the demo checkout's path; the web shows `verify-kamar-seed/demo`, from its origin.
