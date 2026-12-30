# A work, open beside a page

A task with its pull request, or someone else's pull request, open at the right of [the inbox](./inbox.md), at
`/?work=<task id>` or `/?work=<owner>/<name>/<number>`, or of [the board](./board.md), at `/board?work=…`. It is drawn from one
answer, `GET /api/work/…`. It opens the same beside [the pull requests](./pulls.md), at `/pulls?work=…`, where `J` and `K` pass along that list.

## Sub-features

- `work-open`: a card opens it; `F` gives it the whole page, but in the inbox, `J` and `K` pass along its list, `Esc` closes it.
- `work-github`: a pull request says its repository and its number under its title, with a button that opens it on GitHub, on
  every page and on a phone.
- `work-tabs`: Summary, Proofs, Rounds, Changes, Conversation and Session, only those with something.
- `work-foot`: what can be done with it, by its state.
- `work-review`: «Review», over the pull requests that wait, opens them one at a time; what is decided gives way to the next.
- `work-secret`: the key a task lacks, written in its field.
- `work-code`: a change of thousands of lines, drawn in blocks as they come near. The seeded `big` has one.
- `work-waits`: one that waits to start has its text, computer, start and what it goes behind changed in it, and is discarded.
- `work-anew`: one that did not work out and whose agent cannot go on starts over as another work.
- `work-why`: one that did not work out says what happened, what kamar recommends and what each button does, with the error
  folded; [the inbox](./inbox.md) has how to see each kind.
- `work-apart`: what the user asked after the merge, when its agent can no longer go on, opens written in the panel of an
  issue, with `[data-deed=apart]`.
- `work-viewer`: the pictures and videos of a round open over the page, one at a time: arrows, ← and →, «3 / 5» with the
  file's name, «Open the original», Esc or ✕; on a phone, sideways to pass, down to close and two fingers to zoom.
- `work-terminal`: the same works, listed and one whole, with `kamar tasks` and `kamar task <id>`.
- `work-mcp`: the same from a session, with `list_tasks` and `get_task`.

## Driving it with verify-kamar

- It opens as the inbox and the board do: see [the inbox](./inbox.md).
- The handles: `[data-panel=work]`, with `data-work` and `data-wide`; `[data-work-tab=summary|proofs|rounds|changes|talk|session]`;
  `[data-option=<n>]`; `[data-deed=start|tell|stop|answer|secret|without|merge|sure|hold|changes|send|resume|anew|drop]`; `[data-decision=<id>]`; `[data-confirm]`;
  `[data-file="<path>"]`; `[data-review]`; `[data-pull-of]`, its repository and number, and `[data-on-github]`, the button. In its windows, `[data-deed=stop-sure]` and `[data-deed=move-sure]`. In one
  that waits to start, `[data-shown="<name>"]` opens a text as its field, `[data-picks="<name>"]` a list and
  `[data-pick="<value>"]` takes one of it; `[data-demoted]` and `[data-unsent-text]` are what it says above.
- Merging needs a GitHub: `$V launch --github`, or the tests of `ui/src/app/WorkPanel.test.tsx`.
- `P`, `B` and `A` are the ids of the seeded `done`, `big` and `asks`; `ON="goto=/ wait=[data-inbox]"`.

- **A pull request.** `VK_SIZE=1440x900 $V browse open-work $ON "click=[data-card=\"$P\"]" "wait=[data-work=\"$P\"]"
  "click=[data-work-tab=proofs]" "click=[data-work-tab=changes]" "wait=[data-code]"
  "click=[data-deed=changes]" "fill=[data-foot] textarea::Say it in capitals" "click=[data-deed=send]"
  "gone=[data-work=\"$P\"]"`. The seeded task has no worktree, so it then fails with `the task's worktree is gone`: that is
  the change reaching kamar.
- **The viewer.** The seeded `alone`, `G`, left four pictures and a video, `greeting-3-run.webm`. With
  `VIEW='role=dialog[name="Evidence viewer"]'`: `$V browse evidence-viewer $ON "goto=/?work=$G&tab=proofs"
  'click=[data-work-body] >> role=button[name="Play greeting-3-run.webm"]' "wait=$VIEW >> video" "expect=$VIEW::3 / 5"
  press=ArrowLeft "wait=$VIEW >> img[alt=\"greeting-2-gl.png\"]" press=ArrowRight press=ArrowRight
  "expect=$VIEW::greeting-4-error.png" sleep=400 shot=viewer press=Escape "gone=$VIEW"`. In Summary,
  `"click=[data-work-body] button:has-text(\"greeting-2-gl.png\")"` opens it at that one. `browse` has no swipe down nor
  pinch: on a phone they need a script of your own that sends `Input.dispatchTouchEvent` over CDP.
