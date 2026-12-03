# Answer or go on

When a task's agent asks the user something, the task waits; the user answers from the web and the same agent goes
on where it was, on the computer that ran it. A task that ended short, or a done one, takes the same box to be told how
to go on or what to change.

## Sub-features

- `ask-inbox` shows the waiting question in the inbox; picked, its quick view has the box to answer it.
- `ask-page` shows the question in the task's activity, with the box in its sidebar.
- `answer-send` sends the answer: the task is queued again, where it ran, and once the next round runs the answer
  shows as `You` in the activity.
- `go-on` tells a stopped or done task how to go on, from the same box.
- `answer-mcp` answers with the MCP tool `answer_task`.

## How to get to it (user POV)

- The inbox, at `/`, the row of the task that asks, and its quick view.
- The task's page, `/tasks/<id>`: the box in the sidebar.
- `answer_task` from a Claude Code session.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`, and `$V worker` running, since the seeded task that asks ran on
  `verify-worker`.
- `A` holds the id of the seeded `asks` task, and `H` that of `needs_human` (`$V seed`).
- For a real round trip, a task made by [the worker journey](./worker-end-to-end.md) that waits for an answer.

- **The question in the inbox.** `$V browse ask-inbox goto=/ "click=[data-ib^=\"ask:$A:\"]" "expect=.ib-quick .dc-q::Should the farewell say adiós or hasta luego?" shot=inbox`.
  The seeded question is a decision: the quick view shows it with one button per option (`.dc-opt`), the recommended
  one black with «Recommended», and «Another answer» for the box (see [the inbox](./inbox.md)).
- **The question on the page.** `$V browse answer "goto=/tasks/$A?tab=rounds" "expect=.feed::asks you: answer in Next" "goto=/tasks/$A" "expect=.tk-band .dc::adiós" shot=asks`.
  The question shows once, in the band on top; the activity, in the Rounds tab, only says the agent asks.
- **Pick an option.** Continue the same journey with `"click=.dc-opt:nth-child(2)"` (or `press=2`) and `sleep=6000`:
  a pick waits 5 s behind a toast with «Undo» before it is sent; then `"expect=.tk-where::verify-worker" shot=answered`.
  In the inbox the row leaves «Waiting for you» at once and comes back if the toast is undone.
- **Answer in words.** `"click=.dc-more button:nth-child(2)" "fill=.go-on textarea::adiós" "click=.go-on button.primary"`
  sends at once, as the questions without a decision do.
- **The reviewer's stop.** `$V browse stop goto=/tasks/$H "expect=.next .dc::The reviewer still finds problems" shot=stop`:
  four options; «Open the PR as it is», «I'll look at it myself» and «Cancel the task» take no note, so they are
  disabled while the note has text.
- **Where it goes on.** `$V cli task-after-answer -- kamar task $A` says `queued`; within about 25 s
  `$RUN/logs/worker.log` says `<id> started` on the worker, which shows the answer reached the computer that ran it.
  The seeded task then fails with `the task's worktree is gone` (see Gotchas).
- **Go on with a stopped task.** `$V browse go-on goto=/tasks/$H "click=.dc-more button:nth-child(2)" "fill=.go-on textarea::Read TZ." "click=.go-on button.primary" shot=after`.
  The server, with an agent free, takes it within a second: `$RUN/logs/server.log` says `<id> started` and then
  `failed: the task's worktree is gone`, and `$V cli go-on -- kamar task $H` says `failed` with that error (seen
  2026-11-18). That the server took it again proves the go-on reached it; the round itself cannot run (see Gotchas).
- **MCP.** `$V mcp answer answer_task "{\"id\":\"$A\",\"answer\":\"adiós\"}"` answers without the web; the second
  view is `kamar task $A`.

## Gotchas

- A seeded task has a report but no worktree: once answered it is queued, taken where it ran, and fails with
  `the task's worktree is gone` (seen 2026-11-18). That is kamar's answer for a removed worktree, not a fault of the
  journey; the full round trip, answer included, is [the worker journey](./worker-end-to-end.md)'s.
- The answer shows as `You` only once the next round ran, attached to that round.
- Going on with the seeded `needs_human` task races the server: it runs with `--agents 1` and nothing else queued, so
  the task is `queued` for well under a second and then `failed`. Do not assert `queued`; read the server log.
- The double asks only when the task's text has `[ask]`, once per worktree.
- The send button stays disabled until the box has text; `Control+Enter` in the box sends too.
- Answering an `asks` task with no worker running leaves it queued for `verify-worker`, which the page says.
