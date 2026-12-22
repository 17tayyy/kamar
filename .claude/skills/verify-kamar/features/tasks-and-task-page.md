# Tasks and a task's page

The user sees every task grouped by where it stands and opens one. A task's page has, under its title, a line with
its repository, branch, computer, pull request, rounds, time and cost, and right under them a row of tabs
(`[role=tablist]` named «Parts of the task»), the open one in the address (`?tab=<tab>`). Summary starts with a band
across its width with where the task is and what to do (`section[aria-label="Next"]`): the icon, title and sentence of
Next, a line of facts (proofs X of Y, gates X of Y, findings unresolved, CI) and its buttons, or the box to answer
under it:

- **Summary** (`summary`, the default, no `tab`): what it did (the brief of its pull request, or the last verdict),
  what its agent said in the last round, the points of when it is done with a ✓ and how many files prove each, which
  lead to Proofs, what it learned, its runs with their cost and how to go on in Claude Code; and beside them
  **Pending** (an `aside`): the unresolved findings with Fix / Not real, or «Nothing waits for you here.».
- **Proofs** (`proofs`): what was asked, each point of when it is done with its proof beside it, and the evidence.
- **Reviewer** (`reviewer`): each round's verdict with its findings, severity and fix, the risk of its pull request,
  and the gates of the last round that ran them.
- **Rounds** (`rounds`): who did what and when, every round whole.
- **Changes** (`changes`) and **Session** (`session`): the rest of the page under the tabs: the diff, and the agents'
  thread alone, in the middle.

The tabs count what they hold: `Proofs 2`, `Reviewer 1 open`, `Rounds 2`, `Changes +2 −2`. A task that has not run yet
has no tabs: one page with what it asks and the band to start it. Old links (`?tab=review&part=pruebas|revisor|actividad|mas`)
still open Proofs, Reviewer, Rounds and Summary, where what `mas` held (runs, how to go on, notes) is now.

## Sub-features

- `tasks-list` lists the tasks in groups: Backlog, Queued, Running, Needs you, In review, Done, Unsuccessful.
- `tasks-search` narrows the list by text.
- `tasks-board` shows the same tasks, under the same tabs and filter, as a board by where they stand.
- `task-tabs` splits the page in its six tabs, with the tab in the address and old `part=` links kept.
- `task-rounds` shows in Rounds each round: what the agent said (folded), the gates passed or failed, the review
  approved or not, with the time of what has one.
- `task-done-when` shows each point of when the task is done with the files that prove it, and its screenshots and
  videos inline, which open the viewer at that file.
- `task-findings` shows the last reviewer's verdict and findings with severity, file and line.
- `task-evidence` shows the evidence of a task without a «Done when»: a grid of screenshots and videos that open in the
  viewer, the log as Markdown.
- `task-viewer` passes through a round's photos and videos in one sequence: arrows, ← and →, «3 / 12» with the file's
  name, «Open the original», Esc or ✕; on a phone, full screen, swipe sideways to pass, down to close, pinch to zoom.
- `task-next` shows what to do now: start, stop, answer the agent's question (the only place the page shows it), open
  or merge the pull request, ask for changes, go on or try again, with why it stopped.
- `task-band` shows at the top of Summary, in every state of Next, where the task is, its facts (proofs, gates,
  findings, CI) and its buttons.
- `task-session` shows, in the Session tab (`?tab=session`), what the agents did with the chat's thread: a line per
  round with how it ended, the reviewer's runs, reasoning folded, tools as cards (Bash with its output, edits with
  their diff, MCP), the checks and the verdict, and the chat's box: to the running agent (`say`) or to go on (`answer`).
  The seeded done task has its runs' logs: two rounds with the reviewer, and something the user said on the way.
- `tasks-cli` lists and shows tasks with `kamar tasks` and `kamar task <id>`.
- `tasks-mcp` gives the same with the MCP tools `list_tasks` and `get_task`.

## How to get to it (user POV)

- The sidebar's Work, or `G T`, at `/tasks`, then a row.
- A task's address, `/tasks/<id>`.
- `kamar tasks` and `kamar task <id>` in a terminal.
- `list_tasks` and `get_task` from a Claude Code session with kamar's plugin.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`.
- `D`, `G`, `A`, `F` and `H` hold the ids of the seeded `done` (with findings, evidence and two learned notes),
  `alone` (done, with a «Done when»), `asks`, `failed` and `needs_human` tasks:
  `D=$($V seed | python3 -c 'import json,sys;print(json.load(sys.stdin)["tasks"]["done"])')`, and the same with the others.
- `NEXT='section[aria-label="Next"]'`, `PANEL='[role=tabpanel]'` and `OPEN='[role=tab][aria-selected=true]'` shorten the
  steps below.

