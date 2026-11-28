# Tasks and a task's page

The user sees every task grouped by where it stands, opens one, and reviews it in its Review tab, split by a bar that
stays on top as the page scrolls into five parts, the one open in the address (`?tab=review&part=<part>`):

- **Summary** (`resumen`, the default, no `part`): what to do next with its button, the state and the reviewer's verdict
  in a line, a row for each other part saying what it holds, and the properties beside it.
- **Proofs** (`pruebas`): what was asked, each point of when it is done with its proof beside it, and the evidence.
- **Reviewer** (`revisor`): each round's verdict with its findings, severity and fix, the risk of its pull request,
  and the gates of the last round that ran them.
- **Activity** (`actividad`): who did what and when, every round whole.
- **More** (`mas`): what it learned, the runs with their cost, and how to go on with it in Claude Code.

The bar counts what a part holds: `Proofs 2/2`, `Reviewer 1`, `Activity 2`, `More 2`. A task that has not run yet has
no bar: one page with what it asks and how to start it. Changes and Session are the other two tabs.

## Sub-features

- `tasks-list` lists the tasks in groups: Backlog, Needs you, In review, Stopped short.
- `tasks-search` narrows the list by text.
- `tasks-board` shows the same tasks, under the same tabs and filter, as a board by where they stand.
- `task-parts` splits the Review tab in its five parts, with the bar on top and the part in the address.
- `task-rounds` shows in the activity each round: what the agent said (folded), the gates passed or failed, the review
  approved or not, with the time of what has one.
- `task-done-when` shows each point of when the task is done with the files that prove it, and its screenshots and
  videos inline, which open the viewer at that file.
- `task-findings` shows the last reviewer's verdict and findings with severity, file and line.
- `task-evidence` shows the evidence of a task without a «Done when»: a grid of screenshots and videos (first frame
  with ▶) that open in the viewer, the log as Markdown.
- `task-viewer` passes through a round's photos and videos in one sequence: arrows, ← and →, «3 / 12» with the file's
  name, «Open the original», Esc or ✕; on a phone, full screen, swipe sideways to pass, down to close, pinch to zoom.
- `task-next` shows what to do now: start, stop, answer the agent's question (the only place the page shows it), open
  or merge the pull request, ask for changes, go on or try again, with why it stopped.
- `task-props` shows, in Summary, repository, where it runs, branch, pull request, CI and gates; More has the runs:
  cost, tokens, agents' time and a bar by part.
- `task-session` shows, in the Session tab (`?tab=session`), what the agents did with the chat's thread: a line per
  round with how it ended, the reviewer's runs, reasoning folded, tools as cards (Bash with its output, edits with
  their diff, MCP), the checks and the verdict, and the chat's box: to the running agent (`say`) or to go on (`answer`).
  The seeded done task has its runs' logs: two rounds with the reviewer, and something the user said on the way.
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
- `D`, `G`, `A`, `F` and `H` hold the ids of the seeded `done` (with findings, evidence and two learned notes),
  `alone` (done, with a «Done when»), `asks`, `failed` and `needs_human` tasks:
  `D=$($V seed | python3 -c 'import json,sys;print(json.load(sys.stdin)["tasks"]["done"])')`, and the same with the others.

- **List and open.** Open Tasks and the done task. Run
  `$V browse tasks-page goto=/tasks "expect=.scroll::Greet in Spanish" "expect=.scroll::Needs you" shot=list "click=a.row[href=\"/tasks/$D\"]" url=/tasks/$D "expect=h1::Greet in Spanish" shot=done`.
  The list shows the five seeded tasks in their groups, and the page opens on the task.
- **Summary and properties.** In the same journey, add
  `"expect=.tk-state::Done" "expect=.tk-state::approved the change with 1 minor finding" "expect=.tk-parts::Reviewer 1" "expect=.props::verify-kamar-seed/demo" "expect=.props::#7"`.
  The page opens on Summary: the state and the verdict in a line, the bar with its counts, the repository and pull
  request #7 beside it.
- **The parts, by address and by the bar.** `$V browse task-parts "goto=/tasks/$D?tab=review&part=revisor" "expect=.tk-parts a.on::Reviewer" "expect=.scroll::the comment still says hello" "expect=.scroll::the second greeting still says hello" "expect=.scroll::Gates" "click=.tk-parts a[href*=part=mas]" "expect=.tk-parts a.on::More" "expect=.scroll::greeting-in-two-places" "expect=.scroll::Runs"`.
  A link with `part=` opens that part; Reviewer has both rounds' findings and the gates; More has the learned notes
  and the runs. On a phone (`VK_SIZE=390x844`) the bar scrolls sideways and, after `scroll=` to something low, still
  shows at the top of the shot.
