# Answer or go on

When a task's agent asks the user something, the task waits; the user answers from the app and the same agent goes
on where it was, on the computer that ran it. A task that ended short, or a done one, takes the same box to be told how
to go on or what to change.

## Sub-features

- `ask-inbox` shows the waiting question in the inbox; picked, its quick view has the options and the box to answer it.
- `ask-page` shows the question in the band at the top of the task's page, and in Rounds only that the agent asks.
- `answer-send` sends the answer: the task is queued again, where it ran, and once the next round runs the answer
  shows in Rounds as what the user told the agent.
- `go-on` tells a stopped or done task how to go on, from the same box.
- `answer-mcp` answers with the MCP tool `answer_task`.

## How to get to it (user POV)

- The inbox, at `/`, the row of the task that asks, and its quick view.
- The task's page, `/tasks/<id>`: the band at the top.
- `answer_task` from a Claude Code session.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`, and `$V worker` running, since the seeded task that asks ran on
  `verify-worker`.
- `A` holds the id of the seeded `asks` task, and `H` that of `needs_human` (`$V seed`);
  `NEXT='section[aria-label="Next"]'` and `QUICK='aside[aria-label="Quick view"]'` shorten the steps.
- For a real round trip, a task made by [the worker journey](./worker-end-to-end.md) that waits for an answer.

- **The question in the inbox.** `$V browse ask-inbox goto=/ "click=[data-ib^=\"ask:$A:\"]" "expect=$QUICK::Should the farewell say adiós or hasta luego?" "expect=$QUICK::Recommended" sleep=400 shot=inbox`.
  The seeded question is a decision: the quick view shows it with one button per option, in a `[role=group]` named after
  the question, the recommended one marked «Recommended», and «Another answer» for the box (see [the inbox](./inbox.md)).
- **The question on the page.** `$V browse answer "goto=/tasks/$A?tab=rounds" "expect=[role=tabpanel]::asks you: answer in Next" goto=/tasks/$A "expect=$NEXT::adiós" sleep=400 shot=asks`.
  The question shows once, in the band on top; the activity, in the Rounds tab, only says the agent asks.
- **Pick an option.** Continue the same journey with `"click=[role=group][aria-label^=\"Should the farewell\"] button:has-text(\"hasta luego\")"` (or `press=2`), `"wait=text=You chose"` and
  `sleep=6000`: a pick waits 5 s behind a toast with «Undo» before it is sent; then `"expect=main::verify-worker" shot=answered`.
  In the inbox the row leaves «Waiting for you» at once and comes back if the toast is undone.
- **Answer in words.** `"click=$NEXT >> role=button[name=/^Another answer/]" "fill=$NEXT textarea::adiós" "click=$NEXT >> role=button[name=\"Answer\"]" "wait=text=Answer sent"`
  sends at once, as the questions without a decision do.
- **The reviewer's stop.** `$V browse stop goto=/tasks/$H "expect=$NEXT::The reviewer still finds problems" sleep=400 shot=stop`:
  four options; «Open the PR as it is», «I'll look at it myself» and «Cancel the work» take no note, so they are
  disabled while the note has text. The seed's is in English, whatever the settings say. One kamar asks while it runs is in
  the language of `strange.language` at that time, and stays in it when the setting changes.
- **Where it goes on.** `$V cli task-after-answer -- kamar task $A` says `queued`; within about 25 s
  `$RUN/logs/worker.log` says `<id> started` on the worker, which shows the answer reached the computer that ran it.
  The seeded task then fails with `the task's worktree is gone` (see Gotchas).
- **Go on with a stopped task.** `$V browse go-on goto=/tasks/$H "click=$NEXT >> role=button[name=/^Another answer/]" "fill=$NEXT textarea::Read TZ." "click=$NEXT >> role=button[name=/^(Go on|Answer)$/]" sleep=400 shot=after`.
  The server, with an agent free, takes it within a second: `$RUN/logs/server.log` says `<id> started` and then
  `failed: the task's worktree is gone`, and `$V cli go-on -- kamar task $H` says `failed` with that error. That the
  server took it again proves the go-on reached it; the round itself cannot run (see Gotchas).
- **MCP.** `$V mcp answer answer_task "{\"id\":\"$A\",\"answer\":\"adiós\"}"` answers without the app; the second
  view is `kamar task $A`.

## Gotchas

- A seeded task has a report but no worktree: once answered it is queued, taken where it ran, and fails with
  `the task's worktree is gone`. That is kamar's answer for a removed worktree, not a fault of the journey; the full
  round trip, answer included, is [the worker journey](./worker-end-to-end.md)'s.
- The answer shows in Rounds only once the next round ran, attached to that round.
- Each of these journeys spends the seeded task it answers: pick an option, answer in words and answer by MCP need a
  waiting task each, so launch again between them or use a task of the worker journey.
- Going on with the seeded `needs_human` task races the server: it runs with `--agents 1` and nothing else queued, so
  the task is `queued` for well under a second and then `failed`. Do not assert `queued`; read the server log.
- The double asks only when the task's text has `[ask]`, once per worktree.
- The send button stays disabled until the box has text; `Control+Enter` in the box sends too.
- Answering an `asks` task with no worker running leaves it queued for `verify-worker`, which the page says.