- **List and open.** Open Work and the done task. Run
  `$V browse tasks-page goto=/tasks "expect=main::Greet in Spanish" "expect=main::Needs you" sleep=400 shot=list "click=main >> a[href=\"/tasks/$D\"]" url=/tasks/$D "expect=h1::Greet in Spanish" sleep=400 shot=done`.
  The list shows the seeded tasks in their groups, and the page opens on the task.
- **Band and summary.** In the same journey, add
  `"expect=main::verify-kamar-seed/demo" "wait=main >> a[href=\"/pulls/verify-kamar-seed/demo/7\"]" "expect=$NEXT::Pull request #7 is a draft" "expect=$NEXT::Gates 1 of 1" "expect=$NEXT::1 finding unresolved" "expect=$NEXT::Open the pull request" "expect=$OPEN::Summary" "expect=role=tab[name=/^Reviewer/]::1 open" "expect=$PANEL::What it did" "expect=$PANEL aside::the comment still says hello"`.
  Without a click the page shows the band with its facts and buttons and Summary with what it did, its evidence and,
  in Pending, the minor finding with Fix / Not real.
- **The tabs, by click and by address.** `$V browse task-tabs goto=/tasks/$D "click=role=tab[name=/^Reviewer/]" "url=/tasks/$D?tab=reviewer" "expect=$PANEL::the comment still says hello" "expect=$PANEL::the second greeting still says hello" "expect=$PANEL::Gates" sleep=400 shot=reviewer "click=role=tab[name=/^Summary/]" "url=/tasks/$D" "expect=$PANEL::Runs" "expect=$PANEL::greeting-in-two-places" "expect=$PANEL::Go on in Claude Code" sleep=400 shot=summary`.
  Reviewer has both rounds' findings and the gates; Summary has the learned notes, the runs and how to go on.
  On a phone (`VK_SIZE=390x844`) the band piles up and the row of tabs scrolls sideways to the open one.
- **Old links.** `$V browse task-old-links "goto=/tasks/$D?tab=review&part=revisor" "expect=$OPEN::Reviewer" "goto=/tasks/$D?tab=review&part=pruebas" "expect=$OPEN::Proofs" "goto=/tasks/$D?tab=review&part=actividad" "expect=$OPEN::Rounds" "goto=/tasks/$D?tab=review&part=mas" "expect=$OPEN::Summary"`.
- **From the Inbox.** `$V browse inbox-tabs goto=/ "click=[data-ib]:has-text(\"Greet in Spanish\")" "click=aside[aria-label=\"Quick view\"] >> a:has-text(\"See in the task\")" "expect=$OPEN::Proofs" sleep=400 shot=proofs`,
  and `$V browse inbox-stopped goto=/ "click=[data-ib]:has-text(\"Greet with today\")" press=Enter "expect=$OPEN::Reviewer" sleep=400 shot=reviewer`: «See in the task» of a
  pull request opens Proofs, and a task the reviewer stopped opens on Reviewer.
- **Rounds, gates and review.** `$V browse task-rounds "goto=/tasks/$D?tab=rounds" "expect=$PANEL::finished round 1" "expect=$PANEL::test fails" "expect=$PANEL::asked for changes" "click=$PANEL summary:has-text(\"asked for changes\")" "expect=$PANEL::the second greeting still says hello" "expect=$PANEL::finished round 2" "expect=$PANEL::approved the change" sleep=400 shot=rounds`.
  Round 1 failed its gate `test` and the review asked for changes with a Major finding on `greet.sh:3`, folded under its
  line until the click opens it; round 2 passed and was approved. Each line of the activity has its time.
- **Evidence.** `$V browse task-evidence "goto=/tasks/$D?tab=proofs" "wait=$PANEL img[alt=\"greeting.png\"]" "expect=$PANEL::hola otra vez" "click=$PANEL button[title=\"greeting.png\"]" "wait=role=dialog[name=\"Evidence viewer\"] >> img" sleep=400 shot=evidence-open press=Escape "gone=role=dialog[name=\"Evidence viewer\"]"`.
  Proofs shows the task's text and its evidence: the screenshot opens in the viewer, and the log reads `hola otra vez`.
- **Done when, with its proofs.** `$V browse task-done-when goto=/tasks/$G "expect=$NEXT::Proofs 2 of 2" "expect=$PANEL::2 of 2 with their proof" "click=$PANEL a[href=\"/tasks/$G?tab=proofs\"]" "url=/tasks/$G?tab=proofs" "expect=$PANEL::Done when" "wait=$PANEL img[alt=\"greeting-2-gl.png\"]" "wait=role=button[name=\"Play greeting-3-run.webm\"]" "expect=$PANEL::1 screenshot · 1 video" "expect=$PANEL::log.md" sleep=400 shot=done-when`.
  Summary lists the points with a ✓ and their files; a point opens Proofs, where each has its files beside it, its
  screenshot and its video (first frame with ▶) inline.