- **What it holds.** `$V browse work-parts $ON "goto=/?work=$P&tab=rounds" "expect=[data-work-body]::Built, with checks in red"
  "expect=[data-work-body]::the second greeting still says hello" "expect=[data-work-body]::Both greetings say hola now" shot=rounds
  "goto=/?work=$P&tab=session" "wait=[data-session]" shot=session "goto=/?work=$G" "expect=[data-work-body]::greeting-2-gl.png"
  shot=done-when "goto=/?work=$H" "expect=[data-panel=work]::The reviewer still finds problems" shot=stopped`, with `H` the
  seeded `needs_human`: the rounds have their checks, findings and what the reviewer said.
- **In the terminal.** `$V cli tasks -- kamar tasks` lists the seeded ones with their states, and `#7` beside `done`;
  `$V cli task-done -- kamar task $P` has both rounds, `FAIL test`, `review: changes asked`, `ok   test`, `review: approved`
  and the draft pull request #7.
- **From a session.** `$V mcp list-tasks list_tasks '{"state":"needs_human"}'` gives the seeded `needs_human` alone, and
  `$V mcp get-task get_task "{\"id\":\"$P\"}"` has `"state":"done"`, two rounds and two files of evidence with their `url`.
- **Going through what waits.** `$V browse review $ON "wait=[data-work=\"$A\"]" press=1 "gone=[data-work=\"$A\"]"`: the next
  opens by itself. A number answers at once, and the toast undoes it for 5 seconds. For the pull requests alone, `goto=/pulls
  "click=[data-review]"`.
- **A key.** The agent double never lacks one: after launch, have the run's own copy, `$RUN/bin/claude`, answer
  `SECRET FOR THE USER` and a name to a task that says `[secret]`, beside its branch for `[ask]`. Then
  `"fill=input[name=secret]::demo-value" "click=[data-deed=secret]"`, and the value is in nothing under `$RUN/agent` or
  `$RUN/logs`.
- **A decision of a pull request.** kamar settles those of the seeded #8 alone at launch, so only the comment it drafted
  waits. To have them ask, delete the rows of `pull_answers` in the run's `$RUN/server/data/kamar.db`, with the server up.
  Then, at `/?work=verify-kamar-seed/demo/8&in=waiting&review=1`, `1` has the first changed and another `1` leaves the
  second. It stays, as the comment comes 5 seconds later, and gives way to the next once that is dropped: `"press=1"
  "press=1" "expect=[data-panel=work]::Review comment, waiting for your OK" "click=button:has-text(\"Drop it\")"
  "gone=[data-work=\"verify-kamar-seed/demo/8\"]"`.
- **Two decisions of a task to change.** The seed has none that can go on: copy the row of #8 in `pulls` with another
  number, and the `task_id` of a task the double did, whose `pr_number` and `pr_url` then name it. With the only place for
  an agent busy, `"press=2" sleep=6500 "press=2"` has both changed, and its `reply` in `tasks` says both.
- **A running task.** With `400` in `$RUN/plan-frees-in`, one with `[plan-limit]` in its text has no Changes for its first
  seconds and has them once it changed a line. `"click=[data-deed=stop]"`, and once stopped it has `[data-deed=resume]`.
- **Who told the agent.** `get_task` gives what the user told a round in `user_said`, and what kamar did on its own, such as
  the failed checks of a pull request or a change of computer, in `kamar_said`. The session shows the second as a note of
  kamar's, before what the user said in the same round.
- **Beside the mockup.** `VK_LOCALE=es-ES`, at `1440x900` and `390x844`, in `VK_SCHEME=light` and `dark`: `/?work=$P&in=waiting`,
  its Changes, and `/?work=$A&in=waiting`. One journey at a time, or the dark ones come out light: look at each picture.
- **A long change on a phone.** `VK_SIZE=390x844 VK_TOUCH=1 $V browse big goto=/
  wait=[data-inbox] "goto=/?work=$B" "click=[data-work-tab=changes]" "wait=[data-code] [data-op]"
  "glide=[data-work-body]::50"`: it took 17 ms a frame.
