# A task on the worker, end to end

A task meant for one of the user's computers waits for it, runs there (worktree, agent, gates, review) while the
server shows how it goes, asks the user something, is answered from the web, goes on in the same worktree on that
computer and ends done; then its pull request is opened from the computer that ran it.

## Sub-features

- `worker-connect` connects a computer with the command the server gives, and the server lists it online.
- `worker-claim` has the worker take a task meant for it, and the task, beside the board, say where it runs.
- `worker-ask` has the task wait for the user with the agent's question.
- `worker-resume` has the answer reach the same worktree on the worker, for a second round.
- `worker-done` ends the task done, with gates passed and the review approved, as the server records.
- `worker-publish` opens the pull request of a task done on the worker.
- `worker-drain` has the worker stop taking tasks and end once those it runs end.

## How to get to it (user POV)

- Settings › Computers, to connect a computer; then `kamar worker` on it.
- An issue of kamar's own, opened beside the board (`/board?work=issue:kamar:<ref>`), with the computer chosen in its list
  `[data-picks="Computer"]` before it starts; «Move to another computer», `[data-does=move]`, in the menu of a card; or
  `add_task` with `machine`.
- The task in the inbox, `/?work=<id>`, to follow it and answer.
- `kamar worker drain` on the computer.

## Driving it with verify-kamar

Preconditions:

- A fresh launch with `$V doctor` all `ok`, then `$V worker`, and `$V doctor` again with the worker lines `ok`.

- **Queue it from a session on the computer.** `$V mcp --worker add-on-worker add_task '{"repo":"demo","task":"Write double.txt [ask]\n\nThe double asks first, then writes.","machine":"verify-worker","start":true}'`
  returns the new id, `T`, `"state":"queued"`; it went through the worker's `kamar mcp` to the server.
- **It runs there and asks.** Within seconds `$RUN/logs/worker.log` says `T started` and `T ended`, and
  `$V cli t-asks -- kamar task $T` on the server says `waiting`. In the app:
  `$V browse worker-task "goto=/?work=$T" "expect=[data-panel=work]::Should double.txt say yes or no?" sleep=400 shot=asks`.
- **Answer and go on.** Continue that journey with `"fill=[data-panel=work] textarea::Yes, write it." "click=[data-deed=answer]"
  goto=/board "expect=[data-board-column=ended] [data-card=\"$T\"]::Done::90" "goto=/?work=$T&tab=session" "expect=[data-work-body]::Yes, write it." sleep=400 shot=session`.
  The worker log says `T started` again; round 2 is in the same worktree, `$RUN/worker/data/worktrees/$T`, whose
  `git log` has the double's commit.
- **The server's record.** `$V cli t-done -- kamar task $T` shows two rounds, `ok   test`, `review: approved`, and the
  worktree on the worker's data folder.
- **Publish.** With `$V launch --github`, `$V mcp --worker publish-worker publish_task "{\"id\":\"$T\"}"` has the worker push the branch and
  open the pull request, which `$V github pulls` lists. Without it, `$V mcp --worker publish-worker publish_task "{\"id\":\"$T\"}"` and `$V cli publish-server -- kamar publish $T` both
  stop at `github: connect GitHub in kamar's settings`: report the publish as not verified there.
- **Drain.** `$V cli --worker drain -- kamar worker drain` says the worker stops once its tasks end; the worker's
  process ends and doctor's worker line fails. Run it last.

## Gotchas

- The worker's claim for work waits on the server up to 25 seconds, and a task queued meanwhile can wait that long: an `expect` right after answering needs `::90`; with
  the default 10 s the journey fails while the task goes on fine (seen 2026-11-18).
- With `--github` the task opens its pull request as it ends, and its card goes on from «Finished today» to the inbox in
  seconds: walk the answer in a launch without it, or `goto=/` and expect `[data-inbox] [data-card="$T"]` instead. Another
  task merged meanwhile, as that of `$V automerge`, writes the same `double.txt`, and this one then ends in a conflict.
- The worker log, not the page, says the moment a round starts.
- `kamar publish` on the worker answers `no such task`: its own data folder has no tasks; the task is the server's.
- The double asks once per worktree: a duplicated task asks again, an answered one does not.
- Do not start more than one worker: they would share the name `verify-worker`.