- **From the Inbox.** `$V browse inbox-parts goto=/ "wait=[data-ib]" "click=[data-ib]:has-text(\"Greet in Spanish\")" "click=a.ib-link[href*=\"part=\"]" "expect=.tk-parts a.on::Proofs"`,
  and `"click=[data-ib]:has-text(\"Greet with today\")" press=Enter "expect=.tk-parts a.on::Reviewer"`: «See in the task» of a
  pull request opens Proofs, and a task the reviewer stopped opens on Reviewer.
- **Rounds, gates and review.** `"goto=/tasks/$D?tab=review&part=actividad" "expect=.feed::finished round 1" "expect=.feed::test fails" "expect=.feed::asked for changes" "click=text=asked for changes" "expect=.feed::the second greeting still says hello" "expect=.feed::finished round 2" "expect=.feed::approved the change"`.
  Round 1 failed its gate `test` and the review asked for changes with a Major finding on `greet.sh:3`, folded under its
  line until the click opens it; round 2 passed and was approved. Each line of the activity has its time.
- **Evidence.** `"goto=/tasks/$D?tab=review&part=pruebas" "wait=.evidence-shot img[alt=\"greeting.png\"]" "expect=.evidence::hola otra vez" "click=.evidence-shot" "wait=.vw img" shot=evidence-open press=Escape "gone=.vw"`.
  Proofs shows the task's text and its evidence: the screenshot opens in the viewer, and the log reads `hola otra vez`.
- **Done when, with its proofs.** `$V browse task-done-when "goto=/tasks/$G?tab=review&part=pruebas" "expect=.fd-head[aria-controls=fd-body-pruebas][aria-expanded=true]::Proofs" "expect=.scroll::Done when" "expect=.scroll::2 of 2 with their proof" "wait=.tk-shot img[alt=\"greeting-2-gl.png\"]" "wait=.tk-shot.is-video .vw-play" "expect=.scroll::1 screenshot · 1 video" "expect=.scroll::log.md" "expect=.scroll::Approved at the first try" shot=done-when`.
  Each point has its files beside it, its screenshot and its video (first frame with ▶) inline.
- **The viewer.** The seeded `alone` task (`$G`) left four screenshots and a video, `greeting-3-run.webm`, which its
  first point gives as proof:
  `$V browse task-viewer "goto=/tasks/$G?tab=review&part=pruebas" "click=.tk-shot.is-video" "wait=.vw video" "expect=.vw-count::3 / 5" press=ArrowLeft "wait=.vw img[alt=\"greeting-2-gl.png\"]" press=ArrowRight press=ArrowRight "expect=.vw-name::greeting-4-error.png" shot=viewer press=Escape "gone=.vw"`.
  `browse` has no swipe or pinch: on a phone (`VK_SIZE=390x844 VK_TOUCH=1`) drive them with a script of your own
  that sends `Input.dispatchTouchEvent` over CDP (one finger sideways or down, two apart to pinch).
- **Why it stopped, and what next.** Add `"goto=/tasks/$H" "expect=.props::The reviewer still blocks it after 2 rounds" shot=needs-human`,
  and for the failed task `"goto=/tasks/$F" "expect=.props::The computer running it stopped answering" "expect=.props::Try again" shot=failed`.
- **The question, once.** `$V browse task-asks goto=/tasks/$A "expect=.props::Should the farewell say adiós" shot=asks "goto=/tasks/$A?tab=review&part=actividad" "expect=.feed::asks you: answer in Next"`;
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
- `.feed` is in Activity and `.props` in Summary only; `expect` on another part does not find them.
- The activity folds what more a line has (what the agent said, a gate's output, an earlier review) in a closed
  `<details>`: `expect` reads only what shows, so click the line before expecting its text.
- The seed has no GitHub: the CI and the merge buttons of an open pull request need its activity, so the sidebar says
  kamar could not read the CI and Next offers to open the pull request instead of merging it.
- The seeded tasks have reports but no worktrees: the Changes tab shows what the report keeps, not a diff read from
  git. Only the done task has runs' logs; the others' Session tabs show what they ask and that no agent ran.
- A running task's Session reads its log every 2.5 s and when kamar says its agent did something: a run's log has no
  times, so «Thought» and the tools say no seconds there.
- Times are relative to the launch.
- `kamar task` prints the source as the demo checkout's path; the web shows `verify-kamar-seed/demo`, from its origin.
