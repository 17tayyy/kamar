# Answer or go on

When a task's agent asks the user something, the task waits; the user answers from the app and the same agent goes
on where it was, on the computer that ran it. A task that ended short, or a done one, takes the same box to be told how
to go on or what to change.

## Sub-features

- `ask-board` shows the waiting question in its card, with its options.
- `ask-panel` shows the question in the task beside the board, with the options and the field to answer it.
- `answer-send` sends the answer: the task is queued again, where it ran, and once the next round runs the answer
  shows in Session as what the user told the agent.
- `go-on` tells a stopped or done task how to go on, from the same box.
- `answer-mcp` answers with the MCP tool `answer_task`.

## How to get to it (user POV)

- The inbox, at `/`: the row of the task that asks, and the task beside it, `/?work=<id>`.
- `answer_task` from a Claude Code session.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`, and `$V worker` running, since the seeded task that asks ran on
  `verify-worker`.
- `A` holds the id of the seeded `asks` task, and `H` that of `needs_human` (`$V seed`).
- For a real round trip, a task made by [the worker journey](./worker-end-to-end.md) that waits for an answer.

- **The question in the inbox.** `$V browse ask-inbox goto=/ "expect=[data-inbox] [data-card=\"$A\"]::adiós" "wait=[data-work=\"$A\"]" sleep=400
  shot=inbox`: it is the first, so it is open from the start, with one `[data-option=<n>]` for each option. On the board,
  `goto=/board "wait=[data-card=\"$A\"] [data-asks]"`.
- **The question beside it.** `$V browse answer "goto=/?work=$A" "expect=[data-panel=work]::Should the farewell say adiós or hasta luego?" sleep=400 shot=asks`.
- **Pick an option.** Continue the same journey with `"click=[data-panel=work] [data-option=\"2\"]"` (or `press=2`) and
  `sleep=6000`: a pick waits 5 s behind a toast with «Undo» before it is sent.
  The row leaves the inbox at once and comes back if the toast is undone.
- **Answer in words.** `"goto=/?work=$A" "fill=[data-panel=work] textarea::adiós" "click=[data-deed=answer]" sleep=6000`.
- **The reviewer's stop.** `$V browse stop "goto=/?work=$H" "wait=[data-panel=work] [data-option]" sleep=400 shot=stop`:
  four options. The seed's is in English, whatever the settings say. One kamar asks while it runs is in
  the language of `strange.language` at that time, and stays in it when the setting changes.
- **Where it goes on.** `$V cli task-after-answer -- kamar task $A` says `queued`; within about 25 s
  `$RUN/logs/worker.log` says `<id> started` on the worker, which shows the answer reached the computer that ran it.
  The seeded task then fails with `the task's worktree is gone` (see Gotchas).
- **Go on with a stopped task.** `$V browse go-on "goto=/?work=$H" "fill=[data-panel=work] textarea::Read TZ." "click=[data-deed=answer]" sleep=6000 shot=after`.
  The server, with an agent free, takes it within a second: `$RUN/logs/server.log` says `<id> started` and then
  `failed: the task's worktree is gone`, and `$V cli go-on -- kamar task $H` says `failed` with that error. That the
  server took it again proves the go-on reached it; the round itself cannot run (see Gotchas).
- **MCP.** `$V mcp answer answer_task "{\"id\":\"$A\",\"answer\":\"adiós\"}"` answers without the app; the second
  view is `kamar task $A`.

## Gotchas

- A seeded task has a report but no worktree: once answered it is queued, taken where it ran, and fails with
  `the task's worktree is gone`. That is kamar's answer for a removed worktree, not a fault of the journey; the full
  round trip, answer included, is [the worker journey](./worker-end-to-end.md)'s.
- The answer shows in Session, `/?work=<id>&tab=session`, only once the next round ran, at the start of that round.
- Each of these journeys spends the seeded task it answers: pick an option, answer in words and answer by MCP need a
  waiting task each, so launch again between them or use a task of the worker journey.
- Going on with the seeded `needs_human` task races the server: it runs with `--agents 1` and nothing else queued, so
  the task is `queued` for well under a second and then `failed`. Do not assert `queued`; read the server log.
- The double asks only when the task's text has `[ask]`, once per worktree.
- The send button stays disabled until the box has text; `Control+Enter` in the box sends too.
- Answering an `asks` task with no worker running leaves it queued for `verify-worker`, which its card on the
  board says.