- **The viewer.** The seeded `alone` task (`$G`) left four screenshots and a video, `greeting-3-run.webm`, which its
  first point gives as proof. With `VIEW='role=dialog[name="Evidence viewer"]'`:
  `$V browse task-viewer "goto=/tasks/$G?tab=proofs" "click=role=button[name=\"Play greeting-3-run.webm\"]" "wait=$VIEW >> video" "expect=$VIEW::3 / 5" press=ArrowLeft "wait=$VIEW >> img[alt=\"greeting-2-gl.png\"]" press=ArrowRight press=ArrowRight "expect=$VIEW::greeting-4-error.png" sleep=400 shot=viewer press=Escape "gone=$VIEW"`.
  `browse` has no swipe or pinch: on a phone (`VK_SIZE=390x844 VK_TOUCH=1`) drive them with a script of your own
  that sends `Input.dispatchTouchEvent` over CDP (one finger sideways or down, two apart to pinch).
- **Why it stopped, and what next.** `$V browse task-stopped goto=/tasks/$H "expect=$NEXT::The reviewer still finds problems" sleep=400 shot=needs-human goto=/tasks/$F "expect=$NEXT::computer running it stopped answering" "expect=$NEXT::Try again" sleep=400 shot=failed`.
- **The question, once.** `$V browse task-asks goto=/tasks/$A "expect=$NEXT::Should the farewell say adiós" sleep=400 shot=asks "goto=/tasks/$A?tab=rounds" "expect=$PANEL::asks you: answer in Next"`:
  Rounds points to Next instead of asking again.
- **A running task.** The seed has none: write `400` in `$RUN/plan-frees-in` and queue
  `$V cli add-running -- kamar add --repo $RUN/src/demo --task "Greet in Portuguese [plan-limit]"` (the demo's local
  path; its GitHub name does not clone). It stays running, waiting for the plan:
  `$V browse task-running goto=/tasks/<id> "expect=$NEXT::An agent is working on it" "expect=$NEXT::Stop" sleep=400 shot=running`.
- **Search.** The search is behind Filter: `$V browse tasks-search goto=/tasks "click=role=button[name=\"Filter\"]" "fill=input[type=search]::French" "expect=main::Greet in French" "gone=main >> text=Greet in Spanish" sleep=400 shot=search`.
- **Board.** `$V browse tasks-board goto=/tasks "click=role=button[name=\"Board\"]" "expect=section[aria-label=\"In review\"]::Greet in Spanish" sleep=400 shot=board "click=role=button[name=/^Unsuccessful/]" "wait=section[aria-label=\"Unsuccessful\"]" sleep=400 shot=unsuccessful`.
  The board has Backlog, Running, Needs you, In review and Done, with Unsuccessful folded on the right; the choice
  of view stays after a reload.
- **Terminal.** `$V cli tasks -- kamar tasks` lists the seeded tasks with their states and `#7` on the done one;
  `$V cli task-done -- kamar task $D` shows both rounds, `FAIL test`, `review: changes asked`, `ok   test`,
  `review: approved` and the draft pull request #7.
- **MCP.** `$V mcp get-task get_task "{\"id\":\"$D\"}"` returns `"state":"done"`, two rounds and two evidence files
  with their `url`; `$V mcp list-tasks list_tasks '{"state":"needs_human"}'` returns the needs_human task.

## Gotchas

- `main` scrolls inside the window: a `shot` shows the top only; use `scroll=<selector>` first for the lower part, or
  rely on the video.
- Each tab renders only its own content, and only Summary, Proofs, Reviewer and Rounds are a `[role=tabpanel]`: for
  Changes, Session and a task that has not run, `expect` on `main`. The title, its line and the tabs are on every tab;
  the band only in Summary, and in a task that has not run yet, which has no tabs.
- `expect` reads the first element the selector finds: `role=tab[name=/^Reviewer/]` starts with `^` because a tab's name
  carries its count.
- The activity folds what more a line has (what the agent said, a gate's output, an earlier review) in a closed
  `<details>`: `expect` reads only what shows, so click the line before expecting its text.
- The seeded pull requests are on no GitHub: the CI and the merge buttons of an open one need its activity, so on their
  tasks the band says «CI not read» and Next offers to open the pull request instead of merging it. For the CI and the
  merge, `launch --github` and look at the page of a task whose pull request kamar opened there, with
  `$V github check <n> tests pending|failure|success` ([github.md](./github.md)).
- The seeded tasks have reports but no worktrees: the Changes tab shows what the report keeps, not a diff read from
  git. Only the done task has runs' logs; the others' Session tabs show what they ask and that no agent ran.
- A running task's Session reads its log every 2.5 s and when kamar says its agent did something: a run's log has no
  times, so «Thought» and the tools say no seconds there.
- Times are relative to the launch.
- `kamar task` prints the source as the demo checkout's path; the app shows `verify-kamar-seed/demo`, from its origin.
